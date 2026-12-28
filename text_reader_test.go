package xlsx

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func utcTime(year int, month time.Month, day, hour, minute, second, millisecond int) time.Time {
	return time.Date(year, month, day, hour, minute, second, millisecond*int(time.Millisecond), time.UTC)
}

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "read", "text", "files", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func sameRows(t *testing.T, label string, got [][]any, want [][]any) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	for index := range got {
		for column, value := range got[index] {
			if moment, ok := value.(time.Time); ok {
				got[index][column] = moment.UTC()
			}
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %#v, want %#v", label, got, want)
	}
}

func sheetValues(t *testing.T, data []byte, sheet int, options ReadOptions, open ...OpenOption) [][]any {
	t.Helper()
	workbook, err := openText(t, data, open...)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	options.Sheet = SheetByIndex(sheet)
	var rows [][]any
	for row, err := range workbook.Rows(options) {
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, textsOf(row.Values))
	}
	return rows
}

type nothing = any

func TestHTMLReader(t *testing.T) {
	notypes := ReadOptions{NoTypes: true}
	serial := ReadOptions{SerialDates: true}
	cases := []struct {
		name    string
		html    string
		options ReadOptions
		want    [][]any
	}{
		{"unclosed td and tr", "<table><tr><td>a<td>b<tr><td>c<td>d", ReadOptions{}, [][]any{{"a", "b"}, {"c", "d"}}},
		{"implied tr", "<table><td>a</td><td>b</td><tr><td>c</td></tr></table>", ReadOptions{}, [][]any{{"a", "b"}, {"c"}}},
		{"unclosed table", "<table><tr><td>a</td></tr><tr><td>b", ReadOptions{}, [][]any{{"a"}, {"b"}}},
		{"th", "<table><tr><th>H1</th><th>H2</th></tr><tr><td>1</td><td>2</td></tr></table>", ReadOptions{}, [][]any{{"H1", "H2"}, {1.0, 2.0}}},
		{"caption", "<table><caption>Title</caption><tr><td>a</td></tr></table>", ReadOptions{}, [][]any{{"a"}}},
		{"colspan", "<table><tr><td colspan=3>a</td><td>b</td></tr><tr><td>c</td></tr></table>", ReadOptions{}, [][]any{{"a", nil, nil, "b"}, {"c"}}},
		{"rowspan", "<table><tr><td rowspan=2>a</td><td>b</td></tr><tr><td>c</td></tr><tr><td>d</td></tr></table>", ReadOptions{}, [][]any{{"a", "b"}, {nil, "c"}, {"d"}}},
		{"line breaks", "<table><tr><td>a<br>b<br/>c<br />\n d <br> <p>e</p><div>f</div><li>g</td></tr></table>", ReadOptions{}, [][]any{{"a\nb\nc\nd\ne\nf\ng"}}},
		{"end tags", "<table><tr><td><p>a</p>b</td><td><div>x</div><span>y</span></td><td><ul><li>a</li></ul>b</td><td><p>a</p></td><td><p>a</p><br>b</td><td>a<table><tr><td><p>in</p></td></tr></table>b</td></tr></table>", ReadOptions{}, [][]any{{"a\nb", "x\ny", "a\nb", "a", "a\n\nb", "ab"}}},
		{"edge line breaks", "<table><tr><td><br>a<br></td></tr></table>", ReadOptions{}, [][]any{{"a"}}},
		{"white space", "<table><tr><td>  a \t\r\n b&nbsp;&nbsp;c  d  </td></tr></table>", ReadOptions{}, [][]any{{"a b c d"}}},
		{"empty cells", "<table><tr><td></td><td>a</td><td>&nbsp;</td><td> </td></tr><tr></tr></table>", ReadOptions{}, [][]any{{nil, "a"}, {}}},
		{"references", "<table><tr><td>&amp;&lt;&gt;&quot;&apos;&eacute;&euro;&#65;&#x42;&#x1F600;&nbsp;x</td></tr></table>", ReadOptions{}, [][]any{{"&<>\"'é€AB\U0001F600 x"}}},
		{"unknown references", "<table><tr><td>&unknown; &amp &#xZZ; &#; &lol9; a&b</td></tr></table>", ReadOptions{}, [][]any{{"&unknown; & &#xZZ; &#; &lol9; a&b"}}},
		{"C1 references", "<table><tr><td>&#128;&#x93;&#150;</td></tr></table>", ReadOptions{}, [][]any{{"€“–"}}},
		{"one expansion", "<table><tr><td>&amp;lt; &amp;#65;</td></tr></table>", ReadOptions{}, [][]any{{"&lt; &#65;"}}},
		{"skipped content", `<table><tr><td>a<!-- hidden --><script>x = "</td><td>"</script>b<style>td{}</style></td></tr></table>`, ReadOptions{}, [][]any{{"ab"}}},
		{"types off", "<table><tr><td>12</td><td>TRUE</td><td>2021-03-15</td><td>1,234</td></tr></table>", notypes, [][]any{{"12", "TRUE", "2021-03-15", "1,234"}}},
		{"leading zero", "<table><tr><td>007</td><td>0</td><td>0.5</td><td>00.5</td></tr></table>", ReadOptions{}, [][]any{{"007", 0.0, 0.5, "00.5"}}},
		{"twelve digits", "<table><tr><td>12345678901</td><td>123456789012</td><td>0012345678901234</td></tr></table>", ReadOptions{}, [][]any{{12345678901.0, "123456789012", "0012345678901234"}}},
		{"grouped numbers", "<table><tr><td>1,234.56</td><td>-1,000</td><td>12,34</td></tr></table>", ReadOptions{}, [][]any{{1234.56, -1000.0, "12,34"}}},
		{"decimal comma", "<table><tr><td>1.234,56</td><td>(1,234.56)</td><td>Rp 1.000</td><td>12%</td><td>1.2346E+12</td></tr></table>", ReadOptions{}, [][]any{{"1.234,56", "(1,234.56)", "Rp 1.000", "12%", "1.2346E+12"}}},
		{"booleans", "<table><tr><td>TRUE</td><td>FALSE</td><td>true</td><td>False</td></tr></table>", ReadOptions{}, [][]any{{true, false, "true", "False"}}},
		{"iso dates", "<table><tr><td>2021-03-15</td><td>2021-03-15 13:30</td><td>2021-03-15T13:30:15.5</td></tr></table>", ReadOptions{}, [][]any{{utcTime(2021, 3, 15, 0, 0, 0, 0), utcTime(2021, 3, 15, 13, 30, 0, 0), utcTime(2021, 3, 15, 13, 30, 15, 500)}}},
		{"iso dates serial", "<table><tr><td>2021-03-15</td></tr></table>", serial, [][]any{{"2021-03-15"}}},
		{"ambiguous dates", "<table><tr><td>15/03/2021</td><td>03/15/2021</td></tr></table>", ReadOptions{}, [][]any{{"15/03/2021", "03/15/2021"}}},
		{"x:str", "<table><tr><td x:str>12</td><td x:str=\"\">13</td></tr></table>", ReadOptions{}, [][]any{{"12", "13"}}},
		{"x:bool", `<table><tr><td x:bool="0">x</td><td x:bool>FALSE</td><td x:bool="maybe">m</td></tr></table>`, ReadOptions{}, [][]any{{false, false, "m"}}},
		{"x:err", "<table><tr><td x:err>#N/A</td></tr></table>", ReadOptions{}, [][]any{{"#N/A"}}},
		{"class text format", `<style>.t{mso-number-format:"\@"} td.n{mso-number-format:"0.00"}</style><table><tr><td class=t>00123</td><td class=t>45</td><td class=n x:num>7</td></tr></table>`, ReadOptions{}, [][]any{{"00123", "45", 7.0}}},
		{"element defaults", `<style>td{mso-number-format:"\@"} th{mso-number-format:General}</style><table><tr><th>12</th><td>34</td></tr></table>`, ReadOptions{}, [][]any{{12.0, "34"}}},
		{"inline format wins", `<style>.t{mso-number-format:"\@"}</style><table><tr><td class=t style="mso-number-format:General">12</td><td style="mso-number-format:'\@'">13</td></tr></table>`, ReadOptions{}, [][]any{{12.0, "13"}}},
		{"external style sheet", `<link rel=stylesheet href="stylesheet.css"><table><tr><td class=xl65>00123</td><td class=xl65>45</td></tr></table>`, ReadOptions{}, [][]any{{"00123", 45.0}}},
		{"NUL", "<table><tr><td>a\x00b&#0;c</td><td title=\"x\x00\">d</td></tr></table>", ReadOptions{}, [][]any{{"a�b�c", "d"}}},
		{"spacer row", "<table><tr><td>a</td></tr><tr height=0 style='display:none'><td></td><td></td></tr></table>", ReadOptions{}, [][]any{{"a"}}},
		{"hidden data row", "<table><tr><td>a</td></tr><tr height=0 style='display:none'><td>hidden data</td></tr></table>", ReadOptions{}, [][]any{{"a"}, {"hidden data"}}},
		{"hidden empty row", "<table><tr><td>a</td></tr><tr style='display:none'><td></td></tr></table>", ReadOptions{}, [][]any{{"a"}, {}}},
		{"zero height row", "<table><tr><td>a</td></tr><tr height=0><td></td></tr></table>", ReadOptions{}, [][]any{{"a"}, {}}},
	}
	for _, entry := range cases {
		options := entry.options
		options.Location = time.UTC
		sameRows(t, entry.name, sheetValues(t, []byte(entry.html), 0, options), entry.want)
	}
}

