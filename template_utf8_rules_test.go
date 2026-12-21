package xlsx

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func expectScanText(t *testing.T, label string, data []byte, tail string, cuts ...int) {
	t.Helper()
	for index, err := range scanOutcomes(data, cuts...) {
		path := []string{"scanner", "rewriter"}[index]
		var failure *ReadError
		if !errors.As(err, &failure) || failure.Code != CodeBadXML || failure.Message != "p.xml"+tail {
			t.Errorf("%s %s: got %v, want BAD_XML %q", label, path, err, "p.xml"+tail)
		}
	}
}

func TestStrictCharacterRules(t *testing.T) {
	wrap := func(text string) []byte { return []byte("<a>" + text + "</a>") }
	failUTF8 := map[string]string{
		"overlong C0 AF":             "\xc0\xaf",
		"overlong C1 BF":             "\xc1\xbf",
		"overlong E0 80 AF":          "\xe0\x80\xaf",
		"overlong F0 80 80 AF":       "\xf0\x80\x80\xaf",
		"surrogate ED A0 80":         "\xed\xa0\x80",
		"surrogate ED BF BF":         "\xed\xbf\xbf",
		"above U+10FFFF F4 90 80 80": "\xf4\x90\x80\x80",
		"F5 byte":                    "\xf5\x80\x80\x80",
		"lone continuation":          "\x80",
		"lead without continuation":  "\xe6\x97 ",
		"0xFE":                       "\xfe",
	}
	for label, text := range failUTF8 {
		expectScanText(t, label, wrap(text), utf8Tail)
	}
	failCharacter := map[string]string{
		"NUL": "\x00", "SOH": "\x01", "BS": "\x08", "VT": "\x0b", "FF": "\x0c", "SO": "\x0e", "US": "\x1f",
		"U+FFFE": "\ufffe", "U+FFFF": "\uffff",
	}
	for label, text := range failCharacter {
		expectScanText(t, label, wrap(text), characterTail)
		expectScanText(t, label+" in attribute", []byte("<a b=\""+text+"\"/>"), characterTail)
		expectScanText(t, label+" in comment", wrap("<!--"+text+"-->"), characterTail)
	}
	passing := map[string]string{
		"tab LF CR": "\t\n\r", "DEL": "\x7f", "NEL": "\u0085", "C1 end": "\u009f", "e acute": "\u00e9",
		"CJK": "\u65e5\u672c", "emoji": emoji, "U+FFFD": "\ufffd", "U+10FFFF": "\U0010ffff", "U+D7FF": "\ud7ff", "U+E000": "\ue000",
		"later BOM": "x\ufeffy", "U+0800": "\u0800", "U+10000": "\U00010000",
	}
	for label, text := range passing {
		for index, err := range scanOutcomes(wrap(text)) {
			if err != nil {
				t.Errorf("%s path %d: %v", label, index, err)
			}
		}
	}
	for index, err := range scanOutcomes([]byte("\xef\xbb\xbf<a>x</a>")) {
		if err != nil {
			t.Errorf("BOM path %d: %v", index, err)
		}
	}
}

func TestStrictTruncatedSequenceAtTheEnd(t *testing.T) {
	for _, tail := range []string{"\xe6", "\xe6\x97", "\xf0\x9f\x98", "\xc3"} {
		expectScanText(t, "truncated", []byte("<a>x</a>"+tail), utf8Tail)
		expectScanText(t, "truncated split", []byte("<a>x</a>"+tail), utf8Tail, 8, 1)
	}
}

