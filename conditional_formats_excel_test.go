package xlsx

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	excelRed    = "#FF0000"
	excelGreen  = "#00B050"
	excelBlue   = "#0070C0"
	excelYellow = "#FFFF00"
	excelWhite  = "#FFFFFF"
	excelNone   = "none"
)

type expectedPoint struct {
	Type  string `json:"type"`
	Value string `json:"value,omitempty"`
	Color string `json:"color"`
}

type expectedRule struct {
	Type       string          `json:"type"`
	Range      string          `json:"range"`
	Operator   string          `json:"operator,omitempty"`
	Formula1   string          `json:"formula1,omitempty"`
	Formula2   string          `json:"formula2,omitempty"`
	StopIfTrue bool            `json:"stopIfTrue,omitempty"`
	Points     []expectedPoint `json:"points,omitempty"`
	Color      string          `json:"color,omitempty"`
}

type expectedCell struct {
	Address   string `json:"address"`
	Fill      string `json:"fill,omitempty"`
	Font      string `json:"font,omitempty"`
	Bold      *bool  `json:"bold,omitempty"`
	Italic    *bool  `json:"italic,omitempty"`
	Underline *bool  `json:"underline,omitempty"`
	Strike    *bool  `json:"strike,omitempty"`
}

type expectedSheet struct {
	Name  string         `json:"name"`
	Rules []expectedRule `json:"rules"`
	Cells []expectedCell `json:"cells"`
}

type formatFixture struct {
	File         string          `json:"file"`
	Password     string          `json:"password,omitempty"`
	ExcelRefuses bool            `json:"excelRefuses,omitempty"`
	Sheets       []expectedSheet `json:"sheets"`
}

type formatFixtures struct {
	t      *testing.T
	folder string
	list   []formatFixture
}

func (f *formatFixtures) make(file string, options Options, rows []Row, rules []expectedRule, cells []expectedCell) []byte {
	f.t.Helper()
	data := writtenWorkbook(f.t, options, func(writer *Writer) error {
		if len(rows) == 0 {
			return nil
		}
		return writer.WriteRows(rows)
	})
	f.save(file, data)
	if rules == nil {
		rules = []expectedRule{}
	}
	if cells == nil {
		cells = []expectedCell{}
	}
	f.list = append(f.list, formatFixture{File: file, Password: options.Password, Sheets: []expectedSheet{{Name: "Sheet1", Rules: rules, Cells: cells}}})
	return data
}

func (f *formatFixtures) save(file string, data []byte) {
	f.t.Helper()
	mustWrite(f.t, os.WriteFile(filepath.Join(f.folder, file), data, 0o644))
}

func (f *formatFixtures) refused(source []byte, file, old, replacement string) {
	f.t.Helper()
	f.save(file, tplEdited(f.t, source, map[string][][2]string{"xl/worksheets/sheet1.xml": {{old, replacement}}}))
	f.list = append(f.list, formatFixture{File: file, ExcelRefuses: true, Sheets: []expectedSheet{}})
}

func plainRow(values ...Value) Row {
	row := Row{}
	for _, value := range values {
		row.Cells = append(row.Cells, Cell{Value: value})
	}
	return row
}

func numberRow(values ...float64) Row {
	row := Row{}
	for _, value := range values {
		row.Cells = append(row.Cells, Cell{Value: Number(value)})
	}
	return row
}

func excelDay(day int) time.Time {
	return time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC)
}

func excelSerial(day int) string {
	return fmt.Sprint(46022 + day)
}

func excelColumn(column int) string {
	return string(appendColumnName(nil, column))
}

type operatorKind struct {
	name     string
	cells    [4]Value
	order    [4]float64
	values   [2]Value
	bounds   [2]float64
	formulas [2]string
}

