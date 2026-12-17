package xlsx

import "strings"

func lowerEncodingLabel(label string) string {
	var builder strings.Builder
	builder.Grow(len(label))
	for index := 0; index < len(label); {
		character := label[index]
		switch {
		case character >= 'A' && character <= 'Z':
			builder.WriteByte(character + 'a' - 'A')
			index++
		case character < 0x80:
			builder.WriteByte(character)
			index++
		case strings.HasPrefix(label[index:], "K"):
			builder.WriteByte('k')
			index += len("K")
		default:
			builder.WriteByte(character)
			index++
		}
	}
	return builder.String()
}

func lookupTextEncoding(label string) (string, bool) {
	encoding, found := whatwgEncodingLabels[lowerEncodingLabel(jsTrim(label))]
	return encoding, found
}

func isMultiByteEncoding(encoding string) bool {
	switch encoding {
	case "shift_jis", "euc-jp", "gbk", "gb18030", "big5", "euc-kr":
		return true
	}
	return false
}

func isSingleByteEncoding(encoding string) bool {
	if encoding == "iso-8859-8-i" {
		return true
	}
	_, found := singleByteLoaders[encoding]
	return found
}

func legacyEncodingOf(encoding string) (string, bool) {
	switch {
	case encoding == "gbk":
		return "gb18030", true
	case isMultiByteEncoding(encoding), isSingleByteEncoding(encoding):
		return encoding, true
	}
	return "", false
}
