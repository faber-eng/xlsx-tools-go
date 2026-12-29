package xlsx

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"
	"slices"
)

const (
	xlsMaxColumns     = 256
	xlsMaxRows        = 65536
	xlsMaxPendingRows = 1024
	bofWorksheet      = 0x0010
	noPendingRow      = -1
)

type xlsSheetRows struct {
	rowConversion
	sheetName     string
	complete      bool
	started       bool
	depth         int
	present       [xlsMaxRows >> 3]byte
	windowStart   int
	windowRows    []int
	windowValues  [][]Value
	windowChars   []int
	windowTotal   int
	rowHint       int
	lastEmitted   int
	lastQueued    int
	pendingRow    int
	pendingColumn int
	stringOpen    bool
	assembler     *unicodeStringAssembler
	textScratch   []byte
}

func newXlsSheetRows(conversion rowConversion, sheetName string) *xlsSheetRows {
	handler := &xlsSheetRows{rowConversion: conversion, sheetName: sheetName, lastEmitted: -1, pendingRow: noPendingRow}
	handler.assembler = newUnicodeStringAssembler(handler.formulaText,
		fmt.Sprintf("The sheet %q has a formula text that ends inside a string.", sheetName))
	return handler
}

func (h *xlsSheetRows) finished() bool {
	return h.complete
}

func (h *xlsSheetRows) record(id uint16, body []byte, streamOffset int64) error {
	if !h.started {
		return h.firstRecord(id, body, streamOffset)
	}
	if h.stringOpen && id != recContinue {
		if err := h.assembler.end(); err != nil {
			return err
		}
		h.stringOpen = false
	}
	if id == recBOF {
		h.depth++
		if h.depth > biffMaxSubstreamDepth {
			return badXLS(fmt.Sprintf("The sheet %q has substreams nested more than %d levels deep.", h.sheetName, biffMaxSubstreamDepth))
		}
		return nil
	}
	if id == recEOF {
		h.depth--
		if h.depth == 0 {
			return h.finish()
		}
		return nil
	}
	if h.depth != 1 {
		return nil
	}
	switch id {
	case recRow:
		if len(body) < 2 {
			return shortRecord(id, streamOffset)
		}
		h.markPresent(int(binary.LittleEndian.Uint16(body)))
	case recBlank:
		return h.blank(body, streamOffset)
	case recMulBlank:
		return h.mulBlank(body, streamOffset)
	case recNumber:
		return h.number(body, streamOffset)
	case recRK:
		return h.rk(body, streamOffset)
	case recMulRK:
		return h.mulRK(body, streamOffset)
	case recLabelSST:
		return h.labelSST(body, streamOffset)
	case recLabel, recRString:
		return h.label(id, body, streamOffset)
	case recBoolErr:
		return h.boolErr(body, streamOffset)
	case recFormula:
		return h.formula(body, streamOffset)
	case recString:
		return h.stringRecord(body)
	case recContinue:
		if h.stringOpen {
			return h.assembler.continueWith(body)
		}
	case recDBCell:
		h.pendingRow = noPendingRow
		return h.flushAll()
	}
	return nil
}

func (h *xlsSheetRows) firstRecord(id uint16, body []byte, streamOffset int64) error {
	if id != recBOF {
		return badXLS(fmt.Sprintf("The sheet %q does not start with a BOF record.", h.sheetName))
	}
	if len(body) < 4 {
		return shortRecord(id, streamOffset)
	}
	if binary.LittleEndian.Uint16(body[2:]) != bofWorksheet {
		return readError(CodeUnsupported, fmt.Sprintf("The sheet %q is not a worksheet. The reader reads only worksheets.", h.sheetName))
	}
	h.started = true
	h.depth = 1
	return nil
}

func (h *xlsSheetRows) finish() error {
	h.pendingRow = noPendingRow
	if err := h.flushAll(); err != nil {
		return err
	}
	if err := h.emitPresentBefore(xlsMaxRows); err != nil {
		return err
	}
	h.complete = true
	return nil
}

func (h *xlsSheetRows) markPresent(row int) {
	h.present[row>>3] |= 1 << (row & 7)
}

func (h *xlsSheetRows) checkColumn(row, column int) error {
	if column >= xlsMaxColumns {
		return badXLS(fmt.Sprintf("Row %d has a cell in column %d, past the .xls limit of %d columns.", row+1, column+1, xlsMaxColumns))
	}
	return nil
}

