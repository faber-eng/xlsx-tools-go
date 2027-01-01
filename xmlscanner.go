package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

const (
	maxXMLTokenBytes  = 1048576
	maxXMLAttributes  = 1024
	maxXMLDepth       = 256
	maxPrefixBytes    = 64
	xmlBlockBytes     = 65536
	minXMLBufferBytes = 1024
	xmlMinFillBytes   = 32768
	maxEmptyXMLReads  = 100
	xmlDoctypeMessage = "a DOCTYPE or entity declaration is not allowed"
)

type xmlAttributes struct {
	names    [][]byte
	values   [][]byte
	prefixed []bool
	count    int
	arena    []byte
}

func (a *xmlAttributes) get(name string) ([]byte, bool) {
	return a.lookup(name, false)
}

func (a *xmlAttributes) getPrefixed(name string) ([]byte, bool) {
	return a.lookup(name, true)
}

func (a *xmlAttributes) lookup(name string, preferPrefixed bool) ([]byte, bool) {
	var fallback []byte
	found := false
	for index := 0; index < a.count; index++ {
		if string(a.names[index]) != name {
			continue
		}
		if a.prefixed[index] == preferPrefixed {
			return a.values[index], true
		}
		if !found {
			fallback = a.values[index]
			found = true
		}
	}
	return fallback, found
}

type xmlHandler interface {
	wantsText() bool
	open(name []byte, attributes *xmlAttributes) error
	text(text []byte) error
	close(name []byte) error
}

type xmlScanner struct {
	longBlock bool
	strictXMLState
	strict        bool
	handler       xmlHandler
	part          string
	depth         int
	attributes    xmlAttributes
	scratch       []byte
	raw           func(destination, source []byte) []byte
	rawBuffer     []byte
	origin        int64
	start         int64
	finish        int64
	skipName      []byte
	skipDepth     int
	skipNested    bool
	skipLevel     int
	sizeHint      int
	minFill       int
	chars         xmlCharChecker
	documentStart int64
	markedDepth   int
	markedFinish  int64
}

func newXMLScanner(handler xmlHandler, part string) *xmlScanner {
	return &xmlScanner{handler: handler, part: part}
}

func newOffsetXMLScanner(handler xmlHandler, part string, origin int64, raw func(destination, source []byte) []byte) *xmlScanner {
	return &xmlScanner{handler: handler, part: part, origin: origin, raw: raw}
}

func (s *xmlScanner) hintSize(size int64) {
	s.sizeHint = int(min(size, xmlBlockBytes))
}

func (s *xmlScanner) skipToClose(name string) {
	s.skipName = []byte(name)
	s.skipDepth = s.depth - 1
	s.skipNested = false
}

func (s *xmlScanner) skipElement(name string) {
	s.skipToClose(name)
	s.skipNested = true
	s.skipLevel = 0
}

func (s *xmlScanner) markElement() {
	s.markedDepth = s.depth
	s.markedFinish = s.finish
}

func (s *xmlScanner) endMarkedElement() error {
	outside := s.markedDepth - 1
	if s.finish == s.markedFinish {
		outside = s.markedDepth
	}
	if s.depth != outside {
		return s.fail("an end tag does not close its element")
	}
	return nil
}

func (s *xmlScanner) tooDeep() error {
	return readError(CodeLimit, fmt.Sprintf("%s has elements nested more than %d levels deep.", s.part, maxXMLDepth))
}

func (s *xmlScanner) tokenTooLong() error {
	return readError(CodeLimit, fmt.Sprintf("%s has a tag, a text or a comment longer than %d characters", s.part, maxXMLTokenBytes))
}

func (s *xmlScanner) checkLongToken(token []byte) error {
	if unitsExceed(token, maxXMLTokenBytes) {
		return s.tokenTooLong()
	}
	return nil
}

func (s *xmlScanner) checkToken(buffer []byte, from, to int) error {
	if !s.longBlock {
		return nil
	}
	return s.checkLongToken(buffer[from:to])
}

func isByteOrderMarkPrefix(head []byte) bool {
	return bytes.HasPrefix([]byte{0xef, 0xbb, 0xbf}, head)
}

func isXMLSpace(code byte) bool {
	return code == ' ' || code == '\n' || code == '\r' || code == '\t'
}

