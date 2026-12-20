package xlsx

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const liveHeapLimit = 220 << 20

type pieceReader struct {
	head, unit, tail string
	count            int
	stage            int
	pending          string
}

func (r *pieceReader) Read(buffer []byte) (int, error) {
	for r.pending == "" {
		switch r.stage {
		case 0:
			r.pending = r.head
			r.stage = 1
		case 1:
			if r.count == 0 {
				r.stage = 2
				continue
			}
			r.pending = r.unit
			r.count--
		case 2:
			r.pending = r.tail
			r.stage = 3
		default:
			return 0, io.EOF
		}
	}
	count := copy(buffer, r.pending)
	r.pending = r.pending[count:]
	return count, nil
}

func repeatedLines(line string, count int) io.Reader {
	return &pieceReader{unit: line, count: count}
}

type liveHeapSampler struct {
	stop atomic.Bool
	peak atomic.Uint64
	done chan struct{}
}

func startLiveHeap() *liveHeapSampler {
	sampler := &liveHeapSampler{done: make(chan struct{})}
	go func() {
		var stats runtime.MemStats
		for !sampler.stop.Load() {
			runtime.GC()
			runtime.ReadMemStats(&stats)
			if stats.HeapInuse > sampler.peak.Load() {
				sampler.peak.Store(stats.HeapInuse)
			}
			time.Sleep(5 * time.Millisecond)
		}
		close(sampler.done)
	}()
	return sampler
}

func (s *liveHeapSampler) end() uint64 {
	s.stop.Store(true)
	<-s.done
	return s.peak.Load()
}

func expectLiveHeap(t *testing.T, run func() error) {
	t.Helper()
	runtime.GC()
	sampler := startLiveHeap()
	err := run()
	peak := sampler.end()
	if err != nil {
		t.Fatal(err)
	}
	if peak > liveHeapLimit {
		t.Fatalf("the live heap reached %d MB", peak>>20)
	}
}

func wideCSVLine(fields int, text string) string {
	return text + strings.Repeat(","+text, fields-1) + "\n"
}

func rowsBeforeSheetData(t *testing.T, limit int, build func() Row) int {
	t.Helper()
	writer, err := NewWriter(io.Discard, Options{WidthSampleRows: 100000})
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Abort(nil)
	for index := 1; index <= limit; index++ {
		if err := writer.WriteRows([]Row{build()}); err != nil {
			t.Fatal(err)
		}
		if !writer.workbook.sheet.sampling {
			return index
		}
	}
	return -1
}

func cellsRow(count int, cell Cell) func() Row {
	cells := make([]Cell, count)
	for index := range cells {
		cells[index] = cell
	}
	return func() Row { return Row{Cells: cells} }
}

func ceilDivide(total, step int) int {
	return (total + step - 1) / step
}

func TestWidthSampleStopsAtTheCellBudget(t *testing.T) {
	if got := rowsBeforeSheetData(t, 100, cellsRow(4096, Cell{Value: Text("a")})); got != widthSampleCells/4096 {
		t.Fatalf("got %d rows", got)
	}
	want := ceilDivide(widthSampleCells, 4095)
	if got := rowsBeforeSheetData(t, 100, cellsRow(4095, Cell{Value: Text("a")})); got != want {
		t.Fatalf("got %d rows, want %d", got, want)
	}
}

func TestWidthSampleStopsAtTheCharacterBudget(t *testing.T) {
	if got := rowsBeforeSheetData(t, 5000, cellsRow(1, Cell{Value: Text(strings.Repeat("a", 1024))})); got != widthSampleChars/1024 {
		t.Fatalf("got %d rows", got)
	}
	want := ceilDivide(widthSampleChars, 1023)
	if got := rowsBeforeSheetData(t, 5000, cellsRow(1, Cell{Value: Text(strings.Repeat("a", 1023))})); got != want {
		t.Fatalf("got %d rows, want %d", got, want)
	}
}

func TestWidthSampleCountsUTF16UnitsAndFormulas(t *testing.T) {
	astral := strings.Repeat("\U0001F600", 512)
	if got := rowsBeforeSheetData(t, 5000, cellsRow(1, Cell{Value: Text(astral)})); got != widthSampleChars/1024 {
		t.Fatalf("got %d rows", got)
	}
	formula := "1" + strings.Repeat("+1", 510) + "+11"
	if len(formula) != 1024 {
		t.Fatalf("formula length %d", len(formula))
	}
	if got := rowsBeforeSheetData(t, 5000, cellsRow(1, Cell{Value: Number(1), Formula: formula})); got != widthSampleChars/1024 {
		t.Fatalf("got %d rows", got)
	}
	if got := rowsBeforeSheetData(t, 5000, cellsRow(1, Cell{Value: Number(1)})); got != -1 {
		t.Fatalf("numbers count as no characters, got %d", got)
	}
}

