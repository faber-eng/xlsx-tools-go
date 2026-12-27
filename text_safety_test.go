package xlsx

import (
	"bytes"
	"fmt"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSpreadsheetMLDoctypeFailsBeforeAnyEntity(t *testing.T) {
	var doctype strings.Builder
	doctype.WriteString(`<!DOCTYPE lolz [<!ENTITY lol "lol">`)
	for level := 1; level <= 9; level++ {
		previous := "lol"
		if level > 1 {
			previous = fmt.Sprintf("&lol%d;", level-1)
		}
		fmt.Fprintf(&doctype, `<!ENTITY lol%d "%s">`, level, strings.Repeat(previous, 10))
	}
	doctype.WriteString("]>")
	file := []byte(`<?xml version="1.0"?>` + doctype.String() + spreadsheetMLHead[len(`<?xml version="1.0"?>`):] +
		smlWorksheet(`<Row>`+smlCell("String", "&lol9;")+`</Row>`) + spreadsheetMLTail)
	before := heapAfterGC()
	started := time.Now()
	failure := textFailure(t, file, ReadOptions{})
	elapsed := time.Since(started)
	growth := int64(heapAfterGC()) - int64(before)
	if failure.Code != CodeBadXML || !strings.Contains(failure.Message, "DOCTYPE or entity declaration is not allowed") {
		t.Errorf("got %s %q", failure.Code, failure.Message)
	}
	if elapsed > 100*time.Millisecond || growth > 4<<20 {
		t.Errorf("took %v and the heap grew by %d bytes", elapsed, growth)
	}
}

func TestHTMLEntityDeclarationsStayLiteralText(t *testing.T) {
	file := []byte(`<!DOCTYPE lolz [<!ENTITY lol9 "lol lol lol"><!ENTITY lol8 "&lol9;&lol9;">]><table><tr><td>&lol9; &lol8;</td></tr></table>`)
	values := textValues(t, file, ReadOptions{})
	if len(values) != 1 || values[0][0] != "&lol9; &lol8;" {
		t.Errorf("got %v", values)
	}
}

func TestExternalReferencesOpenNoFileAndNoSocket(t *testing.T) {
	var connections atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		connections.Add(1)
		writer.Write([]byte("x"))
	}))
	defer server.Close()
	canary := filepath.Join(t.TempDir(), "canary-secret.txt")
	if err := os.WriteFile(canary, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	slash := filepath.ToSlash(canary)
	head := spreadsheetMLHead[len(`<?xml version="1.0"?>`):]
	for _, target := range []string{"file:///" + slash, server.URL + "/x", canary} {
		file := []byte(`<?xml version="1.0"?><!DOCTYPE x [<!ENTITY xxe SYSTEM "` + target + `">]>` + head +
			smlWorksheet(`<Row>`+smlCell("String", "&xxe;")+`</Row>`) + spreadsheetMLTail)
		if failure := textFailure(t, file, ReadOptions{}); failure.Code != CodeBadXML {
			t.Errorf("%s: got %s", target, failure.Code)
		}
	}
	plain := spreadsheetML(smlWorksheet(`<Row>`+smlCell("String", "&xxe;")+`</Row>`), "")
	if failure := textFailure(t, plain, ReadOptions{}); failure.Code != CodeBadXML {
		t.Errorf("no DOCTYPE: got %s", failure.Code)
	}
	html := fmt.Sprintf(`<!DOCTYPE html SYSTEM "%[1]s/dtd"><html><head><link rel=stylesheet href="%[1]s/s.css"><link rel=stylesheet href="file:///%[2]s">`+
		`<script src="%[1]s/a.js"></script></head><body><iframe src="file:///%[2]s"></iframe><img src="%[1]s/i.png">`+
		`<table background="%[1]s/b.png"><tr><td class="x"><img src="file:///%[2]s">cell</td></tr></table></body></html>`, server.URL, slash)
	values := textValues(t, []byte(html), ReadOptions{})
	if len(values) != 1 || len(values[0]) != 1 || values[0][0] != "cell" {
		t.Errorf("got %v", values)
	}
	if connections.Load() != 0 {
		t.Errorf("the reader made %d connections", connections.Load())
	}
}

