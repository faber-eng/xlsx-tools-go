package main

import (
	"errors"
	"fmt"
	"os"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

type order struct {
	Number   string
	Customer string
	Status   string
	Amount   float64
}

const pageSize = 2

var columns = []xlsx.ObjectColumn{
	{Key: "number", Header: "Order", Style: xlsx.Style{FontWeight: "bold"}},
	{Key: "customer", Header: "Customer"},
	{Key: "status", Header: "Status", List: []string{"Open", "Shipped", "Cancelled"}},
	{Key: "amount", Header: "Amount", Type: xlsx.TypeNumber, Format: "#,##0.00"},
	{Key: "page", Header: "Order page"},
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	path, err := exampledb.OutputPath("13-order-form-with-lists.xlsx")
	if err != nil {
		return err
	}
	writer, err := xlsx.CreateFile(path, xlsx.Options{
		SheetName:    "Orders",
		ColumnWidths: []float64{12, 20, 12, 14, 14},
		FreezeRows:   1,
		AutoFilter:   true,
	})
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	if err := writeOrders(writer, loadOrders()); err != nil {
		return errors.Join(err, writer.Abort(err))
	}
	result, err := writer.Close()
	if err != nil {
		return fmt.Errorf("close writer: %w", err)
	}
	fmt.Printf("Wrote %d rows\n", result.Rows)
	return nil
}

func writeOrders(writer *xlsx.Writer, orders []order) error {
	total := 0.0
	for start := 0; start < len(orders); start += pageSize {
		page := orders[start:min(start+pageSize, len(orders))]
		objects := make([]map[string]any, 0, len(page))
		for _, o := range page {
			total += o.Amount
			objects = append(objects, map[string]any{
				"number":   o.Number,
				"customer": o.Customer,
				"status":   o.Status,
				"amount":   o.Amount,
				"page":     xlsx.Link("https://example.com/orders/" + o.Number).WithText(xlsx.Text("Open")),
			})
		}
		if err := writer.WriteObjects(objects, columns...); err != nil {
			return fmt.Errorf("write page: %w", err)
		}
	}
	const firstDataRow = 2
	lastDataRow := writer.RowCount()
	totalRow := map[string]any{
		"customer": "Total",
		"amount":   xlsx.Formula(fmt.Sprintf("SUM(D%d:D%d)", firstDataRow, lastDataRow)).WithResult(xlsx.Number(total)),
	}
	if err := writer.WriteObjects([]map[string]any{totalRow}, columns...); err != nil {
		return fmt.Errorf("write total row: %w", err)
	}
	return nil
}

func loadOrders() []order {
	return []order{
		{"SO-1001", "Nusa Trading", "Open", 3597},
		{"SO-1002", "Kopi Hijau", "Shipped", 648.5},
		{"SO-1003", "Laut Biru", "Open", 1113.5},
		{"SO-1004", "Sinar Mas Kecil", "Cancelled", 1319.4},
		{"SO-1005", "Tani Makmur", "Shipped", 275},
	}
}
