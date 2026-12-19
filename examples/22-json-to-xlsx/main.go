package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

var orderColumns = []xlsx.ObjectColumn{
	{Key: "id", Header: "Order", Type: xlsx.TypeNumber},
	{Key: "customer", Header: "Customer"},
	{Key: "placed", Header: "Placed", Type: xlsx.TypeDateTime, Format: "yyyy-mm-dd hh:mm"},
	{Key: "total", Header: "Total", Type: xlsx.TypeNumber, Format: "#,##0.00"},
	{Key: "paid", Header: "Paid", Type: xlsx.TypeBoolean},
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	ordersJSON, err := exampledb.InputPath("22-json-to-xlsx", "orders.json")
	if err != nil {
		return err
	}
	eventsJSON, err := exampledb.InputPath("22-json-to-xlsx", "events.ndjson")
	if err != nil {
		return err
	}
	ordersXlsx, err := exampledb.OutputPath("22-orders.xlsx")
	if err != nil {
		return err
	}
	eventsXlsx, err := exampledb.OutputPath("22-events.xlsx")
	if err != nil {
		return err
	}

	fromArray, err := xlsx.JSONFileToXlsxFile(ordersJSON, ordersXlsx, xlsx.JSONToXlsxOptions{
		Writer:        xlsx.Options{SheetName: "Orders", Location: time.UTC},
		ObjectColumns: orderColumns,
	})
	if err != nil {
		return fmt.Errorf("convert orders: %w", err)
	}
	fmt.Println("orders.json ->", fromArray.Rows, "rows, sheet:", fromArray.Sheets[0].Name)

	fromLines, err := xlsx.JSONFileToXlsxFile(eventsJSON, eventsXlsx, xlsx.JSONToXlsxOptions{
		Writer:    xlsx.Options{SheetName: "Events", Location: time.UTC},
		Format:    xlsx.FormatNDJSON,
		ExtraKeys: xlsx.ExtraKeysIgnore,
		Types:     true,
	})
	if err != nil {
		return fmt.Errorf("convert events: %w", err)
	}
	fmt.Println("events.ndjson ->", fromLines.Rows, "rows")

	events, err := os.ReadFile(eventsJSON)
	if err != nil {
		return err
	}
	if err := report("events without ExtraKeys", string(events), xlsx.JSONToXlsxOptions{Format: xlsx.FormatNDJSON}); err != nil {
		return err
	}

	const levels = 70
	tooDeep := fmt.Sprintf(`[{"id":1,"data":%s1%s}]`, strings.Repeat(`{"a":`, levels), strings.Repeat("}", levels))
	return report("nested 70 levels", tooDeep, xlsx.JSONToXlsxOptions{})
}

func report(label, input string, options xlsx.JSONToXlsxOptions) error {
	_, err := xlsx.JSONToXlsx(strings.NewReader(input), io.Discard, options)
	var convertError *xlsx.ConvertError
	if !errors.As(err, &convertError) {
		return fmt.Errorf("%s: expected a ConvertError, got %v", label, err)
	}
	fmt.Printf("%s: %s, object %d: %s\n", label, convertError.Code, convertError.Record, convertError.Message)
	return nil
}
