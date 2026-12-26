package xlsx

import (
	"bytes"
	"encoding/binary"
	"math"
	"unicode/utf16"
)

const (
	sectorFree  = 0xffffffff
	sectorEnd   = 0xfffffffe
	sectorFAT   = 0xfffffffd
	sectorDIFAT = 0xfffffffc
)

var le = binary.LittleEndian

func biffRecord(id uint16, body []byte) []byte {
	record := make([]byte, 4+len(body))
	le.PutUint16(record, id)
	le.PutUint16(record[2:], uint16(len(body)))
	copy(record[4:], body)
	return record
}

func needsHighBytes(units []uint16) bool {
	for _, unit := range units {
		if unit > 255 {
			return true
		}
	}
	return false
}

func characterBytes(units []uint16, high bool) []byte {
	if high {
		data := make([]byte, len(units)*2)
		for index, unit := range units {
			le.PutUint16(data[index*2:], unit)
		}
		return data
	}
	data := make([]byte, len(units))
	for index, unit := range units {
		data[index] = byte(unit)
	}
	return data
}

func unitsOf(text string) []uint16 {
	return utf16.Encode([]rune(text))
}

func xlString(text string, short bool) []byte {
	units := unitsOf(text)
	return xlStringHigh(text, needsHighBytes(units), short)
}

func xlStringHigh(text string, high, short bool) []byte {
	units := unitsOf(text)
	characters := characterBytes(units, high)
	flag := byte(0)
	if high {
		flag = 1
	}
	var header []byte
	if short {
		header = []byte{byte(len(units)), flag}
	} else {
		header = []byte{byte(len(units)), byte(len(units) >> 8), flag}
	}
	return append(header, characters...)
}

func bofRecord(dt int, version int) []byte {
	body := make([]byte, 16)
	le.PutUint16(body, uint16(version))
	le.PutUint16(body[2:], uint16(dt))
	le.PutUint16(body[4:], 0x0dbb)
	le.PutUint16(body[6:], 0x07cc)
	return biffRecord(0x0809, body)
}

var eofRecord = biffRecord(0x000a, nil)

func xBody(row, col, xf, extra int) []byte {
	body := make([]byte, 6+extra)
	le.PutUint16(body, uint16(row))
	le.PutUint16(body[2:], uint16(col))
	le.PutUint16(body[4:], uint16(xf))
	return body
}

func xNumber(row, col int, value float64, xf int) []byte {
	body := xBody(row, col, xf, 8)
	le.PutUint64(body[6:], math.Float64bits(value))
	return biffRecord(0x0203, body)
}

func xRK(row, col int, rk uint32, xf int) []byte {
	body := xBody(row, col, xf, 4)
	le.PutUint32(body[6:], rk)
	return biffRecord(0x027e, body)
}

type rkCell struct {
	rk uint32
	xf int
}

func xMulRK(row, colFirst int, values []rkCell) []byte {
	body := make([]byte, 4+len(values)*6+2)
	le.PutUint16(body, uint16(row))
	le.PutUint16(body[2:], uint16(colFirst))
	for index, value := range values {
		le.PutUint16(body[4+index*6:], uint16(value.xf))
		le.PutUint32(body[6+index*6:], value.rk)
	}
	le.PutUint16(body[len(body)-2:], uint16(colFirst+len(values)-1))
	return biffRecord(0x00bd, body)
}

func xLabelSST(row, col, index, xf int) []byte {
	body := xBody(row, col, xf, 4)
	le.PutUint32(body[6:], uint32(index))
	return biffRecord(0x00fd, body)
}

func xLabel(row, col int, text string, xf int) []byte {
	return biffRecord(0x0204, append(xBody(row, col, xf, 0), xlString(text, false)...))
}

func xBoolErr(row, col, value int, isError bool, xf int) []byte {
	body := xBody(row, col, xf, 2)
	body[6] = byte(value)
	if isError {
		body[7] = 1
	}
	return biffRecord(0x0205, body)
}

