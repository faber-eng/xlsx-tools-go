package xlsx

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

const (
	cfbHeaderBytes         = 512
	cfbMaxFATSectors       = 65536
	cfbMaxDirectoryEntries = 65536
	cfbMiniStreamCutoff    = 4096
	cfbResidentFATBytes    = 8 * 1024 * 1024
	cfbHeaderDIFATEntries  = 109
	cfbDirectoryEntryBytes = 128
	cfbMiniSectorBytes     = 64
	cfbMaxRegularSector    = 0xfffffffa
	cfbEndOfChain          = 0xfffffffe
	cfbNoStream            = 0xffffffff
	cfbMaxSafeInteger      = 1 << 53
	readBlockBytes         = 65536

	cfbTypeStream = 2
	cfbTypeRoot   = 5

	nameOther            = 0
	nameWorkbook         = 1
	nameBook             = 2
	nameEncryptedPackage = 3
	nameEncryptionInfo   = 4

	maxDirectoryNameBytes   = 64
	minDirectoryNameChars   = 4
	maxDirectoryNameChars   = 16
	cfbVersion3             = 3
	cfbVersion4             = 4
	cfbSectorShiftVersion3  = 9
	cfbSectorShiftVersion4  = 12
	cfbMiniSectorShift      = 6
	cfbByteOrderMark        = 0xfffe
	cfbMaxMiniSectorsNeeded = (cfbMiniStreamCutoff + cfbMiniSectorBytes - 1) / cfbMiniSectorBytes
)

var errStreamDone = errors.New("xlsx: the stream pass is complete")

type cfbStream struct {
	name        string
	size        uint64
	startSector uint32
	mini        bool
}

type compoundFile struct {
	source        io.ReaderAt
	size          int64
	closed        *atomic.Bool
	sectorSize    int
	sectorCount   int64
	fatSectors    []uint32
	fatTable      []byte
	fatCache      []byte
	fatCacheIndex int
	miniFatStart  uint32
	miniFatCount  uint32
	rootStart     uint32
	rootSize      uint64
	workbook      cfbStream
	encryption    *encryptionStreams

	mutex           sync.Mutex
	workbookSectors []uint32
	workbookListed  bool
	miniData        []byte
	miniLoaded      bool
}

func badXLS(message string) *ReadError {
	return readError(CodeBadXLS, message)
}

func sectorText(sector uint32) string {
	if sector > cfbMaxRegularSector {
		return fmt.Sprintf("0x%08X", sector)
	}
	return fmt.Sprintf("%d", sector)
}

func sectorError(sector uint32) *ReadError {
	return badXLS(fmt.Sprintf("The compound file refers to sector %s, which is outside the file.", sectorText(sector)))
}

func loopError(chain string) *ReadError {
	return badXLS(fmt.Sprintf("The compound file has a loop in the %s chain.", chain))
}

func headerError(reason string) *ReadError {
	return badXLS(fmt.Sprintf("The compound file header is not valid: %s.", reason))
}

func shortChainError(chain string) *ReadError {
	return badXLS(fmt.Sprintf("The compound file has a %s chain that ends too early.", chain))
}

func shortStreamError(stream cfbStream) *ReadError {
	return badXLS(fmt.Sprintf("The stream %s ends before its declared size of %d bytes.", stream.name, stream.size))
}

func closedError() *ReadError {
	return readError(CodeClosed, "The workbook is closed")
}

type visitedSet []byte

func newVisitedSet(count int64) visitedSet {
	return make(visitedSet, (count+7)>>3)
}

func (v visitedSet) seen(index uint32) bool {
	return v[index>>3]&(1<<(index&7)) != 0
}

func (v visitedSet) mark(index uint32, chain string) error {
	if v.seen(index) {
		return loopError(chain)
	}
	v[index>>3] |= 1 << (index & 7)
	return nil
}

