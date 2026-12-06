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
	pageSize    = 4
	headerStyle = "background-color:#007bff; color:#ffffff; font-weight:bold"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	path, err := exampledb.OutputPath("02-multi-level-header.xlsx")
	if err != nil {
		return err
	}
	sales, err := exampledb.LoadRegionSales()
	if err != nil {
		return err
	}
	writer, err := xlsx.CreateFile(path, xlsx.Options{SheetName: "Sales 2026"})
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	if err := writeSales(writer, sales); err != nil {
		return errors.Join(err, writer.Abort(err))
	}
	result, err := writer.Close()
	if err != nil {
		return fmt.Errorf("close writer: %w", err)
	}
	fmt.Printf("Wrote %d rows to %s\n", result.Rows, path)
	return nil
}

func writeSales(writer *xlsx.Writer, sales []exampledb.RegionSales) error {
	if err := writer.WriteHeader(headerHTML()); err != nil {
		return fmt.Errorf("write header: %w", err)
	}
	for page := range exampledb.KeysetPages(sales, pageSize) {
		if err := writer.WriteChunk(pageHTML(page)); err != nil {
			return fmt.Errorf("write page: %w", err)
		}
	}
	return nil
}

func headerHTML() string {
	var header strings.Builder
	header.WriteString(`<tr><th colspan="7" style="font-size:16px; font-weight:bold">Sales by branch, 2026 (IDR)</th></tr>`)
	header.WriteString("<tr>")
	header.WriteString(`<th rowspan="2" style="` + headerStyle + `">Region</th>`)
	header.WriteString(`<th rowspan="2" style="` + headerStyle + `">Branch</th>`)
	header.WriteString(`<th colspan="4" style="` + headerStyle + `">Quarterly sales</th>`)
	header.WriteString(`<th rowspan="2" style="` + headerStyle + `">Total</th>`)
	header.WriteString("</tr>")
	header.WriteString("<tr>")
	for _, quarter := range [...]string{"Q1", "Q2", "Q3", "Q4"} {
		header.WriteString(`<th style="` + headerStyle + `">` + xlsx.Escape(quarter) + "</th>")
	}
	header.WriteString("</tr>")
	return header.String()
}

func pageHTML(page []exampledb.RegionSales) string {
	var rows strings.Builder
	for _, sales := range page {
		rows.WriteString(rowHTML(sales))
	}
	return rows.String()
}

func rowHTML(sales exampledb.RegionSales) string {
	total := sales.Q1 + sales.Q2 + sales.Q3 + sales.Q4
	var row strings.Builder
	row.WriteString("<tr>")
	row.WriteString(`<td class="text-left">` + xlsx.Escape(sales.Region) + "</td>")
	row.WriteString(`<td class="text-left">` + xlsx.Escape(sales.Branch) + "</td>")
	row.WriteString(moneyCell(sales.Q1, "text-right"))
	row.WriteString(moneyCell(sales.Q2, "text-right"))
	row.WriteString(moneyCell(sales.Q3, "text-right"))
	row.WriteString(moneyCell(sales.Q4, "text-right"))
	row.WriteString(moneyCell(total, "text-right font-bold"))
	row.WriteString("</tr>")
	return row.String()
}

func moneyCell(value int64, class string) string {
	return `<td class="` + class + `">` + formatMoney(value) + "</td>"
}

func formatMoney(value int64) string {
	digits := strconv.FormatInt(value, 10)
	sign := ""
	if value < 0 {
		sign = "-"
		digits = digits[1:]
	}
	var grouped strings.Builder
	for index := 0; index < len(digits); index++ {
		remaining := len(digits) - index
		if index > 0 && remaining%3 == 0 {
			grouped.WriteByte(',')
		}
		grouped.WriteByte(digits[index])
	}
	return sign + grouped.String()
}
