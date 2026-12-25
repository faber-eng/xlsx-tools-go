package xlsx

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"html"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const npmEscapedTextSHA256 = "323f200dbce35a58f9fffda73f0a5824aafd9af05a7e2162e14fb7205682e427"

var escapedForms = []string{
	"_x0041_", "_x005F_x0041_", "_x00e9_", "_x00E9_", "_x000d_", "_X0041_", "_x0041_x0042_", "_x005F_", "__x0041_", "_xD83D__xDE00_",
	"_x041_", "_x00041_", "_x005F_x005F_x0041_", "_xD800_", "_x0000_", "_xFFFF_", "_x005F_x0041_x0042_", "_x00G1_", "_x005f_x0041_",
	"_x0041__x0042_", "a_x0041_b", "file_x0020_name", "x_x0041_&<\"y\">", "_x00_x0041_41_", "_x00\x0141_", "_x00\xed\xa0\x8041_", "_x00\ufffe41_", "_x", "plain",
}

func cleanedForms() []string {
	cleaned := make([]string, len(escapedForms))
	replacer := strings.NewReplacer("\x01", "", "\xed\xa0\x80", "", "\ufffe", "")
	for index, form := range escapedForms {
		cleaned[index] = replacer.Replace(form)
	}
	return cleaned
}

func writtenBy(t testing.TB, options Options, run func(writer *Writer) error) []byte {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	if err != nil {
		t.Fatal(err)
	}
	if err := run(writer); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func typedTextRows(texts []string) []Row {
	rows := make([]Row, len(texts))
	for index, text := range texts {
		rows[index] = Row{Cells: []Cell{{Value: Text(text), Type: TypeText}}}
	}
	return rows
}

func columnTexts(t testing.TB, data []byte, sheet, column, skip int) []string {
	t.Helper()
	rows := tplRowsOf(t, data, sheet)
	var texts []string
	for number := skip + 1; number <= len(rows); number++ {
		text := ""
		if column < len(rows[number]) {
			text, _ = flatResult(rows[number][column]).AsText()
		}
		texts = append(texts, text)
	}
	return texts
}

func expectTexts(t testing.TB, label string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		for index := range want {
			if index >= len(got) || got[index] != want[index] {
				t.Errorf("%s: %d texts, want %d; first difference at %d, want %q", label, len(got), len(want), index, want[index])
				return
			}
		}
		t.Errorf("%s: %d texts, want %d", label, len(got), len(want))
	}
}

func TestExcelTextEscapeIsBeforeEachFormOnly(t *testing.T) {
	for _, pair := range [][2]string{
		{"a_x0041_b", "a_x005F_x0041_b"},
		{"_x0041_x0042_", "_x005F_x0041_x005F_x0042_"},
		{"_x005F_", "_x005F_x005F_"},
		{"_x00e9_ _x00E9_", "_x005F_x00e9_ _x005F_x00E9_"},
		{"_x00\x0141_&", "_x005F_x0041_&amp;"},
		{"_X0041_", "_X0041_"}, {"_x041_", "_x041_"}, {"_x00041_", "_x00041_"}, {"_x00G1_", "_x00G1_"},
		{"_x0041", "_x0041"}, {"x0041_", "x0041_"}, {"_x", "_x"}, {"a_b", "a_b"}, {"", ""},
	} {
		if got := escapeExcelText(pair[0]); got != pair[1] {
			t.Errorf("escapeExcelText(%q) = %q, want %q", pair[0], got, pair[1])
		}
		if got := string(appendExcelText([]byte("_x0041_"), pair[0])); got != "_x0041_"+pair[1] {
			t.Errorf("append after a prefix: %q gives %q", pair[0], got)
		}
	}
	cleaned := cleanedForms()
	for index, form := range escapedForms {
		if got := decodeEscapes(html.UnescapeString(escapeExcelText(form))); got != cleaned[index] {
			t.Errorf("%q comes back as %q", form, got)
		}
	}
	if got := decodeEscapes(escapeForms("_x0041_x0042_")); got != "_x0041_x0042_" {
		t.Errorf("escapeForms comes back as %q", got)
	}
}

