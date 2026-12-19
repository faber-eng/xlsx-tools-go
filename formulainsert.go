package xlsx

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	prefixStride   = 3
	prefixPresent  = 1
	prefixQuoted   = 2
	prefixExternal = 4
	prefixThreeD   = 8
	prefixError    = 16

	flagBothAbsolute = flagColumnAbsolute | flagRowAbsolute
)

type prefixSpans struct {
	quotedStart  int
	quotedEnd    int
	bracketStart int
	bracketEnd   int
	words        [3][2]int
}

type prefixFound struct {
	start int
	end   int
	flags int
}

func (p *prefixSpans) reset() {
	p.quotedStart, p.quotedEnd, p.bracketStart, p.bracketEnd = -1, -1, -1, -1
	p.words = [3][2]int{{-1, -1}, {-1, -1}, {-1, -1}}
}

func (p *prefixSpans) push(start, end int) {
	p.words[2] = p.words[1]
	p.words[1] = p.words[0]
	p.words[0] = [2]int{start, end}
}

func (p *prefixSpans) clearWord() {
	p.words[0] = [2]int{-1, -1}
}

func (p *prefixSpans) find(text string, index int) prefixFound {
	if index == 0 || text[index-1] != '!' {
		return prefixFound{}
	}
	bang := index - 1
	if p.quotedEnd == bang {
		flags := prefixPresent | prefixQuoted
		hasColon := false
		hasBracket := false
		for position := p.quotedStart + 1; position < bang; position++ {
			switch text[position] {
			case ':':
				hasColon = true
			case '[':
				hasBracket = true
			}
		}
		if hasBracket {
			flags |= prefixExternal
		} else if hasColon {
			flags |= prefixThreeD
		}
		return prefixFound{start: p.quotedStart, end: bang, flags: flags}
	}
	if p.words[1][1] != bang {
		return prefixFound{start: bang, end: bang, flags: prefixPresent | prefixError}
	}
	start := p.words[1][0]
	flags := prefixPresent
	if p.bracketEnd == start {
		start = p.bracketStart
		flags |= prefixExternal
	} else if start > 0 && text[start-1] == ':' && p.words[2][1] == start-1 {
		start = p.words[2][0]
		flags |= prefixThreeD
		if p.bracketEnd == start {
			start = p.bracketStart
			flags |= prefixExternal
		}
	}
	return prefixFound{start: start, end: bang, flags: flags}
}

type insertPoint struct {
	row   int
	extra int
}

type rowInsertPlan struct {
	rows                 []int32
	cumulative           []int64
	targetName           string
	threeDHit            bool
	formulaTooLong       bool
	threeDIncludesTarget func(first, last string) bool
}

type referenceNamer struct {
	high *rowInsertPlan
	name func(sheetText string, hasSheet bool, absoluteReference string, rowRelative, anyRelative bool) string
}

var (
	errInsertPointRows   = errors.New("The insert points need rows from 1 to 1,048,576 in strict ascending order")
	errInsertPointExtra  = errors.New("The insert points need a number of extra rows of 0 or more")
	errInsertNeedsPrefix = errors.New("insertRows needs a formula from compileFormulaWithPrefixes")
)

func newRowInsertPlan(points []insertPoint, targetName string) (*rowInsertPlan, error) {
	plan := &rowInsertPlan{
		rows:       make([]int32, len(points)),
		cumulative: make([]int64, len(points)+1),
		targetName: foldSheetName(targetName),
	}
	previous := 0
	for index, point := range points {
		if point.row <= previous || point.row > maxSheetRows {
			return nil, errInsertPointRows
		}
		if point.extra < 0 {
			return nil, errInsertPointExtra
		}
		plan.rows[index] = int32(point.row)
		plan.cumulative[index+1] = plan.cumulative[index] + int64(point.extra)
		previous = point.row
	}
	return plan, nil
}

func (p *rowInsertPlan) countBefore(row int) int {
	return p.countThrough(row - 1)
}

