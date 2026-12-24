package xlsx

import (
	"bytes"
	"fmt"
	"regexp"
	"unicode/utf8"
)

const (
	unboundPrefixText        = " has an element or attribute with a prefix that is not bound"
	maxNamespaceBindings     = 1024
	maxNamespaceUnits        = 1048576
	maxElementNameUnits      = 1024
	linearAttributeNames     = 8
	invalidNameMessage       = "an element or attribute name is not valid"
	invalidReferenceMessage  = "a reference is not valid"
	invalidTargetMessage     = "a processing instruction has a name that is not valid"
	spreadsheetMainNamespace = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	xmlNamespace             = "http://www.w3.org/XML/1998/namespace"
	xmlnsNamespace           = "http://www.w3.org/2000/xmlns/"
)

var xmlDeclarationPattern = regexp.MustCompile(`^[ \t\r\n]+version[ \t\r\n]*=[ \t\r\n]*(?:"1\.[0-9]+"|'1\.[0-9]+')(?:[ \t\r\n]+encoding[ \t\r\n]*=[ \t\r\n]*(?:"([A-Za-z][A-Za-z0-9._-]*)"|'([A-Za-z][A-Za-z0-9._-]*)'))?(?:[ \t\r\n]+standalone[ \t\r\n]*=[ \t\r\n]*(?:"(?:yes|no)"|'(?:yes|no)'))?[ \t\r\n]*$`)

type xmlScannerAttacher interface {
	attach(scanner *xmlScanner)
}

type namespaceBinding struct {
	depth  int
	prefix string
	uri    string
	isMain bool
}

func (b namespaceBinding) units() int {
	return utf16Length(b.prefix) + utf16Length(b.uri)
}

type strictXMLState struct {
	nameArena    []byte
	nameEnds     []int
	rootSeen     bool
	bindings     []namespaceBinding
	bindingUnits int
	declared     []namespaceBinding
	bound        map[string][]namespaceBinding
	mainPrefixes map[string]uint64
	mainStamp    uint64
	seenNames    [][]byte
	seenSet      map[string]struct{}
	seenSetUsed  bool
	tag          []byte
	attrNames    [][]byte
	expandedSet  map[string]struct{}
	decodeBuffer []byte
}

func newStrictXMLScanner(handler xmlHandler, part string) *xmlScanner {
	scanner := &xmlScanner{handler: handler, part: part, strict: true}
	if attacher, ok := handler.(xmlScannerAttacher); ok {
		attacher.attach(scanner)
	}
	return scanner
}

func isNameStartRune(code rune) bool {
	if code < 128 {
		return code >= 'a' && code <= 'z' || code >= 'A' && code <= 'Z' || code == '_'
	}
	return code >= 0xc0 && code <= 0xd6 || code >= 0xd8 && code <= 0xf6 || code >= 0xf8 && code <= 0x2ff ||
		code >= 0x370 && code <= 0x37d || code >= 0x37f && code <= 0x1fff || code == 0x200c || code == 0x200d ||
		code >= 0x2070 && code <= 0x218f || code >= 0x2c00 && code <= 0x2fef || code >= 0x3001 && code <= 0xd7ff ||
		code >= 0xf900 && code <= 0xfdcf || code >= 0xfdf0 && code <= 0xfffd || code >= 0x10000 && code <= 0xeffff
}

func isNameCharRune(code rune) bool {
	if code < 128 {
		return isNameStartRune(code) || code >= '0' && code <= '9' || code == '-' || code == '.'
	}
	return isNameStartRune(code) || code == 0xb7 || code >= 0x300 && code <= 0x36f || code == 0x203f || code == 0x2040
}

func isXMLChar(code rune) bool {
	if code >= 0x20 {
		return code <= 0xd7ff || code >= 0xe000 && code <= 0xfffd || code >= 0x10000 && code <= 0x10ffff
	}
	return code == 9 || code == 10 || code == 13
}

func nextRune(text []byte) (rune, int) {
	if text[0] < utf8.RuneSelf {
		return rune(text[0]), 1
	}
	return utf8.DecodeRune(text)
}