func TestEachWritePathKeepsTheText(t *testing.T) {
	cleaned := cleanedForms()
	for _, async := range []bool{false, true} {
		var header []Cell
		var objects []map[string]any
		var values [][]Value
		var markup strings.Builder
		var fromHTML []string
		for index, form := range escapedForms {
			header = append(header, Cell{Value: Text(form)})
			objects = append(objects, map[string]any{"_x0041_": form})
			values = append(values, []Value{Text(form)})
			if form == cleaned[index] {
				fromHTML = append(fromHTML, form)
				markup.WriteString(`<tr><td data-type="text">` + html.EscapeString(form) + `</td></tr>`)
			}
		}
		file := writtenBy(t, Options{Async: async}, func(writer *Writer) error {
			return errors.Join(
				writer.WriteRows([]Row{{Cells: header, Header: true}}),
				writer.WriteRows(typedTextRows(escapedForms)),
				writer.AddSheet("objects"),
				writer.WriteObjects(objects),
				writer.AddSheet("html"),
				writer.WriteHTML(strings.NewReader("<table>"+markup.String()+"</table>")),
				writer.AddSheet("values"),
				writer.WriteValues(values),
			)
		})
		var first []string
		for _, value := range tplRowsOf(t, file, 0)[1] {
			text, _ := value.AsText()
			first = append(first, text)
		}
		expectTexts(t, "header", first, cleaned)
		expectTexts(t, "rows", columnTexts(t, file, 0, 0, 1), cleaned)
		expectTexts(t, "objects", columnTexts(t, file, 1, 0, 0), append([]string{"_x0041_"}, cleaned...))
		expectTexts(t, "html", columnTexts(t, file, 2, 0, 0), fromHTML)
		expectTexts(t, "values", columnTexts(t, file, 3, 0, 0), cleaned)
	}
}

func TestTheCSVConversionKeepsTheText(t *testing.T) {
	var forms, lines []string
	for _, form := range cleanedForms() {
		if !strings.ContainsAny(form, "\",") {
			forms = append(forms, form)
			lines = append(lines, form+",,,,"+form)
		}
	}
	var output bytes.Buffer
	if _, err := CSVToXlsx(strings.NewReader(strings.Join(lines, "\n")), &output, CSVToXlsxOptions{Delimiter: ",", NoHeader: true}); err != nil {
		t.Fatal(err)
	}
	expectTexts(t, "first column", columnTexts(t, output.Bytes(), 0, 0, 0), forms)
	expectTexts(t, "far column", columnTexts(t, output.Bytes(), 0, 4, 0), forms)
}

func quotedLiteral(text string) string {
	return `"` + strings.ReplaceAll(text, `"`, `""`) + `"`
}

func TestAFormulaKeepsItsQuotedTextsAndItsTextResult(t *testing.T) {
	var objects []map[string]any
	for index, form := range escapedForms {
		objects = append(objects, map[string]any{
			"a": Formula("T(" + quotedLiteral(form) + ")").WithResult(Text(form)),
			"b": Link("https://example.com/" + strconv.Itoa(index) + "_x0020_").WithText(Text(form)),
		})
	}
	file := writtenBy(t, Options{}, func(writer *Writer) error { return writer.WriteObjects(objects) })
	rows := tplRowsOf(t, file, 0)
	cleaned := cleanedForms()
	for index := range escapedForms {
		first, _ := rows[index+2][0].AsFormula()
		second, _ := rows[index+2][1].AsFormula()
		if first.Formula != "T("+quotedLiteral(cleaned[index])+")" {
			t.Errorf("formula %q", first.Formula)
		}
		if result, _ := first.Result.AsText(); result != cleaned[index] {
			t.Errorf("result %q, want %q", result, cleaned[index])
		}
		if want := `HYPERLINK("https://example.com/` + strconv.Itoa(index) + `_x0020_",` + quotedLiteral(cleaned[index]) + ")"; second.Formula != want {
			t.Errorf("link %q, want %q", second.Formula, want)
		}
	}
	mustMatch(t, tplFileTexts(t, file)["xl/worksheets/sheet1.xml"], `<f>T\(&quot;_x005F_x0041_&quot;\)</f><v>_x005F_x0041_</v>`)
}

