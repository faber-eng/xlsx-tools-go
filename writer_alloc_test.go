package xlsx

import (
	"io"
	"strconv"
	"testing"
)

func allocationBatch(rows int) []Row {
	batch := make([]Row, rows)
	for index := range batch {
		batch[index] = Row{Cells: []Cell{
			{Value: Int(int64(index))},
			{Value: Text("Customer " + strconv.Itoa(index))},
			{Value: Text("customer" + strconv.Itoa(index) + "@example.com")},
			{Value: Number(float64(index) * 13.37), Style: Style{NumberFormat: "#,##0.00"}},
			{Value: Text("paid")},
		}}
	}
	return batch
}

func writeAllocationRows(output io.Writer, batch []Row, batches int) error {
	writer, err := NewWriter(output, Options{ExpectedRows: len(batch)*batches + 1})
	if err != nil {
		return err
	}
	for range batches {
		if err := writer.WriteRows(batch); err != nil {
			writer.Abort(err)
			return err
		}
	}
	_, err = writer.Close()
	return err
}

func BenchmarkWriteRows(b *testing.B) {
	batch := allocationBatch(1000)
	b.ReportAllocs()
	for b.Loop() {
		if err := writeAllocationRows(io.Discard, batch, 1000); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/1e6, "ns/row")
}

func TestWriteRowsAllocationsPerRow(t *testing.T) {
	const batchRows = 1000
	batch := allocationBatch(batchRows)
	writer, err := NewWriter(io.Discard, Options{ExpectedRows: 1000 * batchRows})
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if err := writer.WriteRows(batch); err != nil {
			t.Fatal(err)
		}
	}
	var writeErr error
	perBatch := testing.AllocsPerRun(50, func() {
		if err := writer.WriteRows(batch); err != nil {
			writeErr = err
		}
	})
	if writeErr != nil {
		t.Fatal(writeErr)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	perRow := perBatch / batchRows
	t.Logf("%.4f allocations per row", perRow)
	if perRow > 0.01 {
		t.Fatalf("%.4f allocations per row, want at most 0.01", perRow)
	}
}
