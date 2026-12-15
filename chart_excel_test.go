package xlsx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type excelChartExpectation struct {
	Type   int `json:"type"`
	Points int `json:"points"`
	Series int `json:"series"`
}

type excelFixture struct {
	File   string                  `json:"file"`
	Sheet  int                     `json:"sheet"`
	Charts []excelChartExpectation `json:"charts"`
}

var excelMonths = []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

var excelColumns = []ObjectColumn{
	{Key: "month", Header: "Month"},
	{Key: "revenue", Header: "Revenue", Format: "#,##0"},
	{Key: "cost", Header: "Cost", Format: "#,##0"},
	{Key: "profit", Header: "Profit", Format: "#,##0"},
}

func excelMonthRows() []map[string]any {
	rows := make([]map[string]any, len(excelMonths))
	for index, month := range excelMonths {
		rows[index] = map[string]any{"month": month, "revenue": 100 + index*10, "cost": 60 + index*5, "profit": 40 + index*5}
	}
	return rows
}

func excelWriter(t *testing.T, folder, name string) (*Writer, string) {
	t.Helper()
	path := filepath.Join(folder, name+".xlsx")
	writer, err := CreateFile(path, Options{SheetName: "Data"})
	mustWrite(t, err)
	mustWrite(t, writer.WriteObjects(excelMonthRows(), excelColumns...))
	return writer, path
}

func TestWriteExcelChartFixtures(t *testing.T) {
	folder := os.Getenv("XLSX_CHART_FIXTURES")
	if folder == "" {
		t.Skip("set XLSX_CHART_FIXTURES to a folder to write the files for conformance/excel/check-charts.ps1")
	}
	mustWrite(t, os.MkdirAll(folder, 0o755))
	var fixtures []excelFixture
	single := func(name string, expected excelChartExpectation, chart Chart) {
		writer, path := excelWriter(t, folder, name)
		mustWrite(t, writer.AddChart("G2", chart))
		_, err := writer.Close()
		mustWrite(t, err)
		fixtures = append(fixtures, excelFixture{File: path, Sheet: 1, Charts: []excelChartExpectation{expected}})
	}
	two := []ChartSeries{{Values: "B"}, {Values: "C"}}
	costProfit := []ChartSeries{{Values: "C"}, {Values: "D"}}
	single("column-clustered", excelChartExpectation{51, 12, 2}, Chart{Type: ChartColumn, Categories: "A", Series: two, Title: "Revenue and cost", XAxisTitle: "Month", YAxisTitle: "Amount"})
	single("column-stacked", excelChartExpectation{52, 12, 2}, Chart{Type: ChartColumn, Grouping: ChartStacked, Categories: "A", Series: costProfit, Legend: LegendBottom})
	single("bar-clustered", excelChartExpectation{57, 12, 1}, Chart{Type: ChartBar, Categories: "A", Series: []ChartSeries{{Values: "B", Color: "#FF0000"}}, DataLabels: LabelsValue, NumberFormat: "#,##0", Legend: LegendNone})
	single("bar-stacked", excelChartExpectation{58, 12, 2}, Chart{Type: ChartBar, Grouping: ChartStacked, Categories: "A", Series: costProfit, NoGridlines: true})
	single("line-markers", excelChartExpectation{65, 12, 3}, Chart{Type: ChartLine, Categories: "A", Series: []ChartSeries{{Values: "B", Name: "Sales"}, {Values: "C"}, {Values: "D"}}, Title: "Trend"})
	single("line-plain", excelChartExpectation{4, 12, 1}, Chart{Type: ChartLine, NoMarkers: true, Categories: "A", Series: []ChartSeries{{Values: "B"}}})
	single("pie", excelChartExpectation{5, 12, 1}, Chart{Type: ChartPie, Categories: "A", Series: []ChartSeries{{Values: "B"}}, DataLabels: LabelsPercent, Title: "Share", Legend: LegendBottom})
	single("key-and-range", excelChartExpectation{51, 12, 2}, Chart{Type: ChartColumn, Categories: "A2:A7", Series: []ChartSeries{{Key: "revenue"}, {Values: "C2:C7", Name: "Cost"}}})

	dashboardWriter, dashboard := excelWriter(t, folder, "dashboard")
	mustWrite(t, dashboardWriter.AddSheet("Team's <summary> & more", AtPosition(0)))
	mustWrite(t, dashboardWriter.WriteRows([]Row{{Cells: []Cell{{Value: Text("Summary")}}}}))
	mustWrite(t, dashboardWriter.AddChart("A3", Chart{Type: ChartColumn, DataSheet: "Data", Categories: "A", Series: []ChartSeries{{Values: "B"}}}))
	mustWrite(t, dashboardWriter.AddChart("A22", Chart{Type: ChartLine, DataSheet: "Data", Categories: "A", Series: []ChartSeries{{Values: "C"}}, Width: 320, Height: 200}))
	_, err := dashboardWriter.Close()
	mustWrite(t, err)
	fixtures = append(fixtures, excelFixture{File: dashboard, Sheet: 1, Charts: []excelChartExpectation{{51, 12, 1}, {65, 12, 1}}})

	mixedWriter, mixed := excelWriter(t, folder, "mixed")
	mustWrite(t, mixedWriter.AddImage(ImageBytes(buildPNG(40, 30)), "G2"))
	mustWrite(t, mixedWriter.AddChart("G6", Chart{Type: ChartBar, Categories: "A", Series: []ChartSeries{{Values: "B"}}}))
	mustWrite(t, mixedWriter.AddImage(ImageBytes(buildPNG(20, 20)), "G30"))
	_, err = mixedWriter.Close()
	mustWrite(t, err)
	fixtures = append(fixtures, excelFixture{File: mixed, Sheet: 1, Charts: []excelChartExpectation{{57, 12, 1}}})

	manifest, err := json.MarshalIndent(fixtures, "", "  ")
	mustWrite(t, err)
	mustWrite(t, os.WriteFile(filepath.Join(folder, "manifest.json"), manifest, 0o644))
}
