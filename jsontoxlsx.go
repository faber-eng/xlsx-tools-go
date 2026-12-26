package xlsx

import (
	"fmt"
	"io"
	"os"
)

type JSONFormat string

const (
	FormatAuto   JSONFormat = "auto"
	FormatArray  JSONFormat = "array"
	FormatJSON   JSONFormat = "json"
	FormatNDJSON JSONFormat = "ndjson"
)

type ExtraKeys string

const (
	ExtraKeysError  ExtraKeys = "error"
	ExtraKeysIgnore ExtraKeys = "ignore"
)

type JSONToXlsxOptions struct {
	Writer         Options
	Format         JSONFormat
	ObjectColumns  []ObjectColumn
	ExtraKeys      ExtraKeys
	Types          bool
	MaxRecordBytes int
	SheetOverflow  SheetOverflow
	MaxCells       int64
}

func checkJSONInputFormat(format JSONFormat) (jsonFormat, error) {
	switch format {
	case "", FormatAuto:
		return jsonFormatUnknown, nil
	case FormatArray:
		return jsonFormatArray, nil
	case FormatNDJSON:
		return jsonFormatLines, nil
	}
	return 0, convertError(ConvertBadOption, 0, `The Format option must be "auto", "array" or "ndjson"`)
}

func checkMaxRecordBytes(value int) (int, error) {
	if value == 0 {
		return jsonMaxRecordBytes, nil
	}
	if value < 2 {
		return 0, convertError(ConvertBadOption, 0, "The MaxRecordBytes option must be a whole number of 2 or more")
	}
	return value, nil
}

func checkExtraKeys(value ExtraKeys) (ExtraKeys, error) {
	switch value {
	case "", ExtraKeysError:
		return ExtraKeysError, nil
	case ExtraKeysIgnore:
		return ExtraKeysIgnore, nil
	}
	return "", convertError(ConvertBadOption, 0, `ExtraKeys must be "error" or "ignore"`)
}

func columnsFromRecord(record *jsonRecord, types bool) ([]ObjectColumn, bool) {
	lastIndex := make(map[string]int, min(len(record.fields), maxColumns+1))
	keys := make([]string, 0, min(len(record.fields), maxColumns+1))
	for index := range record.fields {
		key := record.fields[index].key
		if _, duplicate := lastIndex[key]; !duplicate {
			if len(keys) == maxColumns {
				return nil, false
			}
			keys = append(keys, key)
		}
		lastIndex[key] = index
	}
	columns := make([]ObjectColumn, len(keys))
	for index, key := range keys {
		columns[index].Key = key
		if !types {
			continue
		}
		field := &record.fields[lastIndex[key]]
		if field.kind == jsonString {
			columns[index].Type = isoDateKind([]byte(field.text))
		}
	}
	return columns, true
}

func objectHeaderRow(columns []ObjectColumn) Row {
	cells := make([]Cell, len(columns))
	for index := range columns {
		column := &columns[index]
		header := column.Header
		if header == "" {
			header = column.Key
		}
		style := boldHeaderStyle
		style.NumberFormat = column.Format
		cells[index] = Cell{
			Value:       Text(header),
			Type:        column.Type,
			Style:       style,
			List:        column.List,
			ListFormula: column.ListFormula,
			ListLastRow: column.ListLastRow,
		}
	}
	return Row{Cells: cells, Header: true}
}

func jsonFieldCell(field *jsonField, style Style) Cell {
	cell := Cell{Style: style}
	if field == nil {
		return cell
	}
	switch field.kind {
	case jsonString, jsonNested:
		cell.Value = Text(field.text)
	case jsonNumber:
		cell.Value = Number(field.number)
	case jsonBool:
		cell.Value = Bool(field.flag)
	}
	return cell
}

type jsonRowBuilder struct {
	columns []ObjectColumn
	index   map[string]int
	cells   []Cell
}

func (b *jsonRowBuilder) build(record *jsonRecord) []Cell {
	columns := b.columns
	b.cells = b.cells[:0]
	if len(record.fields) == len(columns) && b.sameOrder(record) {
		for index := range columns {
			b.cells = append(b.cells, jsonFieldCell(&record.fields[index], columns[index].Style))
		}
		return b.cells
	}
	if b.index == nil {
		b.index = make(map[string]int, len(record.fields))
	}
	clear(b.index)
	for index := range record.fields {
		b.index[record.fields[index].key] = index
	}
	for index := range columns {
		var field *jsonField
		if position, found := b.index[columns[index].Key]; found {
			field = &record.fields[position]
		}
		b.cells = append(b.cells, jsonFieldCell(field, columns[index].Style))
	}
	return b.cells
}

func (b *jsonRowBuilder) sameOrder(record *jsonRecord) bool {
	for index := range b.columns {
		if record.fields[index].key != b.columns[index].Key {
			return false
		}
	}
	return true
}

func firstUnknownKey(record *jsonRecord, known map[string]struct{}) (string, bool) {
	var firstText string
	var hasText, hasIndex bool
	var bestIndex uint32
	var bestKey string
	for index := range record.fields {
		key := record.fields[index].key
		if _, isKnown := known[key]; isKnown {
			continue
		}
		if number, isIndex := arrayIndex(key); isIndex {
			if !hasIndex || number < bestIndex {
				hasIndex, bestIndex, bestKey = true, number, key
			}
		} else if !hasText {
			hasText, firstText = true, key
		}
	}
	if hasIndex {
		return bestKey, true
	}
	return firstText, hasText
}