func xFormulaNumber(row, col int, value float64, xf int) []byte {
	body := xBody(row, col, xf, 16)
	le.PutUint64(body[6:], math.Float64bits(value))
	return biffRecord(0x0006, body)
}

func xFormulaSpecial(row, col, kind, detail, xf int) []byte {
	body := xBody(row, col, xf, 16)
	body[6] = byte(kind)
	body[8] = byte(detail)
	le.PutUint16(body[12:], 0xffff)
	return biffRecord(0x0006, body)
}

func xStringResult(text string, splitAt ...int) [][]byte {
	units := unitsOf(text)
	high := needsHighBytes(units)
	flag := byte(0)
	if high {
		flag = 1
	}
	cuts := append(append([]int{0}, splitAt...), len(units))
	var records [][]byte
	for index := 0; index+1 < len(cuts); index++ {
		part := characterBytes(units[cuts[index]:cuts[index+1]], high)
		if index == 0 {
			header := []byte{byte(len(units)), byte(len(units) >> 8), flag}
			records = append(records, biffRecord(0x0207, append(header, part...)))
		} else {
			records = append(records, biffRecord(0x003c, append([]byte{flag}, part...)))
		}
	}
	return records
}

func xBlank(row, col int) []byte {
	return biffRecord(0x0201, xBody(row, col, 0, 0))
}

func xMulBlank(row, colFirst, count int) []byte {
	body := make([]byte, 4+count*2+2)
	le.PutUint16(body, uint16(row))
	le.PutUint16(body[2:], uint16(colFirst))
	le.PutUint16(body[len(body)-2:], uint16(colFirst+count-1))
	return biffRecord(0x00be, body)
}

func xRow(row int) []byte {
	body := make([]byte, 16)
	le.PutUint16(body, uint16(row))
	return biffRecord(0x0208, body)
}

func xDBCell() []byte {
	return biffRecord(0x00d7, make([]byte, 4))
}

func encodeRK(value float64) (uint32, bool) {
	if value == math.Trunc(value) && value >= -536870912 && value <= 536870911 {
		return uint32(int32(value)<<2 | 2), true
	}
	scaled := math.Round(value * 100)
	if math.Abs(scaled-value*100) < 1e-6 && scaled >= -536870912 && scaled <= 536870911 {
		return uint32(int32(scaled)<<2 | 3), true
	}
	return 0, false
}

func mustRK(value float64) uint32 {
	rk, _ := encodeRK(value)
	return rk
}

type sstString struct {
	text      string
	forceHigh bool
	runs      int
	ext       int
}

type sstPart struct {
	kind  int
	bytes []byte
	unit  int
	high  bool
}

const (
	partHeader = iota
	partChars
	partSkip
)

func sstParts(entry sstString) []sstPart {
	units := unitsOf(entry.text)
	high := entry.forceHigh || needsHighBytes(units)
	size := 3
	if entry.runs > 0 {
		size += 2
	}
	if entry.ext > 0 {
		size += 4
	}
	header := make([]byte, size)
	le.PutUint16(header, uint16(len(units)))
	flags := byte(0)
	if high {
		flags |= 1
	}
	if entry.runs > 0 {
		flags |= 8
	}
	if entry.ext > 0 {
		flags |= 4
	}
	header[2] = flags
	offset := 3
	if entry.runs > 0 {
		le.PutUint16(header[offset:], uint16(entry.runs))
		offset += 2
	}
	if entry.ext > 0 {
		le.PutUint32(header[offset:], uint32(entry.ext))
	}
	parts := []sstPart{{kind: partHeader, bytes: header, unit: 1, high: high}}
	if len(units) > 0 {
		unit := 1
		if high {
			unit = 2
		}
		parts = append(parts, sstPart{kind: partChars, bytes: characterBytes(units, high), unit: unit, high: high})
	}
	if skip := entry.runs*4 + entry.ext; skip > 0 {
		parts = append(parts, sstPart{kind: partSkip, bytes: bytes.Repeat([]byte{0x5a}, skip), unit: 1, high: high})
	}
	return parts
}

