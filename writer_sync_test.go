package xlsx

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"runtime"
	"strconv"
	"testing"
	"time"
)

type syncWorkload struct {
	name    string
	options Options
	write   func(t *testing.T, writer *Writer)
}

func syncTestRows(count int, offset int) []Row {
	rows := make([]Row, count)
	for index := range rows {
		number := strconv.Itoa(offset + index)
		rows[index] = Row{Cells: []Cell{
			{Value: Int(int64(offset + index))},
			{Value: Text("Customer " + number), Style: Style{FontWeight: "bold", Color: "#CC0000"}},
			{Value: Number(float64(index) * 1.25), Style: Style{NumberFormat: "#,##0.00"}},
			{Value: Date(time.Date(2026, 12, 1+index%28, 0, 0, 0, 0, time.UTC))},
			{Value: Text("link"), Link: "https://example.com/" + number},
		}}
	}
	return rows
}

func syncWorkloads() []syncWorkload {
	return []syncWorkload{
		{name: "plain", write: func(t *testing.T, writer *Writer) {
			mustWriteRows(t, writer, syncTestRows(5000, 0)...)
		}},
		{name: "styles and header", options: Options{FreezeRows: 1, AutoFilter: true}, write: func(t *testing.T, writer *Writer) {
			header := []Cell{{Value: Text("id")}, {Value: Text("name")}, {Value: Text("amount")}, {Value: Text("when")}, {Value: Text("link")}}
			if err := writer.WriteHeaderRows([]Row{{Cells: header}}); err != nil {
				t.Fatal(err)
			}
			mustWriteRows(t, writer, syncTestRows(20000, 0)...)
		}},
		{name: "auto width", options: Options{AutoWidth: AutoWidthOn, WidthSampleRows: 50}, write: func(t *testing.T, writer *Writer) {
			mustWriteRows(t, writer, syncTestRows(3000, 0)...)
		}},
		{name: "merges and html", write: func(t *testing.T, writer *Writer) {
			if err := writer.WriteHeader(`<tr><th colspan="2">Title</th><th rowspan="2">Total</th></tr><tr><th>A</th><th>B</th></tr>`); err != nil {
				t.Fatal(err)
			}
			for index := range 500 {
				if err := writer.WriteChunk(`<tr><td colspan="2">row ` + strconv.Itoa(index) + `</td><td>` + strconv.Itoa(index) + `</td></tr>`); err != nil {
					t.Fatal(err)
				}
			}
		}},
		{name: "images", write: func(t *testing.T, writer *Writer) {
			for index := range 200 {
				picture := colorPNG(4, 4, byte(index), byte(index>>8), 5)
				row := Row{Cells: []Cell{{Value: Int(int64(index))}, {Image: Image(ImageBytes(picture))}}}
				mustWriteRows(t, writer, row)
			}
		}},
		{name: "several sheets", write: func(t *testing.T, writer *Writer) {
			mustWriteRows(t, writer, syncTestRows(2000, 0)...)
			for _, name := range []string{"Second", "Third"} {
				if err := writer.AddSheet(name); err != nil {
					t.Fatal(err)
				}
				mustWriteRows(t, writer, syncTestRows(3000, 7)...)
			}
		}},
		{name: "hidden sheets", write: func(t *testing.T, writer *Writer) {
			mustWriteRows(t, writer, syncTestRows(1500, 0)...)
			if err := writer.AddSheet("Hidden", WithSheetState(SheetHidden)); err != nil {
				t.Fatal(err)
			}
			mustWriteRows(t, writer, syncTestRows(1500, 3)...)
			if err := writer.AddSheet("Very hidden", WithSheetState(SheetVeryHidden)); err != nil {
				t.Fatal(err)
			}
			mustWriteRows(t, writer, syncTestRows(10, 3)...)
		}},
		{name: "long text rows", write: func(t *testing.T, writer *Writer) {
			text := string(bytes.Repeat([]byte("long text & <more> "), 2000))
			for range 40 {
				mustWriteRows(t, writer, Row{Cells: []Cell{{Value: Text(text)}}})
			}
		}},
	}
}

func buildSyncWorkload(t *testing.T, workload syncWorkload, async bool) [32]byte {
	t.Helper()
	options := workload.options
	options.Async = async
	options.TempDir = t.TempDir()
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	if err != nil {
		t.Fatal(err)
	}
	workload.write(t, writer)
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(output.Bytes())
}

func TestSyncAndAsyncWritersGiveTheSameBytes(t *testing.T) {
	for _, workload := range syncWorkloads() {
		t.Run(workload.name, func(t *testing.T) {
			synchronous := buildSyncWorkload(t, workload, false)
			asynchronous := buildSyncWorkload(t, workload, true)
			if synchronous != asynchronous {
				t.Fatalf("sync %x and async %x differ", synchronous, asynchronous)
			}
		})
	}
}

