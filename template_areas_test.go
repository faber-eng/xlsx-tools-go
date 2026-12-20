package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type tplSheetSpec struct {
	name string
	rows string
	tail string
}

type tplWorkbookOptions struct {
	names          string
	extraParts     map[string]string
	extraOverrides map[string]string
	sheetRels      map[int]string
}

func tplNum(reference string, value int) string {
	return fmt.Sprintf(`<c r="%s"><v>%d</v></c>`, reference, value)
}

func tplFormulaCell(reference, text string) string {
	return fmt.Sprintf(`<c r="%s"><f>%s</f></c>`, reference, text)
}

func tplWorkbookOf(t testing.TB, sheets []tplSheetSpec, options tplWorkbookOptions) []byte {
	t.Helper()
	parts := map[string]string{}
	overrides := map[string]string{}
	for name, kind := range options.extraOverrides {
		overrides[name] = kind
	}
	var sheetTags, relationships string
	for index, sheet := range sheets {
		id := index + 1
		sheetTags += fmt.Sprintf(`<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, sheet.name, id, id)
		relationships += fmt.Sprintf(`<Relationship Id="rId%d" Type="%s/worksheet" Target="worksheets/sheet%d.xml"/>`, id, tplRelNS, id)
		part := fmt.Sprintf("xl/worksheets/sheet%d.xml", id)
		parts[part] = `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheetData>` + sheet.rows + `</sheetData>` + sheet.tail + `</worksheet>`
		overrides[part] = tplWorksheet
		if rels, found := options.sheetRels[index]; found {
			parts[fmt.Sprintf("xl/worksheets/_rels/sheet%d.xml.rels", id)] = tplRels(rels)
		}
	}
	names := ""
	if options.names != "" {
		names = `<definedNames>` + options.names + `</definedNames>`
	}
	parts["xl/workbook.xml"] = `<?xml version="1.0"?><workbook xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheets>` + sheetTags + `</sheets>` + names + `<calcPr calcId="191029"/></workbook>`
	parts["xl/_rels/workbook.xml.rels"] = tplRels(relationships)
	for name, text := range options.extraParts {
		parts[name] = text
	}
	return tplPackage{parts: parts, overrides: overrides}.build(t)
}

func tplAreaRun(t testing.TB, source []byte, values map[string]any, open TemplateOptions, fills func(*TemplateWriter)) tplFilled {
	t.Helper()
	template := tplMustOpen(t, source, open)
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{Values: values})
	if err != nil {
		t.Fatal(err)
	}
	fills(writer)
	result, err := writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	return tplFilled{data: output.Bytes(), files: tplFileTexts(t, output.Bytes()), result: result}
}

func tplWriteObjects(t testing.TB, area *TemplateAreaWriter, rows ...map[string]any) {
	t.Helper()
	if err := area.WriteObjects(rows); err != nil {
		t.Fatal(err)
	}
}

func tplAreaFormula(t testing.TB, rows map[int][]Value, number, column int) string {
	t.Helper()
	return tplFormula(t, rows[number][column])
}

func TestTemplateAreasSingleValueAndDefaultArea(t *testing.T) {
	source := tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: `<row r="2">` + tplInline("A2", "{{customer}}") + tplInline("B2", "{{number}}") + `</row>` +
		`<row r="4">` + tplInline("A4", "Item") + tplInline("B4", "Price") + `</row>` +
		`<row r="5">` + tplInline("A5", "{{item}}") + tplInline("B5", "{{price}}") + tplInline("C5", "{{price}}") + `</row>` +
		`<row r="6">` + tplInline("A6", "Total") + tplFormulaCell("B6", "SUM(B5:B5)") + `</row>`}}, tplWorkbookOptions{})
	template := tplMustOpen(t, source, TemplateOptions{})
	if len(template.Areas()) != 0 {
		t.Fatal("areas depend on the values")
	}
	filled, err := tplTryFill(t, source, []map[string]any{{"item": "a", "price": 1}, {"item": "b", "price": 2}}, map[string]any{"customer": "PT Maju", "number": "INV-1"}, TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rows := tplRowsOf(t, filled.data, 0)
	if text, _ := rows[2][0].AsText(); text != "PT Maju" {
		t.Fatalf("%+v", rows[2])
	}
	if got := tplAreaFormula(t, rows, 7, 1); got != "SUM(B5:B6)" {
		t.Fatal(got)
	}
	if filled.result.Areas[0].Name != "default" {
		t.Fatalf("%+v", filled.result.Areas)
	}
}

func TestTemplateAreasBadAreaNamesTheRowsAndSheets(t *testing.T) {
	source := tplWorkbookOf(t, []tplSheetSpec{
		{name: "Data", rows: `<row r="2">` + tplInline("A2", "{{customer}}") + `</row><row r="5">` + tplInline("A5", "{{item}}") + `</row>`},
		{name: "Other", rows: `<row r="1">` + tplInline("A1", "{{x}}") + `</row>`},
	}, tplWorkbookOptions{})
	template := tplMustOpen(t, source, TemplateOptions{})
	_, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	tplExpectTemplateError(t, err, TemplateBadArea, `sheet "Data" row 2`, `sheet "Data" row 5`, `sheet "Other" row 1`, "{{area.key}}")
	if _, err := template.NewWriter(io.Discard, TemplateWriterOptions{Values: map[string]any{"customer": "x", "x": 1}}); err != nil {
		t.Fatal(err)
	}
}

func TestTemplateAreasTheRowWithTheMostMarkersIsNotChosen(t *testing.T) {
	source := tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: `<row r="2">` + tplInline("A2", "{{a}}") + tplInline("B2", "{{b}}") + tplInline("C2", "{{c}}") + `</row><row r="5">` + tplInline("A5", "{{d}}") + `</row>`}}, tplWorkbookOptions{})
	template := tplMustOpen(t, source, TemplateOptions{})
	_, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	tplExpectTemplateError(t, err, TemplateBadArea)
	writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{Values: map[string]any{"a": 1, "b": 2, "c": 3}})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteObjects([]map[string]any{{"d": 1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

func tplTwoNamedAreas(t testing.TB) []byte {
	return tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: `<row r="3">` + tplInline("A3", "{{sales.date}}") + tplInline("B3", "{{sales.amount}}") + tplInline("C3", "{{sales.date}}") + `</row>` +
		`<row r="4">` + tplInline("A4", "Sales total") + tplFormulaCell("B4", "SUM(B3:B3)") + `</row>` +
		`<row r="8">` + tplInline("A8", "{{costs.name}}") + tplInline("B8", "{{costs.amount}}") + `</row>` +
		`<row r="9">` + tplInline("A9", "Costs total") + tplFormulaCell("B9", "SUM(B8:B8)") + `</row>`}}, tplWorkbookOptions{})
}

func TestTemplateAreasSeveralAreasAndOneKeyInSeveralColumns(t *testing.T) {
	source := tplTwoNamedAreas(t)
	template := tplMustOpen(t, source, TemplateOptions{})
	areas := template.Areas()
	if len(areas) != 2 || areas[0].Name != "sales" || areas[0].Row != 3 || strings.Join(areas[0].Keys, ",") != "date,amount" || areas[1].Name != "costs" || areas[1].Row != 8 {
		t.Fatalf("%+v", areas)
	}
	filled := tplAreaRun(t, source, nil, TemplateOptions{}, func(writer *TemplateWriter) {
		if names := writer.AreaNames(); strings.Join(names, ",") != "sales,costs" {
			t.Fatal(names)
		}
		area, err := writer.Area("sales")
		if err != nil {
			t.Fatal(err)
		}
		tplWriteObjects(t, area, map[string]any{"date": "d1", "amount": 1}, map[string]any{"date": "d2", "amount": 2}, map[string]any{"date": "d3", "amount": 3})
		costs, err := writer.Area("costs")
		if err != nil {
			t.Fatal(err)
		}
		tplWriteObjects(t, costs, map[string]any{"name": "x", "amount": 10}, map[string]any{"name": "y", "amount": 20})
	})
	rows := tplRowsOf(t, filled.data, 0)
	if text, _ := rows[5][2].AsText(); text != "d3" {
		t.Fatalf("%+v", rows[5])
	}
	if got := tplAreaFormula(t, rows, 6, 1); got != "SUM(B3:B5)" {
		t.Fatal(got)
	}
	if got := tplAreaFormula(t, rows, 12, 1); got != "SUM(B10:B11)" {
		t.Fatal(got)
	}
	want := "[{sales Data 3 3 5} {costs Data 2 10 11}]"
	if fmt.Sprint(filled.result.Areas) != want {
		t.Fatalf("%v", filled.result.Areas)
	}
}

func TestTemplateAreasSharedRowsRepeatedNamesAndValuesInAnAreaRowAreBadAreas(t *testing.T) {
	side := tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: `<row r="3">` + tplInline("A3", "{{a.x}}") + tplInline("B3", "{{b.y}}") + `</row>`}}, tplWorkbookOptions{})
	_, err := tplMustOpen(t, side, TemplateOptions{}).NewWriter(io.Discard, TemplateWriterOptions{})
	tplExpectTemplateError(t, err, TemplateBadArea, "side by side")
	spread := tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: `<row r="3">` + tplInline("A3", "{{a.x}}") + `</row><row r="6">` + tplInline("A6", "{{a.y}}") + `</row>`}}, tplWorkbookOptions{})
	_, err = tplMustOpen(t, spread, TemplateOptions{}).NewWriter(io.Discard, TemplateWriterOptions{})
	tplExpectTemplateError(t, err, TemplateBadArea, "more than one row")
	mixed := tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: `<row r="3">` + tplInline("A3", "{{a.x}}") + tplInline("B3", "{{customer}}") + `</row>`}}, tplWorkbookOptions{})
	_, err = tplMustOpen(t, mixed, TemplateOptions{}).NewWriter(io.Discard, TemplateWriterOptions{Values: map[string]any{"customer": "x"}})
	tplExpectTemplateError(t, err, TemplateBadArea, "single value")
}

func tplTwoPlainAreas(t testing.TB) []byte {
	return tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: `<row r="2">` + tplInline("A2", "{{a.v}}") + `</row><row r="3">` + tplFormulaCell("A3", "SUM(A2:A2)") + `</row>` +
		`<row r="5">` + tplInline("A5", "{{b.v}}") + `</row><row r="6">` + tplFormulaCell("A6", "SUM(A5:A5)+A3") + `</row>`}}, tplWorkbookOptions{})
}

func TestTemplateAreasWritingAnEarlierAreaAfterALaterOneIsAreaOrder(t *testing.T) {
	template := tplMustOpen(t, tplTwoPlainAreas(t), TemplateOptions{})
	writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	second, _ := writer.Area("b")
	first, _ := writer.Area("a")
	tplWriteObjects(t, second, map[string]any{"v": 1})
	err = first.WriteObjects([]map[string]any{{"v": 1}})
	tplExpectTemplateError(t, err, TemplateAreaOrder, "order of the sheets")
}

func TestTemplateAreasAnAreaWithoutRowsKeepsOneTemplateRowAndTheOtherShifts(t *testing.T) {
	filled := tplAreaRun(t, tplTwoPlainAreas(t), nil, TemplateOptions{}, func(writer *TemplateWriter) {
		area, _ := writer.Area("b")
		tplWriteObjects(t, area, map[string]any{"v": 1}, map[string]any{"v": 2})
	})
	rows := tplRowsOf(t, filled.data, 0)
	if got := tplAreaFormula(t, rows, 3, 0); got != "SUM(A2:A2)" {
		t.Fatal(got)
	}
	if got := tplAreaFormula(t, rows, 7, 0); got != "SUM(A5:A6)+A3" {
		t.Fatal(got)
	}
	if filled.result.Areas[0].Rows != 0 || filled.result.Areas[1].Rows != 2 {
		t.Fatalf("%+v", filled.result.Areas)
	}
}

func TestTemplateAreasRelativeReferencesOfALaterAreaRowAreNotRefused(t *testing.T) {
	source := tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: `<row r="5">` + tplInline("A5", "{{a.v}}") + `</row><row r="6">` + tplFormulaCell("A6", "SUM(A5:A5)") + `</row>` +
		`<row r="10">` + tplInline("A10", "{{b.v}}") + tplFormulaCell("B10", "A10*2") + tplFormulaCell("C10", "A10/$A$11") + `</row><row r="11">` + tplFormulaCell("A11", "SUM(A10:A10)") + `</row>`}}, tplWorkbookOptions{})
	filled := tplAreaRun(t, source, nil, TemplateOptions{}, func(writer *TemplateWriter) {
		a, _ := writer.Area("a")
		tplWriteObjects(t, a, map[string]any{"v": 1}, map[string]any{"v": 2}, map[string]any{"v": 3})
		b, _ := writer.Area("b")
		tplWriteObjects(t, b, map[string]any{"v": 4}, map[string]any{"v": 5})
	})
	sheet := filled.files["xl/worksheets/sheet1.xml"]
	for _, text := range []string{"<f>A12*2</f>", "<f>A13*2</f>", "<f>A13/_fill_1</f>"} {
		if !strings.Contains(sheet, text) {
			t.Fatalf("no %s in %s", text, sheet)
		}
	}
	if !strings.Contains(filled.files["xl/workbook.xml"], `<definedName name="_fill_1" hidden="1">'Data'!$A$14</definedName>`) {
		t.Fatal(filled.files["xl/workbook.xml"])
	}
}

func TestTemplateAreasUnknownAreaAndTheWholeWriterOnSeveralAreas(t *testing.T) {
	template := tplMustOpen(t, tplTwoPlainAreas(t), TemplateOptions{})
	writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = writer.Area("c")
	tplExpectTemplateError(t, err, TemplateNoArea, "a, b")
	err = writer.WriteObjects([]map[string]any{{"v": 1}})
	tplExpectTemplateError(t, err, TemplateBadArea, "writer.Area(name)")
}

func TestTemplateAreasOnTwoSheetsUseHiddenNamesForTotalsOnTheFirstSheet(t *testing.T) {
	source := tplWorkbookOf(t, []tplSheetSpec{
		{name: "Items", rows: `<row r="1">` + tplFormulaCell("A1", "SUM(Payments!B3:B3)") + tplFormulaCell("B1", "SUM(A3:A3)") + `</row><row r="3">` + tplInline("A3", "{{items.n}}") + `</row>`},
		{name: "Payments", rows: `<row r="3">` + tplInline("A3", "{{pay.d}}") + tplInline("B3", "{{pay.amount}}") + `</row><row r="4">` + tplFormulaCell("B4", "SUM(B3:B3)") + `</row>`},
	}, tplWorkbookOptions{})
	filled := tplAreaRun(t, source, nil, TemplateOptions{}, func(writer *TemplateWriter) {
		items, _ := writer.Area("items")
		tplWriteObjects(t, items, map[string]any{"n": 1}, map[string]any{"n": 2}, map[string]any{"n": 3})
		pay, _ := writer.Area("pay")
		tplWriteObjects(t, pay, map[string]any{"d": "a", "amount": 5}, map[string]any{"d": "b", "amount": 6})
	})
	sheet1 := filled.files["xl/worksheets/sheet1.xml"]
	workbook := filled.files["xl/workbook.xml"]
	for _, text := range []string{"<f>SUM(_fill_1)</f>", "<f>SUM(_fill_2)</f>"} {
		if !strings.Contains(sheet1, text) {
			t.Fatalf("no %s in %s", text, sheet1)
		}
	}
	for _, text := range []string{`<definedName name="_fill_1" hidden="1">Payments!$B$3:$B$4</definedName>`, `<definedName name="_fill_2" hidden="1">'Items'!$A$3:$A$5</definedName>`} {
		if !strings.Contains(workbook, text) {
			t.Fatalf("no %s in %s", text, workbook)
		}
	}
	if !strings.Contains(filled.files["xl/worksheets/sheet2.xml"], "SUM(B3:B4)") || strings.Index(workbook, "definedNames") > strings.Index(workbook, "<calcPr") {
		t.Fatal(workbook)
	}
}

func tplHeadTotal(t testing.TB) []byte {
	return tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: `<row r="1">` + tplFormulaCell("B1", "SUM(B5:B5)") + tplFormulaCell("C1", "SUM(B5:B5)*2") + tplFormulaCell("D1", "B6+1") + tplFormulaCell("E1", "B2") + `</row>` +
		`<row r="2">` + tplNum("B2", 7) + `</row>` +
		`<row r="5">` + tplInline("A5", "{{item}}") + tplInline("B5", "{{price}}") + tplFormulaCell("C5", "B5/$B$6") + `</row>` +
		`<row r="6">` + tplInline("A6", "Total") + tplFormulaCell("B6", "SUM(B5:B5)") + `</row>`}}, tplWorkbookOptions{})
}

func TestTemplateAreasATotalAboveTheAreaUsesHiddenNamesAndEqualReferencesShareOne(t *testing.T) {
	filled := tplFill(t, tplHeadTotal(t), []map[string]any{{"item": "a", "price": 1}, {"item": "b", "price": 2}, {"item": "c", "price": 3}}, nil, TemplateOptions{})
	sheet := filled.files["xl/worksheets/sheet1.xml"]
	for _, text := range []string{`<c r="B1"><f>SUM(_fill_1)</f></c>`, `<c r="C1"><f>SUM(_fill_1)*2</f></c>`, `<c r="D1"><f>_fill_2+1</f></c>`, `<c r="E1"><f>B2</f></c>`, `<c r="B8"><f>SUM(B5:B7)</f></c>`} {
		if !strings.Contains(sheet, text) {
			t.Fatalf("no %s in %s", text, sheet)
		}
	}
	if !strings.Contains(filled.files["xl/workbook.xml"], `<definedNames><definedName name="_fill_1" hidden="1">'Data'!$B$5:$B$7</definedName><definedName name="_fill_2" hidden="1">'Data'!$B$8</definedName></definedNames><calcPr`) {
		t.Fatal(filled.files["xl/workbook.xml"])
	}
}

func TestTemplateAreasATemplateRowFormulaThatReadsATotalBelowUsesAHiddenName(t *testing.T) {
	filled := tplFill(t, tplHeadTotal(t), []map[string]any{{"item": "a", "price": 1}, {"item": "b", "price": 2}}, nil, TemplateOptions{})
	sheet := filled.files["xl/worksheets/sheet1.xml"]
	for _, text := range []string{`<c r="C5" s="0"><f>B5/_fill_2</f></c>`, `<c r="C6" s="0"><f>B6/_fill_2</f></c>`} {
		if !strings.Contains(sheet, text) {
			t.Fatalf("no %s in %s", text, sheet)
		}
	}
	if !strings.Contains(filled.files["xl/workbook.xml"], `<definedName name="_fill_2" hidden="1">'Data'!$B$7</definedName>`) || !strings.Contains(filled.files["xl/workbook.xml"], "</sheets><definedNames>") {
		t.Fatal(filled.files["xl/workbook.xml"])
	}
}

func TestTemplateAreasARelativeReferenceBelowInTheTemplateRowIsRefused(t *testing.T) {
	source := tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: `<row r="5">` + tplInline("A5", "{{x}}") + tplFormulaCell("B5", "A5/A6") + `</row><row r="6">` + tplNum("A6", 10) + `</row>`}}, tplWorkbookOptions{})
	_, err := tplOpen(t, source, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "cell B5", "A6", "$A$6")
}

func TestTemplateAreasATotalOnAnEarlierSheetUsesTheFinalRows(t *testing.T) {
	source := tplWorkbookOf(t, []tplSheetSpec{
		{name: "Summary", rows: `<row r="1">` + tplFormulaCell("A1", "SUM(Data!B5:B5)") + tplFormulaCell("B1", "Data!B6") + `</row>`},
		{name: "Data", rows: `<row r="5">` + tplInline("A5", "{{item}}") + tplInline("B5", "{{price}}") + `</row><row r="6">` + tplFormulaCell("B6", "SUM(B5:B5)") + `</row>`},
	}, tplWorkbookOptions{})
	filled := tplFill(t, source, []map[string]any{{"item": "a", "price": 1}, {"item": "b", "price": 2}}, nil, TemplateOptions{})
	summary := filled.files["xl/worksheets/sheet1.xml"]
	if !strings.Contains(summary, "<f>SUM(Data!B5:B6)</f>") || !strings.Contains(summary, "<f>Data!B7</f>") || strings.Contains(filled.files["xl/workbook.xml"], "_fill_") {
		t.Fatal(summary)
	}
}

func TestTemplateAreasHiddenNamesSkipNumbersTheTemplateUses(t *testing.T) {
	source := tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: `<row r="1">` + tplFormulaCell("A1", "SUM(A5:A5)") + `</row><row r="5">` + tplInline("A5", "{{x}}") + `</row>`}},
		tplWorkbookOptions{names: `<definedName name="_fill_7">Data!$A$1</definedName>`})
	filled := tplFill(t, source, []map[string]any{{"x": 1}, {"x": 2}}, nil, TemplateOptions{})
	if !strings.Contains(filled.files["xl/worksheets/sheet1.xml"], "<f>SUM(_fill_8)</f>") || !strings.Contains(filled.files["xl/workbook.xml"], `<definedName name="_fill_7">Data!$A$1</definedName><definedName name="_fill_8" hidden="1">`) {
		t.Fatal(filled.files["xl/workbook.xml"])
	}
}

func TestTemplateAreasActiveContentIsRefusedUnlessAllowed(t *testing.T) {
	rows := `<row r="5">` + tplInline("A5", "{{x}}") + `</row>`
	link := tplWorkbookOptions{
		extraParts:     map[string]string{"xl/externalLinks/externalLink1.xml": `<?xml version="1.0"?><externalLink xmlns="` + tplMainNS + `"><externalBook/></externalLink>`},
		extraOverrides: map[string]string{"xl/externalLinks/externalLink1.xml": tplCT + ".spreadsheetml.externalLink+xml"},
	}
	source := tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: rows}}, link)
	_, err := tplOpen(t, source, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateActiveContent, "externalLink1")
	filled, err := tplTryFill(t, source, []map[string]any{{"x": 1}}, nil, TemplateOptions{AllowActiveContent: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, found := filled.files["xl/externalLinks/externalLink1.xml"]; !found {
		t.Fatal("the external link is gone")
	}
	oleRels := map[int]string{0: `<Relationship Id="rId1" Type="` + tplRelNS + `/oleObject" Target="../embeddings/oleObject1.bin"/>`}
	_, err = tplOpen(t, tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: rows}}, tplWorkbookOptions{sheetRels: oleRels}), TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateActiveContent, "oleObject")
}

func tplLowsWorkbook(t testing.TB, rows string, tail, names string, second bool) []byte {
	sheets := []tplSheetSpec{{name: "Data", rows: rows, tail: tail}}
	if second {
		sheets = append(sheets, tplSheetSpec{name: "Other", rows: `<row r="1"><c r="B6" t="n"><f t="dataTable" ref="B6:B7" dt2D="0" dtr="0" r1="A1"/><v>41</v></c><c r="C6"><v>42</v></c></row>`})
	}
	return tplWorkbookOf(t, sheets, tplWorkbookOptions{names: names})
}

func TestTemplateLowsAValueBeforeTheFormulaIsRefusedAtOpen(t *testing.T) {
	for _, attribute := range []string{"", ` t="str"`, ` t="b"`} {
		rows := `<row r="5">` + tplInline("A5", "{{a}}") + `</row><row r="6"><c r="B6"` + attribute + `><v>9</v><f>B5</f></c></row>`
		_, err := tplOpen(t, tplLowsWorkbook(t, rows, "", "", false), TemplateOptions{Area: CellArea("Data", "A5")})
		var failure *ReadError
		if !errors.As(err, &failure) || failure.Code != CodeBadXML || !strings.Contains(failure.Message, "Cell B6") || !strings.Contains(failure.Message, "Data") {
			t.Fatalf("%q: %v", attribute, err)
		}
	}
}

func TestTemplateLowsAFormulaBeforeTheValuePassesAndAValueWithoutFormulaKeepsItsType(t *testing.T) {
	rows := `<row r="1"><c r="A1" t="str"><f>B5</f><v>old</v></c><c r="C1" t="b"><f>1=1</f><v>1</v></c><c r="D1" t="str"><v>keep</v></c><c r="E1" t="str"><v>old</v><is><t>x</t></is></c></row>` +
		`<row r="5">` + tplInline("A5", "{{a}}") + `</row>`
	filled := tplFill(t, tplLowsWorkbook(t, rows, "", "", false), []map[string]any{{"a": 1}, {"a": 2}}, nil, TemplateOptions{})
	sheet := filled.files["xl/worksheets/sheet1.xml"]
	for _, text := range []string{`<c r="A1"><f>B5</f></c>`, `<c r="C1"><f>1=1</f></c>`, `<c r="D1" t="str"><v>keep</v></c>`, `<c r="E1" t="str"><v>old</v><is>`} {
		if !strings.Contains(sheet, text) {
			t.Fatalf("no %s in %s", text, sheet)
		}
	}
}

func TestTemplateLowsADataTableCellOnASheetWithoutAnAreaLosesItsCachedValue(t *testing.T) {
	rows := `<row r="1"><c r="A1"><f>SUM(Data!A5:A5)</f></c></row><row r="5">` + tplInline("A5", "{{a}}") + `</row>`
	filled := tplFill(t, tplLowsWorkbook(t, rows, "", "", true), []map[string]any{{"a": 1}, {"a": 2}}, nil, TemplateOptions{})
	other := filled.files["xl/worksheets/sheet2.xml"]
	if strings.Contains(other, "<v>41</v>") || !strings.Contains(other, "<v>42</v>") || !strings.Contains(other, `<c r="B6"><f t="dataTable"`) {
		t.Fatal(other)
	}
}

func TestTemplateLowsHiddenNamesAtTheLargestNumbers(t *testing.T) {
	rows := `<row r="1"><c r="A1"><f>SUM(A5:A5)</f></c><c r="B1"><f>A5</f></c></row><row r="5">` + tplInline("A5", "{{a}}") + `</row>`
	near := tplFill(t, tplLowsWorkbook(t, rows, "", `<definedName name="_fill_999999999">Data!$A$1</definedName>`, false), []map[string]any{{"a": 1}, {"a": 2}}, nil, TemplateOptions{})
	if !strings.Contains(near.files["xl/workbook.xml"], `name="_fill_1000000000" hidden="1"`) {
		t.Fatal(near.files["xl/workbook.xml"])
	}
	last := tplFill(t, tplLowsWorkbook(t, rows, "", `<definedName name="_fill_999999999999998">Data!$A$1</definedName>`, false), []map[string]any{{"a": 1}, {"a": 2}}, nil, TemplateOptions{})
	if !strings.Contains(last.files["xl/workbook.xml"], `name="_fill_999999999999999" hidden="1"`) {
		t.Fatal(last.files["xl/workbook.xml"])
	}
	large := tplLowsWorkbook(t, rows, "", `<definedName name="_fill_999999999999999">Data!$A$1</definedName>`, false)
	_, err := tplTryFill(t, large, []map[string]any{{"a": 1}, {"a": 2}}, nil, TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "_fill_")
}

func TestTemplateLowsHyperlinksThatAllLeaveTheSheetAreDroppedWhenMergesAreAdded(t *testing.T) {
	rows := `<row r="1">` + tplInline("A1", "x") + `</row><row r="5">` + tplInline("A5", "{{a}}") + tplInline("B5", "{{b}}") + `</row>`
	tail := `<hyperlinks><hyperlink ref="A1048576" location="Data!A1"/></hyperlinks><pageMargins left="1" right="1" top="1" bottom="1" header="0" footer="0"/>`
	template := tplMustOpen(t, tplLowsWorkbook(t, rows, tail, "", false), TemplateOptions{})
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	span := func(text string) Row { return Row{Cells: []Cell{{Value: Text(text), Colspan: 2}}} }
	if err := writer.WriteRows([]Row{span("a"), span("b")}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	sheet := tplFileTexts(t, output.Bytes())["xl/worksheets/sheet1.xml"]
	after := sheet[strings.Index(sheet, "</sheetData>"):]
	if !strings.HasPrefix(after, `</sheetData><mergeCells count="2">`) || strings.Contains(after, "hyperlink") || !strings.Contains(after, "<pageMargins") {
		t.Fatal(after)
	}
}

func TestTemplateReviewFormulaCellsLoseTheCachedValueAndItsType(t *testing.T) {
	rows := `<row r="1">` + tplInline("A1", "Report") + `</row>` +
		`<row r="2">` + tplInline("A2", "Customer: {{customer}}") + tplInline("C2", "{{customer}}") + `<c r="F2" t="str"><f>"x"&amp;"y"</f><v>xy</v></c><c r="G2" t="b"><f>1=1</f><v>1</v></c><c r="H2" t="e"><f>1/0</f><v>#DIV/0!</v></c></row>` +
		`<row r="4">` + tplInline("A4", "Date") + `</row>` +
		`<row r="5">` + tplInline("A5", "{{date}}") + tplInline("B5", "{{item}}") + tplInline("C5", "{{qty}}") + `<c r="D5"><f>C5*2</f><v>2</v></c></row>` +
		`<row r="6">` + tplInline("A6", "Total") + `<c r="C6"><f>SUM(C5:C5)</f><v>1</v></c><c r="D6" t="str"><f>"s"</f><v>stale</v></c><c r="E6" t="b"><v>1</v></c><c r="F6"><v>3</v></c></row>`
	filled := tplFill(t, tplFullTemplate(tplFullOptions{sheet1Rows: rows}).build(t), tplItems(3), map[string]any{"customer": "x"}, tplFullOpen)
	sheet := filled.files["xl/worksheets/sheet1.xml"]
	for _, text := range []string{`<c r="F2"><f>&quot;x&quot;&amp;&quot;y&quot;</f></c>`, `<c r="G2"><f>1=1</f></c>`, `<c r="H2"><f>1/0</f></c>`, `<c r="D8"><f>&quot;s&quot;</f></c>`, `<c r="C8"><f>SUM(C5:C7)</f></c>`, `<c r="E8" t="b"><v>1</v></c>`, `<c r="F8"><v>3</v></c>`} {
		if !strings.Contains(sheet, text) {
			t.Fatalf("no %s in %s", text, sheet)
		}
	}
	if strings.Contains(sheet, "stale") {
		t.Fatal("stale value")
	}
}

func TestTemplateReviewASheetWithFormulasIsRewrittenOnEveryFillAndOneWithoutIsCopied(t *testing.T) {
	formulas := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData><row r="1"><c r="A1"><f>SUM(Data!B:B)</f><v>9</v></c><c r="B1" t="str"><f>"k"</f><v>old</v></c><c r="C1"><v>5</v></c></row></sheetData></worksheet>`
	for _, count := range []int{0, 1, 3} {
		filled := tplFill(t, tplFullTemplate(tplFullOptions{sheet2: formulas}).build(t), tplItems(count), map[string]any{"customer": "x"}, tplFullOpen)
		sheet := filled.files["xl/worksheets/sheet2.xml"]
		if !strings.Contains(sheet, `<c r="A1"><f>SUM(Data!B:B)</f></c>`) || !strings.Contains(sheet, `<c r="C1"><v>5</v></c>`) || strings.Contains(sheet, "<v>9</v>") {
			t.Fatalf("%d rows: %s", count, sheet)
		}
	}
	plain := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData><row r="1"><c r="A1"><v>5</v></c></row></sheetData></worksheet>`
	filled := tplFill(t, tplFullTemplate(tplFullOptions{sheet2: plain}).build(t), tplItems(1), map[string]any{"customer": "x"}, tplFullOpen)
	if filled.files["xl/worksheets/sheet2.xml"] != plain {
		t.Fatal(filled.files["xl/worksheets/sheet2.xml"])
	}
}

func TestTemplateReviewTableAreaMatchesKeysWithoutRegardToCase(t *testing.T) {
	source := tplFullTemplate(tplFullOptions{}).build(t)
	filled := tplFill(t, source, []map[string]any{{"Date": 1, "ITEM": "a", "qty": 2}, {"Date": 3, "ITEM": "b", "qty": 4}}, map[string]any{"customer": "x"}, TemplateOptions{Area: TableArea("Sales")})
	rows := tplRowsOf(t, filled.data, 0)
	if text, _ := rows[5][1].AsText(); text != "a" {
		t.Fatalf("%+v", rows[5])
	}
	if text, _ := rows[6][1].AsText(); text != "b" {
		t.Fatalf("%+v", rows[6])
	}
	twin := tplEdited(t, source, map[string][][2]string{"xl/tables/table1.xml": {{`<tableColumn id="3" name="qty"/>`, `<tableColumn id="3" name="Date"/>`}}})
	if _, err := tplTryFill(t, twin, []map[string]any{{"date": 1, "Date": 2, "item": "a"}}, map[string]any{"customer": "x"}, TemplateOptions{Area: TableArea("Sales")}); err != nil {
		t.Fatal(err)
	}
	_, err := tplTryFill(t, twin, []map[string]any{{"DATE": 1}}, map[string]any{"customer": "x"}, TemplateOptions{Area: TableArea("Sales")})
	tplExpectTemplateError(t, err, TemplateUnknownKeys)
	_, err = tplTryFill(t, tplSimpleTemplate(t), []map[string]any{{"DATE": 1}}, nil, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateUnknownKeys)
}

func TestTemplateReviewUnknownKeysListsTheKeys(t *testing.T) {
	_, err := tplTryFill(t, tplSimpleTemplate(t), []map[string]any{{"Date": 1, "Item": "a", "Qty": 1, "other": 2}}, nil, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateUnknownKeys, "date, item, qty")
	var markers strings.Builder
	for index := 0; index < 25; index++ {
		markers.WriteString(tplInline(fmt.Sprintf("%c5", 'A'+index%26), fmt.Sprintf("{{k%d}}", index)))
	}
	source := tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: `<row r="5">` + markers.String() + `</row>`}}, tplWorkbookOptions{})
	object := map[string]any{}
	for index := 0; index < 14; index++ {
		object[fmt.Sprintf("wrong%d", index)] = index
	}
	_, err = tplTryFill(t, source, []map[string]any{object}, nil, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateUnknownKeys, "and 4 more", "k19", "and 5 more")
	if strings.Contains(err.Error(), "k20") {
		t.Fatal(err)
	}
}

