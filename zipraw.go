package xlsx

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync/atomic"
	"unicode/utf8"
)

const (
	zipRawBlockBytes     = 65536
	zipValidateBlockSize = 262144
	zipLocalHeaderBytes  = 30
)

func badUTF8Length(text string) int {
	lead := text[0]
	low, high := byte(0x80), byte(0xbf)
	need := 0
	switch {
	case lead >= 0xc2 && lead <= 0xdf:
		need = 1
	case lead >= 0xe0 && lead <= 0xef:
		need = 2
		if lead == 0xe0 {
			low = 0xa0
		} else if lead == 0xed {
			high = 0x9f
		}
	case lead >= 0xf0 && lead <= 0xf4:
		need = 3
		if lead == 0xf0 {
			low = 0x90
		} else if lead == 0xf4 {
			high = 0x8f
		}
	default:
		return 1
	}
	length := 1
	for ; need > 0 && length < len(text); need-- {
		if text[length] < low || text[length] > high {
			break
		}
		low, high = 0x80, 0xbf
		length++
	}
	return length
}

func replaceBadUTF8(name string) string {
	repaired := make([]byte, 0, len(name)+8)
	for index := 0; index < len(name); {
		character, size := utf8.DecodeRuneInString(name[index:])
		if character == utf8.RuneError && size == 1 {
			repaired = append(repaired, "\uFFFD"...)
			index += badUTF8Length(name[index:])
			continue
		}
		repaired = append(repaired, name[index:index+size]...)
		index += size
	}
	return string(repaired)
}

const shownNameUnits = 80

func jsonQuoteCutName(name string) string {
	name = replaceBadUTF8(name)
	units := 0
	for index, character := range name {
		width := 1
		if character > 0xFFFF {
			width = 2
		}
		if units+width > shownNameUnits {
			quoted := jsonQuoteName(name[:index])
			if units < shownNameUnits {
				high := 0xD800 + ((character - 0x10000) >> 10)
				quoted = quoted[:len(quoted)-1] + fmt.Sprintf("\\u%04x", high) + "\""
			}
			return quoted
		}
		units += width
	}
	return jsonQuoteName(name)
}

func jsonQuoteName(name string) string {
	if !utf8.ValidString(name) {
		name = replaceBadUTF8(name)
	}
	quoted := make([]byte, 0, len(name)+2)
	quoted = append(quoted, '"')
	for index := 0; index < len(name); index++ {
		character := name[index]
		switch {
		case character == '"':
			quoted = append(quoted, '\\', '"')
		case character == '\\':
			quoted = append(quoted, '\\', '\\')
		case character == '\b':
			quoted = append(quoted, '\\', 'b')
		case character == '\f':
			quoted = append(quoted, '\\', 'f')
		case character == '\n':
			quoted = append(quoted, '\\', 'n')
		case character == '\r':
			quoted = append(quoted, '\\', 'r')
		case character == '\t':
			quoted = append(quoted, '\\', 't')
		case character < 0x20:
			quoted = append(quoted, "\\u00"...)
			quoted = append(quoted, "0123456789abcdef"[character>>4], "0123456789abcdef"[character&15])
		default:
			quoted = append(quoted, character)
		}
	}
	return string(append(quoted, '"'))
}

func refuseUnsafeZipName(name string) error {
	if !utf8.ValidString(name) {
		return readError(CodeBadZip, fmt.Sprintf("The zip entry name %s is not valid UTF-8. Save the file again in Excel.", jsonQuoteCutName(name)))
	}
	length := len(name)
	segmentStart := 0
	for index := 0; index <= length; index++ {
		code := byte('/')
		if index < length {
			code = name[index]
		}
		if code < 32 || code == 127 || code == '\\' {
			return readError(CodeBadZip, fmt.Sprintf("The zip entry name %s has a backslash or a control character. A template cannot have this.", jsonQuoteName(name)))
		}
		if code != '/' {
			continue
		}
		segmentLength := index - segmentStart
		isLast := index == length
		if segmentLength == 0 && !(isLast && index > 0 && segmentStart == index) {
			return readError(CodeBadZip, fmt.Sprintf("The zip entry name %s is an absolute name or has an empty part. A template cannot have this.", jsonQuoteName(name)))
		}
		if segmentLength == 2 && name[segmentStart] == '.' && name[segmentStart+1] == '.' {
			return readError(CodeBadZip, fmt.Sprintf("The zip entry name %s has a \"..\" part. A template cannot have this.", jsonQuoteName(name)))
		}
		if segmentStart == 0 && segmentLength >= 2 && name[1] == ':' && isASCIILetter(name[0]) {
			return readError(CodeBadZip, fmt.Sprintf("The zip entry name %s is an absolute name. A template cannot have this.", jsonQuoteName(name)))
		}
		segmentStart = index + 1
	}
	return nil
}

type zipOverlapItem struct {
	offset uint64
	index  int
}

