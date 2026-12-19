package xlsx

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func utcDate(year int, month time.Month, day, hour, minute, second, milli int) time.Time {
	return time.Date(year, month, day, hour, minute, second, milli*int(time.Millisecond), time.UTC)
}

func writeTestFile(t *testing.T, build func(writer *Writer)) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "written.xlsx")
	writer, err := CreateFile(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	build(writer)
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func readPathRows(t *testing.T, path string, options ReadOptions) []ReadRow {
	t.Helper()
	var rows []ReadRow
	for row, err := range ReadRows(path, options) {
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	return rows
}

func TestRoundTripPlainFile(t *testing.T) {
	path := writeTestFile(t, func(writer *Writer) {
		err := writer.WriteObjects([]map[string]any{
			{"id": 1, "name": "Alpha & <Beta>", "paid": true, "amount": 9.5},
			{"id": 2, "name": "café ☃", "paid": false, "amount": -0.25},
			{"id": 3, "name": "", "paid": true, "amount": 1e21},
		},
			ObjectColumn{Key: "id", Header: "ID", Type: TypeNumber},
			ObjectColumn{Key: "name", Header: "Name"},
			ObjectColumn{Key: "paid", Header: "Paid", Type: TypeBoolean},
			ObjectColumn{Key: "amount", Header: "Amount", Type: TypeNumber})
		if err != nil {
			t.Fatal(err)
		}
	})
	rows := readPathRows(t, path, ReadOptions{})
	if len(rows) != 4 {
		t.Fatalf("got %d rows", len(rows))
	}
	expectValues(t, rows[0].Values, "ID", "Name", "Paid", "Amount")
	expectValues(t, rows[1].Values, 1.0, "Alpha & <Beta>", true, 9.5)
	expectValues(t, rows[2].Values, 2.0, "café ☃", false, -0.25)
	expectValues(t, rows[3].Values, 3.0, nil, true, 1e21)
}

func TestRoundTripDatesInBothTimeZones(t *testing.T) {
	zones := []*time.Location{time.UTC, time.FixedZone("plus7", 7*3600), time.Local}
	for _, zone := range zones {
		moment := time.Date(2024, 3, 5, 10, 20, 30, 250*int(time.Millisecond), zone)
		day := time.Date(1999, 12, 31, 0, 0, 0, 0, zone)
		path := filepath.Join(t.TempDir(), "dates.xlsx")
		writer, err := CreateFile(path, Options{Location: zone})
		if err != nil {
			t.Fatal(err)
		}
		err = writer.WriteObjects([]map[string]any{{"moment": moment, "day": day}},
			ObjectColumn{Key: "moment", Type: TypeDateTime}, ObjectColumn{Key: "day", Type: TypeDate})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		rows := readPathRows(t, path, ReadOptions{Location: zone})
		expectValues(t, rows[1].Values, moment, day)
		serials := readPathRows(t, path, ReadOptions{SerialDates: true})
		if _, isNumber := serials[1].Values[0].AsNumber(); !isNumber {
			t.Errorf("SerialDates must give numbers")
		}
	}
}

func TestRoundTripSeveralSheetsFormulasAndLinks(t *testing.T) {
	path := writeTestFile(t, func(writer *Writer) {
		err := writer.WriteObjects([]map[string]any{{
			"a": 1, "total": Formula("A2*2").WithResult(Number(2)), "site": Link("https://example.com").WithText(Text("Open")),
		}}, ObjectColumn{Key: "a"}, ObjectColumn{Key: "total"}, ObjectColumn{Key: "site"})
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.AddSheet("Second"); err != nil {
			t.Fatal(err)
		}
		if err := writer.WriteObjects([]map[string]any{{"x": "only"}}, ObjectColumn{Key: "x"}); err != nil {
			t.Fatal(err)
		}
	})
	workbook, err := OpenWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	sheets := workbook.Sheets()
	if len(sheets) != 2 || sheets[1] != (SheetInfo{Name: "Second", Index: 1, State: SheetVisible, Type: SheetWorksheet}) {
		t.Fatalf("sheets: %+v", sheets)
	}
	var first [][]Value
	for row, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		first = append(first, row.Values)
	}
	expectValues(t, first[1], 1.0, 2.0, "Open")
	var second [][]Value
	for row, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(1)}) {
		if err != nil {
			t.Fatal(err)
		}
		second = append(second, row.Values)
	}
	expectValues(t, second[0], "x")
	expectValues(t, second[1], "only")
}

