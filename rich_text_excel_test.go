package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

type excelRunFont struct {
	Name        string  `json:"name"`
	Size        float64 `json:"size"`
	Color       string  `json:"color"`
	Bold        bool    `json:"bold"`
	Italic      bool    `json:"italic"`
	Underline   string  `json:"underline"`
	Strike      bool    `json:"strike"`
	Superscript bool    `json:"superscript"`
	Subscript   bool    `json:"subscript"`
}

type excelRunPart struct {
	excelRunFont
	Start  int `json:"start"`
	Length int `json:"length"`
}

type excelRichCell struct {
	Sheet   string         `json:"sheet"`
	Address string         `json:"address"`
	Text    string         `json:"text"`
	Parts   []excelRunPart `json:"parts"`
}

type excelRichFixture struct {
	File  string          `json:"file"`
	Cells []excelRichCell `json:"cells"`
}

type richPart struct {
	text   string
	change func(font *excelRunFont)
}

func plainPart(text string) richPart {
	return richPart{text: text}
}

func changedPart(text string, changes ...func(font *excelRunFont)) richPart {
	return richPart{text: text, change: func(font *excelRunFont) {
		for _, change := range changes {
			change(font)
		}
	}}
}

func boldFont(font *excelRunFont)      { font.Bold = true }
func notBoldFont(font *excelRunFont)   { font.Bold = false }
func italicFont(font *excelRunFont)    { font.Italic = true }
func notItalicFont(font *excelRunFont) { font.Italic = false }
func strikeFont(font *excelRunFont)    { font.Strike = true }
func notStrikeFont(font *excelRunFont) { font.Strike = false }
func singleFont(font *excelRunFont)    { font.Underline = "single" }
func notUnderFont(font *excelRunFont)  { font.Underline = "none" }
func upperFont(font *excelRunFont)     { font.Superscript = true }
func lowerFont(font *excelRunFont)     { font.Subscript = true }

func colorFont(color string) func(*excelRunFont) {
	return func(font *excelRunFont) { font.Color = color }
}

func sizeFont(size float64) func(*excelRunFont) {
	return func(font *excelRunFont) { font.Size = size }
}

func expectedRichCell(address string, cellFont excelRunFont, parts []richPart) excelRichCell {
	cell := excelRichCell{Sheet: "Sheet1", Address: address}
	units := 0
	for _, part := range parts {
		font := cellFont
		if part.change != nil {
			part.change(&font)
		}
		length := len(utf16.Encode([]rune(part.text)))
		cell.Parts = append(cell.Parts, excelRunPart{excelRunFont: font, Start: units + 1, Length: length})
		units += length
		cell.Text += part.text
	}
	return cell
}

var (
	calibriFont = excelRunFont{Name: "Calibri", Size: 11, Color: "#000000", Underline: "none"}
	styledFont  = excelRunFont{Name: "Calibri", Size: 20, Color: "#0070C0", Bold: true, Underline: "single"}
	arialFont   = excelRunFont{Name: "Arial", Size: 20, Color: "#C00000", Bold: true, Underline: "none"}
	georgiaFont = excelRunFont{Name: "Georgia", Size: 14, Color: "#00B050", Italic: true, Underline: "double", Strike: true}
)

func richFixtureRuns() ([]TextRun, []richPart) {
	runs := []TextRun{
		Run("plain "), Run("bold ").Bold(), Run("italic ").Italic(), Run("under ").Underline(), Run("strike ").Strike(),
		Run("red ").Color("#c00000"), Run("big ").FontSize(26), Run("small ").FontSize(8), Run("x"), Run("2").Superscript(),
		Run(" H"), Run("2").Subscript(), Run("O "), Run("all").Bold().Italic().Underline().Strike().Color("#00b050").FontSize(14),
	}
	parts := []richPart{
		plainPart("plain "), changedPart("bold ", boldFont), changedPart("italic ", italicFont), changedPart("under ", singleFont),
		changedPart("strike ", strikeFont), changedPart("red ", colorFont("#C00000")), changedPart("big ", sizeFont(26)),
		changedPart("small ", sizeFont(8)), plainPart("x"), changedPart("2", upperFont), plainPart(" H"), changedPart("2", lowerFont),
		plainPart("O "), changedPart("all", boldFont, italicFont, singleFont, strikeFont, colorFont("#00B050"), sizeFont(14)),
	}
	return runs, parts
}

