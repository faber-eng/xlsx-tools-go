package xlsx

import (
	"errors"
	"slices"
)

const (
	replacementCodePoint  = 0xfffd
	maxOutputBytesPerByte = 3
	maxFinishOutputBytes  = 3
	gb18030PendingQueue   = 4
	gb18030LastSpecial    = 39419
	gb18030FirstAstral    = 189000
	gb18030LastPointer    = 1237575
	gb18030E7C7Pointer    = 7457
)

type legacyDecoder interface {
	decode(dst, chunk []byte) ([]byte, error)
	finish(dst []byte) ([]byte, error)
}

func decoderOutputBoundError() error {
	return errors.New("The UTF-8 output of a decoder is larger than its bound.")
}

func maxDecodedBytes(inputLength, heldBytes int) int {
	return (inputLength + heldBytes) * maxOutputBytesPerByte
}

func checkDecoderBound(written, limit int) error {
	if written > limit {
		return decoderOutputBoundError()
	}
	return nil
}

func appendCodePoint(dst []byte, codePoint uint32) []byte {
	switch {
	case codePoint < 0x80:
		return append(dst, byte(codePoint))
	case codePoint < 0x800:
		return append(dst, 0xc0|byte(codePoint>>6), 0x80|byte(codePoint&0x3f))
	case codePoint < 0x10000:
		return append(dst, 0xe0|byte(codePoint>>12), 0x80|byte((codePoint>>6)&0x3f), 0x80|byte(codePoint&0x3f))
	}
	return append(dst, 0xf0|byte(codePoint>>18), 0x80|byte((codePoint>>12)&0x3f), 0x80|byte((codePoint>>6)&0x3f), 0x80|byte(codePoint&0x3f))
}

func putCodePoint(buffer []byte, at int, codePoint uint32) int {
	if codePoint < 0x80 {
		buffer[at] = byte(codePoint)
		return at + 1
	}
	if codePoint < 0x800 {
		buffer[at] = 0xc0 | byte(codePoint>>6)
		buffer[at+1] = 0x80 | byte(codePoint&0x3f)
		return at + 2
	}
	if codePoint < 0x10000 {
		buffer[at] = 0xe0 | byte(codePoint>>12)
		buffer[at+1] = 0x80 | byte((codePoint>>6)&0x3f)
		buffer[at+2] = 0x80 | byte(codePoint&0x3f)
		return at + 3
	}
	buffer[at] = 0xf0 | byte(codePoint>>18)
	buffer[at+1] = 0x80 | byte((codePoint>>12)&0x3f)
	buffer[at+2] = 0x80 | byte((codePoint>>6)&0x3f)
	buffer[at+3] = 0x80 | byte(codePoint&0x3f)
	return at + 4
}

func lookupIndex(table []uint32, pointer int) uint32 {
	if pointer >= 0 && pointer < len(table) {
		return table[pointer]
	}
	return 0
}

func finishLead(dst []byte, held bool) ([]byte, error) {
	if !held {
		return dst, nil
	}
	start := len(dst)
	dst = appendCodePoint(dst, replacementCodePoint)
	return dst, checkDecoderBound(len(dst)-start, maxFinishOutputBytes)
}

func heldCount(lead int) int {
	if lead != 0 {
		return 1
	}
	return 0
}

type singleByteDecoder struct {
	table *[128]uint32
}

func (d *singleByteDecoder) decode(dst, chunk []byte) ([]byte, error) {
	start := len(dst)
	limit := maxDecodedBytes(len(chunk), 0)
	dst = slices.Grow(dst, limit)
	table := d.table
	for index := 0; index < len(chunk); index++ {
		current := chunk[index]
		if current < 0x80 {
			dst = append(dst, current)
		} else {
			dst = appendCodePoint(dst, table[current-0x80])
		}
	}
	return dst, checkDecoderBound(len(dst)-start, limit)
}

func (d *singleByteDecoder) finish(dst []byte) ([]byte, error) {
	return dst, nil
}

type shiftJISDecoder struct {
	table []uint32
	lead  int
}