func TestHTMLSheetsAndFixtures(t *testing.T) {
	file := []byte("<table><tr><td>a</td></tr></table><p>x</p><table><tr><td>b</td></tr></table>")
	workbook, err := openText(t, file)
	if err != nil {
		t.Fatal(err)
	}
	if workbook.Format() != "html" || !reflect.DeepEqual(workbook.Sheets(), []SheetInfo{{"Table1", 0, SheetVisible, SheetWorksheet}, {"Table2", 1, SheetVisible, SheetWorksheet}}) {
		t.Errorf("%s %v", workbook.Format(), workbook.Sheets())
	}
	workbook.Close()
	sameRows(t, "by name", func() [][]any {
		workbook, _ := openText(t, file)
		defer workbook.Close()
		var rows [][]any
		for row, err := range workbook.Rows(ReadOptions{Sheet: SheetByName("Table2")}) {
			if err != nil {
				t.Fatal(err)
			}
			rows = append(rows, textsOf(row.Values))
		}
		return rows
	}(), [][]any{{"b"}})
	sibling := []byte("<table><tr><td>a</td></tr><table><tr><td>b</td></tr></table></table>")
	sameRows(t, "sibling 0", sheetValues(t, sibling, 0, ReadOptions{}), [][]any{{"a"}})
	sameRows(t, "sibling 1", sheetValues(t, sibling, 1, ReadOptions{}), [][]any{{"b"}})
	nested := fixture(t, "fx-nested-layout.xls")
	sameRows(t, "nested 0", sheetValues(t, nested, 0, ReadOptions{}), [][]any{{"before after", "side"}})
	sameRows(t, "nested 1", sheetValues(t, nested, 1, ReadOptions{}), [][]any{{"Name", "Qty"}, {"bolt", 10.0}})
	sameRows(t, "sections", sheetValues(t, fixture(t, "fx-sections.xls"), 0, ReadOptions{}), [][]any{{"foot"}, {"head"}, {"body1"}, {"body2"}})
	sameRows(t, "spans", sheetValues(t, fixture(t, "fx-spans.xls"), 0, ReadOptions{}), [][]any{{"Group", nil, "Total"}, {"A", "B"}, {1.0, 2.0, 3.0}})
	sameRows(t, "hidden tables", sheetValues(t, fixture(t, "fx-hidden-tables.xls"), 0, ReadOptions{}), [][]any{{"real"}})
	erp := fixture(t, "fx-erp-excel-html.xls")
	rows := sheetValues(t, erp, 0, utcOptions)
	sameRows(t, "erp first row", rows[:1], [][]any{{1234.5, "00123", utcTime(2021, 3, 15, 0, 0, 0, 0)}})
	sameRows(t, "erp second row", rows[1:2], [][]any{{"007", true, "#DIV/0!"}})
	sameRows(t, "erp third row", rows[2:3], [][]any{{"00456", "0099", 2500.75}})
	sameRows(t, "erp serial", sheetValues(t, erp, 0, ReadOptions{SerialDates: true})[:1], [][]any{{1234.5, "00123", 44270.0}})
	sameRows(t, "excel web", sheetValues(t, fixture(t, "fx-excel-web-files-sheet001.htm"), 0, ReadOptions{}), [][]any{{"Name", "Amount", "Date"}, {"café", 1234.5, "15/03/2021"}, {"line\nbreak"}})
	bank := fixture(t, "fx-bank-statement-1252.xls")
	sameRows(t, "bank header", sheetValues(t, bank, 0, ReadOptions{}), [][]any{{"Account", "0012345678901234"}, {"Period", "01/03/2021 - 31/03/2021"}})
	sameRows(t, "bank data", sheetValues(t, bank, 1, ReadOptions{}), [][]any{
		{"Date", "Description", "Amount", "Note"}, {"15/03/2021", "Café Paris\nsecond line", 1234.56}, {"16/03/2021", "Total € 100", -5.0},
	})
}