type sstOptions struct {
	maxRecordBytes int
	splitInHeader  int
}

func sstStrings(texts ...string) []sstString {
	result := make([]sstString, len(texts))
	for index, text := range texts {
		result[index] = sstString{text: text}
	}
	return result
}

func sstRecords(strings []sstString, options sstOptions) [][]byte {
	maxBytes := options.maxRecordBytes
	if maxBytes == 0 {
		maxBytes = 8224
	}
	var records [][]byte
	var body []byte
	isFirst := true
	prefix := make([]byte, 8)
	le.PutUint32(prefix, uint32(len(strings)))
	le.PutUint32(prefix[4:], uint32(len(strings)))
	body = append(body, prefix...)
	used := 8
	closeRecord := func() {
		id := uint16(0x003c)
		if isFirst {
			id = 0x00fc
		}
		records = append(records, biffRecord(id, body))
		isFirst = false
		body = nil
		used = 0
	}
	for stringIndex, entry := range strings {
		isLast := stringIndex == len(strings)-1
		for _, part := range sstParts(entry) {
			offset := 0
			forced := part.kind == partHeader && isLast && options.splitInHeader > 0
			for offset < len(part.bytes) {
				if used == 0 && part.kind == partChars {
					flag := byte(0)
					if part.high {
						flag = 1
					}
					body = append(body, flag)
					used = 1
				}
				room := maxBytes - used
				if part.kind == partChars {
					room -= room % part.unit
				}
				if forced {
					room = min(room, options.splitInHeader)
					forced = false
				}
				if room <= 0 {
					closeRecord()
					continue
				}
				take := min(room, len(part.bytes)-offset)
				body = append(body, part.bytes[offset:offset+take]...)
				used += take
				offset += take
				if offset < len(part.bytes) {
					closeRecord()
				}
			}
		}
	}
	if used > 0 {
		closeRecord()
	}
	return records
}

type xlsSheetSpec struct {
	name    string
	state   int
	dt      int
	bofType int
	records [][]byte
}

type xlsFormat struct {
	id   int
	code string
}

type xlsSpec struct {
	sheets        []xlsSheetSpec
	sst           [][]byte
	formats       []xlsFormat
	xfFormats     []int
	formatsAfterX bool
	date1904      bool
	filepass      bool
	filePass      []byte
	biffVersion   int
	extraGlobals  [][]byte
}

func boundSheet(sheet xlsSheetSpec, offset int) []byte {
	head := make([]byte, 6)
	le.PutUint32(head, uint32(offset))
	head[4] = byte(sheet.state)
	head[5] = byte(sheet.dt)
	return biffRecord(0x0085, append(head, xlString(sheet.name, true)...))
}

func sheetBofType(sheet xlsSheetSpec) int {
	if sheet.bofType != 0 {
		return sheet.bofType
	}
	switch sheet.dt {
	case 2:
		return 0x0020
	case 1:
		return 0x0040
	}
	return 0x0010
}

func xfRecord(format int) []byte {
	body := make([]byte, 20)
	le.PutUint16(body[2:], uint16(format))
	return biffRecord(0x00e0, body)
}

