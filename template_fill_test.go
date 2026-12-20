package xlsx

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type tplFilled struct {
	data   []byte
	files  map[string]string
	result TemplateResult
}

func tplFileTexts(t testing.TB, data []byte) map[string]string {
	t.Helper()
	files := map[string]string{}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range reader.File {
		handle, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(handle)
		handle.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[file.Name] = string(content)
	}
	return files
}

func tplTryFill(t testing.TB, source []byte, rows []map[string]any, values map[string]any, open TemplateOptions, options ...func(*TemplateWriterOptions)) (tplFilled, error) {
	t.Helper()
	template, err := tplOpen(t, source, open)
	if err != nil {
		return tplFilled{}, err
	}
	defer template.Close()
	var output bytes.Buffer
	writerOptions := TemplateWriterOptions{Values: values}
	for _, apply := range options {
		apply(&writerOptions)
	}
	writer, err := template.NewWriter(&output, writerOptions)
	if err != nil {
		return tplFilled{}, err
	}
	if err := writer.WriteObjects(rows); err != nil {
		return tplFilled{}, err
	}
	result, err := writer.Close()
	if err != nil {
		return tplFilled{}, err
	}
	return tplFilled{data: output.Bytes(), files: tplFileTexts(t, output.Bytes()), result: result}, nil
}

func tplFill(t testing.TB, source []byte, rows []map[string]any, values map[string]any, open TemplateOptions) tplFilled {
	t.Helper()
	filled, err := tplTryFill(t, source, rows, values, open)
	if err != nil {
		t.Fatalf("fill failed: %v", err)
	}
	return filled
}

func tplRowsOf(t testing.TB, data []byte, sheet int) map[int][]Value {
	t.Helper()
	workbook, err := OpenWorkbookReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	rows := map[int][]Value{}
	for row, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(sheet), Formulas: true, Location: time.UTC}) {
		if err != nil {
			t.Fatal(err)
		}
		rows[row.Number] = slices.Clone(row.Values)
	}
	return rows
}

func tplFormula(t testing.TB, value Value) string {
	t.Helper()
	formula, ok := value.AsFormula()
	if !ok {
		t.Fatalf("not a formula: %+v", value)
	}
	return formula.Formula
}