func (h *xlsSheetRows) blank(body []byte, streamOffset int64) error {
	if len(body) < 6 {
		return shortRecord(recBlank, streamOffset)
	}
	row := int(binary.LittleEndian.Uint16(body))
	h.pendingRow = noPendingRow
	if err := h.checkColumn(row, int(binary.LittleEndian.Uint16(body[2:]))); err != nil {
		return err
	}
	h.markPresent(row)
	return nil
}

func (h *xlsSheetRows) mulBlank(body []byte, streamOffset int64) error {
	length := len(body)
	if length < 8 || (length-6)%2 != 0 {
		return shortRecord(recMulBlank, streamOffset)
	}
	count := (length - 6) / 2
	row := int(binary.LittleEndian.Uint16(body))
	first := int(binary.LittleEndian.Uint16(body[2:]))
	if first+count-1 != int(binary.LittleEndian.Uint16(body[length-2:])) {
		return shortRecord(recMulBlank, streamOffset)
	}
	h.pendingRow = noPendingRow
	if err := h.checkColumn(row, first+count-1); err != nil {
		return err
	}
	h.markPresent(row)
	return nil
}

func (h *xlsSheetRows) number(body []byte, streamOffset int64) error {
	if len(body) < 14 {
		return shortRecord(recNumber, streamOffset)
	}
	row := int(binary.LittleEndian.Uint16(body))
	column := int(binary.LittleEndian.Uint16(body[2:]))
	h.pendingRow = noPendingRow
	if err := h.checkColumn(row, column); err != nil {
		return err
	}
	value, err := h.numberValue(row, column, int(binary.LittleEndian.Uint16(body[4:])), math.Float64frombits(binary.LittleEndian.Uint64(body[6:])))
	if err != nil {
		return err
	}
	return h.put(row, column, value)
}

func (h *xlsSheetRows) rk(body []byte, streamOffset int64) error {
	if len(body) < 10 {
		return shortRecord(recRK, streamOffset)
	}
	row := int(binary.LittleEndian.Uint16(body))
	column := int(binary.LittleEndian.Uint16(body[2:]))
	h.pendingRow = noPendingRow
	if err := h.checkColumn(row, column); err != nil {
		return err
	}
	value, err := h.numberValue(row, column, int(binary.LittleEndian.Uint16(body[4:])), decodeRK(binary.LittleEndian.Uint32(body[6:])))
	if err != nil {
		return err
	}
	return h.put(row, column, value)
}

func (h *xlsSheetRows) mulRK(body []byte, streamOffset int64) error {
	length := len(body)
	if length < 12 || (length-6)%6 != 0 {
		return shortRecord(recMulRK, streamOffset)
	}
	count := (length - 6) / 6
	row := int(binary.LittleEndian.Uint16(body))
	first := int(binary.LittleEndian.Uint16(body[2:]))
	if first+count-1 != int(binary.LittleEndian.Uint16(body[length-2:])) {
		return shortRecord(recMulRK, streamOffset)
	}
	h.pendingRow = noPendingRow
	if err := h.checkColumn(row, first+count-1); err != nil {
		return err
	}
	for index := 0; index < count; index++ {
		position := 4 + index*6
		value, err := h.numberValue(row, first+index, int(binary.LittleEndian.Uint16(body[position:])), decodeRK(binary.LittleEndian.Uint32(body[position+2:])))
		if err != nil {
			return err
		}
		if err := h.put(row, first+index, value); err != nil {
			return err
		}
	}
	return nil
}

func (h *xlsSheetRows) labelSST(body []byte, streamOffset int64) error {
	if len(body) < 10 {
		return shortRecord(recLabelSST, streamOffset)
	}
	row := int(binary.LittleEndian.Uint16(body))
	column := int(binary.LittleEndian.Uint16(body[2:]))
	h.pendingRow = noPendingRow
	if err := h.checkColumn(row, column); err != nil {
		return err
	}
	index := binary.LittleEndian.Uint32(body[6:])
	var text string
	found := false
	if h.strings != nil {
		text, found = h.strings.get(int(index))
	}
	if !found {
		return h.badCell(row, column, fmt.Sprintf("it points to the shared string %d, which does not exist", index))
	}
	return h.put(row, column, Text(text))
}

