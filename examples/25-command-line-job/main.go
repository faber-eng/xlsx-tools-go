package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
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
		fmt.Fprintln(stderr, "usage error:", err)
		return exitUsageError
	}
	if *input == "" || *output == "" {
		fmt.Fprintln(stderr, "usage error: -in and -out are required")
		fmt.Fprintln(stderr, "usage: csv2xlsx -in <file.csv> -out <file.xlsx> [-sheet <name>] [-delimiter <character>]")
		return exitUsageError
	}

	result, err := xlsx.CSVFileToXlsxFile(*input, *output, xlsx.CSVToXlsxOptions{
		Writer:    xlsx.Options{SheetName: *sheet, Location: time.UTC},
		Delimiter: *delimiter,
	})
	if err != nil {
		return reportConversionError(err, *output, stderr)
	}
	fmt.Fprintf(stdout, "wrote %d rows to sheet %s\n", result.Rows, *sheet)
	return exitOK
}

func reportConversionError(err error, output string, stderr io.Writer) int {
	var convertError *xlsx.ConvertError
	if errors.As(err, &convertError) {
		fmt.Fprintf(stderr, "conversion failed: %s: %s\n", convertError.Code, convertError.Message)
	} else {
		fmt.Fprintln(stderr, "conversion failed:", err)
	}
	if _, statErr := os.Stat(output); statErr == nil {
		fmt.Fprintln(stderr, "the output file exists after the error")
	}
	return exitConversionError
}
