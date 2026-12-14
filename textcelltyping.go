package xlsx

import (
	"strings"
	"time"
)

type textHints struct {
	num     []byte
	str     []byte
	boolean []byte
	err     []byte
	hasNum  bool
	hasStr  bool
	hasBool bool
	hasErr  bool
	kind    numberFormatKind
}

type textTyping struct {
	types    bool
	dates    bool
	location *time.Location
}

func hintNumber(value []byte, text []byte) (float64, bool) {
	var source string
	if len(value) > 0 {
		source = string(value)
	} else {
		source = removeDigitGroupCommas(text)
	}
	trimmed := jsTrim(source)
	if trimmed == "" {
		return 0, false
	}
	number, valid := jsToNumber([]byte(trimmed))
	return number, valid
}

func removeDigitGroupCommas(text []byte) string {
	if len(text) == 0 {
		return ""
	}
	var result strings.Builder
	for index := 0; index < len(text); index++ {
		if text[index] == ',' && index > 0 && text[index-1] >= '0' && text[index-1] <= '9' && index+1 < len(text) && text[index+1] >= '0' && text[index+1] <= '9' {
			continue
		}
		result.WriteByte(text[index])
	}
	return result.String()
}

func typedTextValue(text []byte, hints *textHints, typing textTyping) Value {
	if hints == nil && len(text) == 0 {
		return Value{}
	}
	if !typing.types {
		if len(text) == 0 {
			return Value{}
		}
		return Text(string(text))
	}
	if hints != nil {
		if value, handled := hintedValue(text, hints, typing); handled {
			return value
		}
	}
	if len(text) == 0 {
		return Value{}
	}
	plain := string(text)
	switch plain {
	case "TRUE":
		return Bool(true)
	case "FALSE":
		return Bool(false)
	}
	if number, valid := parseNumberText(plain); valid && digitCount(plain) <= maxDetectedDigits {
		return Number(number)
	}
	if typing.dates && isoDateKind(text) != "" {
		if moment, valid := parseISODate(plain, typing.location); valid {
			return Date(moment)
		}
	}
	return Text(plain)
}

func textOrEmpty(text []byte) Value {
	if len(text) == 0 {
		return Value{}
	}
	return Text(string(text))
}

func hintedValue(text []byte, hints *textHints, typing textTyping) (Value, bool) {
	if hints.hasStr {
		if len(hints.str) > 0 {
			return Text(string(hints.str)), true
		}
		return textOrEmpty(text), true
	}
	if hints.hasErr {
		if len(hints.err) > 0 {
			return Text(string(hints.err)), true
		}
		return textOrEmpty(text), true
	}
	if hints.hasBool {
		flag := hints.boolean
		if len(flag) == 0 {
			flag = text
		}
		switch strings.ToLower(jsTrim(string(flag))) {
		case "true", "1":
			return Bool(true), true
		case "false", "0":
			return Bool(false), true
		}
		return textOrEmpty(text), true
	}
	if hints.hasNum {
		number, valid := hintNumber(hints.num, text)
		if !valid {
			return textOrEmpty(text), true
		}
		if hints.kind == formatKindDate && typing.dates {
			if moment, ok := serialToDate(number, false, typing.location); ok {
				return Date(moment), true
			}
		}
		return Number(number), true
	}
	if hints.kind == formatKindText {
		return textOrEmpty(text), true
	}
	return Value{}, false
}
