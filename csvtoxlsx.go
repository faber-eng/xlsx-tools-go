package xlsx

import (
	"fmt"
	"io"
	"os"
	"unicode/utf8"
)

const (
	readChunkBytes = 65536
	detectUnits    = 65536
	byteOrderMark  = "\xef\xbb\xbf"
)

type CSVToXlsxOptions struct {
	Writer         Options
	Delimiter      string
	Encoding       string
	NoHeader       bool
	NoTypes        bool
	KeepEmptyLines bool
	SheetOverflow  SheetOverflow
}

func checkDelimiter(delimiter string) (string, error) {
	if delimiter == "" || delimiter == "auto" {
		return "auto", nil
	}
	if err := checkDelimiterCharacter(delimiter, true); err != nil {
		return "", err
	}
	return delimiter, nil
}

func checkDelimiterCharacter(delimiter string, orAuto bool) error {
	first, size := utf8.DecodeRuneInString(delimiter)
	if size != len(delimiter) || first > 0xFFFF || first == utf8.RuneError {
		if orAuto {
			return convertError(ConvertBadOption, 0, `The delimiter must be one character, or "auto"`)
		}
		return convertError(ConvertBadOption, 0, "The delimiter must be one character")
	}
	if first == '"' || first == '\r' || first == '\n' {
		return convertError(ConvertBadOption, 0, "The delimiter cannot be a quote, CR or LF")
	}
	return nil
}

func checkEncoding(encoding string) (string, error) {
	switch encoding {
	case "", "utf8":
		return "utf8", nil
	case "latin1", "utf16le":
		return encoding, nil
	}
	return "", convertError(ConvertBadOption, 0, `The encoding must be "utf8", "latin1" or "utf16le"`)
}

var candidateDelimiters = [4]byte{',', ';', '\t', '|'}

type delimiterProbe struct {
	units    int
	inQuotes bool
	lineEnd  bool
	counts   [4]int
}

func (p *delimiterProbe) ready() bool {
	return p.units >= detectUnits || p.lineEnd
}

func (p *delimiterProbe) add(text []byte) {
	for _, character := range text {
		if p.units >= detectUnits || p.lineEnd {
			return
		}
		if character&0xC0 == 0x80 {
			continue
		}
		p.units++
		if character >= 0xF0 {
			p.units++
		}
		switch {
		case character == '"':
			p.inQuotes = !p.inQuotes
		case p.inQuotes:
		case character == '\r' || character == '\n':
			p.lineEnd = true
		default:
			for index, candidate := range candidateDelimiters {
				if character == candidate {
					p.counts[index]++
				}
			}
		}
	}
}

func (p *delimiterProbe) delimiter() string {
	best := 0
	for index := 1; index < len(p.counts); index++ {
		if p.counts[index] > p.counts[best] {
			best = index
		}
	}
	if p.counts[best] == 0 {
		return ","
	}
	return string(candidateDelimiters[best])
}

type csvSource struct {
	reader    io.Reader
	delimiter string
	encoding  string
	skipEmpty bool
}

