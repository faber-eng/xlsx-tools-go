package main

import (
	"fmt"
	"os"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: convert xlsx-to-csv|csv-to-xlsx|xlsx-to-ndjson|ndjson-to-xlsx INPUT OUTPUT")
		os.Exit(2)
	}
	started := time.Now()
	rows, err := convert(os.Args[1], os.Args[2], os.Args[3])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	info, err := os.Stat(os.Args[3])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("%s: %d rows, %.2f s, peak memory %.0f MB, output %.1f MB\n", os.Args[1], rows, time.Since(started).Seconds(), float64(peakMemory())/1e6, float64(info.Size())/1e6)
}

func convert(operation, input, output string) (int, error) {
	switch operation {
	case "xlsx-to-csv":
		summary, err := xlsx.XlsxFileToCSVFile(input, output, xlsx.XlsxToCSVOptions{})
		return summary.Rows, err
	case "xlsx-to-ndjson":
		summary, err := xlsx.XlsxFileToJSONFile(input, output, xlsx.XlsxToJSONOptions{Format: xlsx.FormatNDJSON})
		return summary.Rows, err
	case "csv-to-xlsx":
		result, err := xlsx.CSVFileToXlsxFile(input, output, xlsx.CSVToXlsxOptions{})
		return result.Rows, err
	case "ndjson-to-xlsx":
		result, err := xlsx.JSONFileToXlsxFile(input, output, xlsx.JSONToXlsxOptions{})
		return result.Rows, err
	}
	return 0, fmt.Errorf("unknown operation %q", operation)
}