func TestWidthSampleKeepsTheRowLimitUnderTheBudgets(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Abort(nil)
	row := cellsRow(10, Cell{Value: Text("abc")})
	for index := 1; index <= 999; index++ {
		if err := writer.WriteRows([]Row{row()}); err != nil {
			t.Fatal(err)
		}
	}
	if !writer.workbook.sheet.sampling {
		t.Fatal("the sample ended too early")
	}
	if err := writer.WriteRows([]Row{row()}); err != nil {
		t.Fatal(err)
	}
	if writer.workbook.sheet.sampling {
		t.Fatal("the sample did not end at 1,000 rows")
	}
}

func TestWidthSampleBudgetsRestartOnANewSheet(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{WidthSampleRows: 100000})
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Abort(nil)
	row := cellsRow(4096, Cell{Value: Text("a")})
	for sheet := 0; sheet < 2; sheet++ {
		if sheet > 0 {
			if err := writer.AddSheet("Second"); err != nil {
				t.Fatal(err)
			}
		}
		for index := 1; index < widthSampleCells/4096; index++ {
			if err := writer.WriteRows([]Row{row()}); err != nil {
				t.Fatal(err)
			}
		}
		if !writer.workbook.sheet.sampling {
			t.Fatalf("sheet %d: the sample ended one row early", sheet)
		}
		if err := writer.WriteRows([]Row{row()}); err != nil {
			t.Fatal(err)
		}
		if writer.workbook.sheet.sampling {
			t.Fatalf("sheet %d: the sample did not end at the budget", sheet)
		}
	}
}