func waitForGoroutines(t *testing.T, limit int) {
	t.Helper()
	for range 200 {
		if runtime.NumGoroutine() <= limit {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%d goroutines, want at most %d", runtime.NumGoroutine(), limit)
}

func TestSyncWriterStartsNoGoroutine(t *testing.T) {
	before := runtime.NumGoroutine()
	writer, err := NewWriter(io.Discard, Options{})
	if err != nil {
		t.Fatal(err)
	}
	mustWriteRows(t, writer, syncTestRows(5000, 0)...)
	if got := runtime.NumGoroutine(); got != before {
		t.Fatalf("%d goroutines while writing, want %d", got, before)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if got := runtime.NumGoroutine(); got != before {
		t.Fatalf("%d goroutines after Close, want %d", got, before)
	}
}

type failingOutput struct {
	remaining int
	err       error
}

func (f *failingOutput) Write(data []byte) (int, error) {
	if len(data) > f.remaining {
		return 0, f.err
	}
	f.remaining -= len(data)
	return len(data), nil
}

func TestWritersStopWithTheOutputErrorAndLeakNoGoroutine(t *testing.T) {
	for _, async := range []bool{false, true} {
		t.Run("async="+strconv.FormatBool(async), func(t *testing.T) {
			before := runtime.NumGoroutine()
			failure := errors.New("disk full")
			writer, err := NewWriter(&failingOutput{remaining: 20000, err: failure}, Options{Async: async})
			if err != nil {
				t.Fatal(err)
			}
			var writeErr error
			for offset := 0; offset < 400000 && writeErr == nil; offset += 1000 {
				writeErr = writer.WriteRows(syncTestRows(1000, offset))
			}
			if writeErr == nil {
				_, writeErr = writer.Close()
			}
			if !errors.Is(writeErr, failure) {
				t.Fatalf("got %v, want the output error", writeErr)
			}
			if err := writer.Abort(writeErr); err != nil && !errors.Is(err, failure) {
				t.Fatalf("Abort: %v", err)
			}
			waitForGoroutines(t, before)
		})
	}
}

func TestAbortStopsBothWritersAndLeaksNoGoroutine(t *testing.T) {
	for _, async := range []bool{false, true} {
		t.Run("async="+strconv.FormatBool(async), func(t *testing.T) {
			before := runtime.NumGoroutine()
			var output bytes.Buffer
			writer, err := NewWriter(&output, Options{Async: async})
			if err != nil {
				t.Fatal(err)
			}
			mustWriteRows(t, writer, syncTestRows(5000, 0)...)
			if err := writer.Abort(errors.New("stop")); err != nil {
				t.Fatalf("Abort: %v", err)
			}
			if err := writer.WriteRows(syncTestRows(1, 0)); err == nil {
				t.Fatal("WriteRows after Abort must fail")
			}
			if _, err := writer.Close(); err == nil {
				t.Fatal("Close after Abort must fail")
			}
			waitForGoroutines(t, before)
		})
	}
}

func TestCloseTwiceFailsOnBothWriters(t *testing.T) {
	for _, async := range []bool{false, true} {
		writer, err := NewWriter(io.Discard, Options{Async: async})
		if err != nil {
			t.Fatal(err)
		}
		mustWriteRows(t, writer, syncTestRows(10, 0)...)
		if _, err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Close(); err == nil {
			t.Fatalf("async=%v: the second Close must fail", async)
		}
	}
}

func TestCreateFileRemovesThePartialFileOnAbortOnBothWriters(t *testing.T) {
	for _, async := range []bool{false, true} {
		folder := t.TempDir()
		writer, err := CreateFile(folder+"/out.xlsx", Options{Async: async})
		if err != nil {
			t.Fatal(err)
		}
		mustWriteRows(t, writer, syncTestRows(5000, 0)...)
		if err := writer.Abort(errors.New("stop")); err != nil {
			t.Fatal(err)
		}
		if found := leftovers(t, folder); len(found) != 0 {
			t.Fatalf("async=%v: files left: %v", async, found)
		}
	}
}

func TestWriterHeapStaysFlatOnBothWriters(t *testing.T) {
	for _, async := range []bool{false, true} {
		t.Run("async="+strconv.FormatBool(async), func(t *testing.T) {
			writer, err := NewWriter(io.Discard, Options{Async: async})
			if err != nil {
				t.Fatal(err)
			}
			batch := syncTestRows(1000, 0)
			var samples []uint64
			for step := range 300 {
				if err := writer.WriteRows(batch); err != nil {
					t.Fatal(err)
				}
				if step%30 == 29 {
					samples = append(samples, heapAfterCollection())
				}
			}
			if _, err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			steady := samples[2:]
			low, high := steady[0], steady[0]
			for _, sample := range steady {
				low = min(low, sample)
				high = max(high, sample)
			}
			if high-low > 4<<20 {
				t.Fatalf("heap moved from %d to %d bytes", low, high)
			}
		})
	}
}

func TestWriteRowsAllocationsPerRowOnBothWriters(t *testing.T) {
	for _, async := range []bool{false, true} {
		t.Run("async="+strconv.FormatBool(async), func(t *testing.T) {
			const batchRows = 1000
			batch := allocationBatch(batchRows)
			writer, err := NewWriter(io.Discard, Options{Async: async, ExpectedRows: 1000 * batchRows})
			if err != nil {
				t.Fatal(err)
			}
			for range 20 {
				if err := writer.WriteRows(batch); err != nil {
					t.Fatal(err)
				}
			}
			perBatch := testing.AllocsPerRun(50, func() {
				if err := writer.WriteRows(batch); err != nil {
					t.Error(err)
				}
			})
			if _, err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			if perRow := perBatch / batchRows; perRow > 0.01 {
				t.Fatalf("%.4f allocations per row, want at most 0.01", perRow)
			}
		})
	}
}
