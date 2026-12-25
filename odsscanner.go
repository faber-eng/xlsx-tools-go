package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
)

const (
	noNamespace              uint8 = 0
	namespaceDeclarationName       = "xmlns"
)

type namespaceHandler interface {
	wantsText() bool
	open(name []byte, attributes *namespaceAttributes) error
	text(text []byte) error
	close(name []byte) error
}

type namespaceAttributes struct {
	*xmlAttributes
	spaces   []uint8
	prefixes [][]byte
}

func (a *namespaceAttributes) getIn(space uint8, name string) ([]byte, bool) {
	for index := 0; index < a.count; index++ {
		if a.spaces[index] == space && string(a.names[index]) == name {
			return a.values[index], true
		}
	}
	return nil, false
}

type namespaceScope struct {
	depth    int
	prefixes []string
	spaces   []uint8
}

type namespaceScanner struct {
	core           xmlScanner
	handler        namespaceHandler
	elementSpace   uint8
	spaceOfAddress map[string]uint8
	baseDepth      int
	attributes     namespaceAttributes
	levelNames     [][]byte
	openSpaces     []uint8
	scopePrefixes  []string
	scopeSpaces    []uint8
	scopeDepths    []int
	bound          map[string][]uint8
	newPrefixes    [][]byte
	newSpaces      []uint8
	prefixBytes    int
	skipLevel      int
}

func newNamespaceScanner(handler namespaceHandler, part string, namespaces []string, origin int64, scope *namespaceScope) (*namespaceScanner, error) {
	scanner := &namespaceScanner{handler: handler, spaceOfAddress: make(map[string]uint8, len(namespaces)), bound: map[string][]uint8{}}
	scanner.core.part = part
	scanner.core.origin = origin
	scanner.core.raw = appendUTF8Replacing
	scanner.attributes.xmlAttributes = &scanner.core.attributes
	for index, address := range namespaces {
		scanner.spaceOfAddress[address] = uint8(index + 1)
	}
	if scope == nil {
		return scanner, nil
	}
	scanner.baseDepth = scope.depth
	scanner.core.depth = scope.depth
	for index, prefix := range scope.prefixes {
		if err := scanner.bind(prefix, scope.spaces[index], scope.depth); err != nil {
			return nil, err
		}
	}
	return scanner, nil
}

func (s *namespaceScanner) hintSize(size int64) {
	s.core.hintSize(size)
}

func (s *namespaceScanner) tokenStart() int64 {
	return s.core.start
}

func (s *namespaceScanner) tokenEnd() int64 {
	return s.core.finish
}

func (s *namespaceScanner) outerScope() namespaceScope {
	depth := s.core.depth - 1
	count := len(s.scopePrefixes)
	for count > 0 && s.scopeDepths[count-1] > depth {
		count--
	}
	return namespaceScope{
		depth:    depth,
		prefixes: append([]string(nil), s.scopePrefixes[:count]...),
		spaces:   append([]uint8(nil), s.scopeSpaces[:count]...),
	}
}

func (s *namespaceScanner) skipElement() {
	s.skipLevel = 1
}

func latin1Text(data []byte) string {
	runes := make([]rune, len(data))
	for index, code := range data {
		runes[index] = rune(code)
	}
	return string(runes)
}

func (s *namespaceScanner) tokenTooLong() error {
	return readError(CodeLimit, fmt.Sprintf("%s has a tag, a text or a comment longer than %d characters", s.core.part, maxXMLTokenBytes))
}

func (s *namespaceScanner) checkToken(length int) error {
	if length > maxXMLTokenBytes {
		return s.tokenTooLong()
	}
	return nil
}

func (s *namespaceScanner) unbound() error {
	return readError(CodeBadXML, s.core.part+unboundPrefixText)
}