func localXMLName(name []byte) []byte {
	colon := bytes.IndexByte(name, ':')
	if colon < 0 {
		return name
	}
	return name[colon+1:]
}

func (s *xmlScanner) fail(message string) error {
	return readError(CodeBadXML, fmt.Sprintf("%s is not valid XML: %s", s.part, message))
}

func (s *xmlScanner) scan(source io.Reader) error {
	initial := xmlBlockBytes
	if s.sizeHint > 0 {
		initial = max(s.sizeHint, minXMLBufferBytes)
	}
	buffer := make([]byte, initial)
	filled := 0
	checkedMark := false
	emptyReads := 0
	problem := ""
	problemAt := 0
	minFill := xmlMinFillBytes
	if s.minFill > 0 {
		minFill = s.minFill
	}
	for {
		fresh := 0
		atEnd := false
		for !atEnd && (fresh < minFill || (!checkedMark && filled < 3 && isByteOrderMarkPrefix(buffer[:filled]))) {
			if filled == len(buffer) {
				larger := make([]byte, len(buffer)*2)
				copy(larger, buffer[:filled])
				buffer = larger
			}
			count, err := source.Read(buffer[filled:])
			if s.strict && count > 0 && problem == "" {
				var offset int
				problem, offset = s.chars.feed(buffer[filled : filled+count])
				problemAt = max(filled+offset, 0)
			}
			filled += count
			fresh += count
			atEnd = errors.Is(err, io.EOF)
			if err != nil && !atEnd {
				return err
			}
			if count == 0 && !atEnd {
				emptyReads++
				if emptyReads > maxEmptyXMLReads {
					return readError(CodeIO, "The zip entry returns no data")
				}
				continue
			}
			emptyReads = 0
		}
		if atEnd && s.strict && problem == "" {
			if problem = s.chars.finish(); problem != "" {
				problemAt = max(filled-s.chars.carryN, 0)
			}
		}
		limit := filled
		if problem != "" {
			limit = problemAt
		}
		start := 0
		if !checkedMark {
			checkedMark = true
			if filled >= 3 && buffer[0] == 0xef && buffer[1] == 0xbb && buffer[2] == 0xbf {
				start = 3
			}
			s.documentStart = s.origin + int64(start)
		}
		position, processErr := s.process(buffer[:limit], min(start, limit))
		if processErr != nil {
			return processErr
		}
		if problem != "" {
			return s.fail(problem)
		}
		filled = copy(buffer, buffer[position:filled])
		s.origin += int64(position)
		if err := s.checkLongToken(buffer[:filled]); err != nil {
			return err
		}
		if atEnd {
			break
		}
	}
	if len(bytes.TrimSpace(buffer[:filled])) > 0 {
		if s.strict && s.depth == 0 && buffer[0] != '<' {
			return s.fail("text is outside the root element")
		}
		return s.fail("the file ends inside a token")
	}
	if s.depth != 0 {
		return s.fail("the file ends before all elements close")
	}
	if s.strict && !s.rootSeen {
		return s.fail("the part has no root element")
	}
	return nil
}

func (s *xmlScanner) process(buffer []byte, position int) (int, error) {
	length := len(buffer)
	s.longBlock = length > maxXMLTokenBytes
	handler := s.handler
	for position < length {
		if s.skipName != nil {
			next, err := s.skipScan(buffer, position)
			if err != nil {
				return next, err
			}
			position = next
			if s.skipName != nil {
				break
			}
			continue
		}
		if buffer[position] != '<' {
			next := bytes.IndexByte(buffer[position:], '<')
			if next < 0 {
				break
			}
			if err := s.checkToken(buffer, position, position+next); err != nil {
				return position, err
			}
			if s.strict {
				if s.depth == 0 {
					if err := s.checkOutsideRoot(buffer[position : position+next]); err != nil {
						return position, err
					}
				}
				if err := s.checkUntil(buffer[position:position+next], "]]>", "text has the characters ]]>"); err != nil {
					return position, err
				}
			}
			if handler.wantsText() {
				decoded, err := s.decode(s.rawText(buffer[position : position+next]))
				if err != nil {
					return position, err
				}
				if err := handler.text(decoded); err != nil {
					return position, err
				}
			}
			position += next
			continue
		}
		s.start = s.origin + int64(position)
		next, err := s.scanMarkup(buffer, position)
		if err != nil {
			return position, err
		}
		if next < 0 {
			break
		}
		position = next
	}
	return position, nil
}

