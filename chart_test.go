package xlsx

import (
	"bytes"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var monthColumns = []ObjectColumn{{Key: "month", Header: "Month"}, {Key: "revenue", Header: "Revenue"}, {Key: "cost", Header: "Cost"}}

func monthObjects(count int) []map[string]any {
	objects := make([]map[string]any, count)
	for index := range objects {
		objects[index] = map[string]any{"month": fmt.Sprintf("M%d", index+1), "revenue": index * 10, "cost": index * 4}
	}
	return objects
}

func buildCharts(t testing.TB, options Options, write func(writer *Writer)) imageBuild {
	t.Helper()
	return buildImages(t, options, write)
}

func mustWrite(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func oneChart(t testing.TB, chart Chart) imageBuild {
	t.Helper()
	return buildCharts(t, Options{}, func(writer *Writer) {
		mustWrite(t, writer.WriteObjects(monthObjects(12), monthColumns...))
		if chart.Series == nil {
			chart.Series = []ChartSeries{{Values: "B"}}
		}
		if chart.Type == "" {
			chart.Type = ChartColumn
		}
		mustWrite(t, writer.AddChart("F2", chart))
	})
}

func assertOrder(t testing.TB, xml string, tags ...string) {
	t.Helper()
	last := -1
	for _, tag := range tags {
		at := strings.Index(xml[last+1:], tag)
		if at < 0 {
			t.Fatalf("%s is missing or out of order in %.400s", tag, xml)
		}
		last += 1 + at
	}
}

func assertContains(t testing.TB, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %.600s", want, text)
		}
	}
}

func assertAbsent(t testing.TB, text string, unwanted ...string) {
	t.Helper()
	for _, bad := range unwanted {
		if strings.Contains(text, bad) {
			t.Fatalf("unexpected %q in %.600s", bad, text)
		}
	}
}

func TestColumnChartHasPartsRelationshipsAndReferences(t *testing.T) {
	built := oneChart(t, Chart{Type: ChartColumn, Categories: "A", Series: []ChartSeries{{Values: "B"}, {Values: "C"}}})
	chart := string(built.parts["xl/charts/chart1.xml"])
	assertContains(t, chart,
		`<c:barDir val="col"/><c:grouping val="clustered"/><c:varyColors val="0"/>`,
		`<c:f>'Sheet1'!$B$1</c:f>`, `<c:f>'Sheet1'!$B$2:$B$13</c:f>`, `<c:f>'Sheet1'!$C$2:$C$13</c:f>`,
		`<c:cat><c:strRef><c:f>'Sheet1'!$A$2:$A$13</c:f>`, `<c:roundedCorners val="0"/>`, `<c:autoTitleDeleted val="1"/>`, `<c:delete val="0"/>`)
	assertAbsent(t, chart, "Cache")
	assertContains(t, string(built.parts["[Content_Types].xml"]),
		`<Override PartName="/xl/charts/chart1.xml" ContentType="application/vnd.openxmlformats-officedocument.drawingml.chart+xml"/>`)
	assertContains(t, string(built.parts["xl/drawings/_rels/drawing1.xml.rels"]),
		`Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/chart" Target="../charts/chart1.xml"`)
	drawing := string(built.parts["xl/drawings/drawing1.xml"])
	assertContains(t, drawing, `<xdr:oneCellAnchor>`, `<xdr:graphicFrame macro="">`, fmt.Sprintf(`<xdr:ext cx="%d" cy="%d"/>`, 480*9525, 288*9525))
	assertContains(t, string(built.parts["xl/worksheets/sheet1.xml"]), `<drawing r:id="rId1"/>`)
	if len(built.parts) != 5+1+3+1 {
		t.Fatalf("%d parts", len(built.parts))
	}
	if built.result.Images != 0 || built.result.SkippedImages != 0 {
		t.Fatalf("result %+v", built.result)
	}
	for name := range built.parts {
		if strings.HasPrefix(name, "xl/media/") {
			t.Fatalf("unexpected %s", name)
		}
	}
}

