package xlsx

import (
	"bytes"
	"encoding/binary"
	"strings"
	"unicode/utf16"
)

const (
	detectBytes         = 512
	textDetectBytes     = 4096
	encodingSniffBytes  = 65536
	fixItMessage        = "Open the file in Excel and save it as .xlsx."
	notWorkbookNotice   = "The file is not a workbook. The reader opens .xlsx files, .xls files (Excel 97-2003), .ods files, HTML tables, SpreadsheetML 2003 files and tab-separated text."
	xmlNotSpreadsheetML = "The file is an XML file, but not a SpreadsheetML 2003 workbook. Open the file in a spreadsheet program and save it as .xlsx or .ods."
	odsOfficeNamespace  = "urn:oasis:names:tc:opendocument:xmlns:office:1.0"
	flatODSMessage      = "The file is a flat OpenDocument file (.fods). Open it in LibreOffice and save it as .ods."
	xlsxWorkbookPart    = "The file is the workbook part (xl/workbook.xml) of an .xlsx file. It has no cells. Open the .xlsx file that contains it."
	csvNotice           = "The file is comma-separated or semicolon-separated text, not a workbook. Use CSVToXlsx, or the command convert with --from csv."
)

const (
	formatXLSX          = "xlsx"
	formatXLS           = "xls"
	formatHTML          = "html"
	formatSpreadsheetML = "spreadsheetml"
	formatTSV           = "tsv"
)

type detectedSource struct {
	format    string
	encoding  textEncoding
	bomLength int
}

var compoundFileMagic = []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}

var htmlElements = map[string]struct{}{
	"html": {}, "head": {}, "body": {}, "table": {}, "meta": {}, "title": {}, "style": {}, "link": {}, "script": {}, "div": {}, "p": {},
	"span": {}, "font": {}, "center": {}, "b": {}, "br": {}, "h1": {}, "h2": {}, "h3": {}, "h4": {}, "h5": {}, "h6": {}, "tr": {}, "td": {},
}

func startsWithOldBIFF(head []byte) bool {
	if len(head) < 4 {
		return false
	}
	length := binary.LittleEndian.Uint16(head[2:])
	switch binary.LittleEndian.Uint16(head) {
	case 0x0009, 0x0209, 0x0409, 0x0809:
		return length >= 4 && length <= 20
	}
	return false
}

func isTextSpace(code uint16) bool {
	return code == 0x20 || code == 0x09 || code == 0x0a || code == 0x0d || code == 0x0c
}

func isTextSpaceByte(code byte) bool {
	return isTextSpace(uint16(code))
}

func unitsIndex(text []uint16, needle string, from int) int {
	last := len(text) - len(needle)
	for index := max(from, 0); index <= last; index++ {
		matched := true
		for offset := 0; offset < len(needle); offset++ {
			if text[index+offset] != uint16(needle[offset]) {
				matched = false
				break
			}
		}
		if matched {
			return index
		}
	}
	return -1
}

func unitsHasPrefixAt(text []uint16, needle string, at int) bool {
	if at < 0 || at+len(needle) > len(text) {
		return false
	}
	for offset := 0; offset < len(needle); offset++ {
		if text[at+offset] != uint16(needle[offset]) {
			return false
		}
	}
	return true
}

func unitsIndexUnit(text []uint16, unit uint16, from int) int {
	for index := from; index < len(text); index++ {
		if text[index] == unit {
			return index
		}
	}
	return -1
}

func lowerUnits(text []uint16) []uint16 {
	lowered := make([]uint16, len(text))
	for index, unit := range text {
		if unit >= 'A' && unit <= 'Z' {
			unit |= 32
		}
		lowered[index] = unit
	}
	return lowered
}

func unitsString(text []uint16) string {
	return string(utf16.Decode(text))
}

type firstElement struct {
	name    string
	doctype string
}

