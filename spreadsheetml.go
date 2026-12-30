package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	maxSpreadsheetMLStyles  = 65536
	maxStyleParentDepth     = 16
	maxStyleIDBytes         = 64
	maxSheetNameChars       = 1024
	maxRelationshipChars    = 4096
	spreadsheetMLPart       = "The file"
	nulCharacterMessage     = "it has a NUL character."
	maxVisibleTextBytes     = 32
	maxIntegerAttributeSize = 1 << 24
)

type spreadsheetMLStyle struct {
	parent string
	format int8
}

const (
	styleFormatUnknown int8 = iota
	styleFormatDate
	styleFormatDuration
	styleFormatPlain
)

type smlIndexHandler struct {
	scanner            *xmlScanner
	date1904           bool
	names              []string
	states             []SheetState
	starts             []int64
	ends               []int64
	styles             map[string]*spreadsheetMLStyle
	timeStyles         map[string]int8
	sawRoot            bool
	inStyles           bool
	inExcelWorkbook    bool
	inDate1904         bool
	styleID            string
	hasStyleID         bool
	worksheetDepth     int
	inWorksheetOptions bool
	inVisible          bool
	visibleText        []byte
	wanting            bool
}

func newSMLIndexHandler() *smlIndexHandler {
	return &smlIndexHandler{styles: map[string]*spreadsheetMLStyle{}}
}

func (h *smlIndexHandler) wantsText() bool {
	return h.wanting
}

func (h *smlIndexHandler) open(name []byte, attributes *xmlAttributes) error {
	if !h.sawRoot {
		h.sawRoot = true
		if string(name) != "Workbook" {
			return readError(CodeBadXML, fmt.Sprintf("The file is not valid SpreadsheetML: the root element is %q, not \"Workbook\".", name))
		}
		return nil
	}
	if h.worksheetDepth > 0 {
		h.openInWorksheet(name)
		return nil
	}
	switch string(name) {
	case "Worksheet":
		return h.openWorksheet(attributes)
	case "Styles":
		h.inStyles = true
	case "ExcelWorkbook":
		h.inExcelWorkbook = true
	case "Date1904":
		if h.inExcelWorkbook {
			h.date1904 = true
			h.inDate1904 = true
			h.wanting = true
		}
	case "Style":
		if h.inStyles {
			return h.openStyle(attributes)
		}
	case "NumberFormat":
		if h.hasStyleID {
			if format, found := attributes.get("Format"); found {
				h.setFormat(string(format))
			}
		}
	}
	return nil
}

func (h *smlIndexHandler) text(text []byte) error {
	if h.inDate1904 {
		value := strings.ToLower(jsTrim(string(text)))
		if value == "false" || value == "0" {
			h.date1904 = false
		}
	} else if h.inVisible && len(h.visibleText) < maxVisibleTextBytes {
		h.visibleText = append(h.visibleText, text...)
	}
	return nil
}

func (h *smlIndexHandler) close(name []byte) error {
	if h.worksheetDepth > 0 {
		h.closeInWorksheet(name)
		return nil
	}
	switch string(name) {
	case "Styles":
		h.inStyles = false
	case "ExcelWorkbook":
		h.inExcelWorkbook = false
	case "Date1904":
		h.inDate1904 = false
		h.wanting = false
	case "Style":
		h.hasStyleID = false
	}
	return nil
}

func (h *smlIndexHandler) openWorksheet(attributes *xmlAttributes) error {
	h.worksheetDepth = 1
	count := len(h.names)
	if count >= maxSheets {
		return readError(CodeLimit, fmt.Sprintf("The workbook has more than %d sheets", maxSheets))
	}
	name := fmt.Sprintf("Sheet%d", count+1)
	if value, found := attributes.get("Name"); found {
		if unitsExceed(value, maxSheetNameChars) {
			return readError(CodeLimit, fmt.Sprintf("A sheet name is longer than %d characters", maxSheetNameChars))
		}
		name = string(value)
	}
	h.names = append(h.names, name)
	h.states = append(h.states, SheetVisible)
	h.starts = append(h.starts, h.scanner.start)
	h.ends = append(h.ends, h.scanner.finish)
	return nil
}

