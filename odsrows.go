package xlsx

import (
	"fmt"
	"slices"
)

const maxODSRowTextUnits = 33554432

type odsRowPlace uint8

const (
	odsBeforeTable odsRowPlace = iota
	odsInTable
	odsInRow
	odsInCell
	odsInParagraph
)

type odsRowsHandler struct {
	scanner        *namespaceScanner
	typing         textTyping
	blankRows      bool
	cells          *cellBudget
	textLimit      *textBudget
	yield          func(ReadRow, error) bool
	tableEnd       int64
	cellText       odsCellText
	place          odsRowPlace
	inSkipped      bool
	containers     int
	tableContainer int
	cellContainers int
	nextRow        int
	lastGiven      int
	rowRepeat      int
	rowHint        int
	values         []Value
	column         int
	rowTextUnits   int64
	rowTextCost    int64
	cellRepeat     int
	oldErrorValue  string
	canBeOldError  bool

	durationStyles  map[string]struct{}
	durationColumns []bool
	columns         int
	rowStyle        odsDefaultStyle
}

type odsDefaultStyle uint8

const (
	odsStyleAbsent odsDefaultStyle = iota
	odsStyleDuration
	odsStyleOther
)

func newODSRowsHandler(options ReadOptions, cells *cellBudget, textLimit *textBudget, yield func(ReadRow, error) bool) *odsRowsHandler {
	return &odsRowsHandler{typing: typingOf(options), blankRows: options.BlankRows, cells: cells, textLimit: textLimit, yield: yield, tableEnd: -1, nextRow: 1}
}

func (h *odsRowsHandler) wantsText() bool {
	return h.place == odsInParagraph && !h.inSkipped
}

func (h *odsRowsHandler) text(text []byte) error {
	return h.cellText.text(text)
}

func (h *odsRowsHandler) open(name []byte, attributes *namespaceAttributes) error {
	space := h.scanner.elementSpace
	switch h.place {
	case odsBeforeTable:
		h.place = odsInTable
	case odsInTable:
		switch {
		case space != tableSpace:
			h.skip()
		case string(name) == "table-row":
			h.openRow(attributes)
		case string(name) == "table-row-group" || string(name) == "table-header-rows" || string(name) == "table-rows":
			h.containers++
		case len(h.durationStyles) == 0:
			h.skip()
		case string(name) == "table-column-group" || string(name) == "table-header-columns" || string(name) == "table-columns":
			h.containers++
		default:
			if string(name) == "table-column" {
				h.addColumns(attributes)
			}
			h.skip()
		}
	case odsInRow:
		if space == tableSpace && (string(name) == "table-cell" || string(name) == "covered-table-cell") {
			return h.openCell(attributes)
		}
		h.skip()
	case odsInCell:
		if space != textSpace {
			h.skip()
			return nil
		}
		switch string(name) {
		case "p", "h":
			return h.openParagraph()
		case "list", "list-item", "list-header", "numbered-paragraph", "section":
			h.containers++
		default:
			h.skip()
		}
	case odsInParagraph:
		return h.openInParagraph(space, name, attributes)
	}
	return nil
}

func (h *odsRowsHandler) close(_ []byte) error {
	if h.inSkipped {
		h.inSkipped = false
		return nil
	}
	if h.containers > 0 && h.place != odsInRow {
		h.containers--
		return nil
	}
	switch h.place {
	case odsInParagraph:
		h.containers = h.cellContainers
		h.place = odsInCell
		return h.cellText.endParagraph()
	case odsInCell:
		return h.closeCell()
	case odsInRow:
		return h.closeRow()
	case odsInTable:
		h.tableEnd = h.scanner.tokenEnd()
	}
	return nil
}

func (h *odsRowsHandler) skip() {
	h.inSkipped = true
	h.scanner.skipElement()
}

func odsAdvance(position, count int) int {
	if count > maxODSRepeat-position {
		return maxODSRepeat
	}
	return position + count
}