func (p *rowInsertPlan) countThrough(row int) int {
	low, high := 0, len(p.rows)
	for low < high {
		middle := (low + high) >> 1
		if int(p.rows[middle]) <= row {
			low = middle + 1
		} else {
			high = middle
		}
	}
	return low
}

func (p *rowInsertPlan) includesTarget(first, last string) bool {
	if p.threeDIncludesTarget != nil {
		return p.threeDIncludesTarget(first, last)
	}
	return foldSheetName(first) == p.targetName || foldSheetName(last) == p.targetName
}

func foldSheetRune(r rune) rune {
	switch {
	case r < utf8.RuneSelf:
		if r >= 'A' && r <= 'Z' {
			return r + 32
		}
		return r
	case r == 0x3c2:
		return 0x3c3
	case r == 0x130 || r >= 0x10000:
		return r
	}
	return unicode.ToLower(r)
}

func decodeSheetUnit(text string, position int) (rune, int) {
	r, size := utf8.DecodeRuneInString(text[position:])
	if r == utf8.RuneError && size == 1 {
		return 0x110000 + rune(text[position]), 1
	}
	return r, size
}

func foldSheetName(name string) string {
	var folded strings.Builder
	folded.Grow(len(name))
	for position := 0; position < len(name); {
		r, size := decodeSheetUnit(name, position)
		if r >= 0x110000 {
			folded.WriteByte(name[position])
		} else {
			folded.WriteRune(foldSheetRune(r))
		}
		position += size
	}
	return folded.String()
}

func foldedSheetUnit(text string, position int) (rune, int) {
	r, size := decodeSheetUnit(text, position)
	if r >= 0x110000 {
		return r, size
	}
	return foldSheetRune(r), size
}

func unquoteSheetName(text string) string {
	if !strings.Contains(text, "''") {
		return text
	}
	return strings.ReplaceAll(text, "''", "'")
}

func sheetNameEquals(text string, start, end int, quoted bool, foldedName string) bool {
	position := start
	stop := end
	if quoted {
		position++
		stop--
	}
	matched := 0
	for position < stop {
		if quoted && text[position] == '\'' && charAt(text, position+1) == '\'' {
			position++
		}
		r, size := foldedSheetUnit(text, position)
		if matched >= len(foldedName) {
			return false
		}
		want, wantSize := decodeSheetUnit(foldedName, matched)
		if r != want {
			return false
		}
		matched += wantSize
		position += size
	}
	return matched == len(foldedName)
}

func sameSheetName(text string, firstStart, firstEnd int, firstQuoted bool, secondStart, secondEnd int, secondQuoted bool) bool {
	first, firstStop := firstStart, firstEnd
	if firstQuoted {
		first++
		firstStop--
	}
	second, secondStop := secondStart, secondEnd
	if secondQuoted {
		second++
		secondStop--
	}
	for first < firstStop && second < secondStop {
		if firstQuoted && text[first] == '\'' && charAt(text, first+1) == '\'' {
			first++
		}
		if secondQuoted && text[second] == '\'' && charAt(text, second+1) == '\'' {
			second++
		}
		left, leftSize := foldedSheetUnit(text, first)
		right, rightSize := foldedSheetUnit(text, second)
		if left != right {
			return false
		}
		first += leftSize
		second += rightSize
	}
	return first >= firstStop && second >= secondStop
}

func prefixTargetsSheet(text string, prefixes []int32, reference int, ownerIsTarget bool, plan *rowInsertPlan) bool {
	flags := int(prefixes[reference*prefixStride+2])
	if flags&prefixPresent == 0 {
		return ownerIsTarget
	}
	if flags&(prefixExternal|prefixError) != 0 {
		return false
	}
	start := int(prefixes[reference*prefixStride])
	end := int(prefixes[reference*prefixStride+1])
	quoted := flags&prefixQuoted != 0
	if flags&prefixThreeD != 0 {
		var name string
		if quoted {
			name = unquoteSheetName(text[start+1 : end-1])
		} else {
			name = text[start:end]
		}
		if colon := strings.IndexByte(name, ':'); colon >= 0 && plan.includesTarget(name[:colon], name[colon+1:]) {
			plan.threeDHit = true
		}
		return false
	}
	return sheetNameEquals(text, start, end, quoted, plan.targetName)
}