func (h *smlIndexHandler) openInWorksheet(name []byte) {
	h.worksheetDepth++
	switch {
	case string(name) == "Table":
		h.scanner.skipToClose("Table")
	case string(name) == "WorksheetOptions":
		h.inWorksheetOptions = true
	case string(name) == "Visible" && h.inWorksheetOptions:
		h.inVisible = true
		h.visibleText = h.visibleText[:0]
		h.wanting = true
	}
}

func (h *smlIndexHandler) closeInWorksheet(name []byte) {
	if string(name) == "WorksheetOptions" {
		h.inWorksheetOptions = false
	} else if string(name) == "Visible" && h.inVisible {
		h.inVisible = false
		h.wanting = false
		state := SheetVisible
		switch jsTrim(string(h.visibleText)) {
		case "SheetHidden":
			state = SheetHidden
		case "SheetVeryHidden":
			state = SheetVeryHidden
		}
		h.states[len(h.states)-1] = state
	}
	h.worksheetDepth--
	if h.worksheetDepth == 0 {
		h.ends[len(h.names)-1] = h.scanner.finish
	}
}

func (h *smlIndexHandler) openStyle(attributes *xmlAttributes) error {
	id, found := attributes.get("ID")
	if !found || len(id) > maxStyleIDBytes {
		return nil
	}
	key := string(id)
	if _, exists := h.styles[key]; !exists && len(h.styles) >= maxSpreadsheetMLStyles {
		return readError(CodeLimit, fmt.Sprintf("The SpreadsheetML file has more than %d styles.", maxSpreadsheetMLStyles))
	}
	style := &spreadsheetMLStyle{}
	if parent, hasParent := attributes.get("Parent"); hasParent && len(parent) <= maxStyleIDBytes {
		style.parent = string(parent)
	}
	h.styles[key] = style
	h.styleID = key
	h.hasStyleID = true
	return nil
}

func (h *smlIndexHandler) setFormat(format string) {
	style := h.styles[h.styleID]
	if style == nil {
		return
	}
	switch {
	case isDateFormatName(format):
		style.format = styleFormatDate
	case isDurationFormatCode([]byte(format)):
		style.format = styleFormatDuration
	default:
		style.format = styleFormatPlain
	}
}

func (h *smlIndexHandler) resolveStyles() map[string]int8 {
	if h.timeStyles != nil {
		return h.timeStyles
	}
	styles := map[string]int8{}
	for id, style := range h.styles {
		current := style
		for step := 0; step <= maxStyleParentDepth && current != nil; step++ {
			if current.format != styleFormatUnknown {
				if current.format != styleFormatPlain {
					styles[id] = current.format
				}
				break
			}
			if current.parent == "" {
				current = nil
			} else {
				current = h.styles[current.parent]
			}
		}
	}
	h.styles = nil
	h.timeStyles = styles
	return styles
}

type smlConversion struct {
	text       *textBudget
	timeStyles map[string]int8
	date1904   bool
	dates      bool
	location   *time.Location
	blankRows  bool
	formulas   bool
}

const (
	dataKindText = iota
	dataKindNumber
	dataKindBoolean
	dataKindDateTime
)

func integerAttribute(text []byte, found bool) int {
	if !found {
		return 0
	}
	number, valid := jsToNumber([]byte(jsTrim(string(text))))
	if !valid || math.IsInf(number, 0) || number != math.Trunc(number) || number <= 0 {
		return 0
	}
	return int(min(number, maxIntegerAttributeSize))
}

func isIgnoredSMLElement(name []byte) bool {
	switch string(name) {
	case "Comment", "PhoneticText", "NamedCell", "SmartTags":
		return true
	}
	return false
}