func TestNamesListsFormatsAndChartsKeepTheirText(t *testing.T) {
	file := writtenBy(t, Options{SheetName: "a_x0041_b", AutoFilter: true}, func(writer *Writer) error {
		return errors.Join(
			writer.WriteRows([]Row{
				{Header: true, Cells: []Cell{{Value: Text("x"), List: []string{"_x0041_", "b"}}, {Value: Text("y"), ListFormula: `'a_x0041_b'!$A$1:$A$2`}}},
				{Cells: []Cell{{Value: Number(1), Style: Style{NumberFormat: `"_x0041_"0`}}, {Value: Number(2)}}},
			}),
			writer.AddImage(ImageBytes(colorPNG(2, 2, 200, 0, 0)), "D1", WithImageAlt("_x0041_")),
			writer.AddChart("F1", Chart{Type: ChartColumn, Title: "_x0041_", XAxisTitle: "_x0042_", NumberFormat: `"_x0043_"0`,
				Series: []ChartSeries{{Values: "B", Name: "_x0044_"}, {Values: "B"}}}),
		)
	})
	files := tplFileTexts(t, file)
	for part, patterns := range map[string][]string{
		"xl/worksheets/sheet1.xml": {`<formula1>&quot;_x005F_x0041_,b&quot;</formula1>`, `<formula1>'a_x005F_x0041_b'!\$A\$1:\$A\$2</formula1>`},
		"xl/workbook.xml":          {`<sheet name="a_x005F_x0041_b"`, `>'a_x005F_x0041_b'!\$A\$1:\$B\$2<`},
		"xl/styles.xml":            {`formatCode="&quot;_x005F_x0041_&quot;0"`},
		"xl/charts/chart1.xml":     {`<a:t>_x0041_</a:t>`, `<a:t>_x0042_</a:t>`, `formatCode="&quot;_x005F_x0043_&quot;0"`, `<c:v>_x005F_x0044_</c:v>`, `<c:f>'a_x0041_b'!\$B\$1:\$B\$2</c:f>`},
		"xl/drawings/drawing1.xml": {`descr="_x0041_"`},
	} {
		for _, pattern := range patterns {
			mustMatch(t, files[part], pattern)
		}
	}
	workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	if name := workbook.Sheets()[0].Name; name != "a_x0041_b" {
		t.Errorf("sheet name %q", name)
	}
	count := 0
	for _, err := range workbook.Rows(ReadOptions{Sheet: SheetByName("a_x0041_b")}) {
		if err != nil {
			t.Fatal(err)
		}
		count++
	}
	if count != 2 {
		t.Errorf("%d rows", count)
	}
}

