package xlsx

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
)

const (
	biff8Version       = 0x0600
	bofGlobals         = 0x0005
	sheetKindWorksheet = 0
	sheetKindChart     = 2
)

type xlsGlobals struct {
	sheets       []SheetInfo
	sheetOffsets []uint32
	sheetKinds   []byte
	sheetEnds    []int64
	globalsEnd   int64
	date1904     bool
	dataOffset   int64
	encryption   *xlsEncryption
}

type xlsGlobalsData struct {
	strings    *sharedStringTable
	dateStyles dateStyleFlags
}

func biff5Error() *ReadError {
	return readError(CodeUnsupported, "The file is an Excel 5.0 or 95 workbook (BIFF5). The reader opens only Excel 97-2003 .xls files (BIFF8). Open the file in Excel and save it as .xlsx.")
}

func startError() *ReadError {
	return badXLS("The Workbook stream does not start with a workbook BOF record.")
}

type globalsDepth struct {
	complete bool
	depth    int
}

func (g *globalsDepth) finished() bool {
	return g.complete
}

func (g *globalsDepth) enter(streamOffset int64) error {
	g.depth++
	if g.depth > biffMaxSubstreamDepth {
		return badXLS(fmt.Sprintf("The workbook globals have substreams nested more than %d levels deep (byte %d).", biffMaxSubstreamDepth, streamOffset))
	}
	return nil
}

func (g *globalsDepth) leave() {
	g.depth--
	if g.depth == 0 {
		g.complete = true
	}
}

type xlsOpenHandler struct {
	globalsDepth
	globals       xlsGlobals
	started       bool
	filePass      []byte
	encryptedFrom int64
}

func (h *xlsOpenHandler) record(id uint16, body []byte, streamOffset int64) error {
	if !h.started {
		if id != recBOF {
			return startError()
		}
		if err := h.checkBOF(body, streamOffset); err != nil {
			return err
		}
		h.started = true
		h.depth = 1
		return nil
	}
	switch {
	case id == recBOF:
		return h.enter(streamOffset)
	case id == recEOF:
		h.leave()
		if h.complete {
			h.globals.globalsEnd = streamOffset + 4 + int64(len(body))
		}
	case h.depth == 1:
		return h.globalRecord(id, body, streamOffset)
	}
	return nil
}

func (h *xlsOpenHandler) checkBOF(body []byte, streamOffset int64) error {
	if len(body) < 4 {
		return shortRecord(recBOF, streamOffset)
	}
	if binary.LittleEndian.Uint16(body) != biff8Version {
		return biff5Error()
	}
	if binary.LittleEndian.Uint16(body[2:]) != bofGlobals {
		return startError()
	}
	return nil
}

func (h *xlsOpenHandler) globalRecord(id uint16, body []byte, streamOffset int64) error {
	switch id {
	case recFilepass:
		if h.filePass != nil {
			return badXLS("The .xls file has two FILEPASS records.")
		}
		h.filePass = append(make([]byte, 0, len(body)), body...)
		h.encryptedFrom = streamOffset + biffHeaderBytes + int64(len(body))
		h.complete = true
	case recDatemode:
		if len(body) < 2 {
			return shortRecord(id, streamOffset)
		}
		h.globals.date1904 = binary.LittleEndian.Uint16(body) == 1
	case recBoundsht:
		return h.boundSheet(body, streamOffset)
	case recFormat, recXF, recSST:
		if h.globals.dataOffset == -1 {
			h.globals.dataOffset = streamOffset
		}
	}
	return nil
}