func TestTheSameTableInFiveEncodingsGivesTheSameRows(t *testing.T) {
	want := [][]any{{"café", "日本語", "\U0001F600"}, {1.0, 2.5, "x"}}
	for _, name := range []string{"fx-utf8-no-meta.xls", "fx-utf8-bom.xls", "fx-utf16le-bom.xls", "fx-utf16be-bom.xls", "fx-utf16le-no-bom.xls"} {
		sameRows(t, name, sheetValues(t, fixture(t, name), 0, ReadOptions{}), want)
	}
}

func TestTextWorkbookSourcesGiveTheSameRows(t *testing.T) {
	data := fixture(t, "fx-utf16le-bom.xls")
	path := filepath.Join(t.TempDir(), "a.xls")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	var fromPath, fromStream [][]any
	for row, err := range ReadRows(path, ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		fromPath = append(fromPath, textsOf(row.Values))
	}
	workbook, err := OpenWorkbookStream(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	for row, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		fromStream = append(fromStream, textsOf(row.Values))
	}
	if !reflect.DeepEqual(fromPath, fromStream) || len(fromPath) != 2 {
		t.Errorf("%v and %v", fromPath, fromStream)
	}
}

func TestHTMLFailures(t *testing.T) {
	expectFailureCode(t, htmlTable(`<tr><td>a</td></tr><tr><td title="open>b</td></tr><tr><td>c</td></tr>`), CodeBadXML, "closing quote", ReadOptions{})
	for _, tail := range []string{"<!-- no end", "<script>var x = 1", "<style>td { }", "<plaintext>", "<textarea>x", "<title>x"} {
		expectFailureCode(t, []byte("<table><tr><td>a</td></tr></table>"+tail+"<table><tr><td>b</td></tr></table>"), CodeBadXML, "ends inside", ReadOptions{})
	}
	expectFailureCode(t, []byte("<table><tr><td>a</td></tr></table><!DOCTYPE html"), CodeBadXML, "", ReadOptions{})
	for _, lenient := range []string{"<table><tr><td>a</td></tr></table><div", "<table><tr><td>a</td></tr></table><!-- done --><script>1</script>"} {
		sameRows(t, lenient, sheetValues(t, []byte(lenient), 0, ReadOptions{}), [][]any{{"a"}})
	}
	expectFailureCode(t, []byte("<html><body><frameset><frame src=a></frameset></body></html>"), CodeUnsupported, "main page of an Excel web page with frames", ReadOptions{})
	expectFailureCode(t, fixture(t, "fx-excel-web.htm"), CodeUnsupported, "frames", ReadOptions{})
	expectFailureCode(t, []byte("<html><body><p>no table</p></body></html>"), CodeUnsupported, "an HTML page with no table", ReadOptions{})
}

