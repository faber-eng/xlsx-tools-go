package xlsx

import "unicode/utf8"

const replacementCharacter = "\xef\xbf\xbd"

type textDecoder struct {
	encoding  textEncoding
	table     *[128]uint32
	legacy    legacyDecoder
	bigEndian bool
	carry     [4]byte
	carryLen  int
	joined    []byte
	high      rune
	oddByte   int
	hasOdd    bool
	hasHigh   bool
}

func newTextDecoder(encoding textEncoding) (*textDecoder, error) {
	decoder := &textDecoder{encoding: encoding, bigEndian: encoding == encodingUTF16BE}
	switch {
	case encoding == encodingUTF8, encoding == encodingUTF16LE, encoding == encodingUTF16BE, encoding == encodingWindows1252:
	case isMultiByteEncoding(encoding):
		legacyName, _ := legacyEncodingOf(encoding)
		legacy, err := newLegacyDecoder(legacyName)
		if err != nil {
			return nil, err
		}
		decoder.legacy = legacy
	default:
		table, err := singleByteTable(encoding)
		if err != nil {
			return nil, err
		}
		decoder.table = table
	}
	return decoder, nil
}

func (d *textDecoder) decode(dst, chunk []byte) ([]byte, error) {
	switch {
	case d.encoding == encodingWindows1252:
		return appendWindows1252(dst, chunk), nil
	case d.encoding == encodingUTF16LE || d.encoding == encodingUTF16BE:
		return d.decodeUTF16(dst, chunk), nil
	case d.table != nil:
		return appendSingleByte(dst, chunk, d.table), nil
	case d.legacy != nil:
		return d.legacy.decode(dst, chunk)
	}
	return d.decodeUTF8(dst, chunk), nil
}

func (d *textDecoder) finish(dst []byte) ([]byte, error) {
	switch {
	case d.encoding == encodingUTF16LE || d.encoding == encodingUTF16BE:
		if d.hasHigh || (d.hasOdd && d.bigEndian) {
			dst = append(dst, replacementCharacter...)
		}
		d.hasHigh, d.hasOdd = false, false
	case d.legacy != nil:
		return d.legacy.finish(dst)
	case d.encoding == encodingUTF8:
		if d.carryLen > 0 {
			dst = append(dst, replacementCharacter...)
			d.carryLen = 0
		}
	}
	return dst, nil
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
		dst = d.appendUnit(dst, d.join(byte(d.oddByte), chunk[0]))
		d.hasOdd = false
		index = 1
	}
	for ; index+1 < len(chunk); index += 2 {
		dst = d.appendUnit(dst, d.join(chunk[index], chunk[index+1]))
	}
	if index < len(chunk) {
		d.oddByte = int(chunk[index])
		d.hasOdd = true
	}
	return dst
}

func (d *textDecoder) join(first, second byte) rune {
	if d.bigEndian {
		return rune(first)<<8 | rune(second)
	}
	return rune(second)<<8 | rune(first)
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
