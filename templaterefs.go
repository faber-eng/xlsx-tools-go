package xlsx

type rangeBounds struct {
	firstColumn int
	firstRow    int
	lastColumn  int
	lastRow     int
}

func referenceColumnNumber(letters string) int {
	column := 0
	for index := 0; index < len(letters); index++ {
		column = column*26 + int(letters[index]&31)
	}
	return column
}

func isReferenceLetter(code byte) bool {
	return (code >= 'A' && code <= 'Z') || (code >= 'a' && code <= 'z')
}

func readReferenceCorner(text string, position int) (column, row, next int, ok bool) {
	if position < len(text) && text[position] == '$' {
		position++
	}
	letters := position
	for position < len(text) && position-letters < 3 && isReferenceLetter(text[position]) {
		position++
	}
	if position == letters {
		return 0, 0, 0, false
	}
	column = referenceColumnNumber(text[letters:position])
	if position < len(text) && text[position] == '$' {
		position++
	}
	digits := position
	for position < len(text) && position-digits < 7 && text[position] >= '0' && text[position] <= '9' {
		row = row*10 + int(text[position]-'0')
		position++
	}
	if position == digits {
		return 0, 0, 0, false
	}
	return column, row, position, true
}

func parseRangeText(text string) (rangeBounds, bool) {
	firstColumn, firstRow, next, ok := readReferenceCorner(text, 0)
	if !ok {
		return rangeBounds{}, false
	}
	lastColumn, lastRow := firstColumn, firstRow
	if next < len(text) {
		if text[next] != ':' {
			return rangeBounds{}, false
		}
		lastColumn, lastRow, next, ok = readReferenceCorner(text, next+1)
		if !ok || next != len(text) {
			return rangeBounds{}, false
		}
	}
	if firstColumn < 1 || lastColumn < 1 || firstColumn > maxSheetColumns || lastColumn > maxSheetColumns {
		return rangeBounds{}, false
	}
	if firstRow < 1 || lastRow < 1 || firstRow > maxSheetRows || lastRow > maxSheetRows {
		return rangeBounds{}, false
	}
	return rangeBounds{
		firstColumn: min(firstColumn, lastColumn),
		firstRow:    min(firstRow, lastRow),
		lastColumn:  max(firstColumn, lastColumn),
		lastRow:     max(firstRow, lastRow),
	}, true
}

func parseCellPosition(text string) (column, row int, ok bool) {
	index := 0
	for index < len(text) {
		code := text[index]
		if code >= 'A' && code <= 'Z' {
			column = column*26 + int(code) - 64
		} else if code >= 'a' && code <= 'z' {
			column = column*26 + int(code) - 96
		} else {
			break
		}
		index++
		if index > 3 {
			return 0, 0, false
		}
	}
	if index == 0 || index == len(text) {
		return 0, 0, false
	}
	digitsStart := index
	for index < len(text) {
		code := text[index]
		if code < '0' || code > '9' {
			return 0, 0, false
		}
		row = row*10 + int(code-'0')
		index++
		if index-digitsStart > 7 {
			return 0, 0, false
		}
	}
	if row < 1 || row > maxSheetRows || column > maxSheetColumns {
		return 0, 0, false
	}
	return column, row, true
}
