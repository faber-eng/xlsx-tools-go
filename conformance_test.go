package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

type conformanceCell struct {
	Value   json.RawMessage `json:"value"`
	Repeat  string          `json:"repeat"`
	Times   int             `json:"times"`
	Type    CellType        `json:"type"`
	Colspan int             `json:"colspan"`
	Rowspan int             `json:"rowspan"`
	Style   Style           `json:"style"`
	Formula string          `json:"formula"`
	Link    string          `json:"link"`
	List    []string        `json:"list"`

	ListFormula string `json:"listFormula"`
	ListLastRow int    `json:"listLastRow"`

	Underline *bool `json:"underline"`

	Image *conformanceImage `json:"image"`
}

type conformanceRow struct {
	Cells   []conformanceCell `json:"cells"`
	Header  bool              `json:"header"`
	Padding int               `json:"padding"`
}

type conformanceColumn struct {
	Width         float64 `json:"width"`
	Wrap          *bool   `json:"wrap"`
	VerticalAlign string  `json:"verticalAlign"`
}

type conformanceLayout struct {
	ColumnWidths []float64            `json:"columnWidths"`
	Columns      []*conformanceColumn `json:"columns"`
	FreezeRows   *int                 `json:"freezeRows"`
	AutoFilter   *bool                `json:"autoFilter"`
	MaxRowHeight float64              `json:"maxRowHeight"`

	AutoWidth      *bool   `json:"autoWidth"`
	MaxColumnWidth float64 `json:"maxColumnWidth"`
}

func (l conformanceLayout) autoWidthMode() AutoWidth {
	switch {
	case l.AutoWidth == nil:
		return AutoWidthDefault
	case *l.AutoWidth:
		return AutoWidthOn
	}
	return AutoWidthOff
}

func (l conformanceLayout) goColumns() []Column {
	if l.Columns == nil {
		return nil
	}
	columns := make([]Column, len(l.Columns))
	for index, column := range l.Columns {
		if column == nil {
			continue
		}
		columns[index] = Column{Width: column.Width, VerticalAlign: column.VerticalAlign}
		if column.Wrap != nil && *column.Wrap {
			columns[index].Wrap = WrapOn
		}
		if column.Wrap != nil && !*column.Wrap {
			columns[index].Wrap = WrapOff
		}
	}
	return columns
}

func (l conformanceLayout) sheetOptions() []SheetOption {
	var options []SheetOption
	if l.ColumnWidths != nil {
		options = append(options, WithColumnWidths(l.ColumnWidths...))
	}
	if l.Columns != nil {
		options = append(options, WithColumns(l.goColumns()...))
	}
	if l.FreezeRows != nil {
		options = append(options, WithFreezeRows(*l.FreezeRows))
	}
	if l.AutoFilter != nil {
		options = append(options, WithAutoFilter(*l.AutoFilter))
	}
	if l.MaxRowHeight != 0 {
		options = append(options, WithMaxRowHeight(l.MaxRowHeight))
	}
	if l.AutoWidth != nil {
		options = append(options, WithAutoWidth(l.autoWidthMode()))
	}
	if l.MaxColumnWidth != 0 {
		options = append(options, WithMaxColumnWidth(l.MaxColumnWidth))
	}
	return options
}

type conformanceHTMLRepeat struct {
	Before string `json:"before"`
	Repeat string `json:"repeat"`
	Times  int    `json:"times"`
	After  string `json:"after"`
}

func (s conformanceStep) html() *string {
	if s.HTMLRepeat == nil {
		return s.HTML
	}
	text := s.HTMLRepeat.Before + strings.Repeat(s.HTMLRepeat.Repeat, s.HTMLRepeat.Times) + s.HTMLRepeat.After
	return &text
}

func (s conformanceStep) expandedHTML() *string {
	html := s.html()
	if html == nil {
		return nil
	}
	expanded := expandConformanceHTML(*html)
	return &expanded
}