func (h *xlsOpenHandler) boundSheet(body []byte, streamOffset int64) error {
	if len(body) < 8 {
		return shortRecord(recBoundsht, streamOffset)
	}
	kind := body[5]
	if kind != 0 && kind != 1 && kind != 2 {
		return nil
	}
	if len(h.globals.sheets) >= maxSheets {
		return readError(CodeLimit, fmt.Sprintf("The workbook has more than %d sheets", maxSheets))
	}
	count := int(body[6])
	high := body[7]&1 != 0
	byteCount := count
	if high {
		byteCount = count * 2
	}
	if 8+byteCount > len(body) {
		return shortRecord(recBoundsht, streamOffset)
	}
	state := SheetVisible
	switch body[4] & 3 {
	case 1:
		state = SheetHidden
	case 2:
		state = SheetVeryHidden
	}
	name := appendCharacters(nil, body[8:8+byteCount], high)
	h.globals.sheetOffsets = append(h.globals.sheetOffsets, binary.LittleEndian.Uint32(body))
	h.globals.sheetKinds = append(h.globals.sheetKinds, kind)
	sheetType := SheetOther
	switch kind {
	case sheetKindWorksheet:
		sheetType = SheetWorksheet
	case sheetKindChart:
		sheetType = SheetChartsheet
	}
	h.globals.sheets = append(h.globals.sheets, SheetInfo{Name: string(name), Index: len(h.globals.sheets), State: state, Type: sheetType})
	return nil
}

type xlsDataHandler struct {
	globalsDepth
	maxSharedStringBytes int64
	strings              *sharedStringTable
	customFormats        map[uint16]bool
	xfFormats            []uint16
	assembler            *unicodeStringAssembler
	sstOpen              bool
	formatText           []byte
}

func newXlsDataHandler(maxSharedStringBytes int64) *xlsDataHandler {
	handler := &xlsDataHandler{
		maxSharedStringBytes: maxSharedStringBytes,
		customFormats:        map[uint16]bool{},
		xfFormats:            make([]uint16, 0, initialStyleFlagsLength),
	}
	handler.depth = 1
	handler.assembler = newUnicodeStringAssembler(func(text []byte) error {
		return handler.strings.add(text)
	}, "The shared string table ends inside a string.")
	return handler
}

func (h *xlsDataHandler) record(id uint16, body []byte, streamOffset int64) error {
	if h.sstOpen && id != recContinue {
		if err := h.assembler.end(); err != nil {
			return err
		}
		h.sstOpen = false
	}
	switch id {
	case recBOF:
		return h.enter(streamOffset)
	case recEOF:
		h.leave()
	case recContinue:
		if h.sstOpen {
			return h.assembler.continueWith(body)
		}
	case recFormat:
		if h.depth == 1 {
			return h.format(body, streamOffset)
		}
	case recXF:
		if h.depth == 1 {
			return h.xf(body, streamOffset)
		}
	case recSST:
		if h.depth != 1 {
			return nil
		}
		if len(body) < 8 {
			return shortRecord(id, streamOffset)
		}
		if h.strings == nil {
			h.strings = newSharedStringTable(h.maxSharedStringBytes)
		}
		h.sstOpen = true
		return h.assembler.begin(body[8:])
	}
	return nil
}

func (h *xlsDataHandler) format(body []byte, streamOffset int64) error {
	if len(body) < 2 {
		return shortRecord(recFormat, streamOffset)
	}
	if len(h.customFormats) >= maxCustomNumberFormats {
		return readError(CodeLimit, fmt.Sprintf("The workbook has more than %d number formats", maxCustomNumberFormats))
	}
	var err error
	h.formatText, err = appendUnicodeString(h.formatText[:0], body[2:], recFormat, streamOffset)
	if err != nil {
		return err
	}
	h.customFormats[binary.LittleEndian.Uint16(body)] = isDateFormatCode(h.formatText)
	return nil
}

func (h *xlsDataHandler) xf(body []byte, streamOffset int64) error {
	if len(body) < 4 {
		return shortRecord(recXF, streamOffset)
	}
	if len(h.xfFormats) >= maxStyleEntries {
		return readError(CodeLimit, fmt.Sprintf("The workbook has more than %d cell styles", maxStyleEntries))
	}
	h.xfFormats = append(h.xfFormats, binary.LittleEndian.Uint16(body[2:]))
	return nil
}

