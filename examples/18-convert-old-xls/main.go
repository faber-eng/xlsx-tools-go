package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	source, err := exampledb.InputPath("18-convert-old-xls", "old.xls")
	if err != nil {
		return err
	}
	target, err := exampledb.OutputPath("18-convert-old-xls.xlsx")
	if err != nil {
		return err
	}

	workbook, err := xlsx.OpenWorkbook(source)
	if err != nil {
		return err
	}
	fmt.Println("old.xls: format", workbook.Format())
	if err := workbook.Close(); err != nil {
		return err
	}
	if err := printRows(source); err != nil {
		return err
	}

	result, err := xlsx.XlsFileToXlsxFile(source, target, xlsx.XlsToXlsxOptions{})
	if err != nil {
		return fmt.Errorf("convert: %w", err)
	}
	fmt.Println("rows written:", result.Rows)

	fmt.Println("new.xlsx:")
	return printRows(target)
}

func printRows(path string) error {
	options := xlsx.ReadOptions{Location: time.UTC}
	for row, err := range xlsx.ReadRows(path, options) {
		if err != nil {
			return err
		}
		var line strings.Builder
		fmt.Fprintf(&line, "%d", row.Number)
		for _, value := range row.Values {
			line.WriteString(" | " + show(value))
		}
		fmt.Println(line.String())
	}
	return nil
}

func show(value xlsx.Value) string {
	if moment, ok := value.AsTime(); ok {
		return moment.Format("2006-01-02")
	}
	if number, ok := value.AsNumber(); ok {
		return fmt.Sprint(number)
	}
	content, _ := value.AsText()
	return content
}