func escapedHandPackage(t testing.TB, sheetName, sheet, shared string) []byte {
	t.Helper()
	relationships := `<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/styles" Target="styles.xml"/>`
	overrides := map[string]string{"xl/worksheets/sheet1.xml": tplWorksheet, "xl/styles.xml": tplCT + ".spreadsheetml.styles+xml"}
	parts := map[string]string{
		"xl/workbook.xml":          `<?xml version="1.0"?><workbook xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheets><sheet name="` + sheetName + `" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/styles.xml":            tplStyles,
		"xl/worksheets/sheet1.xml": sheet,
	}
	if shared != "" {
		relationships += `<Relationship Id="rId3" Type="` + tplRelNS + `/sharedStrings" Target="sharedStrings.xml"/>`
		parts["xl/sharedStrings.xml"] = `<?xml version="1.0"?><sst xmlns="` + tplMainNS + `">` + shared + `</sst>`
		overrides["xl/sharedStrings.xml"] = tplCT + ".spreadsheetml.sharedStrings+xml"
	}
	parts["xl/_rels/workbook.xml.rels"] = tplRels(relationships)
	return tplPackage{parts: parts, overrides: overrides}.build(t)
}

func TestTheReaderDecodesEachRunAloneAndSheetNames(t *testing.T) {
	const runs = `<r><t>_x00</t></r><r><t>41_</t></r><r><t>_x0042_</t></r><rPh sb="0" eb="1"><t>_x0043_</t></rPh>`
	source := escapedHandPackage(t, "s_x005F_x0041_", `<?xml version="1.0"?><worksheet xmlns="`+tplMainNS+`"><sheetData><row r="1">`+
		`<c r="A1" t="s"><v>0</v></c><c r="B1" t="inlineStr"><is>`+runs+`</is></c><c r="C1" t="s"><v>1</v></c><c r="D1" t="str"><v>_x00e9_</v></c>`+
		`<c r="E1" t="inlineStr"><is><t>_x005F_x0041_</t></is></c></row></sheetData></worksheet>`, `<si>`+runs+`</si><si><t>_x005F_x0041_</t></si>`)
	workbook, err := OpenWorkbookReader(bytes.NewReader(source), int64(len(source)))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	if name := workbook.Sheets()[0].Name; name != "s_x0041_" {
		t.Errorf("sheet name %q", name)
	}
	var texts []string
	for row, err := range workbook.Rows(ReadOptions{Sheet: SheetByName("s_x0041_")}) {
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range row.Values {
			text, _ := value.AsText()
			texts = append(texts, text)
		}
	}
	expectTexts(t, "runs", texts, []string{"_x0041_B", "_x0041_B", "_x0041_", "\u00e9", "_x0041_"})
}

func escapedTemplateSheet(prefix string) string {
	p := ""
	namespace := `xmlns="` + tplMainNS + `"`
	if prefix != "" {
		p = prefix + ":"
		namespace = `xmlns:` + prefix + `="` + tplMainNS + `"`
	}
	cell := func(reference, kind, body string) string {
		return "<" + p + `c r="` + reference + `"` + kind + ">" + body + "</" + p + "c>"
	}
	element := func(name, body string) string { return "<" + p + name + ">" + body + "</" + p + name + ">" }
	inline := func(reference, text string) string {
		return cell(reference, ` t="inlineStr"`, element("is", element("t", text)))
	}
	return `<?xml version="1.0"?><` + p + `worksheet ` + namespace + `>` + element("sheetData",
		"<"+p+`row r="1">`+inline("A1", "a_x005F_x0041_b")+inline("B1", "{{one}}")+inline("C1", "_x00{{one}}_")+
			cell("D1", "", element("f", `"_x005F_x0041_"`))+"</"+p+"row>"+
			"<"+p+`row r="2">`+inline("A2", "{{key_x005F_x0041_}}")+inline("B2", "c_x005F_x0041_d")+
			cell("C2", ` t="inlineStr"`, element("is", element("r", element("t", "_x00"))+element("r", element("t", "41_"))))+
			cell("D2", ` t="str"`, element("v", "_x005F_x0042_"))+cell("E2", "", element("f", `"_x005F_x0041_"&amp;A2`))+"</"+p+"row>") +
		"</" + p + "worksheet>"
}

func filledTemplate(t testing.TB, source []byte, options TemplateOptions, values map[string]any, objects []map[string]any) []byte {
	t.Helper()
	template := tplMustOpen(t, source, options)
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{Values: values})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteObjects(objects); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	assertPackageStrict(t, output.Bytes())
	return output.Bytes()
}

func TestAFillKeepsTheTemplateTextsAndEscapesTheValues(t *testing.T) {
	for _, prefix := range []string{"", "x"} {
		source := escapedHandPackage(t, "s_x005F_x0041_", escapedTemplateSheet(prefix), "")
		file := filledTemplate(t, source, TemplateOptions{Sheet: "s_x0041_"}, map[string]any{"one": "_x0041_"},
			[]map[string]any{{"key_x0041_": "_x0042_"}, {"key_x0041_": Formula(`"_x0043_"`).WithResult(Text("_x0043_"))}})
		sheet := tplFileTexts(t, file)["xl/worksheets/sheet1.xml"]
		for _, part := range []string{"a_x005F_x0041_b", "_x00{{one}}_", "&quot;_x005F_x0041_&quot;</"} {
			if !strings.Contains(sheet, part) {
				t.Errorf("prefix %q: the sheet has no %q: %s", prefix, part, sheet)
			}
		}
		if strings.Contains(sheet, "x005F_x005F") {
			t.Errorf("prefix %q: the text of the template is escaped two times", prefix)
		}
		rows := tplRowsOf(t, file, 0)
		shown := func(row, column int) string {
			text, _ := flatResult(rows[row][column]).AsText()
			return text
		}
		formulaOf := func(row, column int) string {
			formula, _ := rows[row][column].AsFormula()
			return formula.Formula
		}
		expectTexts(t, "row 1", []string{shown(1, 0), shown(1, 1), shown(1, 2), formulaOf(1, 3)}, []string{"a_x0041_b", "_x0041_", "_x00{{one}}_", `"_x0041_"`})
		expectTexts(t, "row 2", []string{shown(2, 0), shown(2, 1), shown(2, 2), shown(2, 3), formulaOf(2, 4)}, []string{"_x0042_", "c_x0041_d", "_x0041_", "_x0042_", `"_x0041_"&A2`})
		expectTexts(t, "row 3", []string{shown(3, 0), shown(3, 1), shown(3, 2), shown(3, 3), formulaOf(3, 4)}, []string{"_x0043_", "c_x0041_d", "_x0041_", "_x0042_", `"_x0041_"&A3`})
	}
}

func TestASharedStringMarkerIsReadAsExcelShowsIt(t *testing.T) {
	long := strings.Repeat("_x0041_", 120)
	source := escapedHandPackage(t, "Data", `<?xml version="1.0"?><worksheet xmlns="`+tplMainNS+`"><sheetData><row r="1">`+
		`<c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="str"><v>{{s_x005F_x0041_}}</v></c></row></sheetData></worksheet>`,
		`<si><r><t>{{k_x005F_</t></r><r><t>x0041_}}</t></r></si><si><t>{{`+strings.ReplaceAll(long, "_x0041_", "_x0061_")+`}}</t></si>`)
	template := tplMustOpen(t, source, TemplateOptions{Area: CellArea("Data", "A1")})
	var keys []string
	for _, marker := range template.Markers() {
		keys = append(keys, marker.Key)
	}
	expectTexts(t, "keys", keys, []string{"k_x0041_", strings.Repeat("a", 120), "s_x0041_"})
}

func TestATemplateCellWithManyRunsOpensInLinearTime(t *testing.T) {
	const runs = 200000
	sheet := `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is>` +
		strings.Repeat("<r><t>a</t></r>", runs) + `</is></c></row><row r="2"><c r="A2" t="inlineStr"><is><r><t>{{</t></r><r><t>n}}</t></r></is></c></row></sheetData></worksheet>`
	source := escapedHandPackage(t, "Data", sheet, "")
	start := processCPUTime()
	template, err := OpenTemplateReader(bytes.NewReader(source), int64(len(source)), TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer template.Close()
	if elapsed := processCPUTime() - start; elapsed > 5*time.Second {
		t.Errorf("the open took %s", elapsed)
	}
	if markers := template.Markers(); len(markers) != 1 || markers[0].Key != "n" {
		t.Errorf("markers %v", markers)
	}
}

func TestATemplateGivesAndTakesTheNamesThatExcelShows(t *testing.T) {
	source := writtenBy(t, Options{SheetName: "S_x0041_"}, func(writer *Writer) error {
		return writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("{{k_x0041_}}")}, {Value: Text("_x0041_")}}}})
	})
	template := tplMustOpen(t, source, TemplateOptions{Area: CellArea("S_x0041_", "A1")})
	markers := template.Markers()
	if len(markers) != 1 || markers[0].Key != "k_x0041_" || markers[0].Sheet != "S_x0041_" {
		t.Errorf("markers %+v", markers)
	}
	_, err := tplOpen(t, source, TemplateOptions{Sheet: "SA"})
	if err == nil || !strings.Contains(err.Error(), "S_x0041_") || strings.Contains(err.Error(), "x005F") {
		t.Errorf("error %v", err)
	}
}

func TestATableMatchesByTheShownNamesAndItsChartMoves(t *testing.T) {
	source := writtenBy(t, Options{SheetName: "S_x0041_"}, func(writer *Writer) error {
		return errors.Join(
			writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("h_x0041_")}, {Value: Text("n")}}}, {Cells: []Cell{{Value: Text(" ")}, {Value: Number(1)}}}}),
			writer.AddChart("D1", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B2"}}}),
		)
	})
	files := tplFileTexts(t, source)
	sheetRels := "xl/worksheets/_rels/sheet1.xml.rels"
	files[sheetRels] = strings.Replace(files[sheetRels], "</Relationships>", `<Relationship Id="rId9" Type="`+tplRelNS+`/table" Target="../tables/table1.xml"/></Relationships>`, 1)
	files["xl/tables/table1.xml"] = `<?xml version="1.0"?><table xmlns="` + tplMainNS + `" id="1" name="T_x005F_x0041_" displayName="T_x005F_x0041_" ref="A1:B2"><tableColumns count="2"><tableColumn id="1" name="h_x005F_x0041_"/><tableColumn id="2" name="n"/></tableColumns></table>`
	overrides := map[string]string{"xl/tables/table1.xml": tplCT + ".spreadsheetml.table+xml"}
	for _, match := range strings.Split(files["[Content_Types].xml"], `<Override PartName="/`)[1:] {
		fields := strings.Split(match, `"`)
		if fields[0] != "xl/workbook.xml" {
			overrides[fields[0]] = fields[2]
		}
	}
	delete(files, "[Content_Types].xml")
	delete(files, "_rels/.rels")
	rebuilt := tplPackage{parts: files, overrides: overrides}.build(t)
	file := filledTemplate(t, rebuilt, TemplateOptions{Area: TableArea("T_x0041_")}, nil,
		[]map[string]any{{"h_x0041_": "a", "n": 2}, {"h_x0041_": "b", "n": 3}})
	expectTexts(t, "column", columnTexts(t, file, 0, 0, 1), []string{"a", "b"})
	mustMatch(t, tplFileTexts(t, file)["xl/charts/chart1.xml"], `<c:f>'S_x0041_'!\$B\$2:\$B\$3</c:f>`)
}

