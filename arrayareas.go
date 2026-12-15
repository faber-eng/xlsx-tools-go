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
	if int64(bounds.lastColumn-bounds.firstColumn+1)*int64(bounds.lastRow-bounds.firstRow+1) > maxArrayCells {
		return "has more than 1048576 cells"
	}
	return ""
}

const arrayTreeLeaves = 16384

type arrayAreas struct {
	highest []int32
	pending []int32
}

func (a *arrayAreas) formulaProblem(row, column int) string {
	if a.highest == nil || column >= maxSheetColumns || a.highest[1] <= int32(row) {
		return ""
	}
	if a.pointValue(column) <= int32(row) {
		return ""
	}
	return "is inside the range of an array formula. Only the top left cell of an array range can have a formula."
}

func (a *arrayAreas) claim(bounds arrayBounds) string {
	if a.highest == nil {
		a.highest = make([]int32, 2*arrayTreeLeaves)
		a.pending = make([]int32, 2*arrayTreeLeaves)
	}
	if a.rangeMax(1, 0, arrayTreeLeaves-1, bounds.firstColumn, bounds.lastColumn) > int32(bounds.firstRow) {
		return "overlaps the range of another array formula"
	}
	a.assign(1, 0, arrayTreeLeaves-1, bounds.firstColumn, bounds.lastColumn, int32(bounds.lastRow+1))
	return ""
}

func (a *arrayAreas) pointValue(column int) int32 {
	node := 1
	low := 0
	high := arrayTreeLeaves - 1
	for low < high {
		a.push(node)
		middle := (low + high) / 2
		if column <= middle {
			node = node * 2
			high = middle
		} else {
			node = node*2 + 1
			low = middle + 1
		}
	}
	return a.highest[node]
}

func (a *arrayAreas) push(node int) {
	value := a.pending[node]
	if value == 0 {
		return
	}
	for _, child := range [2]int{node * 2, node*2 + 1} {
		a.highest[child] = value
		a.pending[child] = value
	}
	a.pending[node] = 0
}

func (a *arrayAreas) rangeMax(node, low, high, from, to int) int32 {
	if from <= low && high <= to {
		return a.highest[node]
	}
	a.push(node)
	middle := (low + high) / 2
	var result int32
	if from <= middle {
		result = a.rangeMax(node*2, low, middle, from, to)
	}
	if to > middle {
		result = max(result, a.rangeMax(node*2+1, middle+1, high, from, to))
	}
	return result
}

func (a *arrayAreas) assign(node, low, high, from, to int, value int32) {
	if from <= low && high <= to {
		a.highest[node] = value
		a.pending[node] = value
		return
	}
	a.push(node)
	middle := (low + high) / 2
	if from <= middle {
		a.assign(node*2, low, middle, from, to, value)
	}
	if to > middle {
		a.assign(node*2+1, middle+1, high, from, to, value)
	}
	a.highest[node] = max(a.highest[node*2], a.highest[node*2+1])
}
