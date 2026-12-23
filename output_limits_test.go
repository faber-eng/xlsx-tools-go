package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const testTextValue = "abcdefghij"

func expectCodeLimit(t *testing.T, name string, err error, wanted ...string) {
	t.Helper()
	code, message := "", ""
	var read *ReadError
	var written *WorkbookLimitError
	switch {
	case errors.As(err, &read):
		code, message = string(read.Code), read.Message
	case errors.As(err, &written):
		code, message = written.Code, written.Message
	}
	if code != string(CodeLimit) {
		t.Errorf("%s: want LIMIT, got %v", name, err)
		return
	}
	for _, part := range wanted {
		if !strings.Contains(message, part) {
			t.Errorf("%s: %q does not contain %q", name, message, part)
		}
	}
}

func readAll(data []byte, read ReadOptions, open ...OpenOption) error {
	workbook, err := OpenWorkbookReader(bytes.NewReader(data), int64(len(data)), open...)
	if err != nil {
		return err
	}
	defer workbook.Close()
	for _, info := range workbook.Sheets() {
		read.Sheet = SheetByIndex(info.Index)
		for _, err := range workbook.Rows(read) {
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func textFormatFiles(t testing.TB) map[string][]byte {
	var xlsxRows, smlRows strings.Builder
	var records [][]byte
	for row := 1; row <= 10; row++ {
		fmt.Fprintf(&xlsxRows, `<row r="%d"><c r="A%d" t="inlineStr"><is><t>%s</t></is></c></row>`, row, row, testTextValue)
		smlRows.WriteString("<Row>" + smlCell("String", testTextValue) + "</Row>")
		records = append(records, xLabel(row-1, 0, testTextValue, 0))
	}
	return map[string][]byte{
		"xlsx":          buildTestXLSX(t, testSheet(xlsxRows.String()), buildOptions{}),
		"xls":           buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: records}}}, cfbOptions{}),
		"HTML":          []byte("<table>" + strings.Repeat("<tr><td>"+testTextValue+"</td></tr>", 10) + "</table>"),
		"SpreadsheetML": spreadsheetML(smlWorksheet(smlRows.String()), ""),
		"TSV":           []byte(strings.Repeat(testTextValue+"\tx\n", 10)),
	}
}

func TestTextLimitDefaultAndExplicitValuesForEachFormat(t *testing.T) {
	for name, file := range textFormatFiles(t) {
		total := int64(100)
		if name == "TSV" {
			total = 110
		}
		low := withDefaultLimits(total-1, 0, 0)
		expectCodeLimit(t, name+" default", readAll(file, ReadOptions{}, low), fmt.Sprintf("more than %d bytes", total-1), "default of WithMaxTextBytes", "math.MaxInt64")
		expectCodeLimit(t, name+" explicit", readAll(file, ReadOptions{}, WithMaxTextBytes(total-1)), "This is the MaxTextBytes limit.")
		expectCodeLimit(t, name+" zero", readAll(file, ReadOptions{}, WithMaxTextBytes(0)), "more than 0 bytes")
		for label, options := range map[string][]OpenOption{
			"default at the total":   {withDefaultLimits(total, 0, 0)},
			"higher than default":    {low, WithMaxTextBytes(total)},
			"no limit":               {low, WithMaxTextBytes(math.MaxInt64)},
			"near the largest value": {low, WithMaxTextBytes(math.MaxInt64 - 1)},
			"no option":              nil,
		} {
			if err := readAll(file, ReadOptions{}, options...); err != nil {
				t.Errorf("%s %s: %v", name, label, err)
			}
		}
		if err := readAll(file, ReadOptions{}, WithMaxTextBytes(-1)); err == nil {
			t.Errorf("%s: a negative limit was accepted", name)
		}
	}
}