func (h *odsRowsHandler) openRow(attributes *namespaceAttributes) {
	h.tableContainer = h.containers
	h.containers = 0
	h.place = odsInRow
	repeat, _ := attributes.getIn(tableSpace, "number-rows-repeated")
	h.rowRepeat = odsRepeat(string(repeat))
	h.values = nil
	h.column = 1
	h.rowTextUnits = 0
	h.rowTextCost = 0
	h.rowStyle = h.styleOf(attributes, "default-cell-style-name")
}

func (h *odsRowsHandler) styleOf(attributes *namespaceAttributes, attribute string) odsDefaultStyle {
	if len(h.durationStyles) == 0 {
		return odsStyleAbsent
	}
	name, found := attributes.getIn(tableSpace, attribute)
	if !found {
		return odsStyleAbsent
	}
	if _, duration := h.durationStyles[string(name)]; duration {
		return odsStyleDuration
	}
	return odsStyleOther
}

func (h *odsRowsHandler) addColumns(attributes *namespaceAttributes) {
	repeat, _ := attributes.getIn(tableSpace, "number-columns-repeated")
	first := h.columns
	h.columns = min(odsAdvance(first, odsRepeat(string(repeat))), maxColumns)
	if h.styleOf(attributes, "default-cell-style-name") != odsStyleDuration {
		return
	}
	if h.durationColumns == nil {
		h.durationColumns = make([]bool, maxColumns)
	}
	for column := first; column < h.columns; column++ {
		h.durationColumns[column] = true
	}
}

func (h *odsRowsHandler) cellShowsDuration(attributes *namespaceAttributes) bool {
	style := h.styleOf(attributes, "style-name")
	if style == odsStyleAbsent {
		style = h.rowStyle
	}
	if style == odsStyleAbsent {
		return h.column <= len(h.durationColumns) && h.durationColumns[h.column-1]
	}
	return style == odsStyleDuration
}

func (h *odsRowsHandler) closeRow() error {
	h.place = odsInTable
	h.containers = h.tableContainer
	number := h.nextRow
	values := h.values
	h.values = nil
	h.nextRow = odsAdvance(number, h.rowRepeat)
	if len(values) == 0 {
		return nil
	}
	h.rowHint = len(values)
	if h.blankRows {
		for missing := h.lastGiven + 1; missing < number; missing++ {
			if err := h.give(ReadRow{Number: missing}, 0); err != nil {
				return err
			}
		}
	}
	h.lastGiven = h.nextRow - 1
	for index := range h.rowRepeat {
		given := values
		if index < h.rowRepeat-1 {
			given = slices.Clone(values)
		}
		if err := h.give(ReadRow{Number: number + index, Values: given}, h.rowTextCost); err != nil {
			return err
		}
	}
	return nil
}

func (h *odsRowsHandler) give(row ReadRow, textCost int64) error {
	if h.cells != nil && !h.cells.spend(max(len(row.Values), 1)) {
		return h.cells.exceeded()
	}
	if textCost > 0 {
		if err := h.textLimit.spendCount(textCost); err != nil {
			return err
		}
	}
	if !h.yield(row, nil) {
		return errReadStopped
	}
	return nil
}

func (h *odsRowsHandler) openCell(attributes *namespaceAttributes) error {
	repeat, _ := attributes.getIn(tableSpace, "number-columns-repeated")
	h.cellRepeat = odsRepeat(string(repeat))
	value, decided, err := h.attributeValue(attributes)
	if err != nil {
		return err
	}
	if !decided {
		h.cellText.reset()
		h.place = odsInCell
		return nil
	}
	if err := h.store(value); err != nil {
		return err
	}
	h.skip()
	return nil
}

func officeAttribute(attributes *namespaceAttributes, name string) (string, bool) {
	value, found := attributes.getIn(officeSpace, name)
	return string(value), found && len(value) > 0
}