func (h *xlsDataHandler) dateStyleFlags() (dateStyleFlags, error) {
	flags := dateStyleFlags{flags: make([]byte, 0, len(h.xfFormats))}
	for _, format := range h.xfFormats {
		custom, isCustom := h.customFormats[format]
		if !isCustom {
			custom = isBuiltinDateFormat(int(format))
		}
		if err := flags.add(custom); err != nil {
			return flags, err
		}
	}
	return flags, nil
}

func (c *compoundFile) runPass(offset int64, handler biffHandler, budget *readBudget, encryption *xlsEncryption) error {
	reader := newBiffReader(handler, offset)
	err := c.workbookStream(offset, int64(c.workbook.size), budget, encryption, func(chunk []byte) error {
		if err := reader.write(chunk); err != nil {
			return err
		}
		if handler.finished() {
			return errStreamDone
		}
		return nil
	})
	if errors.Is(err, errStreamDone) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := reader.end(); err != nil {
		return err
	}
	return badXLS("The Workbook stream ends before the end of the workbook globals.")
}

func (c *compoundFile) readGlobals(budget *readBudget, password string) (xlsGlobals, error) {
	handler := &xlsOpenHandler{globals: xlsGlobals{dataOffset: -1}}
	if err := c.runPass(0, handler, budget, nil); err != nil {
		return xlsGlobals{}, err
	}
	var encryption *xlsEncryption
	if handler.filePass != nil {
		pass, err := parseFilePass(handler.filePass)
		if err != nil {
			return xlsGlobals{}, err
		}
		keys, err := unlockXls(pass, password)
		if err != nil {
			return xlsGlobals{}, err
		}
		encryption = &xlsEncryption{keys: keys, from: handler.encryptedFrom}
		handler.complete = false
		if err := c.runPass(encryption.from, handler, budget, encryption); err != nil {
			keys.clear()
			return xlsGlobals{}, err
		}
	}
	globals := handler.globals
	globals.encryption = encryption
	if err := c.assignSheetRanges(&globals); err != nil {
		if encryption != nil {
			encryption.keys.clear()
		}
		return xlsGlobals{}, err
	}
	return globals, nil
}

func (c *compoundFile) assignSheetRanges(globals *xlsGlobals) error {
	streamSize := int64(c.workbook.size)
	count := len(globals.sheets)
	order := make([]int, count)
	for index := range count {
		offset := int64(globals.sheetOffsets[index])
		if offset >= streamSize {
			return badXLS(fmt.Sprintf("The sheet %q starts at byte %d, outside the Workbook stream.", globals.sheets[index].Name, offset))
		}
		if offset < globals.globalsEnd {
			return badXLS(fmt.Sprintf("The sheet %q starts at byte %d, inside the workbook globals (they end at byte %d).", globals.sheets[index].Name, offset, globals.globalsEnd))
		}
		order[index] = index
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Compare(globals.sheetOffsets[a], globals.sheetOffsets[b])
	})
	globals.sheetEnds = make([]int64, count)
	for position, index := range order {
		if position+1 == count {
			globals.sheetEnds[index] = streamSize
			continue
		}
		next := order[position+1]
		if globals.sheetOffsets[next] == globals.sheetOffsets[index] {
			return badXLS(fmt.Sprintf("The sheets %q and %q start at the same byte %d of the Workbook stream.", globals.sheets[index].Name, globals.sheets[next].Name, globals.sheetOffsets[index]))
		}
		globals.sheetEnds[index] = int64(globals.sheetOffsets[next])
	}
	return nil
}

func (c *compoundFile) loadGlobalsData(globals xlsGlobals, maxSharedStringBytes int64, budget *readBudget) (*xlsGlobalsData, error) {
	if globals.dataOffset == -1 {
		return &xlsGlobalsData{}, nil
	}
	handler := newXlsDataHandler(maxSharedStringBytes)
	if err := c.runPass(globals.dataOffset, handler, budget, globals.encryption); err != nil {
		return nil, err
	}
	if handler.strings != nil {
		handler.strings.finish()
	}
	flags, err := handler.dateStyleFlags()
	if err != nil {
		return nil, err
	}
	return &xlsGlobalsData{strings: handler.strings, dateStyles: flags}, nil
}