func TestHTMLTextBudget(t *testing.T) {
	file := htmlTable("<tr><td>abcdef</td><td>12</td><td>ghi</td></tr>")
	sameRows(t, "under the limit", sheetValues(t, file, 0, ReadOptions{}, WithMaxTextChars(9)), [][]any{{"abcdef", 12.0, "ghi"}})
	expectFailureCode(t, file, CodeLimit, "MaxTextChars", ReadOptions{}, WithMaxTextChars(8))
}

func TestHTMLSpansAreClamped(t *testing.T) {
	rows := sheetValues(t, htmlTable("<tr><td colspan=100000>a</td><td>b</td></tr>"), 0, ReadOptions{})
	if len(rows[0]) != 1001 || rows[0][1000] != "b" {
		t.Errorf("%d slots", len(rows[0]))
	}
	var body strings.Builder
	body.WriteString("<tr><td rowspan=1000000000>a</td><td>x</td></tr>")
	for index := 0; index < 5000; index++ {
		body.WriteString("<tr><td>y</td></tr>")
	}
	rows = sheetValues(t, htmlTable(body.String()), 0, ReadOptions{})
	if len(rows) != 5001 || !reflect.DeepEqual(rows[1], []any{nil, "y"}) || !reflect.DeepEqual(rows[5000], []any{nil, "y"}) {
		t.Errorf("%d rows", len(rows))
	}
}

