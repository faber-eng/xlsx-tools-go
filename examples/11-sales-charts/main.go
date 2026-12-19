package main

import (
	"errors"
	"fmt"
	"os"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	path, err := exampledb.OutputPath("11-sales-charts.xlsx")
	if err != nil {
		return err
	}
	writer, err := xlsx.CreateFile(path, xlsx.Options{
		SheetName:    "Sales",
		ColumnWidths: []float64{10, 12, 12, 12},
	})
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	if err := writeWorkbook(writer); err != nil {
		return errors.Join(err, writer.Abort(err))
	}
	result, err := writer.Close()
	if err != nil {
		return fmt.Errorf("close writer: %w", err)
	}
	for _, sheet := range result.Sheets {
		fmt.Printf("%s: %d rows\n", sheet.Name, sheet.Rows)
	}
	return nil
}

func writeWorkbook(writer *xlsx.Writer) error {
	err := writer.WriteObjects(loadSales(),
		xlsx.ObjectColumn{Key: "month", Header: "Month"},
		xlsx.ObjectColumn{Key: "north", Header: "North", Type: xlsx.TypeNumber, Format: "#,##0"},
		xlsx.ObjectColumn{Key: "south", Header: "South", Type: xlsx.TypeNumber, Format: "#,##0"},
		xlsx.ObjectColumn{Key: "west", Header: "West", Type: xlsx.TypeNumber, Format: "#,##0"},
	)
	if err != nil {
		return fmt.Errorf("write sales: %w", err)
	}
	if err := writer.AddSheet("Summary", xlsx.AtPosition(0), xlsx.WithColumnWidths(28)); err != nil {
		return fmt.Errorf("add summary sheet: %w", err)
	}
	title := xlsx.Row{Cells: []xlsx.Cell{{Value: xlsx.Text("Sales by region, January to June")}}}
	if err := writer.WriteRows([]xlsx.Row{title}); err != nil {
		return fmt.Errorf("write title: %w", err)
	}
	err = writer.AddChart("A3", xlsx.Chart{
		Type:         xlsx.ChartColumn,
		DataSheet:    "Sales",
		Categories:   "A",
		Series:       []xlsx.ChartSeries{{Values: "B"}, {Values: "C"}, {Values: "D"}},
		Title:        "Monthly sales by region",
		YAxisTitle:   "Units",
		NumberFormat: "#,##0",
		Legend:       xlsx.LegendBottom,
	})
	if err != nil {
		return fmt.Errorf("add column chart: %w", err)
	}
	err = writer.AddChart("K3", xlsx.Chart{
		Type:       xlsx.ChartPie,
		DataSheet:  "Sales",
		Categories: "B1:D1",
		Series:     []xlsx.ChartSeries{{Values: "B7:D7", Name: "June"}},
		Title:      "Share of June sales",
		DataLabels: xlsx.LabelsPercent,
	})
	if err != nil {
		return fmt.Errorf("add pie chart: %w", err)
	}
	return nil
}

func loadSales() []map[string]any {
	return []map[string]any{
		{"month": "Jan", "north": 120, "south": 95, "west": 70},
		{"month": "Feb", "north": 135, "south": 100, "west": 82},
		{"month": "Mar", "north": 150, "south": 110, "west": 90},
		{"month": "Apr", "north": 142, "south": 125, "west": 96},
		{"month": "May", "north": 160, "south": 130, "west": 104},
		{"month": "Jun", "north": 175, "south": 138, "west": 118},
	}
}