func TestCellLimitDefaultAndExplicitValuesForEachFormat(t *testing.T) {
	files := map[string][]byte{
		"xlsx column XFD":          farRightXLSX(t, 3),
		"xls column IV":            farRightXLS(3),
		"SpreadsheetML ss:Index":   farRightSpreadsheetML(3),
		"SpreadsheetML merges":     spreadsheetML(smlWorksheet(strings.Repeat(`<Row><Cell ss:MergeAcross="16382"/>`+smlCell("Number", "1")+`</Row>`, 3)), ""),
		"HTML rowspan and colspan": rowspanHTML(3),
		"HTML colspan":             []byte("<table>" + strings.Repeat("<tr><td colspan=1000>a</td><td>b</td></tr>", 3) + "</table>"),
		"TSV":                      farRightTSV(3),
	}
	for name, file := range files {
		slots, err := slotsOf(file, WithMaxCells(math.MaxInt64))
		if err != nil || slots < 700 {
			t.Fatalf("%s: %d slots, %v", name, slots, err)
		}
		total := int64(slots)
		low := withDefaultLimits(0, total-1, 0)
		expectCodeLimit(t, name+" default", readAll(file, ReadOptions{}, low), fmt.Sprintf("more than %d cell slots", total-1), "default of WithMaxCells", "math.MaxInt64")
		expectCodeLimit(t, name+" explicit", readAll(file, ReadOptions{}, WithMaxCells(total-1)), "This is the MaxCells limit.")
		expectCodeLimit(t, name+" zero", readAll(file, ReadOptions{}, WithMaxCells(0)), "more than 0 cell slots")
		for label, options := range map[string][]OpenOption{
			"default at the total":   {withDefaultLimits(0, total, 0)},
			"higher than default":    {low, WithMaxCells(total)},
			"no limit":               {low, WithMaxCells(math.MaxInt64)},
			"near the largest value": {low, WithMaxCells(math.MaxInt64 - 1)},
		} {
			if err := readAll(file, ReadOptions{}, options...); err != nil {
				t.Errorf("%s %s: %v", name, label, err)
			}
		}
		if err := readAll(file, ReadOptions{}, WithMaxCells(-1)); err == nil {
			t.Errorf("%s: a negative limit was accepted", name)
		}
	}
}

func TestABlankRowCountsAsOneSlotWhenTheReaderGivesItOut(t *testing.T) {
	file := spreadsheetML(smlWorksheet(`<Row ss:Span="5000">`+smlCell("Number", "1")+`</Row><Row>`+smlCell("Number", "2")+`</Row>`), "")
	gap := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1"><v>1</v></c></row><row r="5002"><c r="A5002"><v>1</v></c></row>`), buildOptions{})
	for name, data := range map[string][]byte{"SpreadsheetML": file, ".xlsx": gap} {
		if err := readAll(data, ReadOptions{}, WithMaxCells(2)); err != nil {
			t.Fatal(name, err)
		}
		if err := readAll(data, ReadOptions{BlankRows: true}, WithMaxCells(5002)); err != nil {
			t.Fatal(name, err)
		}
		expectCodeLimit(t, name, readAll(data, ReadOptions{BlankRows: true}, WithMaxCells(5001)), "MaxCells")
		expectCodeLimit(t, name, readAll(data, ReadOptions{BlankRows: true}, withDefaultLimits(0, 5001, 0)), "default of WithMaxCells")
	}
	workbook := openWith(t, file)
	_, err := workbook.ToCSV(io.Discard, XlsxToCSVOptions{ReadOptions: ReadOptions{BlankRows: true}, MaxOutputBytes: 1000})
	expectCodeLimit(t, "blank rows", err, "MaxOutputBytes")
}

func sharedSheetXLSX(t testing.TB) []byte {
	workbook := `<?xml version="1.0"?><workbook xmlns="` + mainNamespace + `" xmlns:r="` + relNamespace + `"><sheets>` +
		`<sheet name="A" sheetId="1" r:id="rId1"/><sheet name="B" sheetId="2" r:id="rId1"/><sheet name="C" sheetId="3" r:id="rId1"/></sheets></workbook>`
	row := `<row r="1"><c r="A1" t="inlineStr"><is><t>` + testTextValue + `</t></is></c><c r="J1"><v>1</v></c></row>`
	return buildTestXLSX(t, testSheet(row), buildOptions{workbook: workbook})
}