func TestSpreadsheetMLReader(t *testing.T) {
	dateStyles := `<Styles><Style ss:ID="d"><NumberFormat ss:Format="Short Date"/></Style><Style ss:ID="n"><NumberFormat ss:Format="0.00"/></Style></Styles>`
	serial := ReadOptions{SerialDates: true}
	cases := []struct {
		name    string
		rows    string
		head    string
		options ReadOptions
		want    [][]any
	}{
		{"cell index", `<Row><Cell ss:Index="3"><Data ss:Type="String">c</Data></Cell><Cell><Data ss:Type="String">d</Data></Cell><Cell ss:Index="2"><Data ss:Type="String">e</Data></Cell></Row>`, "", ReadOptions{}, [][]any{{nil, nil, "c", "d", "e"}}},
		{"merge across", `<Row><Cell ss:MergeAcross="2"><Data ss:Type="String">a</Data></Cell><Cell><Data ss:Type="String">b</Data></Cell></Row>`, "", ReadOptions{}, [][]any{{"a", nil, nil, "b"}}},
		{"merge down", `<Row><Cell ss:MergeDown="1"><Data ss:Type="String">a</Data></Cell></Row><Row><Cell><Data ss:Type="String">b</Data></Cell></Row>`, "", ReadOptions{}, [][]any{{"a"}, {"b"}}},
		{"types", `<Row>` + smlCell("Number", "12.5") + smlCell("String", " keep ") + smlCell("Boolean", "1") + smlCell("Boolean", "0") + smlCell("Error", "#DIV/0!") + `<Cell><Data>no type</Data></Cell><Cell><Data ss:Type="String"></Data></Cell></Row>`, "", ReadOptions{}, [][]any{{12.5, " keep ", true, false, "#DIV/0!", "no type", ""}}},
		{"date time", `<Row>` + smlCell("DateTime", "2021-03-15T00:00:00.000") + smlCell("DateTime", "2021-03-15T13:30:15.250") + smlCell("DateTime", "not a date") + `</Row>`, "", ReadOptions{}, [][]any{{utcTime(2021, 3, 15, 0, 0, 0, 0), utcTime(2021, 3, 15, 13, 30, 15, 250), "not a date"}}},
		{"date time serial", `<Row>` + smlCell("DateTime", "2021-03-15T00:00:00.000") + smlCell("DateTime", "1900-02-29T00:00:00.000") + smlCell("DateTime", "1900-03-01T00:00:00.000") + `</Row>`, "", serial, [][]any{{44270.0, 60.0, 61.0}}},
		{"time only", `<Row>` + smlCell("DateTime", "1899-12-31T12:00:00.000") + `</Row>`, "", ReadOptions{}, [][]any{{utcTime(1899, 12, 30, 12, 0, 0, 0)}}},
		{"time only serial", `<Row>` + smlCell("DateTime", "1899-12-31T12:00:00.000") + `</Row>`, "", serial, [][]any{{0.5}}},
		{"date style", `<Row><Cell ss:StyleID="d"><Data ss:Type="Number">44270</Data></Cell><Cell ss:StyleID="n"><Data ss:Type="Number">44270</Data></Cell></Row>`, dateStyles, ReadOptions{}, [][]any{{utcTime(2021, 3, 15, 0, 0, 0, 0), 44270.0}}},
		{"date style serial", `<Row><Cell ss:StyleID="d"><Data ss:Type="Number">44270</Data></Cell></Row>`, dateStyles, serial, [][]any{{44270.0}}},
		{"row style", `<Row ss:StyleID="d"><Cell><Data ss:Type="Number">44270</Data></Cell><Cell ss:StyleID="n"><Data ss:Type="Number">44270</Data></Cell></Row>`, dateStyles, ReadOptions{}, [][]any{{utcTime(2021, 3, 15, 0, 0, 0, 0), 44270.0}}},
		{"style parents", `<Row><Cell ss:StyleID="c"><Data ss:Type="Number">44270</Data></Cell><Cell ss:StyleID="x"><Data ss:Type="Number">44270</Data></Cell></Row>`,
			`<Styles><Style ss:ID="a"><NumberFormat ss:Format="Short Date"/></Style><Style ss:ID="b" ss:Parent="a"/><Style ss:ID="c" ss:Parent="b"/><Style ss:ID="x" ss:Parent="missing"/></Styles>`, ReadOptions{}, [][]any{{utcTime(2021, 3, 15, 0, 0, 0, 0), 44270.0}}},
		{"1904", `<Row><Cell ss:StyleID="d"><Data ss:Type="Number">1000</Data></Cell>` + smlCell("DateTime", "1904-01-02T00:00:00.000") + `</Row>`,
			`<ExcelWorkbook xmlns="urn:schemas-microsoft-com:office:excel"><Date1904/></ExcelWorkbook>` + dateStyles, ReadOptions{}, [][]any{{utcTime(1906, 9, 27, 0, 0, 0, 0), utcTime(1904, 1, 2, 0, 0, 0, 0)}}},
		{"before 1904", `<Row>` + smlCell("DateTime", "1900-01-01") + smlCell("DateTime", "1900-03-01T06:00:00") + smlCell("DateTime", "1902-05-05") + smlCell("DateTime", "1903-12-31T12:30:15.250") + `<Cell ss:StyleID="d"><Data ss:Type="Number">-606</Data></Cell></Row>`,
			`<ExcelWorkbook xmlns="urn:schemas-microsoft-com:office:excel"><Date1904/></ExcelWorkbook>` + dateStyles, ReadOptions{}, [][]any{{utcTime(1900, 1, 1, 0, 0, 0, 0), utcTime(1900, 3, 1, 6, 0, 0, 0), utcTime(1902, 5, 5, 0, 0, 0, 0), utcTime(1903, 12, 31, 12, 30, 15, 250), -606.0}}},
		{"before 1904 serial", `<Row>` + smlCell("DateTime", "1900-01-01") + smlCell("DateTime", "1900-03-01T06:00:00") + smlCell("DateTime", "1902-05-05") + `</Row>`,
			`<ExcelWorkbook xmlns="urn:schemas-microsoft-com:office:excel"><Date1904/></ExcelWorkbook>` + dateStyles, serial, [][]any{{-1460.0, -1400.75, -606.0}}},
		{"1904 serial", `<Row><Cell ss:StyleID="d"><Data ss:Type="Number">1000</Data></Cell>` + smlCell("DateTime", "1904-01-02T00:00:00.000") + `</Row>`,
			`<ExcelWorkbook xmlns="urn:schemas-microsoft-com:office:excel"><Date1904/></ExcelWorkbook>` + dateStyles, serial, [][]any{{1000.0, 1.0}}},
		{"rich text", `<Row><Cell><Data ss:Type="String" xmlns="http://www.w3.org/TR/REC-html40">a <B>bold</B> and <I>it<U>alic</U></I>.</Data></Cell></Row>`, "", ReadOptions{}, [][]any{{"a bold and italic."}}},
		{"comment", `<Row><Cell><Data ss:Type="String">value</Data><Comment ss:Author="x"><ss:Data>comment</ss:Data></Comment></Cell><Cell><Comment><Data>only a comment</Data></Comment></Cell></Row>`, "", ReadOptions{}, [][]any{{"value"}}},
		{"phonetic text", `<Row><Cell><Data ss:Type="String">base<PhoneticText>reading</PhoneticText>text</Data></Cell></Row>`, "", ReadOptions{}, [][]any{{"basetext"}}},
		{"line break reference", `<Row>` + smlCell("String", "one&#10;two&#xD;&#x0A;three &lt;&amp;&gt;&quot;&apos;") + `</Row>`, "", ReadOptions{}, [][]any{{"one\ntwo\r\nthree <&>\"'"}}},
		{"formula", `<Row><Cell ss:Formula="=1+2"><Data ss:Type="Number">3</Data></Cell><Cell ss:HRef="http://x"><Data ss:Type="String">link</Data></Cell></Row>`, "", ReadOptions{}, [][]any{{3.0, "link"}}},
		{"surrogate pair", `<Row>` + smlCell("String", "a&#xD83D;&#xDE00;b") + `</Row>`, "", ReadOptions{}, [][]any{{"a\U0001F600b"}}},
	}
	for _, entry := range cases {
		options := entry.options
		options.Location = time.UTC
		sameRows(t, entry.name, sheetValues(t, spreadsheetML(smlWorksheet(entry.rows), entry.head), 0, options), entry.want)
	}
}

