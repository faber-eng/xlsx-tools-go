package xlsx

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type excelTextCheck struct {
	Kind    string `json:"kind"`
	Sheet   int    `json:"sheet"`
	Address string `json:"address,omitempty"`
	Index   int    `json:"index"`
	Text    string `json:"text"`
}

type excelTextFixture struct {
	File   string           `json:"file"`
	Checks []excelTextCheck `json:"checks"`
}

func excelForms(quotes bool) []string {
	var forms []string
	for _, form := range cleanedForms() {
		if form != "plain" && form != "_x" && (quotes || !strings.Contains(form, `"`)) {
			forms = append(forms, form)
		}
	}
	return forms
}

func cellName(column, row int) string {
	return string(appendCellReference(nil, row-1, column))
}

func TestWriteExcelTextFixtures(t *testing.T) {
	folder := os.Getenv("XLSX_TEXT_FIXTURES")
	if folder == "" {
		t.Skip("set XLSX_TEXT_FIXTURES to write the files that conformance/excel/check-escaped.ps1 opens")
	}
	var fixtures []excelTextFixture
	add := func(name string, data []byte, checks []excelTextCheck) {
		if err := os.WriteFile(filepath.Join(folder, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
		fixtures = append(fixtures, excelTextFixture{File: name, Checks: checks})
	}
	all, unquoted := excelForms(true), excelForms(false)

	var checks []excelTextCheck
	var header []Cell
	var objects, formulas []map[string]any
	var markup strings.Builder
	for index, form := range all {
		header = append(header, Cell{Value: Text(form)})
		objects = append(objects, map[string]any{"_x0041_": form})
		formulas = append(formulas, map[string]any{
			"f": Formula("T(" + quotedLiteral(form) + ")").WithResult(Text(form)),
			"l": Link("https://example.com/a_x0020_b").WithText(Text(form)),
		})
		markup.WriteString(`<tr><td data-type="text">` + strings.NewReplacer("&", "&amp;", "<", "&lt;").Replace(form) + `</td></tr>`)
		checks = append(checks,
			excelTextCheck{Kind: "value", Sheet: 1, Address: cellName(index, 1), Text: form},
			excelTextCheck{Kind: "value", Sheet: 1, Address: cellName(0, index+2), Text: form},
			excelTextCheck{Kind: "value", Sheet: 2, Address: cellName(0, index+2), Text: form},
			excelTextCheck{Kind: "value", Sheet: 3, Address: cellName(0, index+1), Text: form},
			excelTextCheck{Kind: "formula", Sheet: 4, Address: cellName(0, index+2), Text: "=T(" + quotedLiteral(form) + ")"},
			excelTextCheck{Kind: "value", Sheet: 4, Address: cellName(0, index+2), Text: form},
			excelTextCheck{Kind: "formula", Sheet: 4, Address: cellName(1, index+2), Text: `=HYPERLINK("https://example.com/a_x0020_b",` + quotedLiteral(form) + ")"},
			excelTextCheck{Kind: "value", Sheet: 4, Address: cellName(1, index+2), Text: form},
		)
	}
	add("cells.xlsx", writtenBy(t, Options{}, func(writer *Writer) error {
		return errors.Join(
			writer.WriteRows([]Row{{Cells: header, Header: true}}),
			writer.WriteRows(typedTextRows(all)),
			writer.AddSheet("objects"), writer.WriteObjects(objects),
			writer.AddSheet("html"), writer.WriteHTML(strings.NewReader("<table>"+markup.String()+"</table>")),
			writer.AddSheet("formulas"), writer.WriteObjects(formulas),
		)
	}), checks)

	var names []string
	checks = nil
	for index, form := range unquoted {
		names = append(names, strconv.Itoa(index)+form)
	}
	references := []Cell{{Value: Text("h")}}
	var referenceRows []Row
	for index, name := range names {
		references = append(references, Cell{Value: Text("v"), ListFormula: "'" + name + "'!$A$2:$A$2"})
		referenceRows = append(referenceRows, Row{Cells: []Cell{{Formula: "'" + name + "'!A2"}}})
		checks = append(checks,
			excelTextCheck{Kind: "sheetName", Sheet: index + 1, Text: name},
			excelTextCheck{Kind: "value", Sheet: len(names) + 1, Address: cellName(0, index+2), Text: "x"},
			excelTextCheck{Kind: "list", Sheet: len(names) + 1, Address: cellName(index+1, 2), Text: "='" + name + "'!$A$2:$A$2"},
		)
	}
	add("sheets.xlsx", writtenBy(t, Options{SheetName: names[0], AutoFilter: true}, func(writer *Writer) error {
		var failures []error
		for index, name := range names {
			if index > 0 {
				failures = append(failures, writer.AddSheet(name))
			}
			failures = append(failures, writer.WriteRows([]Row{{Header: true, Cells: []Cell{{Value: Text("h")}}}, {Cells: []Cell{{Value: Text("x")}}}}))
		}
		return errors.Join(append(failures,
			writer.AddSheet("references"),
			writer.WriteRows(append([]Row{{Header: true, Cells: references}}, referenceRows...)))...)
	}), checks)

	checks = nil
	var lists, formats []Cell
	for index, form := range unquoted {
		lists = append(lists, Cell{Value: Text("h"), List: []string{form, "z"}})
		formats = append(formats, Cell{Value: Number(1), Style: Style{NumberFormat: `"` + form + `"0`}})
		checks = append(checks,
			excelTextCheck{Kind: "list", Sheet: 1, Address: cellName(index, 2), Text: form + ",z"},
			excelTextCheck{Kind: "numberFormat", Sheet: 1, Address: cellName(index, 2), Text: `"` + form + `"0`},
		)
	}
	add("rules.xlsx", writtenBy(t, Options{}, func(writer *Writer) error {
		return writer.WriteRows([]Row{{Header: true, Cells: lists}, {Cells: formats}})
	}), checks)

	checks = nil
	for index, form := range unquoted {
		checks = append(checks,
			excelTextCheck{Kind: "series", Sheet: 1, Index: index, Text: form},
			excelTextCheck{Kind: "title", Sheet: 1, Index: index, Text: form},
			excelTextCheck{Kind: "axis", Sheet: 1, Index: index, Text: form},
			excelTextCheck{Kind: "format", Sheet: 1, Index: index, Text: `"` + form + `"0`},
			excelTextCheck{Kind: "alt", Sheet: 1, Index: index, Text: form},
		)
	}
	add("objects.xlsx", writtenBy(t, Options{}, func(writer *Writer) error {
		failures := []error{writer.WriteRows([]Row{{Cells: []Cell{{Value: Number(1)}, {Value: Number(2)}}}})}
		for index, form := range unquoted {
			failures = append(failures,
				writer.AddImage(ImageBytes(colorPNG(2, 2, byte(index), 0, 0)), cellName(3, index+1), WithImageAlt(form)),
				writer.AddChart(cellName(5, index*16+1), Chart{Type: ChartColumn, Title: form, XAxisTitle: form, NumberFormat: `"` + form + `"0`, Series: []ChartSeries{{Values: "A1:B1", Name: form}}}))
		}
		return errors.Join(failures...)
	}), checks)

	for _, prefix := range []string{"", "x"} {
		var rows []map[string]any
		checks = []excelTextCheck{
			{Kind: "sheetName", Sheet: 1, Text: "s_x0041_"},
			{Kind: "value", Sheet: 1, Address: "A1", Text: "a_x0041_b"},
			{Kind: "value", Sheet: 1, Address: "B1", Text: "_x0041_"},
			{Kind: "value", Sheet: 1, Address: "C1", Text: "_x00{{one}}_"},
			{Kind: "formula", Sheet: 1, Address: "D1", Text: `="_x0041_"`},
		}
		for index, form := range all {
			rows = append(rows, map[string]any{"key_x0041_": form})
			line := strconv.Itoa(index + 2)
			checks = append(checks,
				excelTextCheck{Kind: "value", Sheet: 1, Address: "A" + line, Text: form},
				excelTextCheck{Kind: "value", Sheet: 1, Address: "B" + line, Text: "c_x0041_d"},
				excelTextCheck{Kind: "value", Sheet: 1, Address: "C" + line, Text: "_x0041_"},
				excelTextCheck{Kind: "value", Sheet: 1, Address: "D" + line, Text: "_x0042_"},
				excelTextCheck{Kind: "formula", Sheet: 1, Address: "E" + line, Text: `="_x0041_"&A` + line},
			)
		}
		source := escapedHandPackage(t, "s_x005F_x0041_", escapedTemplateSheet(prefix), "")
		add("fill"+prefix+".xlsx", filledTemplate(t, source, TemplateOptions{}, map[string]any{"one": "_x0041_"}, rows), checks)
	}

	manifest := &bytes.Buffer{}
	if err := json.NewEncoder(manifest).Encode(fixtures); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "manifest.json"), manifest.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}
