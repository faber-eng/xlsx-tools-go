package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"
)

const maxCellsTestLimit = 100000

func rowspanHTML(rows int) []byte {
	var head strings.Builder
	head.WriteString("<table><tr>")
	for index := 0; index < 16; index++ {
		head.WriteString("<td rowspan=65534 colspan=1000>a")
	}
	head.WriteString("<td rowspan=65534 colspan=383>a")
	head.WriteString(strings.Repeat("<tr><td>1", rows))
	return []byte(head.String())
}

func farRightXLSX(t testing.TB, rows int) []byte {
	var body strings.Builder
	for row := 1; row <= rows; row++ {
		fmt.Fprintf(&body, `<row r="%d"><c r="XFD%d"><v>1</v></c></row>`, row, row)
	}
	return buildTestXLSX(t, testSheet(body.String()), buildOptions{})
}

func farRightXLS(rows int) []byte {
	var records [][]byte
	for row := 0; row < rows; row++ {
		records = append(records, xNumber(row, 255, 1, 0))
	}
	return buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Far", records: records}}}, cfbOptions{})
}

func farRightSpreadsheetML(rows int) []byte {
	return spreadsheetML(smlWorksheet(strings.Repeat(`<Row><Cell ss:Index="16384"><Data ss:Type="Number">1</Data></Cell></Row>`, rows)), "")
}

func farRightTSV(rows int) []byte {
	return []byte(strings.Repeat(strings.Repeat("\t", 16000)+"x\n", rows))
}

func slotsOf(data []byte, options ...OpenOption) (int, error) {
	workbook, err := OpenWorkbookReader(bytes.NewReader(data), int64(len(data)), options...)
	if err != nil {
		return 0, err
	}
	defer workbook.Close()
	slots := 0
	for row, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			return slots, err
		}
		slots += len(row.Values)
	}
	return slots, nil
}

func expectLimit(t *testing.T, err error, name string) {
	t.Helper()
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeLimit || !strings.Contains(failure.Message, "MaxCells") {
		t.Errorf("%s: got %v", name, err)
	}
}

func TestMaxCellsStopsAHostileFileQuickly(t *testing.T) {
	hostile := []struct {
		name  string
		build func() []byte
	}{
		{"HTML rowspan", func() []byte { return rowspanHTML(20000) }},
		{".xlsx far-right", func() []byte { return farRightXLSX(t, 20000) }},
		{".xls far-right", func() []byte { return farRightXLS(2000) }},
		{"SpreadsheetML far-right", func() []byte { return farRightSpreadsheetML(20000) }},
		{"tab-separated far-right", func() []byte { return farRightTSV(20000) }},
	}
	for _, entry := range hostile {
		source := entry.build()
		started := time.Now()
		_, err := slotsOf(source, WithMaxCells(maxCellsTestLimit))
		expectLimit(t, err, entry.name)
		if elapsed := time.Since(started); elapsed > 3*time.Second {
			t.Errorf("%s took %v", entry.name, elapsed)
		}
	}
}

func TestMaxCellsCountsTheSlotsOfARowExactly(t *testing.T) {
	file := []byte("<table><tr><td>a<td>b<td>c<tr><td>d</table>")
	if slots, err := slotsOf(file, WithMaxCells(4)); err != nil || slots != 4 {
		t.Errorf("limit 4: %d slots, %v", slots, err)
	}
	_, err := slotsOf(file, WithMaxCells(3))
	expectLimit(t, err, "limit 3")
	_, err = slotsOf(file, WithMaxCells(0))
	expectLimit(t, err, "limit 0")
}

func TestMaxCellsCountsAcrossAllRowsCalls(t *testing.T) {
	file := []byte("<table><tr><td>a<td>b</table>")
	workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), WithMaxCells(5))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	for call := 0; call < 2; call++ {
		for _, err := range workbook.Rows(ReadOptions{}) {
			if err != nil {
				t.Fatalf("call %d: %v", call, err)
			}
		}
	}
	for _, err := range workbook.Rows(ReadOptions{}) {
		expectLimit(t, err, "third call")
	}
}

func TestMaxCellsLimitsObjectsAndConversions(t *testing.T) {
	source := farRightXLSX(t, 200)
	workbook, err := OpenWorkbookReader(bytes.NewReader(source), int64(len(source)), WithMaxCells(1000))
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range workbook.Objects(ReadOptions{}) {
		if err != nil {
			expectLimit(t, err, "objects")
		}
	}
	workbook.Close()
	for name, run := range map[string]func(*Workbook) error{
		"csv":  func(w *Workbook) error { _, err := w.ToCSV(io.Discard, XlsxToCSVOptions{}); return err },
		"json": func(w *Workbook) error { _, err := w.ToJSON(io.Discard, XlsxToJSONOptions{}); return err },
		"xlsx": func(w *Workbook) error { _, err := w.ToXlsx(io.Discard, XlsToXlsxOptions{}); return err },
	} {
		workbook, err := OpenWorkbookReader(bytes.NewReader(source), int64(len(source)), WithMaxCells(1000))
		if err != nil {
			t.Fatal(err)
		}
		expectLimit(t, run(workbook), name)
		workbook.Close()
	}
}

func TestFilesUnderTheLimitReadTheSameWithAndWithoutMaxCells(t *testing.T) {
	sources := [][]byte{
		rowspanHTML(10), farRightXLSX(t, 10), farRightXLS(10), farRightSpreadsheetML(10), farRightTSV(10), []byte("<table><tr><td>a<td>b<tr><td>c</table>"),
	}
	read := func(data []byte, options ...OpenOption) []ReadRow {
		workbook, err := OpenWorkbookReader(bytes.NewReader(data), int64(len(data)), options...)
		if err != nil {
			t.Fatal(err)
		}
		defer workbook.Close()
		var rows []ReadRow
		for row, err := range workbook.Rows(ReadOptions{}) {
			if err != nil {
				t.Fatal(err)
			}
			rows = append(rows, row)
		}
		return rows
	}
	for index, source := range sources {
		if plain, limited := read(source), read(source, WithMaxCells(1<<40)); !reflect.DeepEqual(plain, limited) {
			t.Errorf("source %d differs", index)
		}
	}
}

func TestMaxCellsMustBeZeroOrMore(t *testing.T) {
	file := []byte("<table><tr><td>a</table>")
	if _, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), WithMaxCells(-1)); err == nil {
		t.Error("a negative limit must fail")
	}
}