func TestChartSeriesFollowSchemaOrderAndOfficePalette(t *testing.T) {
	series := make([]ChartSeries, 8)
	for index := range series {
		series[index] = ChartSeries{Values: "B"}
	}
	chart := string(oneChart(t, Chart{Type: ChartColumn, Categories: "A", DataLabels: LabelsValue, Series: series}).parts["xl/charts/chart1.xml"])
	first := chart[strings.Index(chart, "<c:ser>"):strings.Index(chart, "</c:ser>")]
	assertOrder(t, first, "<c:idx", "<c:order", "<c:tx>", "<c:spPr>", "<c:invertIfNegative", "<c:dLbls>", "<c:cat>", "<c:val>")
	colors := regexp.MustCompile(`<c:ser>.*?<a:srgbClr val="([0-9A-F]{6})"`).FindAllStringSubmatch(chart, -1)
	var got []string
	for _, match := range colors {
		got = append(got, match[1])
	}
	want := "4472C4 ED7D31 A5A5A5 FFC000 5B9BD5 70AD47 4472C4 ED7D31"
	if strings.Join(got, " ") != want {
		t.Fatalf("colors %v", got)
	}
	assertOrder(t, chart, "<c:roundedCorners", "<c:chart>", "<c:autoTitleDeleted", "<c:plotArea>", "<c:barChart>", "<c:gapWidth", "<c:axId", "<c:catAx>", "<c:valAx>", "<c:legend>", "<c:plotVisOnly", "<c:dispBlanksAs")
}

func TestChartColorOptionReplacesThePaletteAndIsNormalized(t *testing.T) {
	chart := string(oneChart(t, Chart{Series: []ChartSeries{{Values: "B", Color: "#ff0000"}, {Values: "C", Color: "00ff00"}}}).parts["xl/charts/chart1.xml"])
	assertContains(t, chart, `<a:srgbClr val="FF0000"/>`, `<a:srgbClr val="00FF00"/>`)
}

func TestStackedAndBarCharts(t *testing.T) {
	stacked := string(oneChart(t, Chart{Type: ChartColumn, Grouping: ChartStacked, Series: []ChartSeries{{Values: "B"}, {Values: "C"}}}).parts["xl/charts/chart1.xml"])
	assertContains(t, stacked, `<c:grouping val="stacked"/>`, `<c:gapWidth val="150"/><c:overlap val="100"/><c:axId`)
	bar := string(oneChart(t, Chart{Type: ChartBar}).parts["xl/charts/chart1.xml"])
	assertContains(t, bar, `<c:barDir val="bar"/><c:grouping val="clustered"/>`, `<c:axPos val="l"/>`, `<c:axPos val="b"/>`)
	assertAbsent(t, bar, "<c:overlap")
}

func TestLineChartMarkers(t *testing.T) {
	with := string(oneChart(t, Chart{Type: ChartLine}).parts["xl/charts/chart1.xml"])
	assertContains(t, with, `<c:grouping val="standard"/>`, `<c:symbol val="circle"/>`, `<c:smooth val="0"/></c:ser><c:marker val="1"/>`)
	plain := string(oneChart(t, Chart{Type: ChartLine, NoMarkers: true}).parts["xl/charts/chart1.xml"])
	assertContains(t, plain, `<c:symbol val="none"/>`, `<c:marker val="0"/>`)
	line := with[strings.Index(with, "<c:ser>"):strings.Index(with, "</c:ser>")]
	assertOrder(t, line, "<c:idx", "<c:order", "<c:tx>", "<c:spPr>", "<c:marker>", "<c:val>", "<c:smooth")
}