type smlRowsHandler struct {
	scanner      *xmlScanner
	conversion   smlConversion
	yield        func(ReadRow, error) bool
	wanting      bool
	rowOpen      bool
	lastRow      int
	lastQueued   int
	rowNumber    int
	rowSpan      int
	rowStyle     []byte
	values       []Value
	lastColumn   int
	columnAfter  int
	rowTextBytes int
	rowHint      int
	inCell       bool
	cellColumn   int
	cellStyle    []byte
	hasData      bool
	dataKind     int
	dataText     []byte
	dataDepth    int
	ignoreDepth  int
	formula      smlFormulaState
}

func (h *smlRowsHandler) wantsText() bool {
	return h.wanting
}

func (h *smlRowsHandler) open(name []byte, attributes *xmlAttributes) error {
	if h.ignoreDepth > 0 {
		h.ignoreDepth++
		return nil
	}
	if h.inCell && isIgnoredSMLElement(name) {
		h.ignoreDepth = 1
		h.wanting = false
		return nil
	}
	if h.dataDepth > 0 {
		h.dataDepth++
		return nil
	}
	switch string(name) {
	case "Row":
		return h.openRow(attributes)
	case "Table":
		h.scanner.markElement()
	case "Cell":
		return h.openCell(attributes)
	case "Data":
		if h.inCell {
			h.dataDepth = 1
			h.dataKind = dataKindText
			if kind, found := attributes.get("Type"); found {
				switch string(kind) {
				case "Number":
					h.dataKind = dataKindNumber
				case "Boolean":
					h.dataKind = dataKindBoolean
				case "DateTime":
					h.dataKind = dataKindDateTime
				}
			}
			h.dataText = h.dataText[:0]
			h.wanting = true
		}
	}
	return nil
}

func (h *smlRowsHandler) text(text []byte) error {
	if h.dataDepth == 0 || h.ignoreDepth > 0 {
		return nil
	}
	h.dataText = append(h.dataText, text...)
	if len(h.dataText) > maxXMLTokenBytes {
		return readError(CodeLimit, fmt.Sprintf("A cell text is longer than %d bytes", maxXMLTokenBytes))
	}
	return nil
}

func (h *smlRowsHandler) close(name []byte) error {
	if h.ignoreDepth > 0 {
		h.ignoreDepth--
		h.wanting = h.ignoreDepth == 0 && h.dataDepth > 0
		return nil
	}
	if h.dataDepth > 0 {
		h.dataDepth--
		if h.dataDepth == 0 {
			h.wanting = false
			h.hasData = true
		}
		return nil
	}
	switch string(name) {
	case "Cell":
		return h.closeCell()
	case "Row":
		return h.closeRow()
	case "Table":
		if err := h.scanner.endMarkedElement(); err != nil {
			return err
		}
		if h.rowOpen {
			return h.scanner.fail("the rows end inside a row")
		}
		return errSheetEnded
	}
	return nil
}

func (h *smlRowsHandler) openRow(attributes *xmlAttributes) error {
	if h.rowOpen {
		return h.scanner.fail("a row starts inside a row")
	}
	h.rowOpen = true
	declaredText, found := attributes.get("Index")
	declared := integerAttribute(declaredText, found)
	number := h.lastRow + 1
	if declared > h.lastRow {
		number = declared
	}
	if number > maxSheetRows {
		return readError(CodeBadValue, fmt.Sprintf("The sheet has a row past the Excel limit of %d rows", maxSheetRows))
	}
	spanText, hasSpan := attributes.get("Span")
	h.rowNumber = number
	h.rowSpan = integerAttribute(spanText, hasSpan)
	if number+h.rowSpan > maxSheetRows {
		return readError(CodeBadValue, fmt.Sprintf("The sheet has a row past the Excel limit of %d rows", maxSheetRows))
	}
	h.rowStyle = h.rowStyle[:0]
	if style, hasStyle := attributes.get("StyleID"); hasStyle {
		h.rowStyle = append(h.rowStyle, style...)
	}
	h.values = nil
	h.lastColumn = 0
	h.columnAfter = 1
	h.rowTextBytes = 0
	h.inCell = false
	return nil
}

