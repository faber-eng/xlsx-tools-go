package xlsx

import (
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxSheets           = 4096
	maxRelationships    = 8192
	maxListedSheetNames = 50
	temporaryPattern    = "xlsx-tools-read-*"
	drainBlockBytes     = 32768
)

type SheetState string

const (
	SheetVisible    SheetState = "visible"
	SheetHidden     SheetState = "hidden"
	SheetVeryHidden SheetState = "veryHidden"
)

type SheetType string

const (
	SheetWorksheet  SheetType = "worksheet"
	SheetChartsheet SheetType = "chartsheet"
	SheetOther      SheetType = "other"
)

type SheetInfo struct {
	Name  string
	Index int
	State SheetState
	Type  SheetType
}

type SheetRef struct {
	name    string
	index   int
	byName  bool
	byIndex bool
}

func SheetByName(name string) SheetRef {
	return SheetRef{name: name, byName: true}
}

func SheetByIndex(index int) SheetRef {
	return SheetRef{index: index, byIndex: true}
}

type ReadOptions struct {
	Sheet                SheetRef
	SerialDates          bool
	Location             *time.Location
	BlankRows            bool
	NoTypes              bool
	MaxSharedStringBytes int64
	HeaderRow            int
	Formulas             bool
}

type ReadRow struct {
	Number int
	Values []Value
}

type ReadObject struct {
	Number int
	Keys   []string
	Values []Value
}

func (o ReadObject) Get(key string) (Value, bool) {
	for index, candidate := range o.Keys {
		if candidate == key {
			return o.Values[index], true
		}
	}
	return Value{}, false
}

func (o ReadObject) Map() map[string]Value {
	result := make(map[string]Value, len(o.Keys))
	for index, key := range o.Keys {
		result[key] = o.Values[index]
	}
	return result
}

type relationship struct {
	id       string
	kind     string
	target   string
	external bool
}

type relationshipList struct {
	items []relationship
	index map[string]int
}

type relationshipsHandler struct {
	list relationshipList
}

func (h *relationshipsHandler) wantsText() bool {
	return false
}

func (h *relationshipsHandler) text(_ []byte) error {
	return nil
}

func (h *relationshipsHandler) close(_ []byte) error {
	return nil
}

func (h *relationshipsHandler) open(name []byte, attributes *xmlAttributes) error {
	if string(name) != "Relationship" {
		return nil
	}
	id, _ := attributes.get("Id")
	kind, _ := attributes.get("Type")
	target, _ := attributes.get("Target")
	mode, _ := attributes.get("TargetMode")
	if unitsExceed(id, maxRelationshipChars) || unitsExceed(kind, maxRelationshipChars) || unitsExceed(target, maxRelationshipChars) {
		return readError(CodeLimit, fmt.Sprintf("A relationship has an attribute longer than %d characters", maxRelationshipChars))
	}
	item := relationship{id: string(id), kind: string(kind), target: string(target), external: string(mode) == "External"}
	if position, exists := h.list.index[item.id]; exists {
		h.list.items[position] = item
		return nil
	}
	if len(h.list.items) >= maxRelationships {
		return readError(CodeLimit, fmt.Sprintf("A relationships part has more than %d relationships", maxRelationships))
	}
	h.list.index[item.id] = len(h.list.items)
	h.list.items = append(h.list.items, item)
	return nil
}

type workbookSheet struct {
	name           string
	state          SheetState
	relationshipID string
}

type workbookHandler struct {
	date1904 bool
	sheets   []workbookSheet
}

func (h *workbookHandler) wantsText() bool {
	return false
}

func (h *workbookHandler) text(_ []byte) error {
	return nil
}

func (h *workbookHandler) close(_ []byte) error {
	return nil
}

