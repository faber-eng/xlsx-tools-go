package xlsx

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"unicode/utf8"
)

const (
	maxFormulaChars       = 8192
	maxR1C1FormulaChars   = 32768
	maxSheetColumns       = 16384
	maxReferenceDigits    = 7
	referenceStride       = 6
	sharedMasterEntryCost = 320
	sharedReferenceCost   = 24
	refError              = "#REF!"
)

const (
	kindCellRef = iota
	kindColumnRef
	kindRowRef
)

const (
	flagColumnAbsolute = 1
	flagRowAbsolute    = 2
	flagRangeStart     = 4
	flagRangeEnd       = 8
)

type compiledFormula struct {
	text        string
	references  []int32
	textUnits   int
	prefixes    []int32
	hasPrefixes bool
}

type formulaPart struct {
	kind   int
	end    int
	column int
	row    int
	flags  int
}

func charAt(text string, index int) byte {
	if index < 0 || index >= len(text) {
		return 0
	}
	return text[index]
}

func isLetter(code byte) bool {
	return (code >= 'A' && code <= 'Z') || (code >= 'a' && code <= 'z')
}

func isWordChar(code byte) bool {
	return isLetter(code) || isDigit(code) || code == '.' || code == '_' || code == '\\' || code == '$' || code >= 0x80
}

func isWordStart(code byte) bool {
	return isLetter(code) || code == '_' || code == '\\' || code == '$' || code >= 0x80
}

func isNameNeighbour(code byte) bool {
	return isLetter(code) || isDigit(code) || code == '.' || code == '_' || code == '\\'
}

func isRelativeNeighbour(code byte) bool {
	return isNameNeighbour(code) || code == ']'
}

func endsReference(text string, end int) bool {
	next := charAt(text, end)
	return next != '(' && next != '[' && next != '!'
}

func skipQuoted(text string, start int, quote byte) int {
	index := start + 1
	for {
		found := indexByteFrom(text, quote, index)
		if found < 0 {
			return len(text)
		}
		if charAt(text, found+1) == quote {
			index = found + 2
			continue
		}
		return found + 1
	}
}

func indexByteFrom(text string, character byte, from int) int {
	for index := from; index < len(text); index++ {
		if text[index] == character {
			return index
		}
	}
	return -1
}

func skipBrackets(text string, start int) int {
	depth := 1
	index := start + 1
	for index < len(text) {
		code := text[index]
		if code == '\'' {
			index += 2
			continue
		}
		if code == '[' {
			depth++
		} else if code == ']' {
			depth--
			if depth == 0 {
				return index + 1
			}
		}
		index++
	}
	return len(text)
}

func skipErrorLiteral(text string, start int) int {
	index := start + 1
	for index < len(text) {
		code := text[index]
		if !isLetter(code) && !isDigit(code) && code != '_' && code != '/' && code != '.' {
			break
		}
		index++
	}
	last := charAt(text, index)
	if last == '!' || last == '?' {
		return index + 1
	}
	return index
}

func numberEnd(text string, start int) int {
	index := start
	for isDigit(charAt(text, index)) {
		index++
	}
	if charAt(text, index) == '.' {
		index++
		for isDigit(charAt(text, index)) {
			index++
		}
	}
	exponent := charAt(text, index)
	if exponent == 'E' || exponent == 'e' {
		probe := index + 1
		sign := charAt(text, probe)
		if sign == '+' || sign == '-' {
			probe++
		}
		if isDigit(charAt(text, probe)) {
			for isDigit(charAt(text, probe)) {
				probe++
			}
			index = probe
		}
	}
	return index
}

func wordEnd(text string, start int) int {
	index := start + 1
	for index < len(text) && isWordChar(text[index]) {
		index++
	}
	return index
}

func tokenEnd(text string, start int) int {
	code := charAt(text, start)
	if isDigit(code) || (code == '.' && isDigit(charAt(text, start+1))) {
		return numberEnd(text, start)
	}
	if isWordStart(code) {
		return wordEnd(text, start)
	}
	return -1
}