func (s *namespaceScanner) scan(source io.Reader) error {
	initial := xmlBlockBytes
	if s.core.sizeHint > 0 {
		initial = max(s.core.sizeHint, minXMLBufferBytes)
	}
	minFill := xmlMinFillBytes
	if s.core.minFill > 0 {
		minFill = s.core.minFill
	}
	buffer := make([]byte, initial)
	filled := 0
	emptyReads := 0
	atEnd := false
	for !atEnd {
		fresh := 0
		for !atEnd && fresh < minFill {
			if filled == len(buffer) {
				larger := make([]byte, len(buffer)*2)
				copy(larger, buffer[:filled])
				buffer = larger
			}
			count, err := source.Read(buffer[filled:])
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
		position, err := s.process(buffer[:filled])
		if err != nil {
			return err
		}
		filled = copy(buffer, buffer[position:filled])
		s.core.origin += int64(position)
		if filled > maxXMLTokenBytes {
			return s.tokenTooLong()
		}
	}
	return s.end(buffer[:filled])
}

func (s *namespaceScanner) end(pending []byte) error {
	for _, code := range pending {
		if !isJSNumberSpace(code) && code != 0xa0 {
			return s.core.fail("the file ends inside a token")
		}
	}
	if s.core.depth != s.baseDepth {
		return s.core.fail("the file ends before all elements close")
	}
	return nil
}

func (s *namespaceScanner) process(buffer []byte) (int, error) {
	length := len(buffer)
	position := 0
	for position < length {
		if s.skipLevel > 0 {
			next, err := s.skipScan(buffer, position)
			if err != nil {
				return next, err
			}
			position = next
			if s.skipLevel > 0 {
				break
			}
			continue
		}
		if buffer[position] != '<' {
			next := bytes.IndexByte(buffer[position:], '<')
			if next < 0 {
				break
			}
			if err := s.checkToken(next); err != nil {
				return position, err
			}
			if s.handler.wantsText() {
				decoded, err := s.core.decode(s.core.rawText(buffer[position : position+next]))
				if err != nil {
					return position, err
				}
				if err := s.handler.text(decoded); err != nil {
					return position, err
				}
			}
			position += next
			continue
		}
		s.core.start = s.core.origin + int64(position)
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

func (s *namespaceScanner) skipScan(buffer []byte, from int) (int, error) {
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
			closer, skip := "-->", 4
			if !bytes.HasPrefix(buffer[open:], []byte("<!--")) {
				if !bytes.HasPrefix(buffer[open:], []byte("<![CDATA[")) {
					return open, s.core.fail(xmlDoctypeMessage)
				}
				closer, skip = "]]>", 9
			}
			end := bytes.Index(buffer[open+skip:], []byte(closer))
			if end < 0 {
				return open, nil
			}
			position = open + skip + end + len(closer)
			if err := s.checkToken(position - open); err != nil {
				return open, err
			}
		case '?':
			end := bytes.Index(buffer[open+2:], []byte("?>"))
			if end < 0 {
				return open, nil
			}
			position = open + 2 + end + 2
			if err := s.checkToken(position - open); err != nil {
				return open, err
			}
		case '/':
			end := bytes.IndexByte(buffer[open+2:], '>')
			if end < 0 {
				return open, nil
			}
			end += open + 2
			position = end + 1
			if err := s.checkToken(position - open); err != nil {
				return open, err
			}
			s.skipLevel--
			if s.skipLevel > 0 {
				continue
			}
			s.core.start = s.core.origin + int64(open)
			return position, s.closeElement(buffer, open+2, end)
		default:
			nameEnd, err := s.elementNameEnd(buffer, open+1)
			if err != nil || nameEnd < 0 {
				return open, err
			}
			end := endOfStartTag(buffer, nameEnd)
			if end < 0 {
				return open, nil
			}
			if err := s.checkToken(end - open); err != nil {
				return open, err
			}
			if s.core.depth+s.skipLevel > maxXMLDepth {
				return open, s.core.tooDeep()
			}
			if buffer[end-2] != '/' {
				s.skipLevel++
			}
			position = end
		}
	}
}

func (s *namespaceScanner) scanMarkup(buffer []byte, position int) (int, error) {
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
		if err := s.checkToken(end + 1 - position); err != nil {
			return -1, err
		}
		if s.core.depth == s.baseDepth {
			return -1, s.core.fail("an end tag has no start tag")
		}
		return end + 1, s.closeElement(buffer, position+2, end)
	case '?':
		end := bytes.Index(buffer[position+2:], []byte("?>"))
		if end < 0 {
			return -1, nil
		}
		next := position + 2 + end + 2
		return next, s.checkToken(next - position)
	case '!':
		return s.scanDeclaration(buffer, position)
	}
	return s.scanTag(buffer, position)
}