func (h *smlRowsHandler) closeRow() error {
	if !h.rowOpen {
		return h.scanner.fail("a row has no start tag")
	}
	h.rowOpen = false
	values := h.values
	length := len(values)
	for length > 0 && values[length-1].kind == ValueEmpty {
		length--
	}
	values = values[:length]
	if length == 0 {
		values = nil
	}
	if h.conversion.blankRows {
		for missing := h.lastQueued + 1; missing < h.rowNumber; missing++ {
			if !h.yield(ReadRow{Number: missing}, nil) {
				return errReadStopped
			}
		}
	}
	h.lastQueued = h.rowNumber
	h.lastRow = h.rowNumber + h.rowSpan
	h.rowHint = length
	h.values = nil
	if !h.yield(ReadRow{Number: h.rowNumber, Values: values}, nil) {
		return errReadStopped
	}
	return nil
}

func (h *smlRowsHandler) openCell(attributes *xmlAttributes) error {
	declaredText, found := attributes.get("Index")
	declared := integerAttribute(declaredText, found)
	column := h.columnAfter
	if declared > h.lastColumn {
		column = declared
	}
	if column > maxRowCells {
		return readError(CodeLimit, fmt.Sprintf("Row %d has more than %d cells", h.rowNumber, maxRowCells))
	}
	mergeText, hasMerge := attributes.get("MergeAcross")
	merge := min(integerAttribute(mergeText, hasMerge), maxRowCells)
	h.lastColumn = column
	h.columnAfter = column + 1 + merge
	h.cellColumn = column - 1
	h.cellStyle = h.cellStyle[:0]
	if style, hasStyle := attributes.get("StyleID"); hasStyle {
		h.cellStyle = append(h.cellStyle, style...)
	} else if len(h.rowStyle) > 0 {
		h.cellStyle = append(h.cellStyle, h.rowStyle...)
	} else {
		h.cellStyle = append(h.cellStyle, "Default"...)
	}
	h.inCell = true
	h.hasData = false
	h.dataKind = dataKindText
	h.dataText = h.dataText[:0]
	if h.conversion.formulas {
		h.formula.read(attributes)
	}
	return nil
}

func (h *smlRowsHandler) chargeText(text string) error {
	if err := h.conversion.text.spend(text); err != nil {
		return err
	}
	h.rowTextBytes += len(text)
	if h.rowTextBytes > maxRowTextBytes {
		return readError(CodeLimit, fmt.Sprintf("Row %d holds more than %d bytes of text", h.rowNumber, maxRowTextBytes))
	}
	return nil
}

func (h *smlRowsHandler) closeCell() error {
	h.inCell = false
	if h.conversion.formulas && h.formula.hasFormula {
		stored, err := h.closeFormulaCell()
		if err != nil || stored {
			return err
		}
	}
	if !h.hasData {
		return nil
	}
	value, err := h.cellValue()
	if err != nil {
		return err
	}
	if value.kind == ValueText {
		if err := h.chargeText(value.text); err != nil {
			return err
		}
	}
	h.store(value)
	return nil
}

func (h *smlRowsHandler) store(value Value) {
	column := h.cellColumn
	if column < 0 {
		return
	}
	if h.values == nil {
		h.values = make([]Value, 0, max(column+1, h.rowHint))
	}
	for len(h.values) < column {
		h.values = append(h.values, Value{})
	}
	if column == len(h.values) {
		h.values = append(h.values, value)
	} else {
		h.values[column] = value
	}
}

