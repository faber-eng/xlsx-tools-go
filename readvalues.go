package xlsx

import (
	"bytes"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	serialOfEpoch1900          = 25569
	serialOfEpoch1904          = 24107
	firstMillisecondAfterExcel = 253402300800000

	builtinDurationFormat = 46
)

func isBuiltinDateFormat(id int) bool {
	return (id >= 14 && id <= 22) || (id >= 27 && id <= 36) || (id >= 45 && id <= 47) || (id >= 50 && id <= 58)
}

func isElapsedTimeCode(code []byte) bool {
	if len(code) == 0 {
		return false
	}
	letter := code[0] | 32
	if letter != 'h' && letter != 'm' && letter != 's' {
		return false
	}
	for _, character := range code {
		if character|32 != letter {
			return false
		}
	}
	return true
}

func isDateFormatCode(code []byte) bool {
	length := len(code)
	index := 0
	for index < length {
		character := code[index]
		switch {
		case character == '"':
			end := bytes.IndexByte(code[index+1:], '"')
			if end < 0 {
				return false
			}
			index += end + 2
		case character == '\\' || character == '_' || character == '*':
			index += 2
		case character == '[':
			end := bytes.IndexByte(code[index+1:], ']')
			if end < 0 {
				return false
			}
			if isElapsedTimeCode(code[index+1 : index+1+end]) {
				return true
			}
			index += end + 2
		default:
			switch character | 32 {
			case 'd', 'm', 'y', 'h', 's':
				return true
			}
			index++
		}
	}
	return false
}

func isDurationFormatCode(code []byte) bool {
	elapsed := false
	index := 0
	for index < len(code) {
		character := code[index]
		switch character {
		case '"', '[':
			closing := byte('"')
			if character == '[' {
				closing = ']'
			}
			end := bytes.IndexByte(code[index+1:], closing)
			if end < 0 {
				return elapsed
			}
			if character == '[' && isElapsedTimeCode(code[index+1:index+1+end]) {
				elapsed = true
			}
			index += end + 2
		case '\\', '_', '*':
			index += 2
		default:
			if letter := character | 32; letter == 'd' || letter == 'y' {
				return false
			}
			index++
		}
	}
	return elapsed
}

func readsBuiltinAsDate(id int) bool {
	return id != builtinDurationFormat && isBuiltinDateFormat(id)
}

func readsAsDate(code []byte) bool {
	return isDateFormatCode(code) && !isDurationFormatCode(code)
}

func isHexDigit(character byte) bool {
	return (character >= '0' && character <= '9') || (character >= 'a' && character <= 'f') || (character >= 'A' && character <= 'F')
}

func hexValue(character byte) uint16 {
	switch {
	case character >= '0' && character <= '9':
		return uint16(character - '0')
	case character >= 'a' && character <= 'f':
		return uint16(character-'a') + 10
	}
	return uint16(character-'A') + 10
}

func escapedUnit(text []byte, index int) (uint16, bool) {
	if index+7 > len(text) || text[index] != '_' || text[index+1] != 'x' || text[index+6] != '_' {
		return 0, false
	}
	var unit uint16
	for offset := 2; offset < 6; offset++ {
		if !isHexDigit(text[index+offset]) {
			return 0, false
		}
		unit = unit<<4 | hexValue(text[index+offset])
	}
	return unit, true
}

func hasEscapes(text []byte) bool {
	return bytes.Contains(text, []byte("_x"))
}

func appendDecodedEscapes(destination, text []byte) []byte {
	index := 0
	for index < len(text) {
		unit, escaped := escapedUnit(text, index)
		if !escaped {
			destination = append(destination, text[index])
			index++
			continue
		}
		index += 7
		if utf16.IsSurrogate(rune(unit)) {
			if low, pair := escapedUnit(text, index); pair && unit < 0xdc00 && low >= 0xdc00 && low <= 0xdfff {
				destination = utf8.AppendRune(destination, utf16.DecodeRune(rune(unit), rune(low)))
				index += 7
				continue
			}
			destination = utf8.AppendRune(destination, utf8.RuneError)
			continue
		}
		destination = utf8.AppendRune(destination, rune(unit))
	}
	return destination
}

func decodeEscapes(text string) string {
	if !strings.Contains(text, "_x") {
		return text
	}
	return string(appendDecodedEscapes(nil, []byte(text)))
}

func validUTF8String(text []byte) string {
	if utf8.Valid(text) {
		return string(text)
	}
	return string(appendUTF8Replacing(make([]byte, 0, len(text)+8), text))
}

func isJSNumberSpace(character byte) bool {
	return character == ' ' || character == '\t' || character == '\n' || character == '\r' || character == '\v' || character == '\f'
}

func trimNumberSpace(text []byte) []byte {
	for len(text) > 0 && isJSNumberSpace(text[0]) {
		text = text[1:]
	}
	for len(text) > 0 && isJSNumberSpace(text[len(text)-1]) {
		text = text[:len(text)-1]
	}
	if len(text) > 0 && (text[0] >= utf8.RuneSelf || text[len(text)-1] >= utf8.RuneSelf) {
		return bytes.TrimFunc(text, isJSSpace)
	}
	return text
}