type conformanceStep struct {
	conformanceLayout
	conformanceAddImage
	Call       string                 `json:"call"`
	HTML       *string                `json:"html"`
	HTMLRepeat *conformanceHTMLRepeat `json:"htmlRepeat"`
	Rows       []conformanceRow       `json:"rows"`
	Name       string                 `json:"name"`
	Position   *int                   `json:"position"`
	State      SheetState             `json:"state"`

	Chart         *conformanceChart         `json:"chart"`
	Objects       []map[string]any          `json:"objects"`
	ObjectColumns []conformanceObjectColumn `json:"objectColumns"`
}

type conformanceObjectColumn struct {
	Key    string   `json:"key"`
	Header string   `json:"header"`
	Type   CellType `json:"type"`
	Format string   `json:"format"`
	Style  Style    `json:"style"`
	List   []string `json:"list"`

	ListFormula string `json:"listFormula"`
	ListLastRow int    `json:"listLastRow"`
}

func conformanceObjectValue(raw any) (any, error) {
	object, isObject := raw.(map[string]any)
	if !isObject {
		return raw, nil
	}
	if _, found := object["$formula"].(string); found {
		value, err := decodeConformanceMap(object)
		return value, err
	}
	if url, found := object["$link"].(string); found {
		text, err := decodeConformanceAny(object["text"])
		return Link(url).WithText(text), err
	}
	if spec, found := object["$image"].(map[string]any); found {
		encoded, err := json.Marshal(spec)
		if err != nil {
			return nil, err
		}
		var image conformanceImage
		if err := json.Unmarshal(encoded, &image); err != nil {
			return nil, err
		}
		return image.value(), nil
	}
	if date, found := object["date"]; found && len(object) == 1 {
		return decodeConformanceDate(map[string]any{"date": date})
	}
	return raw, nil
}

func decodeConformanceAny(raw any) (Value, error) {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return Value{}, err
	}
	return decodeConformanceValue(encoded)
}

func (s conformanceStep) objectColumns() []ObjectColumn {
	columns := make([]ObjectColumn, len(s.ObjectColumns))
	for index, column := range s.ObjectColumns {
		columns[index] = ObjectColumn{Key: column.Key, Header: column.Header, Type: column.Type, Format: column.Format, Style: column.Style, List: column.List, ListFormula: column.ListFormula, ListLastRow: column.ListLastRow}
	}
	return columns
}

func (s conformanceStep) objects() ([]map[string]any, error) {
	objects := make([]map[string]any, len(s.Objects))
	for index, object := range s.Objects {
		converted := make(map[string]any, len(object))
		for key, raw := range object {
			value, err := conformanceObjectValue(raw)
			if err != nil {
				return nil, err
			}
			converted[key] = value
		}
		objects[index] = converted
	}
	return objects, nil
}

type conformanceOptions struct {
	conformanceLayout
	SheetName       string     `json:"sheetName"`
	WidthSampleRows int        `json:"widthSampleRows"`
	ExpectedRows    int        `json:"expectedRows"`
	MaxRows         int        `json:"maxRows"`
	DetectNumbers   bool       `json:"detectNumbers"`
	DateTimeZone    string     `json:"dateTimeZone"`
	SheetState      SheetState `json:"sheetState"`

	OnImageError       ImageErrorMode                 `json:"onImageError"`
	MaxImages          int                            `json:"maxImages"`
	MaxImageFiles      int                            `json:"maxImageFiles"`
	MaxImageBytes      int64                          `json:"maxImageBytes"`
	MaxImageTotalBytes int64                          `json:"maxImageTotalBytes"`
	ResolveImage       map[string]*conformanceResolve `json:"resolveImage"`
	ColumnWidthsFill   *conformanceWidthsFill         `json:"columnWidthsFill"`
}

type conformanceCase struct {
	Name    string             `json:"name"`
	Options conformanceOptions `json:"options"`
	Error   string             `json:"error"`
	Code    string             `json:"code"`
	Steps   []conformanceStep  `json:"steps"`
}

