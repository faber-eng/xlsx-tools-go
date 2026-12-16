package xlsx

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"unicode/utf8"
)

type jsonKind uint8

const (
	jsonNull jsonKind = iota
	jsonBool
	jsonNumber
	jsonString
	jsonNested
)

type jsonField struct {
	key    string
	kind   jsonKind
	flag   bool
	number float64
	text   string
}

type jsonRecord struct {
	fields []jsonField
}

type jsonParser struct {
	data     []byte
	position int
	record   int
	scratch  []byte
}

func (p *jsonParser) fail(format string, arguments ...any) error {
	return convertError(ConvertBadJSON, p.record, "Record %d is not valid JSON: %s", p.record, fmt.Sprintf(format, arguments...))
}

func (p *jsonParser) skipSpace() {
	for p.position < len(p.data) && isJSONSpace(p.data[p.position]) {
		p.position++
	}
}

func (p *jsonParser) unexpected() error {
	if p.position >= len(p.data) {
		return p.fail("Unexpected end of JSON input")
	}
	return p.fail("Unexpected token %q at position %d", p.data[p.position], p.position)
}

func (p *jsonParser) parseRecord(data []byte, record int, out *jsonRecord) error {
	p.data = data
	p.position = 0
	p.record = record
	if cap(p.scratch) > jsonKeepBytes {
		p.scratch = nil
	}
	if cap(out.fields) > jsonKeepFields {
		out.fields = nil
	}
	out.fields = out.fields[:0]
	p.skipSpace()
	if p.position >= len(data) {
		return p.unexpected()
	}
	if data[p.position] != '{' {
		return convertError(ConvertBadJSON, record, "Record %d is not a JSON object", record)
	}
	p.position++
	p.skipSpace()
	if p.position < len(data) && data[p.position] == '}' {
		p.position++
		return p.finishRecord()
	}
	for {
		p.skipSpace()
		if p.position >= len(data) || data[p.position] != '"' {
			return p.unexpected()
		}
		key, err := p.readPlainString()
		if err != nil {
			return err
		}
		p.skipSpace()
		if p.position >= len(data) || data[p.position] != ':' {
			return p.unexpected()
		}
		p.position++
		p.skipSpace()
		field := jsonField{key: key}
		if err := p.readTopValue(&field); err != nil {
			return err
		}
		out.fields = append(out.fields, field)
		p.skipSpace()
		if p.position >= len(data) {
			return p.unexpected()
		}
		switch data[p.position] {
		case ',':
			p.position++
			continue
		case '}':
			p.position++
			return p.finishRecord()
		}
		return p.unexpected()
	}
}

func (p *jsonParser) finishRecord() error {
	p.skipSpace()
	if p.position < len(p.data) {
		return p.fail("Unexpected non-whitespace character after JSON at position %d", p.position)
	}
	return nil
}

func (p *jsonParser) readTopValue(field *jsonField) error {
	if p.position >= len(p.data) {
		return p.unexpected()
	}
	character := p.data[p.position]
	switch {
	case character == '"':
		text, err := p.readPlainString()
		field.kind = jsonString
		field.text = text
		return err
	case character == '{' || character == '[':
		canonical, err := p.canonicalValue(nil)
		field.kind = jsonNested
		field.text = string(canonical)
		return err
	case character == 't' || character == 'f' || character == 'n':
		return p.readLiteral(field)
	}
	number, err := p.readNumber()
	field.kind = jsonNumber
	field.number = number
	return err
}

func (p *jsonParser) readLiteral(field *jsonField) error {
	rest := p.data[p.position:]
	switch {
	case hasLiteral(rest, "true"):
		field.kind, field.flag = jsonBool, true
		p.position += 4
	case hasLiteral(rest, "false"):
		field.kind, field.flag = jsonBool, false
		p.position += 5
	case hasLiteral(rest, "null"):
		field.kind = jsonNull
		p.position += 4
	default:
		return p.unexpected()
	}
	return nil
}

func hasLiteral(data []byte, literal string) bool {
	return len(data) >= len(literal) && string(data[:len(literal)]) == literal
}

func (p *jsonParser) digitRun(index int) int {
	for index < len(p.data) && p.data[index] >= '0' && p.data[index] <= '9' {
		index++
	}
	return index
}