func (h *workbookHandler) open(name []byte, attributes *xmlAttributes) error {
	switch string(name) {
	case "sheet":
		if len(h.sheets) >= maxSheets {
			return readError(CodeLimit, fmt.Sprintf("The workbook has more than %d sheets", maxSheets))
		}
		state := SheetVisible
		if value, _ := attributes.get("state"); string(value) == "hidden" || string(value) == "veryHidden" {
			state = SheetState(value)
		}
		sheetName, _ := attributes.get("name")
		if unitsExceed(sheetName, maxSheetNameChars) {
			return readError(CodeLimit, fmt.Sprintf("A sheet name is longer than %d characters", maxSheetNameChars))
		}
		id, _ := attributes.getPrefixed("id")
		h.sheets = append(h.sheets, workbookSheet{name: string(sheetName), state: state, relationshipID: string(id)})
	case "workbookPr":
		if value, found := attributes.get("date1904"); found {
			h.date1904 = string(value) == "1" || string(value) == "true"
		}
	}
	return nil
}

func resolveTarget(baseDirectory, target string) string {
	var parts []string
	if !strings.HasPrefix(target, "/") && baseDirectory != "" {
		parts = strings.Split(baseDirectory, "/")
	}
	for _, segment := range strings.Split(target, "/") {
		switch segment {
		case "", ".":
		case "..":
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, segment)
		}
	}
	return strings.Join(parts, "/")
}

func directoryOf(part string) string {
	slash := strings.LastIndexByte(part, '/')
	if slash < 0 {
		return ""
	}
	return part[:slash]
}

func relationshipsPartOf(part string) string {
	slash := strings.LastIndexByte(part, '/')
	return part[:slash+1] + "_rels/" + part[slash+1:] + ".rels"
}

type Workbook struct {
	format            string
	xls               *xlsBook
	archive           *zipArchive
	file              *os.File
	temporary         bool
	sheets            []SheetInfo
	sheetParts        []string
	sharedStringsPart string
	stylesPart        string
	date1904          bool
	closed            atomic.Bool
	closeOnce         sync.Once
	closeErr          error
	mutex             sync.Mutex
	strings           *sharedStringTable
	styles            *dateStyleFlags
	text              *textBudget
	cells             *cellBudget
	defaultOutput     int64
	book              textBook
	textFile          *textFile
	ods               *odsBook
	encrypted         *encryptedSource
}

func OpenWorkbook(path string, options ...OpenOption) (*Workbook, error) {
	limits, err := resolveOpenOptions(options)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, readErrorCause(CodeIO, fmt.Sprintf("Cannot read %s: %s", path, err), err)
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		if err != nil {
			return nil, readErrorCause(CodeIO, fmt.Sprintf("Cannot read %s: %s", path, err), err)
		}
		return nil, readError(CodeIO, path+" is not a file")
	}
	return openWorkbookFile(file, info.Size(), false, limits)
}

func OpenWorkbookReader(source io.ReaderAt, size int64, options ...OpenOption) (*Workbook, error) {
	limits, err := resolveOpenOptions(options)
	if err != nil {
		return nil, err
	}
	return openWorkbookSource(source, size, nil, false, limits)
}

func OpenWorkbookStream(source io.Reader, options ...OpenOption) (*Workbook, error) {
	limits, err := resolveOpenOptions(options)
	if err != nil {
		return nil, err
	}
	file, err := os.CreateTemp("", temporaryPattern)
	if err != nil {
		return nil, readErrorCause(CodeIO, "Cannot make a temporary file: "+err.Error(), err)
	}
	if limits.hasMaxSource {
		source = io.LimitReader(source, limits.sourceReadLimit())
	}
	size, err := io.Copy(file, source)
	if err != nil {
		removeTemporary(file)
		return nil, readErrorCause(CodeIO, "Cannot copy the input stream to a temporary file: "+err.Error(), err)
	}
	return openWorkbookFile(file, size, true, limits)
}

func removeTemporary(file *os.File) {
	file.Close()
	os.Remove(file.Name())
}

func openWorkbookFile(file *os.File, size int64, temporary bool, limits openLimits) (*Workbook, error) {
	workbook, err := openWorkbookSource(file, size, file, temporary, limits)
	if err == nil {
		return workbook, nil
	}
	if temporary {
		removeTemporary(file)
	} else {
		file.Close()
	}
	return nil, err
}