func operatorKinds() []operatorKind {
	texts := [4]float64{1, 3, 5, 7}
	numbers := [4]float64{-1, 5, 7, 9}
	days := [4]float64{1, 5, 7, 9}
	words := func(second string) [4]Value { return [4]Value{Text("a"), Text(second), Text("e"), Text("g")} }
	return []operatorKind{
		{"number", [4]Value{Number(-1), Number(5), Number(7), Number(9)}, numbers, [2]Value{Number(5), Number(7)}, [2]float64{5, 7}, [2]string{"=5", "=7"}},
		{"text", words("c"), texts, [2]Value{Text("c"), Text("e")}, [2]float64{3, 5}, [2]string{`="c"`, `="e"`}},
		{"quotes", words(`c "x" & <y>`), texts, [2]Value{Text(`c "x" & <y>`), Text("e")}, [2]float64{3, 5}, [2]string{`="c ""x"" & <y>"`, `="e"`}},
		{"boolean", [4]Value{Bool(false), Bool(true), Bool(true), Bool(false)}, [4]float64{0, 1, 1, 0}, [2]Value{Bool(true), Bool(true)}, [2]float64{1, 1}, [2]string{"=TRUE", "=TRUE"}},
		{"date", [4]Value{Date(excelDay(1)), Date(excelDay(5)), Date(excelDay(7)), Date(excelDay(9))}, days, [2]Value{Date(excelDay(5)), Date(excelDay(7))}, [2]float64{5, 7}, [2]string{"=" + excelSerial(5), "=" + excelSerial(7)}},
		{"formula", [4]Value{Number(1), Number(5), Number(7), Number(9)}, days, [2]Value{Formula("=$BA$1").Value(), Formula("$BB$1").Value()}, [2]float64{5, 7}, [2]string{"=$BA$1", "=$BB$1"}},
	}
}

func operatorMatches(operator ConditionalOperator, cell, first, second float64) bool {
	switch operator {
	case OperatorLessThan:
		return cell < first
	case OperatorLessThanOrEqual:
		return cell <= first
	case OperatorEqual:
		return cell == first
	case OperatorNotEqual:
		return cell != first
	case OperatorGreaterThanOrEqual:
		return cell >= first
	case OperatorGreaterThan:
		return cell > first
	case OperatorBetween:
		return cell >= first && cell <= second
	}
	return cell < first || cell > second
}

func (f *formatFixtures) operators() {
	operators := []ConditionalOperator{OperatorLessThan, OperatorLessThanOrEqual, OperatorEqual, OperatorNotEqual,
		OperatorGreaterThanOrEqual, OperatorGreaterThan, OperatorBetween, OperatorNotBetween}
	var formats []ConditionalFormat
	var rules []expectedRule
	var cells []expectedCell
	rows := make([]Row, 5)
	column := 0
	for _, kind := range operatorKinds() {
		for _, operator := range operators {
			letter := excelColumn(column)
			values := kind.values[:1]
			rule := expectedRule{Type: formatCellValue, Range: letter + "2:" + letter + "5", Operator: string(operator), Formula1: kind.formulas[0]}
			if operator == OperatorBetween || operator == OperatorNotBetween {
				values, rule.Formula2 = kind.values[:], kind.formulas[1]
			}
			formats = append(formats, CellValueFormat(letter+"2:"+letter, operator, values...).WithStyle(redStyle))
			rules = append(rules, rule)
			rows[0].Cells = append(rows[0].Cells, Cell{Value: Text(kind.name + " " + string(operator))})
			for index := range 4 {
				rows[index+1].Cells = append(rows[index+1].Cells, Cell{Value: kind.cells[index]})
				fill := excelNone
				if operatorMatches(operator, kind.order[index], kind.bounds[0], kind.bounds[1]) {
					fill = excelRed
				}
				cells = append(cells, expectedCell{Address: fmt.Sprintf("%s%d", letter, index+2), Fill: fill})
			}
			column++
		}
	}
	for len(rows[0].Cells) < 52 {
		rows[0].Cells = append(rows[0].Cells, Cell{})
	}
	rows[0].Cells = append(rows[0].Cells, Cell{Value: Number(5)}, Cell{Value: Number(7)})
	f.make("operators.xlsx", Options{ConditionalFormats: formats, Location: time.UTC}, rows, rules, cells)
}

