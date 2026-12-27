package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"time"
	"unicode/utf16"
)

const (
	smile      = "\U0001F600"
	highHalf   = "\xed\xa0\xbd"
	lowHalf    = "\xed\xb8\x80"
	plainCalib = `<sz val="11"/><rFont val="Calibri"/>`
)

var (
	richCellPattern = regexp.MustCompile(`(?s)<c [^>]*/>|<c [^>]*>.*?</c>`)
	richRunPattern  = regexp.MustCompile(`(?s)<r>.*?</r>`)
	richPropPattern = regexp.MustCompile(`<rPr>(.*)</rPr>`)
	richTextPattern = regexp.MustCompile(`(?s)<t(?: xml:space="preserve")?>(.*?)</t>`)
	richUnescape    = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&amp;", "&")
)

func richFile(t *testing.T, options Options, write func(writer *Writer) error) []byte {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	mustWrite(t, err)
	mustWrite(t, write(writer))
	_, err = writer.Close()
	mustWrite(t, err)
	return output.Bytes()
}

func richSheet(t *testing.T, file []byte) string {
	t.Helper()
	return string(unzipParts(t, file)["xl/worksheets/sheet1.xml"])
}

func richCells(t *testing.T, file []byte) []string {
	t.Helper()
	return richCellPattern.FindAllString(richSheet(t, file), -1)
}

func richRuns(cell string) [][2]string {
	text := func(xml string) string {
		found := richTextPattern.FindStringSubmatch(xml)
		if found == nil {
			return ""
		}
		return richUnescape.Replace(found[1])
	}
	runs := richRunPattern.FindAllString(cell, -1)
	if runs == nil {
		return [][2]string{{"", text(cell)}}
	}
	result := make([][2]string, len(runs))
	for index, run := range runs {
		if found := richPropPattern.FindStringSubmatch(run); found != nil {
			result[index][0] = found[1]
		}
		result[index][1] = text(run)
	}
	return result
}

func richMarks(cell string) [][2]string {
	runs := richRuns(cell)
	for index := range runs {
		properties := runs[index][0]
		var found []string
		for _, name := range []string{"b", "i", "strike", "u"} {
			if strings.Contains(properties, "<"+name+"/>") {
				found = append(found, name)
			}
		}
		if strings.Contains(properties, `val="superscript"`) {
			found = append(found, "sup")
		}
		if strings.Contains(properties, `val="subscript"`) {
			found = append(found, "sub")
		}
		if color := regexp.MustCompile(`<color rgb="FF([0-9A-F]{6})"`).FindStringSubmatch(properties); color != nil {
			found = append(found, "#"+color[1])
		}
		if size := regexp.MustCompile(`<sz val="([^"]+)"`).FindStringSubmatch(properties); size != nil && size[1] != "11" {
			found = append(found, size[1])
		}
		runs[index][0] = strings.Join(found, " ")
	}
	return runs
}

func oneRichCell(t *testing.T, cell Cell, options Options) string {
	t.Helper()
	return richCells(t, richFile(t, options, func(writer *Writer) error {
		return writer.WriteRows([]Row{{Cells: []Cell{cell}}})
	}))[0]
}

func htmlRichFile(t *testing.T, cells string, options Options) []byte {
	t.Helper()
	options.RichText = true
	return richFile(t, options, func(writer *Writer) error { return writer.WriteChunk("<tr>" + cells + "</tr>") })
}

func htmlRichMarks(t *testing.T, content string) [][2]string {
	t.Helper()
	return richMarks(richCells(t, htmlRichFile(t, "<td>"+content+"</td>", Options{}))[0])
}

func assertRuns(t testing.TB, got, want [][2]string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("runs %q, want %q", got, want)
	}
}

func alternatingRuns(count int) []TextRun {
	runs := make([]TextRun, count)
	for index := range runs {
		runs[index] = Run("b")
		if index%2 == 0 {
			runs[index] = Run("a").Bold()
		}
	}
	return runs
}

