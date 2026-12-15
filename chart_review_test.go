package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestEntryBudgetIsCheckedOnEverySheetAlsoWithChartsAndNoImages(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{})
	mustWrite(t, err)
	var failure error
	for sheet := 1; sheet <= 4096 && failure == nil; sheet++ {
		if failure = writer.AddSheet(fmt.Sprintf("S%d", sheet)); failure != nil {
			break
		}
		if failure = writer.WriteRows([]Row{{Cells: []Cell{{Value: Int(1)}}}}); failure != nil {
			break
		}
		if sheet <= 3999 {
			failure = writer.AddChart("C2", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "A"}}})
		}
	}
	if failure == nil {
		_, failure = writer.Close()
	}
	var limitErr *WorkbookLimitError
	if !errors.As(failure, &limitErr) || !strings.Contains(limitErr.Message, "zip entries") {
		t.Fatalf("want a WorkbookLimitError about zip entries, got %v", failure)
	}
}

func TestAWorkbookAtTheEntryBudgetStaysReadable(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	mustWrite(t, err)
	for sheet := 1; sheet <= 3000; sheet++ {
		mustWrite(t, writer.AddSheet(fmt.Sprintf("S%d", sheet)))
		mustWrite(t, writer.WriteRows([]Row{{Cells: []Cell{{Value: Int(1)}}}}))
		if sheet <= 2000 {
			mustWrite(t, writer.AddChart("C2", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "A"}}}))
		}
	}
	_, err = writer.Close()
	mustWrite(t, err)
	if count := len(unzipAll(t, output.Bytes())); count > 20000 {
		t.Fatalf("%d entries", count)
	}
	book, err := OpenWorkbookReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
	mustWrite(t, err)
	if len(book.Sheets()) != 3000 {
		t.Fatalf("%d sheets", len(book.Sheets()))
	}
}

func TestKeysOfClosedSheetsStayUnderAWorkbookLimit(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{})
	mustWrite(t, err)
	wide := func(sheet int) string {
		prefix := fmt.Sprintf("%d_", sheet)
		return prefix + strings.Repeat("k", maxStoredKeyUnits/2-len(prefix))
	}
	for sheet, name := range []string{"One", "Two", "Three"} {
		mustWrite(t, writer.AddSheet(name))
		mustWrite(t, writer.WriteObjects([]map[string]any{{wide(sheet + 1): 1}}, ObjectColumn{Key: wide(sheet + 1)}))
	}
	mustWrite(t, writer.AddSheet("Summary", AtPosition(0)))
	mustWrite(t, writer.AddChart("B2", Chart{Type: ChartColumn, DataSheet: "One", Series: []ChartSeries{{Key: wide(1)}}}))
	err = writer.AddChart("B20", Chart{Type: ChartColumn, DataSheet: "Three", Series: []ChartSeries{{Key: wide(3)}}})
	if got := chartErrorOf(t, err); got.Code != CodeBadRange || !strings.Contains(got.Message, "column letter") {
		t.Fatalf("error %v", err)
	}
}

func TestAKeyIsAmbiguousWhenALaterCallPlacesItInAnotherColumn(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{})
	mustWrite(t, err)
	mustWrite(t, writer.AddSheet("Data"))
	mustWrite(t, writer.WriteObjects([]map[string]any{{"a": 1, "b": 2}}))
	mustWrite(t, writer.WriteObjects([]map[string]any{{"b": 3}}, ObjectColumn{Key: "b"}))
	mustWrite(t, writer.WriteObjects([]map[string]any{{"a": 4}}, ObjectColumn{Key: "a"}, ObjectColumn{Key: "c"}))
	mustWrite(t, writer.AddSheet("Sum", AtPosition(0)))
	err = writer.AddChart("B2", Chart{Type: ChartColumn, DataSheet: "DATA", Series: []ChartSeries{{Key: "b"}}})
	if got := chartErrorOf(t, err); got.Code != CodeBadRange || !strings.Contains(got.Message, "more than one column") {
		t.Fatalf("error %v", err)
	}
}

func TestTheSameKeyInTheSameColumnStillResolves(t *testing.T) {
	built := buildCharts(t, Options{}, func(writer *Writer) {
		mustWrite(t, writer.AddSheet("Data"))
		mustWrite(t, writer.WriteObjects([]map[string]any{{"a": 1, "b": 2}}))
		mustWrite(t, writer.WriteObjects([]map[string]any{{"a": 3, "b": 4}}, ObjectColumn{Key: "a"}, ObjectColumn{Key: "b"}))
		mustWrite(t, writer.AddSheet("Sum", AtPosition(0)))
		mustWrite(t, writer.AddChart("B2", Chart{Type: ChartColumn, DataSheet: "Data", Series: []ChartSeries{{Key: "b"}}}))
	})
	assertContains(t, string(built.parts["xl/charts/chart1.xml"]), `<c:f>'Data'!$B$2:$B$3</c:f>`)
}

func TestSheetNamesWithCharactersXMLCannotHoldAreRefused(t *testing.T) {
	names := []string{"A\x01B", "\x01\x02", "A\x00", "A\xed\xa0\x80B", "A\xff", "A￿X", "A￾X"}
	for _, name := range names {
		writer, err := NewWriter(io.Discard, Options{})
		mustWrite(t, err)
		mustWrite(t, writer.WriteRows([]Row{{Cells: []Cell{{Value: Int(1)}}}}))
		failure := writer.AddSheet(name)
		if failure == nil || !strings.Contains(failure.Error(), "sheet name is not valid") {
			t.Errorf("%q: %v", name, failure)
		}
		if _, err := NewWriter(io.Discard, Options{SheetName: name}); err == nil || !strings.Contains(err.Error(), "sheet name is not valid") {
			t.Errorf("option %q: %v", name, err)
		}
	}
	if _, err := NewWriter(io.Discard, Options{SheetName: "Tab\tNew\nLineé\U0001F600"}); err != nil {
		t.Fatalf("valid characters refused: %v", err)
	}
}

func TestSheetNamesAreUniqueWithoutRegardToCase(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{})
	mustWrite(t, err)
	mustWrite(t, writer.AddSheet("Data"))
	if failure := writer.AddSheet("dATA"); failure == nil || !strings.Contains(failure.Error(), "already exists") {
		t.Fatalf("got %v", failure)
	}
}
