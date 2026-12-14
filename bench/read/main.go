package main

import (
	"fmt"
	"os"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: read FILE...")
		os.Exit(2)
	}
	for _, path := range os.Args[1:] {
		if err := measure(path); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}

func measure(path string) error {
	started := time.Now()
	rows, cells := 0, 0
	workbook, err := xlsx.OpenWorkbook(path)
	if err != nil {
		return err
	}
	defer workbook.Close()
	for _, sheet := range workbook.Sheets() {
		for row, err := range workbook.Rows(xlsx.ReadOptions{Sheet: xlsx.SheetByIndex(sheet.Index)}) {
			if err != nil {
				return err
			}
			rows++
			cells += len(row.Values)
		}
	}
	elapsed := time.Since(started)
	fmt.Printf("%s: %d rows, %d cells, %.2f s, peak memory %.0f MB\n", path, rows, cells, elapsed.Seconds(), float64(peakMemory())/1e6)
	return nil
}