func TestTextParsersImportNoFileOrNetworkModules(t *testing.T) {
	forbidden := map[string]bool{
		"net": true, "net/http": true, "net/url": true, "os/exec": true, "syscall": true, "plugin": true, "crypto/tls": true,
		"net/http/httputil": true, "net/rpc": true, "net/smtp": true, "net/textproto": true,
	}
	parsers := []string{
		"xmlscanner.go", "htmltokenizer.go", "htmlentities.go", "htmlnumberformats.go", "htmltablerows.go", "htmlreader.go",
		"spreadsheetml.go", "tsvreader.go", "textcelltyping.go", "textencoding.go", "sourcedetect.go", "csvparser.go",
	}
	for _, name := range parsers {
		parsed, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range parsed.Imports {
			path, _ := strconv.Unquote(spec.Path.Value)
			if forbidden[path] || path == "os" {
				t.Errorf("%s imports %s", name, path)
			}
		}
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), entry.Name(), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range parsed.Imports {
			if path, _ := strconv.Unquote(spec.Path.Value); forbidden[path] {
				t.Errorf("%s imports %s", entry.Name(), path)
			}
		}
	}
}

func TestSpreadsheetMLUnknownReference(t *testing.T) {
	file := spreadsheetML(smlWorksheet(`<Row>`+smlCell("String", "&nosuch;")+`</Row>`), "")
	expectFailureCode(t, file, CodeBadXML, "reference &nosuch;", ReadOptions{})
}

func TestSpreadsheetMLNumericReferences(t *testing.T) {
	for _, reference := range []string{"&#0;", "&#x0;", "&#xD800;", "&#55296;", "&#xDFFF;", "&#x110000;"} {
		file := spreadsheetML(smlWorksheet(`<Row>`+smlCell("String", reference)+`</Row>`), "")
		expectFailureCode(t, file, CodeBadXML, "is not allowed", ReadOptions{})
	}
	file := spreadsheetML(smlWorksheet(`<Row>`+smlCell("String", "&#x10FFFF;&#xD7FF;&#xE000;&#xD83D;&#xDE00;")+`</Row>`), "")
	values := textValues(t, file, ReadOptions{})
	if len(values) != 1 || values[0][0] != "\U0010FFFF퟿\U0001F600" {
		t.Errorf("got %q", values)
	}
}

func TestSpreadsheetMLDepth(t *testing.T) {
	levels := func(depth int) []byte {
		return []byte(spreadsheetMLHead + strings.Repeat("<x>", depth) + strings.Repeat("</x>", depth) + `<Worksheet ss:Name="a"><Table/></Worksheet>` + spreadsheetMLTail)
	}
	if err := readAllSheets(levels(255), ReadOptions{}); err != nil {
		t.Errorf("255 levels: %v", err)
	}
	expectFailureCode(t, levels(256), CodeLimit, "nested more than 256 levels deep", ReadOptions{})
}

func TestHTMLNestedTables(t *testing.T) {
	nested := func(depth int) []byte {
		return []byte(strings.Repeat("<table><tr><td>", depth) + "x" + strings.Repeat("</td></tr></table>", depth))
	}
	workbook, err := openText(t, nested(16))
	if err != nil {
		t.Fatal(err)
	}
	if len(workbook.Sheets()) != 16 {
		t.Errorf("%d sheets", len(workbook.Sheets()))
	}
	workbook.Close()
	expectFailureCode(t, nested(17), CodeLimit, "nested more than 16 levels deep", ReadOptions{})
}

func TestHTMLNestedTablesReadEachByteAtMostSeventeenTimes(t *testing.T) {
	file := []byte(strings.Repeat("<table><tr><td>", 16) + strings.Repeat("x", 50000) + strings.Repeat("</td></tr></table>", 16))
	if err := readAllSheets(file, ReadOptions{}, WithMaxUncompressedBytes(int64(len(file))*17)); err != nil {
		t.Errorf("limit of 17 reads: %v", err)
	}
	expectFailureCode(t, file, CodeLimit, "MaxUncompressedBytes", ReadOptions{}, WithMaxUncompressedBytes(int64(len(file))*3))
}

func TestHugeTokensFail(t *testing.T) {
	huge := strings.Repeat("x", 2*1048576)
	expectFailureCode(t, spreadsheetML(`<Worksheet ss:Name="`+huge+`"><Table/></Worksheet>`, ""), CodeLimit, "a tag, a text or a comment longer than 1048576 characters", ReadOptions{})
	expectFailureCode(t, spreadsheetML(`<Worksheet ss:Name="`+strings.Repeat("x", 2000)+`"><Table/></Worksheet>`, ""), CodeLimit, "sheet name is longer than 1024 characters", ReadOptions{})
	expectFailureCode(t, htmlTable(`<tr><td title="`+huge+`">a</td></tr>`), CodeLimit, "<td> tag is longer than 1048576 bytes", ReadOptions{})
	expectFailureCode(t, htmlTable(`<tr><td>`+huge+`</td></tr>`), CodeLimit, "A cell text is longer than 1048576", ReadOptions{})
	cell := strings.Repeat("a<B>b</B>", 600000)
	expectFailureCode(t, spreadsheetML(smlWorksheet(`<Row><Cell><Data ss:Type="String">`+cell+`</Data></Cell></Row>`), ""), CodeLimit, "A cell text is longer than 1048576", ReadOptions{})
}

