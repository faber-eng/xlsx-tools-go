package xlsx

import (
	"testing"
	"time"
)

const csvWriterMemoryRows = 1000000

type sampledSink struct {
	sampler *heapSampler
	lines   int
	every   int
}

func (s *sampledSink) Write(data []byte) (int, error) {
	for _, character := range data {
		if character == '\n' {
			s.lines++
			if s.lines%s.every == 0 {
				s.sampler.sample()
			}
		}
	}
	return len(data), nil
}

func TestCSVWriterKeepsTheHeapFlat(t *testing.T) {
	sampler := &heapSampler{}
	sink := &sampledSink{sampler: sampler, every: csvWriterMemoryRows / 10}
	writer, err := NewCSVWriter(sink, CSVWriterOptions{Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	row := make([]Value, 6)
	moment := time.Date(2024, 1, 5, 13, 4, 5, 0, time.UTC)
	for index := range csvWriterMemoryRows {
		row[0] = Int(int64(index))
		row[1] = Text("Customer, \"x\"")
		row[2] = Text("=customer@example.com")
		row[3] = Number(float64(index) * 13.37)
		row[4] = Bool(index%2 == 0)
		row[5] = Date(moment)
		if err := writer.WriteRow(row); err != nil {
			t.Fatal(err)
		}
	}
	summary, err := writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	if summary.Rows != csvWriterMemoryRows {
		t.Fatalf("wrote %d rows", summary.Rows)
	}
	sampler.check(t, "CSV writer", 9)
}