func loadConformanceCases(t *testing.T) []conformanceCase {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", "conformance", "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []conformanceCase
	if err := json.Unmarshal(content, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func (o conformanceOptions) toOptions() Options {
	options := Options{
		SheetName:       o.SheetName,
		SheetState:      o.SheetState,
		ColumnWidths:    o.ColumnWidths,
		Columns:         o.goColumns(),
		MaxRowHeight:    o.MaxRowHeight,
		AutoWidth:       o.autoWidthMode(),
		MaxColumnWidth:  o.MaxColumnWidth,
		WidthSampleRows: o.WidthSampleRows,
		ExpectedRows:    o.ExpectedRows,
		MaxRows:         o.MaxRows,
		DetectNumbers:   o.DetectNumbers,
	}
	options.OnImageError = o.OnImageError
	options.MaxImages = o.MaxImages
	options.MaxImageFiles = o.MaxImageFiles
	options.MaxImageBytes = o.MaxImageBytes
	options.MaxImageTotalBytes = o.MaxImageTotalBytes
	options.ResolveImage = resolverFrom(o.ResolveImage)
	if o.ColumnWidthsFill != nil {
		options.ColumnWidths = o.ColumnWidthsFill.widths()
	}
	if o.FreezeRows != nil {
		options.FreezeRows = *o.FreezeRows
	}
	if o.AutoFilter != nil {
		options.AutoFilter = *o.AutoFilter
	}
	if o.DateTimeZone == "utc" {
		options.Location = time.UTC
	}
	return options
}

func decodeConformanceValue(raw json.RawMessage) (Value, error) {
	var decoded any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return Value{}, err
		}
	}
	switch value := decoded.(type) {
	case nil:
		return Empty(), nil
	case bool:
		return Bool(value), nil
	case float64:
		return Number(value), nil
	case string:
		return Text(value), nil
	case map[string]any:
		if _, found := value["$formula"]; found {
			return decodeConformanceMap(value)
		}
		return decodeConformanceDate(value)
	}
	return Value{}, fmt.Errorf("unsupported value %s", raw)
}

func decodeConformanceMap(object map[string]any) (Value, error) {
	text, _ := object["$formula"].(string)
	result, err := decodeConformanceAny(object["result"])
	array, _ := object["array"].(string)
	return Formula(text).WithResult(result).WithArray(array).Value(), err
}

func decodeConformanceDate(value map[string]any) (Value, error) {
	text, isText := value["date"].(string)
	if !isText {
		return Value{}, fmt.Errorf("unsupported object value %v", value)
	}
	moment, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return Value{}, err
	}
	return Date(moment), nil
}

func (c conformanceCell) toCell() (Cell, error) {
	cell := Cell{Type: c.Type, Colspan: c.Colspan, Rowspan: c.Rowspan, Style: c.Style, Formula: c.Formula, Link: c.Link, List: c.List, ListFormula: c.ListFormula, ListLastRow: c.ListLastRow}
	if c.Underline != nil && *c.Underline {
		cell.Style.Underline = UnderlineOn
	}
	if c.Underline != nil && !*c.Underline {
		cell.Style.Underline = UnderlineOff
	}
	if c.Image != nil {
		cell.Image = c.Image.value()
	}
	if c.Repeat != "" {
		cell.Value = Text(strings.Repeat(c.Repeat, c.Times))
		return cell, nil
	}
	value, err := decodeConformanceValue(c.Value)
	cell.Value = value
	return cell, err
}