func TestTemplateReviewAnObjectWithOneKnownKeyIgnoresTheRestAndAnEmptyObjectIsATemplateRow(t *testing.T) {
	filled := tplFill(t, tplSimpleTemplate(t), []map[string]any{{"qty": 4, "extra": 1}, {}}, nil, TemplateOptions{})
	rows := tplRowsOf(t, filled.data, 0)
	if value, _ := rows[5][2].AsNumber(); value != 4 {
		t.Fatalf("%+v", rows[5])
	}
}

func TestTemplateReviewRemainingRowsAreExactBeforeTheFirstWrite(t *testing.T) {
	template := tplMustOpen(t, tplFullTemplate(tplFullOptions{}).build(t), tplFullOpen)
	writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{Values: map[string]any{"customer": "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if writer.RemainingRows() != 1048576-4-(6-5) || writer.RowCount() != 4 {
		t.Fatalf("%d %d", writer.RemainingRows(), writer.RowCount())
	}
	if err := writer.WriteObjects(tplItems(3)); err != nil {
		t.Fatal(err)
	}
	if writer.RemainingRows() != 1048576-writer.RowCount()-1 {
		t.Fatalf("%d %d", writer.RemainingRows(), writer.RowCount())
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	limited, err := template.NewWriter(io.Discard, TemplateWriterOptions{Values: map[string]any{"customer": "x"}, MaxRows: 100})
	if err != nil {
		t.Fatal(err)
	}
	if limited.RemainingRows() != 100-4-1 {
		t.Fatal(limited.RemainingRows())
	}
	limited.Abort(nil)
}

func TestTemplateReviewMarkersListEveryKeyAndAreACopy(t *testing.T) {
	template := tplMustOpen(t, tplTwoAreaTemplate(t), TemplateOptions{})
	markers := template.Markers()
	var got []string
	for _, marker := range markers {
		got = append(got, fmt.Sprintf("%s!%s=%s", marker.Sheet, marker.Cell, marker.Key))
	}
	if strings.Join(got, ",") != "Data!A5=sales.item,Data!B5=sales.amount,Data!A10=costs.item,Data!B10=costs.amount" {
		t.Fatal(got)
	}
	markers[0].Key = "changed"
	if template.Markers()[0].Key != "sales.item" {
		t.Fatal("markers are shared")
	}
}

func TestTemplateReviewAFailedPlanLeavesAnExistingOutputFileAndAGoodFillReplacesIt(t *testing.T) {
	folder := t.TempDir()
	target := filepath.Join(folder, "out.xlsx")
	if err := os.WriteFile(target, []byte("old report"), 0o644); err != nil {
		t.Fatal(err)
	}
	arrayArea := tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: `<row r="5">` + tplInline("A5", "{{sales.item}}") + `</row><row r="10">` + tplInline("A10", "{{note}}") + `<c r="C10"><f t="array" ref="C10:C11">1</f></c></row>`}}, tplWorkbookOptions{})
	template := tplMustOpen(t, arrayArea, TemplateOptions{})
	_, err := template.CreateFile(target, TemplateWriterOptions{})
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature)
	if content, _ := os.ReadFile(target); string(content) != "old report" {
		t.Fatalf("%q", content)
	}
	good := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	writer, err := good.CreateFile(target, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteObjects(tplItems(2)); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if content, _ := os.ReadFile(target); !bytes.HasPrefix(content, []byte("PK")) {
		t.Fatalf("%q", content[:min(len(content), 10)])
	}
}