func (c *compoundFile) readAt(target []byte, position int64, sector int64) error {
	if c.closed != nil && c.closed.Load() {
		return closedError()
	}
	count, err := c.source.ReadAt(target, position)
	if count == len(target) {
		return nil
	}
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return badXLS(fmt.Sprintf("The compound file ends inside sector %d.", max(sector, 0)))
	}
	if c.closed != nil && c.closed.Load() {
		return closedError()
	}
	return readErrorCause(CodeIO, "Cannot read the file: "+err.Error(), err)
}

func (c *compoundFile) readSector(target []byte, sector uint32) error {
	clear(target)
	position := (int64(sector) + 1) * int64(c.sectorSize)
	length := min(int64(c.sectorSize), c.size-position)
	if length <= 0 {
		return nil
	}
	return c.readAt(target[:length], position, int64(sector))
}

func openCompoundFile(source io.ReaderAt, size int64, closed *atomic.Bool) (*compoundFile, error) {
	return openCompoundFileWithFAT(source, size, closed, cfbResidentFATBytes)
}

func openCompoundFileWithFAT(source io.ReaderAt, size int64, closed *atomic.Bool, residentFATBytes int) (*compoundFile, error) {
	if size < cfbHeaderBytes {
		return nil, badXLS("The compound file is too small. Its header needs 512 bytes.")
	}
	c := &compoundFile{source: source, size: size, closed: closed, fatCacheIndex: -1}
	header := make([]byte, cfbHeaderBytes)
	if err := c.readAt(header, 0, -1); err != nil {
		return nil, err
	}
	version := int(binary.LittleEndian.Uint16(header[26:]))
	if version != cfbVersion3 && version != cfbVersion4 {
		return nil, headerError(fmt.Sprintf("the version %d is not 3 or 4", version))
	}
	if binary.LittleEndian.Uint16(header[28:]) != cfbByteOrderMark {
		return nil, headerError("the byte order mark is not FFFE")
	}
	shift := int(binary.LittleEndian.Uint16(header[30:]))
	expectedShift := cfbSectorShiftVersion3
	if version == cfbVersion4 {
		expectedShift = cfbSectorShiftVersion4
	}
	if shift != expectedShift {
		return nil, headerError("the sector size is not 512 or 4096 bytes")
	}
	if binary.LittleEndian.Uint16(header[32:]) != cfbMiniSectorShift {
		return nil, headerError("the mini sector size is not 64 bytes")
	}
	if binary.LittleEndian.Uint32(header[56:]) != cfbMiniStreamCutoff {
		return nil, headerError("the mini stream cutoff is not 4096 bytes")
	}
	c.sectorSize = 1 << shift
	sectorSize := int64(c.sectorSize)
	if size > sectorSize {
		c.sectorCount = (size - sectorSize + sectorSize - 1) / sectorSize
	}

	fatCount := int64(binary.LittleEndian.Uint32(header[44:]))
	if fatCount > cfbMaxFATSectors {
		return nil, readError(CodeLimit, fmt.Sprintf("The compound file has more than %d FAT sectors.", cfbMaxFATSectors))
	}
	if fatCount > c.sectorCount {
		return nil, badXLS(fmt.Sprintf("The compound file declares %d FAT sectors, but it has only %d.", fatCount, c.sectorCount))
	}
	directoryStart := binary.LittleEndian.Uint32(header[48:])
	if int64(directoryStart) >= c.sectorCount {
		return nil, sectorError(directoryStart)
	}
	c.miniFatStart = binary.LittleEndian.Uint32(header[60:])
	c.miniFatCount = uint32(min(int64(binary.LittleEndian.Uint32(header[64:])), c.sectorCount))
	if c.miniFatCount > 0 && int64(c.miniFatStart) >= c.sectorCount {
		return nil, sectorError(c.miniFatStart)
	}
	difatStart := binary.LittleEndian.Uint32(header[68:])
	difatCount := int64(binary.LittleEndian.Uint32(header[72:]))
	if difatCount > c.sectorCount {
		return nil, headerError("the DIFAT sector count is larger than the file")
	}

	fatSectors, err := c.readFATSectorList(header, fatCount, difatStart, difatCount)
	if err != nil {
		return nil, err
	}
	c.fatSectors = fatSectors
	if err := c.loadResidentFAT(residentFATBytes); err != nil {
		return nil, err
	}
	if err := c.scanDirectory(directoryStart, version); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *compoundFile) readFATSectorList(header []byte, fatCount int64, difatStart uint32, difatCount int64) ([]uint32, error) {
	fatSectors := make([]uint32, fatCount)
	collected := int64(0)
	fromHeader := min(cfbHeaderDIFATEntries, fatCount)
	for ; collected < fromHeader; collected++ {
		sector := binary.LittleEndian.Uint32(header[76+collected*4:])
		if int64(sector) >= c.sectorCount {
			return nil, sectorError(sector)
		}
		fatSectors[collected] = sector
	}
	if collected == fatCount {
		return fatSectors, nil
	}
	visited := newVisitedSet(c.sectorCount)
	sectorBuffer := make([]byte, c.sectorSize)
	entriesPerSector := int64(c.sectorSize>>2) - 1
	difatSector := difatStart
	visits := int64(0)
	for collected < fatCount {
		if difatSector == cfbEndOfChain {
			return nil, badXLS(fmt.Sprintf("The compound file declares %d FAT sectors, but it has only %d.", fatCount, collected))
		}
		if visits >= difatCount {
			return nil, loopError("DIFAT")
		}
		if int64(difatSector) >= c.sectorCount {
			return nil, sectorError(difatSector)
		}
		if err := visited.mark(difatSector, "DIFAT"); err != nil {
			return nil, err
		}
		visits++
		if err := c.readSector(sectorBuffer, difatSector); err != nil {
			return nil, err
		}
		for index := int64(0); index < entriesPerSector && collected < fatCount; index++ {
			sector := binary.LittleEndian.Uint32(sectorBuffer[index*4:])
			if int64(sector) >= c.sectorCount {
				return nil, sectorError(sector)
			}
			fatSectors[collected] = sector
			collected++
		}
		difatSector = binary.LittleEndian.Uint32(sectorBuffer[c.sectorSize-4:])
	}
	return fatSectors, nil
}

