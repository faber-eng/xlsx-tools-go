package xlsx

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func sheetXML(t *testing.T, content []byte, sheetID int) string {
	t.Helper()
	parts := unzipParts(t, content)
	part, found := parts["xl/worksheets/sheet"+strconv.Itoa(sheetID)+".xml"]
	if !found {
		t.Fatalf("sheet %d is missing", sheetID)
	}
	return string(part)
}

func writeChunks(t *testing.T, chunks []string) []byte {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{WidthSampleRows: 3})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteHeader("<tr><th>A</th><th>B</th></tr>"); err != nil {
		t.Fatal(err)
	}
	for _, chunk := range chunks {
		if err := writer.WriteChunk(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func TestChunkBoundariesDoNotChangeTheOutput(t *testing.T) {
	rows := []string{
		`<tr><td rowspan="3">g</td><td>1</td></tr>`,
		`<tr><td>2</td></tr>`,
		`<tr><td>3</td></tr>`,
		`<tr><td colspan="2">wide</td></tr>`,
		`<tr><td>x</td><td>y</td></tr>`,
	}
	want := sheetXML(t, writeChunks(t, []string{strings.Join(rows, "")}), 1)
	for split := 1; split < len(rows); split++ {
		chunks := []string{strings.Join(rows[:split], ""), strings.Join(rows[split:], "")}
		if got := sheetXML(t, writeChunks(t, chunks), 1); got != want {
			t.Errorf("split at row %d changes the sheet\nwant: %s\ngot:  %s", split, want, got)
		}
	}
}

func TestWriteSeqAndWriteRowsWriteTheSameSheet(t *testing.T) {
	rows := []Row{
		{Cells: []Cell{{Value: Text("a")}, {Value: Int(1)}}},
		{Cells: []Cell{{Value: Bool(true)}, {Value: Number(2.5)}}},
	}
	var fromSlice, fromSeq bytes.Buffer
	sliceWriter, err := NewWriter(&fromSlice, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := sliceWriter.WriteRows(rows); err != nil {
		t.Fatal(err)
	}
	if _, err := sliceWriter.Close(); err != nil {
		t.Fatal(err)
	}
	seqWriter, err := NewWriter(&fromSeq, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := seqWriter.WriteSeq(slices.Values(rows)); err != nil {
		t.Fatal(err)
	}
	if _, err := seqWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if sheetXML(t, fromSlice.Bytes(), 1) != sheetXML(t, fromSeq.Bytes(), 1) {
		t.Error("WriteSeq and WriteRows write different sheets")
	}
}

func TestCloseReturnsTheRowCounts(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{SheetName: "Data"})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteChunk("<tr><td>1</td></tr><tr><td>2</td></tr>"); err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("Summary", AtPosition(0)); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteChunk("<tr><td>3</td></tr>"); err != nil {
		t.Fatal(err)
	}
	result, err := writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	want := Result{Rows: 3, Sheets: []SheetSummary{{Name: "Summary", Rows: 1}, {Name: "Data", Rows: 2}}}
	if result.Rows != want.Rows || !slices.Equal(result.Sheets, want.Sheets) {
		t.Errorf("want %+v, got %+v", want, result)
	}
}

func TestRowLimitErrorCarriesTheNumbers(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{MaxRows: 2})
	if err != nil {
		t.Fatal(err)
	}
	if writer.RemainingRows() != 2 {
		t.Errorf("want 2 remaining rows, got %d", writer.RemainingRows())
	}
	err = writer.WriteChunk("<tr><td>1</td></tr><tr><td>2</td></tr><tr><td>3</td></tr>")
	var limitError *SheetRowLimitError
	if !errors.As(err, &limitError) {
		t.Fatalf("want a SheetRowLimitError, got %v", err)
	}
	if limitError.Limit != 2 || limitError.Rows != 3 {
		t.Errorf("want limit 2 and rows 3, got %+v", limitError)
	}
	if _, err := writer.Close(); err == nil {
		t.Error("Close after a failure must return an error")
	}
}

func TestExpectedRowsAboveTheLimitFailsBeforeWriting(t *testing.T) {
	_, err := NewWriter(&bytes.Buffer{}, Options{MaxRows: 5, ExpectedRows: 6})
	if !errors.Is(err, ErrSheetRowLimit) {
		t.Fatalf("want ErrSheetRowLimit, got %v", err)
	}
	writer, err := NewWriter(&bytes.Buffer{}, Options{MaxRows: 5})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("Big", WithExpectedRows(6)); !errors.Is(err, ErrSheetRowLimit) {
		t.Fatalf("want ErrSheetRowLimit from AddSheet, got %v", err)
	}
}

func TestCreateFileWritesAndAbortRemovesTheFile(t *testing.T) {
	directory := t.TempDir()
	finished := filepath.Join(directory, "finished.xlsx")
	writer, err := CreateFile(finished, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteChunk("<tr><td>1</td></tr>"); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(finished); err != nil {
		t.Errorf("the finished file is missing: %v", err)
	}

	aborted := filepath.Join(directory, "aborted.xlsx")
	writer, err = CreateFile(aborted, Options{MaxRows: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteChunk("<tr><td>1</td></tr><tr><td>2</td></tr>"); err == nil {
		t.Fatal("want a row limit error")
	}
	if _, err := os.Stat(aborted); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the partial file must be removed, got %v", err)
	}
}

func TestInvalidSheetNamesFail(t *testing.T) {
	names := []string{"", "a/b", "[x]", "'quoted'", "History", strings.Repeat("n", 32)}
	for _, name := range names {
		if _, err := NewWriter(&bytes.Buffer{}, Options{SheetName: name}); name != "" && err == nil {
			t.Errorf("sheet name %q must fail", name)
		}
	}
	writer, err := NewWriter(&bytes.Buffer{}, Options{SheetName: "Data"})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("Data"); err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("DATA"); err == nil {
		t.Error("a duplicate sheet name in other letter case must fail")
	}
}

func TestHeaderOrderIsChecked(t *testing.T) {
	writer, err := NewWriter(&bytes.Buffer{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteChunk("<tr><td>1</td></tr>"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteHeader("<tr><th>late</th></tr>"); err == nil {
		t.Error("a header after the data must fail")
	}
}

func TestConvertWithoutATableFails(t *testing.T) {
	err := Convert(&bytes.Buffer{}, "<p>no table</p>", Options{})
	if !errors.Is(err, ErrNoTable) {
		t.Fatalf("want ErrNoTable, got %v", err)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("disk full")
}

func TestOutputErrorsAreReturned(t *testing.T) {
	writer, err := NewWriter(failingWriter{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteChunk("<tr><td>1</td></tr>"); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("want the output error, got %v", err)
	}
}

func TestLoggerReceivesProgress(t *testing.T) {
	var messages []string
	writer, err := NewWriter(&bytes.Buffer{}, Options{Logger: func(message string) {
		messages = append(messages, message)
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("Only"); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	want := []string{"Sheet started: Only", "Export complete: 0 rows in 1 sheet"}
	if !slices.Equal(messages, want) {
		t.Errorf("want %q, got %q", want, messages)
	}
}

func TestEscape(t *testing.T) {
	if got := Escape(`<a href="x">&'`); got != "&lt;a href=&quot;x&quot;&gt;&amp;&#39;" {
		t.Errorf("unexpected escape %q", got)
	}
}