func (s *xmlScanner) rawText(text []byte) []byte {
	if s.raw == nil || !hasHighByte(text) {
		return text
	}
	s.rawBuffer = s.raw(s.rawBuffer[:0], text)
	return s.rawBuffer
}

func (s *xmlScanner) skipScan(buffer []byte, from int) (int, error) {
	length := len(buffer)
	position := from
	for {
		open := bytes.IndexByte(buffer[position:], '<')
		if open < 0 {
			return length, nil
		}
		open += position
		if open+1 >= length {
			return open, nil
		}
		switch buffer[open+1] {
		case '!':
			if length-open < 9 {
				return open, nil
			}
			closer, skip := ">", 2
			if bytes.HasPrefix(buffer[open:], []byte("<!--")) {
				closer, skip = "-->", 4
			} else if bytes.HasPrefix(buffer[open:], []byte("<![CDATA[")) {
				closer, skip = "]]>", 9
			}
			end := bytes.Index(buffer[open+skip:], []byte(closer))
			if end < 0 {
				return open, nil
			}
			position = open + skip + end + len(closer)
			if err := s.checkToken(buffer, open, position); err != nil {
				return open, err
			}
		case '?':
			end := bytes.Index(buffer[open+2:], []byte("?>"))
			if end < 0 {
				return open, nil
			}
			position = open + 2 + end + 2
			if err := s.checkToken(buffer, open, position); err != nil {
				return open, err
			}
		case '/':
			end := bytes.IndexByte(buffer[open+2:], '>')
			if end < 0 {
				return open, nil
			}
			end += open + 2
			nameStart := open + 2
			limit := min(end, nameStart+maxPrefixBytes)
			for index := nameStart; index < limit; index++ {
				if buffer[index] == ':' {
					nameStart = index + 1
					break
				}
			}
			nameEnd := end
			for nameEnd > nameStart && isXMLSpace(buffer[nameEnd-1]) {
				nameEnd--
			}
			position = end + 1
			if err := s.checkToken(buffer, open, position); err != nil {
				return open, err
			}
			if bytes.Equal(buffer[nameStart:nameEnd], s.skipName) {
				if s.skipNested && s.skipLevel > 0 {
					s.skipLevel--
					continue
				}
				name := s.skipName
				s.skipName = nil
				s.depth = s.skipDepth
				s.start = s.origin + int64(open)
				s.finish = s.origin + int64(position)
				return position, s.handler.close(name)
			}
		default:
			end := endOfStartTag(buffer, open+1)
			if end < 0 {
				return open, nil
			}
			position = end
			if err := s.checkToken(buffer, open, position); err != nil {
				return open, err
			}
			if s.skipNested && opensElement(buffer[open+1:end], s.skipName) {
				s.skipLevel++
			}
		}
	}
}

func opensElement(tag, localName []byte) bool {
	if len(tag) < 2 || tag[len(tag)-2] == '/' {
		return false
	}
	nameEnd := 0
	for nameEnd < len(tag)-1 && !isXMLSpace(tag[nameEnd]) {
		nameEnd++
	}
	return bytes.Equal(localXMLName(tag[:nameEnd]), localName)
}

func endOfStartTag(buffer []byte, from int) int {
	afterEquals := false
	for index := from; index < len(buffer); index++ {
		code := buffer[index]
		switch {
		case code == '>':
			return index + 1
		case code == '=':
			afterEquals = true
		case (code == '"' || code == '\'') && afterEquals:
			closing := bytes.IndexByte(buffer[index+1:], code)
			if closing < 0 {
				return -1
			}
			index += 1 + closing
			afterEquals = false
		case !isXMLSpace(code):
			afterEquals = false
		}
	}
	return -1
}