func (a *zipArchive) validateForRawCopy() error {
	a.rawValidated = false
	if a.hasDuplicate {
		return readError(CodeBadZip, fmt.Sprintf("The zip file has more than one entry named %s (names are not case sensitive). A template cannot have this.", a.duplicate))
	}
	count := len(a.order)
	sourceSize := uint64(a.size)
	items := make([]zipOverlapItem, count)
	var totalCompressed uint64
	for index, key := range a.order {
		entry := a.entries[key]
		if err := refuseUnsafeZipName(entry.name); err != nil {
			return err
		}
		if entry.encrypted {
			return readError(CodeEncrypted, encryptedEntryMessage(entry.name))
		}
		if entry.method != 0 && entry.method != 8 {
			return readError(CodeUnsupported, fmt.Sprintf("The zip entry %s uses compression method %d. A template can have only methods 0 and 8.", entry.name, entry.method))
		}
		if entry.zip64 {
			return readError(CodeUnsupported, fmt.Sprintf("The zip entry %s uses Zip64 values. A template cannot have this.", entry.name))
		}
		if entry.method == 0 && entry.size != entry.compressedSize {
			return readError(CodeBadZip, fmt.Sprintf("The zip entry %s is stored, but its size and its compressed size are not the same", entry.name))
		}
		totalCompressed += entry.compressedSize
		if totalCompressed > sourceSize {
			return readError(CodeBadZip, "The compressed sizes of the zip entries are larger than the file. The entries share bytes.")
		}
		if entry.headerOffset+zipLocalHeaderBytes > sourceSize {
			return readError(CodeBadZip, fmt.Sprintf("The zip entry %s starts after the end of the file", entry.name))
		}
		items[index] = zipOverlapItem{offset: entry.headerOffset, index: index}
	}
	slices.SortFunc(items, func(left, right zipOverlapItem) int {
		if left.offset != right.offset {
			if left.offset < right.offset {
				return -1
			}
			return 1
		}
		return left.index - right.index
	})
	var block []byte
	var blockStart uint64
	var previousEnd uint64
	for _, item := range items {
		key := a.order[item.index]
		entry := a.entries[key]
		start := item.offset
		if start < blockStart || start+zipLocalHeaderBytes > blockStart+uint64(len(block)) {
			length := min(uint64(zipValidateBlockSize), sourceSize-start)
			if uint64(cap(block)) < length {
				block = make([]byte, length)
			}
			block = block[:length]
			if err := readAtFull(a.source, int64(start), block); err != nil {
				return err
			}
			blockStart = start
		}
		header := block[start-blockStart : start-blockStart+zipLocalHeaderBytes]
		if binary.LittleEndian.Uint32(header) != localSignature {
			return readError(CodeBadZip, fmt.Sprintf("The zip entry %s has an invalid header", entry.name))
		}
		dataStart := start + zipLocalHeaderBytes + uint64(binary.LittleEndian.Uint16(header[26:])) + uint64(binary.LittleEndian.Uint16(header[28:]))
		dataEnd := dataStart + entry.compressedSize
		if dataEnd > sourceSize {
			return readError(CodeBadZip, fmt.Sprintf("The zip entry %s is larger than the file", entry.name))
		}
		if start < previousEnd {
			return readError(CodeBadZip, "Two zip entries share bytes of the file. A template cannot have this.")
		}
		previousEnd = dataEnd
		entry.dataStart = dataStart
		a.entries[key] = entry
	}
	a.rawValidated = true
	return nil
}

func (a *zipArchive) entryList() []zipEntry {
	list := make([]zipEntry, len(a.order))
	for index, key := range a.order {
		list[index] = a.entries[key]
	}
	return list
}

var errRawNotValidated = errors.New("rawChunks needs validateForRawCopy to finish first")

var errRawForeignEntry = errors.New("rawChunks needs an entry of this archive")

func (a *zipArchive) rawChunks(entry zipEntry, closed *atomic.Bool, yield func(chunk []byte) error) error {
	if !a.rawValidated {
		return errRawNotValidated
	}
	if entry.encrypted {
		return readError(CodeEncrypted, encryptedEntryMessage(entry.name))
	}
	if entry.method != 0 && entry.method != 8 {
		return readError(CodeUnsupported, fmt.Sprintf("The zip entry %s uses compression method %d. The reader supports only methods 0 and 8.", entry.name, entry.method))
	}
	if entry.compressedSize == 0 {
		return nil
	}
	if entry.dataStart == 0 {
		return errRawForeignEntry
	}
	if entry.dataStart > uint64(a.size) || entry.compressedSize > uint64(a.size)-entry.dataStart {
		return readError(CodeBadZip, fmt.Sprintf("The zip entry %s is larger than the file", entry.name))
	}
	buffer := make([]byte, min(entry.compressedSize, zipRawBlockBytes))
	position := entry.dataStart
	end := entry.dataStart + entry.compressedSize
	for position < end {
		if closed.Load() {
			return readError(CodeClosed, "The workbook is closed")
		}
		length := min(uint64(len(buffer)), end-position)
		chunk := buffer[:length]
		if err := a.readRawBlock(entry.name, int64(position), chunk, closed); err != nil {
			return err
		}
		position += length
		if err := yield(chunk); err != nil {
			return err
		}
	}
	if closed.Load() {
		return readError(CodeClosed, "The workbook is closed")
	}
	return nil
}

func (a *zipArchive) readRawBlock(name string, offset int64, chunk []byte, closed *atomic.Bool) error {
	count, err := a.source.ReadAt(chunk, offset)
	if count == len(chunk) {
		return nil
	}
	var failure *ReadError
	switch {
	case errors.As(err, &failure):
		return failure
	case err == nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		return readError(CodeBadZip, "The file ends before the end of a zip entry")
	case closed.Load():
		return readErrorCause(CodeClosed, "The workbook is closed", err)
	}
	return readErrorCause(CodeBadZip, "The zip entry "+name+" cannot be read: "+err.Error(), err)
}
