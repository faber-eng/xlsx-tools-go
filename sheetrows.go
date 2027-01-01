package xlsx

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"
)

const (
	maxSheetRows     = 1048576
	maxRowCells      = 16384
	maxRowTextBytes  = 67108864
	maxNumberPreview = 40
)

var (
	errReadStopped = errors.New("xlsx: the caller stopped the read")
	errSheetEnded  = errors.New("xlsx: the sheet data ended")
)

type cellKindCode uint8

const (
	cellNumber cellKindCode = iota
	cellShared
	cellInline
	cellFormulaText
	cellBoolean
	cellError
	cellISODate
	cellOtherText
)

type rowConversion struct {
	textLimit  *textBudget
	strings    *sharedStringTable
	dateStyles *dateStyleFlags
	date1904   bool
	location   *time.Location
	blankRows  bool
	formulas   bool
	yield      func(ReadRow, error) bool
}

type sheetRowsHandler struct {
	rowConversion
	scanner       *xmlScanner
	finished      bool
	rowOpen       bool
	wantText      bool
	lastRow       int
	rowNumber     int
	rowHint       int
	rowTextBytes  int
	values        []Value
	column        int
	cellColumn    int
	cellType      cellKindCode
	cellStyle     int
	hasValue      bool
	inValue       bool
	inInline      bool
	inInlineText  bool
	phoneticDepth int
	valueText     []byte
	inlineText    []byte
	runStart      int
	decoded       []byte
	formula       *sheetFormulas
}

func newSheetRowsHandler(conversion rowConversion) *sheetRowsHandler {
	handler := &sheetRowsHandler{rowConversion: conversion}
	if conversion.formulas {
		handler.formula = &sheetFormulas{}
	}
	return handler
}

func (h *sheetRowsHandler) wantsText() bool {
	return h.wantText
}

func parseRowNumber(text []byte, found bool) int {
	if !found {
		return 0
	}
	number, valid := jsToNumber(text)
	if !valid || number != math.Trunc(number) || math.IsInf(number, 0) || number < 0 {
		return 0
	}
	if number > maxSheetRows {
		return maxSheetRows + 1
	}
	return int(number)
}

func columnOfReference(reference []byte) int {
	column := 0
	index := 0
	for ; index < len(reference); index++ {
		code := reference[index]
		switch {
		case code >= 'A' && code <= 'Z':
			column = column*26 + int(code-'A') + 1
		case code >= 'a' && code <= 'z':
			column = column*26 + int(code-'a') + 1
		default:
			return finishColumn(index, column)
		}
		if column > maxRowCells+1 {
			return maxRowCells
		}
	}
	return finishColumn(index, column)
}

func finishColumn(letters, column int) int {
	if letters == 0 {
		return -1
	}
	return column - 1
}

func (h *sheetRowsHandler) open(name []byte, attributes *xmlAttributes) error {
	switch string(name) {
	case "c":
		return h.openCell(attributes)
	case "v":
		h.inValue = true
		h.hasValue = true
		h.valueText = h.valueText[:0]
		h.wantText = true
	case "row":
		return h.openRow(attributes)
	case "sheetData":
		h.scanner.markElement()
	case "extLst":
		h.scanner.skipElement("extLst")
	case "is":
		h.inInline = true
		h.inlineText = h.inlineText[:0]
		h.runStart = 0
		h.hasValue = true
	case "t":
		if h.inInline && h.phoneticDepth == 0 {
			h.endRun()
			h.inInlineText = true
			h.wantText = true
		}
	case "rPh":
		if h.inInline {
			h.phoneticDepth++
		}
	case "f":
		if h.formula != nil {
			h.formula.open(attributes)
			h.updateWantText()
		}
	}
	return nil
}

func (h *sheetRowsHandler) text(text []byte) error {
	if h.inValue {
		h.valueText = append(h.valueText, text...)
		return h.checkText(len(h.valueText), len(text))
	}
	if h.inInlineText {
		h.inlineText = append(h.inlineText, text...)
		return h.checkText(len(h.inlineText), len(text))
	}
	if h.formula != nil && h.formula.inFormula {
		h.formula.text = append(h.formula.text, text...)
		return h.checkText(len(h.formula.text), len(text))
	}
	return nil
}

func (h *sheetRowsHandler) checkText(cellBytes, added int) error {
	if cellBytes > maxXMLTokenBytes {
		return readError(CodeLimit, fmt.Sprintf("A cell text is longer than %d bytes", maxXMLTokenBytes))
	}
	h.rowTextBytes += added
	if h.rowTextBytes > maxRowTextBytes {
		return readError(CodeLimit, fmt.Sprintf("Row %d holds more than %d bytes of text", h.rowNumber, maxRowTextBytes))
	}
	return nil
}

func (h *sheetRowsHandler) close(name []byte) error {
	switch string(name) {
	case "c":
		return h.closeCell()
	case "v":
		h.inValue = false
		h.updateWantText()
	case "is":
		h.inInline = false
	case "t":
		if h.inInlineText {
			h.inInlineText = false
			h.updateWantText()
		}
	case "rPh":
		if h.inInline {
			h.phoneticDepth--
		}
	case "f":
		if h.formula != nil && h.formula.inFormula {
			h.formula.inFormula = false
			h.updateWantText()
		}
	case "row":
		return h.closeRow()
	case "sheetData":
		if err := h.scanner.endMarkedElement(); err != nil {
			return err
		}
		if h.rowOpen {
			return h.scanner.fail("the rows end inside a row")
		}
		h.finished = true
		return errSheetEnded
	}
	return nil
}

func (h *sheetRowsHandler) updateWantText() {
	h.wantText = h.inValue || h.inInlineText || (h.formula != nil && h.formula.inFormula)
}