func TestSpreadsheetMLRowsAndSheets(t *testing.T) {
	file := spreadsheetML(`<Worksheet ss:Name="One"><Table/></Worksheet>
	<Worksheet ss:Name="Two"><Table/><WorksheetOptions><Visible>SheetHidden</Visible></WorksheetOptions></Worksheet>
	<Worksheet ss:Name="Three"><Table/><WorksheetOptions><Visible>SheetVeryHidden</Visible></WorksheetOptions></Worksheet>
	<Worksheet><Table/></Worksheet>`, "")
	workbook, err := openText(t, file)
	if err != nil {
		t.Fatal(err)
	}
	want := []SheetInfo{{"One", 0, SheetVisible, SheetWorksheet}, {"Two", 1, SheetHidden, SheetWorksheet}, {"Three", 2, SheetVeryHidden, SheetWorksheet}, {"Sheet4", 3, SheetVisible, SheetWorksheet}}
	if workbook.Format() != "spreadsheetml" || !reflect.DeepEqual(workbook.Sheets(), want) {
		t.Errorf("%s %v", workbook.Format(), workbook.Sheets())
	}
	workbook.Close()
	numbers := func(data []byte, options ReadOptions) []int {
		var result []int
		for _, row := range textRows(t, data, options) {
			result = append(result, row.Number)
		}
		return result
	}
	gap := spreadsheetML(smlWorksheet(`<Row>`+smlCell("String", "a")+`</Row><Row ss:Index="5">`+smlCell("String", "b")+`</Row><Row>`+smlCell("String", "c")+`</Row>`), "")
	if got := numbers(gap, ReadOptions{}); !reflect.DeepEqual(got, []int{1, 5, 6}) {
		t.Errorf("gap: %v", got)
	}
	if got := numbers(gap, ReadOptions{BlankRows: true}); !reflect.DeepEqual(got, []int{1, 2, 3, 4, 5, 6}) {
		t.Errorf("blank rows: %v", got)
	}
	span := spreadsheetML(smlWorksheet(`<Row ss:Span="2">`+smlCell("String", "a")+`</Row><Row>`+smlCell("String", "b")+`</Row>`), "")
	if got := numbers(span, ReadOptions{}); !reflect.DeepEqual(got, []int{1, 4}) {
		t.Errorf("span: %v", got)
	}
	if got := numbers(span, ReadOptions{BlankRows: true}); !reflect.DeepEqual(got, []int{1, 2, 3, 4}) {
		t.Errorf("span with blank rows: %v", got)
	}
	outside := spreadsheetML(`<Worksheet ss:Name="A"><Table><Row>`+smlCell("String", "in")+`</Row></Table><Row>`+smlCell("String", "outside")+`</Row></Worksheet>`, "")
	sameRows(t, "stops at Table", sheetValues(t, outside, 0, ReadOptions{}), [][]any{{"in"}})
	sameRows(t, "no Table", sheetValues(t, spreadsheetML(`<Worksheet ss:Name="A"><WorksheetOptions/></Worksheet>`, ""), 0, ReadOptions{}), nil)
	prefixed := []byte(`<ss:Workbook xmlns:ss="urn:schemas-microsoft-com:office:spreadsheet"><ss:Worksheet ss:Name="P"><ss:Table><ss:Row><ss:Cell><ss:Data ss:Type="String"><![CDATA[a < b]]></ss:Data></ss:Cell></ss:Row></ss:Table></ss:Worksheet></ss:Workbook>`)
	sameRows(t, "prefixed", sheetValues(t, prefixed, 0, ReadOptions{}), [][]any{{"a < b"}})
	hand := fixture(t, "fx-spreadsheetml-hand.xml")
	if rows := sheetValues(t, hand, 0, utcOptions); len(rows) == 0 {
		t.Error("the hand written file gives no rows")
	}
}

func TestSpreadsheetMLFailures(t *testing.T) {
	failure := textFailure(t, spreadsheetML(smlWorksheet(`<Row>`+smlCell("String", "a")+smlCell("Number", "abc")+`</Row>`), ""), ReadOptions{})
	if failure.Code != CodeBadValue || !strings.Contains(failure.Message, "Cell B1 is not valid") || !strings.Contains(failure.Message, "abc") {
		t.Errorf("%s %q", failure.Code, failure.Message)
	}
	expectFailureCode(t, spreadsheetML(smlWorksheet(`<Row>`+smlCell("Number", "")+`</Row>`), ""), CodeBadValue, "", ReadOptions{})
	file := spreadsheetML(smlWorksheet(`<Row>`+smlCell("String", "abcdef")+smlCell("Error", "#N/A")+smlCell("Number", "1")+`</Row>`), "")
	sameRows(t, "text budget", sheetValues(t, file, 0, ReadOptions{}, WithMaxTextChars(10)), [][]any{{"abcdef", "#N/A", 1.0}})
	expectFailureCode(t, file, CodeLimit, "MaxTextChars", ReadOptions{}, WithMaxTextChars(9))
	hidden := "<!-- urn:schemas-microsoft-com:office:spreadsheet " + strings.Repeat("x", 5000) + " --><Other/>"
	failure = textFailure(t, []byte(hidden), ReadOptions{})
	if failure.Code != CodeBadXML && failure.Code != CodeUnsupported {
		t.Errorf("%s %q", failure.Code, failure.Message)
	}
	attribute := `<Row><Cell ss:HRef="a&lt;/Table&gt;b" ss:Tip="</Table></Worksheet>">` + smlCell("String", "one")[len("<Cell>"):len(smlCell("String", "one"))-len("</Cell>")] + `</Cell></Row><Row>` + smlCell("String", "two") + `</Row>`
	two := spreadsheetML(`<Worksheet ss:Name="First"><Table>`+attribute+`</Table></Worksheet>`+smlWorksheetNamed("Second", `<Row>`+smlCell("String", "next")+`</Row>`), "")
	sameRows(t, "first", sheetValues(t, two, 0, ReadOptions{}), [][]any{{"one"}, {"two"}})
	sameRows(t, "second", sheetValues(t, two, 1, ReadOptions{}), [][]any{{"next"}})
}

