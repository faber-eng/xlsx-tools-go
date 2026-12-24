package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
)

const (
	exitOK              = 0
	exitConversionError = 1
	exitUsageError      = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("csv2xlsx", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	input := flags.String("in", "", "the CSV file to read")
	output := flags.String("out", "", "the .xlsx file to write")
	sheet := flags.String("sheet", "Sheet1", "the name of the sheet")
	delimiter := flags.String("delimiter", "auto", "the CSV delimiter, or auto")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(stdout, usage)
			return exitOK
		}
		fmt.Fprintln(stderr, "usage error:", err)
		fmt.Fprintln(stderr, usage)
		return exitUsageError
	}
	if *input == "" || *output == "" {
		fmt.Fprintln(stderr, "usage error: -in and -out are required")
		fmt.Fprintln(stderr, usage)
		return exitUsageError
	}
	if samePath(*input, *output) {
		fmt.Fprintln(stderr, "usage error: -in and -out are the same file")
		return exitUsageError
	}

	result, err := xlsx.CSVFileToXlsxFile(*input, *output, xlsx.CSVToXlsxOptions{
		Writer:    xlsx.Options{SheetName: *sheet, Location: time.UTC},
		Delimiter: *delimiter,
	})
	if err != nil {
		return reportConversionError(err, stderr)
	}
	fmt.Fprintf(stdout, "wrote %d rows to sheet %s\n", result.Rows, *sheet)
	return exitOK
}

const usage = `usage: csv2xlsx -in <file.csv> -out <file.xlsx> [-sheet <name>] [-delimiter <character>]
  -in         the CSV file to read
  -out        the .xlsx file to write
  -sheet      the name of the sheet (default Sheet1)
  -delimiter  the CSV delimiter, or auto (default auto)`

func samePath(first, second string) bool {
	firstPath, firstErr := filepath.Abs(first)
	secondPath, secondErr := filepath.Abs(second)
	if firstErr == nil && secondErr == nil && firstPath == secondPath {
		return true
	}
	firstInfo, firstErr := os.Stat(first)
	secondInfo, secondErr := os.Stat(second)
	return firstErr == nil && secondErr == nil && os.SameFile(firstInfo, secondInfo)
}

func reportConversionError(err error, stderr io.Writer) int {
	var convertError *xlsx.ConvertError
	if errors.As(err, &convertError) {
		fmt.Fprintf(stderr, "conversion failed: %s: %s\n", convertError.Code, convertError.Message)
	} else {
		fmt.Fprintln(stderr, "conversion failed:", err)
	}
	return exitConversionError
}