func (h *smlRowsHandler) cellValue() (Value, error) {
	switch h.dataKind {
	case dataKindNumber:
		return h.numberValue()
	case dataKindBoolean:
		normalized := strings.ToLower(jsTrim(string(h.dataText)))
		return Bool(normalized == "1" || normalized == "true"), nil
	case dataKindDateTime:
		return h.dateTimeValue(), nil
	}
	return Text(string(h.dataText)), nil
}

func (h *smlRowsHandler) numberValue() (Value, error) {
	trimmed := jsTrim(string(h.dataText))
	number, valid := math.NaN(), false
	if trimmed != "" {
		number, valid = jsToNumber([]byte(trimmed))
	}
	if !valid {
		preview := string(h.dataText)
		if len(preview) > maxNumberPreview {
			preview = preview[:maxNumberPreview] + "..."
		}
		reference := string(appendCellReference(nil, h.rowNumber-1, h.cellColumn))
		return Value{}, readError(CodeBadValue, fmt.Sprintf("Cell %s is not valid: %s is not a number", reference, strconv.Quote(preview)))
	}
	conversion := h.conversion
	if conversion.dates && conversion.timeStyles[string(h.cellStyle)] == styleFormatDate {
		if moment, ok := serialToDate(number, conversion.date1904, conversion.location); ok {
			return Date(moment), nil
		}
	}
	return Number(number), nil
}

func (h *smlRowsHandler) dateTimeValue() Value {
	conversion := h.conversion
	serial, valid := excelSerialFromISOText(string(h.dataText), conversion.date1904)
	if !valid {
		return Text(string(h.dataText))
	}
	if !conversion.dates || conversion.timeStyles[string(h.cellStyle)] == styleFormatDuration {
		return Number(serial)
	}
	if moment, ok := isoSerialToDate(serial, conversion.date1904, conversion.location); ok {
		return Date(moment)
	}
	return Text(string(h.dataText))
}

func digitsFrom(text string, index, count int) (int, bool) {
	if index+count > len(text) {
		return 0, false
	}
	value := 0
	for offset := 0; offset < count; offset++ {
		character := text[index+offset]
		if character < '0' || character > '9' {
			return 0, false
		}
		value = value*10 + int(character-'0')
	}
	return value, true
}

func excelSerialFromISOText(source string, date1904 bool) (float64, bool) {
	text := jsTrim(source)
	year, ok := digitsFrom(text, 0, 4)
	if !ok || len(text) < 10 || text[4] != '-' || text[7] != '-' {
		return 0, false
	}
	month, okMonth := digitsFrom(text, 5, 2)
	day, okDay := digitsFrom(text, 8, 2)
	if !okMonth || !okDay {
		return 0, false
	}
	hours, minutes, seconds, milliseconds := 0, 0, 0, 0
	index := 10
	if index < len(text) {
		if text[index] != 'T' {
			return 0, false
		}
		var okHours, okMinutes bool
		hours, okHours = digitsFrom(text, 11, 2)
		if !okHours || len(text) < 16 || text[13] != ':' {
			return 0, false
		}
		minutes, okMinutes = digitsFrom(text, 14, 2)
		if !okMinutes {
			return 0, false
		}
		index = 16
		if index < len(text) {
			var okSeconds bool
			if text[index] != ':' {
				return 0, false
			}
			seconds, okSeconds = digitsFrom(text, 17, 2)
			if !okSeconds {
				return 0, false
			}
			index = 19
			if index < len(text) {
				if text[index] != '.' {
					return 0, false
				}
				index++
				fractionStart := index
				for index < len(text) && text[index] >= '0' && text[index] <= '9' {
					index++
				}
				if index != len(text) || index == fractionStart {
					return 0, false
				}
				fraction := text[fractionStart:index]
				for len(fraction) < 3 {
					fraction += "0"
				}
				milliseconds, _ = digitsFrom(fraction, 0, 3)
			}
		}
	}
	clock := float64(hours*3600+minutes*60+seconds) + float64(milliseconds)/1000
	if month < 1 || month > 12 || day < 1 || minutes > 59 || seconds > 59 || clock > 86400 {
		return 0, false
	}
	var days float64
	if !date1904 && year == 1900 && month == 2 && day == 29 {
		days = 60
	} else {
		moment := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
		if int(moment.Month()) != month {
			return 0, false
		}
		if year < 1900 {
			if moment.Before(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)) {
				return 0, false
			}
			days = 0
		} else if date1904 {
			days = float64(moment.Unix()-time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC).Unix()) / 86400
		} else {
			days = float64(moment.Unix()-time.Date(1899, 12, 31, 0, 0, 0, 0, time.UTC).Unix()) / 86400
			if days >= 60 {
				days++
			}
		}
	}
	return days + clock/86400, true
}