func TestHTMLAttributeLimit(t *testing.T) {
	attributes := func(count int) string {
		var builder strings.Builder
		for index := 0; index < count; index++ {
			fmt.Fprintf(&builder, " a%d=1", index)
		}
		return builder.String()
	}
	expectFailureCode(t, htmlTable(`<tr><td`+attributes(257)+`>a</td></tr>`), CodeLimit, "more than 256 attributes", ReadOptions{})
	values := textValues(t, htmlTable(`<tr><td`+attributes(256)+`>a</td></tr>`), ReadOptions{})
	if len(values) != 1 || values[0][0] != "a" {
		t.Errorf("got %v", values)
	}
}

func timedRead(t *testing.T, data []byte) (time.Duration, [][]any) {
	t.Helper()
	started := time.Now()
	values := textValues(t, data, ReadOptions{})
	return time.Since(started), values
}

func TestHTMLCellWithManySpacesReadsInLinearTime(t *testing.T) {
	make := func(count int) []byte {
		return []byte("<table><tr><td>" + strings.Repeat("a ", count) + "</td></tr></table>")
	}
	small, _ := timedRead(t, make(50000))
	large, values := timedRead(t, make(499999))
	if got := values[0][0].(string); len(got) != 999997 {
		t.Errorf("length %d", len(got))
	}
	if large > max(20*small, time.Second) {
		t.Errorf("%v against %v", large, small)
	}
	lines, _ := timedRead(t, []byte("<table><tr><td>"+strings.Repeat("a<br>", 200000)+"</td></tr></table>"))
	if lines > 2*time.Second {
		t.Errorf("line breaks took %v", lines)
	}
}

func TestHTMLStyleParsingIsLinear(t *testing.T) {
	attribute := htmlTable(`<tr><td style="` + strings.Repeat(";", 1000000) + `">a</td><td style="` + strings.Repeat("a:b;", 250000) + `">b</td></tr>`)
	elapsed, values := timedRead(t, attribute)
	if len(values) != 1 || len(values[0]) != 2 || elapsed > 2*time.Second {
		t.Errorf("%v %v", values, elapsed)
	}
	element := []byte("<style>" + strings.Repeat("a{b:c}", 150000) + "</style><table><tr><td>a</td></tr></table>")
	elapsed, values = timedRead(t, element)
	if len(values) != 1 || values[0][0] != "a" || elapsed > 2*time.Second {
		t.Errorf("%v %v", values, elapsed)
	}
}

func TestHTMLClassesPastTheLimitGiveNoHintAndNoError(t *testing.T) {
	var css strings.Builder
	for index := 0; index < 4200; index++ {
		fmt.Fprintf(&css, `.c%d{mso-number-format:"\@"}`, index)
	}
	file := []byte("<style>" + css.String() + "</style><table><tr><td class=c0>12</td><td class=c4199>34</td></tr></table>")
	values := textValues(t, file, ReadOptions{})
	if len(values) != 1 || values[0][0] != "12" || values[0][1] != 34.0 {
		t.Errorf("got %v", values)
	}
}

func TestHTMLAmpersandsReadInLinearTime(t *testing.T) {
	file := htmlTable("<tr><td>" + strings.Repeat("&a", 500000) + `</td><td title="` + strings.Repeat("&", 500000) + `">` + strings.Repeat("&#", 100000) + "</td></tr>")
	elapsed, values := timedRead(t, file)
	if len(values[0][0].(string)) != 1000000 || elapsed > 2*time.Second {
		t.Errorf("%d characters in %v", len(values[0][0].(string)), elapsed)
	}
}

func TestHTMLAMillionCellsInOneRowFailAtTheColumnLimit(t *testing.T) {
	expectFailureCode(t, htmlTable("<tr>"+strings.Repeat("<td>1</td>", 1000000)+"</tr>"), CodeLimit, "Row 1 has more than 16384 cells", ReadOptions{})
}