func isDecimalLiteral(text []byte) bool {
	index := 0
	if index < len(text) && (text[index] == '+' || text[index] == '-') {
		index++
	}
	integerDigits := 0
	for index < len(text) && text[index] >= '0' && text[index] <= '9' {
		index++
		integerDigits++
	}
	fractionDigits := 0
	if index < len(text) && text[index] == '.' {
		index++
		for index < len(text) && text[index] >= '0' && text[index] <= '9' {
			index++
			fractionDigits++
		}
	}
	if integerDigits == 0 && fractionDigits == 0 {
		return false
	}
	if index < len(text) && (text[index] == 'e' || text[index] == 'E') {
		index++
		if index < len(text) && (text[index] == '+' || text[index] == '-') {
			index++
		}
		exponentDigits := 0
		for index < len(text) && text[index] >= '0' && text[index] <= '9' {
			index++
			exponentDigits++
		}
		if exponentDigits == 0 {
			return false
		}
	}
	return index == len(text)
}

func jsToNumber(text []byte) (float64, bool) {
	text = trimNumberSpace(text)
	if len(text) == 0 {
		return 0, true
	}
	if len(text) <= 15 {
		var value int64
		simple := true
		for _, character := range text {
			if character < '0' || character > '9' {
				simple = false
				break
			}
			value = value*10 + int64(character-'0')
		}
		if simple {
			return float64(value), true
		}
	}
	if len(text) > 2 && text[0] == '0' {
		base := 0
		switch text[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			value, err := strconv.ParseUint(string(text[2:]), base, 64)
			if err != nil {
				return radixOverflow(text[2:], base)
			}
			return float64(value), true
		}
	}
	unsigned := text
	negative := false
	if unsigned[0] == '+' || unsigned[0] == '-' {
		negative = unsigned[0] == '-'
		unsigned = unsigned[1:]
	}
	if string(unsigned) == "Infinity" {
		if negative {
			return math.Inf(-1), true
		}
		return math.Inf(1), true
	}
	if !isDecimalLiteral(text) {
		return 0, false
	}
	value, err := strconv.ParseFloat(string(text), 64)
	if err != nil && !isRangeError(err) {
		return 0, false
	}
	return value, true
}

func radixOverflow(digits []byte, base int) (float64, bool) {
	var value float64
	for _, digit := range digits {
		var number int
		switch {
		case digit >= '0' && digit <= '9':
			number = int(digit - '0')
		case digit >= 'a' && digit <= 'f':
			number = int(digit-'a') + 10
		case digit >= 'A' && digit <= 'F':
			number = int(digit-'A') + 10
		default:
			return 0, false
		}
		if number >= base {
			return 0, false
		}
		value = value*float64(base) + float64(number)
	}
	return value, true
}

func isRangeError(err error) bool {
	return errors.Is(err, strconv.ErrRange)
}

func fromUTCParts(utc time.Time, location *time.Location) time.Time {
	return time.Date(utc.Year(), utc.Month(), utc.Day(), utc.Hour(), utc.Minute(), utc.Second(), utc.Nanosecond(), location)
}

func serialToDate(serial float64, date1904 bool, location *time.Location) (time.Time, bool) {
	if !(serial >= 0) {
		return time.Time{}, false
	}
	return isoSerialToDate(serial, date1904, location)
}

func isoSerialToDate(serial float64, date1904 bool, location *time.Location) (time.Time, bool) {
	epoch := float64(serialOfEpoch1900)
	if date1904 {
		epoch = serialOfEpoch1904
	}
	days := serial - epoch
	if !date1904 && serial >= 1 && serial < 61 {
		days++
	}
	milliseconds := math.Floor(days*millisecondsPerDay + 0.5)
	if milliseconds >= firstMillisecondAfterExcel {
		return time.Time{}, false
	}
	return fromUTCParts(time.UnixMilli(int64(milliseconds)).UTC(), location), true
}

func parseISODate(text string, location *time.Location) (time.Time, bool) {
	trimmed := jsTrim(text)
	parts, offset, _, valid := scanISODate(trimmed)
	if !valid {
		return time.Time{}, false
	}
	clock := time.Duration(parts.hours)*time.Hour + time.Duration(parts.minutes)*time.Minute +
		time.Duration(parts.seconds)*time.Second + time.Duration(parts.milliseconds)*time.Millisecond
	if parts.minutes > 59 || parts.seconds > 59 || clock > 24*time.Hour {
		return time.Time{}, false
	}
	day := time.Date(parts.year, time.Month(parts.month), parts.day, 0, 0, 0, 0, time.UTC)
	if int(day.Month()) != parts.month {
		return time.Time{}, false
	}
	moment := day.Add(clock - time.Duration(offset)*time.Second)
	if moment.UnixMilli() >= firstMillisecondAfterExcel {
		return time.Time{}, false
	}
	return fromUTCParts(moment, location), true
}
