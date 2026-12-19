package main

import (
	"fmt"
	"math"
	"os"
	"regexp"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

var (
	riskyFunction     = regexp.MustCompile(`(?i)\b(WEBSERVICE|HYPERLINK|CALL|REGISTER|EXEC|DDE)\s*\(`)
	externalReference = regexp.MustCompile(`\[\d+\]|'?[A-Za-z]:\\`)
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	templatePath, err := exampledb.InputPath("20-formulas-round-trip", "template.xlsx")
	if err != nil {
		return err
	}
	untrustedPath, err := exampledb.InputPath("20-formulas-round-trip", "untrusted.xlsx")
	if err != nil {
		return err
	}
	quotePath, err := exampledb.OutputPath("20-quote.xlsx")
	if err != nil {
		return err
	}
	copyPath, err := exampledb.OutputPath("20-untrusted-copy.xlsx")
	if err != nil {
		return err
	}

	quote, err := readGrid(templatePath)
	if err != nil {
		return err
	}
	fmt.Println("risky formulas in template.xlsx:", len(replaceRiskyFormulas(quote)))
	changeInputs(quote)
	if err := writeGrid(quotePath, quote); err != nil {
		return err
	}
	fmt.Println("quote.xlsx")
	if err := printFormulas(quotePath); err != nil {
		return err
	}

	supplier, err := readGrid(untrustedPath)
	if err != nil {
		return err
	}
	replaced := replaceRiskyFormulas(supplier)
	fmt.Println("risky formulas in untrusted.xlsx:", len(replaced))
	for _, cell := range replaced {
		fmt.Println("  replaced by its result:", cell)
	}
	if err := writeGrid(copyPath, supplier); err != nil {
		return err
	}
	fmt.Println("untrusted-copy.xlsx")
	return printFormulas(copyPath)
}

func isRisky(formulaText string) bool {
	return riskyFunction.MatchString(formulaText) || externalReference.MatchString(formulaText)
}

func cellName(rowNumber, column int) string {
	return fmt.Sprintf("%c%d", 'A'+column, rowNumber)
}

func readGrid(path string) ([][]xlsx.Value, error) {
	var grid [][]xlsx.Value
	for row, err := range xlsx.ReadRows(path, xlsx.ReadOptions{Formulas: true}) {
		if err != nil {
			return nil, err
		}
		grid = append(grid, row.Values)
	}
	return grid, nil
}

func replaceRiskyFormulas(grid [][]xlsx.Value) []string {
	var replaced []string
	for index, values := range grid {
		for column, value := range values {
			formula, ok := value.AsFormula()
			if ok && isRisky(formula.Formula) {
				replaced = append(replaced, cellName(index+1, column)+" "+formula.Formula)
				grid[index][column] = formula.Result
			}
		}
	}
	return replaced
}

func setResult(grid [][]xlsx.Value, rowIndex, column int, result float64) {
	old, _ := grid[rowIndex][column].AsFormula()
	grid[rowIndex][column] = xlsx.Formula(old.Formula).
		WithResult(xlsx.Number(result)).
		WithArray(old.Array).
		Value()
}

func round2(number float64) float64 {
	return math.Round(number*100) / 100
}

func numberAt(grid [][]xlsx.Value, rowIndex, column int) float64 {
	value := grid[rowIndex][column]
	if formula, ok := value.AsFormula(); ok {
		value = formula.Result
	}
	number, _ := value.AsNumber()
	return number
}

func changeInputs(grid [][]xlsx.Value) {
	grid[1][1] = xlsx.Number(3)
	grid[2][2] = xlsx.Number(14)
	grid[3][1] = xlsx.Number(6)

	var quantity, lineTotal, withTax float64
	for index := 1; index <= 3; index++ {
		line := numberAt(grid, index, 1) * numberAt(grid, index, 2)
		taxed := round2(line * 1.1)
		setResult(grid, index, 3, line)
		if index == 1 {
			setResult(grid, index, 4, taxed)
		} else {
			grid[index][4] = xlsx.Number(taxed)
		}
		quantity += numberAt(grid, index, 1)
		lineTotal += line
		withTax += taxed
	}
	setResult(grid, 4, 1, quantity)
	setResult(grid, 4, 3, lineTotal)
	setResult(grid, 4, 4, round2(withTax))
}

func writeGrid(path string, grid [][]xlsx.Value) error {
	writer, err := xlsx.CreateFile(path, xlsx.Options{SheetName: "Quote"})
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	rows := make([]xlsx.Row, 0, len(grid))
	for _, values := range grid {
		cells := make([]xlsx.Cell, len(values))
		for column, value := range values {
			cells[column] = xlsx.Cell{Value: value}
		}
		rows = append(rows, xlsx.Row{Cells: cells})
	}
	if err := writer.WriteRows(rows); err != nil {
		return writer.Abort(err)
	}
	if _, err := writer.Close(); err != nil {
		return fmt.Errorf("close writer: %w", err)
	}
	return nil
}

func printFormulas(path string) error {
	for row, err := range xlsx.ReadRows(path, xlsx.ReadOptions{Formulas: true}) {
		if err != nil {
			return err
		}
		for column, value := range row.Values {
			formula, ok := value.AsFormula()
			if !ok {
				continue
			}
			array := ""
			if formula.Array != "" {
				array = " (array " + formula.Array + ")"
			}
			result, _ := formula.Result.AsNumber()
			fmt.Printf("%s  =%s%s  result %v\n", cellName(row.Number, column), formula.Formula, array, result)
		}
	}
	return nil
}
