package xlsx

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

func farRightSheet(rows int) string {
	var builder strings.Builder
	for index := 1; index <= rows; index++ {
		fmt.Fprintf(&builder, `<row r="%d"><c r="XFD%d"><v>1</v></c></row>`, index, index)
	}
	return testSheet(builder.String())
}

func TestFarRightCellsKeepTheHeapFlat(t *testing.T) {
	const rows = 8000
	file := temporaryXLSX(t, buildTestXLSX(t, farRightSheet(rows), buildOptions{}))
	previous := debug.SetMemoryLimit(48 << 20)
	defer debug.SetMemoryLimit(previous)
	started := time.Now()
	var peak uint64
	count := 0
	for row, err := range ReadRows(file, ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		if len(row.Values) != maxRowCells {
			t.Fatalf("row %d has %d slots", row.Number, len(row.Values))
		}
		count++
		if count%1000 == 0 {
			var stats runtime.MemStats
			runtime.ReadMemStats(&stats)
			peak = max(peak, stats.HeapInuse)
		}
	}
	if count != rows {
		t.Fatalf("read %d rows", count)
	}
	t.Logf("%d rows of %d slots in %v, peak heap in use %.1f MB", rows, maxRowCells, time.Since(started), float64(peak)/1e6)
	if peak > 48<<20 {
		t.Errorf("the heap reached %d bytes", peak)
	}
}