func TestTheCutCountsTheTextOfTheCallerNotTheEscape(t *testing.T) {
	var texts, want []string
	for _, length := range []int{32766, 32767, 32768} {
		for _, tail := range []string{"_x0041_", "_x0041_x", "_x0041_xy"} {
			texts = append(texts, strings.Repeat("a", length-len(tail))+tail)
		}
		texts = append(texts, strings.Repeat("_x0041_", length/7+1)[:length])
	}
	for _, text := range texts {
		want = append(want, text[:min(len(text), 32767)])
	}
	var rows []Row
	for _, text := range texts {
		rows = append(rows, Row{Cells: []Cell{{Value: Text(text)}, {Formula: "1", Value: Text(text)}}})
	}
	file := writtenBy(t, Options{}, func(writer *Writer) error { return writer.WriteRows(rows) })
	expectTexts(t, "cells", columnTexts(t, file, 0, 0, 0), want)
	expectTexts(t, "results", columnTexts(t, file, 0, 1, 0), want)
}

func TestATextOfFormsGrowsByAFixedFactor(t *testing.T) {
	text := strings.Repeat("_x0041_", 4681)
	if got := len(escapeExcelText(text)); got != 4681*13 {
		t.Errorf("length %d", got)
	}
	chain := strings.Repeat("_x0041", 5000) + "_"
	if got := len(escapeExcelText(chain)); got != len(chain)+5000*6 {
		t.Errorf("chain length %d", got)
	}
	long := strings.Repeat("_x0041", 1<<20) + "_"
	if got := len(escapeExcelText(long)); got != len(long)+(1<<20)*6 {
		t.Errorf("long length %d", got)
	}
}

