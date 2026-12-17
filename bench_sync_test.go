package xlsx

import (
	"io"
	"testing"
)

func BenchmarkWriteRowsSync(b *testing.B) {
	benchmarkWriteRowsMode(b, false)
}

func BenchmarkWriteRowsAsync(b *testing.B) {
	benchmarkWriteRowsMode(b, true)
}

func benchmarkWriteRowsMode(b *testing.B, async bool) {
	batch := allocationBatch(1000)
	b.ReportAllocs()
	for b.Loop() {
		writer, err := NewWriter(io.Discard, Options{Async: async, ExpectedRows: 1000001})
		if err != nil {
			b.Fatal(err)
		}
		for range 1000 {
			if err := writer.WriteRows(batch); err != nil {
				b.Fatal(err)
			}
		}
		if _, err := writer.Close(); err != nil {
			b.Fatal(err)
		}
	}
}
