package xlsx

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxHTMLStyleClasses = 4096

type numberFormatKind uint8

const (
	formatKindNone numberFormatKind = iota
	formatKindGeneral
	formatKindText
	formatKindDate
	formatKindNumber
)

var dateFormatNames = map[string]struct{}{
	"General Date": {}, "Long Date": {}, "Medium Date": {}, "Short Date": {}, "Long Time": {}, "Medium Time": {}, "Short Time": {},
}

var plainFormatNames = map[string]struct{}{
	"General": {}, "General Number": {}, "Fixed": {}, "Standard": {}, "Percent": {}, "Scientific": {}, "Currency": {},
	"Euro Currency": {}, "Yes/No": {}, "True/False": {}, "On/Off": {}, "@": {},
}

func isDateFormatName(format string) bool {
	if _, found := dateFormatNames[format]; found {
		return true
	}
	if _, found := plainFormatNames[format]; found {
		return false
	}
	return isDateFormatCode([]byte(format))
}

func formatKindOf(code string) numberFormatKind {
	if code == "@" {
		return formatKindText
	}
	if strings.ToLower(code) == "general" {
		return formatKindGeneral
	}
	if isDateFormatName(code) {
		return formatKindDate
	}
	return formatKindNumber
}

func isCSSHexDigit(code byte) bool {
	return (code >= '0' && code <= '9') || (code|32 >= 'a' && code|32 <= 'f')
}

func unescapeCSS(value string) string {
	if strings.IndexByte(value, '\\') < 0 {
		return value
	}
	var result strings.Builder
	length := len(value)
	index := 0
	for index < length {
		if value[index] != '\\' || index+1 >= length {
			character, size := utf8.DecodeRuneInString(value[index:])
			result.WriteRune(character)
			index += size
			continue
		}
		start := index + 1
		end := start
		for end < length && end-start < 6 && isCSSHexDigit(value[end]) {
			end++
		}
		if end > start {
			point, _ := strconv.ParseInt(value[start:end], 16, 32)
			if point == 0 || point > 0x10ffff || (point >= 0xd800 && point <= 0xdfff) {
				result.WriteString(replacementCharacter)
			} else {
				result.WriteRune(rune(point))
			}
			index = end
			if index < length && (value[index] == ' ' || value[index] == '\t' || value[index] == '\n' || value[index] == '\r') {
				index++
			}
			continue
		}
		character, size := utf8.DecodeRuneInString(value[start:])
		result.WriteRune(character)
		index = start + size
	}
	return result.String()
}

func stripQuotes(value string) string {
	if len(value) >= 2 {
		first := value[0]
		if (first == '"' || first == '\'') && value[len(value)-1] == first {
			return value[1 : len(value)-1]
		}
	}
	return value
}

func isFormatProperty(property string) bool {
	return property == "mso-number-format" || property == "vnd.ms-excel.numberformat"
}

func declaredKind(declarations string) numberFormatKind {
	kind := formatKindNone
	length := len(declarations)
	start := 0
	for start < length {
		end := start
		var quote byte
		colon := -1
	scan:
		for end < length {
			code := declarations[end]
			switch {
			case quote != 0:
				if code == '\\' {
					end++
				} else if code == quote {
					quote = 0
				}
			case code == '"' || code == '\'':
				quote = code
			case code == ';':
				break scan
			case code == ':' && colon == -1:
				colon = end
			}
			end++
		}
		end = min(end, length)
		if colon != -1 {
			property := strings.ToLower(jsTrim(declarations[start:colon]))
			if isFormatProperty(property) {
				kind = formatKindOf(unescapeCSS(stripQuotes(jsTrim(declarations[colon+1 : end]))))
			}
		}
		start = end + 1
	}
	return kind
}

func inlineFormatKind(style string) numberFormatKind {
	return declaredKind(style)
}

func stripCSSNoise(css string) string {
	text := css
	if strings.Contains(text, "/*") {
		var result strings.Builder
		position := 0
		for {
			open := strings.Index(text[position:], "/*")
			if open < 0 {
				break
			}
			open += position
			result.WriteString(text[position:open])
			closing := strings.Index(text[open+2:], "*/")
			if closing < 0 {
				position = len(text)
				break
			}
			position = open + 2 + closing + 2
		}
		result.WriteString(text[position:])
		text = result.String()
	}
	text = strings.ReplaceAll(text, "<!--", " ")
	return strings.ReplaceAll(text, "-->", " ")
}

type htmlClassFormats struct {
	classes       map[string]numberFormatKind
	cellDefault   numberFormatKind
	headerDefault numberFormatKind
}

func newHTMLClassFormats() *htmlClassFormats {
	return &htmlClassFormats{classes: map[string]numberFormatKind{}}
}

func (f *htmlClassFormats) addStyleText(css string) {
	text := stripCSSNoise(css)
	length := len(text)
	position := 0
	for position < length {
		open := strings.IndexByte(text[position:], '{')
		if open < 0 {
			break
		}
		open += position
		closing := strings.IndexByte(text[open+1:], '}')
		var declarations string
		if closing < 0 {
			declarations = text[open+1:]
		} else {
			closing += open + 1
			declarations = text[open+1 : closing]
		}
		if kind := declaredKind(declarations); kind != formatKindNone {
			f.addSelectors(text[position:open], kind)
		}
		if closing < 0 {
			break
		}
		position = closing + 1
	}
}

func isClassSeparator(character rune) bool {
	return isJSSpace(character) || character == '.' || character == '#' || character == ':' || character == '>' || character == '+' || character == '~' || character == '['
}

func (f *htmlClassFormats) addSelectors(selectors string, kind numberFormatKind) {
	for _, part := range strings.Split(selectors, ",") {
		selector := jsTrim(part)
		lower := strings.ToLower(selector)
		switch lower {
		case "td":
			f.cellDefault = kind
			continue
		case "th":
			f.headerDefault = kind
			continue
		}
		dot := strings.IndexByte(selector, '.')
		if dot < 0 {
			continue
		}
		element := strings.ToLower(selector[:dot])
		name := selector[dot+1:]
		if (element != "" && element != "td" && element != "th") || name == "" || strings.ContainsFunc(name, isClassSeparator) {
			continue
		}
		key := element + "." + name
		if _, exists := f.classes[key]; !exists && len(f.classes) >= maxHTMLStyleClasses {
			continue
		}
		f.classes[key] = kind
	}
}

func (f *htmlClassFormats) lookup(scratch *[]byte, element, name []byte) (numberFormatKind, bool) {
	*scratch = append(append(append((*scratch)[:0], element...), '.'), name...)
	kind, found := f.classes[string(*scratch)]
	return kind, found
}

func (f *htmlClassFormats) kindOf(classAttribute []byte, element string, scratch *[]byte) numberFormatKind {
	if len(classAttribute) > 0 && len(f.classes) > 0 {
		end := len(classAttribute)
		for end > 0 {
			for end > 0 && isJSSpaceByte(classAttribute[end-1]) {
				end--
			}
			start := end
			for start > 0 && !isJSSpaceByte(classAttribute[start-1]) {
				start--
			}
			if start < end {
				name := classAttribute[start:end]
				if kind, found := f.lookup(scratch, []byte(element), name); found {
					return kind
				}
				if kind, found := f.lookup(scratch, nil, name); found {
					return kind
				}
			}
			end = start
		}
	}
	if element == "td" {
		return f.cellDefault
	}
	return f.headerDefault
}

func isJSSpaceByte(character byte) bool {
	return character == ' ' || (character >= 0x09 && character <= 0x0d)
}
