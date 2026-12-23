package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

const (
	hostileCells    = 64000
	hostileTextSize = 32767
	hostileLimit    = 1000000
)

type countingWriter struct{ n int64 }

func (c *countingWriter) Write(data []byte) (int, error) {
	c.n += int64(len(data))
	return len(data), nil
}

func hostileXls() []byte {
	records := make([][]byte, 0, hostileCells)
	for row := range hostileCells {
		records = append(records, xLabelSST(row, 0, 0, 0))
	}
	return buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Hostile", records: records}}, sst: sstRecords(sstStrings(strings.Repeat("a", hostileTextSize)), sstOptions{})}, cfbOptions{})
}

func hostileXlsx(t testing.TB) []byte {
	var rows strings.Builder
	for row := 1; row <= hostileCells; row++ {
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d" t="s"><v>0</v></c></row>`, row, row)
	}
	return buildTestXLSX(t, testSheet(rows.String()), buildOptions{sharedStrings: testSharedStrings([]string{strings.Repeat("a", hostileTextSize)})})
}

func drainRows(workbook *Workbook) (int, error) {
	count := 0
	for _, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func openWith(t testing.TB, file []byte, options ...OpenOption) *Workbook {
	t.Helper()
	workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), options...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { workbook.Close() })
	return workbook
}

func TestMaxTextLimitStopsAHostileFileQuickly(t *testing.T) {
	files := map[string][]byte{".xls": hostileXls(), ".xlsx": hostileXlsx(t)}
	options := map[string]OpenOption{"MaxTextBytes": WithMaxTextBytes(hostileLimit), "MaxTextChars": WithMaxTextChars(hostileLimit)}
	for name, file := range files {
		for optionName, option := range options {
			began := time.Now()
			_, err := drainRows(openWith(t, file, option))
			var readErr *ReadError
			if !errors.As(err, &readErr) || readErr.Code != CodeLimit {
				t.Fatalf("%s %s: %v", name, optionName, err)
			}
			if !strings.Contains(readErr.Message, fmt.Sprintf("more than %d", hostileLimit)) || !strings.Contains(readErr.Message, optionName) {
				t.Errorf("%s %s: %q", name, optionName, readErr.Message)
			}
			if time.Since(began) > 2*time.Second {
				t.Errorf("%s %s: %v", name, optionName, time.Since(began))
			}
		}
		_, err := drainRows(openWith(t, file))
		expectCodeLimit(t, name+" without the option", err, "more than 1073741824 bytes", "default of WithMaxTextBytes")
		count, err := drainRows(openWith(t, file, WithMaxTextBytes(math.MaxInt64)))
		if err != nil || count != hostileCells {
			t.Errorf("%s with no limit: %d rows, %v", name, count, err)
		}
	}
}

func TestMaxTextLimitStopsConversionsBeforeTheOutputGrows(t *testing.T) {
	var output countingWriter
	_, err := XlsToXlsx(bytes.NewReader(hostileXls()), &output, XlsToXlsxOptions{Open: []OpenOption{WithMaxTextBytes(hostileLimit)}})
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Code != CodeLimit {
		t.Fatalf("%v", err)
	}
	if output.n > 2*hostileLimit {
		t.Errorf("%d bytes written", output.n)
	}
	workbook := openWith(t, hostileXlsx(t), WithMaxTextBytes(hostileLimit))
	output = countingWriter{}
	_, err = workbook.ToCSV(&output, XlsxToCSVOptions{})
	if !errors.As(err, &readErr) || readErr.Code != CodeLimit || output.n > 2*hostileLimit {
		t.Errorf("%v %d", err, output.n)
	}
}

