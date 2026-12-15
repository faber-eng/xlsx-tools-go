package xlsx

import (
	"fmt"
	"io"
	"strings"
	"testing"
)

func writeTwoKeysInOneColumn(t *testing.T) *Writer {
	t.Helper()
	writer, err := NewWriter(io.Discard, Options{})
	mustWrite(t, err)
	mustWrite(t, writer.AddSheet("Data"))
	rows := []map[string]any{{"a": 1, "b": 2, "c": 3}}
	mustWrite(t, writer.WriteObjects(rows, ObjectColumn{Key: "a"}, ObjectColumn{Key: "b"}))
	mustWrite(t, writer.WriteObjects(rows, ObjectColumn{Key: "c"}, ObjectColumn{Key: "b"}))
	return writer
}

func TestTwoKeysInOneColumnAreAmbiguous(t *testing.T) {
	for _, key := range []string{"a", "c"} {
		writer := writeTwoKeysInOneColumn(t)
		mustWrite(t, writer.AddSheet("Sum", AtPosition(0)))
		err := writer.AddChart("B2", Chart{Type: ChartColumn, DataSheet: "Data", Series: []ChartSeries{{Key: key}}})
		if got := chartErrorOf(t, err); got.Code != CodeBadRange || !strings.Contains(got.Message, "more than one column") {
			t.Fatalf("key %s: %v", key, err)
		}
	}
}

func TestTwoKeysInOneColumnAreAmbiguousOnTheOpenSheet(t *testing.T) {
	writer := writeTwoKeysInOneColumn(t)
	err := writer.AddChart("E1", Chart{Type: ChartColumn, Series: []ChartSeries{{Key: "c"}}})
	if got := chartErrorOf(t, err); got.Code != CodeBadRange || !strings.Contains(got.Message, "more than one column") {
		t.Fatalf("error %v", err)
	}
}

func TestAKeyOfAnotherColumnStillResolvesNextToAnAmbiguousPair(t *testing.T) {
	built := buildCharts(t, Options{}, func(writer *Writer) {
		mustWrite(t, writer.AddSheet("Data"))
		rows := []map[string]any{{"a": 1}}
		mustWrite(t, writer.WriteObjects(rows, ObjectColumn{Key: "a"}, ObjectColumn{Key: "b"}))
		mustWrite(t, writer.WriteObjects(rows, ObjectColumn{Key: "c"}, ObjectColumn{Key: "b"}))
		mustWrite(t, writer.AddSheet("Sum", AtPosition(0)))
		mustWrite(t, writer.AddChart("B2", Chart{Type: ChartColumn, DataSheet: "Data", Series: []ChartSeries{{Key: "b"}}}))
	})
	assertContains(t, string(built.parts["xl/charts/chart1.xml"]), `$B$`)
}

func TestStoredKeysCostMemoryNotOnlyCharacters(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{})
	mustWrite(t, err)
	before := heapAfterCollection()
	stored := 0
	for sheet := 0; sheet < 64; sheet++ {
		if sheet > 0 {
			mustWrite(t, writer.AddSheet(fmt.Sprint("S", sheet)))
		}
		columns := make([]ObjectColumn, 16384)
		for column := range columns {
			columns[column] = ObjectColumn{Key: string(rune(0x4e00 + column))}
		}
		mustWrite(t, writer.WriteObjects(nil, columns...))
		stored += len(writer.openKeys.columns)
	}
	growth := heapAfterCollection() - before
	t.Logf("%d keys stored, heap growth %.1f MB", stored, float64(growth)/1e6)
	if limit := uint64(maxStoredKeyUnits/(1+storedKeyOverhead)) + 1; uint64(stored) > limit {
		t.Fatalf("%d keys stored, at most %d", stored, limit)
	}
	if growth > 64<<20 {
		t.Fatalf("heap growth %d bytes", growth)
	}
	writer.Abort(nil)
}

func TestAStoredKeyDoesNotKeepItsCallerStringAlive(t *testing.T) {
	big := strings.Repeat("x", 200<<20)
	writer, err := NewWriter(io.Discard, Options{})
	mustWrite(t, err)
	mustWrite(t, writer.WriteObjects([]map[string]any{{"x": 1}}, ObjectColumn{Key: big[:1]}))
	mustWrite(t, writer.AddSheet(big[:3]))
	mustWrite(t, writer.AddChart("C2", Chart{Type: ChartColumn, Title: big[:5], Series: []ChartSeries{{Values: "A", Name: big[:7]}}}))
	mustWrite(t, writer.AddSheet("Two"))
	big = ""
	if heap := heapAfterCollection(); heap > 32<<20 {
		t.Fatalf("heap %d bytes", heap)
	}
	writer.Abort(nil)
}