func (d *shiftJISDecoder) decode(dst, chunk []byte) ([]byte, error) {
	start := len(dst)
	limit := maxDecodedBytes(len(chunk), heldCount(d.lead))
	buffer := slices.Grow(dst, limit)[:start+limit]
	written := start
	table := d.table
	lead := d.lead
	for index := 0; index < len(chunk); {
		current := int(chunk[index])
		index++
		leading := lead
		if leading == 0 {
			if current < 0x80 {
				buffer[written] = byte(current)
				written++
				continue
			}
			if current >= 0xa1 && current <= 0xdf {
				written = putCodePoint(buffer, written, uint32(0xff61-0xa1+current))
				continue
			}
			if current == 0x80 {
				written = putCodePoint(buffer, written, 0x80)
				continue
			}
			if current > 0xfc || (current >= 0xa0 && current < 0xe0) {
				written = putCodePoint(buffer, written, replacementCodePoint)
				continue
			}
			if index == len(chunk) {
				lead = current
				break
			}
			leading = current
			current = int(chunk[index])
			index++
		} else {
			lead = 0
		}
		var codePoint uint32
		if (current >= 0x40 && current <= 0x7e) || (current >= 0x80 && current <= 0xfc) {
			offset := 0x81
			if leading >= 0xa0 {
				offset = 0xc1
			}
			shift := 0x40
			if current >= 0x7f {
				shift = 0x41
			}
			pointer := (leading-offset)*188 + current - shift
			if pointer >= 8836 && pointer <= 10715 {
				codePoint = uint32(0xe000 - 8836 + pointer)
			} else if uint(pointer) < uint(len(table)) {
				codePoint = table[pointer]
			}
		}
		if codePoint != 0 {
			written = putCodePoint(buffer, written, codePoint)
			continue
		}
		written = putCodePoint(buffer, written, replacementCodePoint)
		if current < 0x80 {
			buffer[written] = byte(current)
			written++
		}
	}
	d.lead = lead
	return buffer[:written], checkDecoderBound(written-start, limit)
}

func (d *shiftJISDecoder) finish(dst []byte) ([]byte, error) {
	held := d.lead != 0
	d.lead = 0
	return finishLead(dst, held)
}

type eucJPDecoder struct {
	table0208 []uint32
	table0212 []uint32
	lead      int
	useJIS212 bool
}

func (d *eucJPDecoder) decode(dst, chunk []byte) ([]byte, error) {
	start := len(dst)
	limit := maxDecodedBytes(len(chunk), heldCount(d.lead))
	dst = slices.Grow(dst, limit)
	lead := d.lead
	useJIS212 := d.useJIS212
	for index := 0; index < len(chunk); index++ {
		current := int(chunk[index])
		if lead == 0x8e && current >= 0xa1 && current <= 0xdf {
			lead = 0
			dst = appendCodePoint(dst, uint32(0xff61-0xa1+current))
			continue
		}
		if lead == 0x8f && current >= 0xa1 && current <= 0xfe {
			useJIS212 = true
			lead = current
			continue
		}
		if lead != 0 {
			leading := lead
			lead = 0
			var codePoint uint32
			if leading >= 0xa1 && leading <= 0xfe && current >= 0xa1 && current <= 0xfe {
				pointer := (leading-0xa1)*94 + current - 0xa1
				if useJIS212 {
					if d.table0212 == nil {
						table, err := loadJIS0212()
						if err != nil {
							d.lead, d.useJIS212 = 0, false
							return dst, err
						}
						d.table0212 = table
					}
					codePoint = lookupIndex(d.table0212, pointer)
				} else {
					codePoint = lookupIndex(d.table0208, pointer)
				}
			}
			useJIS212 = false
			if codePoint != 0 {
				dst = appendCodePoint(dst, codePoint)
				continue
			}
			dst = appendCodePoint(dst, replacementCodePoint)
			if current < 0x80 {
				dst = append(dst, byte(current))
			}
			continue
		}
		if current < 0x80 {
			dst = append(dst, byte(current))
		} else if current == 0x8e || current == 0x8f || (current >= 0xa1 && current <= 0xfe) {
			lead = current
		} else {
			dst = appendCodePoint(dst, replacementCodePoint)
		}
	}
	d.lead = lead
	d.useJIS212 = useJIS212
	return dst, checkDecoderBound(len(dst)-start, limit)
}

func (d *eucJPDecoder) finish(dst []byte) ([]byte, error) {
	held := d.lead != 0
	d.lead = 0
	d.useJIS212 = false
	return finishLead(dst, held)
}

type eucKRDecoder struct {
	table []uint32
	lead  int
}