func TestMaxTextLimitCountsAcrossRowsCallsAndInlineText(t *testing.T) {
	var rows strings.Builder
	for row := 1; row <= 10; row++ {
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d" t="inlineStr"><is><t>abcde</t></is></c></row>`, row, row)
	}
	workbook := openWith(t, buildTestXLSX(t, testSheet(rows.String()), buildOptions{}), WithMaxTextBytes(120))
	for range 2 {
		if _, err := drainRows(workbook); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := drainRows(workbook); err == nil {
		t.Error("the third read did not stop")
	}
}

func TestMaxTextLimitCountsEachKindOfXlsText(t *testing.T) {
	records := [][]byte{xLabel(0, 0, "abc", 0), xLabelSST(0, 1, 0, 0), xBoolErr(0, 2, 7, true, 0)}
	file := buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: records}}, sst: sstRecords(sstStrings("defg"), sstOptions{})}, cfbOptions{})
	total := int64(3 + 4 + len("#DIV/0!"))
	if _, err := drainRows(openWith(t, file, WithMaxTextBytes(total))); err != nil {
		t.Fatal(err)
	}
	if _, err := drainRows(openWith(t, file, WithMaxTextBytes(total-1))); err == nil {
		t.Fatal("the limit one below the total did not stop")
	}
}

func TestMaxTextUnitsDifferForNonAsciiText(t *testing.T) {
	text := "é日😀"
	file := buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: [][]byte{xLabel(0, 0, text, 0)}}}}, cfbOptions{})
	if _, err := drainRows(openWith(t, file, WithMaxTextChars(4))); err != nil {
		t.Errorf("4 UTF-16 units: %v", err)
	}
	if _, err := drainRows(openWith(t, file, WithMaxTextChars(3))); err == nil {
		t.Error("3 UTF-16 units did not stop")
	}
	if _, err := drainRows(openWith(t, file, WithMaxTextBytes(int64(len(text))))); err != nil {
		t.Errorf("%d bytes: %v", len(text), err)
	}
	if _, err := drainRows(openWith(t, file, WithMaxTextBytes(int64(len(text)-1)))); err == nil {
		t.Error("one byte less did not stop")
	}
}

func TestAFileUnderTheTextLimitReadsTheSameAsWithoutIt(t *testing.T) {
	records := [][]byte{xLabel(0, 0, "abc", 0), xNumber(0, 1, 5, 0), xLabel(1, 0, "defg", 0)}
	file := buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Small", records: records}}}, cfbOptions{})
	limited := collectFrom(t, openWith(t, file, WithMaxTextBytes(7)))
	free := collectFrom(t, openWith(t, file))
	if fmt.Sprint(limited) != fmt.Sprint(free) {
		t.Errorf("%v != %v", limited, free)
	}
	if _, err := drainRows(openWith(t, file, WithMaxTextBytes(6))); err == nil {
		t.Error("6 bytes did not stop")
	}
}

func collectFrom(t testing.TB, workbook *Workbook) []ReadRow {
	t.Helper()
	var rows []ReadRow
	for row, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	return rows
}

func TestMaxTextLimitRefusesANegativeValue(t *testing.T) {
	file := hostileXls()
	for _, option := range []OpenOption{WithMaxTextBytes(-1), WithMaxTextChars(-1)} {
		if _, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), option); err == nil {
			t.Error("a negative limit was accepted")
		}
	}
}

func TestSharedStringAmplificationStopsAtTheTextLimit(t *testing.T) {
	big := strings.Repeat("一", hostileTextSize)
	var records [][]byte
	for row := range 4000 {
		for column := range 16 {
			records = append(records, xLabelSST(row, column, 0, 0))
		}
	}
	file := buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: records}}, sst: sstRecords([]sstString{{text: big, forceHigh: true}}, sstOptions{})}, cfbOptions{})
	limit := int64(len(file)) * 3
	workbook := openWith(t, file, WithMaxSourceBytes(int64(len(file))), WithMaxTextBytes(limit))
	var counter countingWriter
	_, err := workbook.ToXlsx(&counter, XlsToXlsxOptions{})
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Code != CodeLimit {
		t.Fatalf("%v", err)
	}
	if counter.n > 4*limit {
		t.Errorf("%d bytes written for a limit of %d", counter.n, limit)
	}
}