func objectRichFixture(t *testing.T) ([]byte, []excelRichCell) {
	t.Helper()
	settings, settingParts := richFixtureRuns()
	style := Style{FontSize: 20, FontWeight: "bold", Color: "#0070C0", Underline: UnderlineOn}
	off := []TextRun{
		Run("cell style "), Run("not bold ").WithoutBold(), Run("no line ").WithoutUnderline(), Run("italic ").Italic(),
		Run("own").Color("#ff0000").FontSize(9),
	}
	escapes := []TextRun{
		Run(`say "a" & <b> `).Bold(), Run("_x0041_ ").Italic(), Run("_x00"), Run("42_ ").Strike(), Run("_x005F_").Underline(), Run(" tail\x01"),
	}
	pairs := []TextRun{Run("a" + smile[:2]).Bold(), Run(smile[2:] + "b").Italic(), Run(smile), Run(" é€").Color("#7030a0")}
	file := richFile(t, Options{ColumnWidths: []float64{60, 60, 40}, Protection: &SheetProtection{}}, func(writer *Writer) error {
		return writer.WriteRows([]Row{
			{Cells: []Cell{{Value: RichText(settings...)}, {Value: RichText(settings...), Style: style}, {Value: RichText(off...), Style: style}}},
			{Cells: []Cell{{Value: RichText(escapes...)}, {Value: RichText(pairs...)}, {Value: RichText(Run("no format "), Run("at all")), Style: style}}},
			{Cells: []Cell{
				{Value: RichText(alternatingRuns(1024)...)},
				{Value: RichText(Run(strings.Repeat("a", 32757)), Run(strings.Repeat("b", 20)).Bold())},
				{Value: RichText(Run("merged ").Bold(), Run("span").Italic()), Colspan: 2},
			}},
		})
	})
	many := make([]richPart, 1024)
	for index := range many {
		many[index] = plainPart("b")
		if index%2 == 0 {
			many[index] = changedPart("a", boldFont)
		}
	}
	return file, []excelRichCell{
		expectedRichCell("A1", calibriFont, settingParts),
		expectedRichCell("B1", styledFont, settingParts),
		expectedRichCell("C1", styledFont, []richPart{
			plainPart("cell style "), changedPart("not bold ", notBoldFont), changedPart("no line ", notUnderFont),
			changedPart("italic ", italicFont), changedPart("own", colorFont("#FF0000"), sizeFont(9)),
		}),
		expectedRichCell("A2", calibriFont, []richPart{
			changedPart(`say "a" & <b> `, boldFont), changedPart("_x0041_ ", italicFont), plainPart("_x00"),
			changedPart("42_ ", strikeFont), changedPart("_x005F_", singleFont), plainPart(" tail"),
		}),
		expectedRichCell("B2", calibriFont, []richPart{
			changedPart("a"+smile, boldFont), changedPart("b", italicFont), plainPart(smile), changedPart(" é€", colorFont("#7030A0")),
		}),
		expectedRichCell("C2", styledFont, []richPart{plainPart("no format at all")}),
		expectedRichCell("A3", calibriFont, many),
		expectedRichCell("B3", calibriFont, []richPart{plainPart(strings.Repeat("a", 32757)), changedPart(strings.Repeat("b", 10), boldFont)}),
		expectedRichCell("C3", calibriFont, []richPart{changedPart("merged ", boldFont), changedPart("span", italicFont)}),
	}
}

