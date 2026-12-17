package xlsx

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var utcOptions = ReadOptions{Location: time.UTC}

func valuesOfXls(t testing.TB, file []byte, options ReadOptions) [][]any {
	t.Helper()
	rows := collectRows(t, file, options)
	result := make([][]any, len(rows))
	for index, row := range rows {
		result[index] = textsOf(row.Values)
	}
	return result
}

func expectXlsRows(t testing.TB, file []byte, options ReadOptions, want ...[]any) {
	t.Helper()
	got := valuesOfXls(t, file, options)
	if len(got) == 0 && len(want) == 0 {
		return
	}
	for index := range want {
		if want[index] == nil {
			want[index] = []any{}
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func valuesRow(values ...any) []any {
	if values == nil {
		return []any{}
	}
	return values
}

func xlsDate(year int, month time.Month, day, hour int) time.Time {
	return time.Date(year, month, day, hour, 0, 0, 0, time.UTC)
}

func TestOpenWorkbookGivesFormatXls(t *testing.T) {
	workbook := openTestWorkbook(t, simpleXls([][]byte{xNumber(0, 0, 7, 0)}, xlsSpec{}))
	if workbook.Format() != "xls" {
		t.Errorf("format %q", workbook.Format())
	}
	if !reflect.DeepEqual(workbook.Sheets(), []SheetInfo{{Name: "Data", Index: 0, State: SheetVisible, Type: SheetWorksheet}}) {
		t.Errorf("sheets %v", workbook.Sheets())
	}
	zipped := openTestWorkbook(t, buildTestXLSX(t, testSheet(`<row r="1"><c r="A1"><v>1</v></c></row>`), buildOptions{}))
	if zipped.Format() != "xlsx" {
		t.Errorf("format %q", zipped.Format())
	}
}

func TestXlsSourcesPathReaderAtAndStream(t *testing.T) {
	file := simpleXls([][]byte{xLabel(0, 0, "name", 0), xLabel(0, 1, "qty", 0), xLabel(1, 0, "apple", 0), xNumber(1, 1, 3, 0)}, xlsSpec{})
	path := filepath.Join(t.TempDir(), "input.xls")
	if err := os.WriteFile(path, file, 0o600); err != nil {
		t.Fatal(err)
	}
	want := [][]any{{"name", "qty"}, {"apple", 3.0}}
	var fromPath [][]any
	for row, err := range ReadRows(path, ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		fromPath = append(fromPath, textsOf(row.Values))
	}
	if !reflect.DeepEqual(fromPath, want) {
		t.Errorf("path: %v", fromPath)
	}
	if got := valuesOfXls(t, file, ReadOptions{}); !reflect.DeepEqual(got, want) {
		t.Errorf("reader: %v", got)
	}
	workbook, err := OpenWorkbookStream(&chunkReader{data: file, size: 700})
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	var fromStream [][]any
	for row, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		fromStream = append(fromStream, textsOf(row.Values))
	}
	if !reflect.DeepEqual(fromStream, want) {
		t.Errorf("stream: %v", fromStream)
	}
	var objects []map[string]any
	for object, err := range ReadObjects(path, ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		entry := map[string]any{}
		for key, value := range object.Map() {
			entry[key] = textsOf([]Value{value})[0]
		}
		objects = append(objects, entry)
	}
	if !reflect.DeepEqual(objects, []map[string]any{{"name": "apple", "qty": 3.0}}) {
		t.Errorf("objects: %v", objects)
	}
}

func TestSheetsListChartAndMacroSheetsAndRefuseThemOnRead(t *testing.T) {
	file := buildXls(xlsSpec{sheets: []xlsSheetSpec{
		{name: "First"},
		{name: "Second", state: 1},
		{name: "Chart", dt: 2, state: 2},
		{name: "Macro", dt: 1},
		{name: "Module1", dt: 6},
		{name: "Last", records: [][]byte{xNumber(0, 0, 1, 0)}},
	}}, cfbOptions{})
	workbook := openTestWorkbook(t, file)
	want := []SheetInfo{
		{Name: "First", Index: 0, State: SheetVisible, Type: SheetWorksheet},
		{Name: "Second", Index: 1, State: SheetHidden, Type: SheetWorksheet},
		{Name: "Chart", Index: 2, State: SheetVeryHidden, Type: SheetChartsheet},
		{Name: "Macro", Index: 3, State: SheetVisible, Type: SheetOther},
		{Name: "Last", Index: 4, State: SheetVisible, Type: SheetWorksheet},
	}
	if !reflect.DeepEqual(workbook.Sheets(), want) {
		t.Fatalf("sheets %v", workbook.Sheets())
	}
	expectXlsRows(t, file, ReadOptions{Sheet: SheetByName("Last")}, valuesRow(1.0))
	chart := readFailure(t, file, ReadOptions{Sheet: SheetByName("Chart")})
	if chart.Code != CodeUnsupported || chart.Message != `The sheet "Chart" is a chart sheet. It has no rows.` {
		t.Errorf("Chart: %v", chart)
	}
	macro := readFailure(t, file, ReadOptions{Sheet: SheetByName("Macro")})
	if macro.Code != CodeUnsupported || !strings.Contains(macro.Message, `The sheet "Macro" is not a worksheet. It is a macro sheet`) {
		t.Errorf("Macro: %v", macro)
	}
}

func TestXlsStrings(t *testing.T) {
	file := simpleXls([][]byte{xLabelSST(0, 0, 1, 0), xLabelSST(0, 1, 0, 0)}, xlsSpec{sst: sstRecords(sstStrings("alpha", "beta"), sstOptions{})})
	expectXlsRows(t, file, ReadOptions{}, valuesRow("beta", "alpha"))

	rich := biffRecord(0x00d6, append(append(xBody(0, 1, 0, 0), xlString("rich", false)...), 1, 0, 0, 0, 0, 0))
	expectXlsRows(t, simpleXls([][]byte{xLabel(0, 0, "plain", 0), rich}, xlsSpec{}), ReadOptions{}, valuesRow("plain", "rich"))

	compressed := biffRecord(0x0204, append(xBody(0, 0, 0, 0), xlStringHigh("café", false, false)...))
	uncompressed := biffRecord(0x0204, append(xBody(0, 1, 0, 0), xlStringHigh("café", true, false)...))
	expectXlsRows(t, simpleXls([][]byte{compressed, uncompressed}, xlsSpec{}), ReadOptions{}, valuesRow("café", "café"))
}

func TestXlsSharedStringsAcrossContinue(t *testing.T) {
	counts := make([]byte, 8)
	le.PutUint32(counts, 2)
	le.PutUint32(counts[4:], 2)
	first := biffRecord(0x00fc, append(append(counts, 6, 0, 0), []byte("abc")...))
	second := biffRecord(0x003c, append(append([]byte{1}, 'd', 0, 'e', 0, 'f', 0), xlString("tail", false)...))
	file := simpleXls([][]byte{xLabelSST(0, 0, 0, 0), xLabelSST(0, 1, 1, 0)}, xlsSpec{sst: [][]byte{first, second}})
	expectXlsRows(t, file, ReadOptions{}, valuesRow("abcdef", "tail"))

	long := strings.Repeat("a", 120)
	wide := strings.Repeat("é日本", 40)
	generated := simpleXls([][]byte{xLabelSST(0, 0, 0, 0), xLabelSST(0, 1, 1, 0), xLabelSST(0, 2, 2, 0)},
		xlsSpec{sst: sstRecords([]sstString{{text: long}, {text: wide, forceHigh: true}, {text: "tail"}}, sstOptions{maxRecordBytes: 64})})
	expectXlsRows(t, generated, ReadOptions{}, valuesRow(long, wide, "tail"))

	for split := 1; split <= 2; split++ {
		sst := sstRecords([]sstString{{text: "one"}, {text: "two"}, {text: "three", runs: 2}}, sstOptions{splitInHeader: split})
		if len(sst) < 2 {
			t.Fatalf("split %d: %d records", split, len(sst))
		}
		file := simpleXls([][]byte{xLabelSST(0, 0, 0, 0), xLabelSST(0, 1, 1, 0), xLabelSST(0, 2, 2, 0)}, xlsSpec{sst: sst})
		expectXlsRows(t, file, ReadOptions{}, valuesRow("one", "two", "three"))
	}

	skipped := sstRecords([]sstString{{text: "rich text", runs: 40, ext: 150}, {text: "after"}, {text: "日本", forceHigh: true, ext: 90}, {text: "end"}}, sstOptions{maxRecordBytes: 50})
	file = simpleXls([][]byte{xLabelSST(0, 0, 0, 0), xLabelSST(0, 1, 1, 0), xLabelSST(0, 2, 2, 0), xLabelSST(0, 3, 3, 0)}, xlsSpec{sst: skipped})
	expectXlsRows(t, file, ReadOptions{}, valuesRow("rich text", "after", "日本", "end"))
}

func TestXlsSurrogatePairAcrossContinueStaysOnePair(t *testing.T) {
	text := strings.Repeat("a", 20) + "😀" + "b"
	sst := sstRecords([]sstString{{text: text, forceHigh: true}}, sstOptions{maxRecordBytes: 8 + 3 + 41})
	if len(sst) < 2 {
		t.Fatal("the string must cross a record end")
	}
	file := simpleXls([][]byte{xLabelSST(0, 0, 0, 0)}, xlsSpec{sst: sst})
	expectXlsRows(t, file, ReadOptions{}, valuesRow(text))
}

func TestXlsNumbers(t *testing.T) {
	floatRK := func(value float64, scaled bool) uint32 {
		rk := uint32(math.Float64bits(value)>>32) & 0xfffffffc
		if scaled {
			rk |= 1
		}
		return rk
	}
	records := [][]byte{
		xRK(0, 0, mustRK(5), 0), xRK(0, 1, mustRK(-7), 0), xRK(0, 2, mustRK(123.45), 0), xRK(0, 3, mustRK(-0.5), 0),
		xRK(0, 4, floatRK(1.5, false), 0), xRK(0, 5, floatRK(1.5, true), 0), xRK(0, 6, mustRK(536870911), 0),
	}
	expectXlsRows(t, simpleXls(records, xlsSpec{}), ReadOptions{}, valuesRow(5.0, -7.0, 123.45, -0.5, 1.5, 0.015, 536870911.0))

	file := simpleXls([][]byte{xMulRK(0, 1, []rkCell{{mustRK(44270), 1}, {mustRK(44270), 0}})}, xlsSpec{xfFormats: []int{0, 14}})
	expectXlsRows(t, file, utcOptions, valuesRow(nil, xlsDate(2021, 3, 15, 0), 44270.0))

	expectXlsRows(t, simpleXls([][]byte{xNumber(0, 0, 3.14159, 0), xNumber(0, 1, -1e-10, 0), xNumber(0, 2, 1e15, 0)}, xlsSpec{}), ReadOptions{}, valuesRow(3.14159, -1e-10, 1e15))
}

func TestXlsBooleansErrorsAndFormulas(t *testing.T) {
	codes := []int{0x07, 0x2a, 0x00, 0x0f, 0x17, 0x1d, 0x24, 0x2b, 0x55}
	records := [][]byte{xBoolErr(0, 0, 1, false, 0), xBoolErr(0, 1, 0, false, 0)}
	for index, code := range codes {
		records = append(records, xBoolErr(0, 2+index, code, true, 0))
	}
	expectXlsRows(t, simpleXls(records, xlsSpec{}), ReadOptions{},
		valuesRow(true, false, "#DIV/0!", "#N/A", "#NULL!", "#VALUE!", "#REF!", "#NAME?", "#NUM!", "#GETTING_DATA", "#N/A"))

	formulas := [][]byte{xFormulaNumber(0, 0, 3, 0), xFormulaSpecial(0, 1, 0, 0, 0)}
	formulas = append(formulas, xStringResult("abc")...)
	formulas = append(formulas, xFormulaSpecial(0, 2, 3, 0, 0), xFormulaSpecial(0, 3, 1, 1, 0), xFormulaSpecial(0, 4, 2, 0x07, 0))
	expectXlsRows(t, simpleXls(formulas, xlsSpec{}), ReadOptions{}, valuesRow(3.0, "abc", "", true, "#DIV/0!"))

	text := "split result é text"
	split := append([][]byte{xFormulaSpecial(0, 0, 0, 0, 0)}, xStringResult(text, 4, 9)...)
	split = append(split, xNumber(0, 1, 2, 0))
	expectXlsRows(t, simpleXls(split, xlsSpec{}), ReadOptions{}, valuesRow(text, 2.0))
	wide := append([][]byte{xFormulaSpecial(0, 0, 0, 0, 0)}, xStringResult("日本語文", 2)...)
	wide = append(wide, xNumber(0, 1, 2, 0))
	expectXlsRows(t, simpleXls(wide, xlsSpec{}), ReadOptions{}, valuesRow("日本語文", 2.0))

	between := append([][]byte{xFormulaSpecial(0, 0, 0, 0, 0), biffRecord(0x04bc, make([]byte, 12)), biffRecord(0x0221, make([]byte, 14))}, xStringResult("kept")...)
	between = append(between, xNumber(0, 1, 2, 0))
	expectXlsRows(t, simpleXls(between, xlsSpec{}), ReadOptions{}, valuesRow("kept", 2.0))

	expectXlsRows(t, simpleXls([][]byte{xFormulaSpecial(0, 0, 0, 0, 0), xNumber(0, 1, 5, 0)}, xlsSpec{}), ReadOptions{}, valuesRow(nil, 5.0))
	expectXlsRows(t, simpleXls([][]byte{xFormulaSpecial(0, 0, 0, 0, 0)}, xlsSpec{}), ReadOptions{}, valuesRow())
}

func TestXlsDates(t *testing.T) {
	file := simpleXls([][]byte{xNumber(0, 0, 44270, 1), xNumber(0, 1, 44270.75, 2), xNumber(0, 2, 44270, 3)}, xlsSpec{xfFormats: []int{0, 14, 22, 2}})
	expectXlsRows(t, file, utcOptions, valuesRow(xlsDate(2021, 3, 15, 0), xlsDate(2021, 3, 15, 18), 44270.0))

	formats := []xlsFormat{{164, "yyyy-mm-dd"}, {165, `0.00" days"`}}
	for _, after := range []bool{false, true} {
		file := simpleXls([][]byte{xNumber(0, 0, 44270, 1), xNumber(0, 1, 44270, 2)}, xlsSpec{formats: formats, xfFormats: []int{0, 164, 165}, formatsAfterX: after})
		expectXlsRows(t, file, utcOptions, valuesRow(xlsDate(2021, 3, 15, 0), 44270.0))
	}

	styled := simpleXls([][]byte{xNumber(0, 0, 44270, 5), xNumber(0, 1, 44270, 4)}, xlsSpec{xfFormats: []int{0, 0, 0, 0, 0, 14}})
	expectXlsRows(t, styled, utcOptions, valuesRow(xlsDate(2021, 3, 15, 0), 44270.0))

	dated := simpleXls([][]byte{xNumber(0, 0, 44270, 1)}, xlsSpec{xfFormats: []int{0, 14}})
	expectXlsRows(t, dated, ReadOptions{SerialDates: true}, valuesRow(44270.0))

	expectXlsRows(t, simpleXls([][]byte{xNumber(0, 0, 0, 1)}, xlsSpec{xfFormats: []int{0, 14}, date1904: true}), utcOptions, valuesRow(xlsDate(1904, 1, 1, 0)))
	expectXlsRows(t, simpleXls([][]byte{xNumber(0, 0, 1000, 1)}, xlsSpec{xfFormats: []int{0, 14}}), utcOptions, valuesRow(xlsDate(1902, 9, 26, 0)))

	noon := simpleXls([][]byte{xNumber(0, 0, 44270.5, 1)}, xlsSpec{xfFormats: []int{0, 22}})
	expectXlsRows(t, noon, utcOptions, valuesRow(xlsDate(2021, 3, 15, 12)))
	expectXlsRows(t, noon, ReadOptions{Location: time.Local}, valuesRow(time.Date(2021, 3, 15, 12, 0, 0, 0, time.Local)))
}

func TestXlsRowsAndCells(t *testing.T) {
	file := simpleXls([][]byte{xBlank(0, 0), xMulBlank(0, 1, 2), xNumber(0, 3, 5, 0), xMulBlank(1, 0, 3)}, xlsSpec{})
	rows := collectRows(t, file, ReadOptions{})
	if len(rows) != 2 || rows[0].Number != 1 || rows[1].Number != 2 || len(rows[0].Values) != 4 || len(rows[1].Values) != 0 {
		t.Errorf("blank cells: %+v", rows)
	}

	empty := simpleXls([][]byte{xRow(0), xRow(1), xNumber(0, 0, 1, 0), xRow(3)}, xlsSpec{})
	rows = collectRows(t, empty, ReadOptions{})
	var numbers []int
	for _, row := range rows {
		numbers = append(numbers, row.Number)
	}
	if !reflect.DeepEqual(numbers, []int{1, 2, 4}) {
		t.Errorf("row numbers %v", numbers)
	}

	gaps := simpleXls([][]byte{xNumber(1, 0, 1, 0), xNumber(4, 0, 2, 0)}, xlsSpec{})
	numbers = nil
	for _, row := range collectRows(t, gaps, ReadOptions{}) {
		numbers = append(numbers, row.Number)
	}
	if !reflect.DeepEqual(numbers, []int{2, 5}) {
		t.Errorf("row numbers %v", numbers)
	}
	numbers = nil
	for _, row := range collectRows(t, gaps, ReadOptions{BlankRows: true}) {
		numbers = append(numbers, row.Number)
	}
	if !reflect.DeepEqual(numbers, []int{1, 2, 3, 4, 5}) {
		t.Errorf("blank rows %v", numbers)
	}

	expectXlsRows(t, simpleXls([][]byte{xNumber(0, 0, 1, 0), xBlank(0, 5)}, xlsSpec{}), ReadOptions{}, valuesRow(1.0))
	expectXlsRows(t, simpleXls([][]byte{xNumber(0, 2, 3, 0), xNumber(0, 0, 1, 0)}, xlsSpec{}), ReadOptions{}, valuesRow(1.0, nil, 3.0))
	sorted := simpleXls([][]byte{xNumber(5, 0, 6, 0), xNumber(1, 0, 2, 0), xNumber(3, 0, 4, 0), xNumber(1, 1, 22, 0)}, xlsSpec{})
	expectXlsRows(t, sorted, ReadOptions{}, valuesRow(2.0, 22.0), valuesRow(4.0), valuesRow(6.0))
	expectXlsRows(t, simpleXls([][]byte{xNumber(0, 0, 1, 0), xLabel(0, 0, "second", 0)}, xlsSpec{}), ReadOptions{}, valuesRow("second"))
}

func TestXlsEmbeddedChartSubstreamAndIgnoredRecords(t *testing.T) {
	records := [][]byte{xNumber(0, 0, 1, 0), bofRecord(0x0020, 0x0600), xNumber(0, 5, 99, 0), xNumber(9, 0, 99, 0), bofRecord(0x0020, 0x0600), xNumber(0, 6, 98, 0), eofRecord, eofRecord, xNumber(1, 0, 2, 0)}
	expectXlsRows(t, simpleXls(records, xlsSpec{}), ReadOptions{}, valuesRow(1.0), valuesRow(2.0))

	merged := biffRecord(0x00e5, []byte{1, 0, 0, 0, 0, 0, 2, 0, 0, 0})
	expectXlsRows(t, simpleXls([][]byte{xLabel(0, 0, "merged", 0), merged}, xlsSpec{}), ReadOptions{}, valuesRow("merged"))

	codepage := biffRecord(0x0042, []byte{0xa4, 0x03})
	file := simpleXls([][]byte{xLabel(0, 0, "café", 0), xLabelSST(0, 1, 0, 0)}, xlsSpec{extraGlobals: [][]byte{codepage}, sst: sstRecords(sstStrings("日本"), sstOptions{})})
	expectXlsRows(t, file, ReadOptions{}, valuesRow("café", "日本"))
}

func TestXlsObjectsUseTheHeaderRow(t *testing.T) {
	file := simpleXls([][]byte{xLabel(0, 0, "id", 0), xLabel(0, 1, "name", 0), xNumber(1, 0, 1, 0), xLabel(1, 1, "a", 0), xNumber(2, 0, 2, 0)}, xlsSpec{})
	workbook := openTestWorkbook(t, file)
	var got []map[string]any
	for object, err := range workbook.Objects(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		entry := map[string]any{}
		for key, value := range object.Map() {
			entry[key] = textsOf([]Value{value})[0]
		}
		got = append(got, entry)
	}
	if !reflect.DeepEqual(got, []map[string]any{{"id": 1.0, "name": "a"}, {"id": 2.0, "name": nil}}) {
		t.Errorf("objects %v", got)
	}
}

func TestXlsLastRowAndColumn(t *testing.T) {
	rows := collectRows(t, simpleXls([][]byte{xNumber(0, 0, 1, 0), xLabel(65535, 255, "corner", 0)}, xlsSpec{}), ReadOptions{})
	if len(rows) != 2 || rows[1].Number != 65536 || len(rows[1].Values) != 256 {
		t.Fatalf("rows %+v", rows)
	}
	if text, _ := rows[1].Values[255].AsText(); text != "corner" {
		t.Errorf("text %q", text)
	}
}

func TestXlsSharedStringLimitNamesTheOption(t *testing.T) {
	var strs []sstString
	for index := 0; index < 200; index++ {
		strs = append(strs, sstString{text: strings.Repeat(fmt.Sprintf("string number %d ", index), 10)})
	}
	file := simpleXls([][]byte{xLabelSST(0, 0, 0, 0)}, xlsSpec{sst: sstRecords(strs, sstOptions{})})
	failure := readFailure(t, file, ReadOptions{MaxSharedStringBytes: 1000})
	if failure.Code != CodeLimit || !strings.Contains(failure.Message, "MaxSharedStringBytes") {
		t.Errorf("failure %v", failure)
	}
	expectXlsRows(t, file, ReadOptions{}, valuesRow(strs[0].text))
}

func TestXlsConvertsToCSVAndJSON(t *testing.T) {
	file := simpleXls([][]byte{xLabel(0, 0, "id", 0), xLabel(0, 1, "name", 0), xNumber(1, 0, 1, 0), xLabel(1, 1, "a,b", 0)}, xlsSpec{})
	var csv bytes.Buffer
	summary, err := XlsxToCSV(bytes.NewReader(file), &csv, XlsxToCSVOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if csv.String() != "id,name\r\n1,\"a,b\"\r\n" || summary.Rows != 2 || summary.Sheet != "Data" {
		t.Errorf("csv %q %+v", csv.String(), summary)
	}
	var json bytes.Buffer
	if _, err := XlsxToJSON(bytes.NewReader(file), &json, XlsxToJSONOptions{}); err != nil {
		t.Fatal(err)
	}
	if json.String() != "[{\"id\":1,\"name\":\"a,b\"}]\n" && !strings.Contains(json.String(), `"name":"a,b"`) {
		t.Errorf("json %q", json.String())
	}
}

func TestFormatFollowsTheContentNotTheName(t *testing.T) {
	directory := t.TempDir()
	legacy := filepath.Join(directory, "legacy.xlsx")
	if err := os.WriteFile(legacy, simpleXls([][]byte{xLabel(0, 0, "old format", 0)}, xlsSpec{}), 0o600); err != nil {
		t.Fatal(err)
	}
	modern := filepath.Join(directory, "modern.xls")
	zipped := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1" t="inlineStr"><is><t>new format</t></is></c></row>`), buildOptions{})
	if err := os.WriteFile(modern, zipped, 0o600); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{legacy: "old format", modern: "new format"} {
		for row, err := range ReadRows(path, ReadOptions{}) {
			if err != nil {
				t.Fatal(err)
			}
			if text, _ := row.Values[0].AsText(); text != want {
				t.Errorf("%s: %q", path, text)
			}
		}
	}
}

func TestXlsDefaultSheetIsTheFirstWorksheet(t *testing.T) {
	file := buildXls(xlsSpec{sheets: []xlsSheetSpec{
		{name: "Chart", dt: 2},
		{name: "Macro", dt: 1},
		{name: "Data", records: [][]byte{xNumber(0, 0, 9, 0)}},
	}}, cfbOptions{})
	expectXlsRows(t, file, ReadOptions{}, valuesRow(9.0))
	failure := readFailure(t, file, ReadOptions{Sheet: SheetByIndex(0)})
	if failure.Code != CodeUnsupported || failure.Message != `The sheet "Chart" is a chart sheet. It has no rows.` {
		t.Errorf("got %v", failure)
	}
}