func (f *formatFixtures) scales() {
	const low, high, middle, bar = "#F8696B", "#63BE7B", "#FFEB84", "#638EC6"
	var rows []Row
	for index := range 3 {
		number := Number(float64(index * 50))
		last := Empty()
		if index == 0 {
			last = Number(50)
		}
		rows = append(rows, plainRow(number, number, Number(float64(index+1)), number, number, Date(excelDay(1+index)), number, last))
	}
	var cells []expectedCell
	for _, letter := range []string{"A", "B", "C", "D", "E", "F"} {
		cells = append(cells, expectedCell{Address: letter + "1", Fill: low}, expectedCell{Address: letter + "3", Fill: high})
		if letter != "A" && letter != "F" {
			cells = append(cells, expectedCell{Address: letter + "2", Fill: middle})
		}
	}
	three := func(letter string, point ScalePoint) ConditionalFormat {
		return ColorScaleFormat(letter+"1:"+letter, ScaleMin(low), point, ScaleMax(high))
	}
	scale := func(letter string, points ...expectedPoint) expectedRule {
		return expectedRule{Type: formatColorScale, Range: letter + "1:" + letter + "3", Points: points}
	}
	around := func(kind, value string) []expectedPoint {
		return []expectedPoint{{Type: "min", Color: low}, {Type: kind, Value: value, Color: middle}, {Type: "max", Color: high}}
	}
	formats := []ConditionalFormat{
		ColorScaleFormat("A1:A", ScaleMin(low), ScaleMax(high)),
		three("B", ScaleNumber(50, middle)),
		three("C", ScalePercentile(50, middle)),
		three("D", ScalePercent(50, middle)),
		three("E", ScaleFormula("$H$1", middle)),
		ColorScaleFormat("F1:F", ScaleDate(excelDay(1), low), ScaleDate(excelDay(3), high)),
		DataBarFormat("G1:G", bar),
	}
	rules := []expectedRule{
		scale("A", expectedPoint{Type: "min", Color: low}, expectedPoint{Type: "max", Color: high}),
		scale("B", around("num", "50")...),
		scale("C", around("percentile", "50")...),
		scale("D", around("percent", "50")...),
		scale("E", around("formula", "=$H$1")...),
		scale("F", expectedPoint{Type: "num", Value: excelSerial(1), Color: low}, expectedPoint{Type: "num", Value: excelSerial(3), Color: high}),
		{Type: formatDataBar, Range: "G1:G3", Color: bar},
	}
	f.make("scales.xlsx", Options{ConditionalFormats: formats, Location: time.UTC}, rows, rules, cells)
}

func (f *formatFixtures) styles() {
	yes, no := true, false
	formats := []ConditionalFormat{
		CellValueFormat("A1:A1", OperatorEqual, Number(1)).WithStyle(ConditionalStyle{Color: "#9C0006", BackgroundColor: "#FFC7CE", FontWeight: "bold", Italic: ItalicOn, Underline: UnderlineOn, Strike: StrikeOn}),
		CellValueFormat("B1:B1", OperatorEqual, Number(1)).WithStyle(ConditionalStyle{Color: "00F"}),
		CellValueFormat("C1:C1", OperatorEqual, Number(1)).WithStyle(ConditionalStyle{FontWeight: "normal", Italic: ItalicOff, Underline: UnderlineOff, Strike: StrikeOff, BackgroundColor: excelYellow}),
	}
	rows := []Row{{Cells: []Cell{{Value: Number(1)}, {Value: Number(1)}, {Value: Number(1), Style: Style{FontWeight: "bold", Underline: UnderlineOn}}}}}
	var rules []expectedRule
	for _, address := range []string{"A1", "B1", "C1"} {
		rules = append(rules, expectedRule{Type: formatCellValue, Range: address, Operator: "equal", Formula1: "=1"})
	}
	f.make("styles.xlsx", Options{ConditionalFormats: formats}, rows, rules, []expectedCell{
		{Address: "A1", Fill: "#FFC7CE", Font: "#9C0006", Bold: &yes, Italic: &yes, Underline: &yes, Strike: &yes},
		{Address: "B1", Fill: excelNone, Font: "#0000FF", Bold: &no},
		{Address: "C1", Fill: excelYellow, Bold: &no, Underline: &no},
	})
}

func above(rangeText string, limit float64, style ConditionalStyle) ConditionalFormat {
	return CellValueFormat(rangeText, OperatorGreaterThan, Number(limit)).WithStyle(style)
}

func expectedAbove(rangeText, formula string) expectedRule {
	return expectedRule{Type: formatCellValue, Range: rangeText, Operator: "greaterThan", Formula1: formula}
}

