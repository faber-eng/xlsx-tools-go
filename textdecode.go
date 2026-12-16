package xlsx

import "unicode/utf8"

const replacementCharacter = "\xef\xbf\xbd"

type textDecoder struct {
	encoding string
	carry    [4]byte
	carryLen int
	joined   []byte
	high     rune
	oddByte  int
	hasOdd   bool
	hasHigh  bool
}

func newTextDecoder(encoding string) *textDecoder {
	return &textDecoder{encoding: encoding}
}

func (d *textDecoder) decode(dst, chunk []byte) []byte {
	switch d.encoding {
	case "latin1":
		return decodeLatin1(dst, chunk)
	case "utf16le":
		return d.decodeUTF16(dst, chunk)
	}
	return d.decodeUTF8(dst, chunk)
}

func (d *textDecoder) finish(dst []byte) []byte {
	switch d.encoding {
	case "utf16le":
		if d.hasHigh || d.hasOdd {
			dst = append(dst, replacementCharacter...)
		}
		d.hasHigh, d.hasOdd = false, false
	case "utf8":
		if d.carryLen > 0 {
			dst = append(dst, replacementCharacter...)
			d.carryLen = 0
		}
	}
	return dst
}

func decodeLatin1(dst, chunk []byte) []byte {
	for _, character := range chunk {
		if character < 0x80 {
			dst = append(dst, character)
		} else {
			dst = append(dst, 0xC0|character>>6, 0x80|character&0x3F)
		}
	}
	return dst
}

func (d *textDecoder) decodeUTF8(dst, chunk []byte) []byte {
	data := chunk
	if d.carryLen > 0 {
		d.joined = append(append(d.joined[:0], d.carry[:d.carryLen]...), chunk...)
		data = d.joined
		d.carryLen = 0
	}
	index := 0
	for index < len(data) {
		character := data[index]
		if character < 0x80 {
			end := index + 1
			for end < len(data) && data[end] < 0x80 {
				end++
			}
			dst = append(dst, data[index:end]...)
			index = end
			continue
		}
		if !utf8.FullRune(data[index:]) {
			d.carryLen = copy(d.carry[:], data[index:])
			return dst
		}
		decoded, size := utf8.DecodeRune(data[index:])
		if decoded == utf8.RuneError && size == 1 {
			dst = append(dst, replacementCharacter...)
			index += invalidUTF8Length(data[index:])
			continue
		}
		dst = append(dst, data[index:index+size]...)
		index += size
	}
	return dst
}

func (d *textDecoder) decodeUTF16(dst, chunk []byte) []byte {
	index := 0
	if d.hasOdd {
		if len(chunk) == 0 {
			return dst
		}
		dst = d.appendUnit(dst, rune(d.oddByte)|rune(chunk[0])<<8)
		d.hasOdd = false
		index = 1
	}
	for ; index+1 < len(chunk); index += 2 {
		dst = d.appendUnit(dst, rune(chunk[index])|rune(chunk[index+1])<<8)
	}
	if index < len(chunk) {
		d.oddByte = int(chunk[index])
		d.hasOdd = true
	}
	return dst
}

func (d *textDecoder) appendUnit(dst []byte, unit rune) []byte {
	if d.hasHigh {
		d.hasHigh = false
		if unit >= 0xDC00 && unit <= 0xDFFF {
			return utf8.AppendRune(dst, 0x10000+(d.high-0xD800)<<10+(unit-0xDC00))
		}
		dst = append(dst, replacementCharacter...)
	}
	switch {
	case unit >= 0xD800 && unit <= 0xDBFF:
		d.high = unit
		d.hasHigh = true
		return dst
	case unit >= 0xDC00 && unit <= 0xDFFF:
		return append(dst, replacementCharacter...)
	}
	return utf8.AppendRune(dst, unit)
}
