package xlsx

import (
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func appendPadded(dst []byte, value, width int) []byte {
	digits := strconv.Itoa(value)
	for padding := len(digits); padding < width; padding++ {
		dst = append(dst, '0')
	}
	return append(dst, digits...)
}

func appendDateText(dst []byte, moment time.Time, location *time.Location) []byte {
	local := moment.In(location)
	year, month, day := local.Date()
	hours, minutes, seconds := local.Clock()
	milliseconds := local.Nanosecond() / int(time.Millisecond)
	dst = appendPadded(dst, year, 4)
	dst = append(dst, '-')
	dst = appendPadded(dst, int(month), 2)
	dst = append(dst, '-')
	dst = appendPadded(dst, day, 2)
	if hours == 0 && minutes == 0 && seconds == 0 && milliseconds == 0 {
		return dst
	}
	dst = append(dst, ' ')
	dst = appendPadded(dst, hours, 2)
	dst = append(dst, ':')
	dst = appendPadded(dst, minutes, 2)
	dst = append(dst, ':')
	dst = appendPadded(dst, seconds, 2)
	if milliseconds != 0 {
		dst = append(dst, '.')
		dst = appendPadded(dst, milliseconds, 3)
	}
	return dst
}

func needsFormulaGuard(first byte) bool {
	switch first {
	case '=', '+', '-', '@', '\t', '\r':
		return true
	}
	return false
}

const numberCharacters = "0123456789+-.eInfityNa"

type csvFieldWriter struct {
	delimiter       string
	mayNeedQuotes   [256]bool
	plainNumbers    bool
	eol             string
	escapeFormulas  bool
	location        *time.Location
	scratch         []byte
	delimiterIsByte bool
}

func newCSVFieldWriter(delimiter, eol string, escapeFormulas bool, location *time.Location) *csvFieldWriter {
	writer := &csvFieldWriter{
		delimiter:       delimiter,
		plainNumbers:    strings.IndexByte(numberCharacters, delimiter[0]) < 0,
		eol:             eol,
		escapeFormulas:  escapeFormulas,
		location:        location,
		delimiterIsByte: len(delimiter) == 1,
	}
	for _, character := range []byte{'"', '\r', '\n', delimiter[0]} {
		writer.mayNeedQuotes[character] = true
	}
	return writer
}

func (w *csvFieldWriter) needsQuotes(text string) bool {
	if text == "" {
		return false
	}
	if text[0] == ' ' || text[len(text)-1] == ' ' {
		return true
	}
	for index := 0; index < len(text); index++ {
		if !w.mayNeedQuotes[text[index]] {
			continue
		}
		switch text[index] {
		case '"', '\r', '\n':
			return true
		}
		if w.delimiterIsByte || hasPrefixAt(text, index, w.delimiter) {
			return true
		}
	}
	return false
}

func hasPrefixAt(text string, index int, prefix string) bool {
	return len(text)-index >= len(prefix) && text[index:index+len(prefix)] == prefix
}

func (w *csvFieldWriter) appendQuoted(dst []byte, text string) []byte {
	dst = append(dst, '"')
	for index := 0; index < len(text); index++ {
		if text[index] == '"' {
			dst = append(dst, '"')
		}
		dst = append(dst, text[index])
	}
	return append(dst, '"')
}

func (w *csvFieldWriter) appendText(dst []byte, text string) []byte {
	if w.escapeFormulas && text != "" && needsFormulaGuard(text[0]) {
		w.scratch = append(append(w.scratch[:0], '\''), text...)
		text = string(w.scratch)
	}
	if !w.needsQuotes(text) {
		return append(dst, text...)
	}
	return w.appendQuoted(dst, text)
}

func (w *csvFieldWriter) appendScalar(dst []byte, scalar []byte) []byte {
	if w.needsQuotes(string(scalar)) {
		return w.appendQuoted(dst, string(scalar))
	}
	return append(dst, scalar...)
}

func (w *csvFieldWriter) appendField(dst []byte, value *Value) []byte {
	switch value.kind {
	case ValueText:
		if value.isExactInteger() {
			w.scratch = append(w.scratch[:0], value.text...)
			return w.appendScalar(dst, w.scratch)
		}
		return w.appendText(dst, value.text)
	case ValueNumber:
		if w.plainNumbers {
			return appendJSNumber(dst, value.number)
		}
		w.scratch = appendJSNumber(w.scratch[:0], value.number)
		return w.appendScalar(dst, w.scratch)
	case ValueBoolean:
		if value.flag {
			return append(dst, "TRUE"...)
		}
		return append(dst, "FALSE"...)
	case ValueDate:
		w.scratch = appendDateText(w.scratch[:0], value.moment, w.location)
		return w.appendScalar(dst, w.scratch)
	}
	return dst
}

func appendJSONString(dst []byte, text string) []byte {
	const hex = "0123456789abcdef"
	dst = append(dst, '"')
	for index := 0; index < len(text); {
		character := text[index]
		switch {
		case character == '"':
			dst = append(dst, '\\', '"')
		case character == '\\':
			dst = append(dst, '\\', '\\')
		case character == '\n':
			dst = append(dst, '\\', 'n')
		case character == '\r':
			dst = append(dst, '\\', 'r')
		case character == '\t':
			dst = append(dst, '\\', 't')
		case character == '\b':
			dst = append(dst, '\\', 'b')
		case character == '\f':
			dst = append(dst, '\\', 'f')
		case character < 0x20:
			dst = append(dst, '\\', 'u', '0', '0', hex[character>>4], hex[character&15])
		case character < 0x80:
			dst = append(dst, character)
		default:
			if character == 0xED && index+2 < len(text) && text[index+1] >= 0xA0 {
				unit := 0xD000 | int(text[index+1]&0x3F)<<6 | int(text[index+2]&0x3F)
				dst = append(dst, '\\', 'u', hex[unit>>12], hex[unit>>8&15], hex[unit>>4&15], hex[unit&15])
				index += 3
				continue
			}
			r, size := utf8.DecodeRuneInString(text[index:])
			if r == 0xFFFD && size == 1 {
				dst = append(dst, "\xef\xbf\xbd"...)
			} else {
				dst = append(dst, text[index:index+size]...)
			}
			index += size
			continue
		}
		index++
	}
	return append(dst, '"')
}

func appendJSONValue(dst []byte, value Value, location *time.Location, row int) ([]byte, error) {
	switch value.kind {
	case ValueText:
		return appendJSONString(dst, value.text), nil
	case ValueNumber:
		if math.IsInf(value.number, 0) || math.IsNaN(value.number) {
			return dst, convertError(ConvertBadValue, row, "Row %d has a number that JSON cannot hold (%s)", row, jsNumberText(value.number))
		}
		return appendJSNumber(dst, value.number), nil
	case ValueBoolean:
		if value.flag {
			return append(dst, "true"...), nil
		}
		return append(dst, "false"...), nil
	case ValueDate:
		var text [32]byte
		return appendJSONString(dst, string(appendDateText(text[:0], value.moment, location))), nil
	}
	return append(dst, "null"...), nil
}
