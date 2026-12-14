package xlsx

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

const (
	xlsMemorySheets  = 4
	xlsMemoryRows    = 65536
	xlsMemorySamples = 25000
)

func xlsSheetBlocks(withSharedStrings bool) []byte {
	var blocks []byte
	for start := 0; start < xlsMemoryRows; start += 32 {
		for row := start; row < start+32; row++ {
			blocks = append(blocks, xRow(row)...)
		}
		for row := start; row < start+32; row++ {
			if withSharedStrings {
				blocks = append(blocks, xLabelSST(row, 0, row, 0)...)
			} else {
				blocks = append(blocks, xLabel(row, 0, fmt.Sprintf("customer %d with a longer text to fill the row", row), 0)...)
			}
			blocks = append(blocks, xNumber(row, 1, float64(row)*13.37, 0)...)
			blocks = append(blocks, xRK(row, 2, uint32(row<<2|2), 0)...)
		}
		blocks = append(blocks, xDBCell()...)
	}
	return blocks
}

func writeXlsMemoryFile(t *testing.T, withSharedStrings bool) string {
	t.Helper()
	sheets := make([]xlsSheetSpec, xlsMemorySheets)
	for index := range sheets {
		sheets[index] = xlsSheetSpec{name: fmt.Sprintf("Sheet%d", index+1), records: [][]byte{xlsSheetBlocks(withSharedStrings)}}
	}
	spec := xlsSpec{sheets: sheets}
	if withSharedStrings {
		var strs []sstString
		for index := 0; index < xlsMemoryRows; index++ {
			strs = append(strs, sstString{text: fmt.Sprintf("unique customer %d with a longer text", index)})
		}
		spec.sst = sstRecords(strs, sstOptions{})
	}
	path := filepath.Join(t.TempDir(), "memory.xls")
	if err := os.WriteFile(path, buildXls(spec, cfbOptions{}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadingManyXlsRowsKeepsTheHeapFlat(t *testing.T) {
	for _, withSharedStrings := range []bool{false, true} {
		path := writeXlsMemoryFile(t, withSharedStrings)
		workbook, err := OpenWorkbook(path)
		if err != nil {
			t.Fatal(err)
		}
		var samples []uint64
		count := 0
		for index := 0; index < xlsMemorySheets; index++ {
			for row, rowErr := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(index)}) {
				if rowErr != nil {
					t.Fatal(rowErr)
				}
				if len(row.Values) != 3 {
					t.Fatalf("row %d has %d values", row.Number, len(row.Values))
				}
				count++
				if count%xlsMemorySamples == 0 {
					samples = append(samples, heapAfterGC())
				}
			}
		}
		workbook.Close()
		if count != xlsMemorySheets*xlsMemoryRows || len(samples) < 8 {
			t.Fatalf("%d rows, %d samples", count, len(samples))
		}
		if !withSharedStrings {
			if grown := int64(samples[len(samples)-1]) - int64(samples[0]); grown > 4<<20 {
				t.Errorf("the heap grew by %d bytes: %v", grown, samples)
			}
		}
	}
}
