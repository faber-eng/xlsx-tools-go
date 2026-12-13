package xlsx

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
)

const memoryTestRows = 200000

func heapAfterGC() uint64 {
	runtime.GC()
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}

func writeManyRows(t testing.TB, count int) string {
	t.Helper()
	path := temporaryXLSX(t, nil)
	writer, err := CreateFile(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for start := 0; start < count; start += 1000 {
		batch := make([]Row, 0, 1000)
		for index := start; index < min(start+1000, count); index++ {
			batch = append(batch, Row{Cells: []Cell{
				{Value: Text(fmt.Sprintf("Customer %d", index))},
				{Value: Int(int64(index))},
				{Value: Text("paid")},
				{Value: Number(float64(index) * 13.37)},
			}})
		}
		if err := writer.WriteRows(batch); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadingManyRowsKeepsTheHeapFlat(t *testing.T) {
	path := writeManyRows(t, memoryTestRows)
	var samples []uint64
	count := 0
	for row, err := range ReadRows(path, ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		if len(row.Values) != 4 {
			t.Fatalf("row %d has %d values", row.Number, len(row.Values))
		}
		if count++; count%25000 == 0 {
			samples = append(samples, heapAfterGC())
		}
	}
	if count != memoryTestRows || len(samples) < 6 {
		t.Fatalf("read %d rows, %d samples", count, len(samples))
	}
	lowest, highest := samples[0], samples[0]
	for _, sample := range samples {
		lowest = min(lowest, sample)
		highest = max(highest, sample)
	}
	t.Logf("heap after GC in MB: first %.2f, last %.2f, spread %.2f", float64(samples[0])/1e6, float64(samples[len(samples)-1])/1e6, float64(highest-lowest)/1e6)
	if highest-lowest > 1<<20 {
		t.Errorf("the heap changed by %d bytes while the read went on", highest-lowest)
	}
}

func TestSharedStringTableMeasuredSize(t *testing.T) {
	const count = 100000
	text := strings.Repeat("0123456789", 6)
	before := heapAfterGC()
	table := newSharedStringTable(defaultMaxSharedStringBytes)
	for index := 0; index < count; index++ {
		if err := table.add([]byte(fmt.Sprintf("%s%07d", text, index))); err != nil {
			t.Fatal(err)
		}
	}
	table.finish()
	after := heapAfterGC()
	perString := float64(after-before) / count
	t.Logf("%d strings of 67 bytes: %.1f bytes of heap for each string, counted %.1f", count, perString, float64(table.bytes())/count)
	if perString > float64(table.bytes())/count*1.1 {
		t.Errorf("each string uses %.1f bytes", perString)
	}
	runtime.KeepAlive(table)
}

func TestZipDirectoryMeasuredSize(t *testing.T) {
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	for index := 0; index < maxZipEntries; index++ {
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("xl/worksheets/sheet%d.xml", index), Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, "x"); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	file := output.Bytes()
	before := heapAfterGC()
	opened, err := openZipArchive(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	after := heapAfterGC()
	perEntry := float64(after-before) / maxZipEntries
	t.Logf("%d entries: %.1f bytes for each entry, %.2f MB in all", maxZipEntries, perEntry, float64(after-before)/1e6)
	if perEntry > 300 {
		t.Errorf("each entry uses %.1f bytes", perEntry)
	}
	runtime.KeepAlive(opened)
}

func TestSharedStringFileHeapIsBoundedByTheTable(t *testing.T) {
	const count = 100000
	var items, cells strings.Builder
	for index := 0; index < count; index++ {
		fmt.Fprintf(&items, "<si><t>unique customer %d with a longer text</t></si>", index)
		fmt.Fprintf(&cells, `<row r="%d"><c r="A%d" t="s"><v>%d</v></c><c r="B%d"><v>%d</v></c></row>`, index+1, index+1, index, index+1, index)
	}
	sharedXML := `<sst xmlns="` + mainNamespace + `">` + items.String() + `</sst>`
	file := buildTestXLSX(t, testSheet(cells.String()), buildOptions{sharedStrings: sharedXML})
	workbook := openTestWorkbook(t, file)
	before := heapAfterGC()
	rows := 0
	for _, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		rows++
	}
	after := heapAfterGC()
	table, _ := workbook.loadSharedStrings(defaultMaxSharedStringBytes)
	t.Logf("%d rows: heap grew %.2f MB, the table counts %.2f MB", rows, float64(after-before)/1e6, float64(table.bytes())/1e6)
	if int64(after-before) > table.bytes()*2 {
		t.Errorf("the heap grew by %d bytes, the table counts %d", after-before, table.bytes())
	}
}
