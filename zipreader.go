package xlsx

import (
	"bufio"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

const (
	maxZipEntries         = 20000
	maxZipNameBytes       = 1024
	zipDirectoryBlock     = 32768
	zipInflateBlock       = 32768
	maxEOCDSearch         = 22 + 65535
	eocdSignature         = 0x06054b50
	zip64LocatorSignature = 0x07064b50
	zip64EOCDSignature    = 0x06064b50
	centralSignature      = 0x02014b50
	localSignature        = 0x04034b50
	notZipMessage         = "The file is not a zip file. An .xlsx file is a zip file."
)

type zipEntry struct {
	name           string
	method         uint16
	encrypted      bool
	compressedSize uint64
	size           uint64
	crc            uint32
	headerOffset   uint64
	zip64          bool
	dataStart      uint64
}

type zipArchive struct {
	source  io.ReaderAt
	size    int64
	entries map[string]zipEntry
	budget  *inflateBudget

	order        []string
	duplicate    string
	hasDuplicate bool
	rawValidated bool
}

func readAtFull(source io.ReaderAt, offset int64, buffer []byte) error {
	count, err := source.ReadAt(buffer, offset)
	if count == len(buffer) {
		return nil
	}
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return readError(CodeBadZip, "The file ends before the end of a zip record")
	}
	return sourceError(err)
}

func sourceError(err error) error {
	var failure *ReadError
	if errors.As(err, &failure) {
		return failure
	}
	return readErrorCause(CodeIO, "Cannot read the file: "+err.Error(), err)
}

func checkedInt64(value uint64, what string) (int64, error) {
	if value > math.MaxInt64 {
		return 0, readError(CodeBadZip, "The zip file has an invalid "+what)
	}
	return int64(value), nil
}

type zipDirectory struct {
	entryCount uint64
	size       uint64
	offset     uint64
}

func locateZipDirectory(source io.ReaderAt, size int64) (zipDirectory, error) {
	tailLength := min(size, maxEOCDSearch)
	tailStart := size - tailLength
	tail := make([]byte, tailLength)
	if err := readAtFull(source, tailStart, tail); err != nil {
		return zipDirectory{}, err
	}
	for index := len(tail) - 22; index >= 0; index-- {
		if binary.LittleEndian.Uint32(tail[index:]) != eocdSignature {
			continue
		}
		commentLength := int(binary.LittleEndian.Uint16(tail[index+20:]))
		if index+22+commentLength > len(tail) {
			continue
		}
		directory := zipDirectory{
			entryCount: uint64(binary.LittleEndian.Uint16(tail[index+10:])),
			size:       uint64(binary.LittleEndian.Uint32(tail[index+12:])),
			offset:     uint64(binary.LittleEndian.Uint32(tail[index+16:])),
		}
		position := tailStart + int64(index)
		if position >= 20 {
			var locator [20]byte
			if err := readAtFull(source, position-20, locator[:]); err != nil {
				return zipDirectory{}, err
			}
			if binary.LittleEndian.Uint32(locator[:]) == zip64LocatorSignature {
				return readZip64Directory(source, binary.LittleEndian.Uint64(locator[8:]))
			}
		}
		return directory, nil
	}
	return zipDirectory{}, readError(CodeNotZip, notZipMessage)
}

func readZip64Directory(source io.ReaderAt, recordOffset uint64) (zipDirectory, error) {
	offset, err := checkedInt64(recordOffset, "Zip64 offset")
	if err != nil {
		return zipDirectory{}, err
	}
	var record [56]byte
	if err := readAtFull(source, offset, record[:]); err != nil {
		return zipDirectory{}, err
	}
	if binary.LittleEndian.Uint32(record[:]) != zip64EOCDSignature {
		return zipDirectory{}, readError(CodeBadZip, "The Zip64 end record is not valid")
	}
	return zipDirectory{
		entryCount: binary.LittleEndian.Uint64(record[32:]),
		size:       binary.LittleEndian.Uint64(record[40:]),
		offset:     binary.LittleEndian.Uint64(record[48:]),
	}, nil
}

func applyZip64Extra(extra []byte, entry *zipEntry, needsSize, needsCompressed, needsOffset bool) error {
	position := 0
	for position+4 <= len(extra) {
		id := binary.LittleEndian.Uint16(extra[position:])
		length := int(binary.LittleEndian.Uint16(extra[position+2:]))
		dataStart := position + 4
		if id != 1 {
			position = dataStart + length
			continue
		}
		cursor := dataStart
		dataEnd := min(dataStart+length, len(extra))
		fields := [3]struct {
			needed bool
			target *uint64
			what   string
		}{
			{needsSize, &entry.size, "Zip64 size"},
			{needsCompressed, &entry.compressedSize, "Zip64 size"},
			{needsOffset, &entry.headerOffset, "Zip64 offset"},
		}
		for _, field := range fields {
			if !field.needed || cursor+8 > dataEnd {
				continue
			}
			value := binary.LittleEndian.Uint64(extra[cursor:])
			if _, err := checkedInt64(value, field.what); err != nil {
				return err
			}
			*field.target = value
			cursor += 8
		}
		return nil
	}
	return nil
}