func (c *compoundFile) loadResidentFAT(limit int) error {
	bytes := len(c.fatSectors) * c.sectorSize
	if bytes == 0 || bytes > limit {
		return nil
	}
	table := make([]byte, bytes)
	maxRun := max(1, readBlockBytes/c.sectorSize)
	for index := 0; index < len(c.fatSectors); {
		first := c.fatSectors[index]
		run := 1
		for run < maxRun && index+run < len(c.fatSectors) && c.fatSectors[index+run] == first+uint32(run) {
			run++
		}
		position := (int64(first) + 1) * int64(c.sectorSize)
		length := min(int64(run*c.sectorSize), c.size-position)
		if length > 0 {
			target := table[index*c.sectorSize : index*c.sectorSize+int(length)]
			if err := c.readAt(target, position, int64(first)); err != nil {
				return err
			}
		}
		index += run
	}
	c.fatTable = table
	return nil
}

func (c *compoundFile) next(sector uint32) (uint32, error) {
	if c.fatTable != nil {
		if int64(sector)*4 >= int64(len(c.fatTable)) {
			return 0, sectorError(sector)
		}
		return binary.LittleEndian.Uint32(c.fatTable[int64(sector)*4:]), nil
	}
	entriesPerSector := uint32(c.sectorSize >> 2)
	fatIndex := int(sector / entriesPerSector)
	if fatIndex >= len(c.fatSectors) {
		return 0, sectorError(sector)
	}
	if c.fatCacheIndex != fatIndex || c.fatCache == nil {
		if c.fatCache == nil {
			c.fatCache = make([]byte, c.sectorSize)
		}
		if err := c.readSector(c.fatCache, c.fatSectors[fatIndex]); err != nil {
			c.fatCacheIndex = -1
			return 0, err
		}
		c.fatCacheIndex = fatIndex
	}
	return binary.LittleEndian.Uint32(c.fatCache[(sector-uint32(fatIndex)*entriesPerSector)*4:]), nil
}

type directoryTable struct {
	types    []byte
	kinds    []byte
	lefts    []uint32
	rights   []uint32
	children []uint32
	starts   []uint32
	sizes    []uint64
}

