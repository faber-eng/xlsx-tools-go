package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

const (
	defaultTotalRows = 1000000
	pageSize         = 10000
	bytesPerMegabyte = 1048576
)

const headerHTML = `<tr style="background-color:#343a40; color:#ffffff; font-weight:bold">
<th>ID</th><th>Booked at</th><th>Description</th><th>Amount</th><th>Status</th>
</tr>`

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	totalRows, err := parseTotalRows(os.Args[1:])
	if err != nil {
		return err
	}
	path, err := exampledb.OutputPath("04-large-export.xlsx")
	if err != nil {
		return err
	}
	options := xlsx.Options{
		SheetName:    "Transactions",
		ExpectedRows: totalRows,
		Logger:       func(message string) { fmt.Println(message) },
	}
	writer, err := xlsx.CreateFile(path, options)
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	startedAt := time.Now()
	peakBytes, err := writeTransactions(writer, totalRows)
	if err != nil {
		return errors.Join(err, writer.Abort(err))
	}
	result, err := writer.Close()
	if err != nil {
		return fmt.Errorf("close writer: %w", err)
	}
	seconds := time.Since(startedAt).Seconds()
	fmt.Printf("Wrote %d rows to %s in %.1f s. Peak memory from the system: %d MB.\n", result.Rows, path, seconds, peakBytes/bytesPerMegabyte)
	return nil
}

func parseTotalRows(arguments []string) (int, error) {
	if len(arguments) == 0 {
		return defaultTotalRows, nil
	}
	totalRows, err := strconv.Atoi(arguments[0])
	if err != nil {
		return 0, fmt.Errorf("read the number of rows: %w", err)
	}
	return totalRows, nil
}

func writeTransactions(writer *xlsx.Writer, totalRows int) (uint64, error) {
	if err := writer.WriteHeader(headerHTML); err != nil {
		return 0, fmt.Errorf("write header: %w", err)
	}
	var peakBytes uint64
	for page := range exampledb.GeneratedTransactionPages(totalRows, pageSize) {
		if err := writer.WriteChunk(pageHTML(page)); err != nil {
			return 0, fmt.Errorf("write page: %w", err)
		}
		peakBytes = max(peakBytes, systemBytes())
	}
	return peakBytes, nil
}

func systemBytes() uint64 {
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.Sys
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
	row.WriteString("<td>" + xlsx.Escape(transaction.Description) + "</td>")
	row.WriteString(`<td style="color:` + exampledb.AmountColor(transaction.Amount) + `">` + exampledb.FormatPlain(transaction.Amount) + "</td>")
	row.WriteString("<td>" + xlsx.Escape(transaction.Status) + "</td>")
	row.WriteString("</tr>")
	return row.String()
}