func (h *odsRowsHandler) attributeValue(attributes *namespaceAttributes) (Value, bool, error) {
	h.canBeOldError = false
	shownType, hasShownType := attributes.getIn(calcextSpace, "value-type")
	if string(shownType) == "error" {
		return Value{}, false, nil
	}
	valueType, _ := attributes.getIn(officeSpace, "value-type")
	switch string(valueType) {
	case "float", "currency", "percentage":
		return h.numberValue(attributes, hasShownType)
	case "date":
		if text, found := officeAttribute(attributes, "date-value"); found {
			return odsDate(text, h.typing), true, nil
		}
	case "time":
		if text, found := officeAttribute(attributes, "time-value"); found {
			typing := h.typing
			typing.dates = typing.dates && !h.cellShowsDuration(attributes)
			return odsDuration(text, typing), true, nil
		}
	case "boolean":
		if text, found := officeAttribute(attributes, "boolean-value"); found {
			return Bool(odsBoolean(text)), true, nil
		}
	case "string":
		if text, found := officeAttribute(attributes, "string-value"); found {
			return Text(text), true, nil
		}
	}
	return Value{}, false, nil
}

func (h *odsRowsHandler) numberValue(attributes *namespaceAttributes, hasShownType bool) (Value, bool, error) {
	text, found := officeAttribute(attributes, "value")
	number := 0.0
	if found {
		var err error
		if number, err = odsNumber(text, h.column-1, h.nextRow); err != nil {
			return Value{}, false, err
		}
	}
	if !hasShownType && number == 0 {
		if _, formula := attributes.getIn(tableSpace, "formula"); formula {
			h.canBeOldError = true
			h.oldErrorValue = text
			return Value{}, false, nil
		}
	}
	if !found {
		return Value{}, false, nil
	}
	return Number(number), true, nil
}

func (h *odsRowsHandler) closeCell() error {
	h.place = odsInRow
	if h.canBeOldError {
		shown := h.cellText.firstParagraph()
		if isODSOldError(h.oldErrorValue, shown) {
			return h.store(Text(shown))
		}
		if h.oldErrorValue != "" {
			return h.store(Number(0))
		}
	}
	return h.store(Text(h.cellText.value()))
}

func (h *odsRowsHandler) store(value Value) error {
	repeat := h.cellRepeat
	first := h.column
	h.column = odsAdvance(first, repeat)
	if value.kind == ValueEmpty || value.kind == ValueText && value.text == "" {
		return nil
	}
	if h.rowRepeat-1 > maxSheetRows-h.nextRow {
		return readError(CodeBadValue, fmt.Sprintf("The sheet has a row past the Excel limit of %d rows", maxSheetRows))
	}
	if repeat > maxRowCells-first+1 {
		return readError(CodeLimit, fmt.Sprintf("Row %d has more than %d cells", h.nextRow, maxRowCells))
	}
	if value.kind == ValueText {
		units := int64(utf16Length(value.text))
		h.rowTextUnits += units * int64(repeat)
		if h.rowTextUnits > maxODSRowTextUnits {
			return readError(CodeLimit, fmt.Sprintf("Row %d has more than %d characters of text", h.nextRow, maxODSRowTextUnits))
		}
		if h.textLimit != nil {
			if h.textLimit.unit == unitBytes {
				units = int64(len(value.text))
			}
			h.rowTextCost += units * int64(repeat)
		}
	}
	if h.values == nil {
		h.values = make([]Value, 0, max(first-1+repeat, h.rowHint))
	}
	for len(h.values) < first-1 {
		h.values = append(h.values, Value{})
	}
	for range repeat {
		h.values = append(h.values, value)
	}
	return nil
}

func (h *odsRowsHandler) openParagraph() error {
	h.cellContainers = h.containers
	h.containers = 0
	h.place = odsInParagraph
	return h.cellText.beginParagraph()
}

func (h *odsRowsHandler) openInParagraph(space uint8, name []byte, attributes *namespaceAttributes) error {
	if space != textSpace {
		h.skip()
		return nil
	}
	var err error
	switch string(name) {
	case "s":
		count, _ := attributes.getIn(textSpace, "c")
		err = h.cellText.spaces(odsSpaceCount(string(count)))
	case "tab":
		err = h.cellText.tab()
	case "line-break":
		err = h.cellText.lineBreak()
	case "note", "ruby-text", "script":
	default:
		h.containers++
		return nil
	}
	if err != nil {
		return err
	}
	h.skip()
	return nil
}