func nameKind(entry []byte) byte {
	nameBytes := int(binary.LittleEndian.Uint16(entry[64:]))
	if nameBytes < 2 || nameBytes > maxDirectoryNameBytes {
		return nameOther
	}
	characters := (nameBytes >> 1) - 1
	if characters < minDirectoryNameChars || characters > maxDirectoryNameChars {
		return nameOther
	}
	var text [maxDirectoryNameChars]byte
	for index := 0; index < characters; index++ {
		unit := binary.LittleEndian.Uint16(entry[index*2:])
		if unit > 127 {
			return nameOther
		}
		character := byte(unit)
		if character >= 'A' && character <= 'Z' {
			character |= 32
		}
		text[index] = character
	}
	switch string(text[:characters]) {
	case "workbook":
		return nameWorkbook
	case "book":
		return nameBook
	case "encryptedpackage":
		return nameEncryptedPackage
	case "encryptioninfo":
		return nameEncryptionInfo
	}
	return nameOther
}

func (t *directoryTable) add(entry []byte, version int) error {
	if len(t.types) >= cfbMaxDirectoryEntries {
		return readError(CodeLimit, fmt.Sprintf("The compound file has more than %d directory entries.", cfbMaxDirectoryEntries))
	}
	entryType := entry[66]
	kind := byte(nameOther)
	if entryType == cfbTypeStream {
		kind = nameKind(entry)
	}
	t.types = append(t.types, entryType)
	t.kinds = append(t.kinds, kind)
	t.lefts = append(t.lefts, binary.LittleEndian.Uint32(entry[68:]))
	t.rights = append(t.rights, binary.LittleEndian.Uint32(entry[72:]))
	t.children = append(t.children, binary.LittleEndian.Uint32(entry[76:]))
	t.starts = append(t.starts, binary.LittleEndian.Uint32(entry[116:]))
	low := uint64(binary.LittleEndian.Uint32(entry[120:]))
	if version == cfbVersion3 {
		t.sizes = append(t.sizes, low)
		return nil
	}
	high := uint64(binary.LittleEndian.Uint32(entry[124:]))
	if high > 0x1fffff {
		t.sizes = append(t.sizes, cfbMaxSafeInteger)
		return nil
	}
	t.sizes = append(t.sizes, high<<32|low)
	return nil
}