func (s *xmlScanner) scanMarkup(buffer []byte, position int) (int, error) {
	if position+1 >= len(buffer) {
		return -1, nil
	}
	switch buffer[position+1] {
	case '/':
		end := bytes.IndexByte(buffer[position+2:], '>')
		if end < 0 {
			return -1, nil
		}
		end += position + 2
		if err := s.checkToken(buffer, position, end+1); err != nil {
			return -1, err
		}
		if s.depth == 0 {
			return -1, s.fail("an end tag has no start tag")
		}
		nameEnd := end
		for nameEnd > position+2 && isXMLSpace(buffer[nameEnd-1]) {
			nameEnd--
		}
		if s.strict {
			if err := s.checkEndTag(buffer[position+2 : nameEnd]); err != nil {
				return -1, err
			}
		}
		closing := s.depth
		s.depth--
		s.finish = s.origin + int64(end) + 1
		err := s.handler.close(localXMLName(buffer[position+2 : nameEnd]))
		if s.strict && len(s.bindings) > 0 {
			s.dropBindings(closing)
		}
		return end + 1, err
	case '?':
		end := bytes.Index(buffer[position+2:], []byte("?>"))
		if end < 0 {
			return -1, nil
		}
		if err := s.checkToken(buffer, position, position+2+end+2); err != nil {
			return -1, err
		}
		if s.strict {
			if err := s.checkInstruction(buffer, position, position+2+end); err != nil {
				return -1, err
			}
		}
		return position + 2 + end + 2, nil
	case '!':
		return s.scanDeclaration(buffer, position)
	}
	return s.scanStartTag(buffer, position)
}

func (s *xmlScanner) scanDeclaration(buffer []byte, position int) (int, error) {
	if len(buffer)-position < 9 {
		return -1, nil
	}
	rest := buffer[position:]
	if bytes.HasPrefix(rest, []byte("<!--")) {
		end := bytes.Index(rest[4:], []byte("-->"))
		if end < 0 {
			return -1, nil
		}
		if err := s.checkToken(rest, 0, 4+end+3); err != nil {
			return -1, err
		}
		if s.strict {
			if hyphens := bytes.Index(rest[4:], []byte("--")); hyphens >= 0 && hyphens < end {
				return -1, s.fail("a comment has two hyphens together")
			}
		}
		return position + 4 + end + 3, nil
	}
	if bytes.HasPrefix(rest, []byte("<![CDATA[")) {
		end := bytes.Index(rest[9:], []byte("]]>"))
		if end < 0 {
			return -1, nil
		}
		if err := s.checkToken(rest, 0, 9+end+3); err != nil {
			return -1, err
		}
		if s.strict && s.depth == 0 {
			return -1, s.fail("text is outside the root element")
		}
		if s.handler.wantsText() {
			if err := s.handler.text(s.rawText(rest[9 : 9+end])); err != nil {
				return -1, err
			}
		}
		return position + 9 + end + 3, nil
	}
	return -1, s.fail(xmlDoctypeMessage)
}

