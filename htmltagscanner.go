package xlsx

import (
	"bytes"
	"unicode/utf8"
)

type tableTagScanner struct {
	done      bool
	inComment bool
	carry     []byte
	joined    []byte
	name      []byte
}

func isJSRegexpSpace(character rune) bool {
	switch character {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return character >= 0x2000 && character <= 0x200a
}

func isTableTagName(name []byte) bool {
	switch string(name) {
	case "table", "thead", "tbody", "tfoot", "tr", "td", "th":
		return true
	}
	return false
}

func (s *tableTagScanner) feed(block []byte, final bool) (string, bool) {
	if s.done {
		return "", false
	}
	data := block
	if len(s.carry) > 0 {
		s.joined = append(append(s.joined[:0], s.carry...), block...)
		data = s.joined
		s.carry = s.carry[:0]
	}
	position := 0
	for position < len(data) {
		if s.inComment {
			end := bytes.Index(data[position:], []byte("-->"))
			if end < 0 {
				if !final {
					s.carry = append(s.carry[:0], data[max(position, len(data)-2):]...)
				}
				return "", false
			}
			position += end + 3
			s.inComment = false
			continue
		}
		lt := bytes.IndexByte(data[position:], '<')
		if lt < 0 {
			return "", false
		}
		start := position + lt
		rest := data[start:]
		if bytes.HasPrefix(rest, []byte("<!--")) {
			s.inComment = true
			position = start + 4
			continue
		}
		if !final && len(rest) < 4 && bytes.HasPrefix([]byte("<!--"), rest) {
			s.carry = append(s.carry[:0], rest...)
			return "", false
		}
		position = start + 1
		nameEnd := 1
		for nameEnd < len(rest) && isHTMLLetter(rest[nameEnd]) {
			nameEnd++
		}
		if nameEnd > 6 {
			continue
		}
		if nameEnd == len(rest) {
			if !final {
				s.carry = append(s.carry[:0], rest...)
				return "", false
			}
			continue
		}
		lowered := lowerASCIIInto(s.name[:0], rest[1:nameEnd])
		s.name = lowered
		if !isTableTagName(lowered) {
			continue
		}
		if !final && !utf8.FullRune(rest[nameEnd:]) {
			s.carry = append(s.carry[:0], rest...)
			return "", false
		}
		following, _ := utf8.DecodeRune(rest[nameEnd:])
		if following == '>' || isJSRegexpSpace(following) {
			s.done = true
			return string(lowered), true
		}
	}
	return "", false
}