func (c *compoundFile) scanDirectory(firstSector uint32, version int) error {
	var table directoryTable
	visited := newVisitedSet(c.sectorCount)
	sectorBuffer := make([]byte, c.sectorSize)
	entriesPerSector := c.sectorSize / cfbDirectoryEntryBytes
	sector := firstSector
	for {
		if int64(sector) >= c.sectorCount {
			return sectorError(sector)
		}
		if err := visited.mark(sector, "directory"); err != nil {
			return err
		}
		if err := c.readSector(sectorBuffer, sector); err != nil {
			return err
		}
		for index := 0; index < entriesPerSector; index++ {
			if err := table.add(sectorBuffer[index*cfbDirectoryEntryBytes:(index+1)*cfbDirectoryEntryBytes], version); err != nil {
				return err
			}
		}
		following, err := c.next(sector)
		if err != nil {
			return err
		}
		if following == cfbEndOfChain {
			break
		}
		if int64(following) >= c.sectorCount {
			return sectorError(following)
		}
		sector = following
	}
	if table.types[0] != cfbTypeRoot {
		return headerError("the first directory entry is not the root")
	}

	limit := uint64(c.sectorCount) * uint64(c.sectorSize)
	rootSize := table.sizes[0]
	if rootSize > limit {
		return badXLS(fmt.Sprintf("The stream Root Entry declares %d bytes, more than the file can hold.", rootSize))
	}

	count := len(table.types)
	seen := newVisitedSet(int64(count))
	var stack []uint32
	if table.children[0] != cfbNoStream {
		stack = append(stack, table.children[0])
	}
	workbook, book := -1, -1
	info, encryptedPackage := -1, -1
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if int64(id) >= int64(count) {
			return badXLS(fmt.Sprintf("The compound file directory refers to entry %d, which does not exist.", id))
		}
		if err := seen.mark(id, "directory"); err != nil {
			return err
		}
		switch kind := table.kinds[id]; {
		case kind == nameWorkbook && workbook == -1:
			workbook = int(id)
		case kind == nameBook && book == -1:
			book = int(id)
		case kind == nameEncryptionInfo && info == -1:
			info = int(id)
		case kind == nameEncryptedPackage && encryptedPackage == -1:
			encryptedPackage = int(id)
		}
		if table.lefts[id] != cfbNoStream {
			stack = append(stack, table.lefts[id])
		}
		if table.rights[id] != cfbNoStream {
			stack = append(stack, table.rights[id])
		}
	}
	streamOf := func(id int, name string) (cfbStream, error) {
		size := table.sizes[id]
		if size > limit {
			return cfbStream{}, badXLS(fmt.Sprintf("The stream %s declares %d bytes, more than the file can hold.", name, size))
		}
		return cfbStream{name: name, size: size, startSector: table.starts[id], mini: size < cfbMiniStreamCutoff}, nil
	}
	c.rootStart = table.starts[0]
	c.rootSize = rootSize
	var err error
	switch {
	case workbook != -1:
		c.workbook, err = streamOf(workbook, biffStreamName)
	case info != -1 && encryptedPackage != -1:
		streams := &encryptionStreams{}
		if streams.info, err = streamOf(info, "EncryptionInfo"); err != nil {
			return err
		}
		streams.encryptedPackage, err = streamOf(encryptedPackage, "EncryptedPackage")
		c.encryption = streams
	case info != -1 || encryptedPackage != -1:
		return damagedEncryption()
	case book != -1:
		return readError(CodeUnsupported, "The file is an Excel 5.0 or 95 workbook (BIFF5). The reader opens only Excel 97-2003 .xls files (BIFF8). Open the file in Excel and save it as .xlsx.")
	default:
		return readError(CodeMissingPart, "The compound file has no Workbook stream. It is not an .xls file.")
	}
	return err
}

func (c *compoundFile) chainSectors(start uint32, count int64, chain string, stream bool, upToCount bool) ([]uint32, error) {
	sectors := make([]uint32, count)
	if count == 0 {
		return sectors, nil
	}
	visited := newVisitedSet(c.sectorCount)
	sector := start
	for index := int64(0); index < count; index++ {
		if int64(sector) >= c.sectorCount {
			return nil, sectorError(sector)
		}
		if err := visited.mark(sector, chain); err != nil {
			return nil, err
		}
		sectors[index] = sector
		following, err := c.next(sector)
		if err != nil {
			return nil, err
		}
		if index+1 < count {
			if following == cfbEndOfChain {
				if upToCount {
					return sectors[:index+1], nil
				}
				if stream {
					return nil, shortStreamError(c.workbook)
				}
				return nil, shortChainError(chain)
			}
			sector = following
		}
	}
	return sectors, nil
}

func (c *compoundFile) cachedWorkbookSectors() ([]uint32, error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.workbookListed {
		return c.workbookSectors, nil
	}
	count := int64((c.workbook.size + uint64(c.sectorSize) - 1) / uint64(c.sectorSize))
	sectors, err := c.chainSectors(c.workbook.startSector, count, "Workbook", true, false)
	if err != nil {
		return nil, err
	}
	c.workbookSectors = sectors
	c.workbookListed = true
	return sectors, nil
}

func (c *compoundFile) cachedMini() ([]byte, error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.miniLoaded {
		return c.miniData, nil
	}
	data, err := c.readMini(c.workbook)
	if err != nil {
		return nil, err
	}
	c.miniData = data
	c.miniLoaded = true
	return data, nil
}