func TestHTMLCellAfterAWideRowspanFails(t *testing.T) {
	var first strings.Builder
	for index := 0; index < 16; index++ {
		first.WriteString("<td colspan=1000 rowspan=3>a</td>")
	}
	first.WriteString("<td colspan=384 rowspan=3>b</td>")
	expectFailureCode(t, htmlTable("<tr>"+first.String()+"</tr><tr><td>x</td></tr>"), CodeLimit, "Row 2 has more than 16384 cells", ReadOptions{})
}

func TestSheetCountLimits(t *testing.T) {
	tables := func(count int) []byte {
		return []byte(strings.Repeat("<table><tr><td>1</td></tr></table>", count))
	}
	workbook, err := openText(t, tables(4096))
	if err != nil || len(workbook.Sheets()) != 4096 {
		t.Fatalf("4,096 tables: %v", err)
	}
	workbook.Close()
	expectFailureCode(t, tables(4097), CodeLimit, "more than 4096 sheets", ReadOptions{})
	sheets := func(count int) []byte {
		return spreadsheetML(strings.Repeat(`<Worksheet ss:Name="s"><Table/></Worksheet>`, count), "")
	}
	workbook, err = openText(t, sheets(4096))
	if err != nil || len(workbook.Sheets()) != 4096 {
		t.Fatalf("4,096 worksheets: %v", err)
	}
	workbook.Close()
	expectFailureCode(t, sheets(4097), CodeLimit, "more than 4096 sheets", ReadOptions{})
}

func TestSpreadsheetMLStyleLimits(t *testing.T) {
	styles := func(count int) []byte {
		var builder strings.Builder
		builder.WriteString("<Styles>")
		for index := 0; index < count; index++ {
			fmt.Fprintf(&builder, `<Style ss:ID="s%d"/>`, index)
		}
		builder.WriteString("</Styles>")
		return spreadsheetML(smlWorksheet(`<Row>`+smlCell("Number", "1")+`</Row>`), builder.String())
	}
	if values := textValues(t, styles(65536), ReadOptions{}); len(values) != 1 || values[0][0] != 1.0 {
		t.Errorf("65,536 styles: %v", values)
	}
	expectFailureCode(t, styles(65537), CodeLimit, "more than 65536 styles", ReadOptions{})
}

func TestSpreadsheetMLStyleParents(t *testing.T) {
	loop := `<Styles><Style ss:ID="a" ss:Parent="b"/><Style ss:ID="b" ss:Parent="a"/><Style ss:ID="c" ss:Parent="c"/></Styles>`
	file := spreadsheetML(smlWorksheet(`<Row><Cell ss:StyleID="a"><Data ss:Type="Number">44270</Data></Cell><Cell ss:StyleID="c"><Data ss:Type="Number">1</Data></Cell></Row>`), loop)
	started := time.Now()
	values := textValues(t, file, utcOptions)
	if time.Since(started) > time.Second || values[0][0] != 44270.0 || values[0][1] != 1.0 {
		t.Errorf("got %v", values)
	}
	var chain strings.Builder
	chain.WriteString(`<Styles><Style ss:ID="s0"><NumberFormat ss:Format="Short Date"/></Style>`)
	for index := 1; index <= 17; index++ {
		fmt.Fprintf(&chain, `<Style ss:ID="s%d" ss:Parent="s%d"/>`, index, index-1)
	}
	chain.WriteString("</Styles>")
	file = spreadsheetML(smlWorksheet(`<Row><Cell ss:StyleID="s16"><Data ss:Type="Number">44270</Data></Cell><Cell ss:StyleID="s17"><Data ss:Type="Number">44270</Data></Cell></Row>`), chain.String())
	values = textValues(t, file, utcOptions)
	if date, ok := values[0][0].(time.Time); !ok || !date.Equal(time.Date(2021, 3, 15, 0, 0, 0, 0, time.UTC)) || values[0][1] != 44270.0 {
		t.Errorf("got %v", values)
	}
}

func TestSpreadsheetMLNULAndCutFiles(t *testing.T) {
	file := []byte(spreadsheetMLHead + `<Worksheet ss:Name="a"><Table><Row><Cell><Data ss:Type="String">a` + "\x00" + `b</Data></Cell></Row></Table></Worksheet>` + spreadsheetMLTail)
	failure := textFailure(t, file, ReadOptions{})
	if failure.Code != CodeBadXML || failure.Message != "The file is not valid XML: it has a NUL character." {
		t.Errorf("got %s %q", failure.Code, failure.Message)
	}
	full := spreadsheetML(smlWorksheet(`<Row>`+smlCell("String", "a")+`</Row>`), "")
	for _, cut := range []int{len(full) - 1, len(full) - 12, len(full) - 40, 200} {
		if failure := textFailure(t, full[:cut], ReadOptions{}); failure.Code != CodeBadXML {
			t.Errorf("cut at %d: got %s", cut, failure.Code)
		}
	}
	expectFailureCode(t, []byte(spreadsheetMLHead+`<Worksheet ss:Name="a"><Table><Row>`), CodeBadXML, "", ReadOptions{})
}

