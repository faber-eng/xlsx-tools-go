package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	formatElementPattern  = regexp.MustCompile(`<conditionalFormatting .*?</conditionalFormatting>`)
	formatSequencePattern = regexp.MustCompile(`<conditionalFormatting sqref="([^"]*)"`)
	redStyle              = ConditionalStyle{BackgroundColor: "#ff0000"}
)

func redRule(rangeText string, value Value) ConditionalFormat {
	return CellValueFormat(rangeText, OperatorEqual, value).WithStyle(redStyle)
}

func twoColorScale(rangeText string) ConditionalFormat {
	return ColorScaleFormat(rangeText, ScaleMin("#f8696b"), ScaleMax("#63be7b"))
}

func formatSequences(t testing.TB, data []byte, part string) []string {
	t.Helper()
	var sequences []string
	for _, match := range formatSequencePattern.FindAllStringSubmatch(tplFileTexts(t, data)[part], -1) {
		sequences = append(sequences, match[1])
	}
	return sequences
}

func repeatedRules(count int) []ConditionalFormat {
	return slices.Repeat([]ConditionalFormat{redRule("A1:A3", Number(1))}, count)
}

func checkFormats(formats ...ConditionalFormat) error {
	_, err := NewWriter(io.Discard, Options{ConditionalFormats: formats})
	return err
}

func assertFormatLimit(t *testing.T, limit int, message string, build func(size int) error) {
	t.Helper()
	for _, size := range []int{limit - 1, limit} {
		if err := build(size); err != nil {
			t.Errorf("size %d: %v", size, err)
		}
	}
	if err := build(limit + 1); err == nil || !strings.Contains(err.Error(), message) {
		t.Errorf("size %d: got %v, want %s", limit+1, err, message)
	}
}

func TestTheLimitsOfOneRule(t *testing.T) {
	assertFormatLimit(t, 1000, "xlsx: A sheet can have 1000 conditional formats at most.", func(size int) error {
		return checkFormats(repeatedRules(size)...)
	})
	assertFormatLimit(t, 64, "Conditional format 1: range must have 1 to 64 ranges", func(size int) error {
		return checkFormats(redRule("A1:A2", Number(1)).WithMoreRanges(slices.Repeat([]string{"A1:A2"}, size-1)...))
	})
	assertFormatLimit(t, 255, "Conditional format 1: the text of value has more than 255 characters", func(size int) error {
		return checkFormats(redRule("A1:A2", Text(strings.Repeat(`"`, size))))
	})
	assertFormatLimit(t, 255, "the text of value2 has more than 255", func(size int) error {
		return checkFormats(CellValueFormat("A1:A2", OperatorBetween, Number(1), Text(strings.Repeat("x", size))).WithStyle(redStyle))
	})
	assertFormatLimit(t, 8192, "Conditional format 1: value.formula has more than 8192 characters", func(size int) error {
		return checkFormats(redRule("A1:A2", Formula("="+strings.Repeat("1", size)).Value()))
	})
	assertFormatLimit(t, 8192, "max.value.formula has more than 8192", func(size int) error {
		return checkFormats(ColorScaleFormat("A1:A2", ScaleMin("#000"), ScaleFormula(strings.Repeat("1", size), "#fff")))
	})
}

func TestTheFormulasAndTextsOfASheetHaveALimit(t *testing.T) {
	rule := redRule("A1:A2", Formula(strings.Repeat("1", 8192)).Value())
	full := slices.Repeat([]ConditionalFormat{rule}, 128)
	mustWrite(t, checkFormats(full...))
	over := append(slices.Clone(full), redRule("A1:A2", Text("x")))
	if err := checkFormats(over...); err == nil || !strings.Contains(err.Error(), "Conditional format 129: the first sheet has more than 1048576 characters") {
		t.Fatalf("got %v", err)
	}
	writer, err := NewWriter(io.Discard, Options{})
	mustWrite(t, err)
	if err := writer.AddSheet("Next", WithConditionalFormats(over...)); err == nil || !strings.Contains(err.Error(), `the sheet "Next" has more than 1048576`) {
		t.Fatalf("got %v", err)
	}
}

