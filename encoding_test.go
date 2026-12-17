package xlsx

import (
	"bytes"
	"strings"
	"testing"
)

func shiftJISTable(rows int) []byte {
	var table bytes.Buffer
	table.WriteString("<table>")
	for index := 0; index < rows; index++ {
		table.WriteString("<tr><td>\x93\xfa\x96\x7b\x8c\xea</td><td>x</td></tr>")
	}
	table.WriteString("</table>")
	return table.Bytes()
}

func TestAnUnknownEncodingLabelFailsAtOnce(t *testing.T) {
	data := shiftJISTable(1)
	for _, label := range []string{"", "nope", "iso-2022-jp", "utf-32", "replacement", "x-user-defined"} {
		_, err := OpenWorkbookReader(bytes.NewReader(data), int64(len(data)), WithEncoding(label))
		if err == nil || !strings.HasPrefix(err.Error(), "xlsx: Encoding must be one of: utf-8, utf-16le, utf-16be, windows-1252") {
			t.Errorf("%q: %v", label, err)
		}
		if _, err := OpenWorkbookStream(bytes.NewReader(data), WithEncoding(label)); err == nil {
			t.Errorf("%q: stream opened", label)
		}
		var output bytes.Buffer
		if _, err := XlsxToCSV(bytes.NewReader(data), &output, XlsxToCSVOptions{Open: []OpenOption{WithEncoding(label)}}); err == nil {
			t.Errorf("%q: converted", label)
		}
		if _, err := CSVToXlsx(strings.NewReader("a\n"), &output, CSVToXlsxOptions{Encoding: label}); label != "" && err == nil {
			t.Errorf("%q: CSV converted", label)
		}
	}
}

func TestEncodingLabelsAreCaseAndSpaceInsensitive(t *testing.T) {
	data := shiftJISTable(1)
	for _, label := range []string{"shift_jis", " SJIS ", "Windows-31J", "cp932", "MS932"} {
		var output bytes.Buffer
		if _, err := XlsxToCSV(bytes.NewReader(data), &output, XlsxToCSVOptions{Open: []OpenOption{WithEncoding(label)}, EOL: "\n"}); err != nil {
			t.Fatalf("%q: %v", label, err)
		}
		if output.String() != "日本語,x\n" {
			t.Errorf("%q: %q", label, output.String())
		}
	}
}

func TestTheOptionBeatsTheDeclarationAndTheByteOrderMarkBeatsTheOption(t *testing.T) {
	declared := []byte("<meta charset=windows-1251><table><tr><td>\x93\xfa\x96\x7b</td></tr></table>")
	var output bytes.Buffer
	if _, err := XlsxToCSV(bytes.NewReader(declared), &output, XlsxToCSVOptions{Open: []OpenOption{WithEncoding("shift_jis")}, EOL: "\n"}); err != nil {
		t.Fatal(err)
	}
	if output.String() != "日本\n" {
		t.Errorf("option: %q", output.String())
	}
	output.Reset()
	marked := append([]byte("\xef\xbb\xbf"), "<table><tr><td>é€</td></tr></table>"...)
	if _, err := XlsxToCSV(bytes.NewReader(marked), &output, XlsxToCSVOptions{Open: []OpenOption{WithEncoding("shift_jis")}, EOL: "\n"}); err != nil {
		t.Fatal(err)
	}
	if output.String() != "é€\n" {
		t.Errorf("byte order mark: %q", output.String())
	}
}

func TestUnsupportedDeclarationsListTheSupportedEncodings(t *testing.T) {
	for _, label := range []string{"utf-32", "iso-2022-jp", "hz-gb-2312"} {
		data := []byte("<meta charset=" + label + "><table><tr><td>a</td></tr></table>")
		expectFailureCode(t, data, CodeUnsupported, "all the WHATWG single-byte encodings (for example windows-1252 and ISO-8859-2), Shift_JIS, EUC-JP, GBK, GB18030, Big5 and EUC-KR text", ReadOptions{})
	}
}

func TestMultiByteTranscodingLeavesNoTemporaryFile(t *testing.T) {
	directory := isolateTemporaryDirectory(t)
	data := shiftJISTable(60000)
	if len(data) <= transcodeMemoryBytes {
		t.Fatalf("%d bytes do not reach the temporary file", len(data))
	}
	workbook, err := OpenWorkbookReader(bytes.NewReader(data), int64(len(data)), WithEncoding("shift_jis"))
	if err != nil {
		t.Fatal(err)
	}
	if names := temporaryFiles(t, directory); len(names) != 1 {
		t.Errorf("an open workbook holds %v", names)
	}
	if err := readEverySheet(workbook, ReadOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := workbook.Close(); err != nil {
		t.Fatal(err)
	}
	if names := temporaryFiles(t, directory); len(names) != 0 {
		t.Errorf("temporary files left after Close: %v", names)
	}
	for _, limit := range []int64{1000, int64(len(data)) + 1000} {
		_, err := OpenWorkbookReader(bytes.NewReader(data), int64(len(data)), WithEncoding("shift_jis"), WithMaxUncompressedBytes(limit))
		if limit < int64(len(data)) && err == nil {
			t.Errorf("limit %d: no error", limit)
		}
		if names := temporaryFiles(t, directory); len(names) != 0 && err != nil {
			t.Errorf("limit %d: temporary files left after an error: %v", limit, names)
		}
	}
}

func TestSingleByteTextNeedsNoTemporaryFile(t *testing.T) {
	directory := isolateTemporaryDirectory(t)
	data := []byte("<table>" + strings.Repeat("<tr><td>\xcf\xf0\xe8\xe2\xe5\xf2</td></tr>", 40000) + "</table>")
	workbook, err := OpenWorkbookReader(bytes.NewReader(data), int64(len(data)), WithEncoding("windows-1251"))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	if names := temporaryFiles(t, directory); len(names) != 0 {
		t.Errorf("single-byte text made %v", names)
	}
}
