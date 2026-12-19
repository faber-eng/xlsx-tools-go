package main

import (
	"fmt"
	"os"
	"strings"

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
	path, err := exampledb.InputPath("19-list-sheets", "workbook.xlsx")
	if err != nil {
		return err
	}
	workbook, err := xlsx.OpenWorkbook(path)
	if err != nil {
		return err
	}
	defer workbook.Close()

	for _, sheet := range workbook.Sheets() {
		fmt.Println(sheet.Index, sheet.Name, sheet.State)
	}

	fmt.Println("By name: Customers")
	if err := printRows(workbook, xlsx.SheetByName("Customers")); err != nil {
		return err
	}
	fmt.Println("By index: 2")
	return printRows(workbook, xlsx.SheetByIndex(2))
}

func printRows(workbook *xlsx.Workbook, sheet xlsx.SheetRef) error {
	for row, err := range workbook.Rows(xlsx.ReadOptions{Sheet: sheet}) {
		if err != nil {
			return err
		}
		var line strings.Builder
		fmt.Fprintf(&line, "  %d", row.Number)
		for _, value := range row.Values {
			line.WriteString(" | " + display(value))
		}
		fmt.Println(line.String())
	}
	return nil
}

func display(value xlsx.Value) string {
	if number, ok := value.AsNumber(); ok {
		return fmt.Sprint(number)
	}
	text, _ := value.AsText()
	return text
}
