package xlsx

import (
	"fmt"
	"strings"
)

const (
	maxHTMLTableDepth = 16
	maxHTMLColspan    = 1000
	maxHTMLRowspan    = 65534
	coveredBlockSize  = 64
)

type htmlTableListener interface {
	tableOpen(depth int, offset int64) error
	tableClose(depth int, endOffset int64) error
	rowOpen(depth int) error
	rowClose(depth int) error
	cellOpen(depth int, name []byte, attributes *htmlAttributes) error
	cellClose(depth int) error
}

type htmlTableTracker struct {
	listener htmlTableListener
	depth    int
	cell     [maxHTMLTableDepth + 2]bool
	row      [maxHTMLTableDepth + 2]bool
}

func (t *htmlTableTracker) startTag(name []byte, attributes *htmlAttributes, offset int64) error {
	switch string(name) {
	case "table":
		if t.depth > 0 && !t.cell[t.depth] {
			if err := t.closeTable(offset); err != nil {
				return err
			}
		}
		if t.depth >= maxHTMLTableDepth {
			return readError(CodeLimit, fmt.Sprintf("The HTML tables are nested more than %d levels deep.", maxHTMLTableDepth))
		}
		t.depth++
		t.cell[t.depth] = false
		t.row[t.depth] = false
		return t.listener.tableOpen(t.depth, offset)
	case "tr":
		if t.depth == 0 {
			return nil
		}
		if err := t.closeRow(); err != nil {
			return err
		}
		return t.openRow()
	case "td", "th":
		if t.depth == 0 {
			return nil
		}
		if err := t.closeCell(); err != nil {
			return err
		}
		if !t.row[t.depth] {
			if err := t.openRow(); err != nil {
				return err
			}
		}
		t.cell[t.depth] = true
		return t.listener.cellOpen(t.depth, name, attributes)
	case "caption":
		if t.depth == 0 {
			return nil
		}
		if err := t.closeCell(); err != nil {
			return err
		}
		t.cell[t.depth] = true
		return t.listener.cellOpen(t.depth, name, attributes)
	case "thead", "tbody", "tfoot":
		if t.depth > 0 {
			return t.closeRow()
		}
	}
	return nil
}

func (t *htmlTableTracker) endTag(name []byte, endOffset int64) error {
	if t.depth == 0 {
		return nil
	}
	switch string(name) {
	case "table":
		return t.closeTable(endOffset)
	case "td", "th", "caption":
		return t.closeCell()
	case "tr", "thead", "tbody", "tfoot":
		return t.closeRow()
	}
	return nil
}

func (t *htmlTableTracker) finish(endOffset int64) error {
	for t.depth > 0 {
		if err := t.closeTable(endOffset); err != nil {
			return err
		}
	}
	return nil
}

func (t *htmlTableTracker) openRow() error {
	t.row[t.depth] = true
	return t.listener.rowOpen(t.depth)
}

func (t *htmlTableTracker) closeCell() error {
	if !t.cell[t.depth] {
		return nil
	}
	t.cell[t.depth] = false
	return t.listener.cellClose(t.depth)
}

func (t *htmlTableTracker) closeRow() error {
	if err := t.closeCell(); err != nil {
		return err
	}
	if !t.row[t.depth] {
		return nil
	}
	t.row[t.depth] = false
	return t.listener.rowClose(t.depth)
}

func (t *htmlTableTracker) closeTable(endOffset int64) error {
	if err := t.closeRow(); err != nil {
		return err
	}
	err := t.listener.tableClose(t.depth, endOffset)
	t.depth--
	return err
}

func isNonBreakingSpaceAt(text []byte, index int) bool {
	return text[index] == 0xc2 && index+1 < len(text) && text[index+1] == 0xa0
}

func collapsedSpaceWidth(text []byte, index int) int {
	switch text[index] {
	case ' ', '\t', '\n', '\r', '\f':
		return 1
	case 0xc2:
		if isNonBreakingSpaceAt(text, index) {
			return 2
		}
	}
	return 0
}

