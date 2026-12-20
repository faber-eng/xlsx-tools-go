package xlsx

import (
	"bytes"
	"fmt"
)

const (
	unboundPrefixText        = " has an element or attribute with a prefix that is not bound"
	maxNamespaceBindings     = 1024
	linearAttributeNames     = 8
	invalidNameMessage       = "an element or attribute name is not valid"
	spreadsheetMainNamespace = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
)

type xmlScannerAttacher interface {
	attach(scanner *xmlScanner)
}

type namespaceBinding struct {
	depth  int
	prefix string
	isMain bool
}

type strictXMLState struct {
	nameArena    []byte
	nameEnds     []int
	rootSeen     bool
	bindings     []namespaceBinding
	declared     []namespaceBinding
	bound        map[string][]bool
	mainPrefixes map[string]uint64
	mainStamp    uint64
	seenNames    [][]byte
	seenSet      map[string]struct{}
	seenSetUsed  bool
	tag          []byte
	attrPrefixes [][]byte
	decodeBuffer []byte
}

func newStrictXMLScanner(handler xmlHandler, part string) *xmlScanner {
	scanner := &xmlScanner{handler: handler, part: part, strict: true}
	if attacher, ok := handler.(xmlScannerAttacher); ok {
		attacher.attach(scanner)
	}
	return scanner
}

func isNameStart(code byte) bool {
	return code >= 'a' && code <= 'z' || code >= 'A' && code <= 'Z' || code == '_' || code >= 128
}

func isNameChar(code byte) bool {
	return isNameStart(code) || code >= '0' && code <= '9' || code == '-' || code == '.'
}

func isXMLName(name []byte) bool {
	if len(name) == 0 || !isNameStart(name[0]) {
		return false
	}
	colons := 0
	for index := 1; index < len(name); index++ {
		code := name[index]
		if code == ':' {
			colons++
			if colons > 1 || index+1 == len(name) || !isNameStart(name[index+1]) {
				return false
			}
			continue
		}
		if !isNameChar(code) {
			return false
		}
	}
	return true
}

func isNamespaceDeclaration(name []byte) bool {
	return bytes.HasPrefix(name, []byte("xmlns")) && (len(name) == 5 || name[5] == ':')
}

func (s *xmlScanner) beginStrictTag(qualified []byte) error {
	if !isXMLName(qualified) {
		return s.fail(invalidNameMessage)
	}
	if s.depth == 0 && s.rootSeen {
		return s.fail("the part has more than one root element")
	}
	s.declared = s.declared[:0]
	s.seenNames = s.seenNames[:0]
	s.attrPrefixes = s.attrPrefixes[:0]
	if s.seenSetUsed {
		clear(s.seenSet)
		s.seenSetUsed = false
	}
	s.tag = qualified
	return nil
}

func (s *xmlScanner) checkOutsideRoot(text []byte) error {
	for _, code := range text {
		if !isXMLSpace(code) {
			return s.fail("text is outside the root element")
		}
	}
	return nil
}

func (s *xmlScanner) pushName(qualified []byte) {
	s.nameArena = append(s.nameArena, qualified...)
	s.nameEnds = append(s.nameEnds, len(s.nameArena))
}

func (s *xmlScanner) checkEndTag(name []byte) error {
	last := len(s.nameEnds) - 1
	start := 0
	if last > 0 {
		start = s.nameEnds[last-1]
	}
	expected := s.nameArena[start:s.nameEnds[last]]
	s.tag = expected
	if len(name) > 0 && !isXMLName(name) {
		return s.fail(invalidNameMessage)
	}
	if !bytes.Equal(expected, name) {
		return s.fail("an end tag does not name the open element")
	}
	s.nameArena = s.nameArena[:start]
	s.nameEnds = s.nameEnds[:last]
	return nil
}

func (s *xmlScanner) checkAttributeTwice(name []byte) error {
	if len(s.seenNames) < linearAttributeNames {
		for _, other := range s.seenNames {
			if bytes.Equal(other, name) {
				return s.fail("an element has the same attribute twice")
			}
		}
		s.seenNames = append(s.seenNames, name)
		return nil
	}
	if s.seenSet == nil {
		s.seenSet = map[string]struct{}{}
	}
	if !s.seenSetUsed {
		for _, other := range s.seenNames {
			s.seenSet[string(other)] = struct{}{}
		}
		s.seenSetUsed = true
	}
	if _, twice := s.seenSet[string(name)]; twice {
		return s.fail("an element has the same attribute twice")
	}
	s.seenSet[string(name)] = struct{}{}
	return nil
}