func TestTemplateReviewAbortedAndEndedWritersFailWithClosed(t *testing.T) {
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	first, _ := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err := first.WriteObjects(tplItems(1)); err != nil {
		t.Fatal(err)
	}
	first.Abort(errors.New("stop now"))
	tplExpectReadError(t, first.WriteObjects(tplItems(1)), CodeClosed, "stop now")
	second, _ := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err := second.WriteObjects(tplItems(1)); err != nil {
		t.Fatal(err)
	}
	if _, err := second.Close(); err != nil {
		t.Fatal(err)
	}
	tplExpectReadError(t, second.WriteObjects(tplItems(1)), CodeClosed)
	if err := second.Abort(nil); err != nil {
		t.Fatal(err)
	}
	_, err := second.Close()
	tplExpectReadError(t, err, CodeClosed)
}

func TestTemplateReviewChartCachesOfAnAreaSheetGoAndTheRangeGrows(t *testing.T) {
	for _, count := range []int{1, 3} {
		filled := tplFill(t, tplFullTemplate(tplFullOptions{}).build(t), tplItems(count), map[string]any{"customer": "x"}, tplFullOpen)
		chart := filled.files["xl/charts/chart1.xml"]
		if strings.Contains(chart, "numCache") || !strings.Contains(chart, fmt.Sprintf("Data!$C$5:$C$%d", 4+count)) || !strings.Contains(chart, "Data!$C$1:$C$3") {
			t.Fatalf("%d: %s", count, chart)
		}
	}
}