func JSONToXlsx(src io.Reader, dst io.Writer, options JSONToXlsxOptions) (Result, error) {
	format, err := checkJSONInputFormat(options.Format)
	if err != nil {
		return Result{}, err
	}
	maxRecordBytes, err := checkMaxRecordBytes(options.MaxRecordBytes)
	if err != nil {
		return Result{}, err
	}
	overflow, err := checkSheetOverflow(options.SheetOverflow)
	if err != nil {
		return Result{}, err
	}
	if err := checkConversionOptions(&options.Writer); err != nil {
		return Result{}, err
	}
	extraKeys, err := checkExtraKeys(options.ExtraKeys)
	if err != nil {
		return Result{}, err
	}
	if err := refuseInputAsOutput(src, dst); err != nil {
		return Result{}, err
	}
	allowance, err := newConversionAllowance(options.MaxCells, options.Writer.defaultCells)
	if err != nil {
		return Result{}, err
	}
	writerOptions := options.Writer
	writerOptions.DetectNumbers = options.Types
	if writerOptions.FreezeRows == 0 {
		writerOptions.FreezeRows = 1
	}
	target := newXlsxTarget(dst, writerOptions, overflow)
	target.cells = &allowance
	convert := &jsonConversion{
		target:    target,
		options:   options,
		extraKeys: extraKeys,
		scanner:   newJSONScanner(format, maxRecordBytes),
	}
	if err := convert.run(src); err != nil {
		return Result{}, joinAbort(err, target.abort(err))
	}
	result, err := target.finish()
	if err != nil {
		return Result{}, joinAbort(err, target.abort(err))
	}
	return result, nil
}

type jsonConversion struct {
	target       *xlsxTarget
	options      JSONToXlsxOptions
	extraKeys    ExtraKeys
	scanner      *jsonScanner
	parser       jsonParser
	record       jsonRecord
	builder      jsonRowBuilder
	known        map[string]struct{}
	header       *Row
	started      bool
	recordNumber int
}

func (c *jsonConversion) run(src io.Reader) error {
	input := make([]byte, readChunkBytes)
	for {
		count, readErr := src.Read(input)
		if count > 0 {
			if err := c.consume(input[:count]); err != nil {
				return err
			}
		}
		if readErr == io.EOF {
			return c.scanner.finish()
		}
		if readErr != nil {
			return fmt.Errorf("xlsx: cannot read the JSON input: %w", readErr)
		}
	}
}

func (c *jsonConversion) consume(chunk []byte) error {
	c.scanner.feed(chunk)
	for {
		element, found, err := c.scanner.next()
		if err != nil {
			return err
		}
		if !found {
			return nil
		}
		if err := c.parser.parseRecord(element, c.scanner.recordNumber, &c.record); err != nil {
			return err
		}
		if !c.started {
			c.started = true
			if err := c.startColumns(); err != nil {
				return err
			}
		}
		if err := c.add(); err != nil {
			return err
		}
	}
}

func (c *jsonConversion) startColumns() error {
	given := c.options.ObjectColumns
	active := given
	if given == nil {
		var within bool
		active, within = columnsFromRecord(&c.record, c.options.Types)
		if !within {
			return convertError(ConvertTooManyFields, 1, "The objects have more than %d keys. Excel cannot show more columns.", maxColumns)
		}
	}
	if len(active) == 0 {
		return convertError(ConvertBadValue, 1, "The first object has no keys. Set the ObjectColumns option.")
	}
	if len(active) > maxColumns {
		return convertError(ConvertTooManyFields, 1, "The objects have more than %d keys. Excel cannot show more columns.", maxColumns)
	}
	c.builder.columns = active
	if given == nil && c.extraKeys == ExtraKeysError {
		c.known = make(map[string]struct{}, len(active))
		for index := range active {
			c.known[active[index].Key] = struct{}{}
		}
	}
	if err := c.target.claim(len(active)); err != nil {
		return err
	}
	header := objectHeaderRow(active)
	c.header = &header
	return c.target.writeHeader(header)
}

func (c *jsonConversion) add() error {
	c.recordNumber++
	if c.known != nil {
		if key, unknown := firstUnknownKey(&c.record, c.known); unknown {
			return convertError(ConvertUnknownKey, c.recordNumber,
				"Object %d has the key %q, which the first object does not have. Set ObjectColumns, or set ExtraKeys to \"ignore\".", c.recordNumber, key)
		}
	}
	next, err := c.target.needsNextSheet()
	if err != nil {
		return err
	}
	if next {
		if err := c.target.nextSheet(c.header); err != nil {
			return err
		}
	}
	if err := c.target.claim(len(c.builder.columns)); err != nil {
		return err
	}
	return c.target.writeRow(Row{Cells: c.builder.build(&c.record)})
}

func JSONFileToXlsxFile(srcPath, dstPath string, options JSONToXlsxOptions) (Result, error) {
	source, err := os.Open(srcPath)
	if err != nil {
		return Result{}, err
	}
	defer source.Close()
	destination := NewLazyFile(dstPath)
	result, err := JSONToXlsx(source, destination, options)
	if err != nil {
		return Result{}, err
	}
	if err := destination.Close(); err != nil {
		return Result{}, err
	}
	return result, nil
}