func (s *xmlScanner) declare(attributeName, value []byte) error {
	if len(s.declared) >= maxNamespaceBindings {
		return readError(CodeLimit, fmt.Sprintf("%s has an element with more than %d namespace declarations", s.part, maxNamespaceBindings))
	}
	isMain, err := s.isMainNamespace(value)
	if err != nil {
		return err
	}
	prefix := ""
	if len(attributeName) > 5 {
		prefix = string(attributeName[6:])
	}
	s.declared = append(s.declared, namespaceBinding{prefix: prefix, isMain: isMain})
	return nil
}

func (s *xmlScanner) isMainNamespace(raw []byte) (bool, error) {
	if string(raw) == spreadsheetMainNamespace {
		return true, nil
	}
	if bytes.IndexByte(raw, '&') < 0 || len(raw) > 8*len(spreadsheetMainNamespace) {
		return false, nil
	}
	decoded, err := s.appendDecoded(s.decodeBuffer[:0], s.rawText(raw))
	s.decodeBuffer = decoded
	if err != nil {
		return false, err
	}
	return string(decoded) == spreadsheetMainNamespace, nil
}

func (s *xmlScanner) commitBindings(depth int) error {
	declared := s.declared
	if len(declared) == 0 {
		return nil
	}
	if len(s.bindings)+len(declared) > maxNamespaceBindings {
		return readError(CodeLimit, fmt.Sprintf("%s has more than %d namespace declarations in scope", s.part, maxNamespaceBindings))
	}
	for index := range declared {
		declared[index].depth = depth
		s.pushBinding(declared[index])
	}
	s.declared = declared[:0]
	return nil
}

func (s *xmlScanner) pushBinding(binding namespaceBinding) {
	s.bindings = append(s.bindings, binding)
	if s.bound == nil {
		s.bound = map[string][]bool{}
		s.mainPrefixes = map[string]uint64{}
	}
	s.bound[binding.prefix] = append(s.bound[binding.prefix], binding.isMain)
	s.setMainPrefix(binding.prefix, binding.isMain)
}

func (s *xmlScanner) setMainPrefix(prefix string, isMain bool) {
	if !isMain {
		delete(s.mainPrefixes, prefix)
		return
	}
	if _, present := s.mainPrefixes[prefix]; !present {
		s.mainStamp++
		s.mainPrefixes[prefix] = s.mainStamp
	}
}

func (s *xmlScanner) dropBindings(depth int) {
	for len(s.bindings) > 0 && s.bindings[len(s.bindings)-1].depth >= depth {
		prefix := s.bindings[len(s.bindings)-1].prefix
		s.bindings = s.bindings[:len(s.bindings)-1]
		stack := s.bound[prefix]
		stack = stack[:len(stack)-1]
		if len(stack) == 0 {
			delete(s.bound, prefix)
			delete(s.mainPrefixes, prefix)
			continue
		}
		s.bound[prefix] = stack
		s.setMainPrefix(prefix, stack[len(stack)-1])
	}
}

func (s *xmlScanner) isMainBound(prefix string) bool {
	stack := s.bound[prefix]
	return len(stack) > 0 && stack[len(stack)-1]
}

func (s *xmlScanner) tagName() []byte {
	return s.tag
}

func (s *xmlScanner) mainPrefix(qualified []byte) (string, error) {
	if !s.strict || s.isMainBound("") {
		return "", nil
	}
	colon := bytes.IndexByte(qualified, ':')
	if colon < 0 {
		return "", nil
	}
	if prefix := string(qualified[:colon]); s.isMainBound(prefix) {
		return prefix, nil
	}
	first, found := "", false
	var order uint64
	for prefix, stamp := range s.mainPrefixes {
		if !found || stamp < order {
			first, order, found = prefix, stamp, true
		}
	}
	if found {
		return first, nil
	}
	return "", readError(CodeBadXML, s.part+" has an element with a prefix that is not bound to the main namespace")
}

func (s *xmlScanner) prefixBound(prefix []byte) bool {
	return string(prefix) == "xml" || len(s.bound[string(prefix)]) > 0
}

func (s *xmlScanner) checkPrefixesBound(qualified []byte) error {
	if colon := bytes.IndexByte(qualified, ':'); colon > 0 && !s.prefixBound(qualified[:colon]) {
		return readError(CodeBadXML, s.part+unboundPrefixText)
	}
	for _, prefix := range s.attrPrefixes {
		if !s.prefixBound(prefix) {
			return readError(CodeBadXML, s.part+unboundPrefixText)
		}
	}
	return nil
}
