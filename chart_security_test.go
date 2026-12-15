package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var securityColumns = []ObjectColumn{{Key: "a", Header: "A"}, {Key: "b", Header: "B"}}
var securityRows = []map[string]any{{"a": "x", "b": 1}, {"a": "y", "b": 2}}

func discardWriter(t testing.TB) *Writer {
	t.Helper()
	writer, err := NewWriter(io.Discard, Options{})
	mustWrite(t, err)
	mustWrite(t, writer.WriteObjects(securityRows, securityColumns...))
	return writer
}

func chartErrorOf(t testing.TB, err error) *ChartError {
	t.Helper()
	var chartErr *ChartError
	if !errors.As(err, &chartErr) {
		t.Fatalf("want a ChartError, got %v", err)
	}
	return chartErr
}

func refused(t testing.TB, chart Chart, code ChartErrorCode) {
	t.Helper()
	writer := discardWriter(t)
	if chart.Type == "" {
		chart.Type = ChartColumn
	}
	if chart.Series == nil {
		chart.Series = []ChartSeries{{Values: "B"}}
	}
	err := writer.AddChart("D1", chart)
	if got := chartErrorOf(t, err); got.Code != code {
		t.Fatalf("want %s, got %s: %s", code, got.Code, got.Message)
	}
}

func TestHostileSheetNamesStayQuotedAndEscaped(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{SheetName: `A'B & <C> "D"`})
	mustWrite(t, err)
	mustWrite(t, writer.WriteObjects(securityRows, securityColumns...))
	mustWrite(t, writer.AddChart("D1", Chart{Type: ChartColumn, Categories: "A", Series: []ChartSeries{{Values: "B"}}}))
	_, err = writer.Close()
	mustWrite(t, err)
	chart := string(unzipAll(t, output.Bytes())["xl/charts/chart1.xml"])
	assertContains(t, chart, `<c:f>'A''B &amp; &lt;C&gt; &quot;D&quot;'!$B$2:$B$3</c:f>`)
	assertAbsent(t, chart, "<C>")
}

func TestDataSheetNameWithAQuoteWorksFromAnotherSheet(t *testing.T) {
	built := buildCharts(t, Options{}, func(writer *Writer) {
		mustWrite(t, writer.WriteObjects(securityRows, securityColumns...))
		mustWrite(t, writer.AddSheet("It's"))
		mustWrite(t, writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("x")}}}}))
		mustWrite(t, writer.AddChart("D1", Chart{Type: ChartColumn, DataSheet: "Sheet1", Series: []ChartSeries{{Values: "B"}}}))
	})
	assertContains(t, string(built.parts["xl/charts/chart1.xml"]), `<c:f>'Sheet1'!$B$2:$B$3</c:f>`)
}

func TestBadRangesAreRefusedWithBadRange(t *testing.T) {
	bad := []string{"A0", "A1048577", "XFE1", "XFD0", "B2:C9", "Sheet1!B2", "'Sheet1'!B2", "b", "B2:", ":B2", "B 2", "B2:B3:B4", "$B$", "1", "", " B", "B\n",
		"=SUM(B2)", "B2,B3", "AAAA", "A99999999", "B1:C", strings.Repeat("B", 200), "Bé", "ＢＣ"}
	for _, text := range bad {
		refused(t, Chart{Series: []ChartSeries{{Values: text}}}, CodeBadRange)
	}
	refused(t, Chart{Categories: "Sheet1!A1"}, CodeBadRange)
	refused(t, Chart{Categories: "A1:B2"}, CodeBadRange)
	refused(t, Chart{Series: []ChartSeries{{Key: "missing"}}}, CodeBadRange)
	refused(t, Chart{Series: []ChartSeries{{Values: "B", Key: "b"}}}, CodeBadRange)
	refused(t, Chart{CategoriesKey: "missing"}, CodeBadRange)
}

func TestAKeyNeedsWriteObjectsOnTheDataSheetFirst(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{})
	mustWrite(t, err)
	err = writer.AddChart("D1", Chart{Type: ChartColumn, Series: []ChartSeries{{Key: "b"}}})
	if got := chartErrorOf(t, err); got.Code != CodeBadRange {
		t.Fatalf("code %s", got.Code)
	}
}