type htmlCellText struct {
	out              []byte
	pendingSpace     bool
	endsWithLineFeed bool
}

func (c *htmlCellText) reset() {
	c.out = c.out[:0]
	c.pendingSpace = false
	c.endsWithLineFeed = false
}

func (c *htmlCellText) append(piece []byte) error {
	length := len(piece)
	index := 0
	for index < length {
		if width := collapsedSpaceWidth(piece, index); width > 0 {
			if len(c.out) > 0 && !c.endsWithLineFeed {
				c.pendingSpace = true
			}
			index += width
			continue
		}
		end := index + 1
		for end < length && collapsedSpaceWidth(piece, end) == 0 {
			end++
		}
		if c.pendingSpace {
			c.out = append(c.out, ' ')
			c.pendingSpace = false
		}
		c.out = append(c.out, piece[index:end]...)
		c.endsWithLineFeed = false
		index = end
	}
	if len(c.out) > maxXMLTokenBytes {
		return readError(CodeLimit, fmt.Sprintf("A cell text is longer than %d bytes", maxXMLTokenBytes))
	}
	return nil
}

func (c *htmlCellText) lineBreak(always bool) {
	if len(c.out) == 0 {
		return
	}
	if !always && c.endsWithLineFeed {
		return
	}
	c.pendingSpace = false
	c.out = append(c.out, '\n')
	c.endsWithLineFeed = true
}

func (c *htmlCellText) finish() []byte {
	end := len(c.out)
	for end > 0 && c.out[end-1] == '\n' {
		end--
	}
	return c.out[:end]
}

func isExcelSpacerRow(attributes *htmlAttributes) bool {
	if attributes == nil {
		return false
	}
	if height, found := attributes.get("height"); !found || string(height) != "0" {
		return false
	}
	style, found := attributes.get("style")
	if !found {
		return false
	}
	compact := strings.ToLower(strings.Join(strings.FieldsFunc(string(style), isJSSpace), ""))
	return strings.Contains(compact, "display:none")
}

func spanOf(attributes *htmlAttributes, name string, maximum int) int {
	if attributes == nil {
		return 1
	}
	text, found := attributes.get(name)
	if !found {
		return 1
	}
	index := 0
	for index < len(text) && isJSSpace(rune(text[index])) {
		index++
	}
	negative := false
	if index < len(text) && (text[index] == '+' || text[index] == '-') {
		negative = text[index] == '-'
		index++
	}
	start := index
	value := 0
	for index < len(text) && text[index] >= '0' && text[index] <= '9' {
		if value < 1<<24 {
			value = value*10 + int(text[index]-'0')
		}
		index++
	}
	if index == start || negative || value < 1 {
		return 1
	}
	return min(value, maximum)
}

type htmlConversion struct {
	text    *textBudget
	typing  textTyping
	formats *htmlClassFormats
}

type htmlRowsHandler struct {
	conversion      htmlConversion
	tracker         htmlTableTracker
	yield           func(ReadRow, error) bool
	wanting         bool
	rowNumber       int
	values          []Value
	column          int
	rowTextBytes    int
	coveredUntil    []int32
	coveredBlockMin []int32
	hintBuffer      []byte
	inCell          bool
	cellIsCaption   bool
	cellColumnSpan  int
	cellRowSpan     int
	hints           textHints
	hasHints        bool
	nextRowIsSpacer bool
	rowIsSpacer     bool
	cellText        htmlCellText
	rowHint         int
	classKey        []byte
}

func newHTMLRowsHandler(conversion htmlConversion, yield func(ReadRow, error) bool) *htmlRowsHandler {
	handler := &htmlRowsHandler{conversion: conversion, yield: yield, cellColumnSpan: 1, cellRowSpan: 1}
	handler.tracker.listener = handler
	return handler
}

func (h *htmlRowsHandler) wantsText() bool {
	return h.wanting
}