func writeRuleSheets(counts []int) error {
	writer, err := NewWriter(io.Discard, Options{Compression: CompressionFast})
	if err != nil {
		return err
	}
	defer writer.Abort(nil)
	for index, count := range counts {
		if err := writer.AddSheet(fmt.Sprintf("s%d", index), WithConditionalFormats(repeatedRules(count)...)); err != nil {
			return err
		}
		if err := oneNumber(writer); err != nil {
			return err
		}
	}
	_, err = writer.Close()
	return err
}

func TestAWorkbookHas10000RulesAtMost(t *testing.T) {
	full := slices.Repeat([]int{1000}, 10)
	mustWrite(t, writeRuleSheets(full))
	err := writeRuleSheets(append(full, 1))
	var limit *WorkbookLimitError
	if !errors.As(err, &limit) || limit.Code != "LIMIT" || err.Error() != "xlsx: A workbook can have 10000 conditional formats at most." {
		t.Fatalf("got %v", err)
	}
}

func TestTheSheetsOfTheOverflowShareTheRulesAndCountThemOneTime(t *testing.T) {
	var rules []ConditionalFormat
	for index := range 1000 {
		rules = append(rules, CellValueFormat("A2:A", OperatorEqual, Int(int64(index))).WithStyle(ConditionalStyle{Color: "#ff0000"}))
	}
	var output bytes.Buffer
	result, err := CSVToXlsx(strings.NewReader("a\n"+strings.Repeat("1\n", 46)), &output, CSVToXlsxOptions{
		Writer:        Options{ConditionalFormats: rules, MaxRows: 5},
		SheetOverflow: OverflowNewSheet,
	})
	mustWrite(t, err)
	if len(result.Sheets) != 12 {
		t.Fatalf("%d sheets", len(result.Sheets))
	}
	for index, sheet := range result.Sheets {
		sequences := formatSequences(t, output.Bytes(), fmt.Sprintf("xl/worksheets/sheet%d.xml", index+1))
		if len(sequences) != 1000 || sequences[999] != fmt.Sprintf("A2:A%d", sheet.Rows) {
			t.Fatalf("sheet %d: %d rules", index+1, len(sequences))
		}
	}
	if !strings.Contains(tplFileTexts(t, output.Bytes())["xl/styles.xml"], `<dxfs count="1">`) {
		t.Fatal("the sheets do not share one dxf")
	}
}

func TestEachSheetOfAnXlsConversionHasTheRulesWithItsLastRow(t *testing.T) {
	source := writtenWorkbook(t, Options{}, func(writer *Writer) error {
		return writer.WriteRows(slices.Repeat([]Row{{Cells: []Cell{{Value: Number(1)}}}}, 7))
	})
	var output bytes.Buffer
	_, err := XlsToXlsx(bytes.NewReader(source), &output, XlsToXlsxOptions{
		NoHeader: true, Writer: Options{ConditionalFormats: []ConditionalFormat{redRule("A1:A", Number(1))}, MaxRows: 4}, SheetOverflow: OverflowNewSheet,
	})
	mustWrite(t, err)
	first := formatSequences(t, output.Bytes(), "xl/worksheets/sheet1.xml")
	second := formatSequences(t, output.Bytes(), "xl/worksheets/sheet2.xml")
	if !slices.Equal(first, []string{"A1:A4"}) || !slices.Equal(second, []string{"A1:A3"}) {
		t.Fatalf("got %v and %v", first, second)
	}
}

