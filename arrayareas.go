package xlsx

const maxArrayCells = 1048576

type arrayBounds struct {
	firstColumn int
	firstRow    int
	lastColumn  int
	lastRow     int
}

func parseArrayBounds(text string) (arrayBounds, bool) {
	first, index, ok := parseArrayCell(text, 0)
	if !ok {
		return arrayBounds{}, false
	}
	bounds := arrayBounds{firstColumn: first.column - 1, firstRow: first.row - 1, lastColumn: first.column - 1, lastRow: first.row - 1}
	if index == len(text) {
		return bounds, true
	}
	if text[index] != ':' {
		return arrayBounds{}, false
	}
	last, index, ok := parseArrayCell(text, index+1)
	if !ok || index != len(text) {
		return arrayBounds{}, false
	}
	bounds.lastColumn = last.column - 1
	bounds.lastRow = last.row - 1
	return bounds, true
}

type arrayCell struct {
	column int
	row    int
}

func parseArrayCell(text string, start int) (arrayCell, int, bool) {
	index := start
	column := 0
	for index < len(text) && isLetter(text[index]) {
		if index-start == 3 {
			return arrayCell{}, 0, false
		}
		column = column*26 + int(text[index]&31)
		index++
	}
	if index == start {
		return arrayCell{}, 0, false
	}
	digitsStart := index
	row := 0
	for index < len(text) && isDigit(text[index]) {
		row = row*10 + int(text[index]-'0')
		index++
		if index-digitsStart > maxReferenceDigits {
			return arrayCell{}, 0, false
		}
	}
	if index == digitsStart || text[digitsStart] == '0' {
		return arrayCell{}, 0, false
	}
	return arrayCell{column: column, row: row}, index, true
}

func arrayRangeProblem(bounds arrayBounds, row, column int) string {
	if bounds.firstColumn >= maxSheetColumns || bounds.lastColumn >= maxSheetColumns || bounds.firstRow >= maxSheetRows || bounds.lastRow >= maxSheetRows {
		return "is outside the sheet. The last cell is XFD1048576."
	}
	if bounds.lastColumn < bounds.firstColumn || bounds.lastRow < bounds.firstRow {
		return "must go from the top left cell to the bottom right cell"
	}
	if bounds.firstRow != row || bounds.firstColumn != column {
		return "must start at the cell of the formula. Excel needs the formula in the top left cell of the range."
	}
	if (bounds.lastColumn-bounds.firstColumn+1)*(bounds.lastRow-bounds.firstRow+1) > maxArrayCells {
		return "has more than 1048576 cells"
	}
	return ""
}

type arrayAreas struct {
	lastRows []int32
}

func (a *arrayAreas) formulaProblem(row, column int) string {
	if a.lastRows == nil || column >= maxSheetColumns || int(a.lastRows[column]) <= row {
		return ""
	}
	return "is inside the range of an array formula. Only the top left cell of an array range can have a formula."
}

func (a *arrayAreas) claim(bounds arrayBounds) string {
	if a.lastRows == nil {
		a.lastRows = make([]int32, maxSheetColumns)
	}
	row := bounds.firstRow
	for column := bounds.firstColumn; column <= bounds.lastColumn; column++ {
		if int(a.lastRows[column]) > row {
			return "overlaps the range of another array formula"
		}
	}
	end := int32(bounds.lastRow + 1)
	for column := bounds.firstColumn; column <= bounds.lastColumn; column++ {
		a.lastRows[column] = end
	}
	return ""
}