func openWorkbookSource(source io.ReaderAt, size int64, file *os.File, temporary bool, limits openLimits) (*Workbook, error) {
	if err := limits.checkSourceSize(size); err != nil {
		return nil, err
	}
	head := make([]byte, max(0, min(size, encodingSniffBytes)))
	if err := readAtFull(source, 0, head); err != nil {
		return nil, err
	}
	detected, err := detectSource(head, limits.encoding)
	if err != nil {
		return nil, err
	}
	workbook := &Workbook{format: detected.format, file: file, temporary: temporary, text: limits.text, cells: limits.cells, defaultOutput: limits.outputBytes}
	switch detected.format {
	case formatXLS:
		err = workbook.openCompound(source, size, limits)
	case formatXLSX:
		err = workbook.openZip(source, size, limits)
	default:
		err = workbook.openText(source, size, detected, limits)
	}
	if err != nil {
		if workbook.encrypted != nil {
			workbook.encrypted.close()
		}
		return nil, err
	}
	return workbook, nil
}

func (w *Workbook) openZip(source io.ReaderAt, size int64, limits openLimits) error {
	archive, err := openZipArchive(source, size)
	if err != nil {
		return err
	}
	archive.budget = limits.inflate
	w.archive = archive
	content, isODS, err := findODSContent(archive, &w.closed)
	if err != nil {
		return err
	}
	if !isODS {
		return w.load()
	}
	if w.encrypted != nil {
		return readError(CodeUnsupported, "The encrypted file holds an .ods file. The reader opens only .xlsx files with a password.")
	}
	return w.openODS(content)
}

func (w *Workbook) openCompound(source io.ReaderAt, size int64, limits openLimits) error {
	file, err := openCompoundFile(source, size, &w.closed)
	if err != nil {
		return err
	}
	if file.encryption == nil {
		return w.openXLS(file, limits)
	}
	encrypted, err := openEncryptedSource(file, limits.password)
	if err != nil {
		return err
	}
	w.encrypted = encrypted
	w.format = formatXLSX
	return w.openZip(encrypted, encrypted.size, limits)
}

func (w *Workbook) openODS(content zipEntry) error {
	book, err := openODSBook(w.archive, content, &w.closed, w.cells, w.text)
	if err != nil {
		return err
	}
	w.format = formatODS
	w.ods = book
	w.book = book
	w.sheets = book.sheetList()
	return nil
}

func (w *Workbook) openText(source io.ReaderAt, size int64, detected detectedSource, limits openLimits) error {
	file, err := openTextFile(source, size, detected, limits.reads, &w.closed, detected.format == formatTSV, nil)
	if err != nil {
		return err
	}
	var book textBook
	switch detected.format {
	case formatHTML:
		book, err = openHTMLBook(file, limits.reads, limits.text, &w.closed)
	case formatSpreadsheetML:
		book, err = openSpreadsheetMLBook(file, limits.reads, limits.text, &w.closed)
	default:
		book = openTSVBook(file, limits.reads, limits.text, &w.closed)
	}
	if err != nil {
		file.close()
		return err
	}
	w.textFile = file
	w.book = book
	w.sheets = book.sheetList()
	return nil
}

func (w *Workbook) openXLS(file *compoundFile, limits openLimits) error {
	if limits.reads != nil && int64(file.workbook.size) > limits.reads.remaining.Load() {
		return limits.reads.exceeded()
	}
	globals, err := file.readGlobals(limits.reads, limits.password)
	if err != nil {
		return err
	}
	w.xls = &xlsBook{file: file, globals: globals, budget: limits.reads}
	w.sheets = globals.sheets
	return nil
}

func (w *Workbook) Format() string {
	return w.format
}

func (w *Workbook) scanPart(entry zipEntry, handler xmlHandler) error {
	reader, err := w.archive.open(entry, &w.closed)
	if err != nil {
		return err
	}
	defer reader.Close()
	if err := newXMLScanner(handler, entry.name).scan(reader); err != nil {
		return preferDamage(reader, err)
	}
	return nil
}