func TestFormulaInjectionNeverReachesAFormulaElement(t *testing.T) {
	attack := `=HYPERLINK("http://evil","x")`
	built := buildCharts(t, Options{}, func(writer *Writer) {
		mustWrite(t, writer.WriteObjects(securityRows, securityColumns...))
		mustWrite(t, writer.AddChart("D1", Chart{Type: ChartColumn, Title: attack, XAxisTitle: attack, YAxisTitle: attack, NumberFormat: attack,
			Series: []ChartSeries{{Values: "B", Name: attack}}}))
	})
	chart := string(built.parts["xl/charts/chart1.xml"])
	var formulas []string
	for _, match := range regexp.MustCompile(`<c:f>(.*?)</c:f>`).FindAllStringSubmatch(chart, -1) {
		formulas = append(formulas, match[1])
	}
	if len(formulas) != 1 || formulas[0] != "'Sheet1'!$B$2:$B$3" {
		t.Fatalf("formulas %v", formulas)
	}
	assertAbsent(t, chart, `("http`)
	assertContains(t, chart, "&quot;http://evil&quot;")
}

func TestABadSheetIsBadSheet(t *testing.T) {
	refused(t, Chart{DataSheet: "Nope"}, CodeBadSheet)
	refused(t, Chart{DataSheet: strings.Repeat("x", 500)}, CodeBadSheet)
}

func TestASheetThatDoesNotExistYetCannotBeADataSheetAndTheErrorStopsTheWriter(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "out.xlsx")
	writer, err := CreateFile(path, Options{})
	mustWrite(t, err)
	mustWrite(t, writer.WriteObjects(securityRows, securityColumns...))
	err = writer.AddChart("D1", Chart{Type: ChartColumn, DataSheet: "Later", Series: []ChartSeries{{Values: "B"}}})
	if got := chartErrorOf(t, err); got.Code != CodeBadSheet || !strings.Contains(got.Message, "Later") {
		t.Fatalf("error %v", err)
	}
	if err := writer.AddSheet("Later"); err == nil {
		t.Fatal("the writer must be closed after the error")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the output file must be gone: %v", err)
	}
}

func TestSeriesLimits(t *testing.T) {
	many := make([]ChartSeries, 300)
	for index := range many {
		many[index] = ChartSeries{Values: "B"}
	}
	refused(t, Chart{Series: many}, CodeTooManySeries)
	refused(t, Chart{Type: ChartPie, Series: []ChartSeries{{Values: "B"}, {Values: "B"}}}, CodeTooManySeries)
	refused(t, Chart{Series: []ChartSeries{}}, CodeBadOption)
	edge := make([]ChartSeries, 255)
	for index := range edge {
		edge[index] = ChartSeries{Values: "B"}
	}
	built := oneChart(t, Chart{Type: ChartLine, Series: edge})
	if count := strings.Count(string(built.parts["xl/charts/chart1.xml"]), "<c:ser>"); count != 255 {
		t.Fatalf("%d series", count)
	}
}

func TestChartLimitsPerSheetAndPerWorkbook(t *testing.T) {
	writer := discardWriter(t)
	chart := Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B"}}}
	for range 64 {
		mustWrite(t, writer.AddChart("D1", chart))
	}
	if got := chartErrorOf(t, writer.AddChart("D1", chart)); got.Code != CodeTooManyCharts {
		t.Fatalf("code %s", got.Code)
	}

	workbook, err := NewWriter(io.Discard, Options{})
	mustWrite(t, err)
	for sheet := range 64 {
		mustWrite(t, workbook.AddSheet(fmt.Sprintf("S%d", sheet)))
		mustWrite(t, workbook.WriteRows([]Row{{Cells: []Cell{{Value: Text("a")}, {Value: Int(1)}}}}))
		for range 64 {
			mustWrite(t, workbook.AddChart("D1", Chart{Type: ChartColumn, DataSheet: "S0", Series: []ChartSeries{{Values: "B"}}}))
		}
	}
	mustWrite(t, workbook.AddSheet("Last"))
	if got := chartErrorOf(t, workbook.AddChart("D1", chart)); got.Code != CodeTooManyCharts || !strings.Contains(got.Message, "4096") {
		t.Fatalf("error %v", got)
	}
}

