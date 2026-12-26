package xlsx

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

const sheetRulesFolder = "testdata/sheet-rules"

type rulesStyle struct {
	Color           string `json:"color"`
	BackgroundColor string `json:"backgroundColor"`
	FontWeight      string `json:"fontWeight"`
	Italic          *bool  `json:"italic"`
	Underline       *bool  `json:"underline"`
	Strike          *bool  `json:"strike"`
	Locked          *bool  `json:"locked"`
}

type rulesPoint struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
	Color string          `json:"color"`
}

type rulesFormat struct {
	Type       string          `json:"type"`
	Range      json.RawMessage `json:"range"`
	Operator   string          `json:"operator"`
	Value      json.RawMessage `json:"value"`
	Value2     json.RawMessage `json:"value2"`
	Style      *rulesStyle     `json:"style"`
	StopIfTrue bool            `json:"stopIfTrue"`
	Min        *rulesPoint     `json:"min"`
	Mid        *rulesPoint     `json:"mid"`
	Max        *rulesPoint     `json:"max"`
	Color      string          `json:"color"`
}

type rulesLayout struct {
	Protection         json.RawMessage `json:"protection"`
	ConditionalFormats []rulesFormat   `json:"conditionalFormats"`
	Columns            []*struct {
		Width         float64 `json:"width"`
		Wrap          *bool   `json:"wrap"`
		VerticalAlign string  `json:"verticalAlign"`
		Locked        *bool   `json:"locked"`
	} `json:"columns"`
	AutoFilter bool `json:"autoFilter"`
	FreezeRows int  `json:"freezeRows"`
}

type rulesOptions struct {
	rulesLayout
	SheetName     string        `json:"sheetName"`
	DateTimeZone  string        `json:"dateTimeZone"`
	MaxRows       int           `json:"maxRows"`
	SheetOverflow SheetOverflow `json:"sheetOverflow"`
}

type rulesCell struct {
	Value   json.RawMessage `json:"value"`
	Style   *rulesStyle     `json:"style"`
	Colspan int             `json:"colspan"`
	Rowspan int             `json:"rowspan"`
	Formula string          `json:"formula"`
	Link    string          `json:"link"`
	List    []string        `json:"list"`
}

type rulesRow struct {
	Cells    []rulesCell `json:"cells"`
	SkipRows int         `json:"skipRows"`
}

type rulesStep struct {
	rulesLayout
	Call          string           `json:"call"`
	Name          string           `json:"name"`
	Position      *int             `json:"position"`
	HTML          string           `json:"html"`
	Input         string           `json:"input"`
	Cell          string           `json:"cell"`
	Rows          []rulesRow       `json:"rows"`
	Objects       []map[string]any `json:"objects"`
	ObjectColumns []struct {
		Key    string      `json:"key"`
		Format string      `json:"format"`
		Style  *rulesStyle `json:"style"`
	} `json:"objectColumns"`
}

type rulesCase struct {
	Name    string       `json:"name"`
	Options rulesOptions `json:"options"`
	Steps   []rulesStep  `json:"steps"`
}

var repeatedOnes = regexp.MustCompile(`@ones:(\d+)`)

func expandOnes(text string) string {
	return repeatedOnes.ReplaceAllStringFunc(text, func(found string) string {
		count, _ := strconv.Atoi(strings.TrimPrefix(found, "@ones:"))
		return strings.Repeat("1", count)
	})
}

func rulesLock(locked *bool) Lock {
	switch {
	case locked == nil:
		return LockDefault
	case *locked:
		return LockOn
	}
	return LockOff
}

func rulesValue(t testing.TB, raw json.RawMessage) Value {
	t.Helper()
	var decoded any
	if len(raw) > 0 {
		mustWrite(t, json.Unmarshal(raw, &decoded))
	}
	switch value := decoded.(type) {
	case nil:
		return Empty()
	case bool:
		return Bool(value)
	case float64:
		return Number(value)
	case string:
		return Text(expandOnes(value))
	case map[string]any:
		if text, found := value["formula"].(string); found {
			formula := Formula(expandOnes(text))
			if result, given := value["result"].(float64); given {
				formula = formula.WithResult(Number(result))
			}
			return formula.Value()
		}
		if text, found := value["date"].(string); found {
			moment, err := time.Parse(time.RFC3339, text)
			mustWrite(t, err)
			return Date(moment)
		}
	}
	t.Fatalf("unsupported value %s", raw)
	return Value{}
}

func rulesScalePoint(t testing.TB, point *rulesPoint) ScalePoint {
	t.Helper()
	value := rulesValue(t, point.Value)
	switch point.Type {
	case "num":
		if value.kind == ValueDate {
			return ScaleDate(value.moment, point.Color)
		}
		return ScaleNumber(value.number, point.Color)
	case "percent":
		return ScalePercent(value.number, point.Color)
	case "percentile":
		return ScalePercentile(value.number, point.Color)
	case "formula":
		return ScaleFormula(value.detail.formula.Formula, point.Color)
	}
	return ScalePoint{kind: point.Type, value: value, color: point.Color}
}