func (p *jsonParser) readNumber() (float64, error) {
	data := p.data
	start := p.position
	index := start
	if index < len(data) && data[index] == '-' {
		index++
	}
	if index >= len(data) || data[index] < '0' || data[index] > '9' {
		p.position = index
		return 0, p.unexpected()
	}
	integerStart := index
	if data[index] == '0' {
		index++
	} else {
		index = p.digitRun(index)
	}
	integerEnd := index
	simple := true
	if index < len(data) && data[index] == '.' {
		simple = false
		index++
		digitsEnd := p.digitRun(index)
		if digitsEnd == index {
			p.position = index
			return 0, p.unexpected()
		}
		index = digitsEnd
	}
	if index < len(data) && (data[index] == 'e' || data[index] == 'E') {
		simple = false
		index++
		if index < len(data) && (data[index] == '+' || data[index] == '-') {
			index++
		}
		digitsEnd := p.digitRun(index)
		if digitsEnd == index {
			p.position = index
			return 0, p.unexpected()
		}
		index = digitsEnd
	}
	p.position = index
	if simple && integerEnd-integerStart <= 15 {
		var value int64
		for position := integerStart; position < integerEnd; position++ {
			value = value*10 + int64(data[position]-'0')
		}
		if data[start] == '-' {
			if value == 0 {
				return math.Copysign(0, -1), nil
			}
			return float64(-value), nil
		}
		return float64(value), nil
	}
	number, _ := strconv.ParseFloat(string(data[start:index]), 64)
	return number, nil
}

func (p *jsonParser) readPlainString() (string, error) {
	if err := p.readString(); err != nil {
		return "", err
	}
	return plainText(p.scratch), nil
}

func isSurrogateStart(raw []byte, index int) bool {
	return raw[index] == 0xED && index+2 < len(raw) && raw[index+1] >= 0xA0
}

func plainText(raw []byte) string {
	for index := range raw {
		if !isSurrogateStart(raw, index) {
			continue
		}
		cleaned := make([]byte, 0, len(raw))
		for position := 0; position < len(raw); position++ {
			if isSurrogateStart(raw, position) {
				cleaned = append(cleaned, replacementCharacter...)
				position += 2
			} else {
				cleaned = append(cleaned, raw[position])
			}
		}
		return string(cleaned)
	}
	return string(raw)
}

func appendCheckedUTF8(dst, segment []byte) []byte {
	if utf8.Valid(segment) {
		return append(dst, segment...)
	}
	for index := 0; index < len(segment); {
		decoded, size := utf8.DecodeRune(segment[index:])
		if decoded == utf8.RuneError && size == 1 {
			dst = append(dst, replacementCharacter...)
			index += invalidUTF8Length(segment[index:])
			continue
		}
		dst = append(dst, segment[index:index+size]...)
		index += size
	}
	return dst
}

func appendSurrogate(dst []byte, unit rune) []byte {
	return append(dst, 0xED, 0x80|byte(unit>>6)&0x3F, 0x80|byte(unit)&0x3F)
}

func jsonHexValue(character byte) int {
	switch {
	case character >= '0' && character <= '9':
		return int(character - '0')
	case character >= 'a' && character <= 'f':
		return int(character-'a') + 10
	case character >= 'A' && character <= 'F':
		return int(character-'A') + 10
	}
	return -1
}

func (p *jsonParser) readUnit(at int) (rune, bool) {
	if at+4 > len(p.data) {
		return 0, false
	}
	var unit rune
	for offset := 0; offset < 4; offset++ {
		digit := jsonHexValue(p.data[at+offset])
		if digit < 0 {
			return 0, false
		}
		unit = unit<<4 | rune(digit)
	}
	return unit, true
}

func (p *jsonParser) appendUnicodeEscape(index int) (int, error) {
	unit, ok := p.readUnit(index + 1)
	if !ok {
		p.position = index
		return index, p.fail("Bad Unicode escape in JSON at position %d", index)
	}
	index += 4
	switch {
	case unit >= 0xD800 && unit <= 0xDBFF:
		if index+2 < len(p.data) && p.data[index+1] == '\\' && p.data[index+2] == 'u' {
			if low, ok := p.readUnit(index + 3); ok && low >= 0xDC00 && low <= 0xDFFF {
				p.scratch = utf8.AppendRune(p.scratch, 0x10000+(unit-0xD800)<<10+(low-0xDC00))
				return index + 6, nil
			}
		}
		p.scratch = appendSurrogate(p.scratch, unit)
	case unit >= 0xDC00 && unit <= 0xDFFF:
		p.scratch = appendSurrogate(p.scratch, unit)
	default:
		p.scratch = utf8.AppendRune(p.scratch, unit)
	}
	return index, nil
}

func (p *jsonParser) readString() error {
	data := p.data
	p.scratch = p.scratch[:0]
	index := p.position + 1
	segment := index
	for index < len(data) {
		character := data[index]
		switch {
		case character == '"':
			p.scratch = appendCheckedUTF8(p.scratch, data[segment:index])
			p.position = index + 1
			return nil
		case character < 0x20:
			p.position = index
			return p.fail("Bad control character in string literal in JSON at position %d", index)
		case character == '\\':
			p.scratch = appendCheckedUTF8(p.scratch, data[segment:index])
			index++
			if index >= len(data) {
				p.position = len(data)
				return p.fail("Unterminated string in JSON at position %d", len(data))
			}
			switch data[index] {
			case '"', '\\', '/':
				p.scratch = append(p.scratch, data[index])
			case 'b':
				p.scratch = append(p.scratch, '\b')
			case 'f':
				p.scratch = append(p.scratch, '\f')
			case 'n':
				p.scratch = append(p.scratch, '\n')
			case 'r':
				p.scratch = append(p.scratch, '\r')
			case 't':
				p.scratch = append(p.scratch, '\t')
			case 'u':
				var err error
				if index, err = p.appendUnicodeEscape(index); err != nil {
					return err
				}
			default:
				p.position = index
				return p.fail("Bad escaped character in JSON at position %d", index)
			}
			index++
			segment = index
			continue
		}
		index++
	}
	p.position = len(data)
	return p.fail("Unterminated string in JSON at position %d", len(data))
}