func TestSpreadsheetMLIndexLimits(t *testing.T) {
	file := spreadsheetML(smlWorksheet(`<Row><Cell ss:Index="16384"><Data ss:Type="Number">1</Data></Cell></Row>`), "")
	if values := textValues(t, file, ReadOptions{}); len(values[0]) != 16384 {
		t.Errorf("%d slots", len(values[0]))
	}
	expectFailureCode(t, spreadsheetML(smlWorksheet(`<Row><Cell ss:Index="16385"><Data ss:Type="Number">1</Data></Cell></Row>`), ""), CodeLimit, "Row 1 has more than 16384 cells", ReadOptions{})
	rows := textRows(t, spreadsheetML(smlWorksheet(`<Row ss:Index="1048576">`+smlCell("Number", "1")+`</Row>`), ""), ReadOptions{})
	if rows[0].Number != 1048576 {
		t.Errorf("row %d", rows[0].Number)
	}
	expectFailureCode(t, spreadsheetML(smlWorksheet(`<Row ss:Index="1048577">`+smlCell("Number", "1")+`</Row>`), ""), CodeBadValue, "row past the Excel limit of 1048576 rows", ReadOptions{})
	expectFailureCode(t, spreadsheetML(smlWorksheet(`<Row ss:Index="1048000" ss:Span="2000">`+smlCell("Number", "1")+`</Row>`), ""), CodeBadValue, "", ReadOptions{})
}

func TestSpreadsheetMLReadsEachByteTwiceForAllSheets(t *testing.T) {
	var sheets strings.Builder
	for index := 0; index < 4096; index++ {
		fmt.Fprintf(&sheets, `<Worksheet ss:Name="s%d"><Table><Row>%s</Row></Table></Worksheet>`, index, smlCell("String", fmt.Sprintf("cell %d", index)))
	}
	file := spreadsheetML(sheets.String(), "")
	if err := readAllSheets(file, ReadOptions{}, WithMaxUncompressedBytes(int64(len(file))*2)); err != nil {
		t.Errorf("two passes: %v", err)
	}
	expectFailureCode(t, file, CodeLimit, "MaxUncompressedBytes", ReadOptions{}, WithMaxUncompressedBytes(int64(len(file))))
}

func TestHTMLReadsManyTablesInLinearTime(t *testing.T) {
	make := func(count int) []byte {
		return []byte(strings.Repeat("<table>"+strings.Repeat("<tr><td>cell</td><td>12</td></tr>", 20)+"</table>", count))
	}
	readAll := func(file []byte) (int, time.Duration) {
		started := time.Now()
		workbook, err := openText(t, file)
		if err != nil {
			t.Fatal(err)
		}
		defer workbook.Close()
		count := 0
		for _, sheet := range workbook.Sheets() {
			for _, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(sheet.Index)}) {
				if err != nil {
					t.Fatal(err)
				}
				count++
			}
		}
		return count, time.Since(started)
	}
	readAll(make(256))
	smallRows, small := readAll(make(1024))
	largeRows, large := readAll(make(4096))
	if smallRows != 1024*20 || largeRows != 4096*20 {
		t.Fatalf("%d and %d rows", smallRows, largeRows)
	}
	if large > max(8*small, 400*time.Millisecond) {
		t.Errorf("%v against %v", large, small)
	}
}

func TestMaxUncompressedBytesCountsEveryPass(t *testing.T) {
	html := htmlTable(strings.Repeat("<tr><td>a</td></tr>", 100))
	workbook, err := openText(t, html, WithMaxUncompressedBytes(int64(len(html))*2+10))
	if err != nil {
		t.Fatal(err)
	}
	read := func() (int, error) {
		rows := 0
		for _, err := range workbook.Rows(ReadOptions{}) {
			if err != nil {
				return rows, err
			}
			rows++
		}
		return rows, nil
	}
	if rows, err := read(); err != nil || rows != 100 {
		t.Fatalf("first read: %d %v", rows, err)
	}
	if _, err := read(); err == nil || !strings.Contains(err.Error(), "MaxUncompressedBytes") {
		t.Errorf("second read: %v", err)
	}
	workbook.Close()
	expectFailureCode(t, html, CodeLimit, "", ReadOptions{}, WithMaxUncompressedBytes(int64(len(html))-1))
	tsv := []byte(strings.Repeat("a\tb\n", 1000))
	expectFailureCode(t, tsv, CodeLimit, "", ReadOptions{}, WithMaxUncompressedBytes(int64(len(tsv))-1))
	if values := textValues(t, tsv, ReadOptions{}, WithMaxUncompressedBytes(int64(len(tsv)))); len(values) != 1000 {
		t.Errorf("%d rows", len(values))
	}
}