func htmlRichFixture(t *testing.T) ([]byte, []excelRichCell) {
	t.Helper()
	file := richFile(t, Options{RichText: true, ColumnWidths: []float64{60, 60}}, func(writer *Writer) error {
		if err := writer.WriteHeader("<tr><th><b>Head</b> <i>one</i></th><th>Two</th></tr>"); err != nil {
			return err
		}
		return writer.WriteChunk("<tr><td>Pay <b>before <i>Friday</i></b>, H<sub>2</sub>O and x<sup>2</sup></td>" +
			"<td><strong>a</strong><em>b</em><ins>c</ins><u>d</u><s>e</s><strike>f</strike><del>g</del></td></tr>" +
			`<tr><td style="font-size:20px; font-weight:bold; color:#0070C0; text-decoration:underline">cell <span style="font-weight:normal; color:red">span</span> <i>in</i></td>` +
			`<td><span style="color:rgb(0,176,80); font-style:italic; text-decoration:line-through; font-size:16px">styled</span> <b><i>open</td></tr>`)
	})
	return file, []excelRichCell{
		expectedRichCell("A1", calibriFont, []richPart{changedPart("Head", boldFont), plainPart(" "), changedPart("one", italicFont)}),
		expectedRichCell("A2", calibriFont, []richPart{
			plainPart("Pay "), changedPart("before ", boldFont), changedPart("Friday", boldFont, italicFont), plainPart(", H"),
			changedPart("2", lowerFont), plainPart("O and x"), changedPart("2", upperFont),
		}),
		expectedRichCell("B2", calibriFont, []richPart{
			changedPart("a", boldFont), changedPart("b", italicFont), changedPart("cd", singleFont), changedPart("efg", strikeFont),
		}),
		expectedRichCell("A3", styledFont, []richPart{
			plainPart("cell "), changedPart("span", notBoldFont, colorFont("#FF0000")), plainPart(" "), changedPart("in", italicFont),
		}),
		expectedRichCell("B3", calibriFont, []richPart{
			changedPart("styled", colorFont("#00B050"), italicFont, strikeFont, sizeFont(16)), plainPart(" "),
			changedPart("open", boldFont, italicFont),
		}),
	}
}

func richTemplateSource(t *testing.T, prefix string) []byte {
	t.Helper()
	source := richFile(t, Options{ColumnWidths: []float64{60, 60}}, func(writer *Writer) error {
		return writer.WriteRows([]Row{
			{Cells: []Cell{{Value: Text("Items")}}},
			{Cells: []Cell{
				{Value: Text("{{a}}"), Style: Style{FontSize: 20, FontWeight: "bold", Color: "#C00000"}},
				{Value: Text("{{b}}"), Style: Style{FontSize: 14, Color: "#00B050"}},
			}},
		})
	})
	parts := unzipParts(t, source)
	styles := string(parts["xl/styles.xml"])
	styles = strings.Replace(styles, `<font><b/><sz val="20"/><color rgb="FFC00000"/><name val="Calibri"/></font>`,
		`<font><b/><sz val="20"/><color rgb="FFC00000"/><name val="Arial"/><family val="2"/></font>`, 1)
	styles = strings.Replace(styles, `<font><sz val="14"/><color rgb="FF00B050"/><name val="Calibri"/></font>`,
		`<font><i/><strike/><u val="double"/><sz val="14"/><color rgb="FF00B050"/><name val="Georgia"/><family val="1"/></font>`, 1)
	if !strings.Contains(styles, "Arial") || !strings.Contains(styles, "Georgia") {
		t.Fatal("the fonts of the template are not in the styles")
	}
	parts["xl/styles.xml"] = []byte(styles)
	if prefix != "" {
		sheet := string(parts["xl/worksheets/sheet1.xml"])
		start := strings.Index(sheet, "<worksheet")
		moved := string(appendPrefixedElements(nil, sheet[start:], prefix))
		moved = strings.Replace(moved, `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"`,
			`xmlns:`+prefix+`="http://schemas.openxmlformats.org/spreadsheetml/2006/main"`, 1)
		parts["xl/worksheets/sheet1.xml"] = []byte(sheet[:start] + moved)
	}
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	for _, name := range sortedKeys(parts) {
		entry, err := archive.Create(name)
		mustWrite(t, err)
		_, err = io.Copy(entry, bytes.NewReader(parts[name]))
		mustWrite(t, err)
	}
	mustWrite(t, archive.Close())
	return output.Bytes()
}

