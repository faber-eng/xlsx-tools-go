package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

const writtenSheet = "Quote"

var (
	allowedFunctions = map[string]bool{
		"SUM": true, "AVERAGE": true, "MIN": true, "MAX": true, "COUNT": true, "COUNTA": true,
		"ROUND": true, "IF": true, "AND": true, "OR": true, "NOT": true, "ABS": true,
	}
	functionCall  = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_.]*\(`)
	stringLiteral = regexp.MustCompile(`"(?:[^"]|"")*"`)
	readLimits    = []xlsx.OpenOption{
		xlsx.WithMaxSourceBytes(1 << 20),
		xlsx.WithMaxUncompressedBytes(8 << 20),
		xlsx.WithMaxCells(100000),
	}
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
	fmt.Println("blocked formulas in template.xlsx:", len(replaceBlockedFormulas(quote)))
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
	replaced := replaceBlockedFormulas(supplier)
	fmt.Println("blocked formulas in untrusted.xlsx:", len(replaced))
	for _, cell := range replaced {
		fmt.Println("  replaced by its result:", cell)
	}
	if err := writeGrid(copyPath, supplier); err != nil {
		return err
	}
	fmt.Println("untrusted-copy.xlsx")
	return printFormulas(copyPath)
}

func isBlocked(formulaText string) bool {
	if strings.ContainsAny(formulaText, "|[\\") {
		return true
	}
	code := stringLiteral.ReplaceAllString(formulaText, `""`)
	for _, call := range functionCall.FindAllString(code, -1) {
		if !allowedFunctions[strings.ToUpper(strings.TrimSuffix(call, "("))] {
			return true
		}
	}
	for index := 0; index < len(code); index++ {
		if code[index] == '!' && sheetBefore(code, index) != writtenSheet {
			return true
		}
	}
	return false
}

func sheetBefore(code string, bang int) string {
	if bang > 0 && code[bang-1] == '\'' {
		open := strings.LastIndex(code[:bang-1], "'")
		if open < 0 {
			return ""
		}
		return code[open+1 : bang-1]
	}
	start := bang
	for start > 0 {
		character := code[start-1]
		if character != '_' && character != '.' && (character < '0' || character > '9') && (character < 'A' || character > 'Z') && (character < 'a' || character > 'z') {
			break
		}
		start--
	}
	return code[start:bang]
}

func columnName(column int) string {
	name := ""
	for number := column + 1; number > 0; number = (number - 1) / 26 {
		name = string(rune('A'+(number-1)%26)) + name
	}
	return name
}

func cellName(rowNumber, column int) string {
	return columnName(column) + strconv.Itoa(rowNumber)
}

func readGrid(path string) ([][]xlsx.Value, error) {
	var grid [][]xlsx.Value
	for row, err := range xlsx.ReadRows(path, xlsx.ReadOptions{Formulas: true}, readLimits...) {
		if err != nil {
			return nil, err
		}
		for len(grid) < row.Number {
			grid = append(grid, nil)
		}
		grid[row.Number-1] = row.Values
	}
	return grid, nil
}

func replaceBlockedFormulas(grid [][]xlsx.Value) []string {
	var replaced []string
	for index, values := range grid {
		for column, value := range values {
			formula, ok := value.AsFormula()
			if ok && isBlocked(formula.Formula) {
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
		return errors.Join(err, writer.Abort(err))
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
