package xlsx

import (
	"encoding/binary"
	"unicode/utf8"
)

const (
	highBits            = 0x8080808080808080
	lowLimits           = 0x2020202020202020
	notUTF8Message      = "the part has bytes that are not UTF-8"
	badCharacterMessage = "the part has a character that XML does not allow"
)

type xmlCharChecker struct {
	carry  [utf8.UTFMax - 1]byte
	carryN int
}

func (c *xmlCharChecker) feed(chunk []byte) (string, int) {
	index := 0
	if c.carryN > 0 {
		var joined [utf8.UTFMax]byte
		copy(joined[:], c.carry[:c.carryN])
		take := copy(joined[c.carryN:], chunk)
		total := c.carryN + take
		if !utf8.FullRune(joined[:total]) && take == len(chunk) {
			copy(c.carry[:], joined[:total])
			c.carryN = total
			return "", 0
		}
		value, size := utf8.DecodeRune(joined[:total])
		if value == utf8.RuneError && size <= 1 {
			return notUTF8Message, -c.carryN
		}
		if value == 0xFFFE || value == 0xFFFF {
			return badCharacterMessage, -c.carryN
		}
		index = size - c.carryN
		c.carryN = 0
	}
	length := len(chunk)
	for index < length {
		for index+8 <= length {
			word := binary.LittleEndian.Uint64(chunk[index:])
			if word&highBits != 0 || (word-lowLimits)&^word&highBits != 0 {
				break
			}
			index += 8
		}
		if index >= length {
			break
		}
		code := chunk[index]
		if code < 0x80 {
			if code < 0x20 && code != '\t' && code != '\n' && code != '\r' {
				return badCharacterMessage, index
			}
			index++
			continue
		}
		rest := chunk[index:]
		if !utf8.FullRune(rest) {
			c.carryN = copy(c.carry[:], rest)
			return "", 0
		}
		value, size := utf8.DecodeRune(rest)
		if value == utf8.RuneError && size <= 1 {
			return notUTF8Message, index
		}
		if value == 0xFFFE || value == 0xFFFF {
			return badCharacterMessage, index
		}
		index += size
	}
	return "", 0
}

func (c *xmlCharChecker) finish() string {
	if c.carryN > 0 {
		return notUTF8Message
	}
	return ""
}
