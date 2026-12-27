package xlsx

import (
	"bytes"
	"errors"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"
)

var errRowDestination = errors.New("the destination failed")

type rowDestination struct {
	content bytes.Buffer
	sizes   []int
	failAt  int
	panics  bool
}

func (d *rowDestination) Write(data []byte) (int, error) {
	d.sizes = append(d.sizes, len(data))
	if len(d.sizes) == d.failAt {
		if d.panics {
			panic(errRowDestination)
		}
		return 0, errRowDestination
	}
	return d.content.Write(data)
}

func writeRowFieldByField(fields *csvFieldWriter, output *textOutput, values []Value) error {
	for index := range values {
		if index > 0 {
			output.pending = append(output.pending, fields.delimiter...)
		}
		before := len(output.pending)
		value := values[index]
		output.pending = fields.appendField(output.pending, &value)
		if len(values) == 1 && len(output.pending) == before {
			output.pending = append(output.pending, '"', '"')
		}
		if err := output.flushWhenFull(); err != nil {
			return err
		}
	}
	output.pending = append(output.pending, fields.eol...)
	return output.flushWhenFull()
}

func randomCSVRows(random *rand.Rand) [][]Value {
	texts := []string{"", "a", "name 17", " edge", "edge ", "a,b", "a;;b", "say \"yes\"", "two\nlines", "=1+1", "-5", "\ttab", "é€", strings.Repeat("x", 30000), strings.Repeat("\"", 70000)}
	rows := [][]Value{{}, {Text("")}, {Empty()}, {Text(""), Empty()}}
	for len(rows) < 300 {
		row := make([]Value, random.Intn(9))
		for index := range row {
			switch random.Intn(6) {
			case 0:
				row[index] = Empty()
			case 1:
				row[index] = Number(random.NormFloat64() * 1e6)
			case 2:
				row[index] = Bool(random.Intn(2) == 0)
			case 3:
				row[index] = Date(time.Unix(random.Int63n(2e9), 0))
			default:
				row[index] = Text(texts[random.Intn(len(texts))])
			}
		}
		rows = append(rows, row)
	}
	return rows
}

type rowRun struct {
	content  string
	sizes    []int
	failures []string
	pending  string
	written  int64
}

func runCSVRows(rows [][]Value, delimiter string, guard bool, destination rowDestination, write func(*csvFieldWriter, *textOutput, []Value) error) rowRun {
	output := newTextOutput(&destination)
	fields := newCSVFieldWriter(delimiter, "\r\n", guard, time.UTC)
	var run rowRun
	for _, row := range rows {
		func() {
			defer func() {
				if cause := recover(); cause != nil {
					run.failures = append(run.failures, "panic "+cause.(error).Error())
				}
			}()
			if err := write(fields, output, row); err != nil {
				run.failures = append(run.failures, err.Error())
			}
		}()
	}
	run.pending = string(output.pending)
	if err := output.flush(); err != nil {
		run.failures = append(run.failures, err.Error())
	}
	run.content, run.sizes, run.written = destination.content.String(), destination.sizes, output.written
	return run
}

func TestCSVRowGivesTheSameWrites(t *testing.T) {
	for seed := range int64(6) {
		rows := randomCSVRows(rand.New(rand.NewSource(seed)))
		for _, delimiter := range []string{",", ";;", "€"} {
			for _, guard := range []bool{true, false} {
				for _, destination := range []rowDestination{{}, {failAt: 3}, {failAt: 3, panics: true}} {
					want := runCSVRows(rows, delimiter, guard, destination, writeRowFieldByField)
					got := runCSVRows(rows, delimiter, guard, destination, (*csvFieldWriter).writeRow)
					if len(want.sizes) < 3 || destination.failAt > 0 && len(want.failures) == 0 {
						t.Fatalf("seed %d: the rows are too small for this test", seed)
					}
					if got.content != want.content || got.pending != want.pending || got.written != want.written || !slices.Equal(got.sizes, want.sizes) || !slices.Equal(got.failures, want.failures) {
						t.Fatalf("seed %d, delimiter %q, guard %v, failAt %d, panics %v: the rows differ", seed, delimiter, guard, destination.failAt, destination.panics)
					}
				}
			}
		}
	}
}

func TestCSVWriterAfterAFailureInsideARow(t *testing.T) {
	long := []Value{Text(strings.Repeat("a", textFlushBytes)), Text("b")}
	for _, panics := range []bool{false, true} {
		destination := &rowDestination{failAt: 1, panics: panics}
		writer, err := NewCSVWriter(destination, CSVWriterOptions{})
		if err != nil {
			t.Fatal(err)
		}
		func() {
			defer func() {
				if cause := recover(); (cause != nil) != panics {
					t.Fatalf("panic %v, want %v", cause, panics)
				}
			}()
			if err := writer.WriteRow(long); !errors.Is(err, errRowDestination) {
				t.Fatalf("first row: %v", err)
			}
		}()
		if err := writer.WriteRow([]Value{Text("c")}); err == nil {
			t.Fatal("a row after the failure must give an error")
		}
		if _, err := writer.Close(); err == nil {
			t.Fatal("Close after the failure must give an error")
		}
		if len(destination.sizes) != 1 || writer.RowCount() != 0 {
			t.Fatalf("writes %v, rows %d", destination.sizes, writer.RowCount())
		}
	}
}

func TestCSVRowNeedsNoMemory(t *testing.T) {
	writer, err := NewCSVWriter(&countingDestination{}, CSVWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	row := []Value{Text("name 1"), Number(1.5), Bool(true), Text("city 2")}
	if count := testing.AllocsPerRun(20000, func() {
		if err := writer.WriteRow(row); err != nil {
			t.Fatal(err)
		}
	}); count != 0 {
		t.Fatalf("each row needs %v allocations", count)
	}
}

type countingDestination struct{ total int }

func (d *countingDestination) Write(data []byte) (int, error) {
	d.total += len(data)
	return len(data), nil
}
