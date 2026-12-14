package xlsx

import (
	"bytes"
	"encoding/binary"
)

const (
	detectBytes   = 512
	fixItMessage  = "Open the file in Excel and save it as .xlsx."
	notBookNotice = "The file is not a zip file or an .xls file. An .xlsx file is a zip file."
)

const (
	formatXLSX = "xlsx"
	formatXLS  = "xls"
)

var compoundFileMagic = []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}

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

func isSpaceByte(character byte) bool {
	return character == 0x20 || character == 0x09 || character == 0x0a || character == 0x0d
}

func asciiLower(data []byte) []byte {
	lowered := make([]byte, len(data))
	for index, character := range data {
		if character >= 'A' && character <= 'Z' {
			character |= 32
		}
		lowered[index] = character
	}
	return lowered
}

const (
	textNone = iota
	textHTML
	textSpreadsheetML
	textXML
)

func textKind(head []byte) int {
	index := 0
	if bytes.HasPrefix(head, []byte{0xef, 0xbb, 0xbf}) {
		index = 3
	}
	for index < len(head) && isSpaceByte(head[index]) {
		index++
	}
	if index >= len(head) || head[index] != '<' {
		return textNone
	}
	text := asciiLower(head)
	for _, marker := range []string{"urn:schemas-microsoft-com:office:spreadsheet", "<workbook", "mso-application"} {
		if bytes.Contains(text, []byte(marker)) {
			return textSpreadsheetML
		}
	}
	for _, marker := range []string{"<html", "<!doctype html", "<table", "<body", "<head"} {
		if bytes.Contains(text, []byte(marker)) {
			return textHTML
		}
	}
	return textXML
}

func detectFormat(head []byte) (string, error) {
	if len(head) >= 2 && head[0] == 'P' && head[1] == 'K' {
		return formatXLSX, nil
	}
	if bytes.HasPrefix(head, compoundFileMagic) {
		return formatXLS, nil
	}
	if startsWithOldBIFF(head) {
		return "", readError(CodeUnsupported, "The file is an Excel 2.x, 3.x or 4.x workbook. The reader opens .xlsx files and Excel 97-2003 .xls files (BIFF8). "+fixItMessage)
	}
	switch textKind(head) {
	case textHTML:
		return "", readError(CodeUnsupported, "The file is an HTML table, not an Excel file. Some programs save HTML with an .xls name. "+fixItMessage)
	case textSpreadsheetML:
		return "", readError(CodeUnsupported, "The file is a SpreadsheetML 2003 file (XML), not an Excel file. Some programs save it with an .xls name. "+fixItMessage)
	case textXML:
		return "", readError(CodeUnsupported, "The file is an HTML or XML file, not an Excel file. Some programs save HTML or XML with an .xls name. "+fixItMessage)
	}
	return "", readError(CodeNotZip, notBookNotice)
}