func findFirstElement(text []uint16) (firstElement, bool) {
	doctype := ""
	position := 0
	length := len(text)
	for {
		position = unitsIndexUnit(text, '<', position)
		if position == -1 || position+1 >= length {
			return firstElement{}, false
		}
		kind := text[position+1]
		switch {
		case kind == '?':
			end := unitsIndex(text, "?>", position+2)
			if end == -1 {
				return firstElement{}, false
			}
			position = end + 2
		case kind == '!':
			if unitsHasPrefixAt(text, "<!--", position) {
				end := unitsIndex(text, "-->", position+4)
				if end == -1 {
					return firstElement{}, false
				}
				position = end + 3
				continue
			}
			end := unitsIndexUnit(text, '>', position+2)
			if end == -1 {
				return firstElement{}, false
			}
			if position+9 <= length && strings.EqualFold(unitsString(text[position+2:position+9]), "doctype") {
				fields := strings.FieldsFunc(jsTrim(unitsString(text[position+9:end])), isJSSpace)
				if len(fields) > 0 {
					doctype = strings.ToLower(fields[0])
				} else {
					doctype = ""
				}
			}
			position = end + 1
		default:
			end := position + 1
			for end < length {
				code := text[end]
				if code == '>' || code == '/' || isTextSpace(code) {
					break
				}
				end++
			}
			if end >= length {
				return firstElement{}, false
			}
			name := unitsString(text[position+1 : end])
			if colon := strings.IndexByte(name, ':'); colon != -1 {
				name = name[colon+1:]
			}
			return firstElement{name: strings.ToLower(name), doctype: doctype}, true
		}
	}
}

func headUnits(head []byte, encoding textEncoding, bomLength int) []uint16 {
	data := head[bomLength:]
	if encoding == encodingUTF16LE || encoding == encodingUTF16BE {
		units := make([]uint16, 0, len(data)/2+1)
		for index := 0; index+1 < len(data); index += 2 {
			if encoding == encodingUTF16LE {
				units = append(units, binary.LittleEndian.Uint16(data[index:]))
			} else {
				units = append(units, binary.BigEndian.Uint16(data[index:]))
			}
		}
		if len(data)%2 == 1 && encoding == encodingUTF16BE {
			units = append(units, 0xfffd)
		}
		return units
	}
	units := make([]uint16, len(data))
	for index, character := range data {
		units[index] = uint16(character)
	}
	return units
}

func utf16WithoutBOM(head []byte) (textEncoding, bool) {
	for index := 0; index+1 < len(head); index += 2 {
		low := head[index]
		high := head[index+1]
		if low == 0x3c && high == 0 {
			return encodingUTF16LE, true
		}
		if low == 0 && high == 0x3c {
			return encodingUTF16BE, true
		}
		spaceLittle := high == 0 && isTextSpaceByte(low)
		spaceBig := low == 0 && isTextSpaceByte(high)
		if !spaceLittle && !spaceBig {
			return "", false
		}
	}
	return "", false
}

func declaredEncoding(label string) (textEncoding, error) {
	encoding, found := labelEncoding(label)
	if !found {
		return "", encodingError(label)
	}
	if encoding == encodingUTF16LE || encoding == encodingUTF16BE {
		return encodingUTF8, nil
	}
	return encoding, nil
}

func isJSRegexSpace(unit uint16) bool {
	return unit == 0x20 || (unit >= 0x09 && unit <= 0x0d) || unit == 0xa0 || unit == 0xfeff || unit == 0x1680 ||
		(unit >= 0x2000 && unit <= 0x200a) || unit == 0x2028 || unit == 0x2029 || unit == 0x202f || unit == 0x205f || unit == 0x3000
}

func skipRegexSpace(text []uint16, index int) int {
	for index < len(text) && isJSRegexSpace(text[index]) {
		index++
	}
	return index
}

