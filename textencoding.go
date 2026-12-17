package xlsx

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	maxEncodingLabelChars   = 40
	unsupportedEncodingHint = "The reader reads UTF-8, UTF-16, all the WHATWG single-byte encodings (for example windows-1252 and ISO-8859-2), Shift_JIS, EUC-JP, GBK, GB18030, Big5 and EUC-KR text. Open the file in Excel and save it as .xlsx."
)

type textEncoding = string

const (
	encodingUTF8        textEncoding = "utf8"
	encodingUTF16LE     textEncoding = "utf16le"
	encodingUTF16BE     textEncoding = "utf16be"
	encodingWindows1252 textEncoding = "windows-1252"
)

var windows1252High = [32]rune{
	0x20ac, 0x0081, 0x201a, 0x0192, 0x201e, 0x2026, 0x2020, 0x2021, 0x02c6, 0x2030, 0x0160, 0x2039, 0x0152, 0x008d, 0x017d, 0x008f,
	0x0090, 0x2018, 0x2019, 0x201c, 0x201d, 0x2022, 0x2013, 0x2014, 0x02dc, 0x2122, 0x0161, 0x203a, 0x0153, 0x009d, 0x017e, 0x0178,
}

func utf32Error() error {
	return readError(CodeUnsupported, "The file uses UTF-32 text. "+unsupportedEncodingHint)
}

func encodingError(label string) error {
	var shown strings.Builder
	count := 0
	for index := 0; index < len(label) && count < maxEncodingLabelChars; {
		character, size := utf8.DecodeRuneInString(label[index:])
		if character >= 32 && character <= 126 {
			shown.WriteRune(character)
		} else {
			shown.WriteByte('?')
		}
		count++
		if character > 0xffff {
			count++
		}
		index += size
	}
	return readError(CodeUnsupported, fmt.Sprintf("The file uses the text encoding %q. %s", shown.String(), unsupportedEncodingHint))
}

func labelEncoding(label string) (textEncoding, bool) {
	return lookupTextEncoding(label)
}

func isValidUTF8Prefix(bytes []byte) bool {
	length := len(bytes)
	index := 0
	for index < length {
		first := bytes[index]
		if first < 0x80 {
			index++
			continue
		}
		var extra int
		var minimum, value uint32
		switch {
		case first >= 0xc2 && first <= 0xdf:
			extra, minimum, value = 1, 0x80, uint32(first&0x1f)
		case first >= 0xe0 && first <= 0xef:
			extra, minimum, value = 2, 0x800, uint32(first&0x0f)
		case first >= 0xf0 && first <= 0xf4:
			extra, minimum, value = 3, 0x10000, uint32(first&0x07)
		default:
			return false
		}
		for step := 1; step <= extra; step++ {
			if index+step >= length {
				return true
			}
			next := bytes[index+step]
			if next&0xc0 != 0x80 {
				return false
			}
			value = value<<6 | uint32(next&0x3f)
		}
		if value < minimum || value > 0x10ffff || (value >= 0xd800 && value <= 0xdfff) {
			return false
		}
		index += extra + 1
	}
	return true
}

func hasHighByte(data []byte) bool {
	for _, character := range data {
		if character >= 0x80 {
			return true
		}
	}
	return false
}

func utf8Needed(first byte) (needed int, lower, upper byte) {
	switch {
	case first >= 0xc2 && first <= 0xdf:
		return 1, 0x80, 0xbf
	case first == 0xe0:
		return 2, 0xa0, 0xbf
	case first == 0xed:
		return 2, 0x80, 0x9f
	case first >= 0xe1 && first <= 0xef:
		return 2, 0x80, 0xbf
	case first == 0xf0:
		return 3, 0x90, 0xbf
	case first == 0xf4:
		return 3, 0x80, 0x8f
	case first >= 0xf1 && first <= 0xf3:
		return 3, 0x80, 0xbf
	}
	return 0, 0, 0
}

func invalidUTF8Length(data []byte) int {
	needed, lower, upper := utf8Needed(data[0])
	consumed := 1
	for step := 1; step <= needed && step < len(data); step++ {
		low, high := byte(0x80), byte(0xbf)
		if step == 1 {
			low, high = lower, upper
		}
		if data[step] < low || data[step] > high {
			break
		}
		consumed++
	}
	return consumed
}

func utf8TailLength(data []byte) int {
	limit := min(3, len(data))
	for back := 1; back <= limit; back++ {
		code := data[len(data)-back]
		if code < 0x80 {
			return 0
		}
		if code >= 0xc0 {
			needed := 2
			if code >= 0xf0 {
				needed = 4
			} else if code >= 0xe0 {
				needed = 3
			}
			if needed > back {
				return back
			}
			return 0
		}
	}
	return 0
}

func appendUTF8Replacing(destination, data []byte) []byte {
	index := 0
	length := len(data)
	for index < length {
		first := data[index]
		if first < 0x80 {
			end := index + 1
			for end < length && data[end] < 0x80 {
				end++
			}
			destination = append(destination, data[index:end]...)
			index = end
			continue
		}
		needed, lower, upper := utf8Needed(first)
		if needed == 0 {
			destination = append(destination, replacementCharacter...)
			index++
			continue
		}
		consumed := 1
		valid := true
		for step := 1; step <= needed; step++ {
			if index+step >= length {
				valid = false
				break
			}
			next := data[index+step]
			low, high := byte(0x80), byte(0xbf)
			if step == 1 {
				low, high = lower, upper
			}
			if next < low || next > high {
				valid = false
				break
			}
			consumed++
		}
		if valid {
			destination = append(destination, data[index:index+consumed]...)
		} else {
			destination = append(destination, replacementCharacter...)
		}
		index += consumed
	}
	return destination
}

func appendWindows1252(destination, data []byte) []byte {
	for _, character := range data {
		switch {
		case character < 0x80:
			destination = append(destination, character)
		case character <= 0x9f:
			destination = utf8.AppendRune(destination, windows1252High[character-0x80])
		default:
			destination = append(destination, 0xc0|character>>6, 0x80|character&0x3f)
		}
	}
	return destination
}

type viewDecoder struct {
	encoding textEncoding
	table    *[128]uint32
}

func newViewDecoder(encoding textEncoding) (viewDecoder, error) {
	view := viewDecoder{encoding: encoding}
	if encoding == encodingUTF8 || encoding == encodingWindows1252 || !isSingleByteEncoding(encoding) {
		return view, nil
	}
	table, err := singleByteTable(encoding)
	if err != nil {
		return viewDecoder{}, err
	}
	view.table = table
	return view, nil
}

func (v viewDecoder) appendTo(destination, data []byte) []byte {
	if !hasHighByte(data) {
		return append(destination, data...)
	}
	switch {
	case v.table != nil:
		return appendSingleByte(destination, data, v.table)
	case v.encoding == encodingWindows1252:
		return appendWindows1252(destination, data)
	}
	return appendUTF8Replacing(destination, data)
}

func appendSingleByte(destination, data []byte, table *[128]uint32) []byte {
	for _, character := range data {
		if character < 0x80 {
			destination = append(destination, character)
		} else {
			destination = appendCodePoint(destination, table[character-0x80])
		}
	}
	return destination
}

func replaceNUL(data []byte) []byte {
	for index, character := range data {
		if character != 0 {
			continue
		}
		result := make([]byte, 0, len(data)+2*len(replacementCharacter))
		result = append(result, data[:index]...)
		for _, rest := range data[index:] {
			if rest == 0 {
				result = append(result, replacementCharacter...)
			} else {
				result = append(result, rest)
			}
		}
		return result
	}
	return data
}