func TestARichCellHasTheXMLOfTheDesign(t *testing.T) {
	cell := oneRichCell(t, Cell{Value: RichText(Run("Pay "), Run("today").Bold().Color("#c00000"))}, Options{})
	want := `<c r="A1" s="1" t="inlineStr"><is><r><t xml:space="preserve">Pay </t></r>` +
		`<r><rPr><b/><sz val="11"/><color rgb="FFC00000"/><rFont val="Calibri"/></rPr><t xml:space="preserve">today</t></r></is></c>`
	if cell != want {
		t.Errorf("cell %s", cell)
	}
}

func TestARunHasTheElementsOfExcelInOrderAndTheFontOfTheCell(t *testing.T) {
	cell := oneRichCell(t, Cell{Value: RichText(Run("x").Bold().Italic().Strike().Underline().Superscript().FontSize(10.5).Color("abc"))}, Options{})
	want := `<b/><i/><strike/><u/><vertAlign val="superscript"/><sz val="10.5"/><color rgb="FFAABBCC"/><rFont val="Calibri"/>`
	if got := richRuns(cell)[0][0]; got != want {
		t.Errorf("rPr %s", got)
	}
	style := Style{FontSize: 20, FontWeight: "bold", Color: "#00ff00", Underline: UnderlineOn}
	styled := oneRichCell(t, Cell{Style: style, Value: RichText(
		Run("a"), Run("b").Italic(), Run("c").WithoutBold().WithoutUnderline().Color("#ff0000").FontSize(9), Run("d"),
	)}, Options{})
	assertRuns(t, richRuns(styled), [][2]string{
		{"", "a"},
		{`<b/><i/><u/><sz val="20"/><color rgb="FF00FF00"/><rFont val="Calibri"/>`, "b"},
		{`<sz val="9"/><color rgb="FFFF0000"/><rFont val="Calibri"/>`, "c"},
		{`<b/><u/><sz val="20"/><color rgb="FF00FF00"/><rFont val="Calibri"/>`, "d"},
	})
}

func TestARunSettingCanBeTurnedOnAndOff(t *testing.T) {
	cell := oneRichCell(t, Cell{Value: RichText(Run("a").Italic().Strike().WithoutItalic().WithoutStrike(), Run("b").WithoutBold().Bold())}, Options{})
	assertRuns(t, richRuns(cell), [][2]string{{plainCalib, "a"}, {"<b/>" + plainCalib, "b"}})
}

func TestEachRunAfterTheFirstHasRunProperties(t *testing.T) {
	cell := oneRichCell(t, Cell{Value: RichText(Run("a"), Run("b").Bold(), Run("c"))}, Options{})
	assertRuns(t, richRuns(cell), [][2]string{{"", "a"}, {"<b/>" + plainCalib, "b"}, {plainCalib, "c"}})
	merged := oneRichCell(t, Cell{Value: RichText(Run("a").Bold(), Run("").Italic(), Run("b").Bold(), Run("c"), Run("d"))}, Options{})
	assertRuns(t, richMarks(merged), [][2]string{{"b", "ab"}, {"", "cd"}})
}

func TestATextWithoutAFormatGivesTheBytesOfANormalCell(t *testing.T) {
	texts := [][]string{{"a", `b<&"`}, {"1", "2"}, {}, {"", ""}, {strings.Repeat("x", 40000)}, {"tail", smile}, {"_x00", "41_"}}
	for _, detect := range []bool{false, true} {
		options := Options{DetectNumbers: detect}
		build := func(value func(parts []string) Value) []byte {
			return richFile(t, options, func(writer *Writer) error {
				var row []Value
				for _, parts := range texts {
					row = append(row, value(parts))
				}
				return writer.WriteValues([][]Value{row})
			})
		}
		rich := unzipParts(t, build(func(parts []string) Value {
			runs := make([]TextRun, len(parts))
			for index := range parts {
				runs[index] = Run(parts[index])
			}
			return RichText(runs...)
		}))
		plain := unzipParts(t, build(func(parts []string) Value { return Text(strings.Join(parts, "")) }))
		for _, name := range []string{"xl/worksheets/sheet1.xml", "xl/styles.xml"} {
			comparePart(t, name, plain[name], rich[name])
		}
	}
}