func rulesConditionalStyle(style *rulesStyle) ConditionalStyle {
	result := ConditionalStyle{Color: style.Color, BackgroundColor: style.BackgroundColor, FontWeight: style.FontWeight}
	if style.Italic != nil {
		result.Italic = ItalicOff
		if *style.Italic {
			result.Italic = ItalicOn
		}
	}
	if style.Underline != nil {
		result.Underline = UnderlineOff
		if *style.Underline {
			result.Underline = UnderlineOn
		}
	}
	if style.Strike != nil {
		result.Strike = StrikeOff
		if *style.Strike {
			result.Strike = StrikeOn
		}
	}
	return result
}

func rulesRanges(t testing.TB, raw json.RawMessage) []string {
	t.Helper()
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}
	}
	var many []string
	mustWrite(t, json.Unmarshal(raw, &many))
	return many
}

func rulesFormats(t testing.TB, formats []rulesFormat) []ConditionalFormat {
	t.Helper()
	if formats == nil {
		return nil
	}
	result := make([]ConditionalFormat, 0, len(formats))
	for _, given := range formats {
		ranges := rulesRanges(t, given.Range)
		var format ConditionalFormat
		switch given.Type {
		case formatCellValue:
			values := []Value{rulesValue(t, given.Value)}
			if len(given.Value2) > 0 {
				values = append(values, rulesValue(t, given.Value2))
			}
			format = CellValueFormat(ranges[0], ConditionalOperator(given.Operator), values...)
		case formatColorScale:
			var points []ScalePoint
			for _, point := range []*rulesPoint{given.Min, given.Mid, given.Max} {
				if point != nil {
					points = append(points, rulesScalePoint(t, point))
				}
			}
			format = ColorScaleFormat(ranges[0], points...)
		case formatDataBar:
			format = DataBarFormat(ranges[0], given.Color)
		default:
			format = ConditionalFormat{kind: given.Type, ranges: ranges}
		}
		format = format.WithMoreRanges(ranges[1:]...)
		if given.Style != nil {
			format = format.WithStyle(rulesConditionalStyle(given.Style))
		}
		if given.StopIfTrue {
			format = format.WithStopIfTrue()
		}
		result = append(result, format)
	}
	return result
}

func (l rulesLayout) protection(t testing.TB) (*SheetProtection, bool) {
	t.Helper()
	switch string(l.Protection) {
	case "":
		return nil, false
	case "false":
		return nil, true
	case "true":
		return &SheetProtection{}, true
	}
	var given struct {
		Password string          `json:"password"`
		Allow    map[string]bool `json:"allow"`
	}
	mustWrite(t, json.Unmarshal(l.Protection, &given))
	protection := &SheetProtection{Password: given.Password}
	targets := map[string]*bool{
		"formatCells": &protection.AllowFormatCells, "formatColumns": &protection.AllowFormatColumns, "formatRows": &protection.AllowFormatRows,
		"insertColumns": &protection.AllowInsertColumns, "insertRows": &protection.AllowInsertRows, "insertHyperlinks": &protection.AllowInsertHyperlinks,
		"deleteColumns": &protection.AllowDeleteColumns, "deleteRows": &protection.AllowDeleteRows, "sort": &protection.AllowSort,
		"autoFilter": &protection.AllowAutoFilter, "pivotTables": &protection.AllowPivotTables, "editObjects": &protection.AllowEditObjects,
		"editScenarios": &protection.AllowEditScenarios,
	}
	for name, allowed := range given.Allow {
		switch name {
		case "selectLockedCells":
			protection.DenySelectLockedCells = !allowed
		case "selectUnlockedCells":
			protection.DenySelectUnlockedCells = !allowed
		default:
			*targets[name] = allowed
		}
	}
	return protection, true
}

func (l rulesLayout) columns() []Column {
	if l.Columns == nil {
		return nil
	}
	columns := make([]Column, len(l.Columns))
	for index, column := range l.Columns {
		if column == nil {
			continue
		}
		columns[index] = Column{Width: column.Width, VerticalAlign: column.VerticalAlign, Locked: rulesLock(column.Locked)}
		if column.Wrap != nil {
			columns[index].Wrap = WrapOff
			if *column.Wrap {
				columns[index].Wrap = WrapOn
			}
		}
	}
	return columns
}

func (o rulesOptions) toOptions(t testing.TB) Options {
	t.Helper()
	protection, _ := o.protection(t)
	options := Options{
		SheetName: o.SheetName, Columns: o.columns(), AutoFilter: o.AutoFilter, FreezeRows: o.FreezeRows, MaxRows: o.MaxRows,
		Protection: protection, ConditionalFormats: rulesFormats(t, o.ConditionalFormats), random: &fixedRandom{},
	}
	if o.DateTimeZone == "utc" {
		options.Location = time.UTC
	}
	return options
}

func (s rulesStep) sheetOptions(t testing.TB) []SheetOption {
	t.Helper()
	var options []SheetOption
	if s.Position != nil {
		options = append(options, AtPosition(*s.Position))
	}
	if s.Columns != nil {
		options = append(options, WithColumns(s.columns()...))
	}
	if protection, given := s.protection(t); protection != nil {
		options = append(options, WithProtection(*protection))
	} else if given {
		options = append(options, WithoutProtection())
	}
	if s.ConditionalFormats != nil {
		options = append(options, WithConditionalFormats(rulesFormats(t, s.ConditionalFormats)...))
	}
	return options
}

