package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

const (
	maxRows         = 6
	dataRowsPerPage = maxRows - 1
	orderCount      = 12
)

type order struct {
	ID       int
	Customer string
	Total    float64
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	path, err := exampledb.OutputPath("14-split-across-sheets.xlsx")
	if err != nil {
		return err
	}
	orders := make([]order, 0, orderCount)
	for id := 1; id <= orderCount; id++ {
		orders = append(orders, order{ID: id, Customer: "Customer " + strconv.Itoa(id%7+1), Total: float64(id) * 12.5})
	}
	writer, err := xlsx.CreateFile(path, xlsx.Options{
		SheetName:    "Orders 1",
		MaxRows:      maxRows,
		ExpectedRows: min(dataRowsPerPage, len(orders)),
	})
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	if err := writeOrders(writer, orders); err != nil {
		return errors.Join(err, writer.Abort(err))
	}
	result, err := writer.Close()
	if err != nil {
		return fmt.Errorf("close writer: %w", err)
	}
	for _, sheet := range result.Sheets {
		fmt.Printf("%s: %d rows\n", sheet.Name, sheet.Rows)
	}
	fmt.Printf("Wrote %d rows in %d sheets\n", result.Rows, len(result.Sheets))
	return nil
}

func writeOrders(writer *xlsx.Writer, orders []order) error {
	written := 0
	sheetNumber := 1
	for written < len(orders) {
		if written > 0 {
			sheetNumber++
			err := writer.AddSheet("Orders "+strconv.Itoa(sheetNumber),
				xlsx.WithExpectedRows(min(dataRowsPerPage, len(orders)-written)))
			if err != nil {
				return fmt.Errorf("add sheet: %w", err)
			}
		}
		if err := writer.WriteHeaderRows(headerRows()); err != nil {
			return fmt.Errorf("write header: %w", err)
		}
		take := min(writer.RemainingRows(), len(orders)-written)
		if err := writer.WriteRows(dataRows(orders[written : written+take])); err != nil {
			return fmt.Errorf("write rows: %w", err)
		}
		written += take
	}
	return nil
}

func headerRows() []xlsx.Row {
	bold := xlsx.Style{FontWeight: "bold"}
	return []xlsx.Row{{Header: true, Cells: []xlsx.Cell{
		{Value: xlsx.Text("ID"), Style: bold},
		{Value: xlsx.Text("Customer"), Style: bold},
		{Value: xlsx.Text("Total"), Style: bold},
	}}}
}

func dataRows(orders []order) []xlsx.Row {
	rows := make([]xlsx.Row, 0, len(orders))
	for _, o := range orders {
		rows = append(rows, xlsx.Row{Cells: []xlsx.Cell{
			{Value: xlsx.Int(int64(o.ID))},
			{Value: xlsx.Text(o.Customer)},
			{Value: xlsx.Number(o.Total), Style: xlsx.Style{NumberFormat: "#,##0.00"}},
		}})
	}
	return rows
}