func (f *formatFixtures) priorities() {
	blue := ConditionalStyle{Color: excelBlue}
	stop := func(rule expectedRule) expectedRule {
		rule.StopIfTrue = true
		return rule
	}
	formats := []ConditionalFormat{
		above("A1:A1", 0, redStyle),
		above("A1:A1", 0, ConditionalStyle{BackgroundColor: excelGreen, Color: excelWhite}),
		above("B1:B1", 0, blue).WithStopIfTrue(),
		above("B1:B1", 0, ConditionalStyle{BackgroundColor: excelYellow}),
		above("C1:C1", 0, blue),
		above("C1:C1", 0, ConditionalStyle{BackgroundColor: excelGreen}),
		above("D1:D3", 2, blue).WithStopIfTrue(),
		ColorScaleFormat("D1:D3", ScaleMin(excelRed), ScaleMax(excelGreen)),
	}
	rows := []Row{numberRow(1, 1, 1, 1), plainRow(Empty(), Empty(), Empty(), Number(2)), plainRow(Empty(), Empty(), Empty(), Number(3))}
	rules := []expectedRule{
		expectedAbove("A1", "=0"), expectedAbove("A1", "=0"), stop(expectedAbove("B1", "=0")), expectedAbove("B1", "=0"),
		expectedAbove("C1", "=0"), expectedAbove("C1", "=0"), stop(expectedAbove("D1:D3", "=2")),
		{Type: formatColorScale, Range: "D1:D3", Points: []expectedPoint{{Type: "min", Color: excelRed}, {Type: "max", Color: excelGreen}}},
	}
	f.make("priorities.xlsx", Options{ConditionalFormats: formats}, rows, rules, []expectedCell{
		{Address: "A1", Fill: excelRed, Font: excelWhite},
		{Address: "B1", Fill: excelNone, Font: excelBlue},
		{Address: "C1", Fill: excelGreen, Font: excelBlue},
		{Address: "D1", Fill: excelRed}, {Address: "D3", Fill: excelNone, Font: excelBlue},
	})
}

func (f *formatFixtures) openRanges() {
	rule := func(ranges ...string) ConditionalFormat {
		return above(ranges[0], 0, redStyle).WithMoreRanges(ranges[1:]...)
	}
	rows := []Row{numberRow(1, 1, 1, 1, 1, 1, 1), numberRow(1, 1, 1, 1, 1, 1, 2), numberRow(1, 1, 1, 1, 1, 1, 3), numberRow(1, 1, 1, 1, 1, 1, 4)}
	f.make("open-ranges.xlsx", Options{ConditionalFormats: []ConditionalFormat{rule("A2:B"), rule("C5:C", "D1:D", "F1:F20"), rule("E9:E"), DataBarFormat("G3:G", excelBlue)}}, rows,
		[]expectedRule{expectedAbove("A2:B4", "=0"), expectedAbove("D1:D4,F1:F20", "=0"), {Type: formatDataBar, Range: "G3:G4", Color: excelBlue}},
		[]expectedCell{{Address: "A1", Fill: excelNone}, {Address: "A2", Fill: excelRed}, {Address: "B4", Fill: excelRed}, {Address: "C1", Fill: excelNone}, {Address: "D4", Fill: excelRed}, {Address: "E1", Fill: excelNone}})
	f.make("one-row.xlsx", Options{ConditionalFormats: []ConditionalFormat{rule("A1:A"), rule("A2:A")}}, []Row{numberRow(1)},
		[]expectedRule{expectedAbove("A1", "=0")}, []expectedCell{{Address: "A1", Fill: excelRed}})
	f.make("empty.xlsx", Options{ConditionalFormats: []ConditionalFormat{rule("A1:A"), DataBarFormat("B1:B", excelBlue)}}, nil, nil, nil)
}

func (f *formatFixtures) relative() {
	var rows []Row
	for number := 1; number <= 12; number++ {
		var values []float64
		for column := range 8 {
			values = append(values, float64(number*100+column))
		}
		rows = append(rows, numberRow(values...))
	}
	rows[1] = numberRow(200, 201, 7, 203, 204, 205, 7)
	rows[9] = numberRow(8, 901, 902, 903, 8)
	format := CellValueFormat("C2:C4", OperatorEqual, Formula("E2").Value()).WithStyle(redStyle).WithMoreRanges("A10:A12")
	f.make("relative.xlsx", Options{ConditionalFormats: []ConditionalFormat{format}}, rows,
		[]expectedRule{{Type: formatCellValue, Range: "C2:C4,A10:A12", Operator: "equal"}},
		[]expectedCell{{Address: "C2", Fill: excelRed}, {Address: "A10", Fill: excelRed}, {Address: "C3", Fill: excelNone}})
}

func longFormula(length int) string {
	texts := make([]string, 30)
	for index := range texts {
		texts[index] = `"` + strings.Repeat("a", 250) + `"`
	}
	formula := "LEN(" + strings.Join(texts, "&") + ")>0"
	return formula[:len(formula)-2] + strings.Repeat(" ", length-len(formula)) + ">0"
}