func TestStrictSplitAtEveryOffset(t *testing.T) {
	good := []byte("<a b=\"\u00e9\u65e5" + emoji + "\">\u00e9\u65e5\U0010ffff" + emoji + "</a>")
	for cut := 1; cut < len(good); cut++ {
		for _, cuts := range [][]int{{cut}, {cut, 1, 1, 1}, {cut, 2, 1}} {
			for index, err := range scanOutcomes(good, cuts...) {
				if err != nil {
					t.Errorf("good split %v path %d: %v", cuts, index, err)
				}
			}
		}
	}
	bad := map[string]string{
		"F4 90 80 80": "\xf4\x90\x80\x80", "ED A0 80": "\xed\xa0\x80", "C0 AF": "\xc0\xaf", "E6 97 41": "\xe6\x97A", "F0 9F 98 41": "\xf0\x9f\x98A",
	}
	for label, text := range bad {
		data := []byte("<a>x" + text + "y</a>")
		for cut := 1; cut < len(data); cut++ {
			expectScanText(t, label+" split "+strconv.Itoa(cut), data, utf8Tail, cut)
		}
	}
	nul := []byte("<a>x\xe6\x97\xa5\x00</a>")
	for cut := 1; cut < len(nul); cut++ {
		expectScanText(t, "NUL after a split character", nul, characterTail, cut)
	}
	fffe := []byte("<a>\xef\xbf\xbe</a>")
	for cut := 1; cut < len(fffe); cut++ {
		expectScanText(t, "U+FFFE split", fffe, characterTail, cut)
	}
}

func TestStrictFirstProblemInByteOrderWins(t *testing.T) {
	endTag := " is not valid XML: an end tag does not name the open element"
	cases := []struct {
		label string
		text  string
		tail  string
	}{
		{"control character before a wrong end tag", "<a>\x01</b>", characterTail},
		{"wrong end tag before a bad byte", "<a></b>\xff", endTag},
		{"bad byte before a control character", "<a>\xff\x01</a>", utf8Tail},
		{"control character before a bad byte", "<a>\x01\xff</a>", characterTail},
		{"wrong end tag before a control character", "<a></b>\x01", endTag},
		{"bad name before a bad byte", "<a><0/>\xff</a>", " is not valid XML: an element or attribute name is not valid"},
	}
	for _, item := range cases {
		expectScanText(t, item.label, []byte(item.text), item.tail)
		expectScanText(t, item.label+" split", []byte(item.text), item.tail, 3, 1)
	}
}

func TestStrictCharacterSplitOnTheReadBoundary(t *testing.T) {
	for _, item := range []struct {
		label  string
		middle string
		want   string
	}{
		{"valid emoji", emoji, ""},
		{"valid CJK", "\u65e5", ""},
		{"bad F4 90 80 80", "\xf4\x90\x80\x80", utf8Tail},
		{"bad ED A0 80", "\xed\xa0\x80", utf8Tail},
		{"bad E6 97 41", "\xe6\x97A", utf8Tail},
	} {
		for _, path := range []string{"scanner", "rewriter"} {
			lead := "<a>"
			data := []byte(lead + strings.Repeat("x", xmlBlockBytes-2-len(lead)) + item.middle + "</a>")
			if got := bytes.Index(data, []byte(item.middle)); got != xmlBlockBytes-2 {
				t.Fatalf("%s starts at %d, want %d", item.label, got, xmlBlockBytes-2)
			}
			reader := &cutReader{data: data}
			var err error
			if path == "scanner" {
				err = newStrictXMLScanner(noopScanHandler{}, "p.xml").scan(reader)
			} else {
				handler := &xmlRewriteHandler{
					open:  func([]byte, *xmlAttributes, *xmlTagEdit) error { return nil },
					close: func([]byte, *xmlTagEdit) error { return nil },
				}
				err = rewriteXMLStrict(reader, handler, "p.xml", io.Discard)
			}
			if len(reader.sizes) == 0 || reader.sizes[0] != xmlBlockBytes || item.want == "" && len(reader.sizes) < 2 {
				t.Fatalf("%s %s: read sizes %v, want the first read to be %d bytes", item.label, path, reader.sizes, xmlBlockBytes)
			}
			if item.want == "" {
				if err != nil {
					t.Errorf("%s %s: %v", item.label, path, err)
				}
				continue
			}
			expectBadXML(t, err, "p.xml"+item.want)
		}
	}
}

