package xlsx

import (
	"io"
	"strconv"
	"strings"
	"testing"
)

func benchmarkChunk(firstRow, rows int) string {
	var chunk strings.Builder
	for index := firstRow; index < firstRow+rows; index++ {
		chunk.WriteString("<tr><td>")
		chunk.WriteString(strconv.Itoa(index))
		chunk.WriteString("</td><td>Customer ")
		chunk.WriteString(strconv.Itoa(index % 977))
		chunk.WriteString(`</td><td style="text-align: right">`)
		chunk.WriteString(strconv.Itoa(index * 7 % 100000))
		chunk.WriteString(".50</td><td>2026-12-05</td><td>Paid</td></tr>")
	}
	return chunk.String()
}

func benchmarkExport(b *testing.B, totalRows int) {
	const chunkRows = 1000
	chunk := benchmarkChunk(0, chunkRows)
	for b.Loop() {
		writer, err := NewWriter(io.Discard, Options{})
		if err != nil {
			b.Fatal(err)
		}
		if err := writer.WriteHeader(`<tr><th>ID</th><th>Name</th><th data-type="number" data-format="#,##0.00">Amount</th><th data-type="date">Date</th><th>Status</th></tr>`); err != nil {
			b.Fatal(err)
		}
		for written := 0; written < totalRows; written += chunkRows {
			if err := writer.WriteChunk(chunk); err != nil {
				b.Fatal(err)
			}
		}
		if _, err := writer.Close(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkExport10k(b *testing.B)  { benchmarkExport(b, 10000) }
func BenchmarkExport100k(b *testing.B) { benchmarkExport(b, 100000) }
func BenchmarkExport1M(b *testing.B)   { benchmarkExport(b, 1000000) }