func TestWidthSampleBudgetChangesTheColumnWidths(t *testing.T) {
	widthOfColumnD := func(longRow int) string {
		var output bytes.Buffer
		writer, err := NewWriter(&output, Options{})
		if err != nil {
			t.Fatal(err)
		}
		for index := 0; index < 200; index++ {
			cells := make([]Cell, 1000)
			for column := range cells {
				cells[column] = Cell{Value: Text("a")}
			}
			if index == longRow {
				cells[3] = Cell{Value: Text(strings.Repeat("w", 40))}
			}
			if err := writer.WriteRows([]Row{{Cells: cells}}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		match := regexp.MustCompile(`<col min="4" max="4" width="([0-9.]+)"`).FindStringSubmatch(sheetXML(t, output.Bytes(), 1))
		if match == nil {
			t.Fatal("column D has no width")
		}
		return match[1]
	}
	inside := widthOfColumnD(100)
	outside := widthOfColumnD(150)
	if inside == outside {
		t.Fatalf("a long value after the cut must not set the width: %s", inside)
	}
}

func TestJSONRecordValueLimitCountsOutsideStrings(t *testing.T) {
	over := &pieceReader{head: `{"a":[`, unit: "[],", count: 600000, tail: "0]}\n"}
	_, err := JSONToXlsx(over, io.Discard, JSONToXlsxOptions{Format: "ndjson"})
	var failure *ConvertError
	if !errors.As(err, &failure) || failure.Code != ConvertRecordTooBig || !strings.Contains(failure.Message, "more than 1048576 values") {
		t.Fatalf("got %v", err)
	}
	if failure.Record != 1 {
		t.Fatalf("record %d", failure.Record)
	}
	nested := &pieceReader{head: `[{"a":{`, unit: `"k":{},`, count: 600000, tail: `"z":1}}]`}
	if _, err := JSONToXlsx(nested, io.Discard, JSONToXlsxOptions{Format: "array"}); err == nil {
		t.Fatal("an object of nested objects over the limit must fail")
	}
	inString := `{"a":"` + strings.Repeat(",{[", 400000) + `"}` + "\n"
	if _, err := JSONToXlsx(strings.NewReader(inString), io.Discard, JSONToXlsxOptions{Format: "ndjson"}); err != nil {
		t.Fatalf("characters inside a string are not values: %v", err)
	}
}

func jsonValueRecord(values int) string {
	return `{"a":[` + strings.Repeat("0,", values-2) + "0]}\n"
}

func TestJSONRecordValueLimitBoundary(t *testing.T) {
	if _, err := JSONToXlsx(strings.NewReader(jsonValueRecord(jsonMaxRecordValues)), io.Discard, JSONToXlsxOptions{Format: "ndjson"}); err != nil {
		t.Fatalf("exactly the limit: %v", err)
	}
	if _, err := JSONToXlsx(strings.NewReader(jsonValueRecord(jsonMaxRecordValues+1)), io.Discard, JSONToXlsxOptions{Format: "ndjson"}); err == nil {
		t.Fatal("one value over the limit must fail")
	}
}

func TestJSONRecordValueCountResetsForEachRecord(t *testing.T) {
	record := jsonValueRecord(700000)
	input := io.MultiReader(strings.NewReader(record), strings.NewReader(record))
	if _, err := JSONToXlsx(input, io.Discard, JSONToXlsxOptions{Format: "ndjson"}); err != nil {
		t.Fatalf("two records under the limit: %v", err)
	}
	body := strings.TrimSuffix(record, "\n")
	array := "[" + body + "," + body + "]"
	if _, err := JSONToXlsx(strings.NewReader(array), io.Discard, JSONToXlsxOptions{Format: "array"}); err != nil {
		t.Fatalf("the separator comma is not a value: %v", err)
	}
}

func TestWideCSVKeepsTheLiveHeapSmall(t *testing.T) {
	skipUnderRace(t)
	expectLiveHeap(t, func() error {
		_, err := CSVToXlsx(repeatedLines(wideCSVLine(16384, "a"), 200), io.Discard, CSVToXlsxOptions{NoHeader: true})
		return err
	})
}

func TestWideNDJSONKeepsTheLiveHeapSmall(t *testing.T) {
	skipUnderRace(t)
	var line strings.Builder
	line.WriteString("{")
	for index := 0; index < 16384; index++ {
		if index > 0 {
			line.WriteString(",")
		}
		line.WriteString(`"k` + strconv.Itoa(index) + `":"v"`)
	}
	line.WriteString("}\n")
	expectLiveHeap(t, func() error {
		_, err := JSONToXlsx(repeatedLines(line.String(), 300), io.Discard, JSONToXlsxOptions{Format: "ndjson"})
		return err
	})
}

func TestWideWorkbookCopyKeepsTheLiveHeapSmall(t *testing.T) {
	skipUnderRace(t)
	var source bytes.Buffer
	writer, err := NewWriter(&source, Options{ColumnWidths: []float64{10}})
	if err != nil {
		t.Fatal(err)
	}
	cells := make([]Cell, 16384)
	for index := range cells {
		cells[index] = Cell{Value: Text("a")}
	}
	for range 120 {
		if err := writer.WriteRows([]Row{{Cells: cells}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	expectLiveHeap(t, func() error {
		workbook, err := OpenWorkbookReader(bytes.NewReader(source.Bytes()), int64(source.Len()))
		if err != nil {
			return err
		}
		_, err = workbook.ToXlsx(io.Discard, XlsToXlsxOptions{})
		return err
	})
}

func TestRaggedCSVKeepsTheLiveHeapSmall(t *testing.T) {
	skipUnderRace(t)
	input := io.MultiReader(strings.NewReader(strings.Repeat(",", 16383)+"\n"), repeatedLines("a\n", 2000))
	expectLiveHeap(t, func() error {
		_, err := CSVToXlsx(input, io.Discard, CSVToXlsxOptions{NoHeader: true})
		return err
	})
}

func TestLongTextRowKeepsTheLiveHeapSmall(t *testing.T) {
	field := strings.Repeat("&", 32760)
	source := &pieceReader{unit: field + ",", count: 999, tail: field + "\n"}
	expectLiveHeap(t, func() error {
		_, err := CSVToXlsx(source, io.Discard, CSVToXlsxOptions{NoHeader: true, NoTypes: true})
		return err
	})
}

func TestLongTextRowXMLIsExact(t *testing.T) {
	field := strings.Repeat("&", 32760)
	source := &pieceReader{unit: field + ",", count: 99, tail: field + "\n"}
	var output bytes.Buffer
	if _, err := CSVToXlsx(source, &output, CSVToXlsxOptions{NoHeader: true, NoTypes: true}); err != nil {
		t.Fatal(err)
	}
	sheet := sheetXML(t, output.Bytes(), 1)
	text := strings.Repeat("&amp;", 32760)
	const rowStart = `customHeight="1">`
	const cellMiddle = `" t="inlineStr"><is><t xml:space="preserve">`
	start := strings.Index(sheet, rowStart)
	if start < 0 {
		t.Fatal("no row")
	}
	position := start + len(rowStart)
	for column := 0; column < 100; column++ {
		prefix := `<c r="` + string(appendCellReference(nil, 0, column)) + `" s="`
		if !strings.HasPrefix(sheet[position:], prefix) {
			t.Fatalf("cell %d", column)
		}
		middle := strings.Index(sheet[position:], cellMiddle)
		position += middle + len(cellMiddle)
		if !strings.HasPrefix(sheet[position:], text+"</t></is></c>") {
			t.Fatalf("text of cell %d", column)
		}
		position += len(text) + len("</t></is></c>")
	}
	if !strings.HasPrefix(sheet[position:], "</row>") {
		t.Fatal("the row does not end")
	}
}

const smallWideColumns = 1000

func expectRepeatedValue(t *testing.T, rows [][]Value, first, count int, width int, want string) {
	t.Helper()
	if len(rows) != first+count {
		t.Fatalf("%d rows, want %d", len(rows), first+count)
	}
	for index := first; index < len(rows); index++ {
		if len(rows[index]) != width {
			t.Fatalf("row %d has %d values, want %d", index+1, len(rows[index]), width)
		}
		for column, value := range rows[index] {
			if text, _ := value.AsText(); text != want {
				t.Fatalf("row %d column %d is %q", index+1, column+1, text)
			}
		}
	}
}

func TestSmallWideCSVConvertsEveryField(t *testing.T) {
	var output bytes.Buffer
	if _, err := CSVToXlsx(repeatedLines(wideCSVLine(smallWideColumns, "a"), 3), &output, CSVToXlsxOptions{NoHeader: true}); err != nil {
		t.Fatal(err)
	}
	expectRepeatedValue(t, readAllRows(t, output.Bytes()), 0, 3, smallWideColumns, "a")
}

func TestSmallWideNDJSONConvertsEveryKey(t *testing.T) {
	var line strings.Builder
	line.WriteString("{")
	for index := 0; index < smallWideColumns; index++ {
		if index > 0 {
			line.WriteString(",")
		}
		line.WriteString(`"k` + strconv.Itoa(index) + `":"v"`)
	}
	line.WriteString("}\n")
	var output bytes.Buffer
	if _, err := JSONToXlsx(repeatedLines(line.String(), 3), &output, JSONToXlsxOptions{Format: "ndjson"}); err != nil {
		t.Fatal(err)
	}
	rows := readAllRows(t, output.Bytes())
	if len(rows) == 0 || len(rows[0]) != smallWideColumns {
		t.Fatalf("header has %d values", len(rows[0]))
	}
	if first, _ := rows[0][0].AsText(); first != "k0" {
		t.Fatalf("first key %q", first)
	}
	if last, _ := rows[0][smallWideColumns-1].AsText(); last != "k"+strconv.Itoa(smallWideColumns-1) {
		t.Fatalf("last key %q", last)
	}
	expectRepeatedValue(t, rows, 1, 3, smallWideColumns, "v")
}

func TestSmallWideWorkbookCopyKeepsEveryCell(t *testing.T) {
	var source bytes.Buffer
	writer, err := NewWriter(&source, Options{ColumnWidths: []float64{10}})
	if err != nil {
		t.Fatal(err)
	}
	cells := make([]Cell, smallWideColumns)
	for index := range cells {
		cells[index] = Cell{Value: Text("a")}
	}
	for range 3 {
		if err := writer.WriteRows([]Row{{Cells: cells}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	workbook, err := OpenWorkbookReader(bytes.NewReader(source.Bytes()), int64(source.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if _, err := workbook.ToXlsx(&output, XlsToXlsxOptions{}); err != nil {
		t.Fatal(err)
	}
	expectRepeatedValue(t, readAllRows(t, output.Bytes()), 0, 3, smallWideColumns, "a")
}

func TestSmallRaggedCSVKeepsTheShortRows(t *testing.T) {
	input := io.MultiReader(strings.NewReader(strings.Repeat(",", smallWideColumns-1)+"\n"), repeatedLines("a\n", 20))
	var output bytes.Buffer
	if _, err := CSVToXlsx(input, &output, CSVToXlsxOptions{NoHeader: true}); err != nil {
		t.Fatal(err)
	}
	rows := readAllRows(t, output.Bytes())
	if len(rows) != 21 {
		t.Fatalf("%d rows", len(rows))
	}
	expectRepeatedValue(t, rows[1:], 0, 20, 1, "a")
}