func TestTemplateOpensAndFillsAcrossTheReadBoundary(t *testing.T) {
	var offsets []int
	for _, centre := range []int{xmlMinFillBytes, xmlBlockBytes, 2 * xmlBlockBytes} {
		for offset := centre - 6; offset <= centre+2; offset++ {
			offsets = append(offsets, offset)
		}
	}
	for _, offset := range offsets {
		head := sheetOpenText + markerRowText + `<row r="2"><c r="A2" t="inlineStr"><is><t>`
		tail := `</t></is></c></row></sheetData></worksheet>`
		padding := strings.Repeat("x", offset-len(head))
		sheet := head + padding + emoji + tail
		if strings.Index(sheet, emoji) != offset {
			t.Fatalf("emoji at %d, want %d", strings.Index(sheet, emoji), offset)
		}
		fillAndReadBack(t, singleSheetPackage(t, sheet))
		bad := head + padding + "\xf4\x90\x80\x80" + tail
		_, err := tplOpen(t, singleSheetPackage(t, bad), TemplateOptions{})
		expectBadXML(t, err, malformedPart+utf8Tail)
	}
}

func TestTemplateSheetWithGoodAndBadCharacters(t *testing.T) {
	sheet := func(rows string) string { return sheetOpenText + rows + `</sheetData></worksheet>` }
	row := func(attributes, text string) string {
		return `<row r="1"` + attributes + `>` + tplInline("A1", "{{m}}") + tplInline("B1", text) + `</row>`
	}
	good := map[string]string{
		"accent":         row("", " \u00e9"),
		"CJK":            row("", " \u65e5\u672c"),
		"emoji":          row("", " "+emoji),
		"tab LF CR":      row("", " a\tb\n\rc"),
		"NEL and DEL":    row("", " \u0085\u007f"),
		"attribute name": row(" \u00e9=\"1\"", ""),
		"CJK attribute":  row(" \u65e5\u672c=\"1\"", ""),
	}
	for label, rows := range good {
		t.Run(label, func(t *testing.T) { fillAndReadBack(t, singleSheetPackage(t, sheet(rows))) })
	}
	bad := []struct {
		label string
		rows  string
		tail  string
	}{
		{"VT", row("", "\x0b"), characterTail},
		{"US", row("", "\x1f"), characterTail},
		{"U+FFFE", row("", "\ufffe"), characterTail},
		{"U+FFFF", row("", "\uffff"), characterTail},
		{"C0 AF", row("", "\xc0\xaf"), utf8Tail},
		{"ED A0 80", row("", "\xed\xa0\x80"), utf8Tail},
		{"F4 90 80 80", row("", "\xf4\x90\x80\x80"), utf8Tail},
		{"attribute name bytes", row(" cus\xcb\xb4\xa8\xff\xcbN\x85tomHeight=\"1\"", ""), utf8Tail},
		{"namespace value", row(" x=\"rel\x00\x01nships\"", ""), characterTail},
	}
	for _, item := range bad {
		t.Run("bad "+item.label, func(t *testing.T) {
			_, err := tplOpen(t, singleSheetPackage(t, sheet(item.rows)), TemplateOptions{})
			expectBadXML(t, err, malformedPart+item.tail)
		})
	}
}