func smlWorksheetNamed(name, rows string) string {
	return `<Worksheet ss:Name="` + name + `"><Table>` + rows + `</Table></Worksheet>`
}

func TestTabSeparatedReader(t *testing.T) {
	excel := sheetValues(t, fixture(t, "fx-excel-unicode.txt"), 0, ReadOptions{})
	if excel[0][0] != "text" || excel[0][1] != "CJK 日本語" || excel[0][2] != "smile 😀" || excel[0][5] != "line one\nline two" {
		t.Errorf("unicode text: %v", excel[0])
	}
	tab := sheetValues(t, fixture(t, "fx-excel-tab.txt"), 0, ReadOptions{})
	if tab[0][4] != "café" || tab[1][2] != 123.45 {
		t.Errorf("windows-1252 text: %v %v", tab[0], tab[1])
	}
	bigEndian := append([]byte{0xfe, 0xff}, utf16File("a\té\r\n1\t2\r\n", true)[2:]...)
	sameRows(t, "UTF-16BE", sheetValues(t, bigEndian, 0, ReadOptions{}), [][]any{{"a", "é"}, {1.0, 2.0}})
	sap := fixture(t, "fx-sap-export.xls")
	sameRows(t, "sap", sheetValues(t, sap, 0, ReadOptions{}), [][]any{{"Material", "Description", "Qty"}, {100.0, "two\tcolumns\r\nand two lines", 5.0}, {200.0, "plain", "007"}})
	rows := textRows(t, []byte("a\tb\n\n\t\nc\td\n"), ReadOptions{})
	if len(rows) != 4 || rows[1].Number != 2 || len(rows[1].Values) != 0 || len(rows[2].Values) != 0 || rows[3].Number != 4 {
		t.Errorf("%v", rows)
	}
	sameRows(t, "types off", sheetValues(t, []byte("1\tTRUE\t2021-03-15\n"), 0, ReadOptions{NoTypes: true}), [][]any{{"1", "TRUE", "2021-03-15"}})
	sameRows(t, "types", sheetValues(t, []byte("1\tTRUE\t007\t2021-03-15\n"), 0, utcOptions), [][]any{{1.0, true, "007", utcTime(2021, 3, 15, 0, 0, 0, 0)}})
	expectFailureCode(t, []byte("a\t"+strings.Repeat("x", 40000)+"\n"), CodeLimit, "32767 characters", ReadOptions{})
	expectFailureCode(t, []byte("a\t\"never closed\n"), CodeBadValue, "quote that does not close", ReadOptions{})
	padding := strings.Repeat("x\ty\n", 20000)
	last := sheetValues(t, []byte("a\tb\n"+padding+"c\x00d\te\n"), 0, ReadOptions{})
	if !reflect.DeepEqual(last[len(last)-1], []any{"c�d", "e"}) {
		t.Errorf("%v", last[len(last)-1])
	}
	expectFailureCode(t, []byte("a\tb\x00c\n1\t2\n"), CodeNotZip, "", ReadOptions{})
}

