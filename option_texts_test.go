package xlsx

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

const (
	optionTextText      = `"/><x a=" & < ' ]]>`
	optionTextSheetName = `a"><x a=" & '<b`
	optionTextLink      = "https://example.com/" + optionTextText
)

type foreignElements struct {
	found int
}

func (h *foreignElements) wantsText() bool {
	return false
}

func (h *foreignElements) open(name []byte, attributes *xmlAttributes) error {
	if _, given := attributes.get("a"); given && string(name) == "x" {
		h.found++
	}
	return nil
}

func (h *foreignElements) text(_ []byte) error {
	return nil
}

func (h *foreignElements) close(_ []byte) error {
	return nil
}

func wantCleanParts(t *testing.T, name string, file []byte) {
	t.Helper()
	for part, content := range unzipParts(t, file) {
		if !strings.HasSuffix(part, ".xml") && !strings.HasSuffix(part, ".rels") && !strings.HasSuffix(part, ".vml") {
			continue
		}
		elements := &foreignElements{}
		scanner := newXMLScanner(elements, part)
		scanner.strict = true
		if err := scanner.scan(bytes.NewReader(content)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if elements.found > 0 {
			t.Errorf("%s: %s has an element from the text", name, part)
		}
	}
}

type optionCase struct {
	name string
	kept bool
	make func() ([]byte, error)
}

func optionTextFile(options Options, use func(writer *Writer) error) func() ([]byte, error) {
	return func() ([]byte, error) {
		var output bytes.Buffer
		writer, err := NewWriter(&output, options)
		if err != nil {
			return nil, err
		}
		if err := use(writer); err != nil {
			writer.Abort(err)
			return nil, err
		}
		_, err = writer.Close()
		return output.Bytes(), err
	}
}

func optionTextRows(writer *Writer) error {
	if err := writer.WriteHeaderRows([]Row{{Cells: []Cell{{Value: Text("a")}, {Value: Text("b")}}}}); err != nil {
		return err
	}
	return writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("c")}, {Value: Number(1)}}}})
}

func optionTextCell(cell Cell) func() ([]byte, error) {
	return optionTextFile(Options{}, func(writer *Writer) error { return writer.WriteRows([]Row{{Cells: []Cell{cell}}}) })
}

func optionTextValue(value Value) func() ([]byte, error) {
	return optionTextCell(Cell{Value: value})
}

func optionTextStyle(style Style) func() ([]byte, error) {
	return optionTextCell(Cell{Value: Number(1), Style: style})
}

func optionTextOptions(options Options) func() ([]byte, error) {
	return optionTextFile(options, optionTextRows)
}

func optionTextFormat(format ConditionalFormat) func() ([]byte, error) {
	return optionTextOptions(Options{ConditionalFormats: []ConditionalFormat{format}})
}

func optionTextObjects(object map[string]any, columns ...ObjectColumn) func() ([]byte, error) {
	return optionTextFile(Options{}, func(writer *Writer) error { return writer.WriteObjects([]map[string]any{object}, columns...) })
}

func optionTextChart(change func(chart *Chart)) func() ([]byte, error) {
	return optionTextFile(Options{}, func(writer *Writer) error {
		if err := optionTextRows(writer); err != nil {
			return err
		}
		chart := Chart{Type: ChartColumn, Categories: "A", Series: []ChartSeries{{Values: "B"}}}
		change(&chart)
		return writer.AddChart("D2", chart)
	})
}

func optionTextFill(t *testing.T, value any, values map[string]any) func() ([]byte, error) {
	return func() ([]byte, error) {
		source, err := optionTextFile(Options{}, func(writer *Writer) error {
			return writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("{{title}}")}}}, {Cells: []Cell{{Value: Text("{{a}}")}}}})
		})()
		if err != nil {
			return nil, err
		}
		template, err := tplOpen(t, source, TemplateOptions{})
		if err != nil {
			return nil, err
		}
		defer template.Close()
		var output bytes.Buffer
		writer, err := template.NewWriter(&output, TemplateWriterOptions{Values: values})
		if err != nil {
			return nil, err
		}
		if err := writer.WriteObjects([]map[string]any{{"a": value}}); err != nil {
			writer.Abort(err)
			return nil, err
		}
		_, err = writer.Close()
		return output.Bytes(), err
	}
}