func (w *Workbook) parseRelationships(part string, required bool) (relationshipList, error) {
	entry, found := w.archive.find(part)
	if !found {
		if required {
			return relationshipList{}, readError(CodeMissingPart, fmt.Sprintf("The part %s is not in the file", part))
		}
		return relationshipList{}, readError(CodeMissingPart, "The zip file is not an .xlsx file. It has no _rels/.rels part.")
	}
	handler := &relationshipsHandler{list: relationshipList{index: map[string]int{}}}
	if err := w.scanPart(entry, handler); err != nil {
		return relationshipList{}, err
	}
	return handler.list, nil
}

func (w *Workbook) load() error {
	root, err := w.parseRelationships("_rels/.rels", false)
	if err != nil {
		return err
	}
	workbookPart := ""
	for _, item := range root.items {
		if strings.HasSuffix(item.kind, "/officeDocument") && !item.external {
			workbookPart = resolveTarget("", item.target)
			break
		}
	}
	if workbookPart == "" {
		return readError(CodeMissingPart, "The zip file is not an .xlsx file. It has no workbook relationship.")
	}
	entry, found := w.archive.find(workbookPart)
	if !found {
		return readError(CodeMissingPart, fmt.Sprintf("The workbook part %s is not in the file", workbookPart))
	}
	handler := &workbookHandler{}
	if err := w.scanPart(entry, handler); err != nil {
		return err
	}
	baseDirectory := directoryOf(workbookPart)
	related, err := w.parseRelationships(relationshipsPartOf(workbookPart), true)
	if err != nil {
		return err
	}
	w.date1904 = handler.date1904
	for index, sheet := range handler.sheets {
		sheetType := SheetOther
		part := ""
		if position, exists := related.index[sheet.relationshipID]; exists {
			item := related.items[position]
			if !item.external {
				sheetType = sheetTypeOf(item.kind)
			}
			if sheetType == SheetWorksheet {
				part = resolveTarget(baseDirectory, item.target)
			}
		}
		w.sheets = append(w.sheets, SheetInfo{Name: decodeEscapes(sheet.name), Index: index, State: sheet.state, Type: sheetType})
		w.sheetParts = append(w.sheetParts, part)
	}
	for _, item := range related.items {
		if item.external {
			continue
		}
		if strings.HasSuffix(item.kind, "/sharedStrings") && w.sharedStringsPart == "" {
			w.sharedStringsPart = resolveTarget(baseDirectory, item.target)
		} else if strings.HasSuffix(item.kind, "/styles") && w.stylesPart == "" {
			w.stylesPart = resolveTarget(baseDirectory, item.target)
		}
	}
	return nil
}

func sheetTypeOf(relationshipType string) SheetType {
	if strings.HasSuffix(relationshipType, "/worksheet") {
		return SheetWorksheet
	}
	if strings.HasSuffix(relationshipType, "/chartsheet") {
		return SheetChartsheet
	}
	return SheetOther
}

func notWorksheetError(sheet SheetInfo) error {
	if sheet.Type == SheetChartsheet {
		return readError(CodeUnsupported, fmt.Sprintf("The sheet %q is a chart sheet. It has no rows.", sheet.Name))
	}
	return readError(CodeUnsupported, fmt.Sprintf("The sheet %q is not a worksheet. It is a macro sheet, a dialog sheet or a sheet with no part in the file.", sheet.Name))
}

func (w *Workbook) Sheets() []SheetInfo {
	return append([]SheetInfo(nil), w.sheets...)
}

func (w *Workbook) Close() error {
	w.closeOnce.Do(func() {
		w.closed.Store(true)
		w.mutex.Lock()
		w.strings = nil
		w.styles = nil
		w.mutex.Unlock()
		if w.xls != nil {
			w.xls.release()
		}
		if w.encrypted != nil {
			w.encrypted.close()
		}
		if w.textFile != nil {
			w.closeErr = w.textFile.close()
		}
		if w.ods != nil {
			w.closeErr = w.ods.close()
		}
		if w.file == nil {
			return
		}
		if err := w.file.Close(); w.closeErr == nil {
			w.closeErr = err
		}
		if w.temporary {
			if err := os.Remove(w.file.Name()); err != nil && w.closeErr == nil && !errors.Is(err, os.ErrNotExist) {
				w.closeErr = err
			}
		}
	})
	return w.closeErr
}