func arrayIndex(key string) (uint32, bool) {
	if key == "" || len(key) > 10 || (key[0] == '0' && len(key) > 1) {
		return 0, false
	}
	var value uint64
	for index := 0; index < len(key); index++ {
		if key[index] < '0' || key[index] > '9' {
			return 0, false
		}
		value = value*10 + uint64(key[index]-'0')
	}
	if value >= 1<<32-1 {
		return 0, false
	}
	return uint32(value), true
}

type canonicalEntry struct {
	key        string
	start, end int
	index      uint32
	isIndex    bool
}

func (p *jsonParser) canonicalValue(dst []byte) ([]byte, error) {
	if p.position >= len(p.data) {
		return dst, p.unexpected()
	}
	character := p.data[p.position]
	switch {
	case character == '"':
		if err := p.readString(); err != nil {
			return dst, err
		}
		return appendJSONString(dst, string(p.scratch)), nil
	case character == '{':
		return p.canonicalObject(dst)
	case character == '[':
		return p.canonicalArray(dst)
	case character == 't' || character == 'f' || character == 'n':
		var field jsonField
		if err := p.readLiteral(&field); err != nil {
			return dst, err
		}
		switch {
		case field.kind == jsonNull:
			return append(dst, "null"...), nil
		case field.flag:
			return append(dst, "true"...), nil
		}
		return append(dst, "false"...), nil
	}
	number, err := p.readNumber()
	if err != nil {
		return dst, err
	}
	if math.IsInf(number, 0) || math.IsNaN(number) {
		return append(dst, "null"...), nil
	}
	return appendJSNumber(dst, number), nil
}

func (p *jsonParser) canonicalArray(dst []byte) ([]byte, error) {
	p.position++
	dst = append(dst, '[')
	p.skipSpace()
	if p.position < len(p.data) && p.data[p.position] == ']' {
		p.position++
		return append(dst, ']'), nil
	}
	for first := true; ; first = false {
		if !first {
			dst = append(dst, ',')
		}
		p.skipSpace()
		var err error
		if dst, err = p.canonicalValue(dst); err != nil {
			return dst, err
		}
		p.skipSpace()
		if p.position >= len(p.data) {
			return dst, p.unexpected()
		}
		switch p.data[p.position] {
		case ',':
			p.position++
		case ']':
			p.position++
			return append(dst, ']'), nil
		default:
			return dst, p.unexpected()
		}
	}
}

func (p *jsonParser) canonicalObject(dst []byte) ([]byte, error) {
	p.position++
	p.skipSpace()
	if p.position < len(p.data) && p.data[p.position] == '}' {
		p.position++
		return append(dst, '{', '}'), nil
	}
	var arena []byte
	var entries []canonicalEntry
	seen := make(map[string]int)
	for {
		p.skipSpace()
		if p.position >= len(p.data) || p.data[p.position] != '"' {
			return dst, p.unexpected()
		}
		key, err := p.readPlainString()
		if err != nil {
			return dst, err
		}
		p.skipSpace()
		if p.position >= len(p.data) || p.data[p.position] != ':' {
			return dst, p.unexpected()
		}
		p.position++
		p.skipSpace()
		start := len(arena)
		if arena, err = p.canonicalValue(arena); err != nil {
			return dst, err
		}
		if found, exists := seen[key]; exists {
			entries[found].start, entries[found].end = start, len(arena)
		} else {
			index, isIndex := arrayIndex(key)
			seen[key] = len(entries)
			entries = append(entries, canonicalEntry{key: key, start: start, end: len(arena), index: index, isIndex: isIndex})
		}
		p.skipSpace()
		if p.position >= len(p.data) {
			return dst, p.unexpected()
		}
		if p.data[p.position] == ',' {
			p.position++
			continue
		}
		if p.data[p.position] != '}' {
			return dst, p.unexpected()
		}
		p.position++
		break
	}
	sort.SliceStable(entries, func(left, right int) bool {
		if entries[left].isIndex != entries[right].isIndex {
			return entries[left].isIndex
		}
		return entries[left].isIndex && entries[left].index < entries[right].index
	})
	dst = append(dst, '{')
	for index, entry := range entries {
		if index > 0 {
			dst = append(dst, ',')
		}
		dst = appendJSONString(dst, entry.key)
		dst = append(dst, ':')
		dst = append(dst, arena[entry.start:entry.end]...)
	}
	return append(dst, '}'), nil
}
