package xlsx

import (
	"bytes"
	"fmt"
	"unicode/utf8"
)

const (
	maxHTMLTagBytes       = 1048576
	maxHTMLAttributes     = 256
	maxHTMLReferenceBytes = 32
	maxHTMLStyleBytes     = 1048576
	maxHTMLTagNameBytes   = 256
)

const (
	htmlModeText = iota
	htmlModeComment
	htmlModeDeclaration
	htmlModeRaw
	htmlModePlaintext
	htmlModeTag
	htmlModeEndTag
)

const (
	tagBeforeName = iota
	tagName
	tagAfterName
	tagBeforeValue
	tagQuoted
	tagUnquoted
)

var rawTextElements = map[string]struct{}{
	"script": {}, "style": {}, "textarea": {}, "title": {}, "xmp": {}, "iframe": {}, "noembed": {}, "noframes": {}, "noscript": {},
}

type htmlAttributes struct {
	count  int
	names  [][]byte
	values [][]byte
	arena  []byte
}

func (a *htmlAttributes) get(name string) ([]byte, bool) {
	for index := 0; index < a.count; index++ {
		if string(a.names[index]) == name {
			return a.values[index], true
		}
	}
	return nil, false
}

func (a *htmlAttributes) reset() {
	a.count = 0
	a.arena = a.arena[:0]
}

func (a *htmlAttributes) add(name, value []byte) {
	if a.count == len(a.names) {
		a.names = append(a.names, nil)
		a.values = append(a.values, nil)
	}
	a.names[a.count] = name
	a.values[a.count] = value
	a.count++
}

type htmlHandler interface {
	wantsText() bool
	startTag(name []byte, attributes *htmlAttributes, offset int64) error
	endTag(name []byte, offset, endOffset int64) error
	text(text []byte) error
	styleText(text []byte) error
}

func isHTMLSpace(code byte) bool {
	return code == 32 || code == 9 || code == 10 || code == 13 || code == 12
}

func isHTMLLetter(code byte) bool {
	lower := code | 32
	return lower >= 'a' && lower <= 'z'
}

func isHTMLNameCharacter(code byte) bool {
	return isHTMLLetter(code) || (code >= '0' && code <= '9') || code == ':' || code == '-' || code == '_'
}

func lowerASCIIInto(destination, source []byte) []byte {
	for _, character := range source {
		if character >= 'A' && character <= 'Z' {
			character |= 32
		}
		destination = append(destination, character)
	}
	return destination
}

func referenceTailLength(buffer []byte, end, start int) int {
	from := max(start, end-maxHTMLReferenceBytes-1)
	ampersand := bytes.LastIndexByte(buffer[from:end], '&')
	if ampersand < 0 {
		return 0
	}
	ampersand += from
	if bytes.IndexByte(buffer[ampersand:end], ';') < 0 {
		return end - ampersand
	}
	return 0
}

type htmlTokenizer struct {
	handler          htmlHandler
	view             viewDecoder
	attributeTags    map[string]struct{}
	pending          []byte
	joined           []byte
	bufferOffset     int64
	blocked          bool
	mode             int
	tagNameText      []byte
	tagStart         int64
	tagState         int
	tagQuote         byte
	tagCollect       bool
	tagText          []byte
	rawName          string
	endName          []byte
	endStart         int64
	styleBuffer      []byte
	styleBytes       int
	styleDropped     bool
	nameScratch      []byte
	decoded          []byte
	referenced       []byte
	attributes       htmlAttributes
	maxTagBytes      int
	maxImageTagBytes int
}

func newHTMLTokenizer(handler htmlHandler, view viewDecoder, attributeTags []string, baseOffset int64) *htmlTokenizer {
	tags := make(map[string]struct{}, len(attributeTags))
	for _, name := range attributeTags {
		tags[name] = struct{}{}
	}
	return &htmlTokenizer{handler: handler, view: view, attributeTags: tags, bufferOffset: baseOffset, maxTagBytes: maxHTMLTagBytes, maxImageTagBytes: maxHTMLTagBytes}
}

func (t *htmlTokenizer) write(block []byte) error {
	buffer := block
	if len(t.pending) > 0 {
		t.joined = append(append(t.joined[:0], t.pending...), block...)
		buffer = t.joined
	}
	return t.process(buffer)
}