func xmlDeclaredLabel(window []uint16) (string, bool) {
	if !unitsHasPrefixAt(window, "<?xml", 0) {
		return "", false
	}
	end := unitsIndex(window, "?>", 0)
	declaration := window
	if end != -1 {
		declaration = window[:end]
	}
	lower := lowerUnits(declaration)
	for from := 0; ; {
		at := unitsIndex(lower, "encoding", from)
		if at == -1 {
			return "", false
		}
		from = at + 1
		if at == 0 || !isJSRegexSpace(declaration[at-1]) {
			continue
		}
		index := skipRegexSpace(declaration, at+len("encoding"))
		if index >= len(declaration) || declaration[index] != '=' {
			continue
		}
		index = skipRegexSpace(declaration, index+1)
		if index >= len(declaration) || (declaration[index] != '"' && declaration[index] != '\'') {
			continue
		}
		close := index + 1
		for close < len(declaration) && declaration[close] != '"' && declaration[close] != '\'' {
			close++
		}
		if close >= len(declaration) {
			continue
		}
		return unitsString(declaration[index+1 : close]), true
	}
}

func isWordUnit(unit uint16) bool {
	return unit == '_' || (unit >= '0' && unit <= '9') || (unit >= 'a' && unit <= 'z') || (unit >= 'A' && unit <= 'Z')
}

func charsetLabelIn(tag []uint16) (string, bool) {
	lower := lowerUnits(tag)
	for from := 0; ; {
		at := unitsIndex(lower, "charset", from)
		if at == -1 {
			return "", false
		}
		from = at + 1
		index := skipRegexSpace(tag, at+len("charset"))
		if index >= len(tag) || tag[index] != '=' {
			continue
		}
		index = skipRegexSpace(tag, index+1)
		if index < len(tag) && (tag[index] == '"' || tag[index] == '\'') {
			index++
		}
		index = skipRegexSpace(tag, index)
		start := index
		for index < len(tag) {
			unit := tag[index]
			if isJSRegexSpace(unit) || unit == '"' || unit == '\'' || unit == ';' || unit == '>' || unit == '/' {
				break
			}
			index++
		}
		if index > start {
			return unitsString(tag[start:index]), true
		}
	}
}

func metaDeclaredLabel(window []uint16) (string, bool) {
	lower := lowerUnits(window)
	for from := 0; ; {
		at := unitsIndex(lower, "<meta", from)
		if at == -1 {
			return "", false
		}
		from = at + 1
		after := at + len("<meta")
		if after < len(window) && isWordUnit(window[after]) {
			continue
		}
		close := unitsIndexUnit(window, '>', after)
		if close == -1 {
			continue
		}
		if label, found := charsetLabelIn(window[at : close+1]); found {
			return label, true
		}
	}
}

func sniffedEncoding(head []byte) textEncoding {
	if isValidUTF8Prefix(head[:min(len(head), encodingSniffBytes)]) {
		return encodingUTF8
	}
	return encodingWindows1252
}

func hasControlUnits(line []uint16) bool {
	for _, unit := range line {
		if unit < 32 && unit != 9 && unit != 10 && unit != 13 {
			return true
		}
	}
	return false
}

func isUTF32Mark(head []byte) bool {
	if len(head) < 4 {
		return false
	}
	return (head[0] == 0xff && head[1] == 0xfe && head[2] == 0 && head[3] == 0) ||
		(head[0] == 0 && head[1] == 0 && head[2] == 0xfe && head[3] == 0xff)
}

func isXlsxWorkbookPart(lower []uint16) bool {
	return unitsIndex(lower, "urn:schemas-microsoft-com:office:spreadsheet", 0) == -1 &&
		(unitsIndex(lower, "schemas.openxmlformats.org/spreadsheetml/2006/main", 0) != -1 || unitsIndex(lower, "purl.oclc.org/ooxml/spreadsheetml/main", 0) != -1)
}