func isLongRange(text string, references, prefixes []int32, at, total int) bool {
	next := at + referenceStride
	if next >= total || int(references[next]) != kindCellRef || int(references[next+5])&(flagRangeStart|flagRangeEnd) != 0 {
		return false
	}
	firstEnd := int(references[at+2])
	index := at / referenceStride
	nextIndex := next / referenceStride
	flags := int(prefixes[index*prefixStride+2])
	nextFlags := int(prefixes[nextIndex*prefixStride+2])
	if flags&prefixPresent == 0 || flags&^prefixQuoted != nextFlags&^prefixQuoted || charAt(text, firstEnd) != ':' {
		return false
	}
	secondPrefixStart := int(prefixes[nextIndex*prefixStride])
	if secondPrefixStart != firstEnd+1 {
		return false
	}
	return sameSheetName(
		text,
		int(prefixes[index*prefixStride]), int(prefixes[index*prefixStride+1]), flags&prefixQuoted != 0,
		secondPrefixStart, int(prefixes[nextIndex*prefixStride+1]), nextFlags&prefixQuoted != 0,
	)
}

func formatReferenceText(kind, column, row, flags int) string {
	return string(appendFormulaReference(nil, kind, column, row, flags))
}

func namedFrom(prefixes []int32, reference, start int) int {
	if int(prefixes[reference*prefixStride+2])&prefixPresent == 0 {
		return start
	}
	return int(prefixes[reference*prefixStride])
}

func sheetTextOf(text string, prefixes []int32, reference int) (string, bool) {
	if int(prefixes[reference*prefixStride+2])&prefixPresent == 0 {
		return "", false
	}
	return text[prefixes[reference*prefixStride]:prefixes[reference*prefixStride+1]], true
}