func classifyWord(text string, start, end int) (formulaPart, bool) {
	index := start
	flags := 0
	if charAt(text, index) == '$' {
		flags = flagColumnAbsolute
		index++
	}
	if isDigit(charAt(text, index)) {
		digitsStart := index
		row := 0
		for index < end && isDigit(text[index]) {
			row = row*10 + int(text[index]-'0')
			index++
			if index-digitsStart > maxReferenceDigits {
				return formulaPart{}, false
			}
		}
		if index != end || row < 1 || row > maxSheetRows {
			return formulaPart{}, false
		}
		part := formulaPart{kind: kindRowRef, row: row}
		if flags != 0 {
			part.flags = flagRowAbsolute
		}
		return part, true
	}
	lettersStart := index
	column := 0
	for index < end && isLetter(text[index]) {
		if index-lettersStart == 3 {
			return formulaPart{}, false
		}
		column = column*26 + int(text[index]&31)
		index++
	}
	if index == lettersStart || column > maxSheetColumns {
		return formulaPart{}, false
	}
	if index == end {
		return formulaPart{kind: kindColumnRef, column: column, flags: flags}, true
	}
	if charAt(text, index) == '$' {
		flags |= flagRowAbsolute
		index++
	}
	digitsStart := index
	row := 0
	for index < end && isDigit(text[index]) {
		row = row*10 + int(text[index]-'0')
		index++
		if index-digitsStart > maxReferenceDigits {
			return formulaPart{}, false
		}
	}
	if index != end || index == digitsStart || row < 1 || row > maxSheetRows {
		return formulaPart{}, false
	}
	return formulaPart{kind: kindCellRef, column: column, row: row, flags: flags}, true
}

func appendFormulaReference(dst []byte, kind, column, row, flags int) []byte {
	if kind == kindRowRef {
		if flags&flagRowAbsolute != 0 {
			dst = append(dst, '$')
		}
		return strconv.AppendInt(dst, int64(row), 10)
	}
	if flags&flagColumnAbsolute != 0 {
		dst = append(dst, '$')
	}
	dst = appendColumnName(dst, column-1)
	if kind == kindColumnRef {
		return dst
	}
	if flags&flagRowAbsolute != 0 {
		dst = append(dst, '$')
	}
	return strconv.AppendInt(dst, int64(row), 10)
}

func unitsExceed(text []byte, limit int) bool {
	return len(text) > limit && utf16UnitsOfBytes(text) > limit
}

func utf16UnitsOfBytes(text []byte) int {
	units := 0
	for len(text) > 0 {
		r, size := utf8.DecodeRune(text)
		if r >= 0x10000 {
			units += 2
		} else {
			units++
		}
		text = text[size:]
	}
	return units
}

func compileFormula(text string) compiledFormula {
	return compileFormulaWith(text, false)
}

func compileFormulaWithPrefixes(text string) compiledFormula {
	return compileFormulaWith(text, true)
}