func globalsRecords(spec xlsSpec, offsets []int) [][]byte {
	version := spec.biffVersion
	if version == 0 {
		version = 0x0600
	}
	records := [][]byte{bofRecord(0x0005, version)}
	if spec.filepass {
		records = append(records, biffRecord(0x002f, make([]byte, 54)))
	}
	if spec.filePass != nil {
		records = append(records, biffRecord(0x002f, spec.filePass))
	}
	codepage := make([]byte, 2)
	le.PutUint16(codepage, 0x04b0)
	records = append(records, biffRecord(0x0042, codepage))
	dateMode := make([]byte, 2)
	if spec.date1904 {
		le.PutUint16(dateMode, 1)
	}
	records = append(records, biffRecord(0x0022, dateMode))
	var formats [][]byte
	for _, format := range spec.formats {
		id := make([]byte, 2)
		le.PutUint16(id, uint16(format.id))
		formats = append(formats, biffRecord(0x041e, append(id, xlString(format.code, false)...)))
	}
	if !spec.formatsAfterX {
		records = append(records, formats...)
	}
	xfFormats := spec.xfFormats
	if xfFormats == nil {
		xfFormats = make([]int, 16)
	}
	for _, format := range xfFormats {
		records = append(records, xfRecord(format))
	}
	if spec.formatsAfterX {
		records = append(records, formats...)
	}
	records = append(records, spec.extraGlobals...)
	for index, sheet := range spec.sheets {
		records = append(records, boundSheet(sheet, offsets[index]))
	}
	if spec.sst != nil {
		records = append(records, spec.sst...)
		records = append(records, biffRecord(0x00ff, make([]byte, 6)))
	}
	return append(records, eofRecord)
}

func buildWorkbookStream(spec xlsSpec) []byte {
	globalsLength := 0
	for _, record := range globalsRecords(spec, make([]int, len(spec.sheets))) {
		globalsLength += len(record)
	}
	offsets := make([]int, len(spec.sheets))
	var sheetBuffers [][]byte
	position := globalsLength
	for index, sheet := range spec.sheets {
		if sheet.dt == 6 {
			continue
		}
		offsets[index] = position
		buffer := bofRecord(sheetBofType(sheet), 0x0600)
		for _, record := range sheet.records {
			buffer = append(buffer, record...)
		}
		buffer = append(buffer, eofRecord...)
		sheetBuffers = append(sheetBuffers, buffer)
		position += len(buffer)
	}
	var stream []byte
	for _, record := range globalsRecords(spec, offsets) {
		stream = append(stream, record...)
	}
	for _, buffer := range sheetBuffers {
		stream = append(stream, buffer...)
	}
	return stream
}

type cfbStreamSpec struct {
	name    string
	data    []byte
	storage string
}

type cfbOptions struct {
	version           int
	reverseSectors    bool
	minimumStreamSize int
	hasMinimum        bool
	truncateLastSect  bool
	interleaveSectors bool
}

type directoryEntry struct {
	name  string
	kind  byte
	start uint32
	size  uint64
	left  uint32
	right uint32
	child uint32
}

func directoryBuffer(entries []directoryEntry, sectorSize int) []byte {
	perSector := sectorSize / 128
	count := (len(entries) + perSector - 1) / perSector * perSector
	buffer := make([]byte, count*128)
	for index := 0; index < count; index++ {
		offset := index * 128
		if index >= len(entries) {
			le.PutUint32(buffer[offset+68:], sectorFree)
			le.PutUint32(buffer[offset+72:], sectorFree)
			le.PutUint32(buffer[offset+76:], sectorFree)
			continue
		}
		entry := entries[index]
		units := unitsOf(entry.name)
		for position, unit := range units {
			le.PutUint16(buffer[offset+position*2:], unit)
		}
		le.PutUint16(buffer[offset+64:], uint16((len(units)+1)*2))
		buffer[offset+66] = entry.kind
		buffer[offset+67] = 1
		le.PutUint32(buffer[offset+68:], entry.left)
		le.PutUint32(buffer[offset+72:], entry.right)
		le.PutUint32(buffer[offset+76:], entry.child)
		le.PutUint32(buffer[offset+116:], entry.start)
		le.PutUint32(buffer[offset+120:], uint32(entry.size%4294967296))
		le.PutUint32(buffer[offset+124:], uint32(entry.size/4294967296))
	}
	return buffer
}

func interleavedOrder(first, count int) []int {
	half := (count + 1) / 2
	order := make([]int, count)
	for index := 0; index < count; index++ {
		if index%2 == 0 {
			order[index] = first + index/2
		} else {
			order[index] = first + half + (index-1)/2
		}
	}
	return order
}

func sectorsFor(byteCount, sectorSize int) int {
	return (byteCount + sectorSize - 1) / sectorSize
}