func (t *htmlTokenizer) end() error {
	if unclosed := t.unclosedConstruct(); unclosed != "" {
		return readError(CodeBadXML, fmt.Sprintf("The HTML file ends inside %s. The reader does not drop the rest of the file in silence.", unclosed))
	}
	if t.mode == htmlModeText && len(t.pending) > 0 && (t.pending[0] != '<' || len(t.pending) == 1) && t.handler.wantsText() {
		if err := t.emitText(t.pending); err != nil {
			return err
		}
	}
	t.pending = t.pending[:0]
	return nil
}

func (t *htmlTokenizer) unclosedConstruct() string {
	switch t.mode {
	case htmlModeComment:
		return "a comment that has no end"
	case htmlModeDeclaration:
		return "a declaration that has no end"
	case htmlModeRaw:
		return fmt.Sprintf("a <%s> element that has no end tag", t.rawName)
	case htmlModePlaintext:
		return "a <plaintext> element, which has no end"
	case htmlModeTag:
		if t.tagState == tagQuoted {
			return fmt.Sprintf("an attribute value of a <%s> tag that has no closing quote", t.tagNameText)
		}
	}
	return ""
}

func (t *htmlTokenizer) process(buffer []byte) error {
	length := len(buffer)
	position := 0
	t.blocked = false
	for position < length && !t.blocked {
		var err error
		switch t.mode {
		case htmlModeText:
			position, err = t.scanText(buffer, position)
		case htmlModeTag:
			position, err = t.scanTag(buffer, position)
		case htmlModeEndTag:
			position, err = t.scanEndTag(buffer, position)
		case htmlModeComment:
			position = t.scanComment(buffer, position)
		case htmlModeDeclaration:
			position = t.scanDeclaration(buffer, position)
		case htmlModeRaw:
			position, err = t.scanRaw(buffer, position)
		default:
			position = length
			t.blocked = true
		}
		if err != nil {
			return err
		}
	}
	t.bufferOffset += int64(position)
	t.pending = append(t.pending[:0], buffer[position:]...)
	return nil
}

func (t *htmlTokenizer) scanText(buffer []byte, position int) (int, error) {
	length := len(buffer)
	handler := t.handler
	lt := bytes.IndexByte(buffer[position:], '<')
	if lt < 0 {
		if !handler.wantsText() {
			return length, nil
		}
		emitEnd := length
		if t.view.encoding == encodingUTF8 {
			emitEnd -= utf8TailLength(buffer[position:length])
		}
		emitEnd = min(emitEnd, length-referenceTailLength(buffer, length, position))
		if emitEnd > position {
			if err := t.emitText(buffer[position:emitEnd]); err != nil {
				return position, err
			}
		}
		t.blocked = true
		return max(position, emitEnd), nil
	}
	lt += position
	if lt > position && handler.wantsText() {
		if err := t.emitText(buffer[position:lt]); err != nil {
			return position, err
		}
	}
	if lt+1 >= length {
		t.blocked = true
		return lt, nil
	}
	next := buffer[lt+1]
	if next == '!' {
		if length-lt < 4 {
			t.blocked = true
			return lt, nil
		}
		if bytes.HasPrefix(buffer[lt:], []byte("<!--")) {
			t.mode = htmlModeComment
		} else {
			t.mode = htmlModeDeclaration
		}
		return lt + 2, nil
	}
	if next == '?' {
		t.mode = htmlModeDeclaration
		return lt + 2, nil
	}
	closing := next == '/'
	nameStart := lt + 1
	if closing {
		nameStart = lt + 2
	}
	if nameStart >= length {
		t.blocked = true
		return lt, nil
	}
	if !isHTMLLetter(buffer[nameStart]) {
		if handler.wantsText() {
			if err := handler.text([]byte{'<'}); err != nil {
				return lt, err
			}
		}
		return lt + 1, nil
	}
	nameEnd := nameStart
	limit := min(length, nameStart+maxHTMLTagNameBytes)
	for nameEnd < limit && isHTMLNameCharacter(buffer[nameEnd]) {
		nameEnd++
	}
	if nameEnd == length && length-nameStart < maxHTMLTagNameBytes {
		t.blocked = true
		return lt, nil
	}
	t.nameScratch = lowerASCIIInto(t.nameScratch[:0], buffer[nameStart:nameEnd])
	if closing {
		t.mode = htmlModeEndTag
		t.endName = append(t.endName[:0], t.nameScratch...)
		t.endStart = t.bufferOffset + int64(lt)
		return nameEnd, nil
	}
	_, collect := t.attributeTags[string(t.nameScratch)]
	t.tagNameText = append(t.tagNameText[:0], t.nameScratch...)
	t.tagStart = t.bufferOffset + int64(lt)
	t.tagState = tagBeforeName
	t.tagCollect = collect
	t.tagText = t.tagText[:0]
	t.mode = htmlModeTag
	if !collect {
		if err := handler.startTag(t.tagNameText, nil, t.tagStart); err != nil {
			return lt, err
		}
	}
	return nameEnd, nil
}

