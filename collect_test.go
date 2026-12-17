package xlsx

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func expectCollectLimit(t *testing.T, err error, rows int) {
	t.Helper()
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Code != CodeLimit {
		t.Fatalf("want a LIMIT error, got %v", err)
	}
	want := "The sheet has more than " + strconv.Itoa(rows) + " rows. Set the maxRows argument of Collect"
	if !strings.Contains(readErr.Message, want) {
		t.Errorf("message %q does not have %q", readErr.Message, want)
	}
}

func TestCollectGivesRowsAndObjects(t *testing.T) {
	path := writeManyRows(t, 5)
	rows, err := Collect(ReadRows(path, ReadOptions{}), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 5 || rows[4].Number != 5 || len(rows[4].Values) != 4 {
		t.Fatalf("rows: %+v", rows)
	}
	objects, err := Collect(ReadObjects(path, ReadOptions{}), 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(objects) != 4 || objects[0].Number != 2 {
		t.Fatalf("objects: %+v", objects)
	}
	workbook, err := OpenWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	again, err := Collect(workbook.Rows(ReadOptions{}), 5)
	if err != nil || len(again) != 5 {
		t.Fatalf("workbook rows: %v, %d", err, len(again))
	}
	more, err := Collect(workbook.Objects(ReadOptions{}), 0)
	if err != nil || len(more) != 4 {
		t.Fatalf("workbook objects: %v, %d", err, len(more))
	}
}

func TestCollectKeepsEachRowApart(t *testing.T) {
	path := writeManyRows(t, 3)
	rows, err := Collect(ReadRows(path, ReadOptions{}), 0)
	if err != nil {
		t.Fatal(err)
	}
	for index, row := range rows {
		text, _ := row.Values[0].AsText()
		if text != "Customer "+strconv.Itoa(index) {
			t.Errorf("row %d: %q", index, text)
		}
	}
}

func TestCollectStopsPastTheLimit(t *testing.T) {
	path := writeManyRows(t, 5)
	rows, err := Collect(ReadRows(path, ReadOptions{}), 5)
	if err != nil || len(rows) != 5 {
		t.Fatalf("exact limit: %v, %d", err, len(rows))
	}
	rows, err = Collect(ReadRows(path, ReadOptions{}), 4)
	expectCollectLimit(t, err, 4)
	if rows != nil {
		t.Errorf("rows must be nil, got %d", len(rows))
	}
	_, err = Collect(ReadObjects(path, ReadOptions{}), 3)
	if err == nil {
		t.Fatal("4 objects must pass a limit of 3")
	}
	expectCollectLimit(t, err, 3)
}

func TestCollectChecksMaxRows(t *testing.T) {
	path := writeManyRows(t, 2)
	for _, bad := range []int{-1, MaxCollectRows + 1} {
		_, err := Collect(ReadRows(path, ReadOptions{}), bad)
		if err == nil || !strings.Contains(err.Error(), "maxRows must be 0 for the default of 100000, or a whole number from 1 to 1048576") {
			t.Errorf("%d: %v", bad, err)
		}
	}
	rows, err := Collect(ReadRows(path, ReadOptions{}), MaxCollectRows)
	if err != nil || len(rows) != 2 {
		t.Errorf("the largest value must work: %v, %d", err, len(rows))
	}
}

func TestCollectPassesReadErrors(t *testing.T) {
	_, err := Collect(ReadRows(filepath.Join(t.TempDir(), "missing.xlsx"), ReadOptions{}), 0)
	if err == nil {
		t.Fatal("a missing file must fail")
	}
}

func TestCollectReleasesTheSourceAndTheTemporaryFile(t *testing.T) {
	directory := isolateTemporaryDirectory(t)
	source := filepath.Join(t.TempDir(), "large.xls")
	content := utf16File("<table>"+strings.Repeat("<tr><td>aaaa</td></tr>", 80000)+"</table>", false)
	if err := os.WriteFile(source, content, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Collect(ReadRows(source, ReadOptions{}), 10)
	expectCollectLimit(t, err, 10)
	if names := temporaryFiles(t, directory); len(names) != 0 {
		t.Errorf("temporary files left: %v", names)
	}
	if err := os.Remove(source); err != nil {
		t.Errorf("the source stays open: %v", err)
	}
}

func TestCollectStopsTheReadAtTheLimitAndKeepsTheHeapFlat(t *testing.T) {
	path := writeManyRows(t, memoryTestRows)
	before := heapAfterGC()
	for round := 0; round < 3; round++ {
		_, err := Collect(ReadRows(path, ReadOptions{}), 1000)
		expectCollectLimit(t, err, 1000)
	}
	after := heapAfterGC()
	growth := int64(after) - int64(before)
	t.Logf("heap growth after GC: %d bytes", growth)
	if growth > 1<<20 {
		t.Errorf("the heap grew by %d bytes", growth)
	}
}

func TestCollectHoldsOnlyTheRowsUnderTheLimit(t *testing.T) {
	path := writeManyRows(t, memoryTestRows)
	before := heapAfterGC()
	rows, err := Collect(ReadRows(path, ReadOptions{}), 10000)
	expectCollectLimit(t, err, 10000)
	if rows != nil {
		t.Fatal("rows must be nil")
	}
	rows, err = Collect(ReadRows(path, ReadOptions{}), memoryTestRows)
	if err != nil || len(rows) != memoryTestRows {
		t.Fatalf("%v, %d", err, len(rows))
	}
	held := int64(heapAfterGC()) - int64(before)
	runtime.KeepAlive(rows)
	t.Logf("%d rows hold %.1f MB", len(rows), float64(held)/1e6)
	if held > int64(len(rows))*400 {
		t.Errorf("each row holds %d bytes", held/int64(len(rows)))
	}
}
