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

const pageSize = 10

const headerHTML = `<tr style="background-color:#343a40; color:#ffffff; font-weight:bold">
<th>ID</th><th>Booked at</th><th>Description</th><th>Amount</th><th>Currency</th><th>Status</th>
</tr>`

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	path, err := exampledb.OutputPath("01-flat-table.xlsx")
	if err != nil {
		return err
	}
	transactions, err := exampledb.LoadTransactions()
	if err != nil {
		return err
	}
	writer, err := xlsx.CreateFile(path, xlsx.Options{SheetName: "Transactions"})
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	if err := writeTransactions(writer, transactions); err != nil {
		return errors.Join(err, writer.Abort(err))
	}
	result, err := writer.Close()
	if err != nil {
		return fmt.Errorf("close writer: %w", err)
	}
	fmt.Printf("Wrote %d rows to %s\n", result.Rows, path)
	return nil
}

func writeTransactions(writer *xlsx.Writer, transactions []exampledb.Transaction) error {
	if err := writer.WriteHeader(headerHTML); err != nil {
		return fmt.Errorf("write header: %w", err)
	}
	for page := range exampledb.KeysetPages(transactions, pageSize) {
		if err := writer.WriteChunk(pageHTML(page)); err != nil {
			return fmt.Errorf("write page: %w", err)
		}
	}
	return nil
}

func pageHTML(page []exampledb.Transaction) string {
	var rows strings.Builder
	for _, transaction := range page {
		rows.WriteString(rowHTML(transaction))
	}
	return rows.String()
}

func rowHTML(transaction exampledb.Transaction) string {
	var row strings.Builder
	row.WriteString("<tr>")
	row.WriteString("<td>" + strconv.Itoa(transaction.ID) + "</td>")
	row.WriteString("<td>" + xlsx.Escape(transaction.BookedAt) + "</td>")
	row.WriteString(`<td class="text-left">` + xlsx.Escape(transaction.Description) + "</td>")
	row.WriteString(`<td class="text-right" style="color:` + exampledb.AmountColor(transaction.Amount) + `">` + exampledb.FormatFixed(transaction.Amount) + "</td>")
	row.WriteString("<td>" + xlsx.Escape(transaction.Currency) + "</td>")
	row.WriteString(`<td style="color:` + statusColor(transaction.Status) + `">` + xlsx.Escape(transaction.Status) + "</td>")
	row.WriteString("</tr>")
	return row.String()
}

func statusColor(status string) string {
	switch status {
	case "posted":
		return "#1e7e34"
	case "pending":
		return "#b8860b"
	default:
		return exampledb.NegativeColor
	}
}
