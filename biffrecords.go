package xlsx

import (
	"encoding/binary"
	"fmt"
	"math"
	"unicode/utf8"
)

const (
	biffMaxRecordBytes     = 8224
	biffMaxSubstreamDepth  = 16
	biffHeaderBytes        = 4
	biffStreamName         = "Workbook"
	unicodeSurrogateHigh   = 0xd800
	unicodeSurrogateLow    = 0xdc00
	unicodeSurrogateEnd    = 0xe000
	unicodeSurrogateOffset = 0x10000
)

const (
	recBOF       = 0x0809
	recEOF       = 0x000a
	recContinue  = 0x003c
	recFilepass  = 0x002f
	recDatemode  = 0x0022
	recBoundsht  = 0x0085
	recFormat    = 0x041e
	recXF        = 0x00e0
	recSST       = 0x00fc
	recRow       = 0x0208
	recDBCell    = 0x00d7
	recBlank     = 0x0201
	recMulBlank  = 0x00be
	recLabelSST  = 0x00fd
	recLabel     = 0x0204
	recRString   = 0x00d6
	recRK        = 0x027e
	recMulRK     = 0x00bd
	recNumber    = 0x0203
	recBoolErr   = 0x0205
	recFormula   = 0x0006
	recString    = 0x0207
	recSharedFml = 0x04bc
	recArray     = 0x0221
	recTable     = 0x0236
)

type biffHandler interface {
	record(id uint16, body []byte, streamOffset int64) error
	finished() bool
}

func shortRecord(id uint16, streamOffset int64) *ReadError {
	return badXLS(fmt.Sprintf("The record 0x%04X at byte %d of the Workbook stream is too short.", id, streamOffset))
}

type biffReader struct {
	handler     biffHandler
	offset      int64
	carry       [biffHeaderBytes + biffMaxRecordBytes]byte
	carryLength int
}

func newBiffReader(handler biffHandler, firstOffset int64) *biffReader {
	return &biffReader{handler: handler, offset: firstOffset}
}

func (r *biffReader) tooLong() *ReadError {
	return badXLS(fmt.Sprintf("The record at byte %d of the %s stream is longer than %d bytes.", r.offset, biffStreamName, biffMaxRecordBytes))
}

func (r *biffReader) write(chunk []byte) error {
	position := 0
	length := len(chunk)
	if r.carryLength > 0 {
		if r.carryLength < biffHeaderBytes {
			take := min(biffHeaderBytes-r.carryLength, length)
			copy(r.carry[r.carryLength:], chunk[:take])
			r.carryLength += take
			position = take
			if r.carryLength < biffHeaderBytes {
				return nil
			}
		}
		bodyLength := int(binary.LittleEndian.Uint16(r.carry[2:]))
		if bodyLength > biffMaxRecordBytes {
			return r.tooLong()
		}
		take := min(biffHeaderBytes+bodyLength-r.carryLength, length-position)
		copy(r.carry[r.carryLength:], chunk[position:position+take])
		r.carryLength += take
		position += take
		if r.carryLength < biffHeaderBytes+bodyLength {
			return nil
		}
		id := binary.LittleEndian.Uint16(r.carry[:])
		r.carryLength = 0
		if err := r.handler.record(id, r.carry[biffHeaderBytes:biffHeaderBytes+bodyLength], r.offset); err != nil {
			return err
		}
		r.offset += int64(biffHeaderBytes + bodyLength)
	}
	for !r.handler.finished() && position+biffHeaderBytes <= length {
		bodyLength := int(binary.LittleEndian.Uint16(chunk[position+2:]))
		if bodyLength > biffMaxRecordBytes {
			return r.tooLong()
		}
		end := position + biffHeaderBytes + bodyLength
		if end > length {
			break
		}
		if err := r.handler.record(binary.LittleEndian.Uint16(chunk[position:]), chunk[position+biffHeaderBytes:end], r.offset); err != nil {
			return err
		}
		r.offset += int64(biffHeaderBytes + bodyLength)
		position = end
	}
	if !r.handler.finished() && position < length {
		copy(r.carry[:], chunk[position:])
		r.carryLength = length - position
	}
	return nil
}

func (r *biffReader) end() error {
	if r.carryLength > 0 && !r.handler.finished() {
		return badXLS(fmt.Sprintf("The %s stream ends inside a record at byte %d.", biffStreamName, r.offset))
	}
	return nil
}

func decodeRK(rk uint32) float64 {
	var value float64
	if rk&2 != 0 {
		value = float64(int32(rk) >> 2)
	} else {
		value = math.Float64frombits(uint64(rk&0xfffffffc) << 32)
	}
	if rk&1 != 0 {
		return value / 100
	}
	return value
}

func errorText(code byte) string {
	switch code {
	case 0x00:
		return "#NULL!"
	case 0x07:
		return "#DIV/0!"
	case 0x0f:
		return "#VALUE!"
	case 0x17:
		return "#REF!"
	case 0x1d:
		return "#NAME?"
	case 0x24:
		return "#NUM!"
	case 0x2b:
		return "#GETTING_DATA"
	}
	return "#N/A"
}

func appendLatin1(destination, data []byte) []byte {
	for _, character := range data {
		if character < utf8.RuneSelf {
			destination = append(destination, character)
		} else {
			destination = append(destination, 0xc0|character>>6, 0x80|character&0x3f)
		}
	}
	return destination
}