func directoryReadError(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return readError(CodeBadZip, "The zip directory is not complete")
	}
	return sourceError(err)
}

func openZipArchive(source io.ReaderAt, size int64) (*zipArchive, error) {
	if size < 22 {
		return nil, readError(CodeNotZip, notZipMessage)
	}
	var head [8]byte
	if err := readAtFull(source, 0, head[:]); err != nil {
		return nil, err
	}
	if head[0] != 'P' || head[1] != 'K' {
		return nil, readError(CodeNotZip, notZipMessage)
	}
	directory, err := locateZipDirectory(source, size)
	if err != nil {
		return nil, err
	}
	if directory.entryCount > maxZipEntries {
		return nil, readError(CodeLimit, fmt.Sprintf("The zip file has more than %d entries", maxZipEntries))
	}
	if directory.offset > uint64(size) || directory.size > uint64(size)-directory.offset {
		return nil, readError(CodeBadZip, "The zip directory is outside the file")
	}
	archive := &zipArchive{source: source, size: size}
	if err := archive.readEntries(directory); err != nil {
		return nil, err
	}
	return archive, nil
}

func (a *zipArchive) readEntries(directory zipDirectory) error {
	source := a.source
	section := io.NewSectionReader(source, int64(directory.offset), int64(directory.size))
	reader := bufio.NewReaderSize(section, zipDirectoryBlock)
	entries := make(map[string]zipEntry, min(directory.entryCount, 1024))
	order := make([]string, 0, min(directory.entryCount, 1024))
	var header [46]byte
	var extra []byte
	var name []byte
	for index := uint64(0); index < directory.entryCount; index++ {
		if _, err := io.ReadFull(reader, header[:]); err != nil {
			return directoryReadError(err)
		}
		if binary.LittleEndian.Uint32(header[:]) != centralSignature {
			return readError(CodeBadZip, "The zip directory is not valid")
		}
		nameLength := int(binary.LittleEndian.Uint16(header[28:]))
		extraLength := int(binary.LittleEndian.Uint16(header[30:]))
		commentLength := int(binary.LittleEndian.Uint16(header[32:]))
		if nameLength > maxZipNameBytes {
			if _, err := reader.Discard(nameLength + extraLength + commentLength); err != nil {
				return directoryReadError(err)
			}
			return readError(CodeLimit, fmt.Sprintf("A zip entry name is longer than %d bytes", maxZipNameBytes))
		}
		name = growBytes(name, nameLength)
		extra = growBytes(extra, extraLength)
		if _, err := io.ReadFull(reader, name); err != nil {
			return directoryReadError(err)
		}
		if _, err := io.ReadFull(reader, extra); err != nil {
			return directoryReadError(err)
		}
		if _, err := reader.Discard(commentLength); err != nil {
			return directoryReadError(err)
		}
		entry := zipEntry{
			method:         binary.LittleEndian.Uint16(header[10:]),
			encrypted:      binary.LittleEndian.Uint16(header[8:])&1 != 0,
			crc:            binary.LittleEndian.Uint32(header[16:]),
			compressedSize: uint64(binary.LittleEndian.Uint32(header[20:])),
			size:           uint64(binary.LittleEndian.Uint32(header[24:])),
			headerOffset:   uint64(binary.LittleEndian.Uint32(header[42:])),
		}
		needsSize := entry.size == 0xffffffff
		needsCompressed := entry.compressedSize == 0xffffffff
		needsOffset := entry.headerOffset == 0xffffffff
		entry.zip64 = needsSize || needsCompressed || needsOffset
		if extraLength > 0 && (needsSize || needsCompressed || needsOffset) {
			if err := applyZip64Extra(extra, &entry, needsSize, needsCompressed, needsOffset); err != nil {
				return err
			}
		}
		if nameLength > 0 && name[nameLength-1] == '/' {
			continue
		}
		entry.name = string(name)
		key := zipEntryKey(entry.name)
		if _, exists := entries[key]; exists {
			if !a.hasDuplicate {
				a.duplicate = entry.name
				a.hasDuplicate = true
			}
			continue
		}
		entries[key] = entry
		order = append(order, key)
	}
	a.entries = entries
	a.order = order
	return nil
}

func zipEntryKey(name string) string {
	if !utf8.ValidString(name) {
		name = replaceBadUTF8(name)
	}
	return jsToLower(name)
}