func TestInlineStringsRichTextAndEntities(t *testing.T) {
	sheet := testSheet(`<row r="1"><c r="A1" t="inlineStr"><is><r><t>a</t></r><r><t xml:space="preserve"> b</t></r><rPh><t>skip</t></rPh></is></c>` +
		`<c r="B1" t="inlineStr"><is><t>x&amp;y&lt;&#65;&#x42;_x000D_</t></is></c></row>`)
	rows := collectRows(t, buildTestXLSX(t, sheet, buildOptions{}), ReadOptions{})
	expectValues(t, rows[0].Values, "a b", "x&y<AB\r")
}

func TestCellTypes(t *testing.T) {
	sheet := testSheet(`<row r="1"><c r="A1" t="b"><v>1</v></c><c r="B1" t="b"><v>0</v></c><c r="C1" t="e"><v>#DIV/0!</v></c>` +
		`<c r="D1" t="str"><f>A1</f><v>text</v></c><c r="E1" t="d"><v>2024-03-05T10:00:00</v></c><c r="F1"><f>1+1</f><v>2</v></c><c r="G1" s="0"/></row>`)
	rows := collectRows(t, buildTestXLSX(t, sheet, buildOptions{}), ReadOptions{Location: time.UTC})
	expectValues(t, rows[0].Values, true, false, "#DIV/0!", "text", utcDate(2024, 3, 5, 10, 0, 0, 0), 2.0)
}

func TestMissingReferencesAreCountedAndBlankRowsFillGaps(t *testing.T) {
	sheet := testSheet(`<row><c><v>1</v></c><c><v>2</v></c></row><row r="4"><c r="C4"><v>3</v></c></row><row/>`)
	file := buildTestXLSX(t, sheet, buildOptions{})
	plain := collectRows(t, file, ReadOptions{})
	if len(plain) != 3 || plain[0].Number != 1 || plain[1].Number != 4 || plain[2].Number != 5 || len(plain[2].Values) != 0 {
		t.Fatalf("rows: %+v", plain)
	}
	expectValues(t, plain[1].Values, nil, nil, 3.0)
	blanks := collectRows(t, file, ReadOptions{BlankRows: true})
	var numbers []int
	for _, row := range blanks {
		numbers = append(numbers, row.Number)
	}
	if len(numbers) != 5 || numbers[1] != 2 || numbers[4] != 5 {
		t.Fatalf("numbers: %v", numbers)
	}
}

func TestBlankRowsDoesNotBuildAListForALargeGap(t *testing.T) {
	sheet := testSheet(`<row r="1"><c r="A1"><v>1</v></c></row><row r="1000000"><c r="A1000000"><v>2</v></c></row>`)
	workbook := openTestWorkbook(t, buildTestXLSX(t, sheet, buildOptions{}))
	count, last := 0, 0
	for row, err := range workbook.Rows(ReadOptions{BlankRows: true}) {
		if err != nil {
			t.Fatal(err)
		}
		count++
		last = row.Number
		if count == 10 {
			break
		}
	}
	if count != 10 || last != 10 {
		t.Fatalf("count %d last %d", count, last)
	}
}

func TestDateSystem1904AndStylesDecideDates(t *testing.T) {
	styles := `<styleSheet xmlns="` + mainNamespace + `"><numFmts count="2"><numFmt numFmtId="164" formatCode="0.00&quot;d&quot;"/><numFmt numFmtId="165" formatCode="[h]:mm"/></numFmts>` +
		`<cellXfs count="4"><xf numFmtId="0"/><xf numFmtId="14"/><xf numFmtId="164"/><xf numFmtId="165"/></cellXfs></styleSheet>`
	sheet := testSheet(`<row r="1"><c r="A1" s="0"><v>1</v></c><c r="B1" s="1"><v>0</v></c><c r="C1" s="2"><v>1</v></c><c r="D1" s="3"><v>1.5</v></c></row>`)
	rows := collectRows(t, buildTestXLSX(t, sheet, buildOptions{styles: styles, date1904: true}), ReadOptions{Location: time.UTC})
	expectValues(t, rows[0].Values, 1.0, utcDate(1904, 1, 1, 0, 0, 0, 0), 1.0, utcDate(1904, 1, 2, 12, 0, 0, 0))
}

