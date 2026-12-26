package xlsx

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const richTextFolder = "testdata/rich-text"

type richRunSpec struct {
	Text          string  `json:"text"`
	Bold          *bool   `json:"bold"`
	Italic        *bool   `json:"italic"`
	Underline     *bool   `json:"underline"`
	Strike        *bool   `json:"strike"`
	Color         string  `json:"color"`
	FontSize      float64 `json:"fontSize"`
	VerticalAlign string  `json:"verticalAlign"`
}

func (s richRunSpec) run() TextRun {
	run := Run(s.Text)
	for _, setting := range []struct {
		value   *bool
		on, off func(TextRun) TextRun
	}{
		{s.Bold, TextRun.Bold, TextRun.WithoutBold},
		{s.Italic, TextRun.Italic, TextRun.WithoutItalic},
		{s.Underline, TextRun.Underline, TextRun.WithoutUnderline},
		{s.Strike, TextRun.Strike, TextRun.WithoutStrike},
	} {
		switch {
		case setting.value == nil:
		case *setting.value:
			run = setting.on(run)
		default:
			run = setting.off(run)
		}
	}
	if s.Color != "" {
		run = run.Color(s.Color)
	}
	if s.FontSize != 0 {
		run = run.FontSize(s.FontSize)
	}
	switch s.VerticalAlign {
	case "superscript":
		run = run.Superscript()
	case "subscript":
		run = run.Subscript()
	}
	return run
}

type richStyleSpec struct {
	FontSize   float64 `json:"fontSize"`
	FontWeight string  `json:"fontWeight"`
	Color      string  `json:"color"`
	Underline  bool    `json:"underline"`
	Locked     *bool   `json:"locked"`
}

func (s *richStyleSpec) style() Style {
	if s == nil {
		return Style{}
	}
	style := Style{FontSize: s.FontSize, FontWeight: s.FontWeight, Color: s.Color, Locked: rulesLock(s.Locked)}
	if s.Underline {
		style.Underline = UnderlineOn
	}
	return style
}

type richCellSpec struct {
	Value   json.RawMessage `json:"value"`
	Type    CellType        `json:"type"`
	Style   *richStyleSpec  `json:"style"`
	Colspan int             `json:"colspan"`
	Rowspan int             `json:"rowspan"`
	Formula string          `json:"formula"`
	Link    string          `json:"link"`
	List    []string        `json:"list"`
}

type richStepSpec struct {
	Call string `json:"call"`
	HTML string `json:"html"`
	Rows []struct {
		Cells []richCellSpec `json:"cells"`
	} `json:"rows"`
	Objects       []map[string]json.RawMessage `json:"objects"`
	ObjectColumns []struct {
		Key   string         `json:"key"`
		Style *richStyleSpec `json:"style"`
	} `json:"objectColumns"`
}

type richCaseSpec struct {
	Name     string `json:"name"`
	Template string `json:"template"`
	Options  struct {
		rulesLayout
		RichText        bool              `json:"richText"`
		DetectNumbers   bool              `json:"detectNumbers"`
		AutoWidth       bool              `json:"autoWidth"`
		ColumnWidths    []float64         `json:"columnWidths"`
		MaxRowHeight    float64           `json:"maxRowHeight"`
		WidthSampleRows int               `json:"widthSampleRows"`
		Values          map[string]string `json:"values"`
	} `json:"options"`
	Steps []richStepSpec `json:"steps"`
}

func richSpecValue(t testing.TB, raw json.RawMessage) Value {
	t.Helper()
	var rich struct {
		Rich []richRunSpec `json:"rich"`
	}
	if !bytes.HasPrefix(raw, []byte("{")) {
		return rulesValue(t, raw)
	}
	mustWrite(t, json.Unmarshal(raw, &rich))
	runs := make([]TextRun, len(rich.Rich))
	for index := range rich.Rich {
		runs[index] = rich.Rich[index].run()
	}
	return RichText(runs...)
}

func (s richStepSpec) goRows(t testing.TB) []Row {
	t.Helper()
	rows := make([]Row, 0, len(s.Rows))
	for _, given := range s.Rows {
		var row Row
		for _, cell := range given.Cells {
			row.Cells = append(row.Cells, Cell{
				Value: richSpecValue(t, cell.Value), Type: cell.Type, Style: cell.Style.style(), Colspan: cell.Colspan, Rowspan: cell.Rowspan,
				Formula: cell.Formula, Link: cell.Link, List: cell.List,
			})
		}
		rows = append(rows, row)
	}
	return rows
}