func appendUTF16(destination, data []byte, pending uint16) ([]byte, uint16) {
	for position := 0; position+1 < len(data); position += 2 {
		unit := binary.LittleEndian.Uint16(data[position:])
		if pending != 0 {
			if unit >= unicodeSurrogateLow && unit < unicodeSurrogateEnd {
				destination = utf8.AppendRune(destination, rune(pending-unicodeSurrogateHigh)<<10+rune(unit-unicodeSurrogateLow)+unicodeSurrogateOffset)
				pending = 0
				continue
			}
			destination = utf8.AppendRune(destination, utf8.RuneError)
			pending = 0
		}
		switch {
		case unit >= unicodeSurrogateHigh && unit < unicodeSurrogateLow:
			pending = unit
		case unit >= unicodeSurrogateLow && unit < unicodeSurrogateEnd:
			destination = utf8.AppendRune(destination, utf8.RuneError)
		default:
			destination = utf8.AppendRune(destination, rune(unit))
		}
	}
	return destination, pending
}

func appendCharacters(destination, data []byte, high bool) []byte {
	if !high {
		return appendLatin1(destination, data)
	}
	destination, pending := appendUTF16(destination, data, 0)
	if pending != 0 {
		destination = utf8.AppendRune(destination, utf8.RuneError)
	}
	return destination
}

func appendUnicodeString(destination, data []byte, id uint16, streamOffset int64) ([]byte, error) {
	if len(data) < 3 {
		return destination, shortRecord(id, streamOffset)
	}
	count := int(binary.LittleEndian.Uint16(data))
	flags := data[2]
	position := 3
	if flags&0x08 != 0 {
		position += 2
	}
	if flags&0x04 != 0 {
		position += 4
	}
	high := flags&1 != 0
	byteCount := count
	if high {
		byteCount = count * 2
	}
	if position+byteCount > len(data) {
		return destination, shortRecord(id, streamOffset)
	}
	return appendCharacters(destination, data[position:position+byteCount], high), nil
}

const (
	stringStateHeader = iota
	stringStateChars
	stringStateSkip
)

type unicodeStringAssembler struct {
	onString         func(text []byte) error
	truncatedMessage string
	state            int
	scratch          [9]byte
	scratchLength    int
	headerLength     int
	remaining        int
	high             bool
	skipBytes        int64
	text             []byte
	pending          uint16
}

func newUnicodeStringAssembler(onString func(text []byte) error, truncatedMessage string) *unicodeStringAssembler {
	return &unicodeStringAssembler{onString: onString, truncatedMessage: truncatedMessage, headerLength: 3}
}

func (a *unicodeStringAssembler) begin(data []byte) error {
	a.state = stringStateHeader
	a.scratchLength = 0
	a.headerLength = 3
	a.text = a.text[:0]
	a.pending = 0
	return a.feed(data)
}

func (a *unicodeStringAssembler) continueWith(data []byte) error {
	if a.state == stringStateChars && a.remaining > 0 && len(data) > 0 {
		a.high = data[0]&1 != 0
		data = data[1:]
	}
	return a.feed(data)
}

func (a *unicodeStringAssembler) end() error {
	if a.state == stringStateHeader && a.scratchLength == 0 {
		return nil
	}
	return badXLS(a.truncatedMessage)
}

func (a *unicodeStringAssembler) feed(data []byte) error {
	position := 0
	end := len(data)
	for {
		switch a.state {
		case stringStateHeader:
			for position < end && a.scratchLength < a.headerLength {
				a.scratch[a.scratchLength] = data[position]
				a.scratchLength++
				position++
				if a.scratchLength == 3 {
					flags := a.scratch[2]
					a.headerLength = 3
					if flags&0x08 != 0 {
						a.headerLength += 2
					}
					if flags&0x04 != 0 {
						a.headerLength += 4
					}
				}
			}
			if a.scratchLength < a.headerLength {
				return nil
			}
			a.startString()
		case stringStateChars:
			if a.remaining == 0 {
				if err := a.finishChars(); err != nil {
					return err
				}
				continue
			}
			if position >= end {
				return nil
			}
			unit := 1
			if a.high {
				unit = 2
			}
			count := min(a.remaining, (end-position)/unit)
			if count == 0 {
				return badXLS(a.truncatedMessage)
			}
			piece := data[position : position+count*unit]
			if a.high {
				a.text, a.pending = appendUTF16(a.text, piece, a.pending)
			} else {
				a.flushPending()
				a.text = appendLatin1(a.text, piece)
			}
			position += count * unit
			a.remaining -= count
		default:
			if position >= end {
				return nil
			}
			skip := min(a.skipBytes, int64(end-position))
			a.skipBytes -= skip
			position += int(skip)
			if a.skipBytes > 0 {
				return nil
			}
			if err := a.emit(); err != nil {
				return err
			}
		}
	}
}

func (a *unicodeStringAssembler) flushPending() {
	if a.pending != 0 {
		a.text = utf8.AppendRune(a.text, utf8.RuneError)
		a.pending = 0
	}
}

func (a *unicodeStringAssembler) startString() {
	flags := a.scratch[2]
	offset := 3
	runs := 0
	extra := int64(0)
	if flags&0x08 != 0 {
		runs = int(a.scratch[offset]) | int(a.scratch[offset+1])<<8
		offset += 2
	}
	if flags&0x04 != 0 {
		extra = int64(binary.LittleEndian.Uint32(a.scratch[offset:]))
	}
	a.remaining = int(a.scratch[0]) | int(a.scratch[1])<<8
	a.high = flags&1 != 0
	a.skipBytes = int64(runs)*4 + extra
	a.text = a.text[:0]
	a.pending = 0
	a.state = stringStateChars
}

func (a *unicodeStringAssembler) finishChars() error {
	if a.skipBytes > 0 {
		a.state = stringStateSkip
		return nil
	}
	return a.emit()
}

func (a *unicodeStringAssembler) emit() error {
	a.flushPending()
	a.state = stringStateHeader
	a.scratchLength = 0
	a.headerLength = 3
	return a.onString(a.text)
}