func utf16File(text string, bigEndian bool) []byte {
	var output []byte
	if bigEndian {
		output = []byte{0xfe, 0xff}
	} else {
		output = []byte{0xff, 0xfe}
	}
	for _, unit := range stringUnits(text) {
		if bigEndian {
			output = append(output, byte(unit>>8), byte(unit))
		} else {
			output = append(output, byte(unit), byte(unit>>8))
		}
	}
	return output
}

func stringUnits(text string) []uint16 {
	var units []uint16
	for _, character := range text {
		if character >= 0x10000 {
			character -= 0x10000
			units = append(units, uint16(0xd800+(character>>10)), uint16(0xdc00+(character&0x3ff)))
		} else {
			units = append(units, uint16(character))
		}
	}
	return units
}

func TestMaxUncompressedBytesCountsTheUTF16Pass(t *testing.T) {
	file := utf16File("<table><tr><td>a</td></tr></table>", false)
	expectFailureCode(t, file, CodeLimit, "", ReadOptions{}, WithMaxUncompressedBytes(int64(len(file))-3))
	if values := textValues(t, file, ReadOptions{}, WithMaxUncompressedBytes(int64(len(file))*3)); len(values) != 1 || values[0][0] != "a" {
		t.Errorf("got %v", values)
	}
}

func TestMaxSourceBytesStopsATextStream(t *testing.T) {
	directory := isolateTemporaryDirectory(t)
	chunk := []byte(strings.Repeat("a\tb\n", 1000))
	_, err := OpenWorkbookStream(&chunkReader{data: bytes.Repeat(chunk, 3), size: 777}, WithMaxSourceBytes(int64(len(chunk))*2))
	if err == nil || !strings.Contains(err.Error(), "MaxSourceBytes") {
		t.Errorf("got %v", err)
	}
	if names := temporaryFiles(t, directory); len(names) != 0 {
		t.Errorf("temporary files left: %v", names)
	}
	expectFailureCode(t, chunk, CodeLimit, "", ReadOptions{}, WithMaxSourceBytes(int64(len(chunk))-1))
}

func TestStreamSourcesRemoveTheirTemporaryFiles(t *testing.T) {
	directory := isolateTemporaryDirectory(t)
	large := utf16File("<table>"+strings.Repeat("<tr><td>aaaa</td></tr>", 80000)+"</table>", false)
	sources := [][]byte{
		[]byte("<table><tr><td>a</td></tr></table>"),
		utf16File("<table><tr><td>a</td></tr></table>", false),
		large,
		[]byte("a\tb\n"),
		[]byte(spreadsheetMLHead + `<Worksheet ss:Name="a"><Table/></Worksheet>` + spreadsheetMLTail),
	}
	for _, source := range sources {
		workbook, err := OpenWorkbookStream(&chunkReader{data: source, size: 4096})
		if err != nil {
			t.Fatal(err)
		}
		if err := readEverySheet(workbook, ReadOptions{}); err != nil {
			t.Fatal(err)
		}
		if err := workbook.Close(); err != nil {
			t.Fatal(err)
		}
		if names := temporaryFiles(t, directory); len(names) != 0 {
			t.Fatalf("temporary files left after a read: %v", names)
		}
	}
	plain := utf16File("plain words", false)
	if _, err := OpenWorkbookStream(&chunkReader{data: plain, size: 4096}); err == nil {
		t.Error("plain UTF-16 words must not open")
	}
	if names := temporaryFiles(t, directory); len(names) != 0 {
		t.Errorf("temporary files left after a failed open: %v", names)
	}
	if _, err := OpenWorkbookStream(&chunkReader{data: large, size: 4096}, WithMaxUncompressedBytes(4)); err == nil {
		t.Error("the byte limit must stop the transcode")
	}
	if names := temporaryFiles(t, directory); len(names) != 0 {
		t.Errorf("temporary files left after a failed transcode: %v", names)
	}
}