func (w *Workbook) resolveSheet(sheet SheetRef) (int, error) {
	if len(w.sheets) == 0 {
		return 0, readError(CodeUnknownSheet, "The workbook has no sheets")
	}
	if !sheet.byName && !sheet.byIndex {
		for index := range w.sheets {
			if w.sheets[index].Type == SheetWorksheet {
				return index, nil
			}
		}
		return 0, nil
	}
	if !sheet.byName {
		if sheet.index >= 0 && sheet.index < len(w.sheets) {
			return sheet.index, nil
		}
		return 0, readError(CodeUnknownSheet, fmt.Sprintf("The sheet index %d does not exist. The workbook has %d sheets, index 0 to %d.", sheet.index, len(w.sheets), len(w.sheets)-1))
	}
	for index := range w.sheets {
		if w.sheets[index].Name == sheet.name {
			return index, nil
		}
	}
	var names strings.Builder
	listed := min(len(w.sheets), maxListedSheetNames)
	for index := 0; index < listed; index++ {
		if index > 0 {
			names.WriteString(", ")
		}
		fmt.Fprintf(&names, "%q", w.sheets[index].Name)
	}
	if len(w.sheets) > listed {
		fmt.Fprintf(&names, ", and %d more", len(w.sheets)-listed)
	}
	return 0, readError(CodeUnknownSheet, fmt.Sprintf("The sheet %q does not exist. The sheets are: %s.", sheet.name, names.String()))
}

func (w *Workbook) loadSharedStrings(limit int64) (*sharedStringTable, error) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	if w.closed.Load() {
		return nil, readError(CodeClosed, "The workbook is closed")
	}
	if w.strings != nil || w.sharedStringsPart == "" {
		return w.strings, nil
	}
	entry, found := w.archive.find(w.sharedStringsPart)
	if !found {
		return nil, nil
	}
	table := newSharedStringTable(limit)
	if err := w.scanPart(entry, &sharedStringsHandler{table: table}); err != nil {
		return nil, err
	}
	table.finish()
	w.strings = table
	return table, nil
}

func (w *Workbook) loadStyles() (*dateStyleFlags, error) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	if w.closed.Load() {
		return nil, readError(CodeClosed, "The workbook is closed")
	}
	if w.styles != nil || w.stylesPart == "" {
		return w.styles, nil
	}
	entry, found := w.archive.find(w.stylesPart)
	if !found {
		return nil, nil
	}
	handler := newStylesHandler()
	if err := w.scanPart(entry, handler); err != nil {
		return nil, err
	}
	w.styles = &handler.dateStyles
	return w.styles, nil
}

func (o ReadOptions) withoutFormulas() ReadOptions {
	o.Formulas = false
	return o
}

func (o ReadOptions) sharedStringLimit() (int64, error) {
	if o.MaxSharedStringBytes < 0 {
		return 0, errors.New("xlsx: MaxSharedStringBytes must be 0 or more")
	}
	if o.MaxSharedStringBytes == 0 {
		return defaultMaxSharedStringBytes, nil
	}
	return o.MaxSharedStringBytes, nil
}

func (w *Workbook) Rows(options ReadOptions) iter.Seq2[ReadRow, error] {
	return func(yield func(ReadRow, error) bool) {
		if err := w.readRows(options, yield); err != nil {
			yield(ReadRow{}, err)
		}
	}
}

