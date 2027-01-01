package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
)

func skippedRowNumbers(t testing.TB, options Options, rows ...Row) (string, error) {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows(rows); err != nil {
		writer.Abort(err)
		return "", err
	}
	if _, err := writer.Close(); err != nil {
		return "", err
	}
	found := ""
	workbook, err := OpenWorkbookReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	for row, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range row.Values {
			if text, ok := value.AsText(); ok {
				found += fmt.Sprintf("%d%s ", row.Number, text)
			}
		}
	}
	return found, nil
}

func TestSkipRowsSkipsAllItsRowsWhenARowspanEndsBeforeThem(t *testing.T) {
	for _, async := range []bool{false, true} {
		for _, rowspan := range []int{1, 2, 3, 6} {
			for _, skip := range []int{0, 1, 2, 3, 5, 9} {
				found, err := skippedRowNumbers(t, Options{Async: async},
					Row{Cells: []Cell{{Value: Text("a"), Rowspan: rowspan}}},
					Row{SkipRows: skip, Cells: []Cell{{Value: Text("b")}}},
					Row{Cells: []Cell{{Value: Text("c")}}})
				want := fmt.Sprintf("1a %db %dc ", 2+skip, 3+skip)
				if err != nil || found != want {
					t.Errorf("rowspan %d, skip %d: got %q, want %q, error %v", rowspan, skip, found, want, err)
				}
			}
		}
	}
}

func TestTheSkippedRowsAfterARowspanCountTowardTheRowLimit(t *testing.T) {
	first := Row{Cells: []Cell{{Value: Text("a"), Rowspan: 3}}}
	found, err := skippedRowNumbers(t, Options{MaxRows: 100}, first, Row{SkipRows: 98, Cells: []Cell{{Value: Text("b")}}})
	if err != nil || found != "1a 100b " {
		t.Errorf("got %q, error %v", found, err)
	}
	_, err = skippedRowNumbers(t, Options{MaxRows: 100}, first, Row{SkipRows: 99, Cells: []Cell{{Value: Text("b")}}})
	var limit *SheetRowLimitError
	if !errors.As(err, &limit) {
		t.Errorf("got %v", err)
	}
}

func lastDayKind(t *testing.T, options Options, rows ...Row) ValueKind {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows(rows); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	workbook, err := OpenWorkbookReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	kind := ValueEmpty
	for row, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		if len(row.Values) > 0 {
			kind = row.Values[0].Kind()
		}
	}
	return kind
}

func TestAHeaderRowAfterSkipRowsKeepsTheColumnFormats(t *testing.T) {
	day := Text("2026-01-02")
	for _, async := range []bool{false, true} {
		for _, rowspan := range []int{1, 3} {
			for _, skip := range []int{0, 1, 2, 5} {
				second := []Cell{{Value: Text("Name")}}
				if rowspan <= skip+1 {
					second = append([]Cell{{}}, second...)
				}
				third := []Cell{{Value: Text("x")}}
				if rowspan <= skip+2 {
					third = append([]Cell{{Value: day}}, third...)
				}
				kind := lastDayKind(t, Options{Async: async},
					Row{Header: true, Cells: []Cell{{Value: Text("Day"), Type: TypeDate, Rowspan: rowspan, Style: Style{NumberFormat: "yyyy/mm/dd"}}, {Value: Text("Group")}}},
					Row{Header: true, SkipRows: skip, Cells: second},
					Row{Cells: third},
					Row{Cells: []Cell{{Value: day}, {Value: Text("y")}}})
				if kind != ValueDate {
					t.Errorf("async %t, rowspan %d, skip %d: kind %v", async, rowspan, skip, kind)
				}
			}
		}
	}
}

func TestAHeaderRowAfterAnEmptyRowOfTheUserStartsNewColumnFormats(t *testing.T) {
	kind := lastDayKind(t, Options{},
		Row{Header: true, Cells: []Cell{{Value: Text("Day"), Type: TypeDate, Rowspan: 3}, {Value: Text("Group")}}},
		Row{},
		Row{Header: true, Cells: []Cell{{Value: Text("Name")}}},
		Row{Cells: []Cell{{Value: Text("2026-01-02")}, {Value: Text("x")}}})
	if kind != ValueText {
		t.Errorf("kind %v", kind)
	}
}

func eachRowComesAfterTheSkippedRows(t testing.TB, c *choices) {
	want := ""
	number := 0
	rows := make([]Row, 1+c.below(12))
	for index := range rows {
		rows[index].SkipRows = c.below(8)
		number += rows[index].SkipRows + 1
		for range 1 + c.below(4) {
			text := fmt.Sprintf(":%d", index)
			rows[index].Cells = append(rows[index].Cells, Cell{Value: Text(text), Rowspan: 1 + c.below(5), Colspan: 1 + c.below(2)})
			want += fmt.Sprintf("%d%s ", number, text)
		}
	}
	if found, err := skippedRowNumbers(t, Options{}, rows...); err != nil || found != want {
		t.Errorf("got %q, want %q, error %v", found, want, err)
	}
}