func (h *sheetRowsHandler) openRow(attributes *xmlAttributes) error {
	if h.rowOpen {
		return h.scanner.fail("a row starts inside a row")
	}
	h.rowOpen = true
	declaredText, found := attributes.get("r")
	declared := parseRowNumber(declaredText, found)
	number := h.lastRow + 1
	if declared > h.lastRow {
		number = declared
	}
	if number > maxSheetRows {
		return readError(CodeBadValue, fmt.Sprintf("The sheet has a row past the Excel limit of %d rows", maxSheetRows))
	}
	h.rowNumber = number
	h.values = nil
	h.column = -1
	h.rowTextBytes = 0
	if h.formula != nil {
		h.formula.evict(number)
	}
	return nil
}

func (h *sheetRowsHandler) closeRow() error {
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
	if h.blankRows {
		for missing := h.lastRow + 1; missing < h.rowNumber; missing++ {
			if !h.yield(ReadRow{Number: missing}, nil) {
				return errReadStopped
			}
		}
	}
	h.lastRow = h.rowNumber
	h.rowHint = length
	h.values = nil
	if !h.yield(ReadRow{Number: h.rowNumber, Values: values}, nil) {
		return errReadStopped
	}
	return nil
}

func (h *sheetRowsHandler) openCell(attributes *xmlAttributes) error {
	column := -1
	if reference, found := attributes.get("r"); found {
		column = columnOfReference(reference)
	}
	if column == -1 {
		column = h.column + 1
	}
	if column >= maxRowCells {
		return readError(CodeLimit, fmt.Sprintf("Row %d has more than %d cells", h.rowNumber, maxRowCells))
	}
	h.cellColumn = column
	h.column = column
	h.cellType = cellKindOf(attributes)
	h.cellStyle = -1
	if style, found := attributes.get("s"); found {
		if number, valid := jsToNumber(style); valid && number >= 0 && number < maxStyleEntries && number == float64(int(number)) {
			h.cellStyle = int(number)
		}
	} else {
		h.cellStyle = 0
	}
	h.hasValue = false
	h.valueText = h.valueText[:0]
	h.inlineText = h.inlineText[:0]
	h.runStart = 0
	if h.formula != nil {
		h.formula.kind = formulaNone
	}
	return nil
}

func cellKindOf(attributes *xmlAttributes) cellKindCode {
	typeText, found := attributes.get("t")
	if !found {
		return cellNumber
	}
	switch string(typeText) {
	case "", "n":
		return cellNumber
	case "s":
		return cellShared
	case "inlineStr":
		return cellInline
	case "str":
		return cellFormulaText
	case "b":
		return cellBoolean
	case "e":
		return cellError
	case "d":
		return cellISODate
	}
	return cellOtherText
}

func (h *sheetRowsHandler) closeCell() error {
	if h.formula != nil && h.formula.kind != formulaNone {
		stored, err := h.closeFormulaCell()
		if err != nil || stored {
			return err
		}
	}
	if !h.hasValue {
		return nil
	}
	value, err := h.cellValue()
	if err != nil {
		return err
	}
	if h.textLimit != nil && value.kind == ValueText {
		if err := h.textLimit.spend(value.text); err != nil {
			return err
		}
	}
	h.store(value)
	return nil
}

func (h *sheetRowsHandler) store(value Value) {
	column := h.cellColumn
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

func (h *sheetRowsHandler) cellValue() (Value, error) {
	text := h.valueText
	switch h.cellType {
	case cellNumber:
		return h.numberValue(text)
	case cellShared:
		number, valid := jsToNumber(text)
		if valid && h.strings != nil && number >= 0 && number == float64(int(number)) {
			if value, found := h.strings.get(int(number)); found {
				return Text(value), nil
			}
		}
		return Value{}, h.badCell(fmt.Sprintf("it points to the shared string %s, which does not exist", text))
	case cellInline:
		h.endRun()
		return Text(validUTF8String(h.inlineText)), nil
	case cellFormulaText:
		return h.textValue(text), nil
	case cellBoolean:
		return Bool(string(text) == "1" || string(text) == "true"), nil
	case cellISODate:
		if moment, valid := parseISODate(string(text), h.location); valid {
			return Date(moment), nil
		}
	}
	return Text(validUTF8String(text)), nil
}

func (h *sheetRowsHandler) endRun() {
	h.inlineText, h.decoded = appendDecodedRun(h.inlineText, h.runStart, h.decoded)
	h.runStart = len(h.inlineText)
}

func (h *sheetRowsHandler) textValue(text []byte) Value {
	if hasEscapes(text) {
		h.decoded = appendDecodedEscapes(h.decoded[:0], text)
		text = h.decoded
	}
	return Text(validUTF8String(text))
}

func (h *sheetRowsHandler) numberValue(text []byte) (Value, error) {
	if len(text) == 0 {
		return Value{}, nil
	}
	number, valid := jsToNumber(text)
	if !valid {
		preview := string(text)
		if len(preview) > maxNumberPreview {
			preview = preview[:maxNumberPreview] + "..."
		}
		return Value{}, h.badCell(strconv.Quote(preview) + " is not a number")
	}
	if h.dateStyles != nil && h.dateStyles.isDate(h.cellStyle) {
		if moment, valid := serialToDate(number, h.date1904, h.location); valid {
			return Date(moment), nil
		}
	}
	return Number(number), nil
}

func (h *sheetRowsHandler) badCell(reason string) error {
	reference := string(appendCellReference(nil, h.rowNumber-1, h.cellColumn))
	return readError(CodeBadValue, fmt.Sprintf("Cell %s is not valid: %s", reference, reason))
}