func TestExcelTextWithoutAFormDoesNotAllocate(t *testing.T) {
	buffer := make([]byte, 0, 4096)
	for _, text := range []string{"Jakarta Selatan", "customer_order_total", "a & b < c", "_x_x00_", "東京_支店"} {
		if allocations := testing.AllocsPerRun(200, func() { buffer = appendExcelText(buffer[:0], text) }); allocations != 0 {
			t.Errorf("%q: %v allocations", text, allocations)
		}
	}
	if allocations := testing.AllocsPerRun(200, func() { buffer = appendExcelText(buffer[:0], "file_x0020_name") }); allocations != 0 {
		t.Errorf("a form in a warm buffer: %v allocations", allocations)
	}
}

func randomEscapeTexts() []string {
	pieces := []string{"_", "x", "X", "0041", "_x005F_", "_x0041_", "f", "&", "<", "\x01", "\U0001F600"}
	state := uint32(20261225)
	next := func(limit int) int {
		state = state*1664525 + 1013904223
		return int(state>>16) % limit
	}
	texts := make([]string, 20000)
	for index := range texts {
		var text strings.Builder
		count := 1 + next(30)
		for piece := 0; piece < count; piece++ {
			text.WriteString(pieces[next(len(pieces))])
		}
		texts[index] = text.String()
	}
	return texts
}

