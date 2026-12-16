package xlsx

const (
	jsonMaxRecordBytes  = 16 * 1048576
	jsonMaxDepth        = 64
	jsonMaxRecordValues = 1048576
	jsonKeepBytes       = 1 << 20
	jsonKeepFields      = 1 << 16
)

const (
	phaseBeforeFormat = iota
	phaseBeforeElement
	phaseInElement
	phaseAfterElement
	phaseAfterArray
)

type jsonFormat int

const (
	jsonFormatUnknown jsonFormat = iota
	jsonFormatArray
	jsonFormatLines
)

var utf8ByteOrderMark = [3]byte{0xef, 0xbb, 0xbf}

func isJSONSpace(character byte) bool {
	return character == ' ' || character == '\t' || character == '\n' || character == '\r'
}

type jsonScanner struct {
	maxRecordBytes int
	chunk          []byte
	position       int
	phase          int
	format         jsonFormat
	bomMatched     int
	bomDone        bool
	afterComma     bool
	element        []byte
	depth          int
	values         int
	inString       bool
	escaped        bool
	recordNumber   int
}

func newJSONScanner(format jsonFormat, maxRecordBytes int) *jsonScanner {
	return &jsonScanner{format: format, maxRecordBytes: maxRecordBytes}
}

func (s *jsonScanner) feed(chunk []byte) {
	s.chunk = chunk
	s.position = 0
}

func (s *jsonScanner) next() ([]byte, bool, error) {
	chunk := s.chunk
	length := len(chunk)
	position := s.position
	for position < length {
		character := chunk[position]
		if !s.bomDone {
			switch {
			case s.bomMatched == 0 && character != utf8ByteOrderMark[0]:
				s.bomDone = true
			case character == utf8ByteOrderMark[s.bomMatched]:
				s.bomMatched++
				position++
				if s.bomMatched == len(utf8ByteOrderMark) {
					s.bomDone = true
				}
				continue
			default:
				return nil, false, convertError(ConvertBadJSON, 0, "The input starts with bytes that are not a UTF-8 byte order mark. JSON input must be UTF-8.")
			}
		}
		if s.phase == phaseInElement {
			end, found, err := s.scanElement(position)
			if err != nil {
				return nil, false, err
			}
			if !found {
				position = length
				break
			}
			s.position = end.next
			if s.format == jsonFormatArray {
				s.phase = phaseAfterElement
			} else {
				s.phase = phaseBeforeElement
			}
			return end.bytes, true, nil
		}
		if isJSONSpace(character) {
			position++
			continue
		}
		switch s.phase {
		case phaseBeforeFormat:
			if s.format == jsonFormatUnknown {
				if character == '[' {
					s.format = jsonFormatArray
				} else {
					s.format = jsonFormatLines
				}
			}
			if s.format == jsonFormatArray {
				if character != '[' {
					return nil, false, convertError(ConvertBadJSON, 0, "The JSON array must start with [")
				}
				position++
			}
			s.phase = phaseBeforeElement
		case phaseBeforeElement:
			if character == ']' && s.format == jsonFormatArray && !s.afterComma {
				s.phase = phaseAfterArray
				position++
			} else {
				if character != '{' {
					return nil, false, convertError(ConvertBadJSON, s.recordNumber+1, "Record %d does not start with {. Each record must be a JSON object.", s.recordNumber+1)
				}
				s.afterComma = false
				s.recordNumber++
				s.phase = phaseInElement
				s.depth = 0
				s.values = 0
				s.inString = false
				s.escaped = false
				s.element = s.element[:0]
			}
		case phaseAfterElement:
			switch character {
			case ',':
				s.afterComma = true
				s.phase = phaseBeforeElement
			case ']':
				s.phase = phaseAfterArray
			default:
				return nil, false, convertError(ConvertBadJSON, s.recordNumber, "Expected , or ] after record %d", s.recordNumber)
			}
			position++
		default:
			return nil, false, convertError(ConvertBadJSON, 0, "The JSON input has data after the end of the array")
		}
	}
	s.position = length
	return nil, false, nil
}

func (s *jsonScanner) finish() error {
	if s.phase == phaseInElement {
		return convertError(ConvertBadJSON, s.recordNumber, "The input ends inside record %d", s.recordNumber)
	}
	if s.format == jsonFormatArray && s.phase != phaseAfterArray {
		if s.phase == phaseBeforeFormat {
			return convertError(ConvertBadJSON, 0, "The JSON array must start with [")
		}
		return convertError(ConvertBadJSON, 0, "The JSON array does not end with ]")
	}
	return nil
}

type scannedElement struct {
	bytes []byte
	next  int
}

func (s *jsonScanner) scanElement(start int) (scannedElement, bool, error) {
	chunk := s.chunk
	length := len(chunk)
	depth, values, inString, escaped := s.depth, s.values, s.inString, s.escaped
	end := -1
	for index := start; index < length; index++ {
		character := chunk[index]
		if inString {
			switch {
			case escaped:
				escaped = false
			case character == '\\':
				escaped = true
			case character == '"':
				inString = false
			}
			continue
		}
		switch character {
		case '"':
			inString = true
		case ',':
			values++
		case '{', '[':
			values++
			depth++
			if depth > jsonMaxDepth {
				return scannedElement{}, false, convertError(ConvertTooDeep, s.recordNumber, "Record %d has more than %d levels of nesting", s.recordNumber, jsonMaxDepth)
			}
		case '}', ']':
			depth--
			if depth == 0 {
				end = index + 1
			}
		}
		if end >= 0 {
			break
		}
	}
	to := length
	if end >= 0 {
		to = end
	}
	size := len(s.element) + (to - start)
	if size > s.maxRecordBytes {
		return scannedElement{}, false, convertError(ConvertRecordTooBig, s.recordNumber, "Record %d has more than %d bytes. Set the MaxRecordBytes option to a higher value.", s.recordNumber, s.maxRecordBytes)
	}
	if values > jsonMaxRecordValues {
		return scannedElement{}, false, convertError(ConvertRecordTooBig, s.recordNumber, "Record %d has more than %d values (objects, arrays and items). The limit is fixed.", s.recordNumber, jsonMaxRecordValues)
	}
	if end < 0 {
		s.element = append(s.element, chunk[start:to]...)
		s.depth, s.values, s.inString, s.escaped = depth, values, inString, escaped
		return scannedElement{}, false, nil
	}
	if len(s.element) == 0 {
		return scannedElement{bytes: chunk[start:to], next: end}, true, nil
	}
	s.element = append(s.element, chunk[start:to]...)
	bytes := s.element
	if cap(s.element) > jsonKeepBytes {
		s.element = nil
	} else {
		s.element = s.element[:0]
	}
	return scannedElement{bytes: bytes, next: end}, true, nil
}
