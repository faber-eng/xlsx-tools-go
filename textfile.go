package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"unicode/utf8"
)

const (
	textBlockBytes          = 65536
	transcodeMemoryBytes    = 1 << 20
	textTemporaryPattern    = "xlsx-tools-text-*"
	maxPendingSurrogateByte = 2
)

func (b *readBudget) spendFile(count int) error {
	if b == nil {
		return nil
	}
	if b.remaining.Add(-int64(count)) < 0 {
		return readError(CodeLimit, fmt.Sprintf("The reader read more than %d bytes from the file. This is the MaxUncompressedBytes limit.", b.limit))
	}
	return nil
}

type textFile struct {
	source   io.ReaderAt
	start    int64
	end      int64
	encoding textEncoding
	view     viewDecoder
	cleanup  func() error
}

func (f *textFile) close() error {
	if f.cleanup == nil {
		return nil
	}
	cleanup := f.cleanup
	f.cleanup = nil
	return cleanup()
}

type rangeReader struct {
	source   io.ReaderAt
	position int64
	end      int64
	budget   *readBudget
	closed   *atomic.Bool
	block    []byte
	rest     []byte
	size     int
}

func newRangeReader(source io.ReaderAt, start, end int64, budget *readBudget, closed *atomic.Bool) *rangeReader {
	return &rangeReader{source: source, position: start, end: end, budget: budget, closed: closed, size: int(max(1, min(int64(textBlockBytes), end-start)))}
}

func (r *rangeReader) next() ([]byte, error) {
	if r.closed != nil && r.closed.Load() {
		return nil, readError(CodeClosed, "The workbook is closed")
	}
	if r.position >= r.end {
		return nil, io.EOF
	}
	length := int(min(int64(r.size), r.end-r.position))
	if err := r.budget.spendFile(length); err != nil {
		return nil, err
	}
	if r.block == nil {
		r.block = make([]byte, r.size)
	}
	count, err := r.source.ReadAt(r.block[:length], r.position)
	if count < length {
		if err == nil || errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return nil, readErrorCause(CodeIO, "Cannot read the file: "+err.Error(), err)
	}
	r.position += int64(length)
	return r.block[:length], nil
}

func (r *rangeReader) Read(destination []byte) (int, error) {
	if len(destination) == 0 {
		return 0, nil
	}
	if len(r.rest) == 0 {
		block, err := r.next()
		if err != nil {
			return 0, err
		}
		r.rest = block
	}
	count := copy(destination, r.rest)
	r.rest = r.rest[count:]
	return count, nil
}

type utf16Transcoder struct {
	bigEndian bool
	oddByte   byte
	hasOdd    bool
	high      rune
	hasHigh   bool
}

func (t *utf16Transcoder) unit(destination []byte, unit rune) []byte {
	if t.hasHigh {
		t.hasHigh = false
		if unit >= 0xdc00 && unit <= 0xdfff {
			return utf8.AppendRune(destination, 0x10000+(t.high-0xd800)<<10+(unit-0xdc00))
		}
		destination = append(destination, replacementCharacter...)
	}
	switch {
	case unit >= 0xd800 && unit <= 0xdbff:
		t.high = unit
		t.hasHigh = true
		return destination
	case unit >= 0xdc00 && unit <= 0xdfff:
		return append(destination, replacementCharacter...)
	}
	return utf8.AppendRune(destination, unit)
}

func (t *utf16Transcoder) join(first, second byte) rune {
	if t.bigEndian {
		return rune(first)<<8 | rune(second)
	}
	return rune(second)<<8 | rune(first)
}

func (t *utf16Transcoder) write(destination, block []byte) []byte {
	index := 0
	if t.hasOdd && len(block) > 0 {
		destination = t.unit(destination, t.join(t.oddByte, block[0]))
		t.hasOdd = false
		index = 1
	}
	for ; index+1 < len(block); index += 2 {
		destination = t.unit(destination, t.join(block[index], block[index+1]))
	}
	if index < len(block) {
		t.oddByte = block[index]
		t.hasOdd = true
	}
	return destination
}

func (t *utf16Transcoder) finish(destination []byte) []byte {
	if t.hasHigh || (t.hasOdd && t.bigEndian) {
		destination = append(destination, replacementCharacter...)
	}
	t.hasHigh, t.hasOdd = false, false
	return destination
}

type blockTranscoder interface {
	write(destination, block []byte) ([]byte, error)
	finish(destination []byte) ([]byte, error)
}

type utf16BlockTranscoder struct {
	transcoder utf16Transcoder
}