func (s richStepSpec) goObjects(t testing.TB) ([]map[string]any, []ObjectColumn) {
	t.Helper()
	objects := make([]map[string]any, len(s.Objects))
	for index, given := range s.Objects {
		objects[index] = map[string]any{}
		for key, raw := range given {
			objects[index][key] = richSpecValue(t, raw)
		}
	}
	var columns []ObjectColumn
	for _, column := range s.ObjectColumns {
		columns = append(columns, ObjectColumn{Key: column.Key, Style: column.Style.style()})
	}
	return objects, columns
}

type richTarget interface {
	WriteRows(rows []Row) error
	WriteChunk(html string) error
	WriteObjects(objects []map[string]any, columns []ObjectColumn) error
}

type richWriterTarget struct{ *Writer }

func (w richWriterTarget) WriteObjects(objects []map[string]any, columns []ObjectColumn) error {
	return w.Writer.WriteObjects(objects, columns...)
}

type richTemplateTarget struct{ *TemplateWriter }

func (w richTemplateTarget) WriteObjects(objects []map[string]any, _ []ObjectColumn) error {
	return w.TemplateWriter.WriteObjects(objects)
}

func runRichStep(t testing.TB, target richTarget, step richStepSpec) {
	t.Helper()
	switch step.Call {
	case "header":
		writer := target.(richWriterTarget)
		if step.HTML != "" {
			mustWrite(t, writer.WriteHeader(step.HTML))
			return
		}
		mustWrite(t, writer.WriteHeaderRows(step.goRows(t)))
	case "chunk":
		mustWrite(t, target.WriteChunk(step.HTML))
	case "rows":
		mustWrite(t, target.WriteRows(step.goRows(t)))
	case "objects":
		objects, columns := step.goObjects(t)
		mustWrite(t, target.WriteObjects(objects, columns))
	default:
		t.Fatalf("unknown step %q", step.Call)
	}
}

func runRichCase(t testing.TB, testCase richCaseSpec) []byte {
	t.Helper()
	given := testCase.Options
	var output bytes.Buffer
	if testCase.Template != "" {
		template, err := OpenTemplate(filepath.Join(richTextFolder, "templates", testCase.Template+".xlsx"), TemplateOptions{})
		mustWrite(t, err)
		defer template.Close()
		values := map[string]any{}
		for key, value := range given.Values {
			values[key] = value
		}
		writer, err := template.NewWriter(&output, TemplateWriterOptions{Values: values, RichText: given.RichText, DetectNumbers: given.DetectNumbers})
		mustWrite(t, err)
		for _, step := range testCase.Steps {
			runRichStep(t, richTemplateTarget{writer}, step)
		}
		_, err = writer.Close()
		mustWrite(t, err)
		return output.Bytes()
	}
	protection, _ := given.protection(t)
	options := Options{
		RichText: given.RichText, DetectNumbers: given.DetectNumbers, ColumnWidths: given.ColumnWidths, MaxRowHeight: given.MaxRowHeight,
		WidthSampleRows: given.WidthSampleRows, Columns: given.columns(), Protection: protection,
		ConditionalFormats: rulesFormats(t, given.ConditionalFormats), random: &fixedRandom{},
	}
	if given.AutoWidth {
		options.AutoWidth = AutoWidthOn
	}
	writer, err := NewWriter(&output, options)
	mustWrite(t, err)
	for _, step := range testCase.Steps {
		runRichStep(t, richWriterTarget{writer}, step)
	}
	_, err = writer.Close()
	mustWrite(t, err)
	return output.Bytes()
}

func TestRichTextGivesThePartsOfTheNpmPackage(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(richTextFolder, "cases.json"))
	mustWrite(t, err)
	var cases []richCaseSpec
	mustWrite(t, json.Unmarshal(raw, &cases))
	if len(cases) < 53 {
		t.Fatalf("only %d cases", len(cases))
	}
	for _, testCase := range cases {
		t.Run(testCase.Name, func(t *testing.T) {
			want := readExpectedParts(t, filepath.Join(richTextFolder, testCase.Name))
			got := unzipParts(t, runRichCase(t, testCase))
			if wantNames, gotNames := sortedKeys(want), sortedKeys(got); strings.Join(wantNames, ",") != strings.Join(gotNames, ",") {
				t.Fatalf("parts differ\nwant: %v\ngot:  %v", wantNames, gotNames)
			}
			for _, name := range sortedKeys(want) {
				comparePart(t, name, want[name], got[name])
			}
		})
	}
}