func (s *xmlScanner) scanStartTag(buffer []byte, position int) (int, error) {
	length := len(buffer)
	index := position + 1
	for index < length {
		code := buffer[index]
		if code == '>' || code == '/' || isXMLSpace(code) {
			break
		}
		index++
	}
	if index >= length {
		return -1, nil
	}
	if index == position+1 {
		return -1, s.fail("an element has no name")
	}
	qualified := buffer[position+1 : index]
	name := localXMLName(qualified)
	if s.strict {
		if err := s.beginStrictTag(qualified); err != nil {
			return -1, err
		}
	}
	attributes := &s.attributes
	attributes.count = 0
	attributes.arena = attributes.arena[:0]
	for {
		for index < length && isXMLSpace(buffer[index]) {
			index++
		}
		if index >= length {
			return -1, nil
		}
		code := buffer[index]
		if code == '>' {
			if err := s.checkToken(buffer, position, index+1); err != nil {
				return -1, err
			}
			s.depth++
			if s.depth > maxXMLDepth {
				return -1, s.tooDeep()
			}
			if s.strict {
				s.pushName(qualified)
				s.rootSeen = true
				if err := s.commitBindings(s.depth); err != nil {
					return -1, err
				}
				if err := s.checkPrefixesBound(qualified); err != nil {
					return -1, err
				}
				if err := s.checkExpandedNames(); err != nil {
					return -1, err
				}
			}
			s.finish = s.origin + int64(index) + 1
			return index + 1, s.handler.open(name, attributes)
		}
		if code == '/' {
			if index+1 >= length {
				return -1, nil
			}
			if buffer[index+1] != '>' {
				return -1, s.fail(fmt.Sprintf("the element %s has a bad end", name))
			}
			if err := s.checkToken(buffer, position, index+2); err != nil {
				return -1, err
			}
			if s.depth+1 > maxXMLDepth {
				return -1, s.tooDeep()
			}
			s.finish = s.origin + int64(index) + 2
			s.rootSeen = true
			if s.strict {
				if err := s.commitBindings(s.depth + 1); err != nil {
					return -1, err
				}
				if err := s.checkPrefixesBound(qualified); err != nil {
					return -1, err
				}
				if err := s.checkExpandedNames(); err != nil {
					return -1, err
				}
			}
			if err := s.handler.open(name, attributes); err != nil {
				return -1, err
			}
			s.skipName = nil
			err := s.handler.close(name)
			if s.strict {
				s.dropBindings(s.depth + 1)
			}
			return index + 2, err
		}
		nameStart := index
		for index < length {
			current := buffer[index]
			if current == '=' || current == '>' || current == '/' || isXMLSpace(current) {
				break
			}
			index++
		}
		if index >= length {
			return -1, nil
		}
		attributeName := buffer[nameStart:index]
		if s.strict && !isXMLName(attributeName) {
			return -1, s.fail(invalidNameMessage)
		}
		for index < length && isXMLSpace(buffer[index]) {
			index++
		}
		if index >= length {
			return -1, nil
		}
		if buffer[index] != '=' {
			return -1, s.fail(fmt.Sprintf("the attribute %s has no value", attributeName))
		}
		index++
		for index < length && isXMLSpace(buffer[index]) {
			index++
		}
		if index >= length {
			return -1, nil
		}
		quote := buffer[index]
		if quote != '"' && quote != '\'' {
			return -1, s.fail(fmt.Sprintf("the attribute %s has no quotes", attributeName))
		}
		closing := bytes.IndexByte(buffer[index+1:], quote)
		if closing < 0 {
			return -1, nil
		}
		closing += index + 1
		if s.strict {
			rawValue := buffer[index+1 : closing]
			if err := s.checkAttributeTwice(attributeName); err != nil {
				return -1, err
			}
			if err := s.checkUntil(rawValue, "<", "an attribute value has the character <"); err != nil {
				return -1, err
			}
			if closing+1 >= length {
				return -1, nil
			}
			if after := buffer[closing+1]; after != '>' && after != '/' && !isXMLSpace(after) {
				return -1, s.fail("attributes are not separated by white space")
			}
			if isNamespaceDeclaration(attributeName) {
				if err := s.declare(attributeName, rawValue); err != nil {
					return -1, err
				}
			} else if colon := bytes.IndexByte(attributeName, ':'); colon > 0 {
				s.attrNames = append(s.attrNames, attributeName)
			}
		}
		if !bytes.HasPrefix(attributeName, []byte("xmlns")) {
			if attributes.count >= maxXMLAttributes {
				return -1, s.fail(fmt.Sprintf("the element %s has more than %d attributes", name, maxXMLAttributes))
			}
			value, err := s.decodeAttribute(buffer[index+1 : closing])
			if err != nil {
				return -1, err
			}
			local := localXMLName(attributeName)
			attributes.set(local, value, len(local) != len(attributeName))
		}
		index = closing + 1
	}
}

func (a *xmlAttributes) set(name, value []byte, prefixed bool) {
	if a.count == len(a.names) {
		a.names = append(a.names, nil)
		a.values = append(a.values, nil)
		a.prefixed = append(a.prefixed, false)
	}
	a.names[a.count] = name
	a.values[a.count] = value
	a.prefixed[a.count] = prefixed
	a.count++
}

func (s *xmlScanner) decodeAttribute(text []byte) ([]byte, error) {
	arena := s.attributes.arena
	start := len(arena)
	if s.raw != nil && hasHighByte(text) {
		arena = s.raw(arena, text)
		text = arena[start:]
		s.attributes.arena = arena
		start = len(arena)
	}
	if bytes.IndexByte(text, '&') < 0 {
		return text, nil
	}
	decoded, err := s.appendDecoded(arena, text)
	if err != nil {
		return nil, err
	}
	s.attributes.arena = decoded
	return decoded[start:], nil
}