func TestPieChart(t *testing.T) {
	chart := string(oneChart(t, Chart{Type: ChartPie, Categories: "A", DataLabels: LabelsPercent, NumberFormat: "0.0%"}).parts["xl/charts/chart1.xml"])
	assertContains(t, chart, `<c:pieChart><c:varyColors val="1"/>`,
		`<c:showVal val="0"/><c:showCatName val="0"/><c:showSerName val="0"/><c:showPercent val="1"/>`, `<c:numFmt formatCode="0.0%" sourceLinked="0"/>`)
	assertAbsent(t, chart, "<c:catAx>", "<c:valAx>", "<a:srgbClr")
	assertOrder(t, chart, "<c:pieChart>", "<c:ser>", "<c:cat>", "<c:val>", "<c:firstSliceAng", "</c:pieChart>", "<c:legend>")
}

func TestTitlesLegendGridlinesAndNumberFormat(t *testing.T) {
	chart := string(oneChart(t, Chart{
		Title: "Sales & <costs>", XAxisTitle: "Month", YAxisTitle: "Amount", Legend: LegendBottom, NoGridlines: true, NumberFormat: `#,##0 "units"`,
	}).parts["xl/charts/chart1.xml"])
	assertContains(t, chart, `<a:t>Sales &amp; &lt;costs&gt;</a:t>`, `<c:autoTitleDeleted val="0"/>`, `<a:t>Month</a:t>`, `<a:t>Amount</a:t>`,
		`<c:legendPos val="b"/>`, `<c:numFmt formatCode="#,##0 &quot;units&quot;" sourceLinked="0"/>`)
	assertAbsent(t, chart, "<c:majorGridlines")
	assertOrder(t, chart[strings.Index(chart, "<c:valAx>"):], "<c:axId", "<c:scaling>", "<c:delete", "<c:axPos", "<c:title>", "<c:numFmt", "<c:majorTickMark", "<c:crossAx", "<c:crossBetween")
	assertAbsent(t, string(oneChart(t, Chart{Legend: LegendNone}).parts["xl/charts/chart1.xml"]), "<c:legend>")
	assertContains(t, string(oneChart(t, Chart{}).parts["xl/charts/chart1.xml"]), "<c:majorGridlines>")
}

func TestLiteralSeriesNameReplacesTheHeaderReference(t *testing.T) {
	chart := string(oneChart(t, Chart{Series: []ChartSeries{{Values: "B", Name: "Sales"}, {Values: "C"}}}).parts["xl/charts/chart1.xml"])
	assertContains(t, chart, `<c:tx><c:v>Sales</c:v></c:tx>`, `<c:tx><c:strRef><c:f>'Sheet1'!$C$1</c:f></c:strRef></c:tx>`)
}

func TestRangeResolverFormsAndNormalization(t *testing.T) {
	chart := string(oneChart(t, Chart{
		Categories: "$A$2:$A$5",
		Series:     []ChartSeries{{Key: "cost"}, {Values: "B2:B5"}, {Values: "B3:E3"}, {Values: "D9:D2"}, {Values: "C4"}},
	}).parts["xl/charts/chart1.xml"])
	assertContains(t, chart, `<c:f>'Sheet1'!$C$2:$C$13</c:f>`, `<c:f>'Sheet1'!$B$2:$B$5</c:f>`, `<c:f>'Sheet1'!$B$3:$E$3</c:f>`,
		`<c:f>'Sheet1'!$D$2:$D$9</c:f>`, `<c:f>'Sheet1'!$C$4</c:f>`, `<c:cat><c:strRef><c:f>'Sheet1'!$A$2:$A$5</c:f>`)
}

func TestHeaderRowsMoveTheFirstDataRow(t *testing.T) {
	built := buildCharts(t, Options{}, func(writer *Writer) {
		mustWrite(t, writer.WriteHeader(`<tr><th colspan="2">Group</th></tr><tr><th>Name</th><th>Total</th></tr>`))
		mustWrite(t, writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("a")}, {Value: Int(1)}}}, {Cells: []Cell{{Value: Text("b")}, {Value: Int(2)}}}}))
		mustWrite(t, writer.AddChart("D1", Chart{Type: ChartColumn, Categories: "A", Series: []ChartSeries{{Values: "B"}}}))
	})
	assertContains(t, string(built.parts["xl/charts/chart1.xml"]), `<c:f>'Sheet1'!$B$3:$B$4</c:f>`, `<c:f>'Sheet1'!$B$2</c:f>`)
}

