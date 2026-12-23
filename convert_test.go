package xlsx

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildXlsxBytes(t testing.TB, options Options, rows [][]Value) []byte {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	if err != nil {
		t.Fatal(err)
	}
	for _, values := range rows {
		cells := make([]Cell, len(values))
		for index, value := range values {
			cells[index] = Cell{Value: value}
		}
		if err := writer.WriteRows([]Row{{Cells: cells}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func readAllRows(t testing.TB, content []byte) [][]Value {
	t.Helper()
	workbook, err := OpenWorkbookReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	var rows [][]Value
	for row, err := range workbook.Rows(ReadOptions{Location: time.UTC}) {
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, append([]Value(nil), row.Values...))
	}
	return rows
}

func sampleRows() [][]Value {
	return [][]Value{
		{Text("name"), Text("note"), Text("amount"), Text("flag"), Text("when")},
		{Text("plain"), Text("a,b"), Number(1.5), Bool(true), Date(time.Date(2024, 1, 31, 0, 0, 0, 0, time.UTC))},
		{Text(`has "quote"`), Text("line1\nline2"), Number(-0.25), Bool(false), Date(time.Date(2024, 1, 31, 13, 45, 10, 0, time.UTC))},
		{Text(" lead"), Text("tail "), Number(1e10), Bool(true), Date(time.Date(2024, 2, 29, 23, 59, 59, 123000000, time.UTC))},
		{Text("é 漢 😀"), Text(""), Number(100), Bool(false), Empty()},
	}
}

func TestRoundTripXlsxToCSVToXlsx(t *testing.T) {
	original := buildXlsxBytes(t, Options{Location: time.UTC}, sampleRows())
	var text bytes.Buffer
	options := XlsxToCSVOptions{ReadOptions: ReadOptions{Location: time.UTC}}
	if _, err := XlsxToCSV(bytes.NewReader(original), &text, options); err != nil {
		t.Fatal(err)
	}
	var back bytes.Buffer
	if _, err := CSVToXlsx(&text, &back, CSVToXlsxOptions{Writer: Options{Location: time.UTC}, NoHeader: true}); err != nil {
		t.Fatal(err)
	}
	got := readAllRows(t, back.Bytes())
	want := readAllRows(t, original)
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d", len(got), len(want))
	}
	for rowIndex := range want {
		for index := range want[rowIndex] {
			if index >= len(got[rowIndex]) {
				if !want[rowIndex][index].IsEmpty() {
					t.Errorf("row %d value %d is missing", rowIndex, index)
				}
				continue
			}
			wantText, _ := want[rowIndex][index].AsText()
			gotText, _ := got[rowIndex][index].AsText()
			if want[rowIndex][index].Kind() != got[rowIndex][index].Kind() || wantText != gotText {
				t.Errorf("row %d value %d: got %v, want %v", rowIndex, index, got[rowIndex][index], want[rowIndex][index])
			}
		}
	}
}

func TestRoundTripXlsxToNDJSONToXlsx(t *testing.T) {
	original := buildXlsxBytes(t, Options{Location: time.UTC}, sampleRows())
	var text bytes.Buffer
	options := XlsxToJSONOptions{ReadOptions: ReadOptions{Location: time.UTC}, Format: FormatNDJSON}
	if _, err := XlsxToJSON(bytes.NewReader(original), &text, options); err != nil {
		t.Fatal(err)
	}
	var back bytes.Buffer
	if _, err := JSONToXlsx(&text, &back, JSONToXlsxOptions{Format: FormatNDJSON}); err != nil {
		t.Fatal(err)
	}
	got := readAllRows(t, back.Bytes())
	if len(got) != len(sampleRows()) {
		t.Fatalf("got %d rows", len(got))
	}
	number, _ := got[1][2].AsNumber()
	flag, _ := got[1][3].AsBool()
	if number != 1.5 || !flag {
		t.Errorf("typed values changed: %v", got[1])
	}
	date, _ := got[1][4].AsText()
	if date != "2024-01-31" {
		t.Errorf("date text %q", date)
	}
}

func TestCSVEscapeFormulasAndOddDelimiters(t *testing.T) {
	content := buildXlsxBytes(t, Options{}, [][]Value{
		{Text("=1+1"), Text("+1"), Text("-x"), Text("@y"), Text("\tz"), Number(-5), Text("ok")},
	})
	var plain, guarded bytes.Buffer
	if _, err := XlsxToCSV(bytes.NewReader(content), &plain, XlsxToCSVOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := XlsxToCSV(bytes.NewReader(content), &guarded, XlsxToCSVOptions{EscapeFormulas: true}); err != nil {
		t.Fatal(err)
	}
	if plain.String() != "=1+1,+1,-x,@y,\tz,-5,ok\r\n" {
		t.Errorf("plain: %q", plain.String())
	}
	if guarded.String() != "'=1+1,'+1,'-x,'@y,'\tz,-5,ok\r\n" {
		t.Errorf("guarded: %q", guarded.String())
	}
	var dotted bytes.Buffer
	numbers := buildXlsxBytes(t, Options{}, [][]Value{{Number(1.5), Text("a.b"), Number(2)}})
	if _, err := XlsxToCSV(bytes.NewReader(numbers), &dotted, XlsxToCSVOptions{Delimiter: "."}); err != nil {
		t.Fatal(err)
	}
	if dotted.String() != "\"1.5\".\"a.b\".2\r\n" {
		t.Errorf("a number that contains the delimiter must be quoted: %q", dotted.String())
	}
}

func TestCSVWithANonASCIIDelimiter(t *testing.T) {
	var written bytes.Buffer
	if _, err := CSVToXlsx(strings.NewReader("a§b§c\n1§2§3\n"), &written, CSVToXlsxOptions{Delimiter: "§"}); err != nil {
		t.Fatal(err)
	}
	rows := readAllRows(t, written.Bytes())
	if len(rows) != 2 || len(rows[1]) != 3 {
		t.Fatalf("rows: %v", rows)
	}
	var back bytes.Buffer
	if _, err := XlsxToCSV(bytes.NewReader(written.Bytes()), &back, XlsxToCSVOptions{Delimiter: "§"}); err != nil {
		t.Fatal(err)
	}
	if back.String() != "a§b§c\r\n1§2§3\r\n" {
		t.Errorf("got %q", back.String())
	}
}

func TestCSVRecordTextLimit(t *testing.T) {
	parser := newCSVParser(",", true)
	field := bytes.Repeat([]byte("x"), csvMaxFieldChars)
	field = append(field, ',')
	var err error
	for index := 0; index <= csvMaxRecordChars/csvMaxFieldChars+1 && err == nil; index++ {
		parser.feed(field)
		_, err = parser.next()
	}
	var converted *ConvertError
	if !errors.As(err, &converted) || converted.Code != ConvertRecordTooBig || converted.Record != 1 {
		t.Fatalf("got %v", err)
	}
}

func TestCSVToXlsxFileDoesNotTouchTheOutputOnABadInput(t *testing.T) {
	directory := t.TempDir()
	output := filepath.Join(directory, "out.xlsx")
	if err := os.WriteFile(output, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := CSVFileToXlsxFile(filepath.Join(directory, "missing.csv"), output, CSVToXlsxOptions{}); err == nil {
		t.Fatal("a missing input must fail")
	}
	if content, _ := os.ReadFile(output); string(content) != "keep me" {
		t.Errorf("the output changed: %q", content)
	}
	bad := filepath.Join(directory, "bad.csv")
	if err := os.WriteFile(bad, []byte("a,b\n"+strings.Repeat("1,some text to fill the output buffer\n", 20000)+"1,\"never closed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := CSVFileToXlsxFile(bad, output, CSVToXlsxOptions{})
	var converted *ConvertError
	if !errors.As(err, &converted) || converted.Code != ConvertBadCSV {
		t.Fatalf("got %v", err)
	}
	if content, _ := os.ReadFile(output); string(content) != "keep me" {
		t.Errorf("the output changed: %q", content)
	}
}

func TestEmptySheetWritesAnEmptyFile(t *testing.T) {
	directory := t.TempDir()
	source := filepath.Join(directory, "empty.xlsx")
	if err := os.WriteFile(source, buildXlsxBytes(t, Options{}, nil), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(directory, "empty.csv")
	summary, err := XlsxFileToCSVFile(source, output, XlsxToCSVOptions{})
	if err != nil {
		t.Fatal(err)
	}
	info, statErr := os.Stat(output)
	if statErr != nil || info.Size() != 0 || summary.Rows != 0 {
		t.Fatalf("size %v, error %v, summary %+v", info, statErr, summary)
	}
}

type failingPipe struct {
	failAfter int
	written   int
	cause     error
}

func (f *failingPipe) Write(data []byte) (int, error) {
	f.written += len(data)
	if f.written > f.failAfter {
		return 0, errors.New("destination full")
	}
	return len(data), nil
}

func (f *failingPipe) CloseWithError(err error) error {
	f.cause = err
	return nil
}

func TestAFailingDestinationStopsTheConversionAndGetsTheCause(t *testing.T) {
	rows := make([][]Value, 0, 5000)
	for index := 0; index < 5000; index++ {
		rows = append(rows, []Value{Text(strings.Repeat("x", 100)), Int(int64(index))})
	}
	content := buildXlsxBytes(t, Options{}, rows)
	sink := &failingPipe{failAfter: 1000}
	_, err := XlsxToCSV(bytes.NewReader(content), sink, XlsxToCSVOptions{})
	if err == nil || !strings.Contains(err.Error(), "destination full") {
		t.Fatalf("got %v", err)
	}
	if sink.cause == nil {
		t.Error("the destination did not get the cause")
	}
}

func TestAFailingSourceAbortsTheXlsxOutput(t *testing.T) {
	sink := &failingPipe{failAfter: 1 << 30}
	source := io.MultiReader(strings.NewReader("a,b\n1,2\n"), iotestErrReader{})
	_, err := CSVToXlsx(source, sink, CSVToXlsxOptions{})
	if err == nil || !strings.Contains(err.Error(), "broken source") {
		t.Fatalf("got %v", err)
	}
	if sink.cause == nil {
		t.Error("the destination did not get the cause")
	}
}

type iotestErrReader struct{}

func (iotestErrReader) Read([]byte) (int, error) {
	return 0, errors.New("broken source")
}

func TestOptionErrors(t *testing.T) {
	content := buildXlsxBytes(t, Options{}, [][]Value{{Text("a")}})
	cases := []struct {
		name string
		run  func() error
		code ConvertErrorCode
	}{
		{"delimiter too long", func() error {
			_, err := XlsxToCSV(bytes.NewReader(content), io.Discard, XlsxToCSVOptions{Delimiter: ",,"})
			return err
		}, ConvertBadOption},
		{"eol", func() error {
			_, err := XlsxToCSV(bytes.NewReader(content), io.Discard, XlsxToCSVOptions{EOL: "\r"})
			return err
		}, ConvertBadOption},
		{"json format", func() error {
			_, err := XlsxToJSON(bytes.NewReader(content), io.Discard, XlsxToJSONOptions{Format: "xml"})
			return err
		}, ConvertBadOption},
		{"csv encoding", func() error {
			_, err := CSVToXlsx(strings.NewReader("a"), io.Discard, CSVToXlsxOptions{Encoding: "iso-2022-jp"})
			return err
		}, ConvertBadOption},
		{"json max record", func() error {
			_, err := JSONToXlsx(strings.NewReader("[]"), io.Discard, JSONToXlsxOptions{MaxRecordBytes: 1})
			return err
		}, ConvertBadOption},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			var converted *ConvertError
			if err := testCase.run(); !errors.As(err, &converted) || converted.Code != testCase.code {
				t.Fatalf("got %v", err)
			}
		})
	}
	if _, err := OpenWorkbookReader(bytes.NewReader(content), int64(len(content)), WithMaxUncompressedBytes(-1)); err == nil {
		t.Error("a negative budget must fail")
	}
}

func TestMaxUncompressedBytesIsOneBudgetForAllEntries(t *testing.T) {
	rows := make([][]Value, 0, 2000)
	for index := 0; index < 2000; index++ {
		rows = append(rows, []Value{Text("some text to fill the sheet"), Int(int64(index))})
	}
	content := buildXlsxBytes(t, Options{}, rows)
	size := int64(len(content))
	workbook, err := OpenWorkbookReader(bytes.NewReader(content), size, WithMaxUncompressedBytes(1<<30))
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		count++
	}
	workbook.Close()
	if count != 2000 {
		t.Fatalf("read %d rows", count)
	}
	workbook, err = OpenWorkbookReader(bytes.NewReader(content), size, WithMaxUncompressedBytes(5000))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	for _, err := range workbook.Rows(ReadOptions{}) {
		var read *ReadError
		if !errors.As(err, &read) || read.Code != CodeLimit || !strings.Contains(read.Message, "MaxUncompressedBytes") {
			t.Fatalf("got %v", err)
		}
		return
	}
	t.Fatal("the read must fail")
}

func TestJSONOutputKeepsTheHeaderOrderAndEscapes(t *testing.T) {
	content := buildXlsxBytes(t, Options{}, [][]Value{
		{Int(2024), Int(10), Text("b"), Text("a\"q")},
		{Text("x"), Text("y "), Empty(), Bool(true)},
	})
	var output bytes.Buffer
	if _, err := XlsxToJSON(bytes.NewReader(content), &output, XlsxToJSONOptions{}); err != nil {
		t.Fatal(err)
	}
	want := "[\n{\"2024\":\"x\",\"10\":\"y \",\"b\":null,\"a\\\"q\":true}\n]\n"
	if output.String() != want {
		t.Errorf("got %q, want %q", output.String(), want)
	}
}

func TestJSONScannerLimits(t *testing.T) {
	var scratch bytes.Buffer
	_, err := JSONToXlsx(strings.NewReader(`[{"a":"`+strings.Repeat("é", 20)+`"}]`), &scratch, JSONToXlsxOptions{MaxRecordBytes: 40})
	var converted *ConvertError
	if !errors.As(err, &converted) || converted.Code != ConvertRecordTooBig {
		t.Fatalf("got %v", err)
	}
}