func readFirstRows(t *testing.T, file []byte) [][]Value {
	t.Helper()
	workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)))
	mustWrite(t, err)
	defer workbook.Close()
	var rows [][]Value
	for row, err := range workbook.Rows(ReadOptions{}) {
		mustWrite(t, err)
		rows = append(rows, slices.Clone(row.Values))
	}
	return rows
}

func TestAFormOfAnEscapeThatARunBorderCutsStaysText(t *testing.T) {
	file := richFile(t, Options{}, func(writer *Writer) error {
		return writer.WriteValues([][]Value{{RichText(
			Run("say \"x\" & <y>\x01\x08 _x0041_ tail").Bold(), Run(" _x00"), Run("42_").Italic(), Run("_x005F_").Strike(),
		)}})
	})
	xml := richSheet(t, file)
	for _, want := range []string{`say &quot;x&quot; &amp; &lt;y&gt; _x005F_x0041_ tail<`, `> _x00<`, `>_x005F_x005F_<`} {
		if !strings.Contains(xml, want) {
			t.Errorf("no %q in %s", want, xml)
		}
	}
	got, _ := readFirstRows(t, file)[0][0].AsText()
	if got != `say "x" & <y> _x0041_ tail _x0042__x005F_` {
		t.Errorf("read %q", got)
	}
}

func TestARunOfCharactersThatXMLCannotHoldIsLeftOut(t *testing.T) {
	assertRuns(t, richMarks(oneRichCell(t, Cell{Value: RichText(Run("\x01").Bold(), Run("a"))}, Options{})), [][2]string{{"", "a"}})
	empty := oneRichCell(t, Cell{Value: RichText(Run("\x01").Bold())}, Options{})
	if empty != `<c r="A1" s="1" t="inlineStr"><is><t xml:space="preserve"></t></is></c>` {
		t.Errorf("cell %s", empty)
	}
}

func TestARunBorderDoesNotCutACharacter(t *testing.T) {
	cut := oneRichCell(t, Cell{Value: RichText(Run("a"+smile[:2]).Bold(), Run(smile[2:]+"b").Italic())}, Options{})
	assertRuns(t, richMarks(cut), [][2]string{{"b", "a" + smile}, {"i", "b"}})
	whole := oneRichCell(t, Cell{Value: RichText(Run(smile[:1]).Bold(), Run(smile[1:3]), Run(smile[3:]+"c"))}, Options{})
	assertRuns(t, richMarks(whole), [][2]string{{"b", smile}, {"", "c"}})
	assertRuns(t, htmlRichMarks(t, "a<b>"+smile+"</b>"+smile), [][2]string{{"", "a"}, {"b", smile}, {"", smile}})
}

func TestASurrogatePairInTwoRunsIsNotOneCharacter(t *testing.T) {
	high := string(utf16.Decode([]uint16{0xd83d}))
	low := string(utf16.Decode([]uint16{0xde00}))
	cell := oneRichCell(t, Cell{Value: RichText(Run("a"+high).Bold(), Run(low+"b").Italic())}, Options{})
	assertRuns(t, richMarks(cell), [][2]string{{"b", "a\ufffd"}, {"i", "\ufffdb"}})
	bytesOfHalves := oneRichCell(t, Cell{Value: RichText(Run("a"+highHalf).Bold(), Run(lowHalf+"b").Italic())}, Options{})
	assertRuns(t, richMarks(bytesOfHalves), [][2]string{{"b", "a"}, {"i", "b"}})
	if plain := oneRichCell(t, Cell{Value: Text("a" + highHalf + lowHalf + "b")}, Options{}); !strings.Contains(plain, ">ab<") {
		t.Errorf("a plain text keeps other bytes: %q", plain)
	}
}