func buildCfb(streams []cfbStreamSpec, options cfbOptions) []byte {
	version := options.version
	if version == 0 {
		version = 3
	}
	sectorSize := 512
	if version == 4 {
		sectorSize = 4096
	}
	minimum := 4096
	if options.hasMinimum {
		minimum = options.minimumStreamSize
	}
	data := make([][]byte, len(streams))
	for index, stream := range streams {
		padded := (stream.name == "Workbook" || stream.name == "Book") && len(stream.data) < minimum
		if padded {
			data[index] = append(append([]byte{}, stream.data...), make([]byte, minimum-len(stream.data))...)
		} else {
			data[index] = stream.data
		}
	}

	var storages []string
	for _, stream := range streams {
		if stream.storage == "" {
			continue
		}
		known := false
		for _, name := range storages {
			known = known || name == stream.storage
		}
		if !known {
			storages = append(storages, stream.storage)
		}
	}
	entryCount := 1 + len(streams) + len(storages)
	directorySectors := sectorsFor(entryCount*128, sectorSize)

	var miniIndexes, regularIndexes []int
	for index := range streams {
		if len(data[index]) < 4096 {
			miniIndexes = append(miniIndexes, index)
		} else {
			regularIndexes = append(regularIndexes, index)
		}
	}
	miniStreamLength := 0
	for _, index := range miniIndexes {
		miniStreamLength += sectorsFor(len(data[index]), 64) * 64
	}
	miniSectorTotal := miniStreamLength / 64
	miniFatSectors := sectorsFor(miniSectorTotal*4, sectorSize)
	miniContainerSectors := sectorsFor(miniStreamLength, sectorSize)
	regularSectors := 0
	for _, index := range regularIndexes {
		regularSectors += sectorsFor(len(data[index]), sectorSize)
	}

	base := directorySectors + miniFatSectors + miniContainerSectors + regularSectors
	entriesPerSector := sectorSize / 4
	fatSectors := 1
	difatSectors := 0
	for {
		difatSectors = 0
		if fatSectors > 109 {
			difatSectors = (fatSectors - 109 + entriesPerSector - 2) / (entriesPerSector - 1)
		}
		needed := (base + fatSectors + difatSectors + entriesPerSector - 1) / entriesPerSector
		if needed <= fatSectors {
			break
		}
		fatSectors = needed
	}
	total := base + fatSectors + difatSectors
	fat := make([]uint32, fatSectors*entriesPerSector)
	for index := range fat {
		fat[index] = sectorFree
	}
	image := make([]byte, total*sectorSize)

	next := 0
	fatFirst := next
	for index := 0; index < fatSectors; index++ {
		fat[next] = sectorFAT
		next++
	}
	difatFirst := uint32(sectorEnd)
	if difatSectors > 0 {
		difatFirst = uint32(next)
	}
	for index := 0; index < difatSectors; index++ {
		fat[next] = sectorDIFAT
		next++
	}

	place := func(bytes []byte, reverse bool) uint32 {
		count := max(1, sectorsFor(len(bytes), sectorSize))
		first := next
		next += count
		order := make([]int, count)
		for index := 0; index < count; index++ {
			if reverse {
				order[index] = first + count - 1 - index
			} else {
				order[index] = first + index
			}
		}
		if options.interleaveSectors {
			copy(order, interleavedOrder(first, count))
		}
		for index := 0; index < count; index++ {
			sector := order[index]
			if index+1 < count {
				fat[sector] = uint32(order[index+1])
			} else {
				fat[sector] = sectorEnd
			}
			copy(image[sector*sectorSize:], bytes[index*sectorSize:min(len(bytes), (index+1)*sectorSize)])
		}
		return uint32(order[0])
	}

	entries := []directoryEntry{{name: "Root Entry", kind: 5, start: sectorEnd, size: uint64(miniStreamLength), left: sectorFree, right: sectorFree, child: sectorFree}}
	for index := range streams {
		entries = append(entries, directoryEntry{name: streams[index].name, kind: 2, start: sectorEnd, size: uint64(len(data[index])), left: sectorFree, right: sectorFree, child: sectorFree})
	}
	storageEntryIndex := func(name string) int {
		for index, candidate := range storages {
			if candidate == name {
				return 1 + len(streams) + index
			}
		}
		return -1
	}
	for range storages {
		entries = append(entries, directoryEntry{name: "", kind: 1, start: 0, size: 0, left: sectorFree, right: sectorFree, child: sectorFree})
	}
	for index, name := range storages {
		entries[1+len(streams)+index].name = name
	}
	chain := func(members []int) uint32 {
		for index := 0; index+1 < len(members); index++ {
			entries[members[index]].right = uint32(members[index+1])
		}
		if len(members) > 0 {
			return uint32(members[0])
		}
		return sectorFree
	}
	var rootMembers []int
	storageMembers := map[string][]int{}
	for index, stream := range streams {
		if stream.storage == "" {
			rootMembers = append(rootMembers, 1+index)
		} else {
			storageMembers[stream.storage] = append(storageMembers[stream.storage], 1+index)
		}
	}
	for _, storage := range storages {
		rootMembers = append(rootMembers, storageEntryIndex(storage))
	}
	for _, storage := range storages {
		entries[storageEntryIndex(storage)].child = chain(storageMembers[storage])
	}
	entries[0].child = chain(rootMembers)

	directoryFirst := next
	next += directorySectors
	miniFatFirst := uint32(sectorEnd)
	if miniFatSectors > 0 {
		miniFatFirst = uint32(next)
	}
	next += miniFatSectors
	miniContainerFirst := uint32(sectorEnd)
	if miniContainerSectors > 0 {
		miniContainerFirst = uint32(next)
	}
	next += miniContainerSectors

	miniFat := make([]uint32, max(miniFatSectors*entriesPerSector, 1))
	for index := range miniFat {
		miniFat[index] = sectorFree
	}
	mini := make([]byte, miniStreamLength)
	miniNext := 0
	for _, index := range miniIndexes {
		count := sectorsFor(len(data[index]), 64)
		entries[1+index].start = uint32(miniNext)
		for part := 0; part < count; part++ {
			if part+1 < count {
				miniFat[miniNext+part] = uint32(miniNext + part + 1)
			} else {
				miniFat[miniNext+part] = sectorEnd
			}
		}
		copy(mini[miniNext*64:], data[index])
		miniNext += count
	}
	if miniContainerSectors > 0 {
		var containerOrder []int
		if options.interleaveSectors {
			containerOrder = interleavedOrder(int(miniContainerFirst), miniContainerSectors)
		}
		for index := 0; index < miniContainerSectors; index++ {
			sector := int(miniContainerFirst) + index
			following := sector + 1
			if containerOrder != nil {
				sector = containerOrder[index]
				if index+1 < miniContainerSectors {
					following = containerOrder[index+1]
				}
			}
			if index+1 < miniContainerSectors {
				fat[sector] = uint32(following)
			} else {
				fat[sector] = sectorEnd
			}
			copy(image[sector*sectorSize:], mini[index*sectorSize:min(len(mini), (index+1)*sectorSize)])
		}
		if containerOrder != nil {
			entries[0].start = uint32(containerOrder[0])
		} else {
			entries[0].start = miniContainerFirst
		}
	}
	for index := 0; index < miniFatSectors; index++ {
		sector := int(miniFatFirst) + index
		if index+1 < miniFatSectors {
			fat[sector] = uint32(sector + 1)
		} else {
			fat[sector] = sectorEnd
		}
		for item := 0; item < entriesPerSector; item++ {
			value := uint32(sectorFree)
			if position := index*entriesPerSector + item; position < len(miniFat) {
				value = miniFat[position]
			}
			le.PutUint32(image[sector*sectorSize+item*4:], value)
		}
	}
	usedEnd := 0
	for _, index := range regularIndexes {
		entries[1+index].start = place(data[index], options.reverseSectors)
		remainder := len(data[index]) % sectorSize
		if remainder == 0 {
			remainder = sectorSize
		}
		usedEnd = (next-1)*sectorSize + remainder
	}
	directory := directoryBuffer(entries, sectorSize)
	for index := 0; index < directorySectors; index++ {
		sector := directoryFirst + index
		if index+1 < directorySectors {
			fat[sector] = uint32(sector + 1)
		} else {
			fat[sector] = sectorEnd
		}
		copy(image[sector*sectorSize:], directory[index*sectorSize:(index+1)*sectorSize])
	}

	for index, value := range fat {
		le.PutUint32(image[index/entriesPerSector*sectorSize+index%entriesPerSector*4:], value)
	}

	header := make([]byte, sectorSize)
	copy(header, []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1})
	le.PutUint16(header[24:], 0x003e)
	le.PutUint16(header[26:], uint16(version))
	le.PutUint16(header[28:], 0xfffe)
	if version == 3 {
		le.PutUint16(header[30:], 9)
	} else {
		le.PutUint16(header[30:], 12)
		le.PutUint32(header[40:], uint32(directorySectors))
	}
	le.PutUint16(header[32:], 6)
	le.PutUint32(header[44:], uint32(fatSectors))
	le.PutUint32(header[48:], uint32(directoryFirst))
	le.PutUint32(header[56:], 4096)
	le.PutUint32(header[60:], miniFatFirst)
	le.PutUint32(header[64:], uint32(miniFatSectors))
	le.PutUint32(header[68:], difatFirst)
	le.PutUint32(header[72:], uint32(difatSectors))
	for index := 0; index < 109; index++ {
		value := uint32(sectorFree)
		if index < fatSectors {
			value = uint32(fatFirst + index)
		}
		le.PutUint32(header[76+index*4:], value)
	}
	for index := 0; index < difatSectors; index++ {
		sector := int(difatFirst) + index
		for item := 0; item < entriesPerSector-1; item++ {
			fatIndex := 109 + index*(entriesPerSector-1) + item
			value := uint32(sectorFree)
			if fatIndex < fatSectors {
				value = uint32(fatFirst + fatIndex)
			}
			le.PutUint32(image[sector*sectorSize+item*4:], value)
		}
		following := uint32(sectorEnd)
		if index+1 < difatSectors {
			following = uint32(sector + 1)
		}
		le.PutUint32(image[sector*sectorSize+sectorSize-4:], following)
	}
	file := append(header, image...)
	if options.truncateLastSect && len(regularIndexes) > 0 {
		return file[:sectorSize+usedEnd]
	}
	return file
}