func compileFormulaWith(text string, recordPrefixes bool) compiledFormula {
	references := make([]int32, 0, referenceStride*8)
	var prefixes []int32
	if recordPrefixes {
		prefixes = make([]int32, 0, prefixStride*8)
	}
	var spans prefixSpans
	spans.reset()
	length := len(text)
	index := 0
	for index < length {
		code := text[index]
		if code == '"' || code == '\'' {
			quoteStart := index
			index = skipQuoted(text, index, code)
			if recordPrefixes && code == '\'' {
				spans.quotedStart = quoteStart
				spans.quotedEnd = index
			}
			continue
		}
		if code == '[' {
			if recordPrefixes {
				spans.bracketStart = index
			}
			index = skipBrackets(text, index)
			if recordPrefixes {
				spans.bracketEnd = index
			}
			continue
		}
		if code == '#' {
			index = skipErrorLiteral(text, index)
			continue
		}
		first := tokenEnd(text, index)
		if first == -1 {
			index++
			continue
		}
		if recordPrefixes {
			spans.push(index, first)
		}
		if index > 0 && isNameNeighbour(text[index-1]) {
			index = first
			continue
		}
		head, ok := classifyWord(text, index, first)
		if !ok {
			index = first
			continue
		}
		end := first
		paired := false
		var tail formulaPart
		if charAt(text, first) == ':' {
			second := tokenEnd(text, first+1)
			if second != -1 && endsReference(text, second) {
				if candidate, valid := classifyWord(text, first+1, second); valid && candidate.kind == head.kind {
					paired = true
					end = second
					tail = candidate
				}
			}
		}
		if !paired && (head.kind != kindCellRef || !endsReference(text, first)) {
			index = first
			continue
		}
		flags := head.flags
		if paired {
			flags |= flagRangeStart
		}
		if recordPrefixes {
			found := spans.find(text, index)
			prefixes = append(prefixes, int32(found.start), int32(found.end), int32(found.flags))
			if paired {
				prefixes = append(prefixes, 0, 0, 0)
			}
		}
		references = append(references, int32(head.kind), int32(index), int32(first), int32(head.column), int32(head.row), int32(flags))
		if paired {
			references = append(references, int32(head.kind), int32(first+1), int32(end), int32(tail.column), int32(tail.row), int32(tail.flags|flagRangeEnd))
		}
		index = end
		spans.clearWord()
	}
	compiled := compiledFormula{text: text, references: slices.Clone(references), textUnits: utf16Length(text)}
	if recordPrefixes {
		compiled.prefixes = slices.Clone(prefixes)
		compiled.hasPrefixes = true
	}
	return compiled
}

func (c compiledFormula) bytes() int64 {
	return max(int64(len(c.text)), int64(c.textUnits)*2) + int64(len(c.references)/referenceStride)*sharedReferenceCost + int64(len(c.prefixes))*4 + sharedMasterEntryCost
}

func shiftPart(kind, column, row, flags, rowOffset, columnOffset int) (int, int, bool) {
	resolvedColumn := column
	if flags&flagColumnAbsolute == 0 && kind != kindRowRef {
		resolvedColumn = column + columnOffset
	}
	resolvedRow := row
	if flags&flagRowAbsolute == 0 && kind != kindColumnRef {
		resolvedRow = row + rowOffset
	}
	inside := (kind == kindRowRef || (resolvedColumn >= 1 && resolvedColumn <= maxSheetColumns)) &&
		(kind == kindColumnRef || (resolvedRow >= 1 && resolvedRow <= maxSheetRows))
	return resolvedColumn, resolvedRow, inside
}

func appendShifted(dst []byte, compiled compiledFormula, rowOffset, columnOffset int) []byte {
	references := compiled.references
	text := compiled.text
	last := 0
	for at := 0; at < len(references); at += referenceStride {
		kind := int(references[at])
		start := int(references[at+1])
		flags := int(references[at+5])
		end := int(references[at+2])
		dst = append(dst, text[last:start]...)
		if flags&flagRangeStart != 0 {
			secondAt := at + referenceStride
			end = int(references[secondAt+2])
			firstColumn, firstRow, firstInside := shiftPart(kind, int(references[at+3]), int(references[at+4]), flags, rowOffset, columnOffset)
			secondFlags := int(references[secondAt+5])
			secondColumn, secondRow, secondInside := shiftPart(kind, int(references[secondAt+3]), int(references[secondAt+4]), secondFlags, rowOffset, columnOffset)
			if firstInside && secondInside {
				if firstColumn == int(references[at+3]) && firstRow == int(references[at+4]) {
					dst = append(dst, text[start:int(references[at+2])]...)
				} else {
					dst = appendFormulaReference(dst, kind, firstColumn, firstRow, flags)
				}
				dst = append(dst, ':')
				if secondColumn == int(references[secondAt+3]) && secondRow == int(references[secondAt+4]) {
					dst = append(dst, text[int(references[secondAt+1]):end]...)
				} else {
					dst = appendFormulaReference(dst, kind, secondColumn, secondRow, secondFlags)
				}
			} else {
				dst = append(dst, refError...)
			}
			at += referenceStride
		} else {
			column, row, inside := shiftPart(kind, int(references[at+3]), int(references[at+4]), flags, rowOffset, columnOffset)
			switch {
			case !inside:
				dst = append(dst, refError...)
			case column == int(references[at+3]) && row == int(references[at+4]):
				dst = append(dst, text[start:end]...)
			default:
				dst = appendFormulaReference(dst, kind, column, row, flags)
			}
		}
		last = end
	}
	return append(dst, text[last:]...)
}

