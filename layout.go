package xlsx

import "fmt"

const maxColumns = 16384

type Row struct {
	Cells  []Cell
	Header bool
}

type Cell struct {
	Value   Value
	Type    CellType
	Colspan int
	Rowspan int
	Style   Style
}

type layoutTarget interface {
	writeRow(cells []gridCell) error
	addMerge(firstRow, firstColumn, lastRow, lastColumn int)
}

type openRowspan struct {
	firstRow    int
	firstColumn int
	columnCount int
	rowsLeft    int
	style       Style
}

type slot struct {
	cell   gridCell
	filled bool
}

type tableLayout struct {
	target         layoutTarget
	options        typingOptions
	openRowspans   []openRowspan
	columnFormats  []columnFormat
	bodyRowWritten bool
	nextRow        int
	width          int
	slots          []slot
	rowMerges      []mergeRange
	rowCells       []gridCell
}

func (l *tableLayout) slotCell(index int) gridCell {
	if index < len(l.slots) && l.slots[index].filled {
		return l.slots[index].cell
	}
	return gridCell{}
}

func newTableLayout(target layoutTarget, options typingOptions, minimumColumnCount int) *tableLayout {
	return &tableLayout{target: target, options: options, width: minimumColumnCount}
}

func spanSize(value int) int {
	if value < 1 {
		return 1
	}
	return value
}

func (l *tableLayout) columnCount() int {
	return l.width
}

func (l *tableLayout) slot(column int) *slot {
	for len(l.slots) <= column {
		l.slots = append(l.slots, slot{})
	}
	return &l.slots[column]
}

func (l *tableLayout) isFilled(column int) bool {
	return column < len(l.slots) && l.slots[column].filled
}

func (l *tableLayout) fill(column int, cell gridCell) {
	target := l.slot(column)
	target.cell = cell
	target.filled = true
}

func (l *tableLayout) addRow(row Row) error {
	if len(row.Cells) == 0 && len(l.openRowspans) == 0 {
		return nil
	}
	if row.Header && l.bodyRowWritten {
		l.columnFormats = l.columnFormats[:0]
	}
	l.bodyRowWritten = !row.Header
	rowIndex := l.nextRow
	l.slots = l.slots[:0]

	for _, span := range l.openRowspans {
		for offset := 0; offset < span.columnCount; offset++ {
			l.fill(span.firstColumn+offset, emptyCell(span.style))
		}
	}

	column := 0
	for _, input := range row.Cells {
		next, err := l.placeCell(row.Header, input, rowIndex, column)
		if err != nil {
			return err
		}
		column = next
	}

	l.width = max(l.width, len(l.slots))
	cells := l.rowCells[:0]
	for index := 0; index < l.width; index++ {
		cells = append(cells, l.slotCell(index))
	}
	l.rowCells = cells

	if err := l.target.writeRow(cells); err != nil {
		return err
	}
	for _, merge := range l.rowMerges {
		l.target.addMerge(merge.firstRow, merge.firstColumn, merge.lastRow, merge.lastColumn)
	}
	l.rowMerges = l.rowMerges[:0]
	l.nextRow++
	l.closeFinishedRowspans()
	return nil
}

func (l *tableLayout) placeCell(header bool, input Cell, rowIndex, column int) (int, error) {
	for l.isFilled(column) {
		column++
	}
	if column >= maxColumns {
		return 0, fmt.Errorf("xlsx: row %d has more than %d columns. Excel cannot show more columns", rowIndex+1, maxColumns)
	}
	columnSpan := 1
	requestedColumns := min(spanSize(input.Colspan), maxColumns-column)
	for columnSpan < requestedColumns && !l.isFilled(column+columnSpan) {
		columnSpan++
	}

	var cell gridCell
	if header {
		cell = l.headerCell(input, column, columnSpan)
	} else {
		cell = l.bodyCell(input, column)
	}
	l.fill(column, cell)
	for offset := 1; offset < columnSpan; offset++ {
		l.fill(column+offset, emptyCell(cell.style))
	}

	rowSpan := spanSize(input.Rowspan)
	switch {
	case rowSpan > 1:
		l.openRowspans = append(l.openRowspans, openRowspan{
			firstRow: rowIndex, firstColumn: column, columnCount: columnSpan, rowsLeft: rowSpan, style: cell.style,
		})
	case columnSpan > 1:
		l.rowMerges = append(l.rowMerges, mergeRange{rowIndex, column, rowIndex, column + columnSpan - 1})
	}
	return column + columnSpan, nil
}

func (l *tableLayout) finish() {
	lastRow := l.nextRow - 1
	for _, span := range l.openRowspans {
		l.mergeRowspan(span, lastRow)
	}
	l.openRowspans = l.openRowspans[:0]
}

func (l *tableLayout) setColumnFormat(column int, format columnFormat) {
	for len(l.columnFormats) <= column {
		l.columnFormats = append(l.columnFormats, columnFormat{})
	}
	l.columnFormats[column] = format
}

func (l *tableLayout) columnFormatAt(column int) columnFormat {
	if column < len(l.columnFormats) {
		return l.columnFormats[column]
	}
	return columnFormat{}
}

func (l *tableLayout) headerCell(input Cell, column, columnSpan int) gridCell {
	numberFormat := input.Style.NumberFormat
	if input.Type != "" || numberFormat != "" {
		for offset := 0; offset < columnSpan; offset++ {
			l.setColumnFormat(column+offset, columnFormat{cellType: input.Type, numberFormat: numberFormat})
		}
	}
	style := input.Style
	style.NumberFormat = ""
	var cellType CellType
	if input.Value.kind == valueText {
		cellType = TypeText
	}
	return toGridCell(input.Value, style, cellType, columnFormat{}, l.options)
}

func (l *tableLayout) bodyCell(input Cell, column int) gridCell {
	return toGridCell(input.Value, input.Style, input.Type, l.columnFormatAt(column), l.options)
}

func (l *tableLayout) closeFinishedRowspans() {
	kept := l.openRowspans[:0]
	var finished []openRowspan
	for _, span := range l.openRowspans {
		span.rowsLeft--
		if span.rowsLeft > 0 {
			kept = append(kept, span)
			continue
		}
		finished = append(finished, span)
	}
	l.openRowspans = kept
	for index := len(finished) - 1; index >= 0; index-- {
		l.mergeRowspan(finished[index], l.nextRow-1)
	}
}

func (l *tableLayout) mergeRowspan(span openRowspan, lastRow int) {
	lastColumn := span.firstColumn + span.columnCount - 1
	if lastRow > span.firstRow || lastColumn > span.firstColumn {
		l.target.addMerge(span.firstRow, span.firstColumn, lastRow, lastColumn)
	}
}