func (w *Workbook) prepareRows(options ReadOptions, yield func(ReadRow, error) bool) (*sheetRowsHandler, zipEntry, string, error) {
	if w.closed.Load() {
		return nil, zipEntry{}, "", readError(CodeClosed, "The workbook is closed")
	}
	limit, err := options.sharedStringLimit()
	if err != nil {
		return nil, zipEntry{}, "", err
	}
	index, err := w.resolveSheet(options.Sheet)
	if err != nil {
		return nil, zipEntry{}, "", err
	}
	part := w.sheetParts[index]
	if part == "" {
		return nil, zipEntry{}, "", notWorksheetError(w.sheets[index])
	}
	entry, found := w.archive.find(part)
	if !found {
		return nil, zipEntry{}, "", readError(CodeMissingPart, fmt.Sprintf("The sheet part %s is not in the file", part))
	}
	table, err := w.loadSharedStrings(limit)
	if err != nil {
		return nil, zipEntry{}, "", err
	}
	if table != nil && table.bytes() > limit {
		return nil, zipEntry{}, "", readError(CodeLimit, fmt.Sprintf("The shared string table uses %d bytes, more than the limit of %d bytes. Set the MaxSharedStringBytes option to a higher value.", table.bytes(), limit))
	}
	var styles *dateStyleFlags
	if !options.SerialDates {
		if styles, err = w.loadStyles(); err != nil {
			return nil, zipEntry{}, "", err
		}
	}
	location := options.Location
	if location == nil {
		location = time.Local
	}
	handler := newSheetRowsHandler(rowConversion{
		textLimit:  w.text,
		strings:    table,
		dateStyles: styles,
		date1904:   w.date1904,
		location:   location,
		blankRows:  options.BlankRows,
		formulas:   options.Formulas,
		yield:      yield,
	})
	return handler, entry, part, nil
}

func (w *Workbook) readRows(options ReadOptions, yield func(ReadRow, error) bool) error {
	if w.cells == nil || w.ods != nil {
		return w.readFormatRows(options, yield)
	}
	var failure error
	err := w.readFormatRows(options, func(row ReadRow, err error) bool {
		if err != nil {
			return yield(row, err)
		}
		if !w.cells.spend(max(len(row.Values), 1)) {
			failure = w.cells.exceeded()
			return false
		}
		return yield(row, nil)
	})
	if err != nil {
		return err
	}
	return failure
}

func (w *Workbook) readTextRows(options ReadOptions, yield func(ReadRow, error) bool) error {
	if w.closed.Load() {
		return readError(CodeClosed, "The workbook is closed")
	}
	if _, err := options.sharedStringLimit(); err != nil {
		return err
	}
	index, err := w.resolveSheet(options.Sheet)
	if err != nil {
		return err
	}
	return w.book.rows(options, index, yield)
}

func (w *Workbook) readFormatRows(options ReadOptions, yield func(ReadRow, error) bool) error {
	if w.xls != nil {
		return w.readXLSRows(options, yield)
	}
	if w.book != nil {
		return w.readTextRows(options, yield)
	}
	handler, entry, part, err := w.prepareRows(options, yield)
	if err != nil {
		return err
	}
	reader, err := w.archive.open(entry, &w.closed)
	if err != nil {
		return err
	}
	defer reader.Close()
	handler.scanner = newXMLScanner(handler, part)
	err = handler.scanner.scan(reader)
	switch {
	case errors.Is(err, errReadStopped):
		return nil
	case errors.Is(err, errSheetEnded):
		return drain(reader)
	case err != nil:
		return preferDamage(reader, err)
	case !handler.finished:
		return readError(CodeBadXML, part+" ends before the end of the sheet data")
	}
	return nil
}