func TestNoHeaderRowsGivesNoDefaultName(t *testing.T) {
	built := buildCharts(t, Options{}, func(writer *Writer) {
		mustWrite(t, writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("a")}, {Value: Int(1)}}}, {Cells: []Cell{{Value: Text("b")}, {Value: Int(2)}}}}))
		mustWrite(t, writer.AddChart("D1", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B"}}}))
	})
	chart := string(built.parts["xl/charts/chart1.xml"])
	assertContains(t, chart, `<c:f>'Sheet1'!$B$1:$B$2</c:f>`)
	assertAbsent(t, chart, "<c:tx>")
}

func TestSheetWithoutDataRowsGivesTheFirstDataRow(t *testing.T) {
	built := buildCharts(t, Options{}, func(writer *Writer) {
		mustWrite(t, writer.WriteHeader(`<tr><th>A</th><th>B</th></tr>`))
		mustWrite(t, writer.AddChart("D1", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B"}}}))
	})
	assertContains(t, string(built.parts["xl/charts/chart1.xml"]), `<c:f>'Sheet1'!$B$2:$B$2</c:f>`)
	empty := buildCharts(t, Options{}, func(writer *Writer) {
		mustWrite(t, writer.AddChart("D1", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B"}}}))
	})
	assertContains(t, string(empty.parts["xl/charts/chart1.xml"]), `<c:f>'Sheet1'!$B$1:$B$1</c:f>`)
}

func TestChartOnASummarySheetReadsAClosedDataSheet(t *testing.T) {
	built := buildCharts(t, Options{}, func(writer *Writer) {
		mustWrite(t, writer.WriteObjects(monthObjects(5), monthColumns...))
		mustWrite(t, writer.AddSheet("Summary", AtPosition(0)))
		mustWrite(t, writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("Dashboard")}}}}))
		mustWrite(t, writer.AddChart("C2", Chart{Type: ChartBar, DataSheet: "sheet1", Categories: "A", Series: []ChartSeries{{Key: "revenue"}}}))
		mustWrite(t, writer.AddChart("C20", Chart{Type: ChartLine, DataSheet: "Sheet1", Series: []ChartSeries{{Values: "C"}}}))
	})
	if names := fmt.Sprint(built.result.Sheets); names != "[{Summary 1} {Sheet1 6}]" {
		t.Fatalf("sheets %s", names)
	}
	assertContains(t, string(built.parts["xl/charts/chart1.xml"]), `<c:f>'Sheet1'!$B$2:$B$6</c:f>`)
	assertContains(t, string(built.parts["xl/charts/chart2.xml"]), `<c:f>'Sheet1'!$C$2:$C$6</c:f>`)
	assertContains(t, string(built.parts["xl/worksheets/_rels/sheet2.xml.rels"]), "drawing1.xml")
	assertAbsent(t, string(built.parts["xl/worksheets/sheet1.xml"]), "<drawing")
}

