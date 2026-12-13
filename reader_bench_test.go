package xlsx

import "testing"

func benchmarkRead(b *testing.B, rows int) {
	path := writeManyRows(b, rows)
	b.ReportAllocs()
	for b.Loop() {
		count := 0
		for _, err := range ReadRows(path, ReadOptions{}) {
			if err != nil {
				b.Fatal(err)
			}
			count++
		}
		if count != rows {
			b.Fatalf("read %d rows", count)
		}
	}
}

func BenchmarkRead100k(b *testing.B) { benchmarkRead(b, 100000) }
