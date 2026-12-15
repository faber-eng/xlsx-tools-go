package main

import (
	"errors"
	"fmt"
	"os"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

const pageSize = 10

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	path, err := exampledb.OutputPath("09-charts.xlsx")
	if err != nil {
		return err
	}
	sales, err := exampledb.LoadRegionSales()
	if err != nil {
		return err
	}
	writer, err := xlsx.CreateFile(path, xlsx.Options{SheetName: "Sales"})
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	if err := writeCharts(writer, sales); err != nil {
		return errors.Join(err, writer.Abort(err))
	}
	result, err := writer.Close()
	if err != nil {
		return fmt.Errorf("close writer: %w", err)
	}
	fmt.Printf("Wrote %d rows in %d sheets to %s\n", result.Rows, len(result.Sheets), path)
	return nil
}

func writeCharts(writer *xlsx.Writer, sales []exampledb.RegionSales) error {
	columns := []xlsx.ObjectColumn{
		{Key: "branch", Header: "Branch"},
		{Key: "q1", Header: "Q1", Format: "#,##0"},
		{Key: "q2", Header: "Q2", Format: "#,##0"},
		{Key: "q3", Header: "Q3", Format: "#,##0"},
		{Key: "q4", Header: "Q4", Format: "#,##0"},
	}
	for page := range exampledb.KeysetPages(sales, pageSize) {
		objects := make([]map[string]any, 0, len(page))
		for _, sale := range page {
			objects = append(objects, map[string]any{"branch": sale.Branch, "q1": sale.Q1, "q2": sale.Q2, "q3": sale.Q3, "q4": sale.Q4})
		}
		if err := writer.WriteObjects(objects, columns...); err != nil {
			return fmt.Errorf("write objects: %w", err)
		}
	}
	err := writer.AddChart("G2", xlsx.Chart{
		Type:         xlsx.ChartColumn,
		Categories:   "A",
		Series:       []xlsx.ChartSeries{{Key: "q1"}, {Key: "q2"}},
		Title:        "Sales by branch",
		YAxisTitle:   "Amount",
		NumberFormat: "#,##0",
	})
	if err != nil {
		return fmt.Errorf("add column chart: %w", err)
	}
	if err := writer.AddSheet("Summary", xlsx.AtPosition(0)); err != nil {
		return fmt.Errorf("add sheet: %w", err)
	}
	if err := writer.WriteRows([]xlsx.Row{{Cells: []xlsx.Cell{{Value: xlsx.Text("Sales summary")}}}}); err != nil {
		return fmt.Errorf("write row: %w", err)
	}
	err = writer.AddChart("A3", xlsx.Chart{
		Type:       xlsx.ChartLine,
		DataSheet:  "Sales",
		Categories: "A",
		Series:     []xlsx.ChartSeries{{Values: "B", Color: "#1F77B4"}, {Values: "E", Color: "#2CA02C"}},
		Title:      "First and last quarter",
		Legend:     xlsx.LegendBottom,
	})
	if err != nil {
		return fmt.Errorf("add line chart: %w", err)
	}
	err = writer.AddChart("K3", xlsx.Chart{
		Type:       xlsx.ChartPie,
		DataSheet:  "Sales",
		Categories: "A",
		Series:     []xlsx.ChartSeries{{Values: "C"}},
		DataLabels: xlsx.LabelsPercent,
		Title:      "Q2 share",
	})
	if err != nil {
		return fmt.Errorf("add pie chart: %w", err)
	}
	return nil
}
