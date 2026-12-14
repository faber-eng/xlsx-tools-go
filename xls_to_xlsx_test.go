package xlsx

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func convertXlsRecords(t *testing.T, records [][]byte, options XlsToXlsxOptions, spec xlsSpec) (Result, []byte) {
	t.Helper()
	spec.sheets = []xlsSheetSpec{{name: "Source", records: records}}
	var output bytes.Buffer
	result, err := XlsToXlsx(bytes.NewReader(buildXls(spec, cfbOptions{})), &output, options)
	if err != nil {
		t.Fatal(err)
	}
	return result, output.Bytes()
}

func TestSkipRowsKeepsTheRowNumbersAndCountsTowardTheRowLimit(t *testing.T) {
	for _, sample := range []int{2, 1000} {
		var output bytes.Buffer
		writer, err := NewWriter(&output, Options{WidthSampleRows: sample, MaxRows: 1000})
		if err != nil {
			t.Fatal(err)
		}
		rows := []Row{
			{Cells: []Cell{{Value: Text("a")}}, Sparse: true},
			{Cells: []Cell{{Value: Text("b")}, {}, {Value: Text("c")}}, SkipRows: 10, Sparse: true},
			{Cells: []Cell{{Value: Text("d")}}, SkipRows: 100, Sparse: true},
			{Cells: []Cell{{Value: Text("e")}}, SkipRows: 100, Sparse: true},
		}
		if err := writer.WriteRows(rows); err != nil {
			t.Fatal(err)
		}
		if writer.RowCount() != 214 {
			t.Fatalf("%d rows", writer.RowCount())
		}
		if _, err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		xml := string(unzipParts(t, output.Bytes())["xl/worksheets/sheet1.xml"])
		for _, row := range []string{`<row r="1"`, `<row r="12"`, `<row r="113"`, `<row r="214"`} {
			if !strings.Contains(xml, row) {
				t.Errorf("sample %d: no %s", sample, row)
			}
		}
		if strings.Count(xml, "<row ") != 4 || strings.Contains(xml, `r="B12"`) || !strings.Contains(xml, `r="C12"`) {
			t.Errorf("sample %d: %s", sample, xml)
		}
	}
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{MaxRows: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("a")}}, SkipRows: 999}}); err != nil {
		t.Fatal(err)
	}
	err = writer.WriteRows([]Row{{SkipRows: 1}})
	var limit *SheetRowLimitError
	if !errors.As(err, &limit) {
		t.Errorf("got %v", err)
	}
}