func TestARuleThatGoCanStateButExcelCannotHaveIsAnError(t *testing.T) {
	cases := []struct {
		format  ConditionalFormat
		message string
	}{
		{ConditionalFormat{}, `type must be one of "cellValue", "colorScale", "dataBar"`},
		{redRule("A1:A2", Number(math.NaN())), "value must be a finite number"},
		{redRule("A1:A2", Number(math.Inf(-1))), "value must be a finite number"},
		{ColorScaleFormat("A1:A2", ScaleNumber(math.Inf(1), "#000"), ScaleMax("#fff")), "min.value must be a finite number"},
		{ColorScaleFormat("A1:A2", ScalePercentile(math.NaN(), "#000"), ScaleMax("#fff")), "min.value must be a number from 0 to 100"},
		{ColorScaleFormat("A1:A2", ScaleMin("#000")), "a color scale has 2 or 3 points"},
		{ColorScaleFormat("A1:A2", ScaleMin("#000"), ScaleMax("#000"), ScaleMax("#000"), ScaleMax("#000")), "a color scale has 2 or 3 points"},
		{ColorScaleFormat("A1:A2", ScaleMax("#000"), ScaleMin("#000")), `min.type must be one of "num", "percent", "percentile", "formula", "min"`},
		{CellValueFormat("A1:A2", OperatorEqual).WithStyle(redStyle), "value must be a number, a text, a boolean, a Date or { formula }"},
		{CellValueFormat("A1:A2", OperatorEqual, Number(1), Number(2)).WithStyle(redStyle), `only "between" and "notBetween" have value2`},
		{CellValueFormat("A1:A2", OperatorBetween, Number(1), Number(2), Number(3)).WithStyle(redStyle), `"between" and "notBetween" have 2 values`},
		{redRule("A1:A2", Formula("A1").WithArray("A1:A2").Value()), `value has no setting "array". It has "formula".`},
		{CellValueFormat("A1:A2", OperatorEqual, Number(1)).WithStyle(ConditionalStyle{Italic: 3}), "style.italic must be true or false"},
		{CellValueFormat("A1:A2", OperatorEqual, Number(1)).WithStyle(ConditionalStyle{Underline: 3}), "style.underline must be true or false"},
	}
	for index, testCase := range cases {
		err := checkFormats(testCase.format)
		want := "xlsx: Conditional format 1: " + testCase.message
		if err == nil || err.Error() != want {
			t.Errorf("case %d: got %v, want %s", index, err, want)
		}
	}
}

func TestABadRuleDoesNotChangeTheOldFileOfAConversion(t *testing.T) {
	folder := t.TempDir()
	source := filepath.Join(folder, "in.csv")
	old := filepath.Join(folder, "old.xlsx")
	mustWrite(t, os.WriteFile(source, []byte("a\n1\n"), 0o600))
	mustWrite(t, os.WriteFile(old, []byte("old"), 0o600))
	options := Options{ConditionalFormats: []ConditionalFormat{redRule("A1", Number(1))}}
	if _, err := CSVFileToXlsxFile(source, old, CSVToXlsxOptions{Writer: options}); err == nil {
		t.Fatal("no error")
	}
	if content, err := os.ReadFile(old); err != nil || string(content) != "old" {
		t.Fatalf("the old file changed: %q %v", content, err)
	}
}

func TestALaterChangeOfTheRulesHasNoEffect(t *testing.T) {
	ranges := []string{"B1:B2"}
	values := []Value{Number(1)}
	first := CellValueFormat("A1:A2", OperatorEqual, values...).WithStyle(redStyle).WithMoreRanges(ranges...)
	rules := []ConditionalFormat{first}
	data := writtenWorkbook(t, Options{ConditionalFormats: rules}, func(writer *Writer) error {
		ranges[0], values[0], rules[0] = "C1:C2", Number(9), twoColorScale("D1:D2")
		branch := first.WithMoreRanges("E1:E2")
		option := WithConditionalFormats(branch)
		return errors.Join(oneNumber(writer), writer.AddSheet("two", option), oneNumber(writer))
	})
	if got := formatSequences(t, data, "xl/worksheets/sheet1.xml"); !slices.Equal(got, []string{"A1:A2 B1:B2"}) {
		t.Fatalf("got %v", got)
	}
	if !strings.Contains(tplFileTexts(t, data)["xl/worksheets/sheet1.xml"], "<formula>1</formula>") {
		t.Fatal("the value changed")
	}
	if got := formatSequences(t, data, "xl/worksheets/sheet2.xml"); !slices.Equal(got, []string{"A1:A2 B1:B2 E1:E2"}) {
		t.Fatalf("got %v", got)
	}
}