func optionTextCSV() ([]byte, error) {
	var source, output bytes.Buffer
	fields := csv.NewWriter(&source)
	if err := fields.Write([]string{optionTextText, "b"}); err != nil {
		return nil, err
	}
	fields.Flush()
	_, err := CSVToXlsx(&source, &output, CSVToXlsxOptions{})
	return output.Bytes(), err
}

func optionTextJSON() ([]byte, error) {
	source, err := json.Marshal([]map[string]string{{optionTextText: optionTextText}})
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	_, err = JSONToXlsx(bytes.NewReader(source), &output, JSONToXlsxOptions{})
	return output.Bytes(), err
}

func optionTextImage(cell string, options ...ImageOption) func() ([]byte, error) {
	return optionTextFile(Options{}, func(writer *Writer) error {
		if err := optionTextRows(writer); err != nil {
			return err
		}
		return writer.AddImage(ImageDataURI("data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="), cell, options...)
	})
}

func optionTextStyles() []optionCase {
	nan := math.NaN()
	return []optionCase{
		{"TextAlign", false, optionTextStyle(Style{TextAlign: optionTextText})},
		{"VerticalAlign", false, optionTextStyle(Style{VerticalAlign: optionTextText})},
		{"BorderStyle", false, optionTextStyle(Style{BorderStyle: optionTextText})},
		{"FontSize NaN", false, optionTextStyle(Style{FontSize: nan})},
		{"Color", true, optionTextStyle(Style{Color: optionTextText})},
		{"BackgroundColor", true, optionTextStyle(Style{BackgroundColor: optionTextText})},
		{"BorderColor", true, optionTextStyle(Style{BorderColor: optionTextText})},
		{"FontWeight", true, optionTextStyle(Style{FontWeight: optionTextText})},
		{"NumberFormat", true, optionTextStyle(Style{NumberFormat: optionTextText})},
		{"Column.VerticalAlign", false, optionTextOptions(Options{Columns: []Column{{VerticalAlign: optionTextText}}})},
		{"Column.Width NaN", false, optionTextOptions(Options{Columns: []Column{{Width: nan}}})},
		{"ColumnWidths NaN", false, optionTextOptions(Options{ColumnWidths: []float64{nan}})},
		{"MaxRowHeight NaN", false, optionTextOptions(Options{MaxRowHeight: nan})},
		{"MaxColumnWidth NaN", false, optionTextOptions(Options{AutoWidth: AutoWidthOn, MaxColumnWidth: nan})},
		{"SheetName", false, optionTextOptions(Options{SheetName: optionTextText})},
		{"SheetName with permitted characters", true, optionTextOptions(Options{SheetName: optionTextSheetName})},
		{"SheetState", false, optionTextOptions(Options{SheetState: optionTextText})},
		{"Protection.Password", true, optionTextOptions(Options{Protection: &SheetProtection{Password: optionTextText}})},
	}
}

func optionTextCells() []optionCase {
	return []optionCase{
		{"text", true, optionTextValue(Text(optionTextText))},
		{"Cell.Formula", true, optionTextCell(Cell{Value: Text(optionTextText), Formula: optionTextText})},
		{"Cell.Link", true, optionTextCell(Cell{Value: Text(optionTextText), Link: optionTextLink})},
		{"Cell.List", true, optionTextCell(Cell{List: []string{optionTextText}})},
		{"Cell.ListFormula", true, optionTextCell(Cell{ListFormula: optionTextText})},
		{"Formula", true, optionTextValue(Formula(optionTextText).WithResult(Text(optionTextText)).Value())},
		{"Formula.WithArray", false, optionTextValue(Formula("A1").WithArray(optionTextText).Value())},
		{"RichText", true, optionTextValue(RichText(Run(optionTextText).Bold()))},
		{"RichText color", false, optionTextValue(RichText(Run("a").Color(optionTextText)))},
		{"Comment", true, optionTextValue(Comment(optionTextText).On(Number(1)))},
		{"Comment author", true, optionTextValue(Comment("a").WithAuthor(optionTextText).On(Number(1)))},
		{"Link", true, optionTextObjects(map[string]any{"a": Link(optionTextLink)})},
		{"object key and value", true, optionTextObjects(map[string]any{optionTextText: optionTextText})},
		{"ObjectColumn.Header", true, optionTextObjects(map[string]any{"a": 1}, ObjectColumn{Key: "a", Header: optionTextText})},
		{"ObjectColumn.Format", true, optionTextObjects(map[string]any{"a": 1}, ObjectColumn{Key: "a", Format: optionTextText})},
		{"ObjectColumn.List", true, optionTextObjects(map[string]any{"a": 1}, ObjectColumn{Key: "a", List: []string{optionTextText}})},
		{"ObjectColumn.ListFormula", true, optionTextObjects(map[string]any{"a": 1}, ObjectColumn{Key: "a", ListFormula: optionTextText})},
		{"CSV field", true, optionTextCSV},
		{"JSON key and value", true, optionTextJSON},
	}
}

