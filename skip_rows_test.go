package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
)

func skippedRowNumbers(t *testing.T, options Options, rows ...Row) (string, error) {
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