func TestOneSheetPartUsedByManySheetsStopsAtBothLimits(t *testing.T) {
	file := sharedSheetXLSX(t)
	expectCodeLimit(t, "text default", readAll(file, ReadOptions{}, withDefaultLimits(29, 0, 0)), "default of WithMaxTextBytes")
	expectCodeLimit(t, "text explicit", readAll(file, ReadOptions{}, WithMaxTextBytes(29)), "MaxTextBytes")
	expectCodeLimit(t, "cells default", readAll(file, ReadOptions{}, withDefaultLimits(0, 29, 0)), "default of WithMaxCells")
	expectCodeLimit(t, "cells explicit", readAll(file, ReadOptions{}, WithMaxCells(29)), "MaxCells")
	if err := readAll(file, ReadOptions{}, WithMaxTextBytes(30), WithMaxCells(30)); err != nil {
		t.Fatal(err)
	}
}

func TestSharedFormulasStopAtTheTextLimit(t *testing.T) {
	var rows strings.Builder
	rows.WriteString(`<row r="1"><c r="A1"><f t="shared" ref="A1:A20" si="0">B1+C1+D1+E1</f><v>0</v></c></row>`)
	for row := 2; row <= 20; row++ {
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d"><f t="shared" si="0"/><v>0</v></c></row>`, row, row)
	}
	file := buildTestXLSX(t, testSheet(rows.String()), buildOptions{})
	read := ReadOptions{Formulas: true}
	expectCodeLimit(t, "default", readAll(file, read, withDefaultLimits(100, 0, 0)), "default of WithMaxTextBytes")
	expectCodeLimit(t, "explicit", readAll(file, read, WithMaxTextBytes(100)), "MaxTextBytes")
	if err := readAll(file, read, withDefaultLimits(100, 0, 0), WithMaxTextBytes(math.MaxInt64)); err != nil {
		t.Fatal(err)
	}
}