func (d *eucKRDecoder) decode(dst, chunk []byte) ([]byte, error) {
	start := len(dst)
	limit := maxDecodedBytes(len(chunk), heldCount(d.lead))
	dst = slices.Grow(dst, limit)
	table := d.table
	lead := d.lead
	for index := 0; index < len(chunk); index++ {
		current := int(chunk[index])
		if lead != 0 {
			leading := lead
			lead = 0
			var codePoint uint32
			if current >= 0x41 && current <= 0xfe {
				codePoint = lookupIndex(table, (leading-0x81)*190+(current-0x41))
			}
			if codePoint != 0 {
				dst = appendCodePoint(dst, codePoint)
				continue
			}
			dst = appendCodePoint(dst, replacementCodePoint)
			if current < 0x80 {
				dst = append(dst, byte(current))
			}
			continue
		}
		if current < 0x80 {
			dst = append(dst, byte(current))
		} else if current >= 0x81 && current <= 0xfe {
			lead = current
		} else {
			dst = appendCodePoint(dst, replacementCodePoint)
		}
	}
	d.lead = lead
	return dst, checkDecoderBound(len(dst)-start, limit)
}

func (d *eucKRDecoder) finish(dst []byte) ([]byte, error) {
	held := d.lead != 0
	d.lead = 0
	return finishLead(dst, held)
}

type big5Decoder struct {
	table []uint32
	lead  int
}

func (d *big5Decoder) decode(dst, chunk []byte) ([]byte, error) {
	start := len(dst)
	limit := maxDecodedBytes(len(chunk), heldCount(d.lead))
	dst = slices.Grow(dst, limit)
	table := d.table
	lead := d.lead
	for index := 0; index < len(chunk); index++ {
		current := int(chunk[index])
		if lead != 0 {
			leading := lead
			lead = 0
			var codePoint uint32
			if (current >= 0x40 && current <= 0x7e) || (current >= 0xa1 && current <= 0xfe) {
				shift := 0x40
				if current >= 0x7f {
					shift = 0x62
				}
				pointer := (leading-0x81)*157 + (current - shift)
				if pointer == 1133 || pointer == 1135 || pointer == 1164 || pointer == 1166 {
					base := uint32(0xea)
					if pointer < 1150 {
						base = 0xca
					}
					accent := uint32(0x30c)
					if pointer == 1133 || pointer == 1164 {
						accent = 0x304
					}
					dst = appendCodePoint(dst, base)
					dst = appendCodePoint(dst, accent)
					continue
				}
				codePoint = lookupIndex(table, pointer)
			}
			if codePoint != 0 {
				dst = appendCodePoint(dst, codePoint)
				continue
			}
			dst = appendCodePoint(dst, replacementCodePoint)
			if current < 0x80 {
				dst = append(dst, byte(current))
			}
			continue
		}
		if current < 0x80 {
			dst = append(dst, byte(current))
		} else if current >= 0x81 && current <= 0xfe {
			lead = current
		} else {
			dst = appendCodePoint(dst, replacementCodePoint)
		}
	}
	d.lead = lead
	return dst, checkDecoderBound(len(dst)-start, limit)
}

func (d *big5Decoder) finish(dst []byte) ([]byte, error) {
	held := d.lead != 0
	d.lead = 0
	return finishLead(dst, held)
}

type gb18030Decoder struct {
	table     []uint32
	ranges    *rangeTable
	first     int
	second    int
	third     int
	queue     [gb18030PendingQueue]byte
	queueHead int
	queueTail int
}

func (d *gb18030Decoder) heldBytes() int {
	held := 0
	if d.first != 0 {
		held++
	}
	if d.second != 0 {
		held++
	}
	if d.third != 0 {
		held++
	}
	return held
}

func (d *gb18030Decoder) decode(dst, chunk []byte) ([]byte, error) {
	start := len(dst)
	limit := maxDecodedBytes(len(chunk), d.heldBytes())
	dst = slices.Grow(dst, limit)
	table := d.table
	for index := 0; index < len(chunk); index++ {
		current := chunk[index]
		if d.first == 0 {
			if current < 0x80 {
				dst = append(dst, current)
				continue
			}
			if current != 0x80 && current != 0xff && index+1 < len(chunk) {
				trail := chunk[index+1]
				if (trail >= 0x40 && trail <= 0x7e) || (trail >= 0x80 && trail <= 0xfe) {
					shift := 0x40
					if trail >= 0x7f {
						shift = 0x41
					}
					pointer := (int(current)-0x81)*190 + int(trail) - shift
					if uint(pointer) < uint(len(table)) && table[pointer] != 0 {
						dst = appendCodePoint(dst, table[pointer])
						index++
						continue
					}
				}
			}
		}
		dst = d.feed(dst, int(current))
		for d.queueHead < d.queueTail {
			queued := d.queue[d.queueHead]
			d.queueHead++
			dst = d.feed(dst, int(queued))
		}
		d.queueHead = 0
		d.queueTail = 0
	}
	return dst, checkDecoderBound(len(dst)-start, limit)
}

