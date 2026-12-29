package xlsx

import (
	"strings"
	"testing"
)

func expectOrderError(t *testing.T, file []byte, message string) {
	t.Helper()
	failure := readFailure(t, file, ReadOptions{})
	if failure.Code != CodeUnsupported || !strings.Contains(failure.Error(), message) {
		t.Errorf("got %v, want %q", failure, message)
	}
}

func withCell(records [][]byte, row, column int) [][]byte {
	return append(append([][]byte{}, records...), xNumber(row, column, 7, 0))
}

func TestSortWindowMovesOverALongSheet(t *testing.T) {
	const count, block = 5000, 500
	var records [][]byte
	for start := 0; start < count; start += block {
		for row := start + block - 1; row >= start; row-- {
			records = append(records, xNumber(row, 0, float64(row), 0))
		}
		for row := max(start-block, 0); row < start; row++ {
			records = append(records, xNumber(row, 1, float64(-row), 0))
		}
	}
	for row := count - block; row < count; row++ {
		records = append(records, xNumber(row, 1, float64(-row), 0))
	}
	rows := collectRows(t, simpleXls(records, xlsSpec{}), ReadOptions{})
	if len(rows) != count {
		t.Fatalf("%d rows", len(rows))
	}
	for index, row := range rows {
		if row.Number != index+1 || len(row.Values) != 2 {
			t.Fatalf("row %d: number %d, %d values", index, row.Number, len(row.Values))
		}
		first, _ := row.Values[0].AsNumber()
		second, _ := row.Values[1].AsNumber()
		if first != float64(index) || second != float64(-index) {
			t.Fatalf("row %d: %v, %v", index, first, second)
		}
	}
}

func TestSortWindowKeepsTheLast1024Rows(t *testing.T) {
	records := xlsNumberRows(3001)
	rows := collectRows(t, simpleXls(withCell(records, 1977, 1), xlsSpec{}), ReadOptions{})
	if len(rows) != 3001 || len(rows[1977].Values) != 2 {
		t.Errorf("%d rows, %d values", len(rows), len(rows[1977].Values))
	}
	expectOrderError(t, simpleXls(withCell(records, 1976, 1), xlsSpec{}), "has a cell in row 1977 after row 1977.")
}

func TestLongTextsMakeTheSortWindowSmaller(t *testing.T) {
	const longRows, columns, kept = 60, 40, maxRowTextBytes / (32767 * 40)
	const lowest = longRows - kept
	spec := xlsSpec{sst: sstRecords(sstStrings(strings.Repeat("x", 32767)), sstOptions{})}
	var records [][]byte
	for row := 0; row < longRows; row++ {
		for column := 0; column < columns; column++ {
			records = append(records, xLabelSST(row, column, 0, 0))
		}
	}
	filled := append([][]byte{}, records...)
	for row := longRows; row < lowest+xlsMaxPendingRows; row++ {
		filled = append(filled, xNumber(row, 0, 1, 0))
	}
	for _, given := range [][][]byte{records, filled} {
		rows := collectRows(t, simpleXls(withCell(given, lowest, columns), spec), ReadOptions{})
		if len(rows[lowest].Values) != columns+1 {
			t.Errorf("%d values", len(rows[lowest].Values))
		}
		for index, row := range rows {
			if row.Number != index+1 {
				t.Fatalf("row %d has number %d", index, row.Number)
			}
		}
		expectOrderError(t, simpleXls(withCell(given, lowest-1, columns), spec), "has a cell in row 9 after row 9.")
	}
	last := withCell(filled, lowest+xlsMaxPendingRows, 0)
	expectOrderError(t, simpleXls(withCell(last, lowest, columns), spec), "has a cell in row 10 after row 10.")
}

func TestSortWindowStartsAgainAfterARowBlock(t *testing.T) {
	const block, count, late = 1500, 3000, 1976
	records := append(xlsNumberRows(block), xDBCell())
	for row := block; row < count; row++ {
		records = append(records, xNumber(row, 0, float64(row), 0))
	}
	rows := collectRows(t, simpleXls(withCell(records, late, 1), xlsSpec{}), ReadOptions{})
	if len(rows) != count {
		t.Fatalf("%d rows", len(rows))
	}
	for index, row := range rows {
		want := 1
		if index == late {
			want = 2
		}
		if row.Number != index+1 || len(row.Values) != want {
			t.Fatalf("row %d: number %d, %d values", index, row.Number, len(row.Values))
		}
	}
	expectOrderError(t, simpleXls(withCell(records, late-1, 1), xlsSpec{}), "has a cell in row 1976 after row 1976.")
}