func (t *htmlTokenizer) scanTag(buffer []byte, position int) (int, error) {
	length := len(buffer)
	state := t.tagState
	quote := t.tagQuote
	index := position
	done := false
	for index < length {
		code := buffer[index]
		if state == tagQuoted {
			closing := bytes.IndexByte(buffer[index:], quote)
			if closing < 0 {
				index = length
				break
			}
			index += closing + 1
			state = tagBeforeName
			continue
		}
		if code == '>' {
			done = true
			break
		}
		switch state {
		case tagBeforeName:
			if !isHTMLSpace(code) && code != '/' {
				state = tagName
			}
		case tagName:
			switch {
			case isHTMLSpace(code):
				state = tagAfterName
			case code == '=':
				state = tagBeforeValue
			case code == '/':
				state = tagBeforeName
			}
		case tagAfterName:
			switch {
			case code == '=':
				state = tagBeforeValue
			case code == '/':
				state = tagBeforeName
			case !isHTMLSpace(code):
				state = tagName
			}
		case tagBeforeValue:
			if code == '"' || code == '\'' {
				state = tagQuoted
				quote = code
			} else if !isHTMLSpace(code) {
				state = tagUnquoted
			}
		default:
			if isHTMLSpace(code) {
				state = tagBeforeName
			}
		}
		index++
	}
	if t.tagCollect {
		t.tagText = append(t.tagText, buffer[position:index]...)
		limit := t.maxTagBytes
		if string(t.tagNameText) == "img" {
			limit = t.maxImageTagBytes
		}
		if len(t.tagText) > limit {
			return position, readError(CodeLimit, fmt.Sprintf("An HTML <%s> tag is longer than %d bytes.", t.tagNameText, limit))
		}
	}
	if !done {
		t.tagState = state
		t.tagQuote = quote
		t.blocked = true
		return length, nil
	}
	if t.tagCollect {
		attributes, err := t.parseAttributes(t.tagText)
		if err != nil {
			return position, err
		}
		t.tagText = t.tagText[:0]
		if err := t.handler.startTag(t.tagNameText, attributes, t.tagStart); err != nil {
			return position, err
		}
	}
	if _, raw := rawTextElements[string(t.tagNameText)]; raw {
		t.mode = htmlModeRaw
		t.rawName = string(t.tagNameText)
		t.styleBuffer = t.styleBuffer[:0]
		t.styleDropped = false
	} else if string(t.tagNameText) == "plaintext" {
		t.mode = htmlModePlaintext
	} else {
		t.mode = htmlModeText
	}
	return index + 1, nil
}

func (t *htmlTokenizer) scanEndTag(buffer []byte, position int) (int, error) {
	closing := bytes.IndexByte(buffer[position:], '>')
	if closing < 0 {
		t.blocked = true
		return len(buffer), nil
	}
	closing += position
	t.mode = htmlModeText
	if err := t.handler.endTag(t.endName, t.endStart, t.bufferOffset+int64(closing)+1); err != nil {
		return position, err
	}
	return closing + 1, nil
}

func (t *htmlTokenizer) scanComment(buffer []byte, position int) int {
	end := bytes.Index(buffer[position:], []byte("-->"))
	if end >= 0 {
		t.mode = htmlModeText
		return position + end + 3
	}
	t.blocked = true
	return max(position, len(buffer)-2)
}

func (t *htmlTokenizer) scanDeclaration(buffer []byte, position int) int {
	end := bytes.IndexByte(buffer[position:], '>')
	if end >= 0 {
		t.mode = htmlModeText
		return position + end + 1
	}
	t.blocked = true
	return len(buffer)
}