func tplEdited(t testing.TB, source []byte, edits map[string][][2]string) []byte {
	t.Helper()
	files := tplFileTexts(t, source)
	for part, pairs := range edits {
		text, found := files[part]
		if !found {
			t.Fatalf("no part %s", part)
		}
		for _, pair := range pairs {
			if !strings.Contains(text, pair[0]) {
				t.Fatalf("%s has no %s", part, pair[0])
			}
			text = strings.ReplaceAll(text, pair[0], pair[1])
		}
		files[part] = text
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, name := range names {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		entry.Write([]byte(files[name]))
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func tplSimpleTemplate(t testing.TB) []byte {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{SheetName: "Data", AutoWidth: AutoWidthOff})
	if err != nil {
		t.Fatal(err)
	}
	rows := []Row{
		{Cells: []Cell{{Value: Text("Report")}}},
		{Cells: []Cell{{Value: Text(" ")}}},
		{Cells: []Cell{{Value: Text(" ")}}},
		{Cells: []Cell{{Value: Text("Date")}, {Value: Text("Item")}, {Value: Text("Qty")}, {Value: Text("Double")}}},
		{Cells: []Cell{{Value: Text("{{date}}"), Type: TypeText}, {Value: Text("{{item}}")}, {Value: Text("{{qty}}")}, {Formula: "C5*2"}}},
		{Cells: []Cell{{Value: Text("Total")}, {}, {Formula: "SUM(C5:C5)"}, {Value: Formula("SUM(D5:D5)").Value()}}},
	}
	if err := writer.WriteRows(rows); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func tplItems(count int) []map[string]any {
	rows := make([]map[string]any, 0, count)
	for index := 1; index <= count; index++ {
		rows = append(rows, map[string]any{"date": index, "item": fmt.Sprintf("item%d", index), "qty": index})
	}
	return rows
}

func tplUnwrapTemplateError(t testing.TB, err error, code TemplateErrorCode, parts ...string) {
	t.Helper()
	tplExpectTemplateError(t, err, code, parts...)
}

func TestTemplateFillDefaultAreaGrowsAndTheRowsBelowMove(t *testing.T) {
	filled := tplFill(t, tplSimpleTemplate(t), []map[string]any{{"date": 1, "item": "a", "qty": 1}, {"date": 2, "item": "b", "qty": 2}, {"date": 3, "item": "c", "qty": 3}}, nil, TemplateOptions{})
	want := TemplateResult{Rows: 3, Sheet: "Data", FirstRow: 5, LastRow: 7, MovedRows: 1, Areas: []TemplateAreaResult{{Name: "default", Sheet: "Data", Rows: 3, FirstRow: 5, LastRow: 7}}}
	if fmt.Sprint(filled.result) != fmt.Sprint(want) {
		t.Fatalf("result %+v, want %+v", filled.result, want)
	}
	rows := tplRowsOf(t, filled.data, 0)
	if len(rows) != 8 {
		t.Fatalf("%d rows", len(rows))
	}
	if text, _ := rows[7][1].AsText(); text != "c" {
		t.Fatalf("row 7: %+v", rows[7])
	}
	if got := tplFormula(t, rows[7][3]); got != "C7*2" {
		t.Fatal(got)
	}
	if got := tplFormula(t, rows[8][2]); got != "SUM(C5:C7)" {
		t.Fatal(got)
	}
	if got := tplFormula(t, rows[8][3]); got != "SUM(D5:D7)" {
		t.Fatal(got)
	}
}

func TestTemplateFillAreaInfoListsTheKeys(t *testing.T) {
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	areas := template.Areas()
	if len(areas) != 1 || areas[0].Row != 5 || areas[0].Name != "default" || strings.Join(areas[0].Keys, ",") != "date,item,qty" {
		t.Fatalf("%+v", areas)
	}
}

func TestTemplateFillZeroRowsLeaveOneEmptyTemplateRow(t *testing.T) {
	filled := tplFill(t, tplSimpleTemplate(t), nil, nil, TemplateOptions{})
	rows := tplRowsOf(t, filled.data, 0)
	if len(rows) != 6 {
		t.Fatalf("%d rows", len(rows))
	}
	if got := tplFormula(t, rows[6][2]); got != "SUM(C5:C5)" {
		t.Fatal(got)
	}
}

func TestTemplateFillFullTemplateMovesEveryReferenceKind(t *testing.T) {
	source := tplFullTemplate(tplFullOptions{}).build(t)
	filled := tplFill(t, source, []map[string]any{{"date": 1, "item": "a", "qty": 1}, {"date": 2, "item": "b", "qty": 2}, {"date": 3, "item": "c", "qty": 3}}, map[string]any{"customer": "PT Maju"}, tplFullOpen)
	files := filled.files
	if _, found := files["xl/calcChain.xml"]; found {
		t.Fatal("calcChain stays")
	}
	for _, check := range []struct{ part, text string }{
		{"xl/workbook.xml", `fullCalcOnLoad="1"`},
		{"xl/workbook.xml", `<definedName name="Total">Data!$C$8</definedName>`},
		{"xl/workbook.xml", `Data!$A$1:$C$8`},
		{"xl/workbook.xml", `Data!$A$1:$D$4`},
		{"xl/worksheets/sheet1.xml", `<mergeCell ref="A8:B8"/>`},
		{"xl/worksheets/sheet1.xml", `sqref="A5:C7"`},
		{"xl/worksheets/sheet1.xml", `$C5&gt;$C$8`},
		{"xl/worksheets/sheet1.xml", `<c r="D8"><f>$C$8+C8</f></c>`},
		{"xl/worksheets/sheet1.xml", `PT Maju`},
		{"xl/tables/table1.xml", `ref="A4:C7"`},
		{"xl/tables/table1.xml", `<autoFilter ref="A4:C7"/>`},
		{"xl/charts/chart1.xml", `Data!$C$5:$C$7`},
		{"xl/drawings/drawing1.xml", `<xdr:row>9</xdr:row>`},
		{"xl/drawings/drawing1.xml", `<xdr:row>3</xdr:row>`},
		{"xl/worksheets/sheet2.xml", `<f>Data!C8*2</f>`},
		{"xl/worksheets/sheet2.xml", `SUM(Data!C5:C7)`},
		{"xl/worksheets/sheet2.xml", `<f>Data!C3</f>`},
	} {
		if !strings.Contains(files[check.part], check.text) {
			t.Fatalf("%s has no %s:\n%s", check.part, check.text, files[check.part])
		}
	}
	for _, absent := range []struct{ part, text string }{
		{"[Content_Types].xml", "calcChain"}, {"xl/_rels/workbook.xml.rels", "calcChain"}, {"xl/worksheets/sheet1.xml", "<dimension"},
		{"xl/charts/chart1.xml", `<c:pt idx="0"><c:v>1</c:v>`}, {"xl/charts/chart1.xml", "numCache"},
	} {
		if strings.Contains(files[absent.part], absent.text) {
			t.Fatalf("%s has %s", absent.part, absent.text)
		}
	}
	before := map[string]templateEntryInfo{}
	for _, entry := range listTemplateEntries(t, source) {
		before[entry.Name] = entry
	}
	for _, entry := range listTemplateEntries(t, filled.data) {
		if entry.Name == "docProps/app.xml" || entry.Name == "xl/drawings/_rels/drawing1.xml.rels" || entry.Name == "_rels/.rels" {
			if entry.CRC32 != before[entry.Name].CRC32 || entry.CompressedSha256 != before[entry.Name].CompressedSha256 {
				t.Fatalf("%s is not a raw copy", entry.Name)
			}
		}
	}
	if rows := tplRowsOf(t, filled.data, 0); len(rows) != 7 {
		t.Fatalf("%d rows", len(rows))
	}
}

func TestTemplateFillWithOneRowTheTableAndTheDrawingAreCopied(t *testing.T) {
	source := tplFullTemplate(tplFullOptions{}).build(t)
	filled := tplFill(t, source, tplItems(1), map[string]any{"customer": "x"}, tplFullOpen)
	before := map[string]templateEntryInfo{}
	for _, entry := range listTemplateEntries(t, source) {
		before[entry.Name] = entry
	}
	for _, entry := range listTemplateEntries(t, filled.data) {
		if entry.Name == "xl/tables/table1.xml" || entry.Name == "xl/drawings/drawing1.xml" {
			if entry.CompressedSha256 != before[entry.Name].CompressedSha256 {
				t.Fatalf("%s was rewritten", entry.Name)
			}
		}
	}
}

func TestTemplateFillDateValuesGetADerivedStyleWhenTheCellIsNotADate(t *testing.T) {
	template := tplMustOpen(t, tplFullTemplate(tplFullOptions{}).build(t), tplFullOpen)
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{Values: map[string]any{"customer": "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("x")}, {Value: Text("y")}, {Value: Date(time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC))}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	styles := tplFileTexts(t, output.Bytes())["xl/styles.xml"]
	if !strings.Contains(styles, `<cellXfs count="4">`) || !strings.Contains(styles, `<numFmts count="1">`) {
		t.Fatal(styles)
	}
	rows := tplRowsOf(t, output.Bytes(), 0)
	if moment, ok := rows[5][2].AsTime(); !ok || moment.Day() != 5 {
		t.Fatalf("%+v", rows[5])
	}
}

func TestTemplateFillTemplateCellsStayWhenTheRowHasEmptyValues(t *testing.T) {
	template := tplMustOpen(t, tplFullTemplate(tplFullOptions{}).build(t), tplFullOpen)
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{Values: map[string]any{"customer": "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Int(1)}, {}, {Value: Int(5)}, {Value: Text("")}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	sheet := tplFileTexts(t, output.Bytes())["xl/worksheets/sheet1.xml"]
	for _, text := range []string{`<c r="D5" s="2"><f>C5*2</f></c>`, `<c r="E5" s="0"><v>7</v></c>`} {
		if !strings.Contains(sheet, text) {
			t.Fatalf("no %s in %s", text, sheet)
		}
	}
}

func TestTemplateFillTemplateMainContentTypeBecomesSheet(t *testing.T) {
	xltx := tplCT + ".spreadsheetml.template.main+xml"
	filled := tplFill(t, tplFullTemplate(tplFullOptions{mainType: xltx}).build(t), tplItems(1), map[string]any{"customer": "x"}, tplFullOpen)
	types := filled.files["[Content_Types].xml"]
	if !strings.Contains(types, tplCT+".spreadsheetml.sheet.main+xml") || strings.Contains(types, "template.main") {
		t.Fatal(types)
	}
}

func TestTemplateFillTableAreaUsesTheTableColumns(t *testing.T) {
	filled := tplFill(t, tplFullTemplate(tplFullOptions{}).build(t), tplItems(2), map[string]any{"customer": "x"}, TemplateOptions{Area: TableArea("Sales")})
	if rows := tplRowsOf(t, filled.data, 0); len(rows) != 6 {
		t.Fatalf("%d rows", len(rows))
	}
}

func TestTemplateFillBadAreaForPlainMarkersInTwoRows(t *testing.T) {
	rows := `<row r="1">` + tplInline("A1", "{{a}}") + `</row><row r="2">` + tplInline("A2", "{{b}}") + `</row>`
	template := tplMustOpen(t, tplFullTemplate(tplFullOptions{sheet1Rows: rows}).build(t), TemplateOptions{})
	if len(template.Areas()) != 0 {
		t.Fatal("the areas depend on the values")
	}
	_, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	tplExpectTemplateError(t, err, TemplateBadArea, "row 1", "row 2", "{{area.key}}")
}

func TestTemplateFillMissingValueNamesTheGoOption(t *testing.T) {
	template := tplMustOpen(t, tplFullTemplate(tplFullOptions{}).build(t), tplFullOpen)
	_, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	tplExpectTemplateError(t, err, TemplateMissingValue, "customer", "TemplateWriterOptions{Values: map[string]any{\"customer\": ...}}", "NewWriter")
	if strings.Contains(err.Error(), "createWriter") {
		t.Fatal(err)
	}
}

func TestTemplateFillNilValueIsASingleValueThatEmptiesTheCell(t *testing.T) {
	filled := tplFill(t, tplFullTemplate(tplFullOptions{}).build(t), tplItems(1), map[string]any{"customer": nil}, tplFullOpen)
	if !strings.Contains(filled.files["xl/worksheets/sheet1.xml"], `<c r="C2" s="0"/>`) {
		t.Fatal(filled.files["xl/worksheets/sheet1.xml"])
	}
}

func TestTemplateFillNoKeysForWriteObjectsOnAKeylessArea(t *testing.T) {
	rows := `<row r="1">` + tplInline("A1", "a") + `</row>`
	template := tplMustOpen(t, tplFullTemplate(tplFullOptions{sheet1Rows: rows}).build(t), TemplateOptions{Area: CellArea("Data", "A1")})
	writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	err = writer.WriteObjects([]map[string]any{{"a": 1}})
	tplExpectTemplateError(t, err, TemplateNoKeys, "WriteObjects", "TemplateOptions{Area: xlsx.TableArea(\"Sales\")}", "WriteRows")
}

func TestTemplateFillAbortRemovesTheOutputFileAndClosedWritersFail(t *testing.T) {
	folder := t.TempDir()
	target := filepath.Join(folder, "out.xlsx")
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	writer, err := template.CreateFile(target, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteObjects(tplItems(1)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Abort(errors.New("stop")); err != nil {
		t.Fatal(err)
	}
	err = writer.WriteObjects(tplItems(1))
	tplExpectReadError(t, err, CodeClosed, "stop")
	entries, _ := os.ReadDir(folder)
	if len(entries) != 0 {
		t.Fatalf("%d files stay", len(entries))
	}
}

func TestTemplateFillABadRowAbortsTheWriterAndRemovesTheFile(t *testing.T) {
	folder := t.TempDir()
	target := filepath.Join(folder, "out.xlsx")
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	writer, err := template.CreateFile(target, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	err = writer.WriteRows([]Row{{Cells: []Cell{{Value: Int(1)}, {Value: Int(2)}, {Value: Int(3)}, {Value: Int(4)}, {Value: Int(5)}}}})
	if err == nil || !strings.Contains(err.Error(), "the row has 5 cells, but the area has 3 columns (A to C)") {
		t.Fatalf("got %v", err)
	}
	entries, _ := os.ReadDir(folder)
	if len(entries) != 0 {
		t.Fatalf("%d files stay", len(entries))
	}
}

func TestTemplateFillCloseOfTheTemplateStopsOpenWritersWithClosed(t *testing.T) {
	template, err := tplOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteObjects(tplItems(1)); err != nil {
		t.Fatal(err)
	}
	template.Close()
	err = writer.WriteObjects(tplItems(1))
	tplExpectReadError(t, err, CodeClosed, "template is closed")
	_, err = writer.Close()
	tplExpectReadError(t, err, CodeClosed)
	_, err = template.NewWriter(io.Discard, TemplateWriterOptions{})
	tplExpectReadError(t, err, CodeClosed, "template is closed")
}

func TestTemplateFillMaxRowsGivesTheSheetRowLimitError(t *testing.T) {
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{MaxRows: 6})
	if err != nil {
		t.Fatal(err)
	}
	err = writer.WriteObjects(tplItems(3))
	var limit *SheetRowLimitError
	if !errors.As(err, &limit) || !errors.Is(err, ErrSheetRowLimit) || limit.Limit != 6 {
		t.Fatalf("got %v", err)
	}
	if _, err := template.NewWriter(io.Discard, TemplateWriterOptions{MaxRows: -1}); err == nil {
		t.Fatal("a negative MaxRows works")
	}
}

func TestTemplateFillWriteChunkAndWriteHTMLReadHTMLRows(t *testing.T) {
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteChunk("<tr><td>x</td><td>y</td><td>9</td></tr>"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteHTML(strings.NewReader("<table><tr><td>p</td><td>q</td><td>8</td></tr></table>")); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	rows := tplRowsOf(t, output.Bytes(), 0)
	if text, _ := rows[5][1].AsText(); text != "y" {
		t.Fatalf("%+v", rows[5])
	}
	if text, _ := rows[6][1].AsText(); text != "q" {
		t.Fatalf("%+v", rows[6])
	}
}

func TestTemplateFillTableAreaFillsASheetWhoseSheetDataIsEmptyAndRefusesASelfClosingOne(t *testing.T) {
	tableTail := `</sheetData><tableParts count="1"><tablePart r:id="rId2"/></tableParts></worksheet>`
	rels := `<Relationship Id="rId2" Type="` + tplRelNS + `/table" Target="../tables/table1.xml"/>`
	empty := tplFullTemplate(tplFullOptions{sheet1Rows: " ", sheet1Tail: tableTail, sheet1Rels: rels}).build(t)
	empty = tplEdited(t, empty, map[string][][2]string{"xl/worksheets/sheet1.xml": {{"<sheetData> </sheetData>", "<sheetData></sheetData>"}}})
	filled := tplFill(t, empty, tplItems(2), map[string]any{"customer": "x"}, TemplateOptions{Area: TableArea("Sales")})
	if rows := tplRowsOf(t, filled.data, 0); len(rows) != 2 {
		t.Fatalf("%d rows", len(rows))
	}
	selfClosing := tplEdited(t, empty, map[string][][2]string{"xl/worksheets/sheet1.xml": {{"<sheetData></sheetData>", "<sheetData/>"}}})
	_, err := tplTryFill(t, selfClosing, tplItems(2), map[string]any{"customer": "x"}, TemplateOptions{Area: TableArea("Sales")})
	tplExpectTemplateError(t, err, TemplateNoArea)
}

func TestTemplateFillPicturesAndHeaderRowsAreTemplateErrors(t *testing.T) {
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	err = writer.WriteRows([]Row{{Header: true, Cells: []Cell{{Value: Text("x")}}}})
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "no header rows")
	second, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	err = second.WriteRows([]Row{{Cells: []Cell{{Image: Image(ImageBytes([]byte("x")))}}}})
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "Pictures")
	third, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	err = third.WriteObjects([]map[string]any{{"date": Image(ImageBytes([]byte("x")))}})
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "Pictures")
}

func TestTemplateFillStyleLimitIsALimitReadError(t *testing.T) {
	err := errTemplateStyleLimit
	tplExpectReadError(t, err, CodeLimit, "65490")
}

func TestTemplateFillDateLocation(t *testing.T) {
	source := tplFullTemplate(tplFullOptions{}).build(t)
	utcMidnight := time.Date(2024, 3, 5, 0, 0, 0, 0, time.UTC)
	rows := []map[string]any{{"date": utcMidnight, "item": "a", "qty": 1}}
	run := func(location *time.Location) string {
		filled, err := tplTryFill(t, source, rows, map[string]any{"customer": utcMidnight}, tplFullOpen, func(options *TemplateWriterOptions) { options.Location = location })
		if err != nil {
			t.Fatal(err)
		}
		return filled.files["xl/worksheets/sheet1.xml"]
	}
	for _, sheet := range []string{run(time.UTC), run(nil)} {
		if !strings.Contains(sheet, `<v>45356</v>`) || strings.Contains(sheet, "45356.") {
			t.Fatal(sheet)
		}
	}
	jakarta := time.FixedZone("WIB", 7*3600)
	if sheet := run(jakarta); !strings.Contains(sheet, "45356.2916") {
		t.Fatal(sheet)
	}
}

func TestTemplateFillDetectNumbersTurnsNumericTextIntoNumbers(t *testing.T) {
	source := tplFullTemplate(tplFullOptions{}).build(t)
	rows := []map[string]any{{"date": "12", "item": "007", "qty": "5"}}
	plain := tplFill(t, source, rows, map[string]any{"customer": "x"}, tplFullOpen)
	if !strings.Contains(plain.files["xl/worksheets/sheet1.xml"], `t="inlineStr"><is><t xml:space="preserve">5</t>`) {
		t.Fatal(plain.files["xl/worksheets/sheet1.xml"])
	}
	detected, err := tplTryFill(t, source, rows, map[string]any{"customer": "x"}, tplFullOpen, func(options *TemplateWriterOptions) { options.DetectNumbers = true })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detected.files["xl/worksheets/sheet1.xml"], `<c r="C5" s="0"><v>5</v></c>`) {
		t.Fatal(detected.files["xl/worksheets/sheet1.xml"])
	}
}

func TestTemplateFillEmptyTextKeepsTheTemplateCellOnlyWithoutFormulaAndLink(t *testing.T) {
	source := tplFullTemplate(tplFullOptions{}).build(t)
	fill := func(write func(*TemplateWriter) error) string {
		template := tplMustOpen(t, source, tplFullOpen)
		var output bytes.Buffer
		writer, err := template.NewWriter(&output, TemplateWriterOptions{Values: map[string]any{"customer": "x"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := write(writer); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return tplFileTexts(t, output.Bytes())["xl/worksheets/sheet1.xml"]
	}
	keptRows := fill(func(w *TemplateWriter) error {
		return w.WriteRows([]Row{{Cells: []Cell{{Value: Int(1)}, {Value: Text("")}, {Value: Int(2)}, {Value: Text("")}, {Value: Text("")}}}})
	})
	keptObjects := fill(func(w *TemplateWriter) error {
		return w.WriteObjects([]map[string]any{{"date": 1, "item": "", "qty": 2}})
	})
	for name, sheet := range map[string]string{"rows": keptRows, "objects": keptObjects} {
		for _, text := range []string{`<c r="D5" s="2"><f>C5*2</f></c>`} {
			if !strings.Contains(sheet, text) {
				t.Fatalf("%s: no %s in %s", name, text, sheet)
			}
		}
	}
	if !strings.Contains(keptRows, `<c r="E5" s="0"><v>7</v></c>`) {
		t.Fatal(keptRows)
	}
	formula := fill(func(w *TemplateWriter) error {
		return w.WriteRows([]Row{{Cells: []Cell{{}, {}, {}, {Value: Text(""), Formula: "1+1"}}}})
	})
	if !strings.Contains(formula, `<f>1+1</f>`) || strings.Contains(formula, `<f>C5*2</f>`) {
		t.Fatal(formula)
	}
	link := fill(func(w *TemplateWriter) error {
		return w.WriteRows([]Row{{Cells: []Cell{{}, {}, {}, {Value: Text(""), Link: "https://example.com/a"}}}})
	})
	if !strings.Contains(link, "HYPERLINK") || strings.Contains(link, `<f>C5*2</f>`) {
		t.Fatal(link)
	}
}
