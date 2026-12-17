package xlsx

import (
	"errors"
	"fmt"
	"io"
	"sync/atomic"
)

type tsvBook struct {
	file   *textFile
	budget *readBudget
	text   *textBudget
	closed *atomic.Bool
}

func openTSVBook(file *textFile, budget *readBudget, text *textBudget, closed *atomic.Bool) *tsvBook {
	return &tsvBook{file: file, budget: budget, text: text, closed: closed}
}

func (b *tsvBook) sheetList() []SheetInfo {
	return []SheetInfo{{Name: "Sheet1", Index: 0, State: SheetVisible, Type: SheetWorksheet}}
}

func tsvReadError(err error) error {
	var converted *ConvertError
	if !errors.As(err, &converted) {
		return err
	}
	code := CodeBadValue
	switch converted.Code {
	case ConvertFieldTooLong, ConvertTooManyFields, ConvertRecordTooBig:
		code = CodeLimit
	}
	return readErrorCause(code, converted.Message, converted)
}

type tsvDecoder struct {
	encoding textEncoding
	carry    []byte
	joined   []byte
	output   []byte
	utf16    utf16Transcoder
	table    *[128]uint32
	legacy   legacyDecoder
}

func newTSVDecoder(encoding textEncoding) (*tsvDecoder, error) {
	decoder := &tsvDecoder{encoding: encoding, utf16: utf16Transcoder{bigEndian: encoding == encodingUTF16BE}}
	switch {
	case encoding == encodingUTF8, encoding == encodingUTF16LE, encoding == encodingUTF16BE, encoding == encodingWindows1252:
	case isMultiByteEncoding(encoding):
		legacyName, _ := legacyEncodingOf(encoding)
		legacy, err := newLegacyDecoder(legacyName)
		if err != nil {
			return nil, err
		}
		decoder.legacy = legacy
	default:
		table, err := singleByteTable(encoding)
		if err != nil {
			return nil, err
		}
		decoder.table = table
	}
	return decoder, nil
}

func (d *tsvDecoder) decode(block []byte) ([]byte, error) {
	d.output = d.output[:0]
	switch {
	case d.encoding == encodingUTF16LE || d.encoding == encodingUTF16BE:
		d.output = d.utf16.write(d.output, block)
	case d.encoding == encodingWindows1252:
		d.output = appendWindows1252(d.output, block)
	case d.table != nil:
		d.output = appendSingleByte(d.output, block, d.table)
	case d.legacy != nil:
		var err error
		if d.output, err = d.legacy.decode(d.output, block); err != nil {
			return nil, err
		}
	default:
		data := block
		if len(d.carry) > 0 {
			d.joined = append(append(d.joined[:0], d.carry...), block...)
			data = d.joined
		}
		held := utf8TailLength(data)
		d.output = appendUTF8Replacing(d.output, data[:len(data)-held])
		d.carry = append(d.carry[:0], data[len(data)-held:]...)
	}
	return replaceNUL(d.output), nil
}

func (d *tsvDecoder) end() ([]byte, error) {
	d.output = d.output[:0]
	switch {
	case d.encoding == encodingUTF16LE || d.encoding == encodingUTF16BE:
		d.output = d.utf16.finish(d.output)
	case d.encoding == encodingWindows1252, d.table != nil:
	case d.legacy != nil:
		var err error
		if d.output, err = d.legacy.finish(d.output); err != nil {
			return nil, err
		}
	default:
		d.output = appendUTF8Replacing(d.output, d.carry)
		d.carry = d.carry[:0]
	}
	return replaceNUL(d.output), nil
}

func (b *tsvBook) rows(options ReadOptions, _ int, yield func(ReadRow, error) bool) error {
	typing := typingOf(options)
	parser := newCSVParser("\t", false)
	decoder, err := newTSVDecoder(b.file.encoding)
	if err != nil {
		return err
	}
	reader := newRangeReader(b.file.source, b.file.start, b.file.end, b.budget, b.closed)
	number := 0
	drain := func() error {
		for {
			produced, err := parser.next()
			if err != nil {
				return tsvReadError(err)
			}
			if !produced {
				return nil
			}
			number++
			if err := b.emit(number, parser, typing, yield); err != nil {
				return err
			}
		}
	}
	for {
		block, err := reader.next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		text, err := decoder.decode(block)
		if err != nil {
			return err
		}
		parser.feed(text)
		if err := drain(); err != nil {
			return stoppedAsNil(err)
		}
	}
	tail, err := decoder.end()
	if err != nil {
		return err
	}
	parser.feed(tail)
	if err := drain(); err != nil {
		return stoppedAsNil(err)
	}
	produced, err := parser.finish()
	if err != nil {
		return tsvReadError(err)
	}
	if produced {
		number++
		return stoppedAsNil(b.emit(number, parser, typing, yield))
	}
	return nil
}

func (b *tsvBook) emit(number int, parser *csvParser, typing textTyping, yield func(ReadRow, error) bool) error {
	if number > maxSheetRows {
		return readError(CodeBadValue, fmt.Sprintf("The sheet has a row past the Excel limit of %d rows", maxSheetRows))
	}
	length := parser.fieldCount()
	for length > 0 && len(parser.field(length-1)) == 0 {
		length--
	}
	var values []Value
	if length > 0 {
		values = make([]Value, length)
	}
	rowBytes := 0
	for index := 0; index < length; index++ {
		value := typedTextValue(parser.field(index), nil, typing)
		if value.kind == ValueText {
			if err := b.text.spend(value.text); err != nil {
				return err
			}
			rowBytes += len(value.text)
			if rowBytes > maxRowTextBytes {
				return readError(CodeLimit, fmt.Sprintf("Row %d holds more than %d bytes of text", number, maxRowTextBytes))
			}
		}
		values[index] = value
	}
	if !yield(ReadRow{Number: number, Values: values}, nil) {
		return errReadStopped
	}
	return nil
}
