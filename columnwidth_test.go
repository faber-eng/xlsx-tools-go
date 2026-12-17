package xlsx

import (
	"bytes"
	"crypto/rand"
	"io"
	"math"
	"regexp"
	"strings"
	"testing"
	"time"
	"unsafe"
)

var columnWidthPattern = regexp.MustCompile(`<col min="(\d+)" max="\d+" width="([0-9.]+)"`)

func columnWidthsOf(t *testing.T, content []byte, sheet string) map[string]string {
	t.Helper()
	parts := unzipParts(t, content)
	sheetXML, found := parts["xl/worksheets/"+sheet+".xml"]
	if !found {
		t.Fatalf("no %s in %v", sheet, sortedKeys(parts))
	}
	widths := make(map[string]string)
	for _, match := range columnWidthPattern.FindAllSubmatch(sheetXML, -1) {
		widths[string(match[1])] = string(match[2])
	}
	return widths
}

func writeOneRow(t *testing.T, options Options, texts ...string) []byte {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	if err != nil {
		t.Fatal(err)
	}
	cells := make([]Cell, len(texts))
	for index, text := range texts {
		cells[index] = Cell{Value: Text(text)}
	}
	if err := writer.WriteRows([]Row{{Cells: cells}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func TestWideCharactersCountTwoAndALongestLineCounts(t *testing.T) {
	widths := columnWidthsOf(t, writeOneRow(t, Options{}, strings.Repeat("あ", 10), strings.Repeat("a", 10), "a\nbbbbbbbbbbbbbbb\nc", "\U0001F600\U0001F600"), "sheet1")
	if widths["1"] != "22.83203125" || widths["2"] != "12.83203125" || widths["3"] != "17.83203125" || widths["4"] != "10.83203125" {
		t.Errorf("%v", widths)
	}
}

func TestAutoWidthModes(t *testing.T) {
	long := strings.Repeat("a", 30)
	off := columnWidthsOf(t, writeOneRow(t, Options{AutoWidth: AutoWidthOff}, long), "sheet1")
	if len(off) != 0 {
		t.Errorf("AutoWidthOff: %v", off)
	}
	fixedOnly := columnWidthsOf(t, writeOneRow(t, Options{ColumnWidths: []float64{12}}, long, long), "sheet1")
	if len(fixedOnly) != 1 || fixedOnly["1"] != "12" {
		t.Errorf("default with fixed widths: %v", fixedOnly)
	}
	merged := columnWidthsOf(t, writeOneRow(t, Options{ColumnWidths: []float64{12}, AutoWidth: AutoWidthOn}, long, long), "sheet1")
	if merged["1"] != "12" || merged["2"] != "32.83203125" {
		t.Errorf("AutoWidthOn with fixed widths: %v", merged)
	}
	offWithFixed := columnWidthsOf(t, writeOneRow(t, Options{ColumnWidths: []float64{12}, AutoWidth: AutoWidthOff}, long, long), "sheet1")
	if len(offWithFixed) != 1 || offWithFixed["1"] != "12" {
		t.Errorf("AutoWidthOff with fixed widths: %v", offWithFixed)
	}
}

func TestMaxColumnWidthLimitsCalculatedWidths(t *testing.T) {
	long := strings.Repeat("a", 80)
	cases := []struct {
		max  float64
		want string
	}{
		{0, "50.83203125"},
		{20, "20.83203125"},
		{5, "5.83203125"},
		{1, "1.83203125"},
		{12.5, "13.33203125"},
		{255, "82.83203125"},
	}
	for _, test := range cases {
		widths := columnWidthsOf(t, writeOneRow(t, Options{MaxColumnWidth: test.max}, long, "b"), "sheet1")
		if widths["1"] != test.want {
			t.Errorf("max %v: want %s, got %v", test.max, test.want, widths)
		}
	}
	small := columnWidthsOf(t, writeOneRow(t, Options{MaxColumnWidth: 5}, long, "b"), "sheet1")
	if small["2"] != "5.83203125" {
		t.Errorf("a maximum under 10 sets the minimum: %v", small)
	}
	fixed := columnWidthsOf(t, writeOneRow(t, Options{MaxColumnWidth: 15, ColumnWidths: []float64{30}}, long, long), "sheet1")
	if fixed["1"] != "30" || len(fixed) != 1 {
		t.Errorf("fixed widths stay: %v", fixed)
	}
}

func TestInvalidAutoWidthAndMaxColumnWidthFail(t *testing.T) {
	for _, maximum := range []float64{-1, 0.5, 256, math.NaN(), math.Inf(1)} {
		_, err := NewWriter(io.Discard, Options{MaxColumnWidth: maximum})
		if err == nil || !strings.Contains(err.Error(), "maximum column width must be a number from 1 to 255") {
			t.Errorf("max %v: got %v", maximum, err)
		}
	}
	if _, err := NewWriter(io.Discard, Options{AutoWidth: AutoWidth(7)}); err == nil || !strings.Contains(err.Error(), "auto width must be") {
		t.Errorf("got %v", err)
	}
	writer, err := NewWriter(io.Discard, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("B", WithMaxColumnWidth(256)); err == nil {
		t.Error("AddSheet accepted a maximum of 256")
	}
	if err := writer.AddSheet("B", WithAutoWidth(AutoWidth(7))); err == nil {
		t.Error("AddSheet accepted a bad auto width")
	}
	if err := writer.Abort(nil); err != nil {
		t.Fatal(err)
	}
}

func TestAddSheetKeepsOrOverridesTheWidthOptions(t *testing.T) {
	long := strings.Repeat("a", 80)
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{MaxColumnWidth: 18})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("First"); err != nil {
		t.Fatal(err)
	}
	row := []Row{{Cells: []Cell{{Value: Text(long)}}}}
	if err := writer.WriteRows(row); err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("Second"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows(row); err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("Third", WithMaxColumnWidth(30), WithAutoWidth(AutoWidthOn)); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows(row); err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("Fourth", WithAutoWidth(AutoWidthOff)); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows(row); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"sheet1": "18.83203125", "sheet2": "50.83203125", "sheet3": "30.83203125"}
	for sheet, width := range want {
		if got := columnWidthsOf(t, output.Bytes(), sheet)["1"]; got != width {
			t.Errorf("%s: want %s, got %s", sheet, width, got)
		}
	}
	if got := columnWidthsOf(t, output.Bytes(), "sheet4"); len(got) != 0 {
		t.Errorf("sheet4: %v", got)
	}
}

func TestAutoWidthOffWritesRowsWithoutHoldingThemBack(t *testing.T) {
	reader, pipe := io.Pipe()
	writer, err := NewWriter(pipe, Options{AutoWidth: AutoWidthOff})
	if err != nil {
		t.Fatal(err)
	}
	received := make(chan int, 1)
	go func() {
		buffer := make([]byte, 1)
		count, _ := reader.Read(buffer)
		received <- count
		_, _ = io.Copy(io.Discard, reader)
	}()
	rows := make([]Row, 0, 4000)
	for index := range 4000 {
		rows = append(rows, Row{Cells: []Cell{{Value: Text(rand.Text() + rand.Text() + rand.Text() + strings.Repeat("x", index%7))}}})
	}
	if err := writer.WriteRows(rows); err != nil {
		t.Fatal(err)
	}
	select {
	case count := <-received:
		if count != 1 {
			t.Fatalf("want data before Close, got %d bytes", count)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no data reached the output before Close")
	}
	if err := writer.Abort(nil); err != nil {
		t.Fatal(err)
	}
}

func TestColspanCellsAndRowspanCellsInTheWidthRules(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	rows := []Row{
		{Cells: []Cell{{Value: Text(strings.Repeat("t", 40)), Colspan: 3}}},
		{Cells: []Cell{{Value: Text(strings.Repeat("r", 20)), Rowspan: 2}, {Value: Text("b")}}},
		{Cells: []Cell{{Value: Text("c")}}},
	}
	if err := writer.WriteRows(rows); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	widths := columnWidthsOf(t, output.Bytes(), "sheet1")
	if widths["1"] != "22.83203125" || widths["2"] != "10.83203125" || widths["3"] != "10.83203125" {
		t.Errorf("%v", widths)
	}
}

func TestOverflowSheetsKeepTheWidthOptions(t *testing.T) {
	csv := "name,note\n" + strings.Repeat(strings.Repeat("a", 60)+",b\n", 4)
	var output bytes.Buffer
	_, err := CSVToXlsx(strings.NewReader(csv), &output, CSVToXlsxOptions{
		Writer:        Options{MaxRows: 3, MaxColumnWidth: 15},
		SheetOverflow: OverflowNewSheet,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, sheet := range []string{"sheet1", "sheet2"} {
		if got := columnWidthsOf(t, output.Bytes(), sheet)["1"]; got != "15.83203125" {
			t.Errorf("%s: %s", sheet, got)
		}
	}
	output.Reset()
	_, err = CSVToXlsx(strings.NewReader(csv), &output, CSVToXlsxOptions{
		Writer:        Options{MaxRows: 3, AutoWidth: AutoWidthOff},
		SheetOverflow: OverflowNewSheet,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, sheet := range []string{"sheet1", "sheet2"} {
		if got := columnWidthsOf(t, output.Bytes(), sheet); len(got) != 0 {
			t.Errorf("%s: %v", sheet, got)
		}
	}
	output.Reset()
	_, err = JSONToXlsx(strings.NewReader(`[{"a":"`+strings.Repeat("a", 60)+`"},{"a":"b"},{"a":"c"},{"a":"d"}]`), &output, JSONToXlsxOptions{
		Writer:        Options{MaxRows: 3, MaxColumnWidth: 14},
		SheetOverflow: OverflowNewSheet,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := columnWidthsOf(t, output.Bytes(), "sheet1")["1"]; got != "14.83203125" {
		t.Errorf("sheet1: %s", got)
	}
	if got := columnWidthsOf(t, output.Bytes(), "sheet2")["1"]; got != "10.83203125" {
		t.Errorf("sheet2 keeps its own content: %s", got)
	}
}

func TestInvalidWidthOptionsFailInEveryConversion(t *testing.T) {
	bad := Options{MaxColumnWidth: 300}
	if _, err := CSVToXlsx(strings.NewReader("a\n1\n"), io.Discard, CSVToXlsxOptions{Writer: bad}); err == nil {
		t.Error("CSVToXlsx accepted a bad maximum")
	}
	if _, err := JSONToXlsx(strings.NewReader(`[{"a":1}]`), io.Discard, JSONToXlsxOptions{Writer: bad}); err == nil {
		t.Error("JSONToXlsx accepted a bad maximum")
	}
	if err := Convert(io.Discard, "<table><tr><td>a</td></tr></table>", bad); err == nil {
		t.Error("Convert accepted a bad maximum")
	}
}

func TestSpannedFlagDoesNotChangeTheCellSize(t *testing.T) {
	if size := unsafe.Sizeof(gridCell{}); size != 256 {
		t.Errorf("gridCell has %d bytes", size)
	}
}