type relativePart struct {
	value    int
	absolute bool
	end      int
}

func readRelativePart(text string, start, maxAbsolute int) (relativePart, bool) {
	code := charAt(text, start)
	if code == '[' {
		index := start + 1
		negative := charAt(text, index) == '-'
		if negative {
			index++
		}
		digitsStart := index
		value := 0
		for index < len(text) && index-digitsStart <= maxReferenceDigits && isDigit(text[index]) {
			value = value*10 + int(text[index]-'0')
			index++
		}
		if index == digitsStart || index-digitsStart > maxReferenceDigits || charAt(text, index) != ']' {
			return relativePart{}, false
		}
		if negative {
			value = -value
		}
		return relativePart{value: value, end: index + 1}, true
	}
	if isDigit(code) {
		index := start
		value := 0
		for index < len(text) && index-start <= maxReferenceDigits && isDigit(text[index]) {
			value = value*10 + int(text[index]-'0')
			index++
		}
		if index-start > maxReferenceDigits || value < 1 || value > maxAbsolute {
			return relativePart{}, false
		}
		return relativePart{value: value, absolute: true, end: index}, true
	}
	return relativePart{end: start}, true
}

func matchRelativeReference(text string, start int) (formulaPart, bool) {
	index := start
	row, column, flags := 0, 0, 0
	hasRow, hasColumn := false, false
	code := charAt(text, index)
	if code == 'R' || code == 'r' {
		hasRow = true
		part, ok := readRelativePart(text, index+1, maxSheetRows)
		if !ok {
			return formulaPart{}, false
		}
		index = part.end
		row = part.value
		if part.absolute {
			flags |= flagRowAbsolute
		}
	}
	code = charAt(text, index)
	if code == 'C' || code == 'c' {
		hasColumn = true
		part, ok := readRelativePart(text, index+1, maxSheetColumns)
		if !ok {
			return formulaPart{}, false
		}
		index = part.end
		column = part.value
		if part.absolute {
			flags |= flagColumnAbsolute
		}
	}
	if !hasRow && !hasColumn {
		return formulaPart{}, false
	}
	next := charAt(text, index)
	if isWordChar(next) || next == '(' || next == '[' || next == '!' {
		return formulaPart{}, false
	}
	kind := kindColumnRef
	if hasRow && hasColumn {
		kind = kindCellRef
	} else if hasRow {
		kind = kindRowRef
	}
	return formulaPart{kind: kind, end: index, column: column, row: row, flags: flags}, true
}

func resolveRelative(kind, column, row, flags, baseRow, baseColumn int) (int, int, bool) {
	resolvedColumn := baseColumn + column
	if flags&flagColumnAbsolute != 0 {
		resolvedColumn = column
	}
	resolvedRow := baseRow + row
	if flags&flagRowAbsolute != 0 {
		resolvedRow = row
	}
	inside := (kind == kindRowRef || (resolvedColumn >= 1 && resolvedColumn <= maxSheetColumns)) &&
		(kind == kindColumnRef || (resolvedRow >= 1 && resolvedRow <= maxSheetRows))
	return resolvedColumn, resolvedRow, inside
}

func r1c1ToA1(text string, row, column int) string {
	converted, _ := r1c1ToA1Limited(text, row, column, math.MaxInt)
	return converted
}

