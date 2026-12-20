package xlsx

import (
	"strconv"
	"strings"
)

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

func appendRangeText(dst []byte, bounds rangeBounds) []byte {
	dst = appendColumnName(dst, bounds.firstColumn-1)
	dst = strconv.AppendInt(dst, int64(bounds.firstRow), 10)
	if bounds.firstColumn == bounds.lastColumn && bounds.firstRow == bounds.lastRow {
		return dst
	}
	dst = append(dst, ':')
	dst = appendColumnName(dst, bounds.lastColumn-1)
	return strconv.AppendInt(dst, int64(bounds.lastRow), 10)
}

func formatRange(bounds rangeBounds) string {
	return string(appendRangeText(nil, bounds))
}

func movedRow(row int, plan *rowInsertPlan) int64 {
	return int64(row) + plan.cumulative[plan.countBefore(row)]
}

func movedBounds(bounds rangeBounds, plan *rowInsertPlan) (rangeBounds, bool) {
	firstRow := int64(bounds.firstRow) + plan.cumulative[plan.countBefore(bounds.firstRow)]
	lastRow := int64(maxSheetRows)
	if bounds.lastRow != maxSheetRows {
		lastRow = int64(bounds.lastRow) + plan.cumulative[plan.countThrough(bounds.lastRow)]
	}
	if firstRow > maxSheetRows {
		return rangeBounds{}, false
	}
	return rangeBounds{
		firstColumn: bounds.firstColumn, firstRow: int(firstRow),
		lastColumn: bounds.lastColumn, lastRow: int(min(lastRow, int64(maxSheetRows))),
	}, true
}

func moveRangeList(text string, plan *rowInsertPlan) string {
	if len(plan.rows) == 0 {
		return text
	}
	var output []byte
	for _, part := range strings.FieldsFunc(text, isJSSpace) {
		bounds, isRange := parseRangeText(part)
		if !isRange {
			if len(output) > 0 {
				output = append(output, ' ')
			}
			output = append(output, part...)
			continue
		}
		moved, kept := movedBounds(bounds, plan)
		if !kept {
			continue
		}
		if len(output) > 0 {
			output = append(output, ' ')
		}
		output = appendRangeText(output, moved)
	}
	return string(output)
}
