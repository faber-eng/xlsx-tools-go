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
<th data-type="number" data-format="0">ID</th>
<th data-type="date" data-format="dd mmm yyyy">Booked at</th>
<th>Description</th>
<th data-type="number" data-format="&quot;Rp&quot; #,##0.00">Amount</th>
<th data-type="boolean">Posted</th>
</tr>`

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	path, err := exampledb.OutputPath("07-numbers-and-dates.xlsx")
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
	total := 0.0
	for page := range exampledb.KeysetPages(transactions, pageSize) {
		var rows strings.Builder
		for _, transaction := range page {
			rows.WriteString(rowHTML(transaction))
			total += transaction.Amount
		}
		if err := writer.WriteChunk(rows.String()); err != nil {
			return fmt.Errorf("write page: %w", err)
		}
	}
	if err := writer.WriteChunk(totalRowHTML(total)); err != nil {
		return fmt.Errorf("write total row: %w", err)
	}
	return nil
}

func rowHTML(transaction exampledb.Transaction) string {
	var row strings.Builder
	row.WriteString("<tr>")
	row.WriteString("<td>" + strconv.Itoa(transaction.ID) + "</td>")
	row.WriteString("<td>" + xlsx.Escape(transaction.BookedAt) + "</td>")
	row.WriteString(`<td class="text-left">` + xlsx.Escape(transaction.Description) + "</td>")
	row.WriteString(`<td class="text-right" style="color:` + exampledb.AmountColor(transaction.Amount) + `">` + exampledb.FormatPlain(transaction.Amount) + "</td>")
	row.WriteString("<td>" + postedText(transaction.Status) + "</td>")
	row.WriteString("</tr>")
	return row.String()
}

func postedText(status string) string {
	if status == "posted" {
		return "yes"
	}
	return "no"
}

func totalRowHTML(total float64) string {
	return `<tr style="font-weight:bold"><td></td><td></td><td class="text-left">Total</td>` +
		`<td class="text-right">` + exampledb.FormatFixed(total) + `</td><td></td></tr>`
}