func TestTextLimitStopsPaddedRowsAndRowsWithManyCells(t *testing.T) {
	text := strings.Repeat("k", 32767)
	cell := `<c t="s"><v>0</v></c>`
	options := buildOptions{sharedStrings: `<sst xmlns="` + mainNamespace + `"><si><t>` + text + `</t></si></sst>`}
	for name, test := range map[string]struct {
		rows  string
		cells int64
	}{
		"spaces after the cell": {strings.Repeat("<row>"+cell+strings.Repeat(" ", 40000)+"</row>", 100), 100},
		"50 cells in each row":  {strings.Repeat("<row>"+strings.Repeat(cell, 50)+"</row>", 20), 1000},
	} {
		file := buildTestXLSX(t, testSheet(test.rows), options)
		if len(file) > 20000 {
			t.Errorf("%s: %d bytes", name, len(file))
		}
		total := test.cells * int64(len(text))
		expectCodeLimit(t, name+" default", readAll(file, ReadOptions{}, withDefaultLimits(total-1, 0, 0)), "default of WithMaxTextBytes")
		expectCodeLimit(t, name+" explicit", readAll(file, ReadOptions{}, WithMaxTextBytes(total-1)), "MaxTextBytes")
		if err := readAll(file, ReadOptions{}, WithMaxTextBytes(total)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestDefaultLimitsApplyToEachWayToOpen(t *testing.T) {
	file := textFormatFiles(t)["xlsx"]
	path := filepath.Join(t.TempDir(), "data.xlsx")
	if err := os.WriteFile(path, file, 0o600); err != nil {
		t.Fatal(err)
	}
	low := withDefaultLimits(0, 5, 0)
	drain := func(workbook *Workbook, err error) error {
		if err != nil {
			return err
		}
		defer workbook.Close()
		_, err = drainRows(workbook)
		return err
	}
	expectCodeLimit(t, "OpenWorkbook", drain(OpenWorkbook(path, low)), "WithMaxCells")
	expectCodeLimit(t, "OpenWorkbookStream", drain(OpenWorkbookStream(bytes.NewReader(file), low)), "WithMaxCells")
	var rowsError, objectsError error
	for _, err := range ReadRows(path, ReadOptions{}, low) {
		rowsError = err
	}
	for _, err := range ReadObjects(path, ReadOptions{}, low) {
		objectsError = err
	}
	expectCodeLimit(t, "ReadRows", rowsError, "WithMaxCells")
	expectCodeLimit(t, "ReadObjects", objectsError, "WithMaxCells")
	open := []OpenOption{low}
	_, err := XlsxToCSV(bytes.NewReader(file), io.Discard, XlsxToCSVOptions{Open: open})
	expectCodeLimit(t, "XlsxToCSV", err, "WithMaxCells")
	_, err = XlsxToJSON(bytes.NewReader(file), io.Discard, XlsxToJSONOptions{Open: open})
	expectCodeLimit(t, "XlsxToJSON", err, "WithMaxCells")
	_, err = XlsToXlsx(bytes.NewReader(file), io.Discard, XlsToXlsxOptions{Open: open})
	expectCodeLimit(t, "XlsToXlsx", err, "WithMaxCells")
}

func TestLimitsCountEveryReadOfOneWorkbook(t *testing.T) {
	file := textFormatFiles(t)["xlsx"]
	for name, option := range map[string]OpenOption{"text": withDefaultLimits(200, 0, 0), "cells": withDefaultLimits(0, 20, 0)} {
		workbook := openWith(t, file, option)
		for range 2 {
			if _, err := drainRows(workbook); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		for range 3 {
			_, err := drainRows(workbook)
			expectCodeLimit(t, name, err, "default of")
		}
	}
}

func TestLimitsWithConcurrentReadsOfOneWorkbook(t *testing.T) {
	file := textFormatFiles(t)["xlsx"]
	for name, options := range map[string]struct {
		option  OpenOption
		stopped int
	}{
		"text near the largest value":  {WithMaxTextBytes(math.MaxInt64 - 1), 0},
		"cells near the largest value": {WithMaxCells(math.MaxInt64 - 1), 0},
		"text for one read":            {WithMaxTextBytes(100), 3},
		"cells for one read":           {WithMaxCells(10), 3},
	} {
		workbook := openWith(t, file, options.option)
		var group sync.WaitGroup
		results := make([]error, 4)
		for index := range results {
			group.Go(func() {
				_, results[index] = drainRows(workbook)
			})
		}
		group.Wait()
		stopped := 0
		for _, err := range results {
			if err != nil {
				expectCodeLimit(t, name, err)
				stopped++
			}
		}
		if stopped < options.stopped || (options.stopped == 0 && stopped != 0) {
			t.Errorf("%s: %d reads stopped, want %d", name, stopped, options.stopped)
		}
	}
}

type closingBuffer struct {
	bytes.Buffer
	cause error
}

func (c *closingBuffer) CloseWithError(err error) error {
	c.cause = err
	return nil
}

func TestMaxOutputBytesBoundaries(t *testing.T) {
	long := strings.Repeat("h", 3000)
	rows := [][]Value{{Text(long), Text("b")}}
	for row := range 100 {
		rows = append(rows, []Value{Int(int64(row)), Text("x")})
	}
	file := buildXlsxBytes(t, Options{}, rows)
	converts := map[string]func(dst io.Writer, limit int64, open ...OpenOption) error{
		"CSV": func(dst io.Writer, limit int64, open ...OpenOption) error {
			_, err := XlsxToCSV(bytes.NewReader(file), dst, XlsxToCSVOptions{MaxOutputBytes: limit, Open: open})
			return err
		},
		"JSON objects": func(dst io.Writer, limit int64, open ...OpenOption) error {
			_, err := XlsxToJSON(bytes.NewReader(file), dst, XlsxToJSONOptions{MaxOutputBytes: limit, Open: open})
			return err
		},
		"NDJSON arrays": func(dst io.Writer, limit int64, open ...OpenOption) error {
			_, err := XlsxToJSON(bytes.NewReader(file), dst, XlsxToJSONOptions{MaxOutputBytes: limit, Open: open, Format: FormatNDJSON, Rows: RowsAsArrays})
			return err
		},
	}
	for name, convert := range converts {
		var whole bytes.Buffer
		if err := convert(&whole, math.MaxInt64); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		size := int64(whole.Len())
		for label, options := range map[string]struct {
			limit    int64
			override int64
		}{"exact": {size, 0}, "default at the size": {0, size}, "higher than default": {size, 10}, "no limit": {math.MaxInt64, 10}, "near the largest value": {math.MaxInt64 - 1, 0}} {
			var output bytes.Buffer
			if err := convert(&output, options.limit, withDefaultLimits(0, 0, options.override)); err != nil || output.String() != whole.String() {
				t.Errorf("%s %s: %d bytes, %v", name, label, output.Len(), err)
			}
		}
		for _, limit := range []int64{1, size / 2, size - 1} {
			stream := &closingBuffer{}
			err := convert(stream, limit)
			expectCodeLimit(t, name, err, fmt.Sprintf("larger than %d bytes", limit), "This is the MaxOutputBytes limit.")
			if int64(stream.Len()) > limit || stream.cause == nil {
				t.Errorf("%s limit %d: %d bytes written, closed with %v", name, limit, stream.Len(), stream.cause)
			}
		}
		stream := &closingBuffer{}
		expectCodeLimit(t, name+" default", convert(stream, 0, withDefaultLimits(0, 0, size-1)), "default of MaxOutputBytes", "math.MaxInt64")
		if int64(stream.Len()) >= size {
			t.Errorf("%s default: %d bytes written", name, stream.Len())
		}
		var converted *ConvertError
		if err := convert(io.Discard, -1); !errors.As(err, &converted) || converted.Code != ConvertBadOption {
			t.Errorf("%s negative: %v", name, err)
		}
	}
}

func TestMaxOutputBytesNeverWritesPastTheLimit(t *testing.T) {
	value := Text(strings.Repeat("v", 1000))
	rows := [][]Value{}
	for range 300 {
		rows = append(rows, []Value{value})
	}
	file := buildXlsxBytes(t, Options{}, rows)
	for _, limit := range []int64{0x8000, 0x10000, 0x18000, 0x30000} {
		output := &countingWriter{}
		_, err := XlsxToCSV(bytes.NewReader(file), output, XlsxToCSVOptions{MaxOutputBytes: limit})
		expectCodeLimit(t, "CSV", err)
		if output.n > limit {
			t.Errorf("limit %d: %d bytes written", limit, output.n)
		}
	}
}

func TestMaxOutputBytesRemovesTheFile(t *testing.T) {
	directory := t.TempDir()
	source := filepath.Join(directory, "data.xlsx")
	if err := os.WriteFile(source, buildXlsxBytes(t, Options{}, [][]Value{{Text("a")}, {Text("b")}}), 0o600); err != nil {
		t.Fatal(err)
	}
	csv, json := filepath.Join(directory, "out.csv"), filepath.Join(directory, "out.json")
	_, err := XlsxFileToCSVFile(source, csv, XlsxToCSVOptions{MaxOutputBytes: 2})
	expectCodeLimit(t, "CSV file", err)
	_, err = XlsxFileToJSONFile(source, json, XlsxToJSONOptions{MaxOutputBytes: 2})
	expectCodeLimit(t, "JSON file", err)
	for _, path := range []string{csv, json} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there: %v", path, err)
		}
	}
}

func wideCSV(columns, rows int) string {
	return strings.TrimSuffix(strings.Repeat("h,", columns), ",") + "\n" + strings.Repeat("x\n", rows)
}

func wideJSON(format JSONFormat, columns, rows int) string {
	var first strings.Builder
	first.WriteString("{")
	for column := range columns {
		if column > 0 {
			first.WriteString(",")
		}
		fmt.Fprintf(&first, `"k%d":1`, column)
	}
	first.WriteString("}")
	records := append([]string{first.String()}, strings.Split(strings.TrimSuffix(strings.Repeat("{};", rows-1), ";"), ";")...)
	if format == FormatArray {
		return "[" + strings.Join(records, ",") + "]"
	}
	return strings.Join(records, "\n")
}

func TestMaxCellsOfTheConversionsToXlsx(t *testing.T) {
	type convert func(dst io.Writer, limit int64, writer Options) error
	converts := map[string]convert{
		"CSV": func(dst io.Writer, limit int64, writer Options) error {
			_, err := CSVToXlsx(strings.NewReader(wideCSV(100, 10)), dst, CSVToXlsxOptions{MaxCells: limit, Writer: writer})
			return err
		},
	}
	for _, format := range []JSONFormat{FormatNDJSON, FormatArray} {
		converts["JSON "+string(format)] = func(dst io.Writer, limit int64, writer Options) error {
			_, err := JSONToXlsx(strings.NewReader(wideJSON(format, 100, 10)), dst, JSONToXlsxOptions{MaxCells: limit, Writer: writer, Format: format})
			return err
		}
	}
	const total = 1100
	for name, run := range converts {
		for label, options := range map[string]struct{ limit, override int64 }{
			"exact": {total, 0}, "default at the total": {0, total}, "higher than default": {total, 5}, "no limit": {math.MaxInt64, 5}, "near the largest value": {math.MaxInt64 - 1, 0},
		} {
			if err := run(io.Discard, options.limit, Options{defaultCells: options.override}); err != nil {
				t.Errorf("%s %s: %v", name, label, err)
			}
		}
		stream := &closingBuffer{}
		expectCodeLimit(t, name+" explicit", run(stream, total-1, Options{}), "conversion made more than 1099 cells", "This is the MaxCells limit.")
		if stream.cause == nil {
			t.Errorf("%s: the stream was not closed with the error", name)
		}
		expectCodeLimit(t, name+" default", run(io.Discard, 0, Options{defaultCells: total - 1}), "default of MaxCells", "math.MaxInt64")
		expectCodeLimit(t, name+" header only", run(io.Discard, 99, Options{}), "MaxCells")
		var converted *ConvertError
		if err := run(io.Discard, -1, Options{}); !errors.As(err, &converted) || converted.Code != ConvertBadOption {
			t.Errorf("%s negative: %v", name, err)
		}
	}
}

func TestMaxCellsCountsAllSheetsAndTheRepeatedHeaders(t *testing.T) {
	options := CSVToXlsxOptions{Writer: Options{MaxRows: 3}, SheetOverflow: OverflowNewSheet, MaxCells: 59}
	_, err := CSVToXlsx(strings.NewReader(wideCSV(10, 4)), io.Discard, options)
	expectCodeLimit(t, "two sheets of 30 cells", err, "MaxCells")
	options.MaxCells = 60
	if _, err := CSVToXlsx(strings.NewReader(wideCSV(10, 4)), io.Discard, options); err != nil {
		t.Fatal(err)
	}
}

func TestMaxCellsRemovesTheFileOfAConversionToXlsx(t *testing.T) {
	directory := t.TempDir()
	source, destination := filepath.Join(directory, "data.csv"), filepath.Join(directory, "out.xlsx")
	if err := os.WriteFile(source, []byte(wideCSV(100, 3000)), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := CSVFileToXlsxFile(source, destination, CSVToXlsxOptions{MaxCells: 200000})
	expectCodeLimit(t, "CSV file", err)
	if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file is still there: %v", err)
	}
}

func TestFarRightCellsStopAtTheOutputLimit(t *testing.T) {
	for name, file := range map[string][]byte{"xlsx column XFD": farRightXLSX(t, 3), "SpreadsheetML ss:Index": farRightSpreadsheetML(3)} {
		for format, convert := range map[string]func(workbook *Workbook, limit int64) error{
			"CSV": func(workbook *Workbook, limit int64) error {
				_, err := workbook.ToCSV(io.Discard, XlsxToCSVOptions{MaxOutputBytes: limit})
				return err
			},
			"JSON": func(workbook *Workbook, limit int64) error {
				_, err := workbook.ToJSON(io.Discard, XlsxToJSONOptions{MaxOutputBytes: limit, Rows: RowsAsArrays})
				return err
			},
		} {
			expectCodeLimit(t, name+" "+format+" explicit", convert(openWith(t, file), 40000), "This is the MaxOutputBytes limit.")
			expectCodeLimit(t, name+" "+format+" default", convert(openWith(t, file, withDefaultLimits(0, 0, 40000)), 0), "default of MaxOutputBytes")
			if err := convert(openWith(t, file), 0); err != nil {
				t.Errorf("%s %s: %v", name, format, err)
			}
		}
	}
}
