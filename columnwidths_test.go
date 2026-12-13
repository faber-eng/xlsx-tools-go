package xlsx

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestColumnWidthsWriteRowsWithoutHoldingThemBack(t *testing.T) {
	reader, pipe := io.Pipe()
	writer, err := NewWriter(pipe, Options{ColumnWidths: []float64{10}})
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
	for range 4000 {
		rows = append(rows, Row{Cells: []Cell{{Value: Text(rand.Text() + rand.Text() + rand.Text())}}})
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

func TestWithColumnWidthsKeepsItsOwnCopy(t *testing.T) {
	widths := []float64{12, 30}
	option := WithColumnWidths(widths...)
	widths[0] = 99
	var settings sheetSettings
	option(&settings)
	if settings.columnWidths[0] != 12 {
		t.Fatalf("want 12, got %v", settings.columnWidths[0])
	}
}

func TestInvalidColumnWidthsFail(t *testing.T) {
	for _, widths := range [][]float64{{10, 0}, {256}, {-1}} {
		if _, err := NewWriter(io.Discard, Options{ColumnWidths: widths}); err == nil || !strings.Contains(err.Error(), "column width") {
			t.Errorf("widths %v: want a column width error, got %v", widths, err)
		}
	}
	writer, err := NewWriter(io.Discard, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("Bad", WithColumnWidths(300)); err == nil || !strings.Contains(err.Error(), "column width 1") {
		t.Fatalf("want a column width error, got %v", err)
	}
}

func readAllFromPipe(reader *io.PipeReader) chan error {
	result := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, reader)
		result <- err
	}()
	return result
}

func TestAbortGivesTheCauseToThePipeReader(t *testing.T) {
	reader, pipe := io.Pipe()
	reading := readAllFromPipe(reader)
	writer, err := NewWriter(pipe, Options{WidthSampleRows: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text(strings.Repeat("x", 100000))}}}}); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("database failed")
	if err := writer.Abort(cause); err != nil {
		t.Fatal(err)
	}
	if got := <-reading; !errors.Is(got, cause) {
		t.Fatalf("want the cause, got %v", got)
	}
}

func TestAbortWithoutACauseGivesErrExportStopped(t *testing.T) {
	reader, pipe := io.Pipe()
	reading := readAllFromPipe(reader)
	writer, err := NewWriter(pipe, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("a")}}}}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Abort(nil); err != nil {
		t.Fatal(err)
	}
	if got := <-reading; !errors.Is(got, ErrExportStopped) {
		t.Fatalf("want ErrExportStopped, got %v", got)
	}
}

func TestAFailedWriteGivesItsErrorToThePipeReader(t *testing.T) {
	reader, pipe := io.Pipe()
	reading := readAllFromPipe(reader)
	writer, err := NewWriter(pipe, Options{MaxRows: 1})
	if err != nil {
		t.Fatal(err)
	}
	err = writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("a")}}}, {Cells: []Cell{{Value: Text("b")}}}})
	if !errors.Is(err, ErrSheetRowLimit) {
		t.Fatalf("want ErrSheetRowLimit, got %v", err)
	}
	if got := <-reading; !errors.Is(got, ErrSheetRowLimit) {
		t.Fatalf("want ErrSheetRowLimit at the reader, got %v", got)
	}
}

func TestAbortDoesNotCloseAPlainWriter(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("a")}}}}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Abort(errors.New("stop")); err != nil {
		t.Fatal(err)
	}
}
