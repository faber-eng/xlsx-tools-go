package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

const (
	pageSize    = 5
	headerStyle = "background-color:#6f42c1; color:#ffffff; font-weight:bold"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	path, err := exampledb.OutputPath("03-grouped-rowspan.xlsx")
	if err != nil {
		return err
	}
	orders, err := exampledb.LoadOrders()
	if err != nil {
		return err
	}
	writer, err := xlsx.CreateFile(path, xlsx.Options{SheetName: "Orders"})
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
	fmt.Printf("Wrote %d rows to %s\n", result.Rows, path)
	return nil
}

func writeOrders(writer *xlsx.Writer, orders []exampledb.Order) error {
	if err := writer.WriteHeader(headerHTML()); err != nil {
		return fmt.Errorf("write header: %w", err)
	}
	currentOrderID := 0
	for page := range exampledb.KeysetPages(orders, pageSize) {
		var rows strings.Builder
		for _, line := range page {
			startsOrder := line.OrderID != currentOrderID
			currentOrderID = line.OrderID
			rows.WriteString(lineHTML(line, startsOrder))
		}
		if err := writer.WriteChunk(rows.String()); err != nil {
			return fmt.Errorf("write page: %w", err)
		}
	}
	return nil
}

func headerHTML() string {
	var header strings.Builder
	header.WriteString("<tr>")
	for _, title := range [...]string{"Order", "Customer", "Ordered at", "Product", "Quantity", "Unit price"} {
		header.WriteString(`<th style="` + headerStyle + `">` + xlsx.Escape(title) + "</th>")
	}
	header.WriteString("</tr>")
	return header.String()
}

func lineHTML(line exampledb.Order, startsOrder bool) string {
	var row strings.Builder
	row.WriteString("<tr>")
	if startsOrder {
		row.WriteString(orderCellsHTML(line))
	}
	row.WriteString(`<td class="text-left">` + xlsx.Escape(line.Product) + "</td>")
	row.WriteString("<td>" + strconv.Itoa(line.Quantity) + "</td>")
	row.WriteString(`<td class="text-right">` + exampledb.FormatPlain(line.UnitPrice) + "</td>")
	row.WriteString("</tr>")
	return row.String()
}

func orderCellsHTML(line exampledb.Order) string {
	rowspan := `rowspan="` + strconv.Itoa(line.ItemCount) + `"`
	var cells strings.Builder
	cells.WriteString("<td " + rowspan + ` style="background-color:#f3eefc; font-weight:bold">` + xlsx.Escape(line.OrderNumber) + "</td>")
	cells.WriteString("<td " + rowspan + ` class="text-left">` + xlsx.Escape(line.Customer) + "</td>")
	cells.WriteString("<td " + rowspan + ">" + xlsx.Escape(line.OrderedAt) + "</td>")
	return cells.String()
}