func (f *formatFixtures) texts() {
	long := strings.Repeat("b", 255)
	values := []string{long, strings.Repeat(`"`, 255), `<a> & "b"`, "tab\there", "line\nbreak", "con\u0001trol", "_x0041_"}
	var formats []ConditionalFormat
	var rules []expectedRule
	var cells []expectedCell
	var row []Value
	for index, value := range values {
		address := excelColumn(index) + "1"
		formats = append(formats, redRule(address+":"+address, Text(value)))
		rules = append(rules, expectedRule{Type: formatCellValue, Range: address, Operator: "equal"})
		cells = append(cells, expectedCell{Address: address, Fill: excelRed})
		row = append(row, Text(value))
	}
	texts := f.make("texts.xlsx", Options{ConditionalFormats: formats}, []Row{plainRow(row...)}, rules, cells)
	format := CellValueFormat("A1:A1", OperatorNotEqual, Formula(longFormula(8192)).Value()).WithStyle(redStyle)
	formula := f.make("formula-8192.xlsx", Options{ConditionalFormats: []ConditionalFormat{format}}, []Row{numberRow(5)},
		[]expectedRule{{Type: formatCellValue, Range: "A1", Operator: "notEqual"}}, []expectedCell{{Address: "A1", Fill: excelRed}})
	f.refused(formula, "refused-formula-8193.xlsx", "&gt;0</formula>", " &gt;0</formula>")
	f.refused(texts, "refused-text-256.xlsx", "&quot;"+long+"&quot;", "&quot;"+long+"b&quot;")
}

func (f *formatFixtures) combined() {
	rows := []Row{
		plainRow(Text("n"), Text("list")),
		{Cells: []Cell{{Value: Number(1)}, {Value: Text("x"), List: []string{"x", "y"}}}},
		{Cells: []Cell{{Value: Number(2), Colspan: 2}}},
		{Cells: []Cell{{Value: Text("site"), Link: "https://example.com"}}},
	}
	options := Options{Password: "open 123", Protection: &SheetProtection{}, AutoFilter: true,
		ConditionalFormats: []ConditionalFormat{above("A2:A", 1, redStyle)}}
	f.make("combined.xlsx", options, rows, []expectedRule{expectedAbove("A2:A4", "=1")},
		[]expectedCell{{Address: "A2", Fill: excelNone}, {Address: "A3", Fill: excelRed}})
}

func (f *formatFixtures) overflow() {
	const file = "overflow.xlsx"
	target, err := os.Create(filepath.Join(f.folder, file))
	mustWrite(f.t, err)
	defer target.Close()
	_, err = CSVToXlsx(strings.NewReader("n\n1\n2\n3\n4\n5\n"), target, CSVToXlsxOptions{
		Writer:        Options{MaxRows: 3, ConditionalFormats: []ConditionalFormat{above("A2:A", 0, redStyle)}},
		SheetOverflow: OverflowNewSheet,
	})
	mustWrite(f.t, err)
	sheet := func(name string, last int) expectedSheet {
		rangeText := fmt.Sprintf("A2:A%d", last)
		if last == 2 {
			rangeText = "A2"
		}
		return expectedSheet{Name: name, Rules: []expectedRule{expectedAbove(rangeText, "=0")},
			Cells: []expectedCell{{Address: "A1", Fill: excelNone}, {Address: fmt.Sprintf("A%d", last), Fill: excelRed}}}
	}
	f.list = append(f.list, formatFixture{File: file, Sheets: []expectedSheet{sheet("Sheet1", 3), sheet("Sheet1 (2)", 3), sheet("Sheet1 (3)", 2)}})
}

func TestWriteConditionalFormatFixturesForExcel(t *testing.T) {
	folder := os.Getenv("XLSX_CONDITIONAL_FIXTURES")
	if folder == "" {
		t.Skip("set XLSX_CONDITIONAL_FIXTURES to write files to open in Excel")
	}
	mustWrite(t, os.MkdirAll(folder, 0o755))
	fixtures := &formatFixtures{t: t, folder: folder}
	fixtures.operators()
	fixtures.scales()
	fixtures.styles()
	fixtures.priorities()
	fixtures.openRanges()
	fixtures.relative()
	fixtures.texts()
	fixtures.combined()
	fixtures.overflow()
	manifest, err := json.MarshalIndent(fixtures.list, "", "  ")
	mustWrite(t, err)
	mustWrite(t, os.WriteFile(filepath.Join(folder, "manifest.json"), manifest, 0o644))
}