func TestBadOptionsAreRefusedWithBadOption(t *testing.T) {
	longText := strings.Repeat("x", 256)
	cases := []Chart{
		{Type: "donut"}, {Grouping: "percentStacked"}, {Type: ChartLine, Grouping: ChartStacked}, {Type: ChartPie, Grouping: ChartStacked},
		{Width: -1}, {Width: 65536}, {Height: -1}, {OffsetX: -1}, {OffsetY: 70000}, {Legend: "middle"}, {DataLabels: LabelsPercent}, {DataLabels: "all"},
		{Title: longText}, {XAxisTitle: longText}, {YAxisTitle: longText}, {NumberFormat: longText},
		{Series: []ChartSeries{{Values: "B", Name: longText}}}, {Series: []ChartSeries{{Values: "B", Color: "red"}}},
		{Series: []ChartSeries{{Values: "B", Color: "#12345"}}}, {Series: []ChartSeries{{Values: "B", Color: "#GGGGGG"}}},
		{Series: []ChartSeries{{Values: "B", Color: "##123456"}}}, {Type: ChartPie, Series: []ChartSeries{{Values: "B", Color: "#FF0000"}}},
		{Title: strings.Repeat("\U0001F600", 128)},
	}
	for index, chart := range cases {
		t.Run(fmt.Sprint(index), func(t *testing.T) {
			refused(t, chart, CodeBadOption)
		})
	}
	for _, cell := range []string{"A0", "XFE1", "A1:B2", "", "A1048577", "AAAA1", "1A"} {
		writer := discardWriter(t)
		err := writer.AddChart(cell, Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B"}}})
		if got := chartErrorOf(t, err); got.Code != CodeBadOption {
			t.Fatalf("cell %q: %v", cell, err)
		}
	}
	untyped := discardWriter(t)
	if got := chartErrorOf(t, untyped.AddChart("D1", Chart{Series: []ChartSeries{{Values: "B"}}})); got.Code != CodeBadOption {
		t.Fatalf("code %s", got.Code)
	}
}

func TestTextOfExactly255UnitsIsAccepted(t *testing.T) {
	built := oneChart(t, Chart{Title: strings.Repeat("x", 255)})
	assertContains(t, string(built.parts["xl/charts/chart1.xml"]), "<a:t>"+strings.Repeat("x", 255)+"</a:t>")
	pairs := oneChart(t, Chart{Title: strings.Repeat("\U0001F600", 127) + "x"})
	assertContains(t, string(pairs.parts["xl/charts/chart1.xml"]), "x</a:t>")
}

func TestControlCharactersAndLoneSurrogatesNeverReachTheXML(t *testing.T) {
	built := oneChart(t, Chart{Title: "A\x00B\x01C\x1fD\xed\xa0\x80E￿F", Series: []ChartSeries{{Values: "B", Name: "N\x08M"}}})
	chart := string(built.parts["xl/charts/chart1.xml"])
	assertContains(t, chart, "<a:t>ABCDEF</a:t>", "<c:v>NM</c:v>")
	if regexp.MustCompile("[\x00-\x08\x0b\x0c\x0e-\x1f]").MatchString(chart) {
		t.Fatal("a control character is in the part")
	}
}

func TestAbortWithChartsAndImagesPendingLeavesNoTemporaryFile(t *testing.T) {
	folder := t.TempDir()
	writer, err := NewWriter(io.Discard, Options{TempDir: folder, WidthSampleRows: 1})
	mustWrite(t, err)
	mustWrite(t, writer.WriteObjects(securityRows, securityColumns...))
	for range 64 {
		mustWrite(t, writer.AddChart("D1", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B"}}}))
	}
	for index := range 200 {
		mustWrite(t, writer.AddImage(ImageBytes(buildPNG(4+index%5, 4)), "H1"))
	}
	mustWrite(t, writer.Abort(errors.New("stop")))
	if names := leftovers(t, folder); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
	if err := writer.AddChart("D1", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B"}}}); err == nil {
		t.Fatal("AddChart must fail after the abort")
	}
	if names := leftovers(t, folder); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
}

func TestAnchorsSpillToATemporaryFileAndTheEndRemovesIt(t *testing.T) {
	folder := t.TempDir()
	work := filepath.Join(folder, "work")
	mustWrite(t, os.Mkdir(work, 0o700))
	path := filepath.Join(folder, "out.xlsx")
	writer, err := CreateFile(path, Options{TempDir: work})
	mustWrite(t, err)
	mustWrite(t, writer.WriteObjects(securityRows, securityColumns...))
	for range 64 {
		mustWrite(t, writer.AddChart("D1", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B"}}}))
	}
	for range 100 {
		mustWrite(t, writer.AddImage(ImageBytes(buildPNG(4, 4)), "H1", WithImageAlt(strings.Repeat("x", 250))))
	}
	if len(leftovers(t, work)) == 0 {
		t.Fatal("the anchors must spill to a temporary file")
	}
	_, err = writer.Close()
	mustWrite(t, err)
	if names := leftovers(t, work); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
	content, err := os.ReadFile(path)
	mustWrite(t, err)
	if _, found := unzipAll(t, content)["xl/charts/chart64.xml"]; !found {
		t.Fatal("chart64.xml is missing")
	}
}

func TestOutputErrorWithChartsLeavesNoTemporaryFile(t *testing.T) {
	for _, limit := range []int{0, 1000, 4000, 9000} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			folder := t.TempDir()
			writer, err := NewWriter(&failAfterWriter{limit: limit}, Options{TempDir: folder, WidthSampleRows: 1})
			mustWrite(t, err)
			rows := make([]map[string]any, 3000)
			for index := range rows {
				rows[index] = map[string]any{"a": fmt.Sprintf("r%d", index), "b": index}
			}
			failure := writer.WriteObjects(rows, securityColumns...)
			for index := 0; index < 30 && failure == nil; index++ {
				failure = writer.AddChart("D1", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B"}}})
			}
			if failure == nil {
				_, failure = writer.Close()
			}
			if failure == nil || !strings.Contains(failure.Error(), "disk full") {
				t.Fatalf("want a disk error, got %v", failure)
			}
			if names := leftovers(t, folder); len(names) != 0 {
				t.Fatalf("left over %v", names)
			}
		})
	}
}

func TestAChartIsRefusedAfterCloseAndAfterAbort(t *testing.T) {
	writer := discardWriter(t)
	_, err := writer.Close()
	mustWrite(t, err)
	if err := writer.AddChart("D1", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B"}}}); err == nil {
		t.Fatal("AddChart must fail after Close")
	}
}

func TestRangeParserKeepsNpmVerdicts(t *testing.T) {
	accepted := map[string]chartReference{
		"B":          {wholeColumn: true, firstColumn: 1, lastColumn: 1},
		"$B":         {wholeColumn: true, firstColumn: 1, lastColumn: 1},
		"XFD":        {wholeColumn: true, firstColumn: 16383, lastColumn: 16383},
		"B2":         {firstColumn: 1, firstRow: 1, lastColumn: 1, lastRow: 1},
		"B2:B13":     {firstColumn: 1, firstRow: 1, lastColumn: 1, lastRow: 12},
		"$B$13:$B$2": {firstColumn: 1, firstRow: 1, lastColumn: 1, lastRow: 12},
		"B3:E3":      {firstColumn: 1, firstRow: 2, lastColumn: 4, lastRow: 2},
		"E3:B3":      {firstColumn: 1, firstRow: 2, lastColumn: 4, lastRow: 2},
		"XFD1048576": {firstColumn: 16383, firstRow: 1048575, lastColumn: 16383, lastRow: 1048575},
	}
	for text, want := range accepted {
		got, err := parseChartReference(text, "x")
		if err != nil || got != want {
			t.Errorf("%q: %+v, %v; want %+v", text, got, err, want)
		}
	}
	messages := map[string]string{
		"A0":                    `x: "A0" is outside the sheet. The last cell is XFD1048576.`,
		"B2:C9":                 `x: "B2:C9" has more than one column and more than one row. A series is one column or one row.`,
		"XFE":                   `x: the column "XFE" is past XFD`,
		"sheet1!A1":             `x: "sheet1!A1" is not a column such as B or a range such as B2:B13 (capital letters, no sheet name)`,
		strings.Repeat("A", 41): `x: the range is too long`,
	}
	for text, want := range messages {
		_, err := parseChartReference(text, "x")
		if got := chartErrorOf(t, err); got.Code != CodeBadRange || got.Message != want {
			t.Errorf("%q: %q, want %q", text, got.Message, want)
		}
	}
}
