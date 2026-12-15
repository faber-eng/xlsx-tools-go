package xlsx

import (
	"fmt"
	"io"
	"testing"
)

func TestChartMemoryStaysFlat(t *testing.T) {
	const batchRows = 1000
	const batches = 200
	folder := t.TempDir()
	writer, err := NewWriter(io.Discard, Options{TempDir: folder})
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, writer.WriteHeader("<tr><th>Id</th><th>Name</th><th>Amount</th><th>Cost</th></tr>"))
	var samples []uint64
	rows := make([]Row, batchRows)
	for batch := 0; batch < batches; batch++ {
		for index := range rows {
			number := int64(batch*batchRows + index)
			rows[index] = Row{Cells: []Cell{{Value: Int(number)}, {Value: Text("Item")}, {Value: Number(float64(number) * 1.5)}, {Value: Int(number % 977)}}}
		}
		mustWrite(t, writer.WriteRows(rows))
		if batch%20 == 19 {
			samples = append(samples, heapAfterCollection())
		}
	}
	types := []ChartType{ChartColumn, ChartLine, ChartBar, ChartPie}
	for index, chartType := range types {
		series := []ChartSeries{{Values: "C"}, {Values: "D"}}
		if chartType == ChartPie {
			series = series[:1]
		}
		mustWrite(t, writer.AddChart(fmt.Sprintf("F%d", 2+index*20), Chart{Type: chartType, Categories: "A", Series: series, Title: fmt.Sprintf("Chart %d", index+1)}))
	}
	result, err := writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != batchRows*batches+1 || result.Images != 0 {
		t.Fatalf("result %+v", result)
	}
	steady := samples[3:]
	low, high := steady[0], steady[0]
	for _, sample := range steady {
		low, high = min(low, sample), max(high, sample)
	}
	if high-low > 4<<20 {
		t.Fatalf("the heap changed from %d to %d bytes: %v", low, high, samples)
	}
	if names := leftovers(t, folder); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
}