func TestChartsAreNumberedAcrossSheetsInPlacementOrder(t *testing.T) {
	built := buildCharts(t, Options{}, func(writer *Writer) {
		mustWrite(t, writer.WriteObjects(monthObjects(3), monthColumns...))
		mustWrite(t, writer.AddChart("F1", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B"}}}))
		mustWrite(t, writer.AddSheet("Second", AtPosition(0)))
		mustWrite(t, writer.WriteObjects(monthObjects(4), monthColumns...))
		mustWrite(t, writer.AddChart("F1", Chart{Type: ChartLine, Series: []ChartSeries{{Values: "B"}}}))
		mustWrite(t, writer.AddChart("F20", Chart{Type: ChartPie, Series: []ChartSeries{{Values: "C"}}}))
		mustWrite(t, writer.AddSheet("Third"))
		mustWrite(t, writer.WriteObjects(monthObjects(2), monthColumns...))
		mustWrite(t, writer.AddChart("F1", Chart{Type: ChartBar, DataSheet: "Sheet1", Series: []ChartSeries{{Values: "B"}}}))
	})
	part := func(number int) string { return string(built.parts[fmt.Sprintf("xl/charts/chart%d.xml", number)]) }
	assertContains(t, part(1), `<c:barDir val="col"/>`, `'Sheet1'!$B$2:$B$4`)
	assertContains(t, part(2), `<c:lineChart>`, `'Second'!$B$2:$B$5`)
	assertContains(t, part(3), `<c:pieChart>`)
	assertContains(t, part(4), `<c:barDir val="bar"/>`, `'Sheet1'!$B$2:$B$4`)
	rels := string(built.parts["xl/drawings/_rels/drawing2.xml.rels"])
	assertContains(t, rels, "chart2.xml", "chart3.xml")
	types := string(built.parts["[Content_Types].xml"])
	for number := 1; number <= 4; number++ {
		assertContains(t, types, fmt.Sprintf("/xl/charts/chart%d.xml", number))
	}
	assertAbsent(t, types, "/xl/charts/chart5.xml")
}

func TestPicturesAndChartsShareOneDrawing(t *testing.T) {
	built := buildCharts(t, Options{}, func(writer *Writer) {
		mustWrite(t, writer.WriteObjects(monthObjects(3), monthColumns...))
		mustWrite(t, writer.AddImage(ImageBytes(buildPNG(8, 8)), "F1"))
		mustWrite(t, writer.AddChart("F5", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B"}}}))
		mustWrite(t, writer.AddImage(ImageBytes(buildPNG(9, 9)), "F25"))
		mustWrite(t, writer.AddImage(ImageBytes(buildPNG(8, 8)), "H25"))
		mustWrite(t, writer.AddChart("F30", Chart{Type: ChartPie, Series: []ChartSeries{{Values: "C"}}}))
	})
	drawing := string(built.parts["xl/drawings/drawing1.xml"])
	var ids []string
	for _, match := range regexp.MustCompile(`<xdr:cNvPr id="(\d+)" name="([^"]+)"`).FindAllStringSubmatch(drawing, -1) {
		ids = append(ids, match[1]+":"+match[2])
	}
	if got := strings.Join(ids, ","); got != "2:Picture 1,3:Chart 2,4:Picture 3,5:Picture 4,6:Chart 5" {
		t.Fatalf("shape ids %s", got)
	}
	var relationships []string
	for _, match := range regexp.MustCompile(`r:(?:embed|id)="(rId\d+)"`).FindAllStringSubmatch(drawing, -1) {
		relationships = append(relationships, match[1])
	}
	if got := strings.Join(relationships, ","); got != "rId1,rId2,rId3,rId1,rId4" {
		t.Fatalf("relationships %s", got)
	}
	rels := string(built.parts["xl/drawings/_rels/drawing1.xml.rels"])
	base := "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	assertContains(t, rels,
		`Id="rId1" Type="`+base+`image" Target="../media/image1.png"`,
		`Id="rId2" Type="`+base+`chart" Target="../charts/chart1.xml"`,
		`Id="rId3" Type="`+base+`image" Target="../media/image2.png"`,
		`Id="rId4" Type="`+base+`chart" Target="../charts/chart2.xml"`)
	if built.result.Images != 3 {
		t.Fatalf("images %d", built.result.Images)
	}
}

func TestChartAnchorXMLAndRelationships(t *testing.T) {
	anchor := string(appendChartAnchor(nil, 7, 3, 5, 9, 11, 13, pixelSize{300, 200}))
	if !strings.HasPrefix(anchor, fmt.Sprintf("<xdr:oneCellAnchor><xdr:from><xdr:col>5</xdr:col><xdr:colOff>%d</xdr:colOff><xdr:row>9</xdr:row>", 11*9525)) {
		t.Fatalf("anchor %s", anchor)
	}
	assertContains(t, anchor, `<xdr:cNvPr id="7" name="Chart 6"/>`, `r:id="rId3"`)
	sheet := &drawingSheet{relationships: []drawingRelationship{{kind: chartRelationship, target: 4}}}
	want := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/chart" Target="../charts/chart4.xml"/></Relationships>`
	if got := sheet.relationshipsXML(func(int) string { return "x" }); got != want {
		t.Fatalf("relationships %s", got)
	}
	built := oneChartAt(t, Chart{Type: ChartColumn, Width: 640, Height: 360, OffsetX: 5, OffsetY: 6}, "AB10")
	drawing := string(built.parts["xl/drawings/drawing1.xml"])
	assertContains(t, drawing, fmt.Sprintf(`<xdr:col>27</xdr:col><xdr:colOff>%d</xdr:colOff><xdr:row>9</xdr:row><xdr:rowOff>%d</xdr:rowOff>`, 5*9525, 6*9525),
		fmt.Sprintf(`<xdr:ext cx="%d" cy="%d"/>`, 640*9525, 360*9525))
}

func oneChartAt(t testing.TB, chart Chart, cell string) imageBuild {
	t.Helper()
	return buildCharts(t, Options{}, func(writer *Writer) {
		mustWrite(t, writer.WriteObjects(monthObjects(12), monthColumns...))
		chart.Series = []ChartSeries{{Values: "B"}}
		mustWrite(t, writer.AddChart(cell, chart))
	})
}

func TestRowsReadBackTheSameWithAndWithoutCharts(t *testing.T) {
	folder := t.TempDir()
	write := func(name string, withChart bool) string {
		path := filepath.Join(folder, name)
		writer, err := CreateFile(path, Options{})
		mustWrite(t, err)
		mustWrite(t, writer.WriteObjects(monthObjects(40), monthColumns...))
		if withChart {
			mustWrite(t, writer.AddChart("F2", Chart{Type: ChartColumn, Categories: "A", Series: []ChartSeries{{Values: "B"}, {Values: "C"}}}))
		}
		mustWrite(t, writer.AddSheet("Two"))
		mustWrite(t, writer.WriteObjects(monthObjects(3), monthColumns...))
		_, err = writer.Close()
		mustWrite(t, err)
		return path
	}
	read := func(path, sheet string) string {
		var text strings.Builder
		for row, err := range ReadRows(path, ReadOptions{Sheet: SheetByName(sheet)}) {
			mustWrite(t, err)
			fmt.Fprintln(&text, row.Number, row.Values)
		}
		return text.String()
	}
	with, without := write("with.xlsx", true), write("without.xlsx", false)
	if lines := strings.Count(read(with, "Sheet1"), "\n"); lines != 41 {
		t.Fatalf("%d rows", lines)
	}
	for _, sheet := range []string{"Sheet1", "Two"} {
		if read(with, sheet) != read(without, sheet) {
			t.Fatalf("rows of %s differ", sheet)
		}
	}
}

func TestChartErrorHasCodeAndMessage(t *testing.T) {
	err := newChartError(CodeBadRange, "x")
	if err.Code != "BAD_RANGE" || err.Message != "x" || err.Error() != "xlsx: x" {
		t.Fatalf("%+v", err)
	}
}

func TestChartTempFolderIsGoneAfterClose(t *testing.T) {
	folder := t.TempDir()
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{TempDir: folder})
	mustWrite(t, err)
	mustWrite(t, writer.WriteObjects(monthObjects(3), monthColumns...))
	for range 64 {
		mustWrite(t, writer.AddChart("D1", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B"}}}))
	}
	if writer.workbook.images != nil {
		t.Fatal("a workbook with charts and no pictures must not make an image store")
	}
	result, err := writer.Close()
	mustWrite(t, err)
	if result.Images != 0 {
		t.Fatalf("images %d", result.Images)
	}
	if names := leftovers(t, folder); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
}