func optionTextObjectsOfASheet() []optionCase {
	red := ConditionalStyle{Color: "#ff0000"}
	cellValue := func(rangeText string, operator ConditionalOperator, value Value) ConditionalFormat {
		return CellValueFormat(rangeText, operator, value).WithStyle(red)
	}
	return []optionCase{
		{"conditional range", false, optionTextFormat(cellValue(optionTextText, "greaterThan", Number(1)))},
		{"conditional operator", false, optionTextFormat(cellValue("A2:A9", optionTextText, Number(1)))},
		{"conditional text", true, optionTextFormat(cellValue("A2:A9", "equal", Text(optionTextText)))},
		{"conditional formula", true, optionTextFormat(cellValue("A2:A9", "equal", Formula(optionTextText).Value()))},
		{"conditional color", false, optionTextFormat(CellValueFormat("A2:A9", "equal", Number(1)).WithStyle(ConditionalStyle{Color: optionTextText}))},
		{"conditional fill", false, optionTextFormat(CellValueFormat("A2:A9", "equal", Number(1)).WithStyle(ConditionalStyle{BackgroundColor: optionTextText}))},
		{"conditional weight", false, optionTextFormat(CellValueFormat("A2:A9", "equal", Number(1)).WithStyle(ConditionalStyle{FontWeight: optionTextText}))},
		{"scale color", false, optionTextFormat(ColorScaleFormat("A2:A9", ScaleMin(optionTextText), ScaleMax("#00ff00")))},
		{"scale number", false, optionTextFormat(ColorScaleFormat("A2:A9", ScaleNumber(math.NaN(), "#ff0000"), ScaleMax("#00ff00")))},
		{"scale formula", true, optionTextFormat(ColorScaleFormat("A2:A9", ScaleFormula(optionTextText, "#ff0000"), ScaleMax("#00ff00")))},
		{"data bar color", false, optionTextFormat(DataBarFormat("A2:A9", optionTextText))},
		{"image alt", true, optionTextImage("A1", WithImageAlt(optionTextText))},
		{"image cell", false, optionTextImage(optionTextText)},
		{"chart Title", true, optionTextChart(func(chart *Chart) { chart.Title = optionTextText })},
		{"chart XAxisTitle", true, optionTextChart(func(chart *Chart) { chart.XAxisTitle = optionTextText })},
		{"chart YAxisTitle", true, optionTextChart(func(chart *Chart) { chart.YAxisTitle = optionTextText })},
		{"chart NumberFormat", true, optionTextChart(func(chart *Chart) { chart.NumberFormat = optionTextText })},
		{"chart Type", false, optionTextChart(func(chart *Chart) { chart.Type = optionTextText })},
		{"chart Grouping", false, optionTextChart(func(chart *Chart) { chart.Grouping = optionTextText })},
		{"chart Legend", false, optionTextChart(func(chart *Chart) { chart.Legend = optionTextText })},
		{"chart DataLabels", false, optionTextChart(func(chart *Chart) { chart.DataLabels = optionTextText })},
		{"chart DataSheet", false, optionTextChart(func(chart *Chart) { chart.DataSheet = optionTextText })},
		{"chart Categories", false, optionTextChart(func(chart *Chart) { chart.Categories = optionTextText })},
		{"series Name", true, optionTextChart(func(chart *Chart) { chart.Series[0].Name = optionTextText })},
		{"series Color", false, optionTextChart(func(chart *Chart) { chart.Series[0].Color = optionTextText })},
		{"series Values", false, optionTextChart(func(chart *Chart) { chart.Series[0].Values = optionTextText })},
	}
}