func TestClosedTextWorkbooksRejectRows(t *testing.T) {
	for _, file := range [][]byte{htmlTable("<tr><td>a</td></tr>"), []byte("a\tb\n"), spreadsheetML(smlWorksheet(`<Row>`+smlCell("String", "a")+`</Row>`), "")} {
		workbook, err := openText(t, file)
		if err != nil {
			t.Fatal(err)
		}
		workbook.Close()
		for _, err := range workbook.Rows(ReadOptions{}) {
			if failure, ok := err.(*ReadError); !ok || failure.Code != CodeClosed {
				t.Errorf("got %v", err)
			}
		}
	}
}

func TestBreakingTheLoopClosesTheFile(t *testing.T) {
	var rows strings.Builder
	for index := 0; index < 5000; index++ {
		fmt.Fprintf(&rows, "<tr><td>%d</td></tr>", index)
	}
	directory := t.TempDir()
	path := filepath.Join(directory, "a.xls")
	if err := os.WriteFile(path, []byte("<table>"+rows.String()+"</table>"), 0o600); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, err := range ReadRows(path, ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		if count++; count == 3 {
			break
		}
	}
	if err := os.Remove(path); err != nil {
		t.Errorf("the file stays open after a break: %v", err)
	}
}

const textMemoryRows = 262144

func memoryTestOptions() ReadOptions {
	return ReadOptions{Location: time.UTC}
}

func checkFlatHeap(t *testing.T, sampler *readHeapSampler) {
	t.Helper()
	if len(sampler.samples) < 8 {
		t.Fatalf("%d samples", len(sampler.samples))
	}
	if sampler.spread() > 4<<20 {
		t.Errorf("the heap after GC changed by %d bytes", sampler.spread())
	}
	if sampler.peak > 48<<20 {
		t.Errorf("the heap reached %d bytes", sampler.peak)
	}
}

func TestHTMLRowsKeepTheHeapFlat(t *testing.T) {
	source := fixedRows("<html><body><table>", "</table></body></html>", textMemoryRows, func(index int) string {
		return fmt.Sprintf("<tr><td>customer %07d with a longer text</td><td>%07d</td><td>2021-03-15</td></tr>\n", index, index)
	})
	runFlatHeapTest(t, source, textMemoryRows, 3)
}

func TestSpreadsheetMLRowsKeepTheHeapFlat(t *testing.T) {
	source := fixedRows(spreadsheetMLHead+`<Styles><Style ss:ID="d"><NumberFormat ss:Format="Short Date"/></Style></Styles><Worksheet ss:Name="a"><Table>`,
		"</Table></Worksheet>"+spreadsheetMLTail, textMemoryRows, func(index int) string {
			return fmt.Sprintf(`<Row><Cell><Data ss:Type="String">customer %07d with a longer text</Data></Cell><Cell><Data ss:Type="Number">%d</Data></Cell><Cell ss:StyleID="d"><Data ss:Type="Number">44270</Data></Cell></Row>`+"\n", index, 1000000+index)
		})
	runFlatHeapTest(t, source, textMemoryRows, 3)
}

func TestTabSeparatedRowsKeepTheHeapFlat(t *testing.T) {
	source := fixedRows("", "", textMemoryRows, func(index int) string {
		return fmt.Sprintf("customer %07d with a longer text\t%07d\t2021-03-15\n", index, index)
	})
	runFlatHeapTest(t, source, textMemoryRows, 3)
}

func runFlatHeapTest(t *testing.T, source *patternSource, wantRows, wantCells int) {
	t.Helper()
	previous := setMemoryLimit(48 << 20)
	defer setMemoryLimit(previous)
	sampler := &readHeapSampler{}
	rows, cells, err := countRows(source, source.size(), memoryTestOptions(), sampler)
	if err != nil {
		t.Fatal(err)
	}
	if rows != wantRows || cells != wantRows*wantCells {
		t.Fatalf("%d rows and %d cells", rows, cells)
	}
	t.Logf("%s: heap after GC spread %.2f MB, peak %.1f MB", describeSource("source", source.size()), float64(sampler.spread())/1e6, float64(sampler.peak)/1e6)
	checkFlatHeap(t, sampler)
}