func (s csvSource) records(onRecord func(*csvParser) error) error {
	decoder := newTextDecoder(s.encoding)
	input := make([]byte, readChunkBytes)
	var decoded, head []byte
	var parser *csvParser
	var probe delimiterProbe
	atStart := true
	if s.delimiter != "auto" {
		parser = newCSVParser(s.delimiter, s.skipEmpty)
	}
	drain := func(data []byte) error {
		parser.feed(data)
		for {
			produced, err := parser.next()
			if err != nil {
				return err
			}
			if !produced {
				return nil
			}
			if err := onRecord(parser); err != nil {
				return err
			}
		}
	}
	strip := func(data []byte) []byte {
		if atStart && len(data) > 0 {
			atStart = false
			if len(data) >= len(byteOrderMark) && string(data[:len(byteOrderMark)]) == byteOrderMark {
				return data[len(byteOrderMark):]
			}
		}
		return data
	}
	accept := func(text []byte) error {
		if parser != nil {
			return drain(text)
		}
		probe.add(text)
		head = append(head, text...)
		if !probe.ready() {
			return nil
		}
		parser = newCSVParser(probe.delimiter(), s.skipEmpty)
		buffered := head
		head = nil
		return drain(buffered)
	}
	for {
		count, readErr := s.reader.Read(input)
		if count > 0 {
			decoded = decoder.decode(decoded[:0], input[:count])
			if err := accept(strip(decoded)); err != nil {
				return err
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fmt.Errorf("xlsx: cannot read the CSV input: %w", readErr)
		}
	}
	if err := accept(strip(decoder.finish(decoded[:0]))); err != nil {
		return err
	}
	if parser == nil {
		parser = newCSVParser(probe.delimiter(), s.skipEmpty)
		if err := drain(head); err != nil {
			return err
		}
	}
	produced, err := parser.finish()
	if err != nil {
		return err
	}
	if produced {
		return onRecord(parser)
	}
	return nil
}

func isDigitByte(character byte) bool {
	return character >= '0' && character <= '9'
}

func digitsAt(text []byte, start, count int) bool {
	for index := start; index < start+count; index++ {
		if !isDigitByte(text[index]) {
			return false
		}
	}
	return true
}

func isoDateKind(text []byte) CellType {
	if len(text) < 10 || !digitsAt(text, 0, 4) || text[4] != '-' || !digitsAt(text, 5, 2) || text[7] != '-' || !digitsAt(text, 8, 2) {
		return ""
	}
	if len(text) == 10 {
		return TypeDate
	}
	if text[10] != 'T' && text[10] != ' ' {
		return ""
	}
	if len(text) < 16 || !digitsAt(text, 11, 2) || text[13] != ':' || !digitsAt(text, 14, 2) {
		return ""
	}
	switch len(text) {
	case 16:
		return TypeDateTime
	case 19:
		if text[16] == ':' && digitsAt(text, 17, 2) {
			return TypeDateTime
		}
	case 21, 22, 23:
		if text[16] == ':' && digitsAt(text, 17, 2) && text[19] == '.' && digitsAt(text, 20, len(text)-20) {
			return TypeDateTime
		}
	}
	return ""
}

func typedCSVCell(field []byte, text string) Cell {
	if len(field) == 0 {
		return Cell{}
	}
	switch text {
	case "TRUE":
		return Cell{Value: Bool(true)}
	case "FALSE":
		return Cell{Value: Bool(false)}
	}
	return Cell{Value: Text(text), Type: isoDateKind(field)}
}

func csvBodyRow(cells []Cell, parser *csvParser, types bool) []Cell {
	count := parser.fieldCount()
	cells = cells[:0]
	if count == 0 {
		return cells
	}
	record := string(parser.record)
	start := 0
	for index := 0; index < count; index++ {
		end := int(parser.ends[index])
		if types {
			cells = append(cells, typedCSVCell(parser.record[start:end], record[start:end]))
		} else {
			cells = append(cells, Cell{Value: Text(record[start:end])})
		}
		start = end
	}
	return cells
}

func csvHeaderRow(parser *csvParser) Row {
	count := parser.fieldCount()
	cells := make([]Cell, count)
	for index := 0; index < count; index++ {
		cells[index] = Cell{Value: Text(string(parser.field(index))), Style: boldHeaderStyle}
	}
	return Row{Cells: cells, Header: true}
}

func CSVToXlsx(src io.Reader, dst io.Writer, options CSVToXlsxOptions) (Result, error) {
	delimiter, err := checkDelimiter(options.Delimiter)
	if err != nil {
		return Result{}, err
	}
	encoding, err := checkEncoding(options.Encoding)
	if err != nil {
		return Result{}, err
	}
	overflow, err := checkSheetOverflow(options.SheetOverflow)
	if err != nil {
		return Result{}, err
	}
	hasHeader := !options.NoHeader
	types := !options.NoTypes
	writerOptions := options.Writer
	writerOptions.DetectNumbers = types
	if writerOptions.FreezeRows == 0 && hasHeader {
		writerOptions.FreezeRows = 1
	}
	target := newXlsxTarget(dst, writerOptions, overflow)
	source := csvSource{reader: src, delimiter: delimiter, encoding: encoding, skipEmpty: !options.KeepEmptyLines}

	var header *Row
	var cells []Cell
	onRecord := func(parser *csvParser) error {
		if hasHeader && header == nil {
			row := csvHeaderRow(parser)
			header = &row
			return target.writeHeader(row)
		}
		next, err := target.needsNextSheet()
		if err != nil {
			return err
		}
		if next {
			if err := target.nextSheet(header); err != nil {
				return err
			}
		}
		cells = csvBodyRow(cells, parser, types)
		return target.writeRow(Row{Cells: cells})
	}
	if err := source.records(onRecord); err != nil {
		return Result{}, joinAbort(err, target.abort(err))
	}
	result, err := target.finish()
	if err != nil {
		return Result{}, joinAbort(err, target.abort(err))
	}
	return result, nil
}

func CSVFileToXlsxFile(srcPath, dstPath string, options CSVToXlsxOptions) (Result, error) {
	source, err := os.Open(srcPath)
	if err != nil {
		return Result{}, err
	}
	defer source.Close()
	destination := NewLazyFile(dstPath)
	result, err := CSVToXlsx(source, destination, options)
	if err != nil {
		return Result{}, err
	}
	if err := destination.Close(); err != nil {
		return Result{}, err
	}
	return result, nil
}
