package xlsx

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func isJSCased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) ||
		unicode.Is(unicode.Other_Lowercase, r) || unicode.Is(unicode.Other_Uppercase, r)
}

func isJSCaseIgnorable(r rune) bool {
	switch r {
	case '\'', '.', ':', 0xb7, 0x2018, 0x2019, 0x2024, 0x2027, 0xfe13, 0xfe52, 0xfe55, 0xff07, 0xff0e, 0xff1a, 0x387, 0x55f, 0x5f4, 0x2d7:
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}

func jsIsFinalSigma(text string, position int) bool {
	before := false
	for index := position; index > 0; {
		r, size := utf8.DecodeLastRuneInString(text[:index])
		index -= size
		if isJSCaseIgnorable(r) {
			continue
		}
		before = isJSCased(r)
		break
	}
	if !before {
		return false
	}
	for index := position + len("Σ"); index < len(text); {
		r, size := utf8.DecodeRuneInString(text[index:])
		index += size
		if isJSCaseIgnorable(r) {
			continue
		}
		return !isJSCased(r)
	}
	return true
}

func jsToLower(text string) string {
	ascii := true
	for index := 0; index < len(text); index++ {
		if text[index] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return strings.ToLower(text)
	}
	var out strings.Builder
	out.Grow(len(text) + 8)
	for index, r := range text {
		switch r {
		case 0x130:
			out.WriteString("i\u0307")
		case 0x3a3:
			if jsIsFinalSigma(text, index) {
				out.WriteRune(0x3c2)
			} else {
				out.WriteRune(0x3c3)
			}
		default:
			out.WriteRune(unicode.ToLower(r))
		}
	}
	return out.String()
}