func TestFarRightTextCellsKeepTheHeapFlat(t *testing.T) {
	farHTML := fixedRows("<table>", "</table>", 5000, func(int) string { return "<tr><td colspan=16383></td><td>x</td></tr>" })
	farSML := fixedRows(spreadsheetMLHead+`<Worksheet ss:Name="a"><Table>`, "</Table></Worksheet>"+spreadsheetMLTail, 5000, func(int) string {
		return `<Row><Cell ss:Index="16384"><Data ss:Type="Number">1</Data></Cell></Row>`
	})
	colspan := fixedRows("<table>", "</table>", 5000, func(int) string { return "<tr><td colspan=16384>x</td><td>z</td></tr>" })
	previous := setMemoryLimit(48 << 20)
	defer setMemoryLimit(previous)
	for name, source := range map[string]*patternSource{"html far right": farHTML, "spreadsheetml far right": farSML, "colspan": colspan} {
		sampler := &readHeapSampler{}
		started := time.Now()
		rows, _, err := countRows(source, source.size(), memoryTestOptions(), sampler)
		if err != nil || rows != 5000 {
			t.Errorf("%s: %d rows, %v", name, rows, err)
		}
		t.Logf("%s: %v", name, time.Since(started))
	}
}

func TestTinyCellsReadWithFlatMemory(t *testing.T) {
	source := fixedRows("<table>", "</table>", 100000, func(int) string { return "<tr>" + strings.Repeat("<td>1</td>", 10) + "</tr>" })
	previous := setMemoryLimit(32 << 20)
	defer setMemoryLimit(previous)
	rows, cells, err := countRows(source, source.size(), memoryTestOptions(), nil)
	if err != nil || rows != 100000 || cells != 1000000 {
		t.Errorf("%d rows, %d cells, %v", rows, cells, err)
	}
}

func TestUnclosedConstructsFailWithFlatMemory(t *testing.T) {
	filler := bytes.Repeat([]byte("a"), 1048576)
	previous := setMemoryLimit(32 << 20)
	defer setMemoryLimit(previous)
	for _, opener := range []string{"<!--", "<script>", "<style>"} {
		source := repeatedSource("<table><tr><td>a</td></tr></table>"+opener, filler, 40, "")
		_, _, err := countRows(source, source.size(), memoryTestOptions(), nil)
		failure, ok := err.(*ReadError)
		if !ok || failure.Code != CodeBadXML || !strings.Contains(failure.Message, "ends inside") {
			t.Errorf("%s: got %v", opener, err)
		}
	}
	for _, closed := range []string{"<!-- x -->", "<script></script>", "<style></style>", `<a title="x">`} {
		file := []byte("<table><tr><td>a</td></tr></table>" + closed)
		if values := textValues(t, file, ReadOptions{}); len(values) != 1 {
			t.Errorf("%s: %v", closed, values)
		}
	}
	for _, unclosed := range []string{"<a title=\"x", "<!-- x", "<script>x", "<style>x", "<plaintext>x", "<!DOCTYPE x"} {
		failure := textFailure(t, []byte("<table><tr><td>a</td></tr></table>"+unclosed), ReadOptions{})
		if failure.Code != CodeBadXML {
			t.Errorf("%s: got %s %q", unclosed, failure.Code, failure.Message)
		}
	}
}

func TestADataURIIsSkippedWithFlatMemory(t *testing.T) {
	filler := bytes.Repeat([]byte("a"), 1048576)
	source := repeatedSource(`<table><tr><td>a<img src="data:image/png;base64,`, filler, 50, `">b</td></tr></table>`)
	previous := setMemoryLimit(32 << 20)
	defer setMemoryLimit(previous)
	rows, _, err := countRows(source, source.size(), memoryTestOptions(), nil)
	if err != nil || rows != 1 {
		t.Errorf("%d rows, %v", rows, err)
	}
}

func TestNestedDivsCostNoMemory(t *testing.T) {
	source := repeatedSource("<table><tr><td>", []byte(strings.Repeat("<div>", 1000)), 100, "</td></tr></table>")
	previous := setMemoryLimit(32 << 20)
	defer setMemoryLimit(previous)
	rows, _, err := countRows(source, source.size(), memoryTestOptions(), nil)
	if err != nil || rows != 1 {
		t.Errorf("%d rows, %v", rows, err)
	}
}

func TestAWideRowspanCostsNoMemoryForEachRow(t *testing.T) {
	var head strings.Builder
	head.WriteString("<table><tr>")
	for index := 0; index < 16; index++ {
		head.WriteString("<td colspan=1000 rowspan=65534>w</td>")
	}
	head.WriteString("<td colspan=384 rowspan=65534>w</td></tr>")
	source := repeatedSource(head.String(), nil, 0, "</table>")
	previous := setMemoryLimit(32 << 20)
	defer setMemoryLimit(previous)
	rows, _, err := countRows(source, source.size(), memoryTestOptions(), nil)
	if err != nil || rows != 1 {
		t.Errorf("%d rows, %v", rows, err)
	}
}

func setMemoryLimit(limit int64) int64 {
	runtime.GC()
	return debug.SetMemoryLimit(limit)
}