func everyFeature(writer *Writer) error {
	return errors.Join(
		writer.WriteHeaderRows([]Row{{Cells: []Cell{{Value: Text("a"), List: []string{"x", "y"}}, {Value: Text("b")}}}}),
		writer.WriteRows([]Row{
			{Cells: []Cell{{Value: Text("wide"), Colspan: 2}}},
			{Cells: []Cell{{Value: Text("site"), Link: "https://example.com"}, {Value: Number(2)}}},
		}),
		writer.AddImage(ImageBytes(colorPNG(4, 4, 1, 2, 3)), "C1"),
		writer.AddChart("E1", Chart{Type: ChartColumn, Categories: "A", Series: []ChartSeries{{Values: "B"}}}),
	)
}

func TestTheRulesStandWithTheOtherFeaturesAndInAFileWithAPassword(t *testing.T) {
	options := Options{
		AutoFilter: true, Protection: &SheetProtection{},
		ConditionalFormats: []ConditionalFormat{redRule("A1:A3", Number(1)), twoColorScale("B1:B")},
	}
	data := writtenWorkbook(t, options, everyFeature)
	sheet := tplFileTexts(t, data)["xl/worksheets/sheet1.xml"]
	last := -1
	for _, element := range []string{"</sheetData>", "<sheetProtection ", "<autoFilter ", "<mergeCells ", "<conditionalFormatting ", "<dataValidations ", "<pageMargins ", "<drawing "} {
		at := strings.Index(sheet, element)
		if at <= last {
			t.Fatalf("%s is at %d after %d", element, at, last)
		}
		last = at
	}
	options.Password = "open"
	plain := decryptWritten(t, writtenWorkbook(t, options, everyFeature), "open").plain
	want, got := tplFileTexts(t, data), tplFileTexts(t, plain)
	for _, part := range []string{"xl/worksheets/sheet1.xml", "xl/styles.xml"} {
		if want[part] != got[part] {
			t.Errorf("%s differs in the file with a password", part)
		}
	}
	workbook, err := OpenWorkbookReader(bytes.NewReader(data), int64(len(data)))
	mustWrite(t, err)
	defer workbook.Close()
	rows := 0
	for _, err := range workbook.Rows(ReadOptions{}) {
		mustWrite(t, err)
		rows++
	}
	if rows != 3 {
		t.Fatalf("%d rows", rows)
	}
}

func TestTheRulesOfATemplateMoveAndItsWriterAddsNone(t *testing.T) {
	source := writtenWorkbook(t, Options{SheetName: "Data", ConditionalFormats: []ConditionalFormat{
		redRule("A2:A2", Formula("$A$3").Value()), twoColorScale("A3:A3"),
	}}, func(writer *Writer) error {
		return writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("h")}}}, {Cells: []Cell{{Value: Text("{{n}}"), Type: TypeText}}}, {Cells: []Cell{{Value: Number(9)}}}})
	})
	var output bytes.Buffer
	writer, err := openedTemplate(t, source).NewWriter(&output, TemplateWriterOptions{})
	mustWrite(t, err)
	mustWrite(t, writer.WriteObjects([]map[string]any{{"n": 1}, {"n": 2}, {"n": 3}, {"n": 4}}))
	_, err = writer.Close()
	mustWrite(t, err)
	part := "xl/worksheets/sheet1.xml"
	elements := formatElementPattern.FindAllString(tplFileTexts(t, output.Bytes())[part], -1)
	if got := formatSequences(t, output.Bytes(), part); !slices.Equal(got, []string{"A2:A5", "A6"}) || !strings.Contains(elements[0], "<formula>$A$6</formula>") {
		t.Fatalf("got %v and %v", got, elements)
	}
}
