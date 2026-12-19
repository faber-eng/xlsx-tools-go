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

type line struct {
	OrderNumber string
	Customer    string
	OrderedAt   string
	Product     string
	Quantity    int
	UnitPrice   string
}

const (
	pageSize    = 4
	headerStyle = "background-color:#1f4e79; color:#ffffff; font-weight:bold"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	path, err := exampledb.OutputPath("10-merged-header-and-groups.xlsx")
	if err != nil {
		return err
	}
	writer, err := xlsx.CreateFile(path, xlsx.Options{
		SheetName:    "Orders",
		ColumnWidths: []float64{12, 18, 14, 14, 10, 12},
	})
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	if err := writeOrders(writer, loadLines()); err != nil {
		return errors.Join(err, writer.Abort(err))
	}
	result, err := writer.Close()
	if err != nil {
		return fmt.Errorf("close writer: %w", err)
	}
	fmt.Printf("Wrote %d rows\n", result.Rows)
	return nil
}

func writeOrders(writer *xlsx.Writer, lines []line) error {
	if err := writer.WriteHeader(headerHTML()); err != nil {
		return fmt.Errorf("write header: %w", err)
	}
	counts := map[string]int{}
	for _, l := range lines {
		counts[l.OrderNumber]++
	}
	currentOrder := ""
	for start := 0; start < len(lines); start += pageSize {
		page := lines[start:min(start+pageSize, len(lines))]
		var rows strings.Builder
		for _, l := range page {
			if l.OrderNumber != currentOrder {
				currentOrder = l.OrderNumber
				rows.WriteString(lineHTML(l, counts[l.OrderNumber]))
			} else {
				rows.WriteString(lineHTML(l, 0))
			}
		}
		if err := writer.WriteChunk(rows.String()); err != nil {
			return fmt.Errorf("write page: %w", err)
		}
	}
	return nil
}

func headerHTML() string {
	return `<tr><th colspan="6" style="font-size:16px; font-weight:bold">Orders, December 2026</th></tr>
<tr>
	<th rowspan="2" style="` + headerStyle + `">Order</th>
	<th rowspan="2" style="` + headerStyle + `">Customer</th>
	<th rowspan="2" style="` + headerStyle + `">Ordered at</th>
	<th colspan="3" style="` + headerStyle + `">Line</th>
</tr>
<tr>
	<th style="` + headerStyle + `">Product</th>
	<th data-type="number" data-format="#,##0" style="` + headerStyle + `">Quantity</th>
	<th data-type="number" data-format="#,##0.00" style="` + headerStyle + `">Unit price</th>
</tr>`
}

func lineHTML(l line, span int) string {
	var row strings.Builder
	row.WriteString("<tr>")
	if span > 0 {
		rowspan := `rowspan="` + strconv.Itoa(span) + `"`
		row.WriteString("<td " + rowspan + ` style="font-weight:bold">` + xlsx.Escape(l.OrderNumber) + "</td>")
		row.WriteString("<td " + rowspan + ">" + xlsx.Escape(l.Customer) + "</td>")
		row.WriteString("<td " + rowspan + ">" + xlsx.Escape(l.OrderedAt) + "</td>")
	}
	row.WriteString("<td>" + xlsx.Escape(l.Product) + "</td>")
	row.WriteString("<td>" + strconv.Itoa(l.Quantity) + "</td>")
	row.WriteString(`<td class="text-right">` + xlsx.Escape(l.UnitPrice) + "</td>")
	row.WriteString("</tr>")
	return row.String()
}

func loadLines() []line {
	return []line{
		{"SO-1001", "Nusa Trading", "2026-12-01", "Laptop", 2, "1299.5"},
		{"SO-1001", "Nusa Trading", "2026-12-01", "Dock", 2, "149"},
		{"SO-1001", "Nusa Trading", "2026-12-01", "Monitor", 4, "299"},
		{"SO-1002", "Kopi Hijau", "2026-12-02", "Keyboard", 10, "45"},
		{"SO-1002", "Kopi Hijau", "2026-12-02", "Mouse", 10, "19.9"},
		{"SO-1003", "Laut Biru", "2026-12-04", "Monitor", 1, "299"},
		{"SO-1003", "Laut Biru", "2026-12-04", "Cable", 5, "7.5"},
		{"SO-1003", "Laut Biru", "2026-12-04", "Dock", 1, "149"},
		{"SO-1004", "Sinar Mas Kecil", "2026-12-07", "Laptop", 1, "1299.5"},
		{"SO-1004", "Sinar Mas Kecil", "2026-12-07", "Mouse", 1, "19.9"},
	}
}