func drain(reader io.Reader) error {
	block := make([]byte, drainBlockBytes)
	for {
		_, err := reader.Read(block)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

type keyedRow struct {
	Number int
	Keys   []string
	Values []Value
}

func keyedRows(rows iter.Seq2[ReadRow, error], headerRow int) iter.Seq2[keyedRow, error] {
	return func(yield func(keyedRow, error) bool) {
		if headerRow < 0 {
			yield(keyedRow{}, errors.New("xlsx: HeaderRow must be a row number of 1 or more, or 0"))
			return
		}
		var keys []string
		for row, err := range rows {
			if err != nil {
				yield(keyedRow{}, err)
				return
			}
			if keys == nil {
				if headerRow == 0 && !rowHasValue(row.Values) || row.Number < headerRow {
					continue
				}
				if headerRow != 0 && (row.Number > headerRow || !rowHasValue(row.Values)) {
					yield(keyedRow{}, readError(CodeBadValue, fmt.Sprintf("The header row %d is empty", headerRow)))
					return
				}
				keys = headerKeys(row.Values)
				continue
			}
			if !rowHasValue(row.Values) {
				continue
			}
			if !yield(keyedRow{Number: row.Number, Keys: keys, Values: row.Values}, nil) {
				return
			}
		}
	}
}

func (w *Workbook) Objects(options ReadOptions) iter.Seq2[ReadObject, error] {
	return func(yield func(ReadObject, error) bool) {
		for row, err := range keyedRows(w.Rows(options), options.HeaderRow) {
			if err != nil {
				yield(ReadObject{}, err)
				return
			}
			if !yield(objectOf(row.Keys, ReadRow{Number: row.Number, Values: row.Values}), nil) {
				return
			}
		}
	}
}

func rowHasValue(values []Value) bool {
	for index := range values {
		if values[index].kind != ValueEmpty {
			return true
		}
	}
	return false
}

func headerText(value Value) string {
	switch value.kind {
	case ValueText:
		return value.text
	case ValueNumber:
		return jsNumberText(value.number)
	case ValueBoolean:
		if value.flag {
			return "true"
		}
		return "false"
	case ValueDate:
		return value.moment.UTC().Format("2006-01-02T15:04:05.000Z")
	case ValueFormula:
		return headerText(value.detail.formula.Result)
	}
	return ""
}

func headerKeys(values []Value) []string {
	keys := make([]string, 0, len(values))
	used := make(map[string]struct{}, len(values))
	var nextSuffix map[string]int
	for index := range values {
		key := headerText(values[index])
		if key == "" {
			key = string(appendColumnName(nil, index))
		}
		if _, taken := used[key]; taken {
			if nextSuffix == nil {
				nextSuffix = map[string]int{}
			}
			base := key
			suffix := max(nextSuffix[base], 2)
			for {
				key = fmt.Sprintf("%s_%d", base, suffix)
				suffix++
				if _, taken := used[key]; !taken {
					break
				}
			}
			nextSuffix[base] = suffix
		}
		used[key] = struct{}{}
		keys = append(keys, key)
	}
	return keys
}

func objectOf(keys []string, row ReadRow) ReadObject {
	values := make([]Value, len(keys))
	copy(values, row.Values)
	return ReadObject{Number: row.Number, Keys: keys, Values: values}
}

func ReadRows(path string, options ReadOptions, open ...OpenOption) iter.Seq2[ReadRow, error] {
	return func(yield func(ReadRow, error) bool) {
		workbook, err := OpenWorkbook(path, open...)
		if err != nil {
			yield(ReadRow{}, err)
			return
		}
		finished := false
		defer func() {
			if !finished {
				workbook.Close()
			}
		}()
		for row, err := range workbook.Rows(options) {
			if err != nil {
				finished = true
				workbook.Close()
				yield(ReadRow{}, err)
				return
			}
			if !yield(row, nil) {
				finished = true
				workbook.Close()
				return
			}
		}
		finished = true
		if err := workbook.Close(); err != nil {
			yield(ReadRow{}, readErrorCause(CodeIO, "Cannot close the file: "+err.Error(), err))
		}
	}
}

func ReadObjects(path string, options ReadOptions, open ...OpenOption) iter.Seq2[ReadObject, error] {
	return func(yield func(ReadObject, error) bool) {
		workbook, err := OpenWorkbook(path, open...)
		if err != nil {
			yield(ReadObject{}, err)
			return
		}
		finished := false
		defer func() {
			if !finished {
				workbook.Close()
			}
		}()
		for object, err := range workbook.Objects(options) {
			if err != nil {
				finished = true
				workbook.Close()
				yield(ReadObject{}, err)
				return
			}
			if !yield(object, nil) {
				finished = true
				workbook.Close()
				return
			}
		}
		finished = true
		if err := workbook.Close(); err != nil {
			yield(ReadObject{}, readErrorCause(CodeIO, "Cannot close the file: "+err.Error(), err))
		}
	}
}