func (h *htmlRowsHandler) startTag(name []byte, attributes *htmlAttributes, offset int64) error {
	if h.tracker.depth == 1 && string(name) == "tr" {
		h.nextRowIsSpacer = isExcelSpacerRow(attributes)
	}
	if err := h.tracker.startTag(name, attributes, offset); err != nil {
		return err
	}
	if h.inCell && h.tracker.depth == 1 && !h.cellIsCaption {
		switch string(name) {
		case "br":
			h.cellText.lineBreak(true)
		default:
			if isLineBlock(name) {
				h.cellText.lineBreak(false)
			}
		}
	}
	return nil
}

func isLineBlock(name []byte) bool {
	switch string(name) {
	case "p", "div", "li":
		return true
	}
	return false
}

func (h *htmlRowsHandler) endTag(name []byte, _ int64, endOffset int64) error {
	if h.inCell && h.tracker.depth == 1 && !h.cellIsCaption && isLineBlock(name) {
		h.cellText.lineBreak(false)
	}
	return h.tracker.endTag(name, endOffset)
}

func (h *htmlRowsHandler) text(text []byte) error {
	return h.cellText.append(text)
}

func (h *htmlRowsHandler) styleText(_ []byte) error {
	return nil
}

func (h *htmlRowsHandler) finish(endOffset int64) error {
	return h.tracker.finish(endOffset)
}

func (h *htmlRowsHandler) tableOpen(depth int, _ int64) error {
	if depth > 1 {
		h.wanting = false
	}
	return nil
}

func (h *htmlRowsHandler) tableClose(depth int, _ int64) error {
	if depth == 2 {
		h.wanting = h.inCell && !h.cellIsCaption
	}
	return nil
}

func (h *htmlRowsHandler) rowOpen(depth int) error {
	if depth != 1 {
		return nil
	}
	h.rowNumber++
	if h.rowNumber > maxSheetRows {
		return readError(CodeBadValue, fmt.Sprintf("The sheet has a row past the Excel limit of %d rows", maxSheetRows))
	}
	h.values = nil
	h.column = 0
	h.rowTextBytes = 0
	h.rowIsSpacer = h.nextRowIsSpacer
	h.nextRowIsSpacer = false
	return nil
}

func (h *htmlRowsHandler) rowClose(depth int) error {
	if depth != 1 {
		return nil
	}
	values := h.values
	length := len(values)
	for length > 0 && values[length-1].kind == ValueEmpty {
		length--
	}
	values = values[:length]
	h.values = nil
	h.rowHint = length
	if h.rowIsSpacer && length == 0 {
		h.rowNumber--
		return nil
	}
	if length == 0 {
		values = nil
	}
	if !h.yield(ReadRow{Number: h.rowNumber, Values: values}, nil) {
		return errReadStopped
	}
	return nil
}

func (h *htmlRowsHandler) cellOpen(depth int, name []byte, attributes *htmlAttributes) error {
	if depth != 1 {
		return nil
	}
	h.inCell = true
	h.cellIsCaption = string(name) == "caption"
	h.cellText.reset()
	h.wanting = !h.cellIsCaption
	if h.cellIsCaption || attributes == nil {
		return nil
	}
	h.cellColumnSpan = spanOf(attributes, "colspan", maxHTMLColspan)
	h.cellRowSpan = spanOf(attributes, "rowspan", maxHTMLRowspan)
	element := "td"
	if string(name) == "th" {
		element = "th"
	}
	h.hasHints = h.readHints(attributes, element)
	return nil
}

func (h *htmlRowsHandler) cellClose(depth int) error {
	if depth != 1 {
		return nil
	}
	h.inCell = false
	h.wanting = false
	if h.cellIsCaption {
		return nil
	}
	return h.placeCell()
}

