package xlsx

import (
	"bytes"
)

const (
	csvMaxFieldChars  = 32767
	csvMaxFields      = 16384
	csvMaxRecordChars = 33554432
	csvKeepBytes      = 4 << 20
)

const (
	stateFieldStart = iota
	stateUnquoted
	stateQuoted
	stateQuoteInQuoted
)

type csvParser struct {
	delimiter    []byte
	delimiter0   byte
	skipEmpty    bool
	data         []byte
	position     int
	state        int
	record       []byte
	ends         []int32
	fieldUnits   int
	quotedField  bool
	recordUnits  int
	skipLineFeed bool
	recordNumber int
	ready        bool
}

func newCSVParser(delimiter string, skipEmpty bool) *csvParser {
	return &csvParser{
		delimiter:    []byte(delimiter),
		delimiter0:   delimiter[0],
		skipEmpty:    skipEmpty,
		recordNumber: 1,
	}
}

func (p *csvParser) feed(data []byte) {
	p.data = data
	p.position = 0
}

func (p *csvParser) fieldCount() int {
	return len(p.ends)
}

func (p *csvParser) field(index int) []byte {
	start := 0
	if index > 0 {
		start = int(p.ends[index-1])
	}
	return p.record[start:p.ends[index]]
}

func (p *csvParser) release() {
	if !p.ready {
		return
	}
	p.ready = false
	p.ends = p.ends[:0]
	if cap(p.record) > csvKeepBytes {
		p.record = nil
	} else {
		p.record = p.record[:0]
	}
}

func (p *csvParser) delimiterAt(data []byte, index int) bool {
	return len(p.delimiter) == 1 || bytes.HasPrefix(data[index:], p.delimiter)
}

func utf16Units(segment []byte) int {
	for index := range segment {
		if segment[index] >= 0x80 {
			units := index
			for _, character := range segment[index:] {
				if character&0xC0 != 0x80 {
					units++
					if character >= 0xF0 {
						units++
					}
				}
			}
			return units
		}
	}
	return len(segment)
}

func (p *csvParser) appendText(segment []byte) error {
	if len(segment) == 0 {
		return nil
	}
	units := utf16Units(segment)
	if p.fieldUnits+units > csvMaxFieldChars {
		return convertError(ConvertFieldTooLong, p.recordNumber,
			"Field %d of record %d has more than %d characters. Excel cannot hold this. Check for a quote that does not close.",
			len(p.ends)+1, p.recordNumber, csvMaxFieldChars)
	}
	p.fieldUnits += units
	p.record = append(p.record, segment...)
	return nil
}

func (p *csvParser) endField() error {
	if len(p.ends) >= csvMaxFields {
		return convertError(ConvertTooManyFields, p.recordNumber, "Record %d has more than %d fields. Excel cannot show more columns.", p.recordNumber, csvMaxFields)
	}
	p.recordUnits += p.fieldUnits
	if p.recordUnits > csvMaxRecordChars {
		return convertError(ConvertRecordTooBig, p.recordNumber, "Record %d has more than %d characters of text", p.recordNumber, csvMaxRecordChars)
	}
	p.ends = append(p.ends, int32(len(p.record)))
	p.fieldUnits = 0
	p.state = stateFieldStart
	p.quotedField = false
	return nil
}

func (p *csvParser) endRecord() (bool, error) {
	empty := len(p.ends) == 0 && p.fieldUnits == 0 && !p.quotedField && p.state == stateFieldStart
	produced := false
	if !empty || !p.skipEmpty {
		if err := p.endField(); err != nil {
			return false, err
		}
		produced = true
		p.ready = true
	}
	p.recordUnits = 0
	p.recordNumber++
	return produced, nil
}

func (p *csvParser) next() (bool, error) {
	p.release()
	data := p.data
	length := len(data)
	position := p.position
	for position < length {
		if p.skipLineFeed {
			p.skipLineFeed = false
			if data[position] == '\n' {
				position++
				continue
			}
		}
		switch p.state {
		case stateUnquoted:
			end := position
			for end < length {
				character := data[end]
				if character == '\r' || character == '\n' || (character == p.delimiter0 && p.delimiterAt(data, end)) {
					break
				}
				end++
			}
			if err := p.appendText(data[position:end]); err != nil {
				return false, err
			}
			position = end
			if end < length {
				character := data[end]
				if character == '\r' || character == '\n' {
					position++
					p.skipLineFeed = character == '\r'
					produced, err := p.endRecord()
					if err != nil {
						return false, err
					}
					if produced {
						p.position = position
						return true, nil
					}
				} else {
					position += len(p.delimiter)
					if err := p.endField(); err != nil {
						return false, err
					}
				}
			}
		case stateQuoted:
			end := bytes.IndexByte(data[position:], '"')
			if end < 0 {
				if err := p.appendText(data[position:]); err != nil {
					return false, err
				}
				position = length
			} else {
				if err := p.appendText(data[position : position+end]); err != nil {
					return false, err
				}
				position += end + 1
				p.state = stateQuoteInQuoted
			}
		default:
			character := data[position]
			switch {
			case character == '"':
				if p.state == stateQuoteInQuoted {
					if err := p.appendText(data[position : position+1]); err != nil {
						return false, err
					}
					p.state = stateQuoted
				} else {
					p.state = stateQuoted
					p.quotedField = true
				}
				position++
			case character == p.delimiter0 && p.delimiterAt(data, position):
				if err := p.endField(); err != nil {
					return false, err
				}
				position += len(p.delimiter)
			case character == '\r' || character == '\n':
				position++
				p.skipLineFeed = character == '\r'
				produced, err := p.endRecord()
				if err != nil {
					return false, err
				}
				if produced {
					p.position = position
					return true, nil
				}
			default:
				p.state = stateUnquoted
			}
		}
	}
	p.position = length
	return false, nil
}

func (p *csvParser) finish() (bool, error) {
	p.release()
	if p.state == stateQuoted {
		return false, convertError(ConvertBadCSV, p.recordNumber, "Record %d has a quote that does not close before the end of the input", p.recordNumber)
	}
	if p.state == stateFieldStart && len(p.ends) == 0 && !p.quotedField {
		return false, nil
	}
	p.state = stateFieldStart
	return p.endRecord()
}