func TestAWrongRunIsAnErrorThatNamesTheRun(t *testing.T) {
	type wrong struct {
		value   Value
		message string
	}
	color := `: color must be a hex color such as "#ff0000"`
	size := ": fontSize must be a number from 1 to 409"
	cases := []wrong{
		{RichText(Run("a"), Run("b").Color("red")), "xlsx: Run 2 of richText" + color},
		{RichText(Run("a").Color("#12")), "xlsx: Run 1 of richText" + color},
		{RichText(Run("a").Color("#1234567")), "xlsx: Run 1 of richText" + color},
		{RichText(Run("").Color("")), "xlsx: Run 1 of richText" + color},
		{RichText(Run("a").FontSize(0)), "xlsx: Run 1 of richText" + size},
		{RichText(Run("a").FontSize(0.99)), "xlsx: Run 1 of richText" + size},
		{RichText(Run("a").FontSize(409.01)), "xlsx: Run 1 of richText" + size},
		{RichText(Run("a").FontSize(math.NaN())), "xlsx: Run 1 of richText" + size},
		{RichText(Run("a").FontSize(math.Inf(1))), "xlsx: Run 1 of richText" + size},
		{RichText(alternatingRuns(1025)...), "xlsx: richText takes 1024 runs at most. The list has 1025 runs."},
	}
	calls := map[string]func(writer *Writer, value Value) error{
		"values": func(writer *Writer, value Value) error { return writer.WriteValues([][]Value{{value}}) },
		"rows": func(writer *Writer, value Value) error {
			return writer.WriteRows([]Row{{Cells: []Cell{{Value: value}}}})
		},
		"header": func(writer *Writer, value Value) error {
			return writer.WriteHeaderRows([]Row{{Cells: []Cell{{Value: value}}}})
		},
		"objects": func(writer *Writer, value Value) error { return writer.WriteObjects([]map[string]any{{"a": value}}) },
		"link": func(writer *Writer, value Value) error {
			return writer.WriteObjects([]map[string]any{{"a": Link("https://example.com").WithText(value)}})
		},
		"formula result": func(writer *Writer, value Value) error {
			return writer.WriteValues([][]Value{{Formula("B1").WithResult(value).Value()}})
		},
	}
	for index, testCase := range cases {
		for name, call := range calls {
			writer, err := NewWriter(&bytes.Buffer{}, Options{})
			mustWrite(t, err)
			if err := call(writer, testCase.value); err == nil || err.Error() != testCase.message {
				t.Errorf("case %d, %s: %v, want %s", index, name, err, testCase.message)
			}
		}
	}
	for _, points := range []float64{1, 2, 408, 409} {
		if cell := oneRichCell(t, Cell{Value: RichText(Run("a").FontSize(points))}, Options{}); !strings.Contains(cell, fmt.Sprintf(`<sz val="%v"/>`, points)) {
			t.Errorf("size %v: %s", points, cell)
		}
	}
}

func TestACellHolds1024Runs(t *testing.T) {
	for _, count := range []int{1023, 1024} {
		if got := len(richRuns(oneRichCell(t, Cell{Value: RichText(alternatingRuns(count)...)}, Options{}))); got != count {
			t.Errorf("%d runs gave %d", count, got)
		}
	}
}

func TestHTMLPast1024RunsGivesTheRestTheFormatOfTheCell(t *testing.T) {
	for _, testCase := range [][3]int{{1023, 1023, 0}, {1024, 1024, 0}, {1025, 1024, 1}, {1026, 1024, 1}, {3000, 1024, 1}} {
		count := testCase[0]
		html := strings.Repeat("<b>a</b>b", count/2) + strings.Repeat("<b>a</b>", count%2)
		var messages []string
		file := htmlRichFile(t, "<td>"+html+"</td><td>"+html+"</td>", Options{Logger: func(message string) {
			if strings.Contains(message, "more than 1024 parts") {
				messages = append(messages, message)
			}
		}})
		runs := richMarks(richCells(t, file)[0])
		text := ""
		for _, run := range runs {
			text += run[1]
		}
		want := strings.Repeat("ab", 1500)[:count]
		if len(runs) != testCase[1] || text != want || len(messages) != testCase[2] {
			t.Errorf("%d runs gave %d runs and %d messages", count, len(runs), len(messages))
		}
		if count > 1024 && runs[1023] != [2]string{"", want[1023:]} {
			t.Errorf("%d: last run %q", count, runs[1023])
		}
	}
}

func joinedUnits(runs [][2]string) int {
	units := 0
	for _, run := range runs {
		units += utf16Length(run[1])
	}
	return units
}

