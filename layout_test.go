package xlsx

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestInvalidLayoutOptionsFail(t *testing.T) {
	cases := []struct {
		options Options
		message string
	}{
		{Options{FreezeRows: -1}, "freeze rows"},
		{Options{FreezeRows: MaxRows}, "freeze rows"},
		{Options{MaxRowHeight: 10}, "maximum row height"},
		{Options{MaxRowHeight: 410}, "maximum row height"},
		{Options{Columns: []Column{{}, {Width: -2}}}, "column width 2"},
		{Options{Columns: []Column{{VerticalAlign: "middle"}}}, "column 1: vertical alignment"},
		{Options{Columns: []Column{{Wrap: TextWrap(7)}}}, "column 1: wrap"},
	}
	for _, testCase := range cases {
		if _, err := NewWriter(io.Discard, testCase.options); err == nil || !strings.Contains(err.Error(), testCase.message) {
			t.Errorf("%+v: want %q, got %v", testCase.options, testCase.message, err)
		}
	}
}

func TestWithColumnsKeepsItsOwnCopy(t *testing.T) {
	columns := []Column{{Width: 12}}
	option := WithColumns(columns...)
	columns[0].Width = 99
	var settings sheetSettings
	option(&settings)
	if settings.columns[0].Width != 12 {
		t.Fatalf("want 12, got %v", settings.columns[0].Width)
	}
}

func TestAddSheetBeforeTheFirstRowCanTurnOffTheWriterLayout(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{FreezeRows: 1, AutoFilter: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("Data", WithAutoFilter(false), WithFreezeRows(0)); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteChunk("<tr><td>1</td></tr>"); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	sheet := sheetXML(t, output.Bytes(), 1)
	if strings.Contains(sheet, "autoFilter") || strings.Contains(sheet, "sheetViews") {
		t.Fatalf("want no filter and no frozen pane, got %s", sheet)
	}
}

func TestCellVerticalAlignmentMustBeTopCenterOrBottom(t *testing.T) {
	registry := newStyleRegistry()
	for _, valid := range []string{"", "top", "center", "bottom"} {
		if _, err := registry.indexOf(Style{VerticalAlign: valid}); err != nil {
			t.Errorf("%q: %v", valid, err)
		}
	}
	_, err := registry.indexOf(Style{VerticalAlign: "middle"})
	if err == nil || !strings.Contains(err.Error(), `Cell style: VerticalAlign must be "top", "center" or "bottom"`) {
		t.Errorf("got %v", err)
	}
}
