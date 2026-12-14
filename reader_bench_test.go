package xlsx

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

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

func xlsBenchSheet() []byte {
	const rows = 65536
	var blocks []byte
	for start := 0; start < rows; start += 32 {
		for row := start; row < start+32; row++ {
			blocks = append(blocks, xRow(row)...)
		}
		for row := start; row < start+32; row++ {
			blocks = append(blocks, xNumber(row, 0, float64(row), 0)...)
			blocks = append(blocks, xLabel(row, 1, "Customer "+strconv.Itoa(row), 0)...)
			blocks = append(blocks, xLabel(row, 2, "customer"+strconv.Itoa(row)+"@example.com", 0)...)
			blocks = append(blocks, xNumber(row, 3, float64(row)*13.37, 0)...)
			blocks = append(blocks, xLabel(row, 4, "paid", 0)...)
		}
		blocks = append(blocks, xDBCell()...)
	}
	return blocks
}

func benchmarkReadXls(b *testing.B, sheets int) {
	b.Helper()
	specs := make([]xlsSheetSpec, sheets)
	records := [][]byte{xlsBenchSheet()}
	for index := range specs {
		specs[index] = xlsSheetSpec{name: "Sheet" + strconv.Itoa(index+1), records: records}
	}
	path := filepath.Join(b.TempDir(), "bench.xls")
	if err := os.WriteFile(path, buildXls(xlsSpec{sheets: specs}, cfbOptions{}), 0o600); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		count := 0
		workbook, err := OpenWorkbook(path)
		if err != nil {
			b.Fatal(err)
		}
		for index := 0; index < sheets; index++ {
			for _, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(index)}) {
				if err != nil {
					b.Fatal(err)
				}
				count++
			}
		}
		workbook.Close()
		if count != sheets*65536 {
			b.Fatalf("read %d rows", count)
		}
	}
}

func BenchmarkReadXls65536(b *testing.B)    { benchmarkReadXls(b, 1) }
func BenchmarkReadXls16Sheets(b *testing.B) { benchmarkReadXls(b, 16) }