func (c *compoundFile) readMini(stream cfbStream) ([]byte, error) {
	perFATSector := uint64(c.sectorSize >> 2)
	miniSectorsInStream := c.rootSize / cfbMiniSectorBytes
	needed := int((stream.size + cfbMiniSectorBytes - 1) / cfbMiniSectorBytes)
	miniFATSectors, err := c.chainSectors(c.miniFatStart, int64(c.miniFatCount), "MiniFAT", false, true)
	if err != nil {
		return nil, err
	}
	miniFATEntries := uint64(len(miniFATSectors)) * perFATSector
	var chain [cfbMaxMiniSectorsNeeded]uint32
	table := make([]byte, c.sectorSize)
	tableIndex := int64(-1)
	mini := stream.startSector
	lastRootIndex := uint64(0)
	for index := 0; index < needed; index++ {
		if uint64(mini) >= miniFATEntries || uint64(mini) >= miniSectorsInStream {
			return nil, sectorError(mini)
		}
		for before := 0; before < index; before++ {
			if chain[before] == mini {
				return nil, loopError("mini stream")
			}
		}
		chain[index] = mini
		rootIndex := uint64(mini) * cfbMiniSectorBytes / uint64(c.sectorSize)
		lastRootIndex = max(lastRootIndex, rootIndex)
		fatIndex := int64(uint64(mini) / perFATSector)
		if tableIndex != fatIndex {
			if err := c.readSector(table, miniFATSectors[fatIndex]); err != nil {
				return nil, err
			}
			tableIndex = fatIndex
		}
		following := binary.LittleEndian.Uint32(table[(uint64(mini)%perFATSector)*4:])
		if index < needed-1 {
			if following == cfbEndOfChain {
				return nil, shortStreamError(stream)
			}
			mini = following
		}
	}
	rootSectors, err := c.chainSectors(c.rootStart, int64(lastRootIndex)+1, "mini stream", false, false)
	if err != nil {
		return nil, err
	}
	data := make([]byte, stream.size)
	for index := 0; index < needed; index++ {
		rootOffset := uint64(chain[index]) * cfbMiniSectorBytes
		sector := rootSectors[rootOffset/uint64(c.sectorSize)]
		length := min(cfbMiniSectorBytes, int(stream.size)-index*cfbMiniSectorBytes)
		part := data[index*cfbMiniSectorBytes : index*cfbMiniSectorBytes+length]
		position := (int64(sector)+1)*int64(c.sectorSize) + int64(rootOffset%uint64(c.sectorSize))
		if err := c.readAt(part, position, int64(sector)); err != nil {
			return nil, err
		}
	}
	return data, nil
}

func (c *compoundFile) readStream(offset, end int64, budget *readBudget, deliver func(chunk []byte) error) error {
	stream := c.workbook
	limit := min(end, int64(stream.size))
	if offset >= limit {
		return nil
	}
	if c.closed != nil && c.closed.Load() {
		return closedError()
	}
	if stream.mini {
		data, err := c.cachedMini()
		if err != nil {
			return err
		}
		piece := data[offset:limit]
		if err := budget.spend(len(piece)); err != nil {
			return err
		}
		return deliver(piece)
	}
	sectorSize := int64(c.sectorSize)
	sectors, err := c.cachedWorkbookSectors()
	if err != nil {
		return err
	}
	maxRunSectors := max(1, readBlockBytes/sectorSize)
	index := offset / sectorSize
	remaining := limit - index*sectorSize
	intra := offset - index*sectorSize
	var block []byte
	for remaining > 0 {
		first := sectors[index]
		count := int64(1)
		for count < maxRunSectors && count*sectorSize < remaining && index+count < int64(len(sectors)) && int64(sectors[index+count]) == int64(first)+count {
			count++
		}
		if c.closed != nil && c.closed.Load() {
			return closedError()
		}
		take := min(count*sectorSize, remaining)
		position := (int64(first) + 1) * sectorSize
		if block == nil {
			block = make([]byte, min(int64(readBlockBytes), int64(stream.size)))
		}
		data := block[:take]
		if err := c.readAt(data, position, int64(first)); err != nil {
			return err
		}
		piece := data[intra:]
		intra = 0
		remaining -= take
		index += count
		if err := budget.spend(len(piece)); err != nil {
			return err
		}
		if err := deliver(piece); err != nil {
			return err
		}
	}
	return nil
}