func (s *xmlScanner) decode(text []byte) ([]byte, error) {
	if bytes.IndexByte(text, '&') < 0 {
		return text, nil
	}
	decoded, err := s.appendDecoded(s.scratch[:0], text)
	s.scratch = decoded
	return decoded, err
}

func (s *xmlScanner) appendDecoded(destination, text []byte) ([]byte, error) {
	last := 0
	for {
		offset := bytes.IndexByte(text[last:], '&')
		if offset < 0 {
			break
		}
		ampersand := last + offset
		semicolon := bytes.IndexByte(text[ampersand:], ';')
		if semicolon < 0 || semicolon > 10 {
			if s.strict {
				return destination, s.fail(invalidReferenceMessage)
			}
			return destination, s.fail("a character reference is not complete")
		}
		semicolon += ampersand
		destination = append(destination, text[last:ampersand]...)
		reference := text[ampersand+1 : semicolon]
		switch string(reference) {
		case "amp":
			destination = append(destination, '&')
		case "lt":
			destination = append(destination, '<')
		case "gt":
			destination = append(destination, '>')
		case "quot":
			destination = append(destination, '"')
		case "apos":
			destination = append(destination, '\'')
		default:
			codePoint, ok := numericReference(reference)
			if s.strict && (!ok || !isXMLChar(codePoint)) {
				return destination, s.fail(invalidReferenceMessage)
			}
			switch {
			case !ok:
				return destination, s.refuse(reference)
			case codePoint >= 0xd800 && codePoint <= 0xdbff:
				low, next, err := s.lowSurrogateAfter(text, semicolon+1)
				if err != nil {
					return destination, err
				}
				if low < 0 {
					return destination, s.refuse(reference)
				}
				destination = utf8.AppendRune(destination, 0x10000+(codePoint-0xd800)<<10+(low-0xdc00))
				semicolon = next
			case codePoint >= 0xdc00 && codePoint <= 0xdfff:
				return destination, s.refuse(reference)
			default:
				destination = utf8.AppendRune(destination, codePoint)
			}
		}
		last = semicolon + 1
	}
	return append(destination, text[last:]...), nil
}

func (s *xmlScanner) refuse(reference []byte) error {
	return s.fail(fmt.Sprintf("the reference &%s; is not allowed. A surrogate must be a high and a low reference together, and only 5 named references and numeric references work.", reference))
}

func (s *xmlScanner) lowSurrogateAfter(text []byte, from int) (rune, int, error) {
	if from+1 >= len(text) || text[from] != '&' || text[from+1] != '#' {
		return -1, 0, nil
	}
	semicolon := bytes.IndexByte(text[from:], ';')
	if semicolon < 0 || semicolon > 10 {
		return -1, 0, nil
	}
	semicolon += from
	codePoint, ok := numericReference(text[from+1 : semicolon])
	if !ok {
		return -1, 0, s.refuse(text[from+1 : semicolon])
	}
	if codePoint < 0xdc00 || codePoint > 0xdfff {
		return -1, 0, nil
	}
	return codePoint, semicolon, nil
}

func numericReference(reference []byte) (rune, bool) {
	if len(reference) < 2 || reference[0] != '#' {
		return 0, false
	}
	base := rune(10)
	digits := reference[1:]
	maxDigits := 7
	if digits[0] == 'x' {
		base = 16
		digits = digits[1:]
		maxDigits = 6
	}
	if len(digits) == 0 || len(digits) > maxDigits {
		return 0, false
	}
	var value rune
	for _, digit := range digits {
		var number rune
		switch {
		case digit >= '0' && digit <= '9':
			number = rune(digit - '0')
		case base == 16 && digit >= 'a' && digit <= 'f':
			number = rune(digit-'a') + 10
		case base == 16 && digit >= 'A' && digit <= 'F':
			number = rune(digit-'A') + 10
		default:
			return 0, false
		}
		value = value*base + number
	}
	if value == 0 || value > 0x10ffff {
		return 0, false
	}
	return value, true
}
