package xlsx

import (
	"math"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	generalMaxCharacters = 11
	maxCachedFormats     = 1024
	maxFormatSections    = 3
	maxToFixedDecimals   = 100
	toFixedLimit         = 1e21
)

type AutoWidth uint8

const (
	AutoWidthDefault AutoWidth = iota
	AutoWidthOn
	AutoWidthOff
)

type numberSection struct {
	isDate               bool
	isGeneral            bool
	isScientific         bool
	hasGrouping          bool
	fixedLength          int
	minimumIntegerDigits int
	decimals             int
	percents             int
	scale                int
}

type widthCalculator struct {
	formats map[string][]numberSection
}

func displayWidth(text string) int {
	longest, line := 0, 0
	for index := 0; index < len(text); index++ {
		character := text[index]
		if character < utf8.RuneSelf {
			switch character {
			case '\n':
				longest = max(longest, line)
				line = 0
			case '\r':
			default:
				line++
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(text[index:])
		index += size - 1
		if r >= 0x1100 && isWideRune(r) {
			line += 2
		} else {
			line++
		}
	}
	return max(longest, line)
}

func lowerASCII(unit uint16) uint16 {
	if unit >= 'A' && unit <= 'Z' {
		return unit + 'a' - 'A'
	}
	return unit
}

func unitAt(format []uint16, index int) int {
	if index < 0 || index >= len(format) {
		return -1
	}
	return int(format[index])
}

func indexOfUnit(format []uint16, unit uint16, from int) int {
	for index := from; index < len(format); index++ {
		if format[index] == unit {
			return index
		}
	}
	return -1
}

func unitsWidth(format []uint16, from, to int) int {
	if from >= to {
		return 0
	}
	return displayWidth(string(utf16.Decode(format[from:to])))
}

func hasFoldedWord(format []uint16, index int, word string) bool {
	if index+len(word) > len(format) {
		return false
	}
	for offset := 0; offset < len(word); offset++ {
		if lowerASCII(format[index+offset]) != uint16(word[offset]) {
			return false
		}
	}
	return true
}

func isDateLetter(lower uint16) bool {
	return lower == 'y' || lower == 'm' || lower == 'd' || lower == 'h' || lower == 's'
}

func isElapsedTimeLetter(unit int) bool {
	switch unit {
	case 'h', 'H', 'm', 'M', 's', 'S':
		return true
	}
	return false
}

func runLength(format []uint16, start int, lower uint16) int {
	end := start + 1
	for end < len(format) && lowerASCII(format[end]) == lower {
		end++
	}
	return end - start
}

func dateRunWidth(letter uint16, run int) int {
	switch letter {
	case 'y':
		if run <= 2 {
			return 2
		}
		return 4
	case 'm':
		switch {
		case run >= 5:
			return 1
		case run == 4:
			return 9
		case run == 3:
			return 3
		}
		return 2
	case 'd':
		switch {
		case run >= 4:
			return 9
		case run == 3:
			return 3
		}
		return 2
	}
	return 2
}

func closeOrEnd(format []uint16, quote uint16, index, end int) int {
	close := indexOfUnit(format, quote, index+1)
	if close < 0 || close >= end {
		return end
	}
	return close
}

func parseSection(format []uint16, start, end int) numberSection {
	var section numberSection
	afterPoint := false
	digitPlaceholders := 0
	points := 0
	dateLength := 0
	literalLength := 0
	index := start
	for index < end {
		character := format[index]
		lower := lowerASCII(character)
		switch {
		case character == '"':
			close := closeOrEnd(format, '"', index, end)
			literalLength += unitsWidth(format, index+1, close)
			index = close + 1
		case character == '\\' || character == '_':
			literalLength++
			index += 2
		case character == '*':
			index += 2
		case character == '[':
			close := closeOrEnd(format, ']', index, end)
			first := unitAt(format, index+1)
			if first == '$' {
				symbolEnd := index + 2
				for symbolEnd < close && format[symbolEnd] != '-' {
					symbolEnd++
				}
				literalLength += unitsWidth(format, index+2, symbolEnd)
			} else if isElapsedTimeLetter(first) {
				section.isDate = true
				dateLength += close - index - 1
			}
			index = close + 1
		case lower == 'g' && hasFoldedWord(format, index, "general"):
			section.isGeneral = true
			index += 7
		case character == '@':
			section.isGeneral = true
			index++
		case lower == 'e' && (unitAt(format, index+1) == '+' || unitAt(format, index+1) == '-'):
			section.isScientific = true
			index += 2
		case lower == 'a' && hasFoldedWord(format, index, "am/pm"):
			section.isDate = true
			dateLength += 2
			index += 5
		case lower == 'a' && hasFoldedWord(format, index, "a/p"):
			section.isDate = true
			dateLength++
			index += 3
		case isDateLetter(lower):
			run := runLength(format, index, lower)
			section.isDate = true
			dateLength += dateRunWidth(lower, run)
			index += run
		case character == '0' || character == '#' || character == '?':
			if afterPoint {
				section.decimals++
			} else {
				digitPlaceholders++
				if character != '#' {
					section.minimumIntegerDigits++
				}
			}
			index++
		case character == '.':
			afterPoint = true
			points++
			index++
		case character == ',':
			if digitPlaceholders > 0 && !afterPoint {
				next := unitAt(format, index+1)
				if next == '0' || next == '#' || next == '?' {
					section.hasGrouping = true
				} else {
					section.scale++
				}
			} else {
				literalLength++
			}
			index++
		case character == '%':
			section.percents++
			literalLength++
			index++
		default:
			literalLength++
			index++
		}
	}
	if section.isDate {
		section.fixedLength = dateLength + literalLength + section.decimals + points
	} else {
		section.fixedLength = literalLength
	}
	return section
}

func parseFormat(format []uint16) []numberSection {
	sections := make([]numberSection, 0, maxFormatSections)
	start, index := 0, 0
	for index <= len(format) && len(sections) < maxFormatSections {
		character := uint16(';')
		if index < len(format) {
			character = format[index]
		}
		switch character {
		case '"', '[':
			closing := uint16('"')
			if character == '[' {
				closing = ']'
			}
			close := indexOfUnit(format, closing, index+1)
			if close < 0 {
				index = len(format)
			} else {
				index = close + 1
			}
		case '\\', '_', '*':
			index = min(index+2, len(format))
		case ';':
			sections = append(sections, parseSection(format, start, min(index, len(format))))
			start = index + 1
			index++
		default:
			index++
		}
	}
	return sections
}

func (c *widthCalculator) sectionsOf(format string) []numberSection {
	sections, found := c.formats[format]
	if found {
		return sections
	}
	sections = parseFormat(utf16.Encode([]rune(format)))
	if c.formats == nil {
		c.formats = make(map[string][]numberSection)
	}
	if len(c.formats) >= maxCachedFormats {
		clear(c.formats)
	}
	c.formats[format] = sections
	return sections
}

func generalLength(value float64) int {
	var scratch [32]byte
	return min(len(appendJSNumber(scratch[:0], value)), generalMaxCharacters)
}

func (c *widthCalculator) formattedNumberLength(value float64, format string) int {
	if format == "" || math.IsNaN(value) || math.IsInf(value, 0) || len(format) > 3*maxNumberFormatLength || utf16Length(format) > maxNumberFormatLength {
		return generalLength(value)
	}
	sections := c.sectionsOf(format)
	if len(sections) == 0 {
		return generalLength(value)
	}
	section := &sections[0]
	signLength := 0
	if value < 0 {
		if len(sections) > 1 {
			section = &sections[1]
		} else {
			signLength = 1
		}
	} else if value == 0 && len(sections) > 2 {
		section = &sections[2]
	}
	if section.isDate {
		return section.fixedLength
	}
	if section.isGeneral {
		return section.fixedLength + signLength + generalLength(value)
	}
	magnitude := math.Abs(value)
	for percent := 0; percent < section.percents; percent++ {
		magnitude *= 100
	}
	for scale := 0; scale < section.scale; scale++ {
		magnitude /= 1000
	}
	if section.isScientific {
		length := section.fixedLength + signLength + 1 + 4
		if section.decimals > 0 {
			length += section.decimals + 1
		}
		return length
	}
	if magnitude >= toFixedLimit {
		return section.fixedLength + signLength + generalLength(value)
	}
	var buffer [160]byte
	text := strconv.AppendFloat(buffer[:0], magnitude, 'f', min(section.decimals, maxToFixedDecimals), 64)
	integerDigits := len(text)
	for index := range text {
		if text[index] == '.' {
			integerDigits = index
			break
		}
	}
	if integerDigits == 1 && text[0] == '0' && section.minimumIntegerDigits == 0 {
		integerDigits = 0
	}
	if section.decimals == 0 && magnitude == 0.5 {
		integerDigits = 1
	}
	integerDigits = max(integerDigits, section.minimumIntegerDigits)
	length := section.fixedLength + signLength + integerDigits
	if section.hasGrouping && integerDigits > 3 {
		length += (integerDigits - 1) / 3
	}
	if section.decimals > 0 {
		length += 1 + section.decimals
	}
	return length
}

func (c *widthCalculator) cellWidth(cell *gridCell) int {
	var length int
	switch cell.kind {
	case kindEmpty:
		return 0
	case kindText:
		length = displayWidth(cell.text)
	case kindBoolean:
		length = 5
		if cell.flag {
			length = 4
		}
	default:
		length = c.formattedNumberLength(cell.number, cell.style.NumberFormat)
	}
	if cell.style.FontSize == 0 || cell.style.FontSize == defaultFontSize {
		return length
	}
	return int(math.Ceil(float64(length) * cell.style.FontSize / defaultFontSize))
}