func rulesStyleOf(style *rulesStyle) Style {
	if style == nil {
		return Style{}
	}
	return Style{Locked: rulesLock(style.Locked)}
}

func (s rulesStep) goRows(t testing.TB) []Row {
	t.Helper()
	rows := make([]Row, 0, len(s.Rows))
	for _, given := range s.Rows {
		row := Row{SkipRows: given.SkipRows}
		for _, cell := range given.Cells {
			row.Cells = append(row.Cells, Cell{
				Value: rulesValue(t, cell.Value), Style: rulesStyleOf(cell.Style), Colspan: cell.Colspan, Rowspan: cell.Rowspan,
				Formula: cell.Formula, Link: cell.Link, List: cell.List,
			})
		}
		rows = append(rows, row)
	}
	return rows
}

func runRulesStep(t testing.TB, writer *Writer, step rulesStep) error {
	t.Helper()
	switch step.Call {
	case "header":
		if step.HTML != "" {
			return writer.WriteHeader(step.HTML)
		}
		return writer.WriteHeaderRows(step.goRows(t))
	case "chunk":
		return writer.WriteChunk(step.HTML)
	case "rows":
		return writer.WriteRows(step.goRows(t))
	case "objects":
		var columns []ObjectColumn
		for _, column := range step.ObjectColumns {
			columns = append(columns, ObjectColumn{Key: column.Key, Format: column.Format, Style: rulesStyleOf(column.Style)})
		}
		return writer.WriteObjects(step.Objects, columns...)
	case "addImage":
		return writer.AddImage(ImageBytes(buildOnePixelPNG(t)), step.Cell)
	case "addSheet":
		return writer.AddSheet(step.Name, step.sheetOptions(t)...)
	}
	t.Fatalf("unknown step %q", step.Call)
	return nil
}

func buildOnePixelPNG(t testing.TB) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	mustWrite(t, err)
	return data
}

func runRulesCase(t testing.TB, testCase rulesCase) []byte {
	t.Helper()
	options := testCase.Options.toOptions(t)
	var output bytes.Buffer
	var err error
	call := ""
	if len(testCase.Steps) > 0 {
		call = testCase.Steps[0].Call
	}
	switch call {
	case "csv":
		_, err = CSVToXlsx(strings.NewReader(testCase.Steps[0].Input), &output, CSVToXlsxOptions{Writer: options, SheetOverflow: testCase.Options.SheetOverflow})
	case "json":
		_, err = JSONToXlsx(strings.NewReader(testCase.Steps[0].Input), &output, JSONToXlsxOptions{Writer: options, SheetOverflow: testCase.Options.SheetOverflow})
	case "xls":
		_, err = XlsToXlsx(strings.NewReader(testCase.Steps[0].Input), &output, XlsToXlsxOptions{Writer: options, SheetOverflow: testCase.Options.SheetOverflow})
	default:
		writer, createErr := NewWriter(&output, options)
		mustWrite(t, createErr)
		for _, step := range testCase.Steps {
			mustWrite(t, runRulesStep(t, writer, step))
		}
		_, err = writer.Close()
	}
	mustWrite(t, err)
	return output.Bytes()
}

func readRulesJSON(t *testing.T, name string, target any) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(sheetRulesFolder, name))
	mustWrite(t, err)
	mustWrite(t, json.Unmarshal(raw, target))
}

func TestSheetRulesGiveThePartsOfTheNpmPackage(t *testing.T) {
	var cases []rulesCase
	readRulesJSON(t, "cases.json", &cases)
	if len(cases) < 37 {
		t.Fatalf("only %d cases", len(cases))
	}
	for _, testCase := range cases {
		t.Run(testCase.Name, func(t *testing.T) {
			want := readExpectedParts(t, filepath.Join(sheetRulesFolder, testCase.Name))
			got := unzipParts(t, runRulesCase(t, testCase))
			if wantNames, gotNames := sortedKeys(want), sortedKeys(got); strings.Join(wantNames, ",") != strings.Join(gotNames, ",") {
				t.Fatalf("parts differ\nwant: %v\ngot:  %v", wantNames, gotNames)
			}
			for _, name := range sortedKeys(want) {
				comparePart(t, name, want[name], got[name])
			}
		})
	}
}

func TestABadRuleGivesTheMessageOfTheNpmPackage(t *testing.T) {
	var cases []struct {
		Options rulesOptions `json:"options"`
		Message string       `json:"message"`
	}
	readRulesJSON(t, "errors.json", &cases)
	if len(cases) < 54 {
		t.Fatalf("only %d cases", len(cases))
	}
	for index, testCase := range cases {
		_, err := NewWriter(&bytes.Buffer{}, testCase.Options.toOptions(t))
		if err == nil || err.Error() != "xlsx: "+testCase.Message {
			t.Errorf("case %d: got %v, want %q", index, err, testCase.Message)
		}
	}
}