func toConformanceRows(input []conformanceRow) ([]Row, error) {
	rows := make([]Row, 0, len(input))
	for _, inputRow := range input {
		row := Row{Header: inputRow.Header}
		for range inputRow.Padding {
			row.Cells = append(row.Cells, Cell{})
		}
		for _, inputCell := range inputRow.Cells {
			cell, err := inputCell.toCell()
			if err != nil {
				return nil, err
			}
			row.Cells = append(row.Cells, cell)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func runConformanceStep(writer *Writer, step conformanceStep) error {
	rows, err := toConformanceRows(step.Rows)
	if err != nil {
		return err
	}
	switch step.Call {
	case "header":
		if html := step.expandedHTML(); html != nil {
			return writer.WriteHeader(*html)
		}
		return writer.WriteHeaderRows(rows)
	case "chunk":
		return writer.WriteChunk(*step.expandedHTML())
	case "rows":
		return writer.WriteRows(rows)
	case "objects":
		objects, err := step.objects()
		if err != nil {
			return err
		}
		return writer.WriteObjects(objects, step.objectColumns()...)
	case "addImage":
		return writer.AddImage(fixtureSource(step.Fixture, step.Via), step.Cell, WithImageSize(step.conformanceAddImage.Width, step.conformanceAddImage.Height),
			WithImageOffset(step.OffsetX, step.OffsetY), WithImageAlt(step.conformanceAddImage.Alt))
	case "addChart":
		return writer.AddChart(step.Chart.Cell, step.Chart.toChart())
	case "addSheet":
		var options []SheetOption
		if step.Position != nil {
			options = append(options, AtPosition(*step.Position))
		}
		if step.State != "" {
			options = append(options, WithSheetState(step.State))
		}
		options = append(options, step.sheetOptions()...)
		return writer.AddSheet(step.Name, options...)
	}
	return fmt.Errorf("unknown step %q", step.Call)
}

func runConformanceCase(testCase conformanceCase) ([]byte, Result, error) {
	var output bytes.Buffer
	options := testCase.Options.toOptions()
	if len(testCase.Steps) == 1 && testCase.Steps[0].Call == "convert" {
		err := Convert(&output, *testCase.Steps[0].HTML, options)
		return output.Bytes(), Result{}, err
	}
	writer, err := NewWriter(&output, options)
	if err != nil {
		return nil, Result{}, err
	}
	for _, step := range testCase.Steps {
		if err := runConformanceStep(writer, step); err != nil {
			return nil, Result{}, err
		}
	}
	result, err := writer.Close()
	return output.Bytes(), result, err
}

func unzipParts(t *testing.T, content []byte) map[string][]byte {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	parts := make(map[string][]byte)
	for _, file := range archive.File {
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		parts[file.Name], err = io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	return parts
}

func readExpectedParts(t *testing.T, directory string) map[string][]byte {
	t.Helper()
	parts := make(map[string][]byte)
	err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(directory, path)
		if err != nil {
			return err
		}
		parts[filepath.ToSlash(relative)], err = os.ReadFile(path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return parts
}

func sortedKeys(parts map[string][]byte) []string {
	keys := make([]string, 0, len(parts))
	for key := range parts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func firstDifference(want, got []byte) int {
	for index := range min(len(want), len(got)) {
		if want[index] != got[index] {
			return index
		}
	}
	return min(len(want), len(got))
}

func excerpt(content []byte, at int) string {
	start := max(0, at-80)
	end := min(len(content), at+80)
	return string(content[start:end])
}

func comparePart(t *testing.T, name string, want, got []byte) {
	t.Helper()
	if bytes.Equal(want, got) {
		return
	}
	at := firstDifference(want, got)
	t.Errorf("%s differs at byte %d\nwant: %s\ngot:  %s", name, at, excerpt(want, at), excerpt(got, at))
}

func TestConformance(t *testing.T) {
	cases := append(loadConformanceCases(t), loadConformanceImageCases(t)...)
	cases = append(cases, loadConformanceChartCases(t)...)
	cases = append(cases, loadConformanceWidthCases(t)...)
	cases = append(cases, loadConformanceHTMLCases(t)...)
	for _, testCase := range cases {
		t.Run(testCase.Name, func(t *testing.T) {
			content, result, err := runConformanceCase(testCase)
			if testCase.Error != "" {
				if checkErr := checkConformanceError(testCase, err); checkErr != nil {
					t.Fatal(checkErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			wantResult, found := readConformanceResult(t, testCase.Name)
			if result.Images != wantResult.Images || result.SkippedImages != wantResult.SkippedImages {
				t.Fatalf("images %d skipped %d, want images %d skipped %d (result file found: %t)", result.Images, result.SkippedImages, wantResult.Images, wantResult.SkippedImages, found)
			}
			want := readExpectedParts(t, filepath.Join("testdata", "conformance", testCase.Name))
			got := unzipParts(t, content)
			if wantNames, gotNames := sortedKeys(want), sortedKeys(got); strings.Join(wantNames, ",") != strings.Join(gotNames, ",") {
				t.Fatalf("parts differ\nwant: %v\ngot:  %v", wantNames, gotNames)
			}
			for _, name := range sortedKeys(want) {
				comparePart(t, name, want[name], got[name])
			}
		})
	}
}