func r1c1ToA1Limited(text string, row, column, maxBytes int) (string, bool) {
	output := make([]byte, 0, len(text)+len(text)/2+16)
	length := len(text)
	last := 0
	index := 0
	for index < length {
		code := text[index]
		if code == '"' || code == '\'' {
			index = skipQuoted(text, index, code)
			continue
		}
		if code == '#' {
			index = skipErrorLiteral(text, index)
			continue
		}
		candidate := code == 'R' || code == 'r' || code == 'C' || code == 'c'
		if !candidate && code == '[' {
			index = skipBrackets(text, index)
			continue
		}
		skipEnd := tokenEnd(text, index)
		if skipEnd == -1 {
			index++
			continue
		}
		if !candidate || (index > 0 && isRelativeNeighbour(text[index-1])) {
			index = skipEnd
			continue
		}
		head, ok := matchRelativeReference(text, index)
		if !ok {
			index = skipEnd
			continue
		}
		start := index
		end := head.end
		firstColumn, firstRow, firstOk := resolveRelative(head.kind, head.column, head.row, head.flags, row, column)
		output = append(output, text[last:start]...)
		paired := false
		var tail formulaPart
		if charAt(text, head.end) == ':' {
			if candidateTail, valid := matchRelativeReference(text, head.end+1); valid && candidateTail.kind == head.kind {
				paired = true
				tail = candidateTail
			}
		}
		switch {
		case paired:
			end = tail.end
			secondColumn, secondRow, secondOk := resolveRelative(head.kind, tail.column, tail.row, tail.flags, row, column)
			if firstOk && secondOk {
				output = appendFormulaReference(output, head.kind, firstColumn, firstRow, head.flags)
				output = append(output, ':')
				output = appendFormulaReference(output, head.kind, secondColumn, secondRow, tail.flags)
			} else {
				output = append(output, refError...)
			}
		case !firstOk:
			output = append(output, refError...)
		default:
			output = appendFormulaReference(output, head.kind, firstColumn, firstRow, head.flags)
			if head.kind != kindCellRef {
				output = append(output, ':')
				output = appendFormulaReference(output, head.kind, firstColumn, firstRow, head.flags)
			}
		}
		last = end
		index = end
		if len(output) > maxBytes {
			return "", false
		}
	}
	output = append(output, text[last:]...)
	return string(output), true
}

func r1c1RangeToA1(rangeText string, row, column int) (string, bool) {
	head, ok := matchRelativeReference(rangeText, 0)
	if !ok || head.kind != kindCellRef {
		return "", false
	}
	firstColumn, firstRow, inside := resolveRelative(kindCellRef, head.column, head.row, head.flags, row, column)
	if !inside {
		return "", false
	}
	output := appendFormulaReference(nil, kindCellRef, firstColumn, firstRow, 0)
	if head.end == len(rangeText) {
		return string(output), true
	}
	if rangeText[head.end] != ':' {
		return "", false
	}
	tail, ok := matchRelativeReference(rangeText, head.end+1)
	if !ok || tail.kind != kindCellRef || tail.end != len(rangeText) {
		return "", false
	}
	secondColumn, secondRow, inside := resolveRelative(kindCellRef, tail.column, tail.row, tail.flags, row, column)
	if !inside {
		return "", false
	}
	output = append(output, ':')
	output = appendFormulaReference(output, kindCellRef, secondColumn, secondRow, 0)
	return string(output), true
}

func formulaTooLong(where string, limit int) error {
	return readError(CodeLimit, fmt.Sprintf("%s has a formula longer than %s characters", where, groupedInteger(limit)))
}

func groupedInteger(number int) string {
	return groupedInteger64(int64(number))
}

func groupedInteger64(number int64) string {
	digits := strconv.FormatInt(number, 10)
	var grouped []byte
	for index := 0; index < len(digits); index++ {
		if index > 0 && (len(digits)-index)%3 == 0 {
			grouped = append(grouped, ',')
		}
		grouped = append(grouped, digits[index])
	}
	return string(grouped)
}