func TestTheRunsHold32767UnitsAndNoCutSplitsAPair(t *testing.T) {
	for _, length := range []int{32766, 32767, 32768, 70000} {
		value := RichText(Run(strings.Repeat("a", length-10)).Bold(), Run(strings.Repeat("c", 10)))
		if got := joinedUnits(richRuns(oneRichCell(t, Cell{Value: value}, Options{}))); got != min(length, 32767) {
			t.Errorf("%d units gave %d", length, got)
		}
	}
	for _, testCase := range [][2]int{{32764, 32767}, {32765, 32767}, {32766, 32766}} {
		value := RichText(Run(strings.Repeat("a", testCase[0])).Bold(), Run(smile+"z"), Run("tail").Italic())
		if got := joinedUnits(richRuns(oneRichCell(t, Cell{Value: value}, Options{}))); got != testCase[1] {
			t.Errorf("%d units before the pair gave %d", testCase[0], got)
		}
	}
	assertRuns(t, htmlRichMarks(t, "<i>"+strings.Repeat("a", 32766)+"</i><b>"+smile+"</b>"), [][2]string{{"i", strings.Repeat("a", 32766)}})
}

func TestACallerThatChangesTheRunsChangesNothing(t *testing.T) {
	runs := []TextRun{Run("a").Bold(), Run("b").Color("#ff0000")}
	value := RichText(runs...)
	runs[0] = Run("changed")
	runs[1] = runs[1].Color("#000000")
	assertRuns(t, richMarks(oneRichCell(t, Cell{Value: value}, Options{})), [][2]string{{"b", "a"}, {"#FF0000", "b"}})
}

func TestARichValueGivesItsPlainText(t *testing.T) {
	value := RichText(Run("a"), Run("b").Bold())
	text, ok := value.AsText()
	if value.Kind() != ValueRichText || text != "ab" || !ok {
		t.Errorf("kind %d, text %q, %v", value.Kind(), text, ok)
	}
}

func TestHTMLTagsGiveTheirFormat(t *testing.T) {
	assertRuns(t, htmlRichMarks(t, "Pay <b>before <i>Friday</i></b>, H<sub>2</sub>O"),
		[][2]string{{"", "Pay "}, {"b", "before "}, {"b i", "Friday"}, {"", ", H"}, {"sub", "2"}, {"", "O"}})
	assertRuns(t, htmlRichMarks(t, `<span style="color: rgb(255, 0, 0); font-weight: 700; font-style: italic; text-decoration: underline line-through; font-size: 14px">a</span>`),
		[][2]string{{"b i strike u #FF0000 14", "a"}})
	assertRuns(t, htmlRichMarks(t, "<b><i>a</b>b</i>c"), [][2]string{{"b i", "a"}, {"i", "b"}, {"", "c"}})
	assertRuns(t, htmlRichMarks(t, `<u><span style="text-decoration: none">a</span></u>b`), [][2]string{{"", "a"}, {"", "b"}})
	cells := richCells(t, htmlRichFile(t, "<td><b><i>a</td><td>b</td><th><u>c</th><td>d", Options{}))
	got := ""
	for _, cell := range cells {
		got += fmt.Sprintf("%q", richMarks(cell))
	}
	if got != `[["b i" "a"]][["" "b"]][["u" "c"]][["" "d"]]` {
		t.Errorf("cells %s", got)
	}
}

func TestHTMLFromAReaderDoesNotDependOnTheBlockSize(t *testing.T) {
	html := `<table><tr><td>a <b>b<i style="color:red">c &amp; d</b> ` + smile + `</i> e</td><td><sup>2</sup></td></tr></table>`
	whole := richSheet(t, richFile(t, Options{RichText: true}, func(writer *Writer) error { return writer.WriteChunk(html) }))
	if strings.Count(whole, "<r>") < 4 {
		t.Fatalf("too few runs: %s", whole)
	}
	oneByte := richSheet(t, richFile(t, Options{RichText: true}, func(writer *Writer) error {
		return writer.WriteHTML(iotest.OneByteReader(strings.NewReader(html)))
	}))
	if oneByte != whole {
		t.Errorf("one byte at a time: %s", oneByte)
	}
}

const taggedHTML = `<table><tr><th><b>Head</b></th></tr><tr><td style="font-size:20px">a <b>b</b> <span style="color:red">c</span></td></tr></table>`