func (h *xlsSheetRows) label(id uint16, body []byte, streamOffset int64) error {
	if len(body) < 8 {
		return shortRecord(id, streamOffset)
	}
	row := int(binary.LittleEndian.Uint16(body))
	column := int(binary.LittleEndian.Uint16(body[2:]))
	h.pendingRow = noPendingRow
	if err := h.checkColumn(row, column); err != nil {
		return err
	}
	var err error
	h.textScratch, err = appendUnicodeString(h.textScratch[:0], body[6:], id, streamOffset)
	if err != nil {
		return err
	}
	return h.put(row, column, Text(string(h.textScratch)))
}

func (h *xlsSheetRows) boolErr(body []byte, streamOffset int64) error {
	if len(body) < 8 {
		return shortRecord(recBoolErr, streamOffset)
	}
	row := int(binary.LittleEndian.Uint16(body))
	column := int(binary.LittleEndian.Uint16(body[2:]))
	h.pendingRow = noPendingRow
	if err := h.checkColumn(row, column); err != nil {
		return err
	}
	code := body[6]
	if body[7] == 0 {
		return h.put(row, column, Bool(code != 0))
	}
	return h.put(row, column, Text(errorText(code)))
}

func (h *xlsSheetRows) formula(body []byte, streamOffset int64) error {
	if len(body) < 14 {
		return shortRecord(recFormula, streamOffset)
	}
	row := int(binary.LittleEndian.Uint16(body))
	column := int(binary.LittleEndian.Uint16(body[2:]))
	h.pendingRow = noPendingRow
	if err := h.checkColumn(row, column); err != nil {
		return err
	}
	if binary.LittleEndian.Uint16(body[12:]) != 0xffff {
		value, err := h.numberValue(row, column, int(binary.LittleEndian.Uint16(body[4:])), math.Float64frombits(binary.LittleEndian.Uint64(body[6:])))
		if err != nil {
			return err
		}
		return h.put(row, column, value)
	}
	detail := body[8]
	switch body[6] {
	case 0:
		h.markPresent(row)
		h.pendingRow = row
		h.pendingColumn = column
	case 1:
		return h.put(row, column, Bool(detail != 0))
	case 2:
		return h.put(row, column, Text(errorText(detail)))
	case 3:
		return h.put(row, column, Text(""))
	default:
		h.markPresent(row)
	}
	return nil
}

func (h *xlsSheetRows) stringRecord(body []byte) error {
	if h.pendingRow == noPendingRow {
		return nil
	}
	h.stringOpen = true
	return h.assembler.begin(body)
}

func (h *xlsSheetRows) formulaText(text []byte) error {
	row := h.pendingRow
	h.pendingRow = noPendingRow
	if row == noPendingRow {
		return nil
	}
	return h.put(row, h.pendingColumn, Text(string(text)))
}

func (h *xlsSheetRows) numberValue(row, column, style int, number float64) (Value, error) {
	if math.IsNaN(number) || math.IsInf(number, 0) {
		return Value{}, h.badCell(row, column, "the number is not finite")
	}
	if h.dateStyles != nil && h.dateStyles.isDate(style) {
		if moment, valid := serialToDate(number, h.date1904, h.location); valid {
			return Date(moment), nil
		}
	}
	return Number(number), nil
}

func (h *xlsSheetRows) badCell(row, column int, reason string) error {
	reference := string(appendCellReference(nil, row, column))
	return readError(CodeBadValue, fmt.Sprintf("Cell %s is not valid: %s", reference, reason))
}

func (h *xlsSheetRows) orderError(row int) error {
	return readError(CodeUnsupported, fmt.Sprintf("The sheet %q has a cell in row %d after row %d. The reader sorts %d rows at most. Open the file in Excel and save it again.",
		h.sheetName, row+1, h.lastEmitted+1, xlsMaxPendingRows))
}

func (h *xlsSheetRows) locate(row int) (int, bool) {
	if count := len(h.windowRows); count > h.windowStart && h.windowRows[count-1] == row {
		return count - 1, true
	}
	index, found := slices.BinarySearch(h.windowRows[h.windowStart:], row)
	return h.windowStart + index, found
}