func (d *gb18030Decoder) finish(dst []byte) ([]byte, error) {
	held := d.first != 0 || d.second != 0 || d.third != 0
	d.first, d.second, d.third = 0, 0, 0
	return finishLead(dst, held)
}

func (d *gb18030Decoder) restore(current int) {
	d.queue[d.queueTail] = byte(current)
	d.queueTail++
}

func (d *gb18030Decoder) rangeCodePoint(pointer int) uint32 {
	if (pointer > gb18030LastSpecial && pointer < gb18030FirstAstral) || pointer > gb18030LastPointer {
		return 0
	}
	if pointer == gb18030E7C7Pointer {
		return 0xe7c7
	}
	pointers := d.ranges.pointers
	low := 0
	high := len(pointers) - 1
	for low < high {
		middle := (low + high + 1) >> 1
		if int(pointers[middle]) <= pointer {
			low = middle
		} else {
			high = middle - 1
		}
	}
	return uint32(int(d.ranges.codePoints[low]) + pointer - int(pointers[low]))
}

func (d *gb18030Decoder) feed(dst []byte, current int) []byte {
	if d.third != 0 {
		first, second, third := d.first, d.second, d.third
		d.first, d.second, d.third = 0, 0, 0
		if current < 0x30 || current > 0x39 {
			d.restore(second)
			d.restore(third)
			d.restore(current)
			return appendCodePoint(dst, replacementCodePoint)
		}
		codePoint := d.rangeCodePoint((first-0x81)*12600 + (second-0x30)*1260 + (third-0x81)*10 + current - 0x30)
		if codePoint == 0 {
			codePoint = replacementCodePoint
		}
		return appendCodePoint(dst, codePoint)
	}
	if d.second != 0 {
		if current >= 0x81 && current <= 0xfe {
			d.third = current
			return dst
		}
		second := d.second
		d.first, d.second = 0, 0
		d.restore(second)
		d.restore(current)
		return appendCodePoint(dst, replacementCodePoint)
	}
	if d.first != 0 {
		if current >= 0x30 && current <= 0x39 {
			d.second = current
			return dst
		}
		leading := d.first
		d.first = 0
		var codePoint uint32
		if (current >= 0x40 && current <= 0x7e) || (current >= 0x80 && current <= 0xfe) {
			shift := 0x40
			if current >= 0x7f {
				shift = 0x41
			}
			codePoint = lookupIndex(d.table, (leading-0x81)*190+(current-shift))
		}
		if codePoint != 0 {
			return appendCodePoint(dst, codePoint)
		}
		if current < 0x80 {
			d.restore(current)
		}
		return appendCodePoint(dst, replacementCodePoint)
	}
	if current < 0x80 {
		return append(dst, byte(current))
	}
	if current == 0x80 {
		return appendCodePoint(dst, 0x20ac)
	}
	if current <= 0xfe {
		d.first = current
		return dst
	}
	return appendCodePoint(dst, replacementCodePoint)
}

func newLegacyDecoder(encoding string) (legacyDecoder, error) {
	switch encoding {
	case "shift_jis":
		table, err := loadJIS0208()
		if err != nil {
			return nil, err
		}
		return &shiftJISDecoder{table: table}, nil
	case "euc-jp":
		table, err := loadJIS0208()
		if err != nil {
			return nil, err
		}
		return &eucJPDecoder{table0208: table}, nil
	case "gb18030", "gbk":
		table, err := loadGB18030()
		if err != nil {
			return nil, err
		}
		ranges, err := loadGB18030Ranges()
		if err != nil {
			return nil, err
		}
		return &gb18030Decoder{table: table, ranges: ranges}, nil
	case "big5":
		table, err := loadBig5()
		if err != nil {
			return nil, err
		}
		return &big5Decoder{table: table}, nil
	case "euc-kr":
		table, err := loadEUCKR()
		if err != nil {
			return nil, err
		}
		return &eucKRDecoder{table: table}, nil
	}
	if !isSingleByteEncoding(encoding) {
		return nil, errors.New("Not a legacy text encoding: " + encoding)
	}
	table, err := singleByteTable(encoding)
	if err != nil {
		return nil, err
	}
	return &singleByteDecoder{table: table}, nil
}

func decodeLegacy(encoding string, data []byte) ([]byte, error) {
	decoder, err := newLegacyDecoder(encoding)
	if err != nil {
		return nil, err
	}
	output, err := decoder.decode(nil, data)
	if err != nil {
		return nil, err
	}
	return decoder.finish(output)
}