func TestXlsToXlsxCopiesValuesAndKeepsRowNumbers(t *testing.T) {
	records := [][]byte{
		xLabel(0, 0, "id", 0), xLabel(0, 1, "value", 0),
		xNumber(1, 0, 1, 0), xLabel(1, 1, "text", 0), xNumber(1, 2, 44270, 1), xBoolErr(1, 3, 1, false, 0), xBoolErr(1, 4, 7, true, 0),
		xNumber(4, 0, 4, 0),
	}
	options := XlsToXlsxOptions{ReadOptions: ReadOptions{Location: time.UTC}}
	result, output := convertXlsRecords(t, records, options, xlsSpec{xfFormats: []int{0, 14}})
	if result.Rows != 5 || len(result.Sheets) != 1 || result.Sheets[0].Name != "Source" {
		t.Errorf("result %+v", result)
	}
	var rows []ReadRow
	for row, err := range ReadRowsFromBytes(t, output, ReadOptions{Location: time.UTC, BlankRows: true}) {
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	if len(rows) != 5 || len(rows[2].Values) != 0 || len(rows[3].Values) != 0 {
		t.Fatalf("rows %d", len(rows))
	}
	expectValues(t, rows[0].Values, "id", "value")
	expectValues(t, rows[1].Values, 1.0, "text", xlsDate(2021, 3, 15, 0), true, "#DIV/0!")
	expectValues(t, rows[4].Values, 4.0)
	xml := string(unzipParts(t, output)["xl/worksheets/sheet1.xml"])
	if !strings.Contains(xml, `<pane`) || !strings.Contains(xml, `font-weight`) && !strings.Contains(string(unzipParts(t, output)["xl/styles.xml"]), "<b/>") {
		t.Errorf("no frozen header or bold style")
	}
}

func ReadRowsFromBytes(t *testing.T, file []byte, options ReadOptions) func(func(ReadRow, error) bool) {
	t.Helper()
	workbook := openTestWorkbook(t, file)
	return workbook.Rows(options)
}

func TestXlsToXlsxSheetOptionsAndOverflow(t *testing.T) {
	spec := xlsSpec{sheets: []xlsSheetSpec{
		{name: "One", records: [][]byte{xNumber(0, 0, 1, 0)}},
		{name: "Two", records: [][]byte{xNumber(0, 0, 2, 0)}},
	}}
	file := buildXls(spec, cfbOptions{})
	var named bytes.Buffer
	if _, err := XlsToXlsx(bytes.NewReader(file), &named, XlsToXlsxOptions{ReadOptions: ReadOptions{Sheet: SheetByName("Two")}, NoHeader: true}); err != nil {
		t.Fatal(err)
	}
	if got := openTestWorkbook(t, named.Bytes()).Sheets(); len(got) != 1 || got[0].Name != "Two" {
		t.Errorf("sheets %v", got)
	}
	var renamed bytes.Buffer
	if _, err := XlsToXlsx(bytes.NewReader(file), &renamed, XlsToXlsxOptions{ReadOptions: ReadOptions{Sheet: SheetByIndex(1)}, Writer: Options{SheetName: "Renamed"}}); err != nil {
		t.Fatal(err)
	}
	if got := openTestWorkbook(t, renamed.Bytes()).Sheets(); got[0].Name != "Renamed" {
		t.Errorf("sheets %v", got)
	}
	_, err := XlsToXlsx(bytes.NewReader(file), io.Discard, XlsToXlsxOptions{ReadOptions: ReadOptions{Sheet: SheetByName("None")}})
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeUnknownSheet {
		t.Errorf("got %v", err)
	}

	records := xlsNumberRows(10)
	long := buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Source", records: records}}}, cfbOptions{})
	result, err := XlsToXlsx(bytes.NewReader(long), io.Discard, XlsToXlsxOptions{Writer: Options{MaxRows: 4}, SheetOverflow: OverflowNewSheet})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, sheet := range result.Sheets {
		names = append(names, sheet.Name)
	}
	if strings.Join(names, ",") != "Source,Source (2),Source (3)" {
		t.Errorf("sheets %v", names)
	}
	_, err = XlsToXlsx(bytes.NewReader(long), io.Discard, XlsToXlsxOptions{Writer: Options{MaxRows: 4}})
	var limit *SheetRowLimitError
	if !errors.As(err, &limit) {
		t.Errorf("got %v", err)
	}
}

func TestXlsToXlsxWritesEarlyDatesAndTimesAsText(t *testing.T) {
	records := [][]byte{xNumber(0, 0, 0.5, 1), xNumber(0, 1, 30, 1), xNumber(0, 2, 61, 1)}
	_, output := convertXlsRecords(t, records, XlsToXlsxOptions{ReadOptions: ReadOptions{Location: time.UTC}, NoHeader: true}, xlsSpec{xfFormats: []int{0, 14}})
	for row, err := range ReadRowsFromBytes(t, output, ReadOptions{Location: time.UTC}) {
		if err != nil {
			t.Fatal(err)
		}
		expectValues(t, row.Values, "1899-12-30 12:00:00", "1900-01-30", xlsDate(1900, 3, 1, 0))
	}
}

func TestXlsToXlsxWritesNoXMLForMissingRowsAndEmptyCells(t *testing.T) {
	records := [][]byte{xLabel(0, 0, "h", 0), xNumber(0, 99, 1, 0), xNumber(19999, 99, 2, 0), xNumber(30000, 0, 3, 0), xLabel(30001, 50, "end", 0)}
	started := time.Now()
	result, output := convertXlsRecords(t, records, XlsToXlsxOptions{}, xlsSpec{})
	if time.Since(started) > time.Second {
		t.Errorf("took %v", time.Since(started))
	}
	if result.Rows != 30002 {
		t.Errorf("%d rows", result.Rows)
	}
	xml := string(unzipParts(t, output)["xl/worksheets/sheet1.xml"])
	if len(xml) >= 10000 || strings.Count(xml, "<row ") != 4 || len(regexp.MustCompile(`<c `).FindAllString(xml, -1)) != 5 {
		t.Errorf("%d bytes, %d rows", len(xml), strings.Count(xml, "<row "))
	}
	for _, row := range []string{`<row r="20000"`, `<row r="30001"`, `<row r="30002"`} {
		if !strings.Contains(xml, row) {
			t.Errorf("no %s", row)
		}
	}
	var lengths []int
	for row, err := range ReadRowsFromBytes(t, output, ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		lengths = append(lengths, len(row.Values))
	}
	if len(lengths) != 4 || lengths[0] != 100 || lengths[1] != 100 || lengths[2] != 1 || lengths[3] != 51 {
		t.Errorf("lengths %v", lengths)
	}
}

func TestXlsToXlsxStopsOnADamagedFileAndLeavesNoOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.xlsx")
	input := filepath.Join(t.TempDir(), "bad.xls")
	if err := os.WriteFile(input, []byte("<html></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := XlsFileToXlsxFile(input, path, XlsToXlsxOptions{})
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeUnsupported {
		t.Errorf("got %v", err)
	}
	if _, statErr := os.Stat(path); statErr == nil {
		t.Error("the output file must not exist")
	}
}

func TestXlsToXlsxRefusesASheetNameThatXlsxCannotHold(t *testing.T) {
	file := buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "", records: [][]byte{xNumber(0, 0, 1, 0)}}}}, cfbOptions{})
	_, err := XlsToXlsx(bytes.NewReader(file), io.Discard, XlsToXlsxOptions{})
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeBadXLS {
		t.Errorf("got %v", err)
	}
	if _, err := XlsToXlsx(bytes.NewReader(file), io.Discard, XlsToXlsxOptions{Writer: Options{SheetName: "Renamed"}}); err != nil {
		t.Errorf("renamed: %v", err)
	}
}

func TestXlsToXlsxDropsTheGapAtASheetBreak(t *testing.T) {
	records := [][]byte{xNumber(0, 0, 1, 0), xNumber(65535, 0, 2, 0)}
	file := buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: records}}}, cfbOptions{})
	var output bytes.Buffer
	result, err := XlsToXlsx(bytes.NewReader(file), &output, XlsToXlsxOptions{Writer: Options{MaxRows: 2}, SheetOverflow: OverflowNewSheet})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Sheets) != 2 || result.Sheets[0].Rows != 1 || result.Sheets[1].Rows != 2 {
		t.Errorf("%+v", result.Sheets)
	}
	if output.Len() > 10000 {
		t.Errorf("%d bytes", output.Len())
	}
}