func TestDateFormatDetection(t *testing.T) {
	for _, code := range []string{"yyyy-mm-dd", "h:mm", "d/m/yy", "[h]:mm:ss", "[mm]:ss", `dd"th"`, "mmm d, yyyy", "[$-409]d mmmm"} {
		if !isDateFormatCode([]byte(code)) {
			t.Errorf("%q must be a date format", code)
		}
	}
	for _, code := range []string{"General", "0.00", "#,##0", "0.00%", "@", `0 "days"`, `0\m`, "[Red]0.0", `"d"0`, "0.00E+00"} {
		if isDateFormatCode([]byte(code)) {
			t.Errorf("%q must not be a date format", code)
		}
	}
}

func TestSerialNumbers(t *testing.T) {
	cases := []struct {
		serial float64
		want   string
	}{
		{1, "1900-01-01T00:00:00.000Z"},
		{59, "1900-02-28T00:00:00.000Z"},
		{61, "1900-03-01T00:00:00.000Z"},
		{25569, "1970-01-01T00:00:00.000Z"},
	}
	for _, c := range cases {
		moment, ok := serialToDate(c.serial, false, time.UTC)
		if !ok || moment.Format("2006-01-02T15:04:05.000Z") != c.want {
			t.Errorf("serial %v: got %v", c.serial, moment)
		}
	}
	for _, serial := range []float64{-1, 3000000, math.NaN()} {
		if _, ok := serialToDate(serial, false, time.UTC); ok {
			t.Errorf("serial %v must stay a number", serial)
		}
	}
}

func TestJSNumberRules(t *testing.T) {
	good := map[string]float64{"12": 12, " 1.5 ": 1.5, "1e3": 1000, ".5": 0.5, "5.": 5, "0x1F": 31, "-3": -3, "Infinity": math.Inf(1), "1e999": math.Inf(1), "": 0}
	for text, want := range good {
		got, ok := jsToNumber([]byte(text))
		if !ok || got != want {
			t.Errorf("%q: got %v %v", text, got, ok)
		}
	}
	for _, text := range []string{"abc", "1_0", "0x", "1e", "--1", "NaN", "inf", "1 2"} {
		if _, ok := jsToNumber([]byte(text)); ok {
			t.Errorf("%q must not be a number", text)
		}
	}
}

func TestObjectsHeaderRowEmptyAndDuplicateNames(t *testing.T) {
	sheet := testSheet(`<row r="2"><c r="A2" t="inlineStr"><is><t>skip me</t></is></c></row>` +
		`<row r="3"><c r="A3" t="inlineStr"><is><t>name</t></is></c><c r="C3" t="inlineStr"><is><t>name</t></is></c><c r="D3"><v>7</v></c></row>` +
		`<row r="4"><c r="A4"><v>1</v></c><c r="B4"><v>2</v></c><c r="C4"><v>3</v></c><c r="D4"><v>4</v></c><c r="E4"><v>5</v></c></row>` +
		`<row r="5"/><row r="6"><c r="A6"><v>9</v></c></row>`)
	file := temporaryXLSX(t, buildTestXLSX(t, sheet, buildOptions{}))
	var objects []ReadObject
	for object, err := range ReadObjects(file, ReadOptions{HeaderRow: 3}) {
		if err != nil {
			t.Fatal(err)
		}
		objects = append(objects, object)
	}
	if len(objects) != 2 || strings.Join(objects[0].Keys, "|") != "name|B|name_2|7" {
		t.Fatalf("objects: %+v", objects)
	}
	expectValues(t, objects[0].Values, 1.0, 2.0, 3.0, 4.0)
	expectValues(t, objects[1].Values, 9.0, nil, nil, nil)
	first := []ReadObject{}
	for object, err := range ReadObjects(file, ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		first = append(first, object)
	}
	if len(first) != 3 || first[0].Keys[0] != "skip me" || len(first[0].Keys) != 1 {
		t.Fatalf("first: %+v", first)
	}
	value, found := first[0].Get("skip me")
	if text, _ := value.AsText(); !found || text != "name" {
		t.Errorf("Get: %v %v", value, found)
	}
	if len(first[0].Map()) != 1 {
		t.Errorf("Map: %v", first[0].Map())
	}
}