func TestTemplateReviewDefinedNamesAndSingleCellRule(t *testing.T) {
	sheet2 := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData><row r="1"><c r="A1"><f>SUM(Data!C5)</f></c><c r="B1"><f>SUM(Data!C5:C5)</f></c></row></sheetData></worksheet>`
	source := tplEdited(t, tplFullTemplate(tplFullOptions{sheet2: sheet2}).build(t), map[string][][2]string{"xl/workbook.xml": {{`<definedName name="Total">Data!$C$6</definedName>`, `<definedName name="One">Data!$C$5</definedName><definedName name="Many">Data!$C$5:$C$5</definedName>`}}})
	filled := tplFill(t, source, tplItems(3), map[string]any{"customer": "x"}, tplFullOpen)
	if !strings.Contains(filled.files["xl/worksheets/sheet2.xml"], "<f>SUM(Data!C5)</f>") || !strings.Contains(filled.files["xl/worksheets/sheet2.xml"], "<f>SUM(Data!C5:C7)</f>") ||
		!strings.Contains(filled.files["xl/workbook.xml"], `<definedName name="One">Data!$C$5</definedName>`) || !strings.Contains(filled.files["xl/workbook.xml"], `<definedName name="Many">Data!$C$5:$C$7</definedName>`) {
		t.Fatal(filled.files["xl/workbook.xml"])
	}
}

func TestTemplateReviewTheCapitalDottedIWorksInSheetAndTableNames(t *testing.T) {
	renamed := tplEdited(t, tplFullTemplate(tplFullOptions{}).build(t), map[string][][2]string{
		"xl/workbook.xml":          {{`<sheet name="Data"`, "<sheet name=\"\u0130stanbul\""}, {"Data!", "'\u0130stanbul'!"}},
		"xl/worksheets/sheet2.xml": {{"Data!", "'\u0130stanbul'!"}},
		"xl/tables/table1.xml":     {{`name="Sales" displayName="Sales"`, "name=\"\u0130tems\" displayName=\"\u0130tems\""}},
		"xl/charts/chart1.xml":     {{"Data!", "'\u0130stanbul'!"}},
	})
	filled := tplFill(t, renamed, tplItems(3), map[string]any{"customer": "x"}, TemplateOptions{Area: TableArea("\u0130TEMS")})
	if !strings.Contains(filled.files["xl/worksheets/sheet2.xml"], "'\u0130stanbul'!C8*2") || !strings.Contains(filled.files["xl/charts/chart1.xml"], "'\u0130stanbul'!$C$5:$C$7") {
		t.Fatal(filled.files["xl/worksheets/sheet2.xml"])
	}
}

func tplGoroutinesSettle(t testing.TB, before int) {
	t.Helper()
	for attempt := 0; attempt < 200; attempt++ {
		if runtime.NumGoroutine() <= before {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	buffer := make([]byte, 1<<16)
	t.Fatalf("goroutines: %d before, %d after\n%s", before, runtime.NumGoroutine(), buffer[:runtime.Stack(buffer, true)])
}

func TestTemplateWriterStopsEveryRunOnEveryPath(t *testing.T) {
	source := tplFullTemplate(tplFullOptions{}).build(t)
	template := tplMustOpen(t, source, tplFullOpen)
	values := map[string]any{"customer": "x"}
	runtime.GC()
	before := runtime.NumGoroutine()
	for _, async := range []bool{false, true} {
		options := TemplateWriterOptions{Values: values, Async: async}

		failing, err := template.NewWriter(io.Discard, options)
		if err != nil {
			t.Fatal(err)
		}
		if err := failing.WriteObjects(tplItems(2)); err != nil {
			t.Fatal(err)
		}
		if err := failing.WriteRows([]Row{{Cells: []Cell{{}, {}, {}, {}, {}, {}, {}, {}}}}); err == nil {
			t.Fatal("a wide row works")
		}

		aborted, err := template.NewWriter(io.Discard, options)
		if err != nil {
			t.Fatal(err)
		}
		if err := aborted.WriteObjects(tplItems(2)); err != nil {
			t.Fatal(err)
		}
		aborted.Abort(errors.New("stop"))

		finished, err := template.NewWriter(io.Discard, options)
		if err != nil {
			t.Fatal(err)
		}
		if err := finished.WriteObjects(tplItems(2)); err != nil {
			t.Fatal(err)
		}
		if _, err := finished.Close(); err != nil {
			t.Fatal(err)
		}

		broken, err := template.NewWriter(tplFailingOutput{}, options)
		if err != nil {
			t.Fatal(err)
		}
		if err := broken.WriteObjects(tplItems(2)); err == nil {
			if _, err := broken.Close(); err == nil {
				t.Fatal("a failing output works")
			}
		}

		pipeReader, pipeWriter := io.Pipe()
		piped, err := template.NewWriter(pipeWriter, options)
		if err != nil {
			t.Fatal(err)
		}
		pipeDone := make(chan struct{})
		go func() {
			defer close(pipeDone)
			io.Copy(io.Discard, pipeReader)
		}()
		if err := piped.WriteObjects(tplItems(2)); err != nil {
			t.Fatal(err)
		}
		piped.Abort(errors.New("stop"))
		<-pipeDone

		early, err := template.NewWriter(io.Discard, options)
		if err != nil {
			t.Fatal(err)
		}
		early.Abort(errors.New("stop"))

		other := tplMustOpen(t, source, tplFullOpen)
		stopped, err := other.NewWriter(io.Discard, options)
		if err != nil {
			t.Fatal(err)
		}
		if err := stopped.WriteObjects(tplItems(2)); err != nil {
			t.Fatal(err)
		}
		other.Close()
		tplExpectReadError(t, stopped.WriteObjects(tplItems(1)), CodeClosed)
	}
	template.Close()
	tplGoroutinesSettle(t, before)
}
