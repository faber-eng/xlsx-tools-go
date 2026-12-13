package xlsx

import (
	"bytes"
	"io"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

const (
	conversionMemoryRows = 200000
	conversionSampleStep = 25000
)

type rowGenerator struct {
	total    int
	next     int
	pending  []byte
	format   func(dst []byte, index int) []byte
	onSample func(row int)
	produced atomic.Int64
}

func (g *rowGenerator) Read(buffer []byte) (int, error) {
	if len(g.pending) == 0 {
		if g.next >= g.total {
			return 0, io.EOF
		}
		g.pending = g.pending[:0]
		for g.next < g.total && len(g.pending) < 4096 {
			g.pending = g.format(g.pending, g.next)
			g.next++
			g.produced.Store(int64(g.next))
			if g.onSample != nil && g.next%conversionSampleStep == 0 {
				g.onSample(g.next)
			}
		}
	}
	count := copy(buffer, g.pending)
	g.pending = g.pending[count:]
	return count, nil
}

func benchmarkCSVLine(dst []byte, index int) []byte {
	dst = strconv.AppendInt(dst, int64(index), 10)
	dst = append(dst, ",Customer "...)
	dst = strconv.AppendInt(dst, int64(index), 10)
	dst = append(dst, ",customer"...)
	dst = strconv.AppendInt(dst, int64(index), 10)
	dst = append(dst, "@example.com,"...)
	dst = strconv.AppendFloat(dst, float64(index%1000000)*13.37, 'f', 2, 64)
	if index%2 == 0 {
		return append(dst, ",paid\n"...)
	}
	return append(dst, ",open\n"...)
}

func benchmarkJSONLine(dst []byte, index int) []byte {
	dst = append(dst, `{"ID":`...)
	dst = strconv.AppendInt(dst, int64(index), 10)
	dst = append(dst, `,"Name":"Customer `...)
	dst = strconv.AppendInt(dst, int64(index), 10)
	dst = append(dst, `","Email":"customer`...)
	dst = strconv.AppendInt(dst, int64(index), 10)
	dst = append(dst, `@example.com","Amount":`...)
	dst = strconv.AppendFloat(dst, float64(index%1000000)*13.37, 'f', 2, 64)
	if index%2 == 0 {
		return append(dst, `,"Status":"paid"}`+"\n"...)
	}
	return append(dst, `,"Status":"open"}`+"\n"...)
}

func headedGenerator(header string, total int, format func([]byte, int) []byte) *rowGenerator {
	generator := &rowGenerator{total: total, format: format}
	if header != "" {
		generator.total++
		inner := format
		generator.format = func(dst []byte, index int) []byte {
			if index == 0 {
				return append(dst, header...)
			}
			return inner(dst, index-1)
		}
	}
	return generator
}

type heapSampler struct {
	samples []uint64
}

func (s *heapSampler) sample() {
	s.samples = append(s.samples, heapAfterGC())
}

func (s *heapSampler) check(t *testing.T, name string, minimum int) {
	t.Helper()
	if len(s.samples) < minimum {
		t.Fatalf("%s: %d samples", name, len(s.samples))
	}
	lowest, highest := s.samples[0], s.samples[0]
	for _, sample := range s.samples {
		lowest = min(lowest, sample)
		highest = max(highest, sample)
	}
	last := len(s.samples) - 1
	t.Logf("%s: heap after GC in MB: first %.2f, last %.2f, spread %.2f over %d samples", name, float64(s.samples[0])/1e6, float64(s.samples[last])/1e6, float64(highest-lowest)/1e6, len(s.samples))
	if highest-lowest > 1<<20 {
		t.Errorf("%s: the heap changed by %d bytes while the conversion went on", name, highest-lowest)
	}
}

type countingSampler struct {
	sampler *heapSampler
	lines   int
	every   int
}

func (c *countingSampler) Write(data []byte) (int, error) {
	for _, character := range data {
		if character == '\n' {
			c.lines++
			if c.lines%c.every == 0 {
				c.sampler.sample()
			}
		}
	}
	return len(data), nil
}

func TestConvertingXlsxToCSVKeepsTheHeapFlat(t *testing.T) {
	path := writeManyRows(t, conversionMemoryRows)
	sampler := &heapSampler{}
	sink := &countingSampler{sampler: sampler, every: conversionSampleStep}
	workbook, err := OpenWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	summary, err := workbook.ToCSV(sink, XlsxToCSVOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Rows != conversionMemoryRows {
		t.Fatalf("wrote %d rows", summary.Rows)
	}
	sampler.check(t, "xlsx to CSV", 6)
}

func TestConvertingXlsxToJSONKeepsTheHeapFlat(t *testing.T) {
	path := writeManyRows(t, conversionMemoryRows)
	sampler := &heapSampler{}
	sink := &countingSampler{sampler: sampler, every: conversionSampleStep}
	workbook, err := OpenWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	summary, err := workbook.ToJSON(sink, XlsxToJSONOptions{Format: FormatNDJSON, Rows: RowsAsArrays})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Rows != conversionMemoryRows {
		t.Fatalf("wrote %d rows", summary.Rows)
	}
	sampler.check(t, "xlsx to NDJSON", 6)
}

func TestConvertingCSVToXlsxKeepsTheHeapFlat(t *testing.T) {
	sampler := &heapSampler{}
	generator := headedGenerator("ID,Name,Email,Amount,Status\n", conversionMemoryRows, benchmarkCSVLine)
	generator.onSample = func(int) { sampler.sample() }
	result, err := CSVToXlsx(generator, io.Discard, CSVToXlsxOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != conversionMemoryRows+1 {
		t.Fatalf("wrote %d rows", result.Rows)
	}
	sampler.check(t, "CSV to xlsx", 6)
}

func TestConvertingJSONToXlsxKeepsTheHeapFlat(t *testing.T) {
	sampler := &heapSampler{}
	generator := headedGenerator("", conversionMemoryRows, benchmarkJSONLine)
	generator.onSample = func(int) { sampler.sample() }
	result, err := JSONToXlsx(generator, io.Discard, JSONToXlsxOptions{Format: FormatNDJSON})
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != conversionMemoryRows+1 {
		t.Fatalf("wrote %d rows", result.Rows)
	}
	sampler.check(t, "NDJSON to xlsx", 6)
}

type stallingWriter struct {
	release chan struct{}
	written atomic.Int64
}

func (s *stallingWriter) Write(data []byte) (int, error) {
	<-s.release
	s.written.Add(int64(len(data)))
	return len(data), nil
}

func TestASlowDestinationStopsTheCSVReader(t *testing.T) {
	generator := headedGenerator("a,b,c,d,e\n", 1000000, benchmarkCSVLine)
	stall := &stallingWriter{release: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		_, err := CSVToXlsx(generator, stall, CSVToXlsxOptions{})
		done <- err
	}()
	time.Sleep(400 * time.Millisecond)
	first := generator.produced.Load()
	time.Sleep(400 * time.Millisecond)
	second := generator.produced.Load()
	if first != second {
		t.Errorf("the source made %d more rows while the destination was stopped", second-first)
	}
	t.Logf("source rows while the destination was stopped: %d of 1,000,000", second)
	if second > 50000 {
		t.Errorf("the source made %d rows before the destination accepted any byte", second)
	}
	close(stall.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestASlowDestinationStopsTheXlsxReader(t *testing.T) {
	path := writeManyRows(t, 100000)
	workbook, err := OpenWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	stall := &stallingWriter{release: make(chan struct{})}
	var rows atomic.Int64
	counted := &rowCountingWriter{target: stall, rows: &rows}
	done := make(chan error, 1)
	go func() {
		_, err := workbook.ToCSV(counted, XlsxToCSVOptions{})
		done <- err
	}()
	time.Sleep(300 * time.Millisecond)
	if stall.written.Load() != 0 {
		t.Fatal("the stopped destination accepted data")
	}
	close(stall.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if counted.largestWrite > textFlushBytes+8192 {
		t.Errorf("the largest write was %d bytes", counted.largestWrite)
	}
}

type rowCountingWriter struct {
	target       io.Writer
	rows         *atomic.Int64
	largestWrite int
}

func (r *rowCountingWriter) Write(data []byte) (int, error) {
	r.largestWrite = max(r.largestWrite, len(data))
	r.rows.Add(int64(bytes.Count(data, []byte("\n"))))
	return r.target.Write(data)
}