func TestWithoutRichTextTheTagsChangeNothing(t *testing.T) {
	stripped := regexp.MustCompile(`</?(b|span)[^>]*>`).ReplaceAllString(taggedHTML, "")
	convert := func(html string, options Options) map[string][]byte {
		var output bytes.Buffer
		mustWrite(t, Convert(&output, html, options))
		return unzipParts(t, output.Bytes())
	}
	plain := convert(stripped, Options{})
	tagged := convert(taggedHTML, Options{})
	for name := range plain {
		comparePart(t, name, plain[name], tagged[name])
	}
	rich := string(convert(taggedHTML, Options{RichText: true})["xl/worksheets/sheet1.xml"])
	if strings.Count(rich, "<r>") != 5 {
		t.Errorf("Convert with RichText: %s", rich)
	}
}

func TestANumberAFormulaAndALinkHaveNoRuns(t *testing.T) {
	value := RichText(Run("1").Bold(), Run("2"))
	number := `<c r="A1" s="1"><v>12</v></c>`
	if got := oneRichCell(t, Cell{Value: value}, Options{DetectNumbers: true}); got != number {
		t.Errorf("detected: %s", got)
	}
	if got := oneRichCell(t, Cell{Value: value, Type: TypeNumber}, Options{}); got != number {
		t.Errorf("number type: %s", got)
	}
	if got := oneRichCell(t, Cell{Value: value, Type: TypeText}, Options{DetectNumbers: true}); !strings.Contains(got, "<r>") {
		t.Errorf("text type: %s", got)
	}
	for name, cell := range map[string]Cell{
		"formula": {Value: value, Formula: "B1"}, "link": {Value: value, Link: "https://example.com"},
		"formula value": {Value: Formula("B1").WithResult(value).Value()},
	} {
		if got := oneRichCell(t, cell, Options{}); strings.Contains(got, "<r>") {
			t.Errorf("%s: %s", name, got)
		}
	}
	link := oneRichCell(t, Cell{Value: RichText(Run("1.50").Bold()), Link: "https://example.com"}, Options{DetectNumbers: true})
	if !strings.Contains(link, ">1.50<") {
		t.Errorf("a link shows the text of the runs: %s", link)
	}
}

func TestAHeaderAndObjectsTakeRichTextAndTheReaderGivesThePlainText(t *testing.T) {
	file := richFile(t, Options{DetectNumbers: true}, func(writer *Writer) error {
		if err := writer.WriteHeaderRows([]Row{{Cells: []Cell{{Value: RichText(Run("1"), Run("2").Italic())}, {Value: Text("B")}}}}); err != nil {
			return err
		}
		return writer.WriteObjects([]map[string]any{{"a": RichText(Run("x").Bold(), Run("y")), "b": Link("https://example.com").WithText(Text("go"))}},
			ObjectColumn{Key: "a"}, ObjectColumn{Key: "b"})
	})
	cells := richCells(t, file)
	assertRuns(t, richMarks(cells[0]), [][2]string{{"", "1"}, {"i", "2"}})
	assertRuns(t, richMarks(cells[2]), [][2]string{{"b", "x"}, {"", "y"}})
	var texts []string
	for _, row := range readFirstRows(t, file) {
		for _, value := range row {
			text, _ := value.AsText()
			texts = append(texts, text)
		}
	}
	if !slices.Equal(texts, []string{"12", "B", "xy", "go"}) {
		t.Errorf("read %q", texts)
	}
}

func TestTheCSVWriterRefusesFormulasAndRichTextAndARuleRefusesRichText(t *testing.T) {
	for _, value := range []Value{RichText(Run("b")), Formula("A1").Value()} {
		writer, err := NewCSVWriter(&bytes.Buffer{}, CSVWriterOptions{})
		mustWrite(t, err)
		err = writer.WriteRow([]Value{Text("a"), value})
		var failure *ConvertError
		if !errors.As(err, &failure) || failure.Code != ConvertBadValue || !strings.Contains(failure.Message, "Row 1") {
			t.Errorf("CSV: %v", err)
		}
	}
	_, err := NewWriter(&bytes.Buffer{}, Options{ConditionalFormats: []ConditionalFormat{
		CellValueFormat("A1:A2", OperatorEqual, RichText(Run("a"))).WithStyle(ConditionalStyle{Color: "#ff0000"}),
	}})
	if err == nil || !strings.Contains(err.Error(), "value must be a number, a text, a boolean, a Date or { formula }") {
		t.Errorf("rule: %v", err)
	}
}