func TestTemplateSheetEncodings(t *testing.T) {
	rows := `<row r="1">` + tplInline("A1", "{{m}}") + `</row></sheetData></worksheet>`
	body := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData>` + rows
	utf16 := func(bigEndian bool) string {
		out := []byte{0xff, 0xfe}
		if bigEndian {
			out = []byte{0xfe, 0xff}
		}
		for _, code := range []byte(body) {
			if bigEndian {
				out = append(out, 0, code)
			} else {
				out = append(out, code, 0)
			}
		}
		return string(out)
	}
	latin := `<?xml version="1.0" encoding="ISO-8859-1"?><worksheet xmlns="` + tplMainNS + `"><sheetData><row r="1">` + tplInline("A1", "{{m}}") + tplInline("B1", "caf\xe9") + `</row></sheetData></worksheet>`
	for label, text := range map[string]string{"UTF-16 LE": utf16(false), "UTF-16 BE": utf16(true), "ISO-8859-1 with E9": latin} {
		t.Run(label, func(t *testing.T) {
			_, err := tplOpen(t, singleSheetPackage(t, text), TemplateOptions{})
			if label == "ISO-8859-1 with E9" {
				expectBadXML(t, err, malformedPart+" is not valid XML: the XML declaration names an encoding that is not UTF-8")
				return
			}
			expectBadXML(t, err, malformedPart+utf8Tail)
		})
	}
	ascii := `<?xml version="1.0" encoding="ISO-8859-1"?><worksheet xmlns="` + tplMainNS + `"><sheetData>` + rows
	_, err := tplOpen(t, singleSheetPackage(t, ascii), TemplateOptions{})
	expectBadXML(t, err, malformedPart+" is not valid XML: the XML declaration names an encoding that is not UTF-8")
	fillAndReadBack(t, singleSheetPackage(t, "\xef\xbb\xbf"+body))
	later := sheetOpenText + `<row r="1">` + tplInline("A1", "{{m}}") + tplInline("B1", "a\ufeffb") + `</row></sheetData></worksheet>`
	fillAndReadBack(t, singleSheetPackage(t, later))
}

func TestTemplateSheetFirstProblemMessages(t *testing.T) {
	endTag := malformedPart + " is not valid XML: an end tag does not name the open element"
	cases := []struct {
		label string
		rows  string
		want  string
	}{
		{"control character before a wrong end tag", `<row r="1">` + "\x01" + `</c></row>`, malformedPart + characterTail},
		{"wrong end tag before 0xFF", `<row r="1"></c>` + "\xff" + `</row>`, endTag},
		{"wrong end tag before a control character", `<row r="1"></c>` + "\x01" + `</row>`, endTag},
		{"0xFF before a control character", `<row r="1">` + "\xff\x01" + `</row>`, malformedPart + utf8Tail},
		{"0xFF before a wrong end tag", `<row r="1">` + "\xff" + `</c></row>`, malformedPart + utf8Tail},
		{"control character before 0xFF", `<row r="1">` + "\x01\xff" + `</row>`, malformedPart + characterTail},
	}
	for _, item := range cases {
		t.Run(item.label, func(t *testing.T) {
			sheet := sheetOpenText + item.rows + `</sheetData></worksheet>`
			_, err := tplOpen(t, singleSheetPackage(t, sheet), TemplateOptions{})
			expectBadXML(t, err, item.want)
		})
	}
}

func TestTemplateTruncatedSequenceBeatsEndOfPartErrors(t *testing.T) {
	for label, sheet := range map[string]string{
		"elements not closed": sheetOpenText + markerRowText + "\xe6\x97",
		"no sheet data end":   `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><dimension ref="A1"/></worksheet>` + "\xe6",
	} {
		t.Run(label, func(t *testing.T) {
			_, err := tplOpen(t, singleSheetPackage(t, sheet), TemplateOptions{})
			expectBadXML(t, err, malformedPart+utf8Tail)
		})
	}
}

func TestSavedMutatedSheetGivesTheBytesText(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "template-fuzz", "badxml-fuzz-mutated-sheet-c72ea44ee5cf8aa2.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = OpenTemplateReader(bytes.NewReader(data), int64(len(data)), TemplateOptions{})
	expectBadXML(t, err, malformedPart+utf8Tail)
}

func referenceCharacterProblem(data []byte) string {
	for position := 0; position < len(data); {
		code, size := utf8.DecodeRune(data[position:])
		if code == utf8.RuneError && size <= 1 {
			return notUTF8Message
		}
		if code < 0x20 && code != '\t' && code != '\n' && code != '\r' || code == 0xfffe || code == 0xffff {
			return badCharacterMessage
		}
		position += size
	}
	return ""
}

func TestCharacterCheckerMatchesTheReference(t *testing.T) {
	state := uint64(0x9e3779b97f4a7c15)
	next := func() uint64 {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		return state
	}
	alphabet := []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaabc xyz<>\t\n\r\x00\x01\x1f\x7f\x80\xbf\xc2\xe6\x97\xa5\xef\xbf\xbe\xed\xa0\xf0\x9f\x98\x80\xf4\x90")
	for round := 0; round < 20000; round++ {
		data := make([]byte, int(next()%150))
		for index := range data {
			data[index] = alphabet[next()%uint64(len(alphabet))]
		}
		want := referenceCharacterProblem(data)
		var checker xmlCharChecker
		got := ""
		for rest := data; len(rest) > 0 && got == ""; {
			cut := 1 + int(next()%uint64(len(rest)))
			got, _ = checker.feed(rest[:cut])
			rest = rest[cut:]
		}
		if got == "" {
			got = checker.finish()
		}
		if got != want {
			t.Fatalf("%q: got %q, want %q", data, got, want)
		}
	}
}