func (h *xlsSheetRows) put(row, column int, value Value) error {
	if h.textLimit != nil && value.kind == ValueText {
		if err := h.textLimit.spend(value.text); err != nil {
			return err
		}
	}
	h.markPresent(row)
	if row <= h.lastEmitted {
		return h.orderError(row)
	}
	index, found := h.locate(row)
	if !found {
		if len(h.windowRows)-h.windowStart >= xlsMaxPendingRows {
			if err := h.flushLowest(); err != nil {
				return err
			}
			if row <= h.lastEmitted {
				return h.orderError(row)
			}
			index, _ = h.locate(row)
		}
		if index == len(h.windowRows) {
			h.windowRows = append(h.windowRows, row)
			h.windowValues = append(h.windowValues, make([]Value, 0, max(column+1, h.rowHint)))
			h.windowChars = append(h.windowChars, 0)
		} else {
			h.windowRows = slices.Insert(h.windowRows, index, row)
			h.windowValues = slices.Insert(h.windowValues, index, make([]Value, 0, max(column+1, h.rowHint)))
			h.windowChars = slices.Insert(h.windowChars, index, 0)
		}
	}
	values := h.windowValues[index]
	delta := 0
	if column < len(values) {
		if values[column].kind == ValueText {
			delta -= len(values[column].text)
		}
	} else {
		for len(values) < column {
			values = append(values, Value{})
		}
		values = append(values, Value{})
	}
	values[column] = value
	h.windowValues[index] = values
	if value.kind == ValueText {
		delta += len(value.text)
	}
	if delta == 0 {
		return nil
	}
	h.windowChars[index] += delta
	h.windowTotal += delta
	for h.windowTotal > maxRowTextBytes && len(h.windowRows)-h.windowStart > 1 {
		if err := h.flushLowest(); err != nil {
			return err
		}
	}
	return nil
}

func (h *xlsSheetRows) flushLowest() error {
	first := h.windowStart
	row := h.windowRows[first]
	values := h.windowValues[first]
	h.windowTotal -= h.windowChars[first]
	h.windowValues[first] = nil
	h.windowStart++
	if h.windowStart == xlsMaxPendingRows {
		h.dropFlushed()
	}
	return h.emitRow(row, values)
}

func (h *xlsSheetRows) dropFlushed() {
	h.windowRows = slices.Delete(h.windowRows, 0, h.windowStart)
	h.windowValues = slices.Delete(h.windowValues, 0, h.windowStart)
	h.windowChars = slices.Delete(h.windowChars, 0, h.windowStart)
	h.windowStart = 0
}

func (h *xlsSheetRows) flushAll() error {
	rows, values := h.windowRows[h.windowStart:], h.windowValues[h.windowStart:]
	h.windowRows, h.windowValues, h.windowChars = h.windowRows[:0], h.windowValues[:0], h.windowChars[:0]
	h.windowStart, h.windowTotal = 0, 0
	defer clear(values)
	for index := range rows {
		if err := h.emitRow(rows[index], values[index]); err != nil {
			return err
		}
	}
	return nil
}

func (h *xlsSheetRows) emitRow(row int, values []Value) error {
	if err := h.emitPresentBefore(row); err != nil {
		return err
	}
	length := len(values)
	for length > 0 && values[length-1].kind == ValueEmpty {
		length--
	}
	h.rowHint = length
	if length == 0 {
		return h.queue(row, nil)
	}
	return h.queue(row, values[:length])
}

func (h *xlsSheetRows) emitPresentBefore(limit int) error {
	row := h.lastEmitted + 1
	for row < limit {
		pending := h.present[row>>3] >> (row & 7)
		if pending == 0 {
			row = (row | 7) + 1
			continue
		}
		row += bits.TrailingZeros8(pending)
		if row >= limit {
			break
		}
		if err := h.queue(row, nil); err != nil {
			return err
		}
		row++
	}
	return nil
}

func (h *xlsSheetRows) queue(row int, values []Value) error {
	number := row + 1
	if h.blankRows {
		for missing := h.lastQueued + 1; missing < number; missing++ {
			if !h.yield(ReadRow{Number: missing}, nil) {
				return errReadStopped
			}
		}
	}
	h.lastQueued = number
	h.lastEmitted = row
	if !h.yield(ReadRow{Number: number, Values: values}, nil) {
		return errReadStopped
	}
	return nil
}