func insertRows(compiled compiledFormula, plan *rowInsertPlan, ownerIsTarget bool, insidePoint int, namer *referenceNamer, singleCellGrows bool) (string, error) {
	if !compiled.hasPrefixes {
		return "", errInsertNeedsPrefix
	}
	prefixes := compiled.prefixes
	references := compiled.references
	text := compiled.text
	total := len(references)
	cumulative := plan.cumulative
	var output []byte
	last := 0
	changed := false
	for at := 0; at < total; at += referenceStride {
		kind := int(references[at])
		flags := int(references[at+5])
		isRange := flags&flagRangeStart != 0
		if kind == kindColumnRef || !prefixTargetsSheet(text, prefixes, at/referenceStride, ownerIsTarget, plan) {
			if isRange {
				at += referenceStride
			}
			continue
		}
		start := int(references[at+1])
		longForm := !isRange && kind == kindCellRef && isLongRange(text, references, prefixes, at, total)
		if !isRange && !longForm {
			row := int(references[at+4])
			moved := int64(row) + cumulative[plan.countBefore(row)]
			if namer != nil && moved != int64(row)+namer.high.cumulative[namer.high.countBefore(row)] {
				absolute := formatReferenceText(kind, int(references[at+3]), row, flags|flagBothAbsolute)
				replaceFrom := namedFrom(prefixes, at/referenceStride, start)
				sheet, hasSheet := sheetTextOf(text, prefixes, at/referenceStride)
				output = append(output, text[last:replaceFrom]...)
				output = append(output, namer.name(sheet, hasSheet, absolute, flags&flagRowAbsolute == 0, flags&flagBothAbsolute != flagBothAbsolute)...)
				last = int(references[at+2])
				changed = true
				continue
			}
			if singleCellGrows && namer == nil && kind == kindCellRef {
				through := plan.countThrough(row)
				grown := int64(row) + cumulative[through]
				if through > plan.countBefore(row) && grown != moved {
					column := int(references[at+3])
					var firstText string
					if moved == int64(row) {
						firstText = text[start:references[at+2]]
					} else {
						firstText = formatReferenceText(kind, column, int(moved), flags)
					}
					output = append(output, text[last:start]...)
					if grown > maxSheetRows || moved > maxSheetRows {
						output = append(output, refError...)
					} else {
						output = append(output, firstText...)
						output = append(output, ':')
						output = append(output, formatReferenceText(kind, column, int(grown), flags)...)
					}
					last = int(references[at+2])
					changed = true
					continue
				}
			}
			if moved == int64(row) {
				continue
			}
			output = append(output, text[last:start]...)
			if moved > maxSheetRows {
				output = append(output, refError...)
			} else {
				output = append(output, formatReferenceText(kind, int(references[at+3]), int(moved), flags)...)
			}
			last = int(references[at+2])
			changed = true
			continue
		}
		firstEnd := int(references[at+2])
		firstColumn := int(references[at+3])
		firstRow := int(references[at+4])
		firstReferenceIndex := at / referenceStride
		at += referenceStride
		joinerStart := int(references[at+1])
		end := int(references[at+2])
		secondRow := int(references[at+4])
		low, high := firstRow, secondRow
		if firstRow > secondRow {
			low, high = secondRow, firstRow
		}
		through := plan.countThrough(high)
		if insidePoint >= 0 && through > 0 && insidePoint == through-1 && int(plan.rows[insidePoint]) == high {
			through--
		}
		newLow := int64(low) + cumulative[plan.countBefore(low)]
		newHigh := int64(high)
		if high != maxSheetRows {
			newHigh += cumulative[through]
		}
		if namer != nil {
			other := namer.high
			otherThrough := other.countThrough(high)
			if insidePoint >= 0 && otherThrough > 0 && insidePoint == otherThrough-1 && int(other.rows[insidePoint]) == high {
				otherThrough--
			}
			otherLow := int64(low) + other.cumulative[other.countBefore(low)]
			otherHigh := int64(high)
			if high != maxSheetRows {
				otherHigh += other.cumulative[otherThrough]
			}
			if otherLow != newLow || otherHigh != newHigh {
				secondFlags := int(references[at+5])
				absolute := formatReferenceText(kind, firstColumn, firstRow, flags|flagBothAbsolute) + ":" +
					formatReferenceText(kind, int(references[at+3]), secondRow, secondFlags|flagBothAbsolute)
				relative := flags&flagRowAbsolute == 0 || secondFlags&flagRowAbsolute == 0
				anyRelative := flags&flagBothAbsolute != flagBothAbsolute || secondFlags&flagBothAbsolute != flagBothAbsolute
				replaceFrom := namedFrom(prefixes, firstReferenceIndex, start)
				sheet, hasSheet := sheetTextOf(text, prefixes, firstReferenceIndex)
				output = append(output, text[last:replaceFrom]...)
				output = append(output, namer.name(sheet, hasSheet, absolute, relative, anyRelative)...)
				last = end
				changed = true
				continue
			}
		}
		if newLow == int64(low) && newHigh == int64(high) {
			continue
		}
		output = append(output, text[last:start]...)
		if newLow > maxSheetRows || newHigh > maxSheetRows {
			output = append(output, refError...)
		} else {
			newFirst, newSecond := newLow, newHigh
			if firstRow > secondRow {
				newFirst, newSecond = newHigh, newLow
			}
			if newFirst == int64(firstRow) {
				output = append(output, text[start:firstEnd]...)
			} else {
				output = append(output, formatReferenceText(kind, firstColumn, int(newFirst), flags)...)
			}
			output = append(output, text[firstEnd:joinerStart]...)
			if newSecond == int64(secondRow) {
				output = append(output, text[joinerStart:end]...)
			} else {
				output = append(output, formatReferenceText(kind, int(references[at+3]), int(newSecond), int(references[at+5]))...)
			}
		}
		last = end
		changed = true
	}
	if !changed {
		return text, nil
	}
	output = append(output, text[last:]...)
	if len(output) > maxFormulaChars && utf16UnitsOfBytes(output) > maxFormulaChars {
		plan.formulaTooLong = true
	}
	return string(output), nil
}