func (t *htmlTokenizer) scanRaw(buffer []byte, position int) (int, error) {
	length := len(buffer)
	name := t.rawName
	nameLength := len(name)
	isStyle := name == "style"
	search := position
	for {
		offset := bytes.Index(buffer[search:], []byte("</"))
		if offset < 0 {
			keep := max(position, length-(nameLength+2))
			if isStyle {
				t.appendStyle(buffer[position:keep])
			}
			t.blocked = true
			return keep, nil
		}
		candidate := search + offset
		if candidate+2+nameLength >= length {
			if isStyle {
				t.appendStyle(buffer[position:candidate])
			}
			t.blocked = true
			return candidate, nil
		}
		matches := true
		for index := 0; index < nameLength; index++ {
			if buffer[candidate+2+index]|32 != name[index] {
				matches = false
				break
			}
		}
		if matches {
			after := buffer[candidate+2+nameLength]
			matches = isHTMLSpace(after) || after == '/' || after == '>'
		}
		if matches {
			if isStyle {
				t.appendStyle(buffer[position:candidate])
				if err := t.flushStyle(); err != nil {
					return position, err
				}
			}
			t.mode = htmlModeText
			return candidate, nil
		}
		search = candidate + 2
	}
}

func (t *htmlTokenizer) appendStyle(content []byte) {
	if t.styleDropped || len(content) == 0 {
		return
	}
	if t.styleBytes+len(content) > maxHTMLStyleBytes {
		t.styleDropped = true
		t.styleBuffer = t.styleBuffer[:0]
		return
	}
	t.styleBytes += len(content)
	t.styleBuffer = append(t.styleBuffer, content...)
}

func (t *htmlTokenizer) flushStyle() error {
	defer func() { t.styleBuffer = t.styleBuffer[:0] }()
	if t.styleDropped || len(t.styleBuffer) == 0 {
		return nil
	}
	t.decoded = t.view.appendTo(t.decoded[:0], t.styleBuffer)
	return t.handler.styleText(t.decoded)
}

func (t *htmlTokenizer) emitText(raw []byte) error {
	return t.handler.text(t.decode(raw, false))
}

func (t *htmlTokenizer) decode(raw []byte, inAttribute bool) []byte {
	text := raw
	if hasHighByte(raw) {
		t.decoded = t.view.appendTo(t.decoded[:0], raw)
		text = t.decoded
	}
	if bytes.IndexByte(text, '&') >= 0 {
		text = resolveReferences(&t.referenced, text, inAttribute)
	}
	if bytes.IndexByte(text, 0) >= 0 {
		text = replaceNUL(text)
	}
	return text
}

func (t *htmlTokenizer) parseAttributes(text []byte) (*htmlAttributes, error) {
	attributes := &t.attributes
	attributes.reset()
	length := len(text)
	index := 0
	for {
		for index < length && (isHTMLSpace(text[index]) || text[index] == '/') {
			index++
		}
		if index >= length {
			break
		}
		nameStart := index
		index++
		for index < length {
			code := text[index]
			if isHTMLSpace(code) || code == '=' || code == '/' {
				break
			}
			index++
		}
		nameArena := len(attributes.arena)
		attributes.arena = lowerASCIIInto(attributes.arena, text[nameStart:index])
		nameEnd := len(attributes.arena)
		for index < length && isHTMLSpace(text[index]) {
			index++
		}
		var value []byte
		if index < length && text[index] == '=' {
			index++
			for index < length && isHTMLSpace(text[index]) {
				index++
			}
			if index < length {
				first := text[index]
				if first == '"' || first == '\'' {
					closing := bytes.IndexByte(text[index+1:], first)
					if closing < 0 {
						value = text[index+1:]
						index = length
					} else {
						value = text[index+1 : index+1+closing]
						index += closing + 2
					}
				} else {
					valueStart := index
					for index < length && !isHTMLSpace(text[index]) {
						index++
					}
					value = text[valueStart:index]
				}
			}
		}
		if attributes.count >= maxHTMLAttributes {
			return nil, readError(CodeLimit, fmt.Sprintf("An HTML <%s> tag has more than %d attributes.", t.tagNameText, maxHTMLAttributes))
		}
		decoded := t.decode(value, true)
		valueArena := len(attributes.arena)
		attributes.arena = append(attributes.arena, decoded...)
		attributes.add(nil, nil)
		attributes.names[attributes.count-1] = attributes.arena[nameArena:nameEnd:nameEnd]
		attributes.values[attributes.count-1] = attributes.arena[valueArena:len(attributes.arena):len(attributes.arena)]
	}
	return attributes, nil
}