func growBytes(buffer []byte, length int) []byte {
	if cap(buffer) < length {
		return make([]byte, length)
	}
	return buffer[:length]
}

func (a *zipArchive) find(name string) (zipEntry, bool) {
	entry, found := a.entries[zipEntryKey(name)]
	return entry, found
}

type entryReader struct {
	name     string
	source   io.Reader
	inflater io.Closer
	closed   *atomic.Bool
	expected uint64
	total    uint64
	wantCRC  uint32
	crc      uint32
	budget   *inflateBudget
	err      error
}

func encryptedEntryMessage(name string) string {
	return fmt.Sprintf("The zip entry %s is encrypted. The reader cannot open it, with or without a password.", name)
}

func (a *zipArchive) open(entry zipEntry, closed *atomic.Bool) (*entryReader, error) {
	if entry.encrypted {
		return nil, readError(CodeEncrypted, encryptedEntryMessage(entry.name))
	}
	if entry.method != 0 && entry.method != 8 {
		return nil, readError(CodeUnsupported, fmt.Sprintf("The zip entry %s uses compression method %d. The reader supports only methods 0 and 8.", entry.name, entry.method))
	}
	reader := &entryReader{name: entry.name, closed: closed, expected: entry.size, wantCRC: entry.crc, budget: a.budget}
	if entry.compressedSize == 0 && entry.size == 0 {
		reader.source = strings.NewReader("")
		return reader, nil
	}
	if a.budget != nil && !a.budget.allows(entry.size) {
		return nil, a.budget.exceeded()
	}
	headerOffset, err := checkedInt64(entry.headerOffset, "Zip64 offset")
	if err != nil {
		return nil, err
	}
	var header [30]byte
	if err := readAtFull(a.source, headerOffset, header[:]); err != nil {
		return nil, err
	}
	if binary.LittleEndian.Uint32(header[:]) != localSignature {
		return nil, readError(CodeBadZip, fmt.Sprintf("The zip entry %s has an invalid header", entry.name))
	}
	dataStart := uint64(headerOffset) + 30 + uint64(binary.LittleEndian.Uint16(header[26:])) + uint64(binary.LittleEndian.Uint16(header[28:]))
	if dataStart > uint64(a.size) || entry.compressedSize > uint64(a.size)-dataStart {
		return nil, readError(CodeBadZip, fmt.Sprintf("The zip entry %s is larger than the file", entry.name))
	}
	if closed.Load() {
		return nil, readError(CodeClosed, "The workbook is closed")
	}
	section := io.NewSectionReader(a.source, int64(dataStart), int64(entry.compressedSize))
	if entry.method == 0 {
		reader.source = section
		return reader, nil
	}
	inflater := flate.NewReader(bufio.NewReaderSize(section, zipInflateBlock))
	reader.source = inflater
	reader.inflater = inflater
	return reader, nil
}

func (r *entryReader) Read(buffer []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	if r.closed.Load() {
		r.err = readError(CodeClosed, "The workbook is closed")
		return 0, r.err
	}
	count, err := r.source.Read(buffer)
	if count > 0 {
		r.total += uint64(count)
		r.crc = crc32.Update(r.crc, crc32.IEEETable, buffer[:count])
		if r.budget != nil && !r.budget.spend(count) {
			r.err = r.budget.exceeded()
			return 0, r.err
		}
		if r.total > r.expected {
			r.err = readError(CodeLimit, fmt.Sprintf("The zip entry %s is larger than its declared size of %d bytes", r.name, r.expected))
			return 0, r.err
		}
	}
	if err == nil {
		return count, nil
	}
	if errors.Is(err, io.EOF) {
		return count, r.finish()
	}
	var failure *ReadError
	switch {
	case r.closed.Load():
		r.err = readErrorCause(CodeClosed, "The workbook is closed", err)
	case errors.As(err, &failure):
		r.err = failure
	default:
		r.err = readErrorCause(CodeBadZip, fmt.Sprintf("The zip entry %s cannot be read: %s", r.name, err), err)
	}
	return count, r.err
}

func (r *entryReader) finish() error {
	switch {
	case r.total != r.expected:
		r.err = readError(CodeBadZip, fmt.Sprintf("The zip entry %s is smaller than its declared size", r.name))
	case r.crc != r.wantCRC:
		r.err = readError(CodeBadZip, fmt.Sprintf("The zip entry %s is damaged. Its CRC-32 check failed.", r.name))
	default:
		r.err = io.EOF
	}
	return r.err
}

func (r *entryReader) Close() error {
	if r.inflater == nil {
		return nil
	}
	err := r.inflater.Close()
	r.inflater = nil
	return err
}