func templateRichFixture(t *testing.T, prefix string) ([]byte, []excelRichCell) {
	t.Helper()
	source := richTemplateSource(t, prefix)
	template, err := OpenTemplateReader(bytes.NewReader(source), int64(len(source)), TemplateOptions{})
	mustWrite(t, err)
	defer template.Close()
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{RichText: true})
	mustWrite(t, err)
	value := RichText(Run("cell "), Run("red ").Color("#ff0000"), Run("small ").FontSize(9),
		Run("off").WithoutBold().WithoutItalic().WithoutStrike().WithoutUnderline(), Run("2").Superscript())
	mustWrite(t, writer.WriteRows([]Row{{Cells: []Cell{{Value: value}, {Value: value}}}}))
	mustWrite(t, writer.WriteObjects([]map[string]any{{"a": value, "b": RichText(Run("no format"))}}))
	mustWrite(t, writer.WriteChunk(`<tr><td>h <b>b</b> <i>i</i></td><td><sub>s</sub> <span style="color:#7030A0">c</span></td></tr>`))
	_, err = writer.Close()
	mustWrite(t, err)
	valueParts := []richPart{
		plainPart("cell "), changedPart("red ", colorFont("#FF0000")), changedPart("small ", sizeFont(9)),
		changedPart("off", notBoldFont, notItalicFont, notStrikeFont, notUnderFont), changedPart("2", upperFont),
	}
	return output.Bytes(), []excelRichCell{
		expectedRichCell("A2", arialFont, valueParts),
		expectedRichCell("B2", georgiaFont, valueParts),
		expectedRichCell("A3", arialFont, valueParts),
		expectedRichCell("B3", georgiaFont, []richPart{plainPart("no format")}),
		expectedRichCell("A4", arialFont, []richPart{plainPart("h "), changedPart("b", boldFont), plainPart(" "), changedPart("i", italicFont)}),
		expectedRichCell("B4", georgiaFont, []richPart{changedPart("s", lowerFont), plainPart(" "), changedPart("c", colorFont("#7030A0"))}),
	}
}

func TestWriteExcelRichTextFixtures(t *testing.T) {
	folder := os.Getenv("XLSX_RICHTEXT_FIXTURES")
	if folder == "" {
		t.Skip("set XLSX_RICHTEXT_FIXTURES to write the files that conformance/excel/check-rich-text.ps1 opens")
	}
	mustWrite(t, os.MkdirAll(folder, 0o700))
	var fixtures []excelRichFixture
	add := func(name string, data []byte, cells []excelRichCell) {
		mustWrite(t, os.WriteFile(filepath.Join(folder, name), data, 0o600))
		fixtures = append(fixtures, excelRichFixture{File: name, Cells: cells})
	}
	data, cells := objectRichFixture(t)
	add("objects.xlsx", data, cells)
	data, cells = htmlRichFixture(t)
	add("html.xlsx", data, cells)
	data, cells = templateRichFixture(t, "")
	add("template.xlsx", data, cells)
	data, cells = templateRichFixture(t, "x")
	add("template-prefix.xlsx", data, cells)
	manifest, err := json.MarshalIndent(fixtures, "", "  ")
	mustWrite(t, err)
	mustWrite(t, os.WriteFile(filepath.Join(folder, "manifest.json"), manifest, 0o600))
}