func (s *namespaceScanner) scanDeclaration(buffer []byte, position int) (int, error) {
	if len(buffer)-position < 9 {
		return -1, nil
	}
	rest := buffer[position:]
	if bytes.HasPrefix(rest, []byte("<!--")) {
		end := bytes.Index(rest[4:], []byte("-->"))
		if end < 0 {
			return -1, nil
		}
		return position + 4 + end + 3, s.checkToken(4 + end + 3)
	}
	if bytes.HasPrefix(rest, []byte("<![CDATA[")) {
		end := bytes.Index(rest[9:], []byte("]]>"))
		if end < 0 {
			return -1, nil
		}
		if s.handler.wantsText() {
			if err := s.handler.text(s.core.rawText(rest[9 : 9+end])); err != nil {
				return -1, err
			}
		}
		return position + 9 + end + 3, s.checkToken(9 + end + 3)
	}
	return -1, s.core.fail(xmlDoctypeMessage)
}

func (s *namespaceScanner) elementNameEnd(buffer []byte, from int) (int, error) {
	index := from
	for ; index < len(buffer); index++ {
		code := buffer[index]
		if code == '>' || code == '/' || isXMLSpace(code) {
			break
		}
		if code == '=' || code == '"' || code == '\'' || code == '<' {
			return -1, s.core.fail(invalidNameMessage)
		}
	}
	if index >= len(buffer) {
		return -1, nil
	}
	if index == from {
		return -1, s.core.fail("an element has no name")
	}
	return index, nil
}

func (s *namespaceScanner) resetTag() {
	attributes := &s.attributes
	attributes.count = 0
	attributes.arena = attributes.arena[:0]
	attributes.spaces = attributes.spaces[:0]
	attributes.prefixes = attributes.prefixes[:0]
	if len(s.newPrefixes) == 0 {
		return
	}
	s.newPrefixes = s.newPrefixes[:0]
	s.newSpaces = s.newSpaces[:0]
	s.core.seenNames = s.core.seenNames[:0]
	if s.core.seenSetUsed {
		clear(s.core.seenSet)
		s.core.seenSetUsed = false
	}
}

