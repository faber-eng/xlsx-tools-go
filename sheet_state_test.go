package xlsx

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const chartSheetFirstWorkbook = `<?xml version="1.0"?><workbook xmlns="` + mainNamespace + `" xmlns:r="` + relNamespace + `"><sheets><sheet name="Chart1" sheetId="1" r:id="rId9"/><sheet name="Data" sheetId="2" r:id="rId1"/></sheets></workbook>`

func workbookXML(t *testing.T, content []byte) string {
	t.Helper()
	return string(unzipParts(t, content)["xl/workbook.xml"])
}

func writeSheets(t *testing.T, options Options, sheets ...[]SheetOption) ([]byte, error) {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	if err != nil {
		return nil, err
	}
	for index, sheet := range sheets {
		if index > 0 || sheet != nil {
			if err := writer.AddSheet("S"+string(rune('A'+index)), sheet...); err != nil {
				return nil, err
			}
		}
		if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("x")}}}}); err != nil {
			return nil, err
		}
	}
	if _, err := writer.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func TestHiddenFirstSheetMovesTheActiveTab(t *testing.T) {
	content, err := writeSheets(t, Options{SheetState: SheetHidden}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	xml := workbookXML(t, content)
	for _, want := range []string{
		`<bookViews><workbookView firstSheet="1" activeTab="1"/></bookViews><sheets>`,
		`<sheet name="Sheet1" sheetId="1" state="hidden" r:id="rId1"/>`,
		`<sheet name="SB" sheetId="2" r:id="rId2"/>`,
	} {
		if !strings.Contains(xml, want) {
			t.Errorf("workbook.xml has no %s\n%s", want, xml)
		}
	}
}

func TestVeryHiddenAndMixedStates(t *testing.T) {
	content, err := writeSheets(t, Options{SheetState: SheetVeryHidden}, nil,
		[]SheetOption{WithSheetState(SheetHidden)}, []SheetOption{WithSheetState(SheetVisible)})
	if err != nil {
		t.Fatal(err)
	}
	xml := workbookXML(t, content)
	for _, want := range []string{`firstSheet="2" activeTab="2"`, `state="veryHidden"`, `state="hidden"`, `<sheet name="SC" sheetId="3" r:id="rId3"/>`} {
		if !strings.Contains(xml, want) {
			t.Errorf("workbook.xml has no %s\n%s", want, xml)
		}
	}
}

func TestVisibleFirstTabWritesNoBookViews(t *testing.T) {
	content, err := writeSheets(t, Options{}, nil, []SheetOption{WithSheetState(SheetHidden)})
	if err != nil {
		t.Fatal(err)
	}
	xml := workbookXML(t, content)
	if strings.Contains(xml, "bookViews") || !strings.Contains(xml, `state="hidden"`) {
		t.Errorf("workbook.xml: %s", xml)
	}
	plain, err := writeSheets(t, Options{SheetState: SheetVisible}, nil, []SheetOption{WithSheetState(SheetVisible)})
	if err != nil {
		t.Fatal(err)
	}
	if xml := workbookXML(t, plain); strings.Contains(xml, "bookViews") || strings.Contains(xml, "state=") {
		t.Errorf("a workbook of visible sheets must not change: %s", xml)
	}
}

func TestAddSheetStateBeforeTheFirstRowWinsOverTheOption(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{SheetState: SheetHidden})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("First", WithSheetState(SheetVisible)); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("x")}}}}); err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("Second"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("x")}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if xml := workbookXML(t, output.Bytes()); strings.Contains(xml, "state=") || strings.Contains(xml, "bookViews") {
		t.Errorf("workbook.xml: %s", xml)
	}
}

