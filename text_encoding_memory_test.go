package xlsx

import (
	"fmt"
	"testing"
)

const encodedMemoryBytes = 64 << 20

func encodedMemoryRows(recordBytes int) int {
	return encodedMemoryBytes / recordBytes
}

func TestShiftJISHTMLRowsKeepTheHeapFlat(t *testing.T) {
	build := func(index int) string {
		return fmt.Sprintf("<tr><td>customer %07d \x93\xfa\x96\x7b\x8c\xea \x83\x41 with a longer description text</td><td>%07d</td></tr>\n", index, index)
	}
	count := encodedMemoryRows(len(build(0)))
	source := fixedRows("<html><head><meta charset=shift_jis></head><body><table>", "</table></body></html>", count, build)
	runFlatHeapTest(t, source, count, 2)
}

func TestShiftJISTabSeparatedRowsKeepTheHeapFlat(t *testing.T) {
	build := func(index int) string {
		return fmt.Sprintf("customer %07d \x93\xfa\x96\x7b\x8c\xea \x83\x41 with a longer description text\t%07d\n", index, index)
	}
	count := encodedMemoryRows(len(build(0)))
	source := fixedRows("", "", count, build)
	previous := setMemoryLimit(48 << 20)
	defer setMemoryLimit(previous)
	sampler := &readHeapSampler{}
	rows, cells, err := countRows(source, source.size(), memoryTestOptions(), sampler, WithEncoding("shift_jis"))
	if err != nil {
		t.Fatal(err)
	}
	if rows != count || cells != count*2 {
		t.Fatalf("%d rows and %d cells", rows, cells)
	}
	checkFlatHeap(t, sampler)
}

func TestShiftJISSpreadsheetMLRowsKeepTheHeapFlat(t *testing.T) {
	build := func(index int) string {
		return fmt.Sprintf(`<Row><Cell><Data ss:Type="String">customer %07d `+"\x93\xfa\x96\x7b\x8c\xea"+`</Data></Cell><Cell><Data ss:Type="Number">%d</Data></Cell></Row>`+"\n", index, 1000000+index)
	}
	count := encodedMemoryRows(len(build(0)))
	source := fixedRows(`<?xml version="1.0" encoding="shift_jis"?>`+spreadsheetMLHead[len(`<?xml version="1.0"?>`):]+`<Worksheet ss:Name="a"><Table>`, "</Table></Worksheet>"+spreadsheetMLTail, count, build)
	runFlatHeapTest(t, source, count, 2)
}
