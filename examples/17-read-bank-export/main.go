package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

var readLimits = []xlsx.OpenOption{
	xlsx.WithMaxSourceBytes(1 << 20),
	xlsx.WithMaxUncompressedBytes(8 << 20),
	xlsx.WithMaxCells(100000),
}

var files = []string{"bank-html.xls", "bank-spreadsheetml.xls", "bank-tab.xls"}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	for _, file := range files {
		path, err := exampledb.InputPath("17-read-bank-export", file)
		if err != nil {
			return err
		}
		if err := printFile(file, path); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	return nil
}

func printFile(name, path string) error {
	workbook, err := xlsx.OpenWorkbook(path, readLimits...)
	if err != nil {
		return err
	}
	fmt.Printf("%s: format %s\n", name, workbook.Format())
	if err := workbook.Close(); err != nil {
		return err
	}
	options := xlsx.ReadOptions{Location: time.UTC}
	for row, err := range xlsx.ReadRows(path, options, readLimits...) {
		if err != nil {
			return err
		}
		var line strings.Builder
		for index, value := range row.Values {
			if index > 0 {
				line.WriteString(" | ")
			}
			line.WriteString(describe(value))
		}
		fmt.Printf("  row %d: %s\n", row.Number, line.String())
	}
	return nil
}

func describe(value xlsx.Value) string {
	switch value.Kind() {
	case xlsx.ValueEmpty:
		return "empty"
	case xlsx.ValueText:
		text, _ := value.AsText()
		return fmt.Sprintf("text %q", text)
	case xlsx.ValueNumber:
		number, _ := value.AsNumber()
		return fmt.Sprintf("number %v", number)
	case xlsx.ValueDate:
		moment, _ := value.AsTime()
		return "date " + moment.Format("2006-01-02")
	default:
		return "other"
	}
}