func TestSheetStateReadsBackFromTheWriter(t *testing.T) {
	content, err := writeSheets(t, Options{SheetState: SheetHidden}, nil, []SheetOption{WithSheetState(SheetVeryHidden)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	workbook, err := OpenWorkbookReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	want := []SheetState{SheetHidden, SheetVeryHidden, SheetVisible}
	for index, sheet := range workbook.Sheets() {
		if sheet.State != want[index] {
			t.Errorf("sheet %d: want %s, got %s", index, want[index], sheet.State)
		}
	}
}

func TestSheetStateMessages(t *testing.T) {
	_, err := NewWriter(io.Discard, Options{SheetState: "secret"})
	if err == nil || !strings.Contains(err.Error(), `The sheet state must be "visible", "hidden" or "veryHidden". The state is "secret".`) {
		t.Errorf("bad option: %v", err)
	}
	writer, err := NewWriter(io.Discard, Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = writer.AddSheet("Second", WithSheetState("Hidden"))
	if err == nil || !strings.Contains(err.Error(), `The state is "Hidden".`) {
		t.Errorf("bad AddSheet state: %v", err)
	}
	_, err = writeSheets(t, Options{SheetState: SheetHidden}, nil, []SheetOption{WithSheetState(SheetVeryHidden)})
	if err == nil || !strings.Contains(err.Error(), `At least one sheet must be visible. The workbook has 2 sheets, and all of them are "hidden" or "veryHidden".`) {
		t.Errorf("no visible sheet: %v", err)
	}
}

func TestNoVisibleSheetRemovesTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hidden.xlsx")
	writer, err := CreateFile(path, Options{SheetState: SheetHidden})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("x")}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err == nil {
		t.Fatal("a workbook with no visible sheet must fail")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the partial file stays: %v", err)
	}
}

func TestConversionsRefuseASheetState(t *testing.T) {
	xls, err := os.ReadFile(filepath.Join("testdata", "read", "xls", "files", "excel.xls"))
	if err != nil {
		t.Fatal(err)
	}
	runs := map[string]func(options Options) error{
		"csv": func(options Options) error {
			_, err := CSVToXlsx(strings.NewReader("a\n1\n"), io.Discard, CSVToXlsxOptions{Writer: options})
			return err
		},
		"json": func(options Options) error {
			_, err := JSONToXlsx(strings.NewReader(`[{"a":1}]`), io.Discard, JSONToXlsxOptions{Writer: options})
			return err
		},
		"xls": func(options Options) error {
			_, err := XlsToXlsx(bytes.NewReader(xls), io.Discard, XlsToXlsxOptions{Writer: options})
			return err
		},
	}
	for name, run := range runs {
		for _, state := range []SheetState{SheetVisible, SheetHidden, SheetVeryHidden, "secret"} {
			err := run(Options{SheetState: state})
			convertErr, isConvert := err.(*ConvertError)
			if !isConvert || convertErr.Code != ConvertBadOption || convertErr.Message != "A conversion writes one visible sheet. Remove the SheetState option." {
				t.Errorf("%s %q: %v", name, state, err)
			}
		}
		if err := run(Options{}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOverflowSheetsAreAlwaysVisible(t *testing.T) {
	var output bytes.Buffer
	input := "id\n1\n2\n3\n4\n5\n6\n"
	_, err := CSVToXlsx(strings.NewReader(input), &output, CSVToXlsxOptions{Writer: Options{MaxRows: 3}, SheetOverflow: OverflowNewSheet})
	if err != nil {
		t.Fatal(err)
	}
	xml := workbookXML(t, output.Bytes())
	if strings.Count(xml, "<sheet ") < 3 || strings.Contains(xml, "state=") || strings.Contains(xml, "bookViews") {
		t.Errorf("workbook.xml: %s", xml)
	}
}

func TestSummaryNamesTheSheetThatWasRead(t *testing.T) {
	content := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1"><v>5</v></c></row>`), buildOptions{
		workbook:      chartSheetFirstWorkbook,
		relationships: `<Relationship Id="rId9" Type="` + relNamespace + `/chartsheet" Target="chartsheets/sheet1.xml"/>`,
		extraParts:    [][2]string{{"xl/chartsheets/sheet1.xml", `<chartsheet xmlns="` + mainNamespace + `"/>`}},
	})
	var output bytes.Buffer
	summary, err := XlsxToCSV(bytes.NewReader(content), &output, XlsxToCSVOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Sheet != "Data" || summary.Rows != 1 {
		t.Errorf("CSV summary: %+v", summary)
	}
	output.Reset()
	summary, err = XlsxToJSON(bytes.NewReader(content), &output, XlsxToJSONOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Sheet != "Data" {
		t.Errorf("JSON summary: %+v", summary)
	}
	output.Reset()
	summary, err = XlsxToCSV(bytes.NewReader(content), &output, XlsxToCSVOptions{ReadOptions: ReadOptions{Sheet: SheetByIndex(1)}})
	if err != nil || summary.Sheet != "Data" {
		t.Errorf("by index: %+v %v", summary, err)
	}
}