func textSource(head []byte, requested textEncoding) (detectedSource, error) {
	if isUTF32Mark(head) {
		return detectedSource{}, utf32Error()
	}
	var encoding textEncoding
	bomLength := 0
	switch {
	case len(head) >= 3 && head[0] == 0xef && head[1] == 0xbb && head[2] == 0xbf:
		encoding, bomLength = encodingUTF8, 3
	case len(head) >= 2 && head[0] == 0xff && head[1] == 0xfe:
		encoding, bomLength = encodingUTF16LE, 2
	case len(head) >= 2 && head[0] == 0xfe && head[1] == 0xff:
		encoding, bomLength = encodingUTF16BE, 2
	}
	if encoding == "" {
		encoding = requested
	}
	if encoding == "" {
		encoding, _ = utf16WithoutBOM(head)
	}
	hasMark := encoding != ""
	text := headUnits(head, encoding, bomLength)
	start := 0
	for start < len(text) && isTextSpace(text[start]) {
		start++
	}
	window := text[start:min(len(text), start+textDetectBytes)]
	lower := lowerUnits(window)
	format := ""
	if len(window) > 0 && window[0] == '<' {
		if element, found := findFirstElement(window); found {
			if element.name == "workbook" {
				if isXlsxWorkbookPart(lower) {
					return detectedSource{}, readError(CodeUnsupported, xlsxWorkbookPart)
				}
				format = formatSpreadsheetML
			} else if element.name == "document" && unitsIndex(lower, odsOfficeNamespace, 0) != -1 {
				return detectedSource{}, readError(CodeUnsupported, flatODSMessage)
			} else if _, known := htmlElements[element.name]; known || element.doctype == "html" {
				format = formatHTML
			}
		} else if unitsIndex(lower, "urn:schemas-microsoft-com:office:spreadsheet", 0) != -1 {
			format = formatSpreadsheetML
		} else if unitsIndex(lower, "<table", 0) != -1 || unitsIndex(lower, "<html", 0) != -1 {
			format = formatHTML
		}
		if format == "" {
			return detectedSource{}, readError(CodeUnsupported, xmlNotSpreadsheetML)
		}
	} else if unitsIndex(lower, "<table", 0) != -1 || unitsIndex(lower, "<html", 0) != -1 {
		format = formatHTML
	}
	if format != "" {
		if !hasMark {
			var label string
			var declared bool
			if format == formatSpreadsheetML {
				label, declared = xmlDeclaredLabel(window)
			} else {
				label, declared = metaDeclaredLabel(window)
			}
			switch {
			case declared:
				var err error
				if encoding, err = declaredEncoding(label); err != nil {
					return detectedSource{}, err
				}
			case format == formatSpreadsheetML:
				encoding = encodingUTF8
			default:
				encoding = sniffedEncoding(head)
			}
		}
		return detectedSource{format: format, encoding: encoding, bomLength: bomLength}, nil
	}
	sniffed := text[:min(len(text), encodingSniffBytes)]
	lineEnd := unitsIndexUnit(sniffed, '\n', 0)
	line := sniffed
	if lineEnd != -1 {
		line = sniffed[:lineEnd]
	}
	if unitsIndexUnit(line, '\t', 0) != -1 && unitsIndexUnit(sniffed, 0, 0) == -1 {
		if !hasMark {
			encoding = sniffedEncoding(head)
		}
		return detectedSource{format: formatTSV, encoding: encoding, bomLength: bomLength}, nil
	}
	if (unitsIndexUnit(line, ',', 0) != -1 || unitsIndexUnit(line, ';', 0) != -1) && !hasControlUnits(line) {
		return detectedSource{}, readError(CodeUnsupported, csvNotice)
	}
	return detectedSource{}, readError(CodeNotZip, notWorkbookNotice)
}

func detectSource(head []byte, requested textEncoding) (detectedSource, error) {
	if len(head) >= 2 && head[0] == 'P' && head[1] == 'K' {
		return detectedSource{format: formatXLSX}, nil
	}
	if bytes.HasPrefix(head, compoundFileMagic) {
		return detectedSource{format: formatXLS}, nil
	}
	if startsWithOldBIFF(head) {
		return detectedSource{}, readError(CodeUnsupported, "The file is an Excel 2.x, 3.x or 4.x workbook. The reader opens .xlsx files and Excel 97-2003 .xls files (BIFF8). "+fixItMessage)
	}
	return textSource(head, requested)
}
