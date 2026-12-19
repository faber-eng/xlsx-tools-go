package xlsx

import (
	"archive/zip"
	"fmt"
	"io"
	"sync/atomic"
)

const (
	zipFlagDataDescriptor = 0x8
	zipFlagUTF8Name       = 0x800
	zipVersionDefault     = 20
)

func zipNameFlags(name string) uint16 {
	flags := uint16(zipFlagDataDescriptor)
	for index := 0; index < len(name); index++ {
		if name[index] > 0x7f {
			return flags | zipFlagUTF8Name
		}
	}
	return flags
}

type rawZipEntry struct {
	writer         io.Writer
	name           string
	compressedSize uint64
	pushed         uint64
}

func newRawZipEntry(archive *zip.Writer, name string, method uint16, crc uint32, size, compressedSize uint64) (*rawZipEntry, error) {
	if method != 0 && method != 8 {
		return nil, readError(CodeUnsupported, fmt.Sprintf("The zip entry %s uses compression method %d. A raw copy needs method 0 or 8.", name, method))
	}
	writer, err := archive.CreateRaw(&zip.FileHeader{
		Name:               name,
		Method:             method,
		CreatorVersion:     zipVersionDefault,
		ReaderVersion:      zipVersionDefault,
		Flags:              zipNameFlags(name),
		CRC32:              crc,
		CompressedSize64:   compressedSize,
		UncompressedSize64: size,
	})
	if err != nil {
		return nil, err
	}
	return &rawZipEntry{writer: writer, name: name, compressedSize: compressedSize}, nil
}

func (e *rawZipEntry) mismatch() error {
	return readError(CodeBadZip, fmt.Sprintf("The raw zip entry \"%s\" got %d bytes, but it must have %d", e.name, e.pushed, e.compressedSize))
}

func (e *rawZipEntry) Write(chunk []byte) (int, error) {
	e.pushed += uint64(len(chunk))
	if e.pushed > e.compressedSize {
		return 0, e.mismatch()
	}
	return e.writer.Write(chunk)
}

func (e *rawZipEntry) finish() error {
	if e.pushed != e.compressedSize {
		return e.mismatch()
	}
	return nil
}

func copyRawZipEntry(archive *zip.Writer, source *zipArchive, entry zipEntry, closed *atomic.Bool) error {
	raw, err := newRawZipEntry(archive, entry.name, entry.method, entry.crc, entry.size, entry.compressedSize)
	if err != nil {
		return err
	}
	err = source.rawChunks(entry, closed, func(chunk []byte) error {
		_, writeErr := raw.Write(chunk)
		return writeErr
	})
	if err != nil {
		return err
	}
	return raw.finish()
}
