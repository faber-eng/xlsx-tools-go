package xlsx

import (
	"bytes"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

func appendEscapedXML(dst []byte, text string) []byte {
	runStart := 0
	for index := 0; index < len(text); {
		character := text[index]
		if character < utf8.RuneSelf {
			if character >= 0x20 && character != '&' && character != '<' && character != '>' && character != '"' {
				index++
				continue
			}
			dst = append(dst, text[runStart:index]...)
			dst = appendEscapedASCII(dst, character)
			index++
			runStart = index
			continue
		}
		r, size := utf8.DecodeRuneInString(text[index:])
		if !isXMLRune(r, size) {
			dst = append(dst, text[runStart:index]...)
			index += size
			runStart = index
			continue
		}
		index += size
	}
	return append(dst, text[runStart:]...)
}

func appendEscapedASCII(dst []byte, character byte) []byte {
	switch character {
	case '&':
		return append(dst, "&amp;"...)
	case '<':
		return append(dst, "&lt;"...)
	case '>':
		return append(dst, "&gt;"...)
	case '"':
		return append(dst, "&quot;"...)
	case '\t', '\n', '\r':
		return append(dst, character)
	}
	if character < 0x20 {
		return dst
	}
	return append(dst, character)
}

func isXMLRune(r rune, size int) bool {
	if r == utf8.RuneError && size == 1 {
		return false
	}
	return r != 0xFFFE && r != 0xFFFF
}

func escapeXML(text string) string {
	return string(appendEscapedXML(nil, text))
}

const escapedUnderscore = "_x005F_"

func appendExcelText(dst []byte, text string) []byte {
	start := len(dst)
	dst = appendEscapedXML(dst, text)
	for index := start; ; {
		found := bytes.IndexByte(dst[index:], '_')
		if found < 0 {
			return dst
		}
		index += found + 1
		if index < len(dst) && dst[index] == 'x' {
			return appendEscapedForms(dst, start)
		}
	}
}

const spaceAttribute = ` xml:space="preserve"`

func appendCellText(dst []byte, text string) []byte {
	start := len(dst)
	dst = append(dst, '>')
	dst = appendExcelText(dst, text)
	if !hasEdgeSpace(dst[start+1:]) {
		return dst
	}
	end := len(dst)
	dst = append(dst, spaceAttribute...)
	copy(dst[start+len(spaceAttribute):], dst[start:end])
	copy(dst[start:], spaceAttribute)
	return dst
}

func hasEdgeSpace(escaped []byte) bool {
	if len(escaped) == 0 {
		return true
	}
	if first := escaped[0]; first <= ' ' {
		return true
	} else if first >= utf8.RuneSelf {
		if r, _ := utf8.DecodeRune(escaped); isWideSpace(r) {
			return true
		}
	}
	last := escaped[len(escaped)-1]
	if last < utf8.RuneSelf {
		return last <= ' '
	}
	r, _ := utf8.DecodeLastRune(escaped)
	return isWideSpace(r)
}

func isWideSpace(r rune) bool {
	switch r {
	case 0x85, 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

func appendEscapedForms(dst []byte, start int) []byte {
	end, last := len(dst), start
	for index := start; index < end; index++ {
		if dst[index] != '_' {
			continue
		}
		if _, form := escapedUnit(dst[:end], index); form {
			dst = append(dst, dst[last:index]...)
			dst = append(dst, escapedUnderscore...)
			last = index + 1
		}
	}
	if len(dst) == end {
		return dst
	}
	dst = append(dst, dst[last:end]...)
	return dst[:start+copy(dst[start:], dst[end:])]
}

func escapeExcelText(text string) string {
	return string(appendExcelText(nil, text))
}

func escapeForms(text string) string {
	if !strings.Contains(text, "_x") {
		return text
	}
	return string(appendEscapedForms([]byte(text), 0))
}

func appendColumnName(dst []byte, columnIndex int) []byte {
	var letters [8]byte
	position := len(letters)
	remaining := columnIndex + 1
	for remaining > 0 {
		position--
		letters[position] = byte('A' + (remaining-1)%26)
		remaining = (remaining - 1) / 26
	}
	return append(dst, letters[position:]...)
}

func appendCellReference(dst []byte, rowIndex, columnIndex int) []byte {
	dst = appendColumnName(dst, columnIndex)
	return strconv.AppendInt(dst, int64(rowIndex+1), 10)
}

const maxFastInteger = 1e15

func appendJSNumber(dst []byte, value float64) []byte {
	switch {
	case math.IsNaN(value):
		return append(dst, "NaN"...)
	case math.IsInf(value, 1):
		return append(dst, "Infinity"...)
	case math.IsInf(value, -1):
		return append(dst, "-Infinity"...)
	case value == 0:
		return append(dst, '0')
	}
	magnitude := math.Abs(value)
	if magnitude < maxFastInteger && value == math.Trunc(value) {
		return strconv.AppendInt(dst, int64(value), 10)
	}
	if magnitude >= 1e21 || magnitude < 1e-6 {
		return appendJSExponent(dst, value)
	}
	return strconv.AppendFloat(dst, value, 'f', -1, 64)
}

func appendJSExponent(dst []byte, value float64) []byte {
	formatted := strconv.AppendFloat(nil, value, 'e', -1, 64)
	exponentStart := 0
	for index, character := range formatted {
		if character == 'e' {
			exponentStart = index + 2
			break
		}
	}
	dst = append(dst, formatted[:exponentStart]...)
	digits := formatted[exponentStart:]
	for len(digits) > 1 && digits[0] == '0' {
		digits = digits[1:]
	}
	return append(dst, digits...)
}

func jsNumberText(value float64) string {
	return string(appendJSNumber(nil, value))
}

func utf16Length(text string) int {
	length := 0
	for index := 0; index < len(text); index++ {
		if text[index] >= utf8.RuneSelf {
			return length + utf16LengthSlow(text[index:])
		}
		length++
	}
	return length
}

func utf16LengthSlow(text string) int {
	length := 0
	for _, r := range text {
		if r > 0xFFFF {
			length += 2
			continue
		}
		length++
	}
	return length
}

func truncateUTF16(text string, maxUnits int) string {
	if len(text) <= maxUnits {
		return text
	}
	units := 0
	for index, r := range text {
		width := 1
		if r > 0xFFFF {
			width = 2
		}
		if units+width > maxUnits {
			return text[:index]
		}
		units += width
	}
	return text
}

func hasInvalidXMLCharacter(text string) bool {
	for index := 0; index < len(text); {
		character := text[index]
		if character < utf8.RuneSelf {
			if character < 0x20 && character != '\t' && character != '\n' && character != '\r' {
				return true
			}
			index++
			continue
		}
		r, size := utf8.DecodeRuneInString(text[index:])
		if !isXMLRune(r, size) {
			return true
		}
		index += size
	}
	return false
}

func truncateUTF16Lossy(text string, maxUnits int) string {
	cut := truncateUTF16(text, maxUnits)
	if len(cut) == len(text) || utf16Length(cut) >= maxUnits {
		return cut
	}
	return cut + "\uFFFD"
}