func isXMLName(name []byte) bool {
	if len(name) == 0 {
		return false
	}
	colons := 0
	for index := 0; index < len(name); {
		code, size := nextRune(name[index:])
		if code == ':' {
			colons++
			if index == 0 || colons > 1 || index+1 == len(name) {
				return false
			}
			next, _ := nextRune(name[index+1:])
			if !isNameStartRune(next) {
				return false
			}
			index++
			continue
		}
		if index == 0 && !isNameStartRune(code) || !isNameCharRune(code) {
			return false
		}
		index += size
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
	if utf16UnitsOfBytes(qualified) > maxElementNameUnits {
		return readError(CodeLimit, fmt.Sprintf("%s has an element name longer than %d characters", s.part, maxElementNameUnits))
	}
	s.declared = s.declared[:0]
	s.seenNames = s.seenNames[:0]
	s.attrNames = s.attrNames[:0]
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
	decoded, err := s.appendDecoded(s.decodeBuffer[:0], s.rawText(value))
	s.decodeBuffer = decoded
	if err != nil {
		return err
	}
	prefix := ""
	if len(attributeName) > 5 {
		prefix = string(attributeName[6:])
	}
	uri := string(decoded)
	if !validDeclaration(prefix, uri) {
		return s.fail("a namespace declaration is not valid")
	}
	s.declared = append(s.declared, namespaceBinding{prefix: prefix, uri: uri, isMain: uri == spreadsheetMainNamespace})
	return nil
}

func validDeclaration(prefix, uri string) bool {
	if prefix == "xml" {
		return uri == xmlNamespace
	}
	return prefix != "xmlns" && uri != xmlNamespace && uri != xmlnsNamespace && (uri != "" || prefix == "")
}

func (s *xmlScanner) checkUntil(text []byte, marker, problem string) error {
	at := bytes.Index(text, []byte(marker))
	checked := text
	if at >= 0 {
		checked = text[:at]
	}
	if bytes.IndexByte(checked, '&') >= 0 {
		decoded, err := s.appendDecoded(s.scratch[:0], s.rawText(checked))
		s.scratch = decoded
		if err != nil {
			return err
		}
	}
	if at >= 0 {
		return s.fail(problem)
	}
	return nil
}

func (s *xmlScanner) checkInstruction(buffer []byte, position, end int) error {
	index := position + 2
	for index < end {
		code, size := nextRune(buffer[index:end])
		if code == ':' || !isNameCharRune(code) {
			break
		}
		index += size
	}
	target := buffer[position+2 : index]
	if len(target) == 0 {
		return s.fail(invalidTargetMessage)
	}
	if first, _ := nextRune(target); !isNameStartRune(first) || index < end && !isXMLSpace(buffer[index]) {
		return s.fail(invalidTargetMessage)
	}
	if len(target) != 3 || target[0]|0x20 != 'x' || target[1]|0x20 != 'm' || target[2]|0x20 != 'l' {
		return nil
	}
	if string(target) != "xml" {
		return s.fail(invalidTargetMessage)
	}
	if s.start != s.documentStart {
		return s.fail("the XML declaration is not at the start of the part")
	}
	match := xmlDeclarationPattern.FindSubmatch(buffer[index:end])
	if match == nil {
		return s.fail("the XML declaration is not valid")
	}
	encoding := match[1]
	if encoding == nil {
		encoding = match[2]
	}
	if encoding != nil && !bytes.EqualFold(encoding, []byte("utf-8")) {
		return s.fail("the XML declaration names an encoding that is not UTF-8")
	}
	return nil
}

func (s *xmlScanner) uriOf(prefix []byte) string {
	if string(prefix) == "xml" {
		return xmlNamespace
	}
	stack := s.bound[string(prefix)]
	return stack[len(stack)-1].uri
}

func (s *xmlScanner) checkExpandedNames() error {
	names := s.attrNames
	if len(names) < 2 {
		return nil
	}
	if len(names) <= linearAttributeNames {
		for index := 1; index < len(names); index++ {
			colon := bytes.IndexByte(names[index], ':')
			uri := s.uriOf(names[index][:colon])
			for before := 0; before < index; before++ {
				other := bytes.IndexByte(names[before], ':')
				if bytes.Equal(names[index][colon+1:], names[before][other+1:]) && uri == s.uriOf(names[before][:other]) {
					return s.fail("an element has the same attribute twice")
				}
			}
		}
		return nil
	}
	if s.expandedSet == nil {
		s.expandedSet = map[string]struct{}{}
	}
	clear(s.expandedSet)
	for _, name := range names {
		colon := bytes.IndexByte(name, ':')
		key := s.uriOf(name[:colon]) + "\x00" + string(name[colon+1:])
		if _, twice := s.expandedSet[key]; twice {
			return s.fail("an element has the same attribute twice")
		}
		s.expandedSet[key] = struct{}{}
	}
	return nil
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
		if s.bindingUnits > maxNamespaceUnits {
			return readError(CodeLimit, fmt.Sprintf("%s has more than %d characters of namespace declarations in scope", s.part, maxNamespaceUnits))
		}
	}
	s.declared = declared[:0]
	return nil
}

func (s *xmlScanner) pushBinding(binding namespaceBinding) {
	s.bindings = append(s.bindings, binding)
	s.bindingUnits += binding.units()
	if s.bound == nil {
		s.bound = map[string][]namespaceBinding{}
		s.mainPrefixes = map[string]uint64{}
	}
	s.bound[binding.prefix] = append(s.bound[binding.prefix], binding)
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
		s.bindingUnits -= s.bindings[len(s.bindings)-1].units()
		s.bindings = s.bindings[:len(s.bindings)-1]
		stack := s.bound[prefix]
		stack = stack[:len(stack)-1]
		if len(stack) == 0 {
			delete(s.bound, prefix)
			delete(s.mainPrefixes, prefix)
			continue
		}
		s.bound[prefix] = stack
		s.setMainPrefix(prefix, stack[len(stack)-1].isMain)
	}
}

func (s *xmlScanner) isMainBound(prefix string) bool {
	stack := s.bound[prefix]
	return len(stack) > 0 && stack[len(stack)-1].isMain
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
	for _, name := range s.attrNames {
		if !s.prefixBound(name[:bytes.IndexByte(name, ':')]) {
			return readError(CodeBadXML, s.part+unboundPrefixText)
		}
	}
	return nil
}
