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
	xmlBlockBytes     = 65536
	maxEmptyXMLReads  = 100
	xmlDoctypeMessage = "a DOCTYPE or entity declaration is not allowed"
)

type xmlAttributes struct {
	names  [][]byte
	values [][]byte
	count  int
	arena  []byte
}

func (a *xmlAttributes) get(name string) ([]byte, bool) {
	for index := 0; index < a.count; index++ {
		if string(a.names[index]) == name {
			return a.values[index], true
		}
	}
	return nil, false
}

type xmlHandler interface {
	wantsText() bool
	open(name []byte, attributes *xmlAttributes) error
	text(text []byte) error
	close(name []byte) error
}

type xmlScanner struct {
	handler    xmlHandler
	part       string
	depth      int
	attributes xmlAttributes
	scratch    []byte
}

func newXMLScanner(handler xmlHandler, part string) *xmlScanner {
	return &xmlScanner{handler: handler, part: part}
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
	buffer := make([]byte, xmlBlockBytes)
	filled := 0
	checkedMark := false
	emptyReads := 0
	for {
		if filled == len(buffer) {
			larger := make([]byte, len(buffer)*2)
			copy(larger, buffer[:filled])
			buffer = larger
		}
		count, err := source.Read(buffer[filled:])
		filled += count
		atEnd := errors.Is(err, io.EOF)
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
		start := 0
		if !checkedMark {
			if filled < 3 && !atEnd {
				continue
			}
			checkedMark = true
			if filled >= 3 && buffer[0] == 0xef && buffer[1] == 0xbb && buffer[2] == 0xbf {
				start = 3
			}
		}
		position, processErr := s.process(buffer[:filled], start)
		if processErr != nil {
			return processErr
		}
		filled = copy(buffer, buffer[position:filled])
		if filled > maxXMLTokenBytes {
			return s.fail(fmt.Sprintf("a token is longer than %d bytes", maxXMLTokenBytes))
		}
		if atEnd {
			break
		}
	}
	if len(bytes.TrimSpace(buffer[:filled])) > 0 {
		return s.fail("the file ends inside a token")
	}
	if s.depth != 0 {
		return s.fail("the file ends before all elements close")
	}
	return nil
}

func (s *xmlScanner) process(buffer []byte, position int) (int, error) {
	length := len(buffer)
	handler := s.handler
	for position < length {
		if buffer[position] != '<' {
			next := bytes.IndexByte(buffer[position:], '<')
			if next < 0 {
				break
			}
			if handler.wantsText() {
				decoded, err := s.decode(buffer[position : position+next])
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
		nameEnd := end
		for nameEnd > position+2 && isXMLSpace(buffer[nameEnd-1]) {
			nameEnd--
		}
		s.depth--
		return end + 1, s.handler.close(localXMLName(buffer[position+2 : nameEnd]))
	case '?':
		end := bytes.Index(buffer[position+2:], []byte("?>"))
		if end < 0 {
			return -1, nil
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
		return position + 4 + end + 3, nil
	}
	if bytes.HasPrefix(rest, []byte("<![CDATA[")) {
		end := bytes.Index(rest[9:], []byte("]]>"))
		if end < 0 {
			return -1, nil
		}
		if s.handler.wantsText() {
			if err := s.handler.text(rest[9 : 9+end]); err != nil {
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
	name := localXMLName(buffer[position+1 : index])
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
			s.depth++
			return index + 1, s.handler.open(name, attributes)
		}
		if code == '/' {
			if index+1 >= length {
				return -1, nil
			}
			if buffer[index+1] != '>' {
				return -1, s.fail(fmt.Sprintf("the element %s has a bad end", name))
			}
			if err := s.handler.open(name, attributes); err != nil {
				return -1, err
			}
			return index + 2, s.handler.close(name)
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
		if !bytes.HasPrefix(attributeName, []byte("xmlns")) {
			if attributes.count >= maxXMLAttributes {
				return -1, s.fail(fmt.Sprintf("the element %s has more than %d attributes", name, maxXMLAttributes))
			}
			value, err := s.decodeAttribute(buffer[index+1 : closing])
			if err != nil {
				return -1, err
			}
			attributes.set(localXMLName(attributeName), value)
		}
		index = closing + 1
	}
}

func (a *xmlAttributes) set(name, value []byte) {
	if a.count == len(a.names) {
		a.names = append(a.names, nil)
		a.values = append(a.values, nil)
	}
	a.names[a.count] = name
	a.values[a.count] = value
	a.count++
}

func (s *xmlScanner) decodeAttribute(text []byte) ([]byte, error) {
	if bytes.IndexByte(text, '&') < 0 {
		return text, nil
	}
	start := len(s.attributes.arena)
	decoded, err := s.appendDecoded(s.attributes.arena, text)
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
			if !ok {
				return destination, s.fail(fmt.Sprintf("the reference &%s; is not allowed. Only 5 named references and numeric references work.", reference))
			}
			destination = utf8.AppendRune(destination, codePoint)
		}
		last = semicolon + 1
	}
	return append(destination, text[last:]...), nil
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