func rowHeightOf(t *testing.T, value Value, style Style, options Options) (height float64, width string) {
	t.Helper()
	xml := richSheet(t, richFile(t, options, func(writer *Writer) error {
		return writer.WriteRows([]Row{{Cells: []Cell{{Value: value, Style: style}}}})
	}))
	height, err := strconv.ParseFloat(regexp.MustCompile(`<row r="1" ht="([^"]+)"`).FindStringSubmatch(xml)[1], 64)
	mustWrite(t, err)
	if found := regexp.MustCompile(`<col [^>]*width="([^"]+)"`).FindStringSubmatch(xml); found != nil {
		width = found[1]
	}
	return height, width
}

func TestALargerFontInARunMakesTheRowHigher(t *testing.T) {
	short := strings.Repeat("a", 19)
	_, plainWidth := rowHeightOf(t, Text(short+"a"), Style{}, Options{})
	for _, testCase := range []struct {
		value   Value
		options Options
		height  float64
	}{
		{Text(short + "a"), Options{}, 15},
		{RichText(Run(short), Run("a").FontSize(8)), Options{}, 15},
		{RichText(Run(short), Run("a").FontSize(30)), Options{}, 36},
		{RichText(Run(strings.Repeat("a", 90)).FontSize(30)), Options{ColumnWidths: []float64{30}, Columns: []Column{{}}}, 108},
		{RichText(Run(strings.Repeat("a", 90)).FontSize(30)), Options{Columns: []Column{{Wrap: WrapOff}}}, 36},
		{RichText(Run(strings.Repeat("a", 90)).FontSize(409)), Options{}, 409.5},
	} {
		height, width := rowHeightOf(t, testCase.value, Style{}, testCase.options)
		if height != testCase.height {
			t.Errorf("%+v: height %v", testCase, height)
		}
		if testCase.height == 36 && testCase.options.Columns == nil && width != plainWidth {
			t.Errorf("width %s, want %s", width, plainWidth)
		}
	}
}

func TestARowWithManyLargeRichCellsIsComplete(t *testing.T) {
	runs := make([]TextRun, 1000)
	for index := range runs {
		runs[index] = Run("abcdefghijklmnopqrstuvwxyz012345")
		if index%2 == 0 {
			runs[index] = runs[index].Bold()
		}
	}
	value := RichText(runs...)
	row := make([]Value, 40)
	for index := range row {
		row[index] = value
	}
	for _, async := range []bool{false, true} {
		file := richFile(t, Options{Async: async, AutoWidth: AutoWidthOff}, func(writer *Writer) error {
			return writer.WriteValues([][]Value{row, {Text("end")}})
		})
		cells := richCells(t, file)
		if len(cells) != 80 || len(richRuns(cells[39])) != 1000 {
			t.Fatalf("async %v: %d cells", async, len(cells))
		}
		if got, _ := readFirstRows(t, file)[0][39].AsText(); got != value.text {
			t.Errorf("async %v: text differs", async)
		}
	}
}

func TestRichTextWorksWithTheOtherFeatures(t *testing.T) {
	options := Options{
		RichText: true, Protection: &SheetProtection{}, AutoWidth: AutoWidthOn, Columns: []Column{{Wrap: WrapOff}, {Locked: LockOff}},
		ConditionalFormats: []ConditionalFormat{CellValueFormat("A2:B", OperatorEqual, Text("ab")).WithStyle(ConditionalStyle{Color: "#ff0000"})},
	}
	file := richFile(t, options, func(writer *Writer) error {
		if err := writer.WriteHeader(`<tr><th data-list="x,y"><b>H</b>1</th><th>B</th></tr>`); err != nil {
			return err
		}
		return writer.WriteChunk(`<tr><td colspan="2"><b>a</b>b</td></tr><tr><td><i>c</i></td><td data-locked="false"><i>d</i></td></tr>`)
	})
	got := ""
	for _, cell := range richCells(t, file) {
		got += fmt.Sprintf("%q", richMarks(cell))
	}
	if got != `[["b" "H"] ["" "1"]][["" "B"]][["b" "a"] ["" "b"]][["" ""]][["i" "c"]][["i" "d"]]` {
		t.Errorf("cells %s", got)
	}
	xml := richSheet(t, file)
	for _, want := range []string{`<mergeCell ref="A2:B2"/>`, `sqref="A2:A3"`, `<conditionalFormatting sqref="A2:B3"`, "<sheetProtection "} {
		if !strings.Contains(xml, want) {
			t.Errorf("no %q", want)
		}
	}
	style := func(reference string) string {
		return regexp.MustCompile(`<c r="` + reference + `" s="(\d+)"`).FindStringSubmatch(xml)[1]
	}
	if style("A3") != style("A2") || style("B3") == style("A3") {
		t.Errorf("styles %s %s %s", style("A2"), style("A3"), style("B3"))
	}
}