func isHTMLAlphanumeric(code byte) bool {
	return (code >= '0' && code <= '9') || (code >= 'A' && code <= 'Z') || (code >= 'a' && code <= 'z')
}

func isHTMLDigit(code byte, hex bool) bool {
	return (code >= '0' && code <= '9') || (hex && code|32 >= 'a' && code|32 <= 'f')
}

func resolveReferences(buffer *[]byte, text []byte, inAttribute bool) []byte {
	result := (*buffer)[:0]
	last := 0
	replaced := false
	ampersand := bytes.IndexByte(text, '&')
	for ampersand >= 0 {
		end, replacement, codePoint := matchReference(text, ampersand+1, inAttribute)
		if end >= 0 {
			replaced = true
			result = append(result, text[last:ampersand]...)
			if codePoint >= 0 {
				result = utf8.AppendRune(result, codePoint)
			} else {
				result = append(result, replacement...)
			}
			last = end
			ampersand = nextAmpersand(text, last)
		} else {
			ampersand = nextAmpersand(text, ampersand+1)
		}
	}
	if !replaced {
		return text
	}
	result = append(result, text[last:]...)
	*buffer = result
	return result
}

func nextAmpersand(text []byte, from int) int {
	next := bytes.IndexByte(text[from:], '&')
	if next < 0 {
		return -1
	}
	return from + next
}

func matchReference(text []byte, start int, inAttribute bool) (int, string, rune) {
	if start >= len(text) {
		return -1, "", -1
	}
	first := text[start]
	if first == '#' {
		return matchNumericReference(text, start)
	}
	if !isHTMLAlphanumeric(first) {
		return -1, "", -1
	}
	limit := min(len(text), start+maxHTMLReferenceBytes)
	nameEnd := start + 1
	for nameEnd < limit && isHTMLAlphanumeric(text[nameEnd]) {
		nameEnd++
	}
	if nameEnd-start < 2 {
		return -1, "", -1
	}
	if nameEnd < len(text) && text[nameEnd] == ';' {
		switch string(text[start : nameEnd+1]) {
		case "amp;":
			return nameEnd + 1, "&", -1
		case "lt;":
			return nameEnd + 1, "<", -1
		case "gt;":
			return nameEnd + 1, ">", -1
		case "quot;":
			return nameEnd + 1, "\"", -1
		case "apos;":
			return nameEnd + 1, "'", -1
		}
		if replacement, found := htmlNamedReferences()[string(text[start:nameEnd+1])]; found {
			return nameEnd + 1, replacement, -1
		}
	}
	table := htmlNamedReferences()
	for length := min(maxLegacyReferenceName, nameEnd-start); length >= 2; length-- {
		replacement, found := table[string(text[start:start+length])]
		if !found {
			continue
		}
		if inAttribute && start+length < len(text) {
			after := text[start+length]
			if after == '=' || isHTMLAlphanumeric(after) {
				return -1, "", -1
			}
		}
		return start + length, replacement, -1
	}
	return -1, "", -1
}

func matchNumericReference(text []byte, start int) (int, string, rune) {
	hex := start+1 < len(text) && text[start+1]|32 == 'x'
	digitsStart := start + 1
	base := 10
	if hex {
		digitsStart = start + 2
		base = 16
	}
	limit := min(len(text), start+maxHTMLReferenceBytes)
	value := 0
	index := digitsStart
	for ; index < limit; index++ {
		code := text[index]
		if !isHTMLDigit(code, hex) {
			break
		}
		digit := int(code - '0')
		if code > '9' {
			digit = int(code|32-'a') + 10
		}
		value = value*base + digit
		if value > 0x10ffff {
			value = 0x110000
		}
	}
	if index == digitsStart {
		return -1, "", -1
	}
	if index == limit && limit < len(text) && isHTMLDigit(text[index], hex) {
		return -1, "", -1
	}
	var codePoint rune
	switch {
	case value == 0 || value > 0x10ffff || (value >= 0xd800 && value <= 0xdfff):
		codePoint = 0xfffd
	case value >= 0x80 && value <= 0x9f:
		codePoint = windows1252High[value-0x80]
	default:
		codePoint = rune(value)
	}
	if index < len(text) && text[index] == ';' {
		index++
	}
	return index, "", codePoint
}