func TestObjectsEmptyHeaderRowFails(t *testing.T) {
	sheet := testSheet(`<row r="1"><c r="A1"><v>1</v></c></row><row r="3"><c r="A3"><v>1</v></c></row>`)
	file := temporaryXLSX(t, buildTestXLSX(t, sheet, buildOptions{}))
	var failure error
	for _, err := range ReadObjects(file, ReadOptions{HeaderRow: 2}) {
		failure = err
	}
	if failure == nil || !strings.Contains(failure.Error(), "header row 2 is empty") {
		t.Fatalf("got %v", failure)
	}
}

func TestSourcesGiveTheSameRows(t *testing.T) {
	path := writeTestFile(t, func(writer *Writer) {
		if err := writer.WriteObjects([]map[string]any{{"a": "x", "b": 2}}, ObjectColumn{Key: "a"}, ObjectColumn{Key: "b"}); err != nil {
			t.Fatal(err)
		}
	})
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := readPathRows(t, path, ReadOptions{})
	fromBytes := collectRows(t, content, ReadOptions{})
	stream, err := OpenWorkbookStream(bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	var fromStream []ReadRow
	for row, err := range stream.Rows(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		fromStream = append(fromStream, row)
	}
	for _, rows := range [][]ReadRow{fromBytes, fromStream} {
		if len(rows) != len(want) {
			t.Fatalf("got %d rows, want %d", len(rows), len(want))
		}
		for index := range rows {
			expectValues(t, rows[index].Values, textsOf(want[index].Values)...)
		}
	}
}

func TestSharedStringsThroughRelationships(t *testing.T) {
	sheet := testSheet(`<row r="1"><c r="A1" t="s"><v>1</v></c><c r="B1" t="s"><v>0</v></c></row>`)
	rows := collectRows(t, buildTestXLSX(t, sheet, buildOptions{sharedStrings: testSharedStrings([]string{"zero", "one"})}), ReadOptions{})
	expectValues(t, rows[0].Values, "one", "zero")
}

func TestSharedStringsKeepRichTextAndEmptyStrings(t *testing.T) {
	sharedXML := `<sst xmlns="` + mainNamespace + `"><si><t></t></si><si><r><t>a</t></r><r><t> b</t></r><rPh><t>skip</t></rPh></si><si><t>_x0041_&amp;</t></si><si><t></t></si></sst>`
	sheet := testSheet(`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c><c r="D1" t="s"><v>3</v></c></row>`)
	rows := collectRows(t, buildTestXLSX(t, sheet, buildOptions{sharedStrings: sharedXML}), ReadOptions{})
	expectValues(t, rows[0].Values, "", "a b", "A&", "")
}

func TestSharedStringTableAcrossChunks(t *testing.T) {
	table := newSharedStringTable(1 << 30)
	var expected []string
	total := 0
	for index := 0; index < 5000; index++ {
		text := ""
		if index%7 != 0 {
			text = "string " + strings.Repeat("x", index%50) + string(rune('a'+index%26))
		}
		expected = append(expected, text)
		total += len(text)
		if err := table.add([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	table.finish()
	for index, want := range expected {
		if got, ok := table.get(index); !ok || got != want {
			t.Fatalf("string %d: got %q want %q", index, got, want)
		}
	}
	if _, ok := table.get(5000); ok {
		t.Error("an index past the end must not exist")
	}
	if table.bytes() != int64(total)+5000*6 {
		t.Errorf("bytes: %d", table.bytes())
	}
}

func TestEscapeDecoding(t *testing.T) {
	cases := map[string]string{
		"_x0041_":           "A",
		"_x005F_x0041_":     "_x0041_",
		"_xZZZZ_":           "_xZZZZ_",
		"_x000D_":           "\r",
		"_xD83D__xDE00_":    "\U0001F600",
		"_xD83D_ alone":     "� alone",
		"no escapes at all": "no escapes at all",
	}
	for input, want := range cases {
		got := string(appendDecodedEscapes(nil, []byte(input)))
		if got != want {
			t.Errorf("%q: got %q want %q", input, got, want)
		}
	}
}

func TestSheetByNameUnknownListsNames(t *testing.T) {
	file := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1"><v>1</v></c></row>`), buildOptions{})
	failure := readFailure(t, file, ReadOptions{Sheet: SheetByName("Nope")})
	if failure.Code != CodeUnknownSheet || !strings.Contains(failure.Message, `"Data"`) {
		t.Errorf("got %+v", failure)
	}
	if readFailure(t, file, ReadOptions{Sheet: SheetByIndex(3)}).Code != CodeUnknownSheet {
		t.Error("index 3 must fail")
	}
	if readFailure(t, file, ReadOptions{Sheet: SheetByIndex(-1)}).Code != CodeUnknownSheet {
		t.Error("index -1 must fail")
	}
}

func TestStoredEntriesRead(t *testing.T) {
	sheet := testSheet(`<row r="1"><c r="A1" t="inlineStr"><is><t>stored</t></is></c></row>`)
	rows := collectRows(t, buildTestXLSX(t, sheet, buildOptions{stored: true}), ReadOptions{})
	expectValues(t, rows[0].Values, "stored")
}

func TestByteOrderMarkAndNamespacePrefixes(t *testing.T) {
	sheet := "\xef\xbb\xbf" + `<?xml version="1.0"?><x:worksheet xmlns:x="` + mainNamespace + `"><x:sheetData><x:row r="1"><x:c r="A1"><x:v>5</x:v></x:c></x:row></x:sheetData></x:worksheet>`
	rows := collectRows(t, buildTestXLSX(t, sheet, buildOptions{}), ReadOptions{})
	expectValues(t, rows[0].Values, 5.0)
}

func TestCDATAAndCommentsInValues(t *testing.T) {
	sheet := testSheet(`<row r="1"><c r="A1" t="inlineStr"><is><t><![CDATA[a<b]]></t></is></c><!-- note --><c r="B1"><v>3</v></c></row>`)
	rows := collectRows(t, buildTestXLSX(t, sheet, buildOptions{}), ReadOptions{})
	expectValues(t, rows[0].Values, "a<b", 3.0)
}

func TestFixturesFromOtherWriters(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "read", "files", "*.xlsx"))
	if err != nil || len(files) == 0 {
		t.Skip("no fixtures")
	}
	for _, file := range files {
		if strings.Contains(filepath.Base(file), "bad-") {
			continue
		}
		workbook, err := OpenWorkbook(file)
		if err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		for _, sheet := range workbook.Sheets() {
			for _, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(sheet.Index)}) {
				if err != nil {
					t.Errorf("%s: %v", file, err)
					break
				}
			}
		}
		workbook.Close()
	}
}

func TestSheetElementWithIdAndPrefixedIdReadsTheRelationshipFromThePrefixedAttribute(t *testing.T) {
	workbook := `<workbook xmlns="` + mainNamespace + `" xmlns:r="` + relNamespace + `"><sheets><sheet name="Data" sheetId="1" id="rId2" r:id="rId1"/></sheets></workbook>`
	relationships := `<Relationship Id="rId2" Type="` + relNamespace + `/chartsheet" Target="chartsheets/sheet1.xml"/>`
	file := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1"><v>7</v></c></row>`), buildOptions{workbook: workbook, relationships: relationships})
	rows := collectRows(t, file, ReadOptions{})
	if len(rows) != 1 || len(rows[0].Values) != 1 {
		t.Fatalf("rows: %v", rows)
	}
	expectValues(t, rows[0].Values, 7.0)
}