func TestRandomTextsComeBackAndEscapeAsInNpm(t *testing.T) {
	texts := randomEscapeTexts()
	hash := sha256.New()
	want := make([]string, len(texts))
	forms := 0
	for index, text := range texts {
		escaped := escapeExcelText(text)
		if strings.Contains(escaped, "_x005F_") {
			forms++
		}
		hash.Write([]byte(escaped))
		hash.Write([]byte{'\n'})
		want[index] = strings.ReplaceAll(text, "\x01", "")
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != npmEscapedTextSHA256 {
		t.Errorf("SHA-256 %s differs from npm", got)
	}
	if forms < 5000 {
		t.Errorf("only %d texts have a form", forms)
	}
	file := writtenBy(t, Options{}, func(writer *Writer) error { return writer.WriteRows(typedTextRows(texts)) })
	expectTexts(t, "random", columnTexts(t, file, 0, 0, 0), want)
}

func TestAFillMovesReferencesToASheetNameWithAForm(t *testing.T) {
	source := writtenBy(t, Options{SheetName: "S_x0041_"}, func(writer *Writer) error {
		return errors.Join(
			writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("h")}}}, {Cells: []Cell{{Value: Text("{{n}}")}}}}),
			writer.AddSheet("totals"),
			writer.WriteRows([]Row{{Cells: []Cell{{Formula: `SUM('S_x0041_'!A2:A2)`}}}}),
			writer.AddChart("C1", Chart{Type: ChartColumn, DataSheet: "S_x0041_", Series: []ChartSeries{{Values: "A2"}}}),
		)
	})
	file := filledTemplate(t, source, TemplateOptions{}, nil, []map[string]any{{"n": 1}, {"n": 2}, {"n": 3}})
	formula, _ := tplRowsOf(t, file, 1)[1][0].AsFormula()
	if formula.Formula != `SUM('S_x0041_'!A2:A4)` {
		t.Errorf("formula %q", formula.Formula)
	}
	files := tplFileTexts(t, file)
	mustMatch(t, files["xl/worksheets/sheet2.xml"], `'S_x005F_x0041_'!A2:A4`)
	mustMatch(t, files["xl/charts/chart1.xml"], `<c:f>'S_x0041_'!\$A\$2:\$A\$4</c:f>`)
}