func (s *namespaceScanner) scanTag(buffer []byte, position int) (int, error) {
	length := len(buffer)
	index, err := s.elementNameEnd(buffer, position+1)
	if err != nil || index < 0 {
		return -1, err
	}
	if index-position-1 > maxElementNameUnits {
		return -1, readError(CodeLimit, fmt.Sprintf("%s has an element name longer than %d characters", s.core.part, maxElementNameUnits))
	}
	qualified := buffer[position+1 : index]
	s.resetTag()
	for {
		for index < length && isXMLSpace(buffer[index]) {
			index++
		}
		if index >= length {
			return -1, nil
		}
		code := buffer[index]
		if code == '>' {
			if err := s.checkToken(index + 1 - position); err != nil {
				return -1, err
			}
			s.core.finish = s.core.origin + int64(index) + 1
			return index + 1, s.openElement(qualified, false)
		}
		if code == '/' {
			if index+1 >= length {
				return -1, nil
			}
			if buffer[index+1] != '>' {
				return -1, s.core.fail(fmt.Sprintf("the element %s has a bad end", latin1Text(qualified)))
			}
			if err := s.checkToken(index + 2 - position); err != nil {
				return -1, err
			}
			s.core.finish = s.core.origin + int64(index) + 2
			return index + 2, s.openElement(qualified, true)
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
		name := buffer[nameStart:index]
		for index < length && isXMLSpace(buffer[index]) {
			index++
		}
		if index >= length {
			return -1, nil
		}
		if buffer[index] != '=' {
			return -1, s.core.fail(fmt.Sprintf("the attribute %s has no value", latin1Text(name)))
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
			return -1, s.core.fail(fmt.Sprintf("the attribute %s has no quotes", latin1Text(name)))
		}
		closing := bytes.IndexByte(buffer[index+1:], quote)
		if closing < 0 {
			return -1, nil
		}
		closing += index + 1
		value, err := s.attributeText(buffer[index+1 : closing])
		if err != nil {
			return -1, err
		}
		if isNamespaceDeclaration(name) {
			err = s.declareNamespace(name, value)
		} else {
			err = s.addAttribute(qualified, name, value)
		}
		if err != nil {
			return -1, err
		}
		index = closing + 1
	}
}

func (s *namespaceScanner) attributeText(raw []byte) ([]byte, error) {
	if bytes.IndexByte(raw, '\n') < 0 && bytes.IndexByte(raw, '\r') < 0 && bytes.IndexByte(raw, '\t') < 0 {
		return s.core.decodeAttribute(raw)
	}
	arena := s.attributes.arena
	start := len(arena)
	for index := 0; index < len(raw); index++ {
		switch raw[index] {
		case '\r':
			if index+1 < len(raw) && raw[index+1] == '\n' {
				index++
			}
			arena = append(arena, ' ')
		case '\n', '\t':
			arena = append(arena, ' ')
		default:
			arena = append(arena, raw[index])
		}
	}
	s.attributes.arena = arena
	return s.core.decodeAttribute(arena[start:])
}

func (s *namespaceScanner) addAttribute(qualified, name, value []byte) error {
	if s.attributes.count >= maxXMLAttributes {
		return s.core.fail(fmt.Sprintf("the element %s has more than %d attributes", latin1Text(qualified), maxXMLAttributes))
	}
	colon := bytes.IndexByte(name, ':')
	if colon == 0 {
		return s.unbound()
	}
	var prefix []byte
	local := name
	if colon > 0 {
		prefix, local = name[:colon], name[colon+1:]
	}
	s.attributes.prefixes = append(s.attributes.prefixes, prefix)
	s.attributes.set(local, value, colon > 0)
	return nil
}

func (s *namespaceScanner) declareNamespace(name, address []byte) error {
	if err := s.core.checkAttributeTwice(name); err != nil {
		return err
	}
	if len(s.newPrefixes) >= maxXMLAttributes {
		return readError(CodeLimit, fmt.Sprintf("%s has an element with more than %d namespace declarations", s.core.part, maxXMLAttributes))
	}
	var prefix []byte
	if len(name) > len(namespaceDeclarationName) {
		prefix = name[len(namespaceDeclarationName)+1:]
		if len(prefix) == 0 {
			return s.core.fail("a namespace declaration is not valid")
		}
	}
	if !validDeclaration(string(prefix), string(address)) {
		return s.core.fail("a namespace declaration is not valid")
	}
	s.newPrefixes = append(s.newPrefixes, prefix)
	s.newSpaces = append(s.newSpaces, s.spaceOfAddress[string(address)])
	return nil
}

func (s *namespaceScanner) openElement(qualified []byte, empty bool) error {
	s.core.depth++
	if s.core.depth > maxXMLDepth {
		return s.core.tooDeep()
	}
	if len(s.scopePrefixes)+len(s.newPrefixes) > maxNamespaceBindings {
		return readError(CodeLimit, fmt.Sprintf("%s has more than %d namespace declarations in scope", s.core.part, maxNamespaceBindings))
	}
	for index, prefix := range s.newPrefixes {
		if err := s.bind(string(prefix), s.newSpaces[index], s.core.depth); err != nil {
			return err
		}
	}
	colon := bytes.IndexByte(qualified, ':')
	if colon == 0 {
		return s.unbound()
	}
	var prefix []byte
	name := qualified
	if colon > 0 {
		prefix, name = qualified[:colon], qualified[colon+1:]
	}
	space, err := s.spaceOf(prefix, colon > 0)
	if err != nil {
		return err
	}
	attributes := &s.attributes
	for index := 0; index < attributes.count; index++ {
		attributeSpace := noNamespace
		if attributes.prefixed[index] {
			if attributeSpace, err = s.spaceOf(attributes.prefixes[index], true); err != nil {
				return err
			}
		}
		attributes.spaces = append(attributes.spaces, attributeSpace)
	}
	s.elementSpace = space
	if !empty {
		level := len(s.openSpaces)
		if level == len(s.levelNames) {
			s.levelNames = append(s.levelNames, nil)
		}
		s.levelNames[level] = append(s.levelNames[level][:0], qualified...)
		s.openSpaces = append(s.openSpaces, space)
		return s.handler.open(name, attributes)
	}
	if err := s.handler.open(name, attributes); err != nil {
		return err
	}
	s.skipLevel = 0
	closing := s.core.depth
	s.core.depth--
	err = s.handler.close(name)
	s.dropScope(closing)
	return err
}

func (s *namespaceScanner) closeElement(buffer []byte, nameStart, end int) error {
	nameEnd := end
	for nameEnd > nameStart && isXMLSpace(buffer[nameEnd-1]) {
		nameEnd--
	}
	level := len(s.openSpaces) - 1
	qualified := s.levelNames[level]
	if !bytes.Equal(buffer[nameStart:nameEnd], qualified) {
		return s.core.fail("an end tag does not name the open element")
	}
	s.elementSpace = s.openSpaces[level]
	s.openSpaces = s.openSpaces[:level]
	s.core.finish = s.core.origin + int64(end) + 1
	closing := s.core.depth
	s.core.depth--
	err := s.handler.close(localXMLName(qualified))
	s.dropScope(closing)
	return err
}

func (s *namespaceScanner) spaceOf(prefix []byte, explicit bool) (uint8, error) {
	stack := s.bound[string(prefix)]
	if len(stack) > 0 {
		return stack[len(stack)-1], nil
	}
	if explicit && string(prefix) != "xml" {
		return noNamespace, s.unbound()
	}
	return noNamespace, nil
}

func (s *namespaceScanner) bind(prefix string, space uint8, depth int) error {
	s.prefixBytes += len(prefix)
	if s.prefixBytes > maxNamespaceUnits {
		return readError(CodeLimit, fmt.Sprintf("%s has more than %d characters of namespace declarations in scope", s.core.part, maxNamespaceUnits))
	}
	s.scopePrefixes = append(s.scopePrefixes, prefix)
	s.scopeSpaces = append(s.scopeSpaces, space)
	s.scopeDepths = append(s.scopeDepths, depth)
	s.bound[prefix] = append(s.bound[prefix], space)
	return nil
}

func (s *namespaceScanner) dropScope(depth int) {
	for len(s.scopeDepths) > 0 && s.scopeDepths[len(s.scopeDepths)-1] >= depth {
		last := len(s.scopeDepths) - 1
		prefix := s.scopePrefixes[last]
		s.scopePrefixes[last] = ""
		s.scopePrefixes = s.scopePrefixes[:last]
		s.scopeSpaces = s.scopeSpaces[:last]
		s.scopeDepths = s.scopeDepths[:last]
		s.prefixBytes -= len(prefix)
		stack := s.bound[prefix]
		if len(stack) == 1 {
			delete(s.bound, prefix)
		} else {
			s.bound[prefix] = stack[:len(stack)-1]
		}
	}
}
