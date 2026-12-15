package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
)

const (
	batchSize   = 1000
	chartCount  = 4
	defaultRuns = 3
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "plain" || os.Args[1] == "charts") {
		seconds, peak, err := runChild(os.Args[1], argument(2, 1000000))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("%s %f %d\n", os.Args[1], seconds, peak)
		return
	}
	if err := runParent(argument(1, 1000000), argument(2, defaultRuns)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func argument(index, fallback int) int {
	if len(os.Args) > index {
		if value, err := strconv.Atoi(os.Args[index]); err == nil {
			return value
		}
	}
	return fallback
}

func runChild(mode string, rows int) (float64, uint64, error) {
	output := filepath.Join(os.TempDir(), "xlsx-tools-go-bench-charts-"+mode+".xlsx")
	defer os.Remove(output)
	started := time.Now()
	writer, err := xlsx.CreateFile(output, xlsx.Options{})
	if err != nil {
		return 0, 0, err
	}
	if err := writer.WriteHeader("<tr><th>Id</th><th>Name</th><th>Amount</th><th>Cost</th></tr>"); err != nil {
		return 0, 0, err
	}
	batch := make([]xlsx.Row, 0, batchSize)
	for start := 0; start < rows; start += batchSize {
		batch = batch[:0]
		for index := start; index < min(start+batchSize, rows); index++ {
			batch = append(batch, xlsx.Row{Cells: []xlsx.Cell{
				{Value: xlsx.Int(int64(index))}, {Value: xlsx.Text("Item " + strconv.Itoa(index))},
				{Value: xlsx.Number(float64(index) * 1.5)}, {Value: xlsx.Int(int64(index % 977))},
			}})
		}
		if err := writer.WriteRows(batch); err != nil {
			return 0, 0, err
		}
	}
	if mode == "charts" {
		types := []xlsx.ChartType{xlsx.ChartColumn, xlsx.ChartLine, xlsx.ChartBar, xlsx.ChartPie}
		for index, chartType := range types {
			series := []xlsx.ChartSeries{{Values: "C"}, {Values: "D"}}
			if chartType == xlsx.ChartPie {
				series = series[:1]
			}
			chart := xlsx.Chart{Type: chartType, Categories: "A", Series: series, Title: "Chart " + strconv.Itoa(index+1)}
			if err := writer.AddChart("F"+strconv.Itoa(2+index*20), chart); err != nil {
				return 0, 0, err
			}
		}
	}
	if _, err := writer.Close(); err != nil {
		return 0, 0, err
	}
	return time.Since(started).Seconds(), peakMemory(), nil
}