func (h *htmlRowsHandler) readHints(attributes *htmlAttributes, element string) bool {
	hints := &h.hints
	*hints = textHints{}
	hints.num, hints.hasNum = attributes.get("x:num")
	hints.str, hints.hasStr = attributes.get("x:str")
	hints.boolean, hints.hasBool = attributes.get("x:bool")
	hints.err, hints.hasErr = attributes.get("x:err")
	h.ownHints()
	kind := formatKindNone
	if style, found := attributes.get("style"); found {
		kind = inlineFormatKind(string(style))
	}
	if kind == formatKindNone {
		class, _ := attributes.get("class")
		kind = h.conversion.formats.kindOf(class, element, &h.classKey)
	}
	hints.kind = kind
	return hints.hasNum || hints.hasStr || hints.hasBool || hints.hasErr || kind != formatKindNone
}

func (h *htmlRowsHandler) ownHints() {
	hints := &h.hints
	total := len(hints.num) + len(hints.str) + len(hints.boolean) + len(hints.err)
	if cap(h.hintBuffer) < total {
		h.hintBuffer = make([]byte, 0, total)
	}
	buffer := h.hintBuffer[:0]
	hints.num, buffer = keepBytes(buffer, hints.num)
	hints.str, buffer = keepBytes(buffer, hints.str)
	hints.boolean, buffer = keepBytes(buffer, hints.boolean)
	hints.err, _ = keepBytes(buffer, hints.err)
}

func keepBytes(buffer, source []byte) ([]byte, []byte) {
	if source == nil {
		return nil, buffer
	}
	start := len(buffer)
	buffer = append(buffer, source...)
	return buffer[start:len(buffer):len(buffer)], buffer
}

func (h *htmlRowsHandler) skipCovered(column int) int {
	for column < maxRowCells {
		if column&(coveredBlockSize-1) == 0 && int(h.coveredBlockMin[column/coveredBlockSize]) >= h.rowNumber {
			column += coveredBlockSize
			continue
		}
		if int(h.coveredUntil[column]) < h.rowNumber {
			break
		}
		column++
	}
	return column
}

func (h *htmlRowsHandler) markCovered(column, end int, until int32) {
	if h.coveredUntil == nil {
		h.coveredUntil = make([]int32, maxRowCells)
		h.coveredBlockMin = make([]int32, maxRowCells/coveredBlockSize)
	}
	for index := column; index < end; index++ {
		h.coveredUntil[index] = until
	}
	for block := column / coveredBlockSize; block <= (end-1)/coveredBlockSize; block++ {
		lowest := h.coveredUntil[block*coveredBlockSize]
		for index := block*coveredBlockSize + 1; index < (block+1)*coveredBlockSize; index++ {
			lowest = min(lowest, h.coveredUntil[index])
		}
		h.coveredBlockMin[block] = lowest
	}
}

func (h *htmlRowsHandler) placeCell() error {
	column := h.column
	if h.coveredUntil != nil {
		column = h.skipCovered(column)
	}
	if column >= maxRowCells {
		return readError(CodeLimit, fmt.Sprintf("Row %d has more than %d cells", h.rowNumber, maxRowCells))
	}
	var hints *textHints
	if h.hasHints {
		hints = &h.hints
	}
	h.hasHints = false
	value := typedTextValue(h.cellText.finish(), hints, h.conversion.typing)
	if value.kind == ValueText {
		if err := h.conversion.text.spend(value.text); err != nil {
			return err
		}
		h.rowTextBytes += len(value.text)
		if h.rowTextBytes > maxRowTextBytes {
			return readError(CodeLimit, fmt.Sprintf("Row %d holds more than %d bytes of text", h.rowNumber, maxRowTextBytes))
		}
	}
	if value.kind != ValueEmpty {
		if h.values == nil {
			h.values = make([]Value, 0, max(column+1, h.rowHint))
		}
		for len(h.values) < column {
			h.values = append(h.values, Value{})
		}
		h.values = append(h.values, value)
	}
	end := min(column+h.cellColumnSpan, maxRowCells)
	if h.cellRowSpan > 1 {
		h.markCovered(column, end, int32(h.rowNumber+h.cellRowSpan-1))
	}
	h.column = end
	h.cellColumnSpan = 1
	h.cellRowSpan = 1
	return nil
}