func TestRichTextWorksWithAPasswordForTheFile(t *testing.T) {
	file := richFile(t, Options{Password: "secret"}, func(writer *Writer) error {
		return writer.WriteValues([][]Value{{RichText(Run("a").Bold())}})
	})
	assertRuns(t, richMarks(richCells(t, decryptWritten(t, file, "secret").plain)[0]), [][2]string{{"b", "a"}})
}

func TestManyTagsThatOpenAndCloseTakeLittleTime(t *testing.T) {
	html := strings.Repeat("<b><i>", 200) + strings.Repeat("a<u></b>b</u><b></i>c</b><i>", 3000)
	start := time.Now()
	htmlRichFile(t, "<td>"+html+"</td>", Options{})
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("%v", elapsed)
	}
}

func filledRichTemplate(t *testing.T, name string, write func(writer *TemplateWriter) error) []string {
	t.Helper()
	template, err := OpenTemplate(filepath.Join(richTextFolder, "templates", name+".xlsx"), TemplateOptions{})
	mustWrite(t, err)
	defer template.Close()
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{Values: map[string]any{"title": "T"}, RichText: true})
	mustWrite(t, err)
	mustWrite(t, write(writer))
	_, err = writer.Close()
	mustWrite(t, err)
	xml := strings.ReplaceAll(strings.ReplaceAll(richSheet(t, output.Bytes()), "<x:", "<"), "</x:", "</")
	return richCellPattern.FindAllString(xml, -1)[1:]
}

func TestAnEmptyRichTextKeepsTheTemplateCell(t *testing.T) {
	for _, name := range []string{"plain", "prefixed"} {
		empty := filledRichTemplate(t, name, func(writer *TemplateWriter) error {
			return writer.WriteValues([][]Value{{RichText(), RichText(Run("").Bold())}})
		})
		plain := filledRichTemplate(t, name, func(writer *TemplateWriter) error {
			return writer.WriteValues([][]Value{{Text(""), Empty()}})
		})
		if !slices.Equal(empty, plain) {
			t.Errorf("%s: %q, want %q", name, empty, plain)
		}
	}
}

func TestATemplateRefusesAWrongRunAndRichTextOutsideTheArea(t *testing.T) {
	template, err := OpenTemplate(filepath.Join(richTextFolder, "templates", "plain.xlsx"), TemplateOptions{})
	mustWrite(t, err)
	defer template.Close()
	value := RichText(Run("a"))
	for _, raw := range []any{value, &value} {
		_, err = template.NewWriter(&bytes.Buffer{}, TemplateWriterOptions{Values: map[string]any{"title": raw}})
		var failure *TemplateError
		if !errors.As(err, &failure) || failure.Code != TemplateUnsupportedFeature || !strings.Contains(err.Error(), "{{title}}") {
			t.Errorf("%T: %v", raw, err)
		}
	}
	writer, err := template.NewWriter(&bytes.Buffer{}, TemplateWriterOptions{Values: map[string]any{"title": "T"}})
	mustWrite(t, err)
	err = writer.WriteValues([][]Value{{RichText(Run("a").Color("red"))}})
	if err == nil || !strings.Contains(err.Error(), "Run 1 of richText: color") {
		t.Errorf("wrong run: %v", err)
	}
}
