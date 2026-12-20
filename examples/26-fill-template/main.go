package main

import (
	"errors"
	"fmt"
	"os"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

const pageSize = 10

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	templatePath, err := exampledb.InputPath("26-fill-template", "template.xlsx")
	if err != nil {
		return err
	}
	outputPath, err := exampledb.OutputPath("26-invoice.xlsx")
	if err != nil {
		return err
	}
	orders, err := exampledb.LoadOrders()
	if err != nil {
		return err
	}

	template, err := xlsx.OpenTemplate(templatePath, xlsx.TemplateOptions{})
	if err != nil {
		return reportTemplateError(err)
	}
	defer template.Close()

	writer, err := template.CreateFile(outputPath, xlsx.TemplateWriterOptions{
		Values: map[string]any{
			"customer": "CV Maju Bersama",
			"number":   "INV-2026-0001",
			"date":     time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
		},
	})
	if err != nil {
		return reportTemplateError(err)
	}

	for page := range exampledb.KeysetPages(orders, pageSize) {
		lines := make([]map[string]any, 0, len(page))
		for _, order := range page {
			lines = append(lines, map[string]any{
				"item":     order.Product,
				"quantity": order.Quantity,
				"price":    order.UnitPrice,
			})
		}
		if err := writer.WriteObjects(lines); err != nil {
			return errors.Join(reportTemplateError(err), writer.Abort(err))
		}
	}
	result, err := writer.Close()
	if err != nil {
		return reportTemplateError(err)
	}
	fmt.Printf("wrote %d lines to the sheet %s, rows %d to %d. Rows below the lines that moved down: %d.\n", result.Rows, result.Sheet, result.FirstRow, result.LastRow, result.MovedRows)
	return nil
}

func reportTemplateError(err error) error {
	var failure *xlsx.TemplateError
	if errors.As(err, &failure) {
		return fmt.Errorf("%s: %s", failure.Code, failure.Message)
	}
	return err
}