func TestDetection(t *testing.T) {
	cases := []struct {
		name   string
		data   []byte
		format string
		code   ReadErrorCode
	}{
		{"utf-8 BOM html", append([]byte{0xef, 0xbb, 0xbf}, "<table><tr><td>a</td></tr></table>"...), "html", ""},
		{"utf-16le BOM html", utf16File("<table><tr><td>a</td></tr></table>", false), "html", ""},
		{"utf-16be BOM html", utf16File("<table><tr><td>a</td></tr></table>", true), "html", ""},
		{"utf-16le without BOM", func() []byte { return utf16File("<table><tr><td>a</td></tr></table>", false)[2:] }(), "html", ""},
		{"utf-32 BOM", []byte{0xff, 0xfe, 0, 0, '<', 0, 0, 0}, "", CodeUnsupported},
		{"meta charset", []byte(`<meta charset=windows-1252><table><tr><td>caf` + "\xe9" + `</td></tr></table>`), "html", ""},
		{"meta http-equiv", []byte(`<meta http-equiv="Content-Type" content="text/html; charset=iso-8859-1"><table><tr><td>a</td></tr></table>`), "html", ""},
		{"unsupported charset", []byte(`<meta charset=iso-2022-jp><table><tr><td>a</td></tr></table>`), "", CodeUnsupported},
		{"shift_jis charset", []byte(`<meta charset=shift_jis><table><tr><td>a</td></tr></table>`), "html", ""},
		{"utf-16 meta without BOM", []byte(`<meta charset=utf-16><table><tr><td>a</td></tr></table>`), "html", ""},
		{"xml declaration", []byte(`<?xml version="1.0" encoding="windows-1252"?>` + spreadsheetMLHead[len(`<?xml version="1.0"?>`):] + spreadsheetMLTail), "spreadsheetml", ""},
		{"xml without declaration", []byte(spreadsheetMLHead[len(`<?xml version="1.0"?>`):] + spreadsheetMLTail), "spreadsheetml", ""},
		{"prefixed root", []byte(`<ss:Workbook xmlns:ss="urn:schemas-microsoft-com:office:spreadsheet"></ss:Workbook>`), "spreadsheetml", ""},
		{"other xml", []byte(`<?xml version="1.0"?><data><item/></data>`), "", CodeUnsupported},
		{"text before html", []byte("Report title\n<html><table><tr><td>a</td></tr></table></html>"), "html", ""},
		{"tsv", []byte("a\tb\n1\t2\n"), "tsv", ""},
		{"csv", []byte("a,b\n1,2\n"), "", CodeUnsupported},
		{"semicolon csv", []byte("a;b\n1;2\n"), "", CodeUnsupported},
		{"noise", []byte("hello world"), "", CodeNotZip},
		{"empty", nil, "", CodeNotZip},
	}
	for _, entry := range cases {
		workbook, err := OpenWorkbookReader(bytes.NewReader(entry.data), int64(len(entry.data)))
		if entry.code != "" {
			if failure, ok := err.(*ReadError); !ok || failure.Code != entry.code {
				t.Errorf("%s: got %v", entry.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", entry.name, err)
			continue
		}
		if workbook.Format() != entry.format {
			t.Errorf("%s: format %s", entry.name, workbook.Format())
		}
		workbook.Close()
	}
	invalid := []struct {
		bytes string
		want  string
	}{
		{"\xc0\x80", "��"}, {"\xe2\x82A", "�A"}, {"\xed\xa0\x80", "���"}, {"\xf4\x90\x80\x80", "����"},
		{"a\x80b", "a�b"}, {"x\xf0\x9f\x98", "x�"},
	}
	for _, entry := range invalid {
		file := []byte(`<meta charset=utf-8><table><tr><td>` + entry.bytes + `</td></tr></table>`)
		rows := sheetValues(t, file, 0, ReadOptions{})
		if len(rows) != 1 || rows[0][0] != entry.want {
			t.Errorf("%q: got %q, want %q", entry.bytes, rows, entry.want)
		}
		tsv := sheetValues(t, []byte("\xef\xbb\xbfa\t"+entry.bytes+"\n"), 0, ReadOptions{NoTypes: true})
		if len(tsv) != 1 || tsv[0][1] != entry.want {
			t.Errorf("tsv %q: got %q, want %q", entry.bytes, tsv, entry.want)
		}
	}
}

func TestXlsToXlsxReadsTheTextFormats(t *testing.T) {
	for name, data := range map[string][]byte{
		"html":          htmlTable("<tr><td>a</td><td>1</td></tr><tr><td>b</td><td>2</td></tr>"),
		"spreadsheetml": spreadsheetML(smlWorksheet(`<Row>`+smlCell("String", "a")+smlCell("Number", "1")+`</Row>`), ""),
		"tsv":           []byte("a\t1\nb\t2\n"),
	} {
		var output bytes.Buffer
		result, err := XlsToXlsx(bytes.NewReader(data), &output, XlsToXlsxOptions{})
		if err != nil || result.Rows == 0 || output.Len() == 0 {
			t.Errorf("%s: %v %+v", name, err, result)
		}
	}
}

func TestSeveralGoroutinesReadOneTextWorkbook(t *testing.T) {
	html := []byte(`<style>.t{mso-number-format:"\@"} .n{mso-number-format:"0.00"}</style><table>` + strings.Repeat(`<tr><td class=t>00123</td><td class=n x:num>7</td><td>12</td></tr>`, 2000) + `</table>`)
	sml := spreadsheetML(smlWorksheet(strings.Repeat(`<Row><Cell ss:StyleID="d"><Data ss:Type="Number">44270</Data></Cell></Row>`, 2000)), `<Styles><Style ss:ID="d"><NumberFormat ss:Format="Short Date"/></Style></Styles>`)
	tsv := []byte(strings.Repeat("a\t1\t2021-03-15\n", 2000))
	for name, data := range map[string][]byte{"html": html, "spreadsheetml": sml, "tsv": tsv} {
		workbook, err := openText(t, data, WithMaxCells(1<<40), WithMaxTextBytes(1<<40))
		if err != nil {
			t.Fatal(err)
		}
		var group sync.WaitGroup
		failures := make(chan error, 8)
		for worker := 0; worker < 8; worker++ {
			group.Add(1)
			go func() {
				defer group.Done()
				count := 0
				for _, err := range workbook.Rows(ReadOptions{Location: time.UTC}) {
					if err != nil {
						failures <- err
						return
					}
					count++
				}
				if count != 2000 {
					failures <- fmt.Errorf("%s: %d rows", name, count)
				}
			}()
		}
		group.Wait()
		close(failures)
		for err := range failures {
			t.Error(err)
		}
		workbook.Close()
	}
}

func TestWorkbookPartOfAnXlsxFileIsUnsupported(t *testing.T) {
	for _, namespace := range []string{"http://schemas.openxmlformats.org/spreadsheetml/2006/main", "http://purl.oclc.org/ooxml/spreadsheetml/main"} {
		data := []byte(`<?xml version="1.0"?>` + "\n" + `<workbook xmlns="` + namespace + `"><sheets><sheet name="A" sheetId="1"/></sheets></workbook>`)
		expectFailureCode(t, data, CodeUnsupported, "workbook part (xl/workbook.xml) of an .xlsx file", ReadOptions{})
	}
}
