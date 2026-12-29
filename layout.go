package xlsx

import (
	"errors"
	"fmt"
	"strings"
)

const maxColumns = 16384

type Row struct {
	Cells    []Cell
	Header   bool
	SkipRows int
	Sparse   bool
}

type packedRow struct {
	cells    []Cell
	columns  []int
	width    int
	skipRows int
}

type Cell struct {
	Value   Value
	Type    CellType
	Colspan int
	Rowspan int
	Style   Style
	Formula string
	Link    string
	List    []string

	ListFormula string
	ListLastRow int

	Image  ImageValue
	placed *placedImage
}

type layoutTarget interface {
	writeRow(cells []gridCell) error
	skipRows(count int) error
	addMerge(firstRow, firstColumn, lastRow, lastColumn int) error
}

type packedTarget interface {
	writePackedRow(cells []gridCell, shape packedShape) error
}

type runSizeTarget interface {
	measureRunSizes()
}

type openRowspan struct {
	firstRow    int
	firstColumn int
	columnCount int
	rowsLeft    int
	style       Style
}

type tableLayout struct {
	target         layoutTarget
	options        typingOptions
	openRowspans   []openRowspan
	columnFormats  []columnFormat
	bodyRowWritten bool
	nextRow        int
	width          int
	cells          []gridCell
	filled         []bool
	rowMerges      []mergeRange
	rowCells       []gridCell
	packedColumns  []int
	arrayAreas     arrayAreas
	allowance      *cellAllowance
	refuseComments string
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

func (l *tableLayout) slot(column int) *gridCell {
	for len(l.cells) <= column {
		l.cells = append(l.cells, gridCell{})
		l.filled = append(l.filled, false)
	}
	return &l.cells[column]
}

func (l *tableLayout) isFilled(column int) bool {
	return column < len(l.filled) && l.filled[column]
}

func (l *tableLayout) fill(column int, cell gridCell) {
	*l.slot(column) = cell
	l.filled[column] = true
}

func (l *tableLayout) addPackedRow(row *packedRow) error {
	target, ok := l.target.(packedTarget)
	if !ok {
		return errors.New("xlsx: this output takes no packed row")
	}
	if row.skipRows > 0 {
		if err := l.skipRows(row.skipRows); err != nil {
			return err
		}
	}
	if row.width > maxColumns {
		return tooManyColumns(l.nextRow)
	}
	l.bodyRowWritten = true
	cells := l.rowCells[:0]
	columns := l.packedColumns[:0]
	for index := range row.cells {
		column := row.columns[index]
		var cell gridCell
		if err := l.bodyCell(&cell, &row.cells[index], l.nextRow, column, row.cells[index].Type); err != nil {
			return err
		}
		if cell.isBlank() {
			continue
		}
		cells = append(cells, cell)
		columns = append(columns, column)
	}
	l.rowCells = cells
	l.packedColumns = columns
	l.width = max(l.width, row.width)
	if err := target.writePackedRow(cells, packedShape{columns: columns, width: row.width}); err != nil {
		return err
	}
	l.nextRow++
	return nil
}

func (l *tableLayout) fits(end int) error {
	return l.allowance.fits(max(l.width, end))
}

func (l *tableLayout) openRowspanEnd() int {
	end := 0
	for index := range l.openRowspans {
		end = max(end, l.openRowspans[index].firstColumn+l.openRowspans[index].columnCount)
	}
	return end
}

func tooManyColumns(rowIndex int) error {
	return fmt.Errorf("xlsx: row %d has more than %d columns. Excel cannot show more columns", rowIndex+1, maxColumns)
}

func (l *tableLayout) addRow(row Row) error {
	if row.SkipRows > 0 {
		if err := l.skipRows(row.SkipRows); err != nil {
			return err
		}
	}
	if len(row.Cells) == 0 && len(l.openRowspans) == 0 {
		return nil
	}
	if l.allowance != nil {
		if err := l.fits(l.openRowspanEnd()); err != nil {
			return err
		}
	}
	if row.Header && l.bodyRowWritten {
		l.columnFormats = l.columnFormats[:0]
	}
	l.bodyRowWritten = !row.Header
	rowIndex := l.nextRow
	l.cells = l.cells[:0]
	l.filled = l.filled[:0]

	for _, span := range l.openRowspans {
		for offset := 0; offset < span.columnCount; offset++ {
			l.fill(span.firstColumn+offset, emptyCell(span.style))
		}
	}

	column := 0
	for index := range row.Cells {
		next, err := l.placeCell(row.Header, &row.Cells[index], rowIndex, column)
		if err != nil {
			return err
		}
		column = next
	}

	l.width = max(l.width, len(l.cells))
	var cells []gridCell
	if row.Sparse {
		cells = l.rowCells[:0]
		for index := range l.cells {
			cells = append(cells, l.sparseSlotCell(index))
		}
		l.rowCells = cells
	} else {
		if l.width > 0 {
			l.slot(l.width - 1)
		}
		cells = l.cells[:l.width]
	}

	if err := l.target.writeRow(cells); err != nil {
		return err
	}
	if l.allowance != nil {
		l.allowance.take(len(cells))
	}
	for _, merge := range l.rowMerges {
		if err := l.target.addMerge(merge.firstRow, merge.firstColumn, merge.lastRow, merge.lastColumn); err != nil {
			return err
		}
	}
	l.rowMerges = l.rowMerges[:0]
	l.nextRow++
	return l.closeFinishedRowspans()
}

func (l *tableLayout) sparseSlotCell(index int) gridCell {
	cell := l.cells[index]
	if cell.isBlank() {
		return gridCell{extra: omittedCellExtra}
	}
	return cell
}

func (l *tableLayout) skipRows(count int) error {
	bodyRowWritten := l.bodyRowWritten
	for count > 0 && len(l.openRowspans) > 0 {
		if err := l.addRow(Row{}); err != nil {
			return err
		}
		l.bodyRowWritten = bodyRowWritten
		count--
	}
	if count == 0 {
		return nil
	}
	if err := l.target.skipRows(count); err != nil {
		return err
	}
	l.nextRow += count
	return nil
}

func (l *tableLayout) placeCell(header bool, input *Cell, rowIndex, column int) (int, error) {
	for l.isFilled(column) {
		column++
	}
	if column >= maxColumns {
		return 0, tooManyColumns(rowIndex)
	}
	columnSpan := 1
	requestedColumns := min(spanSize(input.Colspan), maxColumns-column)
	for columnSpan < requestedColumns && !l.isFilled(column+columnSpan) {
		columnSpan++
	}
	if l.allowance != nil {
		if err := l.fits(column + columnSpan); err != nil {
			return 0, err
		}
	}

	cell := l.slot(column)
	if input.Value.kind >= ValueFormula {
		built, err := l.detailedValueCell(header, input, rowIndex, column, columnSpan)
		if err != nil {
			return 0, err
		}
		*cell = built
	} else if header {
		built, err := l.headerCell(input, rowIndex, column, columnSpan)
		if err != nil {
			return 0, err
		}
		*cell = built
	} else if err := l.bodyCell(cell, input, rowIndex, column, input.Type); err != nil {
		return 0, err
	}
	if cell.formula != "" {
		if err := l.placeFormula(cell, rowIndex, column); err != nil {
			return 0, err
		}
	}
	if input.placed != nil {
		input.placed.columns = columnSpan
		cell.image = input.placed
	}
	cell.spanned = columnSpan > 1
	l.filled[column] = true
	if columnSpan == 1 && input.Rowspan <= 1 {
		return column + 1, nil
	}
	style, listFormula, listLastRow := cell.style, cell.listFormula, cell.listLastRow
	for offset := 1; offset < columnSpan; offset++ {
		filler := emptyCell(style)
		filler.listFormula = listFormula
		filler.listLastRow = listLastRow
		l.fill(column+offset, filler)
	}

	rowSpan := spanSize(input.Rowspan)
	switch {
	case rowSpan > 1:
		l.openRowspans = append(l.openRowspans, openRowspan{
			firstRow: rowIndex, firstColumn: column, columnCount: columnSpan, rowsLeft: rowSpan, style: style,
		})
	case columnSpan > 1:
		l.rowMerges = append(l.rowMerges, mergeRange{rowIndex, column, rowIndex, column + columnSpan - 1})
	}
	return column + columnSpan, nil
}

func (l *tableLayout) finish() error {
	lastRow := l.nextRow - 1
	spans := l.openRowspans
	l.openRowspans = l.openRowspans[:0]
	for _, span := range spans {
		if err := l.mergeRowspan(span, lastRow); err != nil {
			return err
		}
	}
	return nil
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

func (l *tableLayout) headerCell(input *Cell, rowIndex, column, columnSpan int) (gridCell, error) {
	numberFormat := input.Style.NumberFormat
	if input.Type != "" || numberFormat != "" {
		for offset := 0; offset < columnSpan; offset++ {
			l.setColumnFormat(column+offset, columnFormat{cellType: input.Type, numberFormat: numberFormat})
		}
	}
	style := input.Style
	style.NumberFormat = ""
	var cellType CellType
	if input.Value.kind == ValueText {
		cellType = TypeText
	}
	var cell gridCell
	fillGridCell(&cell, &input.Value, &style, cellType, columnFormat{}, l.options)
	if err := l.withFeatures(&cell, input, rowIndex); err != nil {
		return cell, err
	}
	var err error
	if input.List != nil && input.ListFormula != "" {
		return cell, fmt.Errorf("xlsx: the header cell in row %d, column %d has List and ListFormula. Use one of them", rowIndex+1, column+1)
	}
	if input.List != nil {
		if cell.listFormula, err = listFormula(input.List, rowIndex+1, column+1); err != nil {
			return cell, err
		}
	}
	if input.ListFormula != "" {
		formula := formulaText(input.ListFormula)
		if formula != "" {
			if err := checkFormulaLength(formula, rowIndex+1); err != nil {
				return cell, err
			}
			cell.listFormula = formula
		}
	}
	if input.ListLastRow != 0 {
		lastRow := input.ListLastRow
		if lastRow < rowIndex+2 || lastRow > MaxRows {
			return cell, fmt.Errorf("xlsx: ListLastRow in row %d, column %d must be a whole number from %d to %d", rowIndex+1, column+1, rowIndex+2, MaxRows)
		}
		if cell.listFormula != "" {
			cell.listLastRow = lastRow
		}
	}
	return cell, nil
}

func (l *tableLayout) bodyCell(dst *gridCell, input *Cell, rowIndex, column int, cellType CellType) error {
	fillGridCell(dst, &input.Value, &input.Style, cellType, l.columnFormatAt(column), l.options)
	return l.withFeatures(dst, input, rowIndex)
}

func (l *tableLayout) detailedValueCell(header bool, input *Cell, rowIndex, column, columnSpan int) (gridCell, error) {
	switch input.Value.kind {
	case ValueComment:
		return l.commentValueCell(header, input, rowIndex, column, columnSpan)
	case ValueRichText:
		return l.richValueCell(header, input, rowIndex, column, columnSpan)
	}
	return l.formulaValueCell(header, input, rowIndex, column, columnSpan)
}

func (l *tableLayout) commentValueCell(header bool, input *Cell, rowIndex, column, columnSpan int) (gridCell, error) {
	if l.refuseComments != "" {
		return gridCell{}, templateError(TemplateUnsupportedFeature, l.refuseComments)
	}
	commented := input.Value.detail.comment
	if commented.err != nil {
		return gridCell{}, commented.err
	}
	resolved := *input
	resolved.Value = commented.value
	if commented.linked {
		if input.Link != "" {
			return gridCell{}, fmt.Errorf("xlsx: the cell in row %d has a link value and a link. Use one of them", rowIndex+1)
		}
		resolved.Link = commented.url
	}
	var cell gridCell
	var err error
	switch {
	case resolved.Value.kind >= ValueFormula:
		cell, err = l.detailedValueCell(header, &resolved, rowIndex, column, columnSpan)
	case header:
		cell, err = l.headerCell(&resolved, rowIndex, column, columnSpan)
	default:
		err = l.bodyCell(&cell, &resolved, rowIndex, column, resolved.Type)
	}
	if err == nil && commented.note != nil {
		extra := &cellExtra{comment: commented.note}
		if cell.extra != nil {
			extra.runs = cell.extra.runs
		}
		cell.extra = extra
	}
	return cell, err
}

func (l *tableLayout) richValueCell(header bool, input *Cell, rowIndex, column, columnSpan int) (gridCell, error) {
	rich := input.Value.detail.rich
	if rich.err != nil {
		return gridCell{}, rich.err
	}
	resolved := *input
	resolved.Value = Text(input.Value.text)
	var cell gridCell
	var err error
	if header {
		cell, err = l.headerCell(&resolved, rowIndex, column, columnSpan)
	} else {
		err = l.bodyCell(&cell, &resolved, rowIndex, column, resolved.Type)
	}
	if err == nil && rich.runs != nil && cell.kind == kindText && cell.formula == "" {
		cell.extra = &cellExtra{runs: rich.runs}
		if target, ok := l.target.(runSizeTarget); ok && largestRunSize(rich.runs) > 0 {
			target.measureRunSizes()
		}
	}
	return cell, err
}

func (l *tableLayout) formulaValueCell(header bool, input *Cell, rowIndex, column, columnSpan int) (gridCell, error) {
	formulaValue := input.Value.detail.formula
	switch formulaValue.Result.kind {
	case ValueRichText:
		return gridCell{}, formulaValue.Result.detail.rich.err
	case ValueComment:
		return gridCell{}, fmt.Errorf("xlsx: the formula result in row %d has a comment. Put the comment on the formula value", rowIndex+1)
	}
	if input.Formula != "" {
		return gridCell{}, fmt.Errorf("xlsx: the cell in row %d has a formula value and a formula. Use one of them", rowIndex+1)
	}
	resolved := *input
	resolved.Value = formulaValue.Result
	resolved.Formula = formulaValue.Formula
	var cell gridCell
	var err error
	if header {
		cell, err = l.headerCell(&resolved, rowIndex, column, columnSpan)
	} else {
		cellType := resolved.Type
		if formulaValue.Result.kind == ValueText {
			cellType = TypeText
		}
		err = l.bodyCell(&cell, &resolved, rowIndex, column, cellType)
	}
	if err != nil || cell.formula == "" {
		return cell, err
	}
	cell.array = &arrayFormula{errorResult: cell.kind == kindText && isErrorResult(cell.text)}
	if formulaValue.Array != "" {
		if cell.array.rangeText, err = normalizeArrayRange(formulaValue.Array, rowIndex, column); err != nil {
			return cell, err
		}
	}
	return cell, nil
}

func (l *tableLayout) placeFormula(cell *gridCell, rowIndex, column int) error {
	if cell.array == nil || cell.array.rangeText == "" {
		if problem := l.arrayAreas.formulaProblem(rowIndex, column); problem != "" {
			return fmt.Errorf("xlsx: the formula in row %d, column %d %s", rowIndex+1, column+1, problem)
		}
		return nil
	}
	bounds, _ := parseArrayBounds(cell.array.rangeText)
	if problem := l.arrayAreas.claim(bounds); problem != "" {
		return fmt.Errorf("xlsx: the array range \"%s\" in row %d %s", cell.array.rangeText, rowIndex+1, problem)
	}
	return nil
}

func normalizeArrayRange(rangeText string, rowIndex, column int) (string, error) {
	bounds, ok := parseArrayBounds(rangeText)
	if !ok {
		return "", fmt.Errorf("xlsx: the array range \"%s\" in row %d is not a cell or a range such as C2:C4", rangeText, rowIndex+1)
	}
	if problem := arrayRangeProblem(bounds, rowIndex, column); problem != "" {
		return "", fmt.Errorf("xlsx: the array range \"%s\" in row %d %s", rangeText, rowIndex+1, problem)
	}
	return strings.ToUpper(rangeText), nil
}

func (l *tableLayout) withFeatures(cell *gridCell, input *Cell, rowIndex int) error {
	if input.Formula == "" && input.Link == "" {
		return nil
	}
	rowNumber := rowIndex + 1
	formula := formulaText(input.Formula)
	target, hasTarget := safeLink(input.Link)
	switch {
	case formula != "" && hasTarget:
		return fmt.Errorf("xlsx: the cell in row %d has a formula and a link. Use one of them", rowNumber)
	case formula != "":
		if err := checkFormulaLength(formula, rowNumber); err != nil {
			return err
		}
		cell.formula = formula
	case hasTarget:
		linked, err := linkCell(*cell, input, target, rowNumber)
		if err != nil {
			return err
		}
		*cell = linked
	}
	return nil
}

func linkCell(cell gridCell, input *Cell, target string, rowNumber int) (gridCell, error) {
	shown := ""
	if input.Value.kind == ValueText {
		shown = input.Value.text
	} else if cell.kind != kindEmpty {
		shown = cellDisplayText(&cell)
	}
	if shown == "" {
		shown = target
	}
	formula, err := linkFormula(target, shown, rowNumber)
	if err != nil {
		return cell, err
	}
	linked := textCell(shown, linkStyle(cell.style))
	linked.formula = formula
	return linked, nil
}

func (l *tableLayout) closeFinishedRowspans() error {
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
		if err := l.mergeRowspan(finished[index], l.nextRow-1); err != nil {
			return err
		}
	}
	return nil
}

func (l *tableLayout) mergeRowspan(span openRowspan, lastRow int) error {
	lastColumn := span.firstColumn + span.columnCount - 1
	if lastRow > span.firstRow || lastColumn > span.firstColumn {
		return l.target.addMerge(span.firstRow, span.firstColumn, lastRow, lastColumn)
	}
	return nil
}
