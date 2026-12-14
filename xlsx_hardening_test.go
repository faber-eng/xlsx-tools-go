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

func TestHeaderWithManyEqualNamesGivesKeysInLinearTime(t *testing.T) {
	const columns = 16384
	var header, data strings.Builder
	for index := 0; index < columns; index++ {
		header.WriteString("<td>a</td>")
		data.WriteString("<td>1</td>")
	}
	file := htmlTable("<tr>" + header.String() + "</tr><tr>" + data.String() + "</tr>")
	workbook, err := openText(t, file)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	started := time.Now()
	count := 0
	for object, err := range workbook.Objects(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		if len(object.Keys) != columns || object.Keys[0] != "a" || object.Keys[1] != "a_2" || object.Keys[columns-1] != fmt.Sprintf("a_%d", columns) {
			t.Errorf("keys %v ... %v", object.Keys[:3], object.Keys[columns-2:])
		}
		count++
	}
	if count != 1 || time.Since(started) > time.Second {
		t.Errorf("%d objects in %v", count, time.Since(started))
	}
}

func TestHeaderKeysSkipNamesThatAreTaken(t *testing.T) {
	values := []Value{Text("a"), Text("a_2"), Text("a"), Text("a"), Text("a_3"), Text("a_2"), Empty(), Empty()}
	got := strings.Join(headerKeys(values), ",")
	if want := "a,a_2,a_3,a_4,a_3_2,a_2_2,G,H"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