func buildXls(spec xlsSpec, options cfbOptions) []byte {
	return buildCfb([]cfbStreamSpec{{name: "Workbook", data: buildWorkbookStream(spec)}}, options)
}

type cfbLayoutInfo struct {
	sectorSize     int
	fatSectors     []uint32
	directoryStart uint32
}

func cfbLayout(file []byte) cfbLayoutInfo {
	layout := cfbLayoutInfo{sectorSize: 1 << le.Uint16(file[30:]), directoryStart: le.Uint32(file[48:])}
	count := int(le.Uint32(file[44:]))
	for index := 0; index < min(count, 109); index++ {
		layout.fatSectors = append(layout.fatSectors, le.Uint32(file[76+index*4:]))
	}
	return layout
}

func patchUint32(file []byte, offset int, value uint32) []byte {
	copied := append([]byte{}, file...)
	le.PutUint32(copied[offset:], value)
	return copied
}

func patchUint16(file []byte, offset int, value uint16) []byte {
	copied := append([]byte{}, file...)
	le.PutUint16(copied[offset:], value)
	return copied
}

func simpleXls(records [][]byte, spec xlsSpec) []byte {
	spec.sheets = []xlsSheetSpec{{name: "Data", records: records}}
	return buildXls(spec, cfbOptions{})
}