func optionTextConvert(source []byte) func() ([]byte, error) {
	return func() ([]byte, error) {
		var output bytes.Buffer
		_, err := XlsToXlsx(bytes.NewReader(source), &output, XlsToXlsxOptions{NoHeader: true})
		return output.Bytes(), err
	}
}

func optionTextHTML(writer *Writer) error {
	text := escapeXML(optionTextText)
	return writer.WriteChunk(`<tr class="` + text + `"><td class="` + text + `" style="text-align:` + text + `;border-style:` + text + `">1</td></tr>`)
}

func TestNoTextOfAnOptionAddsAnElementToAPart(t *testing.T) {
	cases := append(append(optionTextStyles(), optionTextCells()...), optionTextObjectsOfASheet()...)
	cases = append(cases,
		optionCase{"HTML class and style", true, optionTextFile(Options{}, optionTextHTML)},
		optionCase{".xls cell", true, optionTextConvert(simpleXls([][]byte{xLabel(0, 0, optionTextText, 0)}, xlsSpec{}))},
		optionCase{".ods cell", true, optionTextConvert(buildTestODS(t, odsTestTable("S", odsRow(odsWord(escapeXML(optionTextText))), ""), odsFile{}))},
		optionCase{"template value", true, optionTextFill(t, optionTextText, map[string]any{"title": "x"})},
		optionCase{"template single value", true, optionTextFill(t, 1, map[string]any{"title": optionTextText})},
		optionCase{"template formula", true, optionTextFill(t, Formula(optionTextText), map[string]any{"title": "x"})},
		optionCase{"template link", true, optionTextFill(t, Link(optionTextLink), map[string]any{"title": "x"})},
		optionCase{"template rich text", true, optionTextFill(t, RichText(Run(optionTextText).Bold()), map[string]any{"title": "x"})})
	for _, test := range cases {
		file, err := test.make()
		if (err == nil) != test.kept {
			t.Errorf("%s: kept %v, want %v, error %v", test.name, err == nil, test.kept, err)
		}
		if err == nil {
			wantCleanParts(t, test.name, file)
		}
	}
}

func TestAStyleTakesEachValueOfTheSchemaAndRefusesTheOthers(t *testing.T) {
	good := []Style{{}, {FontSize: 1}, {FontSize: 10.5}, {FontSize: 409}}
	for _, name := range strings.Fields("left center right justify fill general centerContinuous distributed") {
		good = append(good, Style{TextAlign: name})
	}
	for _, name := range strings.Fields("none thin medium thick hair dotted dashed double dashDot dashDotDot mediumDashed mediumDashDot mediumDashDotDot slantDashDot") {
		good = append(good, Style{BorderStyle: name})
	}
	for _, style := range good {
		file, err := optionTextStyle(style)()
		if err != nil {
			t.Errorf("%+v: %v", style, err)
			continue
		}
		wantCleanParts(t, "style", file)
	}
	for _, test := range []struct {
		style Style
		want  string
	}{
		{Style{TextAlign: "middle"}, "TextAlign must be"}, {Style{TextAlign: "Left"}, "TextAlign must be"},
		{Style{BorderStyle: "wavy"}, "BorderStyle must be"}, {Style{BorderStyle: "solid"}, "BorderStyle must be"},
		{Style{FontSize: -5}, "FontSize must be"}, {Style{FontSize: 0.5}, "FontSize must be"}, {Style{FontSize: 410}, "FontSize must be"},
		{Style{FontSize: math.NaN()}, "FontSize must be"}, {Style{FontSize: math.Inf(1)}, "FontSize must be"},
	} {
		if _, err := optionTextStyle(test.style)(); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%+v: got %v", test.style, err)
		}
	}
}
