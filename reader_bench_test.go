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

func writeManyFormulaRows(b testing.TB, count int) string {
	b.Helper()
	path := temporaryXLSX(b, nil)
	writer, err := CreateFile(path, Options{})
	if err != nil {
		b.Fatal(err)
	}
	for start := 0; start < count; start += 1000 {
		batch := make([]Row, 0, 1000)
		for index := start; index < min(start+1000, count); index++ {
			number := strconv.Itoa(index + 1)
			cells := make([]Cell, 0, 5)
			cells = append(cells, Cell{Value: Int(int64(index))})
			for column := 0; column < 4; column++ {
				formula := Formula("A" + number + "*" + strconv.Itoa(column+2) + "+SUM($A$1:A" + number + ")").WithResult(Number(float64(index))).Value()
				cells = append(cells, Cell{Value: formula})
			}
			batch = append(batch, Row{Cells: cells})
		}
		if err := writer.WriteRows(batch); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := writer.Close(); err != nil {
		b.Fatal(err)
	}
	return path
}

func benchmarkReadFormulas(b *testing.B, rows int, formulas bool) {
	path := writeManyFormulaRows(b, rows)
	b.ReportAllocs()
	for b.Loop() {
		count := 0
		for _, err := range ReadRows(path, ReadOptions{Formulas: formulas}) {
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

func BenchmarkReadFormulas100k(b *testing.B)    { benchmarkReadFormulas(b, 100000, true) }
func BenchmarkReadFormulasOff100k(b *testing.B) { benchmarkReadFormulas(b, 100000, false) }
