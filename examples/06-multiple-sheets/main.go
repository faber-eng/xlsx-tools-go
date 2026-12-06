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
	rowsPerSheet = 16
	pageSize     = 10
)

const transactionHeaderHTML = `<tr style="background-color:#343a40; color:#ffffff; font-weight:bold">
<th>ID</th><th>Booked at</th><th>Description</th><th>Amount</th><th>Status</th>
</tr>`

const summaryHeaderHTML = `<tr><th colspan="3" style="font-size:16px; font-weight:bold">Transactions by status</th></tr>
<tr style="background-color:#343a40; color:#ffffff; font-weight:bold">
<th>Status</th><th>Count</th><th>Amount</th>
</tr>`

type statusTotal struct {
	status string
	count  int
	amount float64
}

type totals struct {
	byStatus []statusTotal
}

func (t *totals) add(transaction exampledb.Transaction) {
	for index := range t.byStatus {
		if t.byStatus[index].status == transaction.Status {
			t.byStatus[index].count++
			t.byStatus[index].amount += transaction.Amount
			return
		}
	}
	t.byStatus = append(t.byStatus, statusTotal{status: transaction.Status, count: 1, amount: transaction.Amount})
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	path, err := exampledb.OutputPath("06-multiple-sheets.xlsx")
	if err != nil {
		return err
	}
	transactions, err := exampledb.LoadTransactions()
	if err != nil {
		return err
	}
	writer, err := xlsx.CreateFile(path, xlsx.Options{SheetName: "Transactions 1", MaxRows: rowsPerSheet})
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	if err := writeWorkbook(writer, transactions); err != nil {
		return errors.Join(err, writer.Abort(err))
	}
	result, err := writer.Close()
	if err != nil {
		return fmt.Errorf("close writer: %w", err)
	}
	for _, sheet := range result.Sheets {
		fmt.Printf("%s: %d rows\n", sheet.Name, sheet.Rows)
	}
	fmt.Printf("Wrote %d rows in %d sheets to %s\n", result.Rows, len(result.Sheets), path)
	return nil
}

func writeWorkbook(writer *xlsx.Writer, transactions []exampledb.Transaction) error {
	var statusTotals totals
	if err := writeTransactionSheets(writer, transactions, &statusTotals); err != nil {
		return err
	}
	return writeSummarySheet(writer, statusTotals)
}

func writeTransactionSheets(writer *xlsx.Writer, transactions []exampledb.Transaction, statusTotals *totals) error {
	if err := writer.WriteHeader(transactionHeaderHTML); err != nil {
		return fmt.Errorf("write header: %w", err)
	}
	sheetNumber := 1
	for page := range exampledb.KeysetPages(transactions, pageSize) {
		for _, transaction := range page {
			if writer.RemainingRows() < 1 {
				sheetNumber++
				if err := startTransactionSheet(writer, sheetNumber); err != nil {
					return err
				}
			}
			if err := writer.WriteChunk(transactionHTML(transaction)); err != nil {
				return fmt.Errorf("write row: %w", err)
			}
			statusTotals.add(transaction)
		}
	}
	return nil
}

func startTransactionSheet(writer *xlsx.Writer, sheetNumber int) error {
	if err := writer.AddSheet("Transactions " + strconv.Itoa(sheetNumber)); err != nil {
		return fmt.Errorf("add sheet: %w", err)
	}
	if err := writer.WriteHeader(transactionHeaderHTML); err != nil {
		return fmt.Errorf("write header: %w", err)
	}
	return nil
}

func transactionHTML(transaction exampledb.Transaction) string {
	var row strings.Builder
	row.WriteString("<tr>")
	row.WriteString("<td>" + strconv.Itoa(transaction.ID) + "</td>")
	row.WriteString("<td>" + xlsx.Escape(transaction.BookedAt) + "</td>")
	row.WriteString(`<td class="text-left">` + xlsx.Escape(transaction.Description) + "</td>")
	row.WriteString(`<td class="text-right">` + exampledb.FormatFixed(transaction.Amount) + "</td>")
	row.WriteString("<td>" + xlsx.Escape(transaction.Status) + "</td>")
	row.WriteString("</tr>")
	return row.String()
}

func writeSummarySheet(writer *xlsx.Writer, statusTotals totals) error {
	if err := writer.AddSheet("Summary", xlsx.AtPosition(0)); err != nil {
		return fmt.Errorf("add summary sheet: %w", err)
	}
	if err := writer.WriteHeader(summaryHeaderHTML); err != nil {
		return fmt.Errorf("write summary header: %w", err)
	}
	var rows strings.Builder
	for _, total := range statusTotals.byStatus {
		rows.WriteString("<tr>")
		rows.WriteString("<td>" + xlsx.Escape(total.status) + "</td>")
		rows.WriteString("<td>" + strconv.Itoa(total.count) + "</td>")
		rows.WriteString(`<td class="text-right">` + exampledb.FormatFixed(total.amount) + "</td>")
		rows.WriteString("</tr>")
	}
	if err := writer.WriteChunk(rows.String()); err != nil {
		return fmt.Errorf("write summary rows: %w", err)
	}
	return nil
}
