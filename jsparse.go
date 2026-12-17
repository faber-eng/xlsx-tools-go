package xlsx

import (
	"math"
	"strconv"
	"strings"
)

func isJSSpace(r rune) bool {
	switch {
	case r <= 0xff:
		return r == ' ' || (r >= 0x09 && r <= 0x0d) || r == 0xa0
	case r < 0x2000:
		return r == 0x1680
	case r <= 0x200a:
		return true
	}
	return r == 0x2028 || r == 0x2029 || r == 0x202f || r == 0x205f || r == 0x3000 || r == 0xfeff
}

func jsTrim(text string) string {
	return strings.TrimFunc(text, isJSSpace)
}

func jsTrimStart(text string) string {
	return strings.TrimLeftFunc(text, isJSSpace)
}

func jsParseInt(text string) (int, bool) {
	rest := jsTrimStart(text)
	negative := false
	if rest != "" && (rest[0] == '+' || rest[0] == '-') {
		negative = rest[0] == '-'
		rest = rest[1:]
	}
	base := 10
	if len(rest) >= 2 && rest[0] == '0' && (rest[1] == 'x' || rest[1] == 'X') {
		base = 16
		rest = rest[2:]
	}
	end := 0
	for end < len(rest) && digitValue(rest[end]) < base {
		end++
	}
	if end == 0 {
		return 0, false
	}
	value, err := strconv.ParseInt(rest[:end], base, 64)
	if err != nil {
		value = math.MaxInt32
	}
	value = min(value, math.MaxInt32)
	if negative {
		value = -value
	}
	return int(value), true
}

func digitValue(character byte) int {
	switch {
	case character >= '0' && character <= '9':
		return int(character - '0')
	case character >= 'a' && character <= 'z':
		return int(character-'a') + 10
	case character >= 'A' && character <= 'Z':
		return int(character-'A') + 10
	}
	return 99
}

func jsParseFloat(text string) (float64, bool) {
	rest := jsTrimStart(text)
	end := floatPrefixLength(rest)
	if end == 0 {
		return 0, false
	}
	prefix := rest[:end]
	if strings.HasSuffix(strings.TrimLeft(prefix, "+-"), "Infinity") {
		if strings.HasPrefix(prefix, "-") {
			return math.Inf(-1), true
		}
		return math.Inf(1), true
	}
	value, err := strconv.ParseFloat(prefix, 64)
	if err != nil {
		return 0, false
	}
	return value, true
}

func floatPrefixLength(text string) int {
	index := 0
	if index < len(text) && (text[index] == '+' || text[index] == '-') {
		index++
	}
	if strings.HasPrefix(text[index:], "Infinity") {
		return index + len("Infinity")
	}
	integerDigits := countDigits(text[index:])
	index += integerDigits
	fractionDigits := 0
	if index < len(text) && text[index] == '.' {
		fractionDigits = countDigits(text[index+1:])
		if integerDigits > 0 || fractionDigits > 0 {
			index += 1 + fractionDigits
		}
	}
	if integerDigits == 0 && fractionDigits == 0 {
		return 0
	}
	return index + exponentLength(text[index:])
}

func exponentLength(text string) int {
	if text == "" || (text[0] != 'e' && text[0] != 'E') {
		return 0
	}
	index := 1
	if index < len(text) && (text[index] == '+' || text[index] == '-') {
		index++
	}
	digits := countDigits(text[index:])
	if digits == 0 {
		return 0
	}
	return index + digits
}

func countDigits(text string) int {
	count := 0
	for count < len(text) && text[count] >= '0' && text[count] <= '9' {
		count++
	}
	return count
}