func (t *utf16BlockTranscoder) write(destination, block []byte) ([]byte, error) {
	return t.transcoder.write(destination, block), nil
}

func (t *utf16BlockTranscoder) finish(destination []byte) ([]byte, error) {
	return t.transcoder.finish(destination), nil
}

type legacyBlockTranscoder struct {
	decoder legacyDecoder
}

func (t *legacyBlockTranscoder) write(destination, block []byte) ([]byte, error) {
	return t.decoder.decode(destination, block)
}

func (t *legacyBlockTranscoder) finish(destination []byte) ([]byte, error) {
	return t.decoder.finish(destination)
}

func transcoderFor(encoding textEncoding) (blockTranscoder, error) {
	switch {
	case encoding == encodingUTF16LE || encoding == encodingUTF16BE:
		return &utf16BlockTranscoder{transcoder: utf16Transcoder{bigEndian: encoding == encodingUTF16BE}}, nil
	case isMultiByteEncoding(encoding):
		legacyName, _ := legacyEncodingOf(encoding)
		decoder, err := newLegacyDecoder(legacyName)
		if err != nil {
			return nil, err
		}
		return &legacyBlockTranscoder{decoder: decoder}, nil
	}
	return nil, nil
}

func openTextFile(source io.ReaderAt, size int64, detected detectedSource, budget *readBudget, closed *atomic.Bool, direct bool, cleanup func() error) (*textFile, error) {
	encoding := detected.encoding
	if encoding == "" {
		encoding = encodingUTF8
	}
	start := int64(detected.bomLength)
	var transcoder blockTranscoder
	if !direct {
		var err error
		if transcoder, err = transcoderFor(encoding); err != nil {
			return nil, err
		}
	}
	if transcoder == nil {
		view, err := newViewDecoder(encoding)
		if err != nil {
			return nil, err
		}
		return &textFile{source: source, start: start, end: size, encoding: encoding, view: view, cleanup: cleanup}, nil
	}
	transcoded, err := transcodeToUTF8(source, start, size, transcoder, budget, closed)
	if err != nil {
		return nil, err
	}
	transcoded.cleanup = joinCleanup(transcoded.cleanup, cleanup)
	return transcoded, nil
}

func joinCleanup(first, second func() error) func() error {
	return func() error {
		var err error
		if first != nil {
			err = first()
		}
		if second != nil {
			if secondErr := second(); err == nil {
				err = secondErr
			}
		}
		return err
	}
}

func transcodeToUTF8(source io.ReaderAt, start, end int64, transcoder blockTranscoder, budget *readBudget, closed *atomic.Bool) (*textFile, error) {
	reader := newRangeReader(source, start, end, budget, closed)
	if end-start <= transcodeMemoryBytes {
		var memory []byte
		for {
			block, err := reader.next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, err
			}
			if memory, err = transcoder.write(memory, block); err != nil {
				return nil, err
			}
		}
		memory, err := transcoder.finish(memory)
		if err != nil {
			return nil, err
		}
		return &textFile{source: bytes.NewReader(memory), end: int64(len(memory)), encoding: encodingUTF8, view: viewDecoder{encoding: encodingUTF8}}, nil
	}
	file, err := os.CreateTemp("", textTemporaryPattern)
	if err != nil {
		return nil, readErrorCause(CodeIO, "Cannot make a temporary file: "+err.Error(), err)
	}
	abandon := func(cause error) (*textFile, error) {
		removeTemporary(file)
		return nil, cause
	}
	var output []byte
	var written int64
	flush := func() error {
		count, writeErr := file.Write(output)
		written += int64(count)
		output = output[:0]
		return writeErr
	}
	for {
		block, err := reader.next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return abandon(err)
		}
		if output, err = transcoder.write(output, block); err != nil {
			return abandon(err)
		}
		if err := flush(); err != nil {
			return abandon(readErrorCause(CodeIO, "Cannot write the temporary file: "+err.Error(), err))
		}
	}
	output, err = transcoder.finish(output)
	if err != nil {
		return abandon(err)
	}
	if err := flush(); err != nil {
		return abandon(readErrorCause(CodeIO, "Cannot write the temporary file: "+err.Error(), err))
	}
	cleanup := func() error {
		closeErr := file.Close()
		if err := os.Remove(file.Name()); err != nil && closeErr == nil && !errors.Is(err, os.ErrNotExist) {
			closeErr = err
		}
		return closeErr
	}
	return &textFile{source: file, end: written, encoding: encodingUTF8, view: viewDecoder{encoding: encodingUTF8}, cleanup: cleanup}, nil
}