func assertNoNUL(block []byte) error {
	if bytes.IndexByte(block, 0) >= 0 {
		return readError(CodeBadXML, spreadsheetMLPart+" is not valid XML: "+nulCharacterMessage)
	}
	return nil
}

type nulCheckReader struct {
	inner *rangeReader
	rest  []byte
}

func (r *nulCheckReader) Read(destination []byte) (int, error) {
	if len(destination) == 0 {
		return 0, nil
	}
	if len(r.rest) == 0 {
		block, err := r.inner.next()
		if err != nil {
			return 0, err
		}
		if err := assertNoNUL(block); err != nil {
			return 0, err
		}
		r.rest = block
	}
	count := copy(destination, r.rest)
	r.rest = r.rest[count:]
	return count, nil
}

func decodeRawText(view viewDecoder) func(destination, source []byte) []byte {
	return func(destination, source []byte) []byte {
		return view.appendTo(destination, source)
	}
}

type spreadsheetMLBook struct {
	file   *textFile
	index  *smlIndexHandler
	budget *readBudget
	text   *textBudget
	closed *atomic.Bool
	sheets []SheetInfo
}

func openSpreadsheetMLBook(file *textFile, budget *readBudget, text *textBudget, closed *atomic.Bool) (*spreadsheetMLBook, error) {
	index := newSMLIndexHandler()
	scanner := newOffsetXMLScanner(index, spreadsheetMLPart, file.start, decodeRawText(file.view))
	index.scanner = scanner
	scanner.hintSize(file.end - file.start)
	reader := &nulCheckReader{inner: newRangeReader(file.source, file.start, file.end, budget, closed)}
	if err := scanner.scan(reader); err != nil {
		return nil, err
	}
	book := &spreadsheetMLBook{file: file, index: index, budget: budget, text: text, closed: closed}
	for position, name := range index.names {
		book.sheets = append(book.sheets, SheetInfo{Name: name, Index: position, State: index.states[position], Type: SheetWorksheet})
	}
	index.resolveStyles()
	return book, nil
}

func (b *spreadsheetMLBook) sheetList() []SheetInfo {
	return b.sheets
}

func (b *spreadsheetMLBook) rows(options ReadOptions, sheet int, yield func(ReadRow, error) bool) error {
	typing := typingOf(options)
	conversion := smlConversion{
		text:      b.text,
		date1904:  b.index.date1904,
		dates:     typing.dates,
		location:  typing.location,
		blankRows: options.BlankRows,
		formulas:  options.Formulas,
	}
	if typing.dates {
		conversion.timeStyles = b.index.timeStyles
	}
	handler := &smlRowsHandler{conversion: conversion, yield: yield}
	start, end := b.index.starts[sheet], b.index.ends[sheet]
	scanner := newOffsetXMLScanner(handler, spreadsheetMLPart, start, decodeRawText(b.file.view))
	handler.scanner = scanner
	scanner.hintSize(end - start)
	reader := &nulCheckReader{inner: newRangeReader(b.file.source, start, end, b.budget, b.closed)}
	err := scanner.scan(reader)
	if errors.Is(err, errReadStopped) || errors.Is(err, errSheetEnded) {
		return nil
	}
	return err
}

var _ io.Reader = (*nulCheckReader)(nil)
