package xlsx

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestDurationFormatCode(t *testing.T) {
	codes := map[string]bool{
		"[h]:mm": true, "[hh]:mm:ss": true, "[H]:MM": true, "[mm]:ss": true, "[ss].00": true, "[Red][h]:mm": true, "[<1]h:mm;[h]:mm": true,
		`[h]:mm;-[h]:mm;"no days"`: true, `[h]" days"`: true, `[h]\d`: true, "[h]_d": true, "[h]:mm;@": true, `[h]"open`: true,
		"yyyy-mm-dd [h]:mm": false, "[h]:mm;yyyy": false, "d [h]": false, "[h]:mm D": false, "h:mm": false, "mm:ss": false, "[hm]": false, "[]": false,
		`"[h]"0`: false, `\[h]`: false, "0.00": false, "General": false, "": false, "[h": false,
	}
	for code, want := range codes {
		if got := isDurationFormatCode([]byte(code)); got != want {
			t.Errorf("isDurationFormatCode(%q) = %v", code, got)
		}
		if want && (!isDateFormatCode([]byte(code)) || readsAsDate([]byte(code))) {
			t.Errorf("%q: the template scan must see a date, and the reader must not", code)
		}
	}
	for id, want := range map[int]bool{14: true, 22: true, 45: true, 47: true, 0: false, 46: false, 49: false} {
		if readsBuiltinAsDate(id) != want {
			t.Errorf("readsBuiltinAsDate(%d) = %v", id, !want)
		}
	}
}

func durationXLSX(t *testing.T, numFmts string, formatID int, date1904 bool) []byte {
	t.Helper()
	styles := fmt.Sprintf(`<styleSheet xmlns="%s">%s<cellXfs count="2"><xf numFmtId="0"/><xf numFmtId="%d"/></cellXfs></styleSheet>`, mainNamespace, numFmts, formatID)
	var cells strings.Builder
	for index, value := range []string{"0", "0.5", "1", "1.5", "60.5", "-0.25"} {
		fmt.Fprintf(&cells, `<c r="%c1" s="1"><v>%s</v></c>`, 'A'+index, value)
	}
	sheet := testSheet(`<row r="1">` + cells.String() + `<c r="G1" s="1"><f>A1+1.5</f><v>1.5</v></c></row>`)
	return buildTestXLSX(t, sheet, buildOptions{styles: styles, date1904: date1904})
}

func TestDurationsOfXLSXAreNumbers(t *testing.T) {
	custom := `<numFmts count="1"><numFmt numFmtId="164" formatCode="[h]:mm"/></numFmts>`
	want := []any{0.0, 0.5, 1.0, 1.5, 60.5, -0.25, 1.5}
	for _, date1904 := range []bool{false, true} {
		for _, file := range [][]byte{durationXLSX(t, custom, 164, date1904), durationXLSX(t, "", 46, date1904)} {
			for _, serial := range []bool{false, true} {
				expectValues(t, collectRows(t, file, ReadOptions{SerialDates: serial})[0].Values, want...)
			}
			cell := collectRows(t, file, ReadOptions{Formulas: true})[0].Values[6]
			if cell.detail == nil || cell.detail.formula.Result.Kind() != ValueNumber || cell.detail.formula.Result.number != 1.5 {
				t.Errorf("the result of the formula is %v", cell)
			}
		}
	}
	own := durationXLSX(t, `<numFmts count="1"><numFmt numFmtId="46" formatCode="yyyy-mm-dd"/></numFmts>`, 46, false)
	for name, file := range map[string][]byte{"own 46": own, "45": durationXLSX(t, "", 45, false), "47": durationXLSX(t, "", 47, false)} {
		if value := collectRows(t, file, ReadOptions{})[0].Values[1]; value.Kind() != ValueDate {
			t.Errorf("%s: %v is not a date", name, value)
		}
	}
}

func durationSpreadsheetML(format string, date1904 bool, cells string) []byte {
	system := ""
	if date1904 {
		system = `<ExcelWorkbook xmlns="urn:schemas-microsoft-com:office:excel"><Date1904/></ExcelWorkbook>`
	}
	return []byte(`<?xml version="1.0"?><Workbook xmlns="urn:schemas-microsoft-com:office:spreadsheet" xmlns:ss="urn:schemas-microsoft-com:office:spreadsheet">` + system +
		`<Styles><Style ss:ID="p"><NumberFormat ss:Format="` + format + `"/></Style><Style ss:ID="t" ss:Parent="p"/></Styles>` +
		`<Worksheet ss:Name="A"><Table><Row>` + cells + `</Row></Table></Worksheet></Workbook>`)
}

func TestDurationsOfTextFilesAreNumbers(t *testing.T) {
	data := func(kind, value string) string {
		return `<Cell ss:StyleID="t"><Data ss:Type="` + kind + `">` + value + `</Data></Cell>`
	}
	cells := data("Number", "1.5") + data("DateTime", "1900-01-01T12:00:00.000") + data("DateTime", "1899-12-31T06:00:00.000")
	expectValues(t, collectRows(t, durationSpreadsheetML("[h]:mm", false, cells), ReadOptions{})[0].Values, 1.5, 1.5, 0.25)
	expectValues(t, collectRows(t, durationSpreadsheetML("[h]:mm", true, data("DateTime", "1904-01-02T12:00:00.000")), ReadOptions{})[0].Values, 1.5)
	for _, value := range collectRows(t, durationSpreadsheetML("yyyy-mm-dd", false, cells), ReadOptions{Location: time.UTC})[0].Values {
		if value.Kind() != ValueDate {
			t.Errorf("%v is not a date", value)
		}
	}
	html := `<html xmlns:x="urn:schemas-microsoft-com:office:excel"><style>.t {mso-number-format:"\[h\]\:mm";}</style>` +
		`<table><tr><td class=t x:num="1.5">36:00</td><td class=t>36:00</td></tr></table></html>`
	expectValues(t, collectRows(t, []byte(html), ReadOptions{})[0].Values, 1.5, "36:00")
}

func TestDurationsInTheConversions(t *testing.T) {
	file := durationXLSX(t, `<numFmts count="1"><numFmt numFmtId="164" formatCode="[h]:mm"/></numFmts>`, 164, false)
	var csv bytes.Buffer
	if _, err := XlsxToCSV(bytes.NewReader(file), &csv, XlsxToCSVOptions{}); err != nil {
		t.Fatal(err)
	}
	if want := "0,0.5,1,1.5,60.5,-0.25,1.5\r\n"; strings.TrimPrefix(csv.String(), "\ufeff") != want {
		t.Errorf("CSV %q, want %q", csv.String(), want)
	}
}
