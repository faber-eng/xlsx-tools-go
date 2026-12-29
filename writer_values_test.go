package xlsx

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"math"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

type valuesFeed func(writer *Writer, rows [][]Value) error

func feedAsRows(writer *Writer, rows [][]Value) error {
	list := make([]Row, len(rows))
	for index, values := range rows {
		cells := make([]Cell, len(values))
		for column := range values {
			cells[column] = Cell{Value: values[column]}
		}
		list[index] = Row{Cells: cells}
	}
	return writer.WriteRows(list)
}

func feedAsValues(writer *Writer, rows [][]Value) error {
	return writer.WriteValues(rows)
}

func everyKindRow(index int) []Value {
	number := strconv.Itoa(index)
	return []Value{
		Empty(),
		Text(""),
		Text("Customer " + number + " & <co>"),
		Text("12"),
		Text("2026-12-18"),
		Text("true"),
		Number(float64(index) * 1.25),
		Int(int64(index)),
		Number(-0.5),
		Bool(index%2 == 0),
		Date(time.Date(2026, 12, 1+index%28, index%24, index%60, 0, 0, time.UTC)),
		Date(time.Date(1850, 1, 1, 0, 0, 0, 0, time.UTC)),
		Formula("A" + number + "*2").WithResult(Number(4)).Value(),
		Formula("B" + number).WithResult(Text("shown")).Value(),
		Formula("1+1").Value(),
		Formula("TRUE()").WithResult(Bool(true)).Value(),
		Formula("A1").WithResult(Date(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))).Value(),
	}
}

func everyKindRows(count, offset int) [][]Value {
	rows := make([][]Value, count)
	for index := range rows {
		rows[index] = everyKindRow(offset + index)
	}
	return rows
}

type valuesScenario struct {
	name    string
	options Options
	fails   bool
	write   func(writer *Writer, feed valuesFeed) error
}

func valuesScenarios() []valuesScenario {
	return []valuesScenario{
		{name: "every kind", write: func(writer *Writer, feed valuesFeed) error {
			return feed(writer, everyKindRows(300, 0))
		}},
		{name: "every kind with number detection and a zone", options: Options{DetectNumbers: true, Location: time.FixedZone("test", 7*3600)}, write: func(writer *Writer, feed valuesFeed) error {
			return feed(writer, everyKindRows(300, 5))
		}},
		{name: "calls of different sizes", write: func(writer *Writer, feed valuesFeed) error {
			rows := everyKindRows(100, 0)
			for _, size := range []int{1, 0, 7, 50, 42} {
				if err := feed(writer, rows[:size]); err != nil {
					return err
				}
				rows = rows[size:]
			}
			return nil
		}},
		{name: "rows of different lengths and empty rows", write: func(writer *Writer, feed valuesFeed) error {
			rows := [][]Value{
				{Text("a"), Text("b"), Text("c")},
				nil,
				{},
				{Text("only")},
				{Empty(), Empty()},
				{Text("a"), Text("b"), Text("c"), Text("d"), Text("e")},
				{Number(1)},
			}
			return feed(writer, rows)
		}},
		{name: "column layout and widths", options: Options{
			ColumnWidths: []float64{12, 15, 30},
			Columns:      []Column{{Width: 10, Wrap: WrapOn}, {Wrap: WrapOff}, {VerticalAlign: "top"}},
			MaxRowHeight: 60,
		}, write: func(writer *Writer, feed valuesFeed) error {
			return feed(writer, everyKindRows(200, 0))
		}},
		{name: "wrapped long text with column widths", options: Options{ColumnWidths: []float64{8, 8}, MaxRowHeight: 100}, write: func(writer *Writer, feed valuesFeed) error {
			long := strings.Repeat("word ", 40) + "\nsecond line"
			rows := [][]Value{{Text(long), Text("short")}, {Text("short"), Text(long)}, {Number(123456789012), Bool(true)}}
			return feed(writer, rows)
		}},
		{name: "auto width on", options: Options{AutoWidth: AutoWidthOn, WidthSampleRows: 20, MaxColumnWidth: 40}, write: func(writer *Writer, feed valuesFeed) error {
			return feed(writer, everyKindRows(300, 0))
		}},
		{name: "auto width off", options: Options{AutoWidth: AutoWidthOff}, write: func(writer *Writer, feed valuesFeed) error {
			return feed(writer, everyKindRows(50, 0))
		}},
		{name: "auto width on with fixed widths", options: Options{AutoWidth: AutoWidthOn, ColumnWidths: []float64{5, 8, 9, 20}, WidthSampleRows: 7}, write: func(writer *Writer, feed valuesFeed) error {
			return feed(writer, everyKindRows(90, 0))
		}},
		{name: "rows that end before the sample is full", options: Options{AutoWidth: AutoWidthOn, WidthSampleRows: 500}, write: func(writer *Writer, feed valuesFeed) error {
			return feed(writer, everyKindRows(30, 0))
		}},
		{name: "rowspan open from an earlier row", write: func(writer *Writer, feed valuesFeed) error {
			first := Row{Cells: []Cell{{Value: Text("tall"), Rowspan: 4}, {Value: Text("wide"), Colspan: 2, Rowspan: 2}, {Value: Int(1)}}}
			if err := writer.WriteRows([]Row{first}); err != nil {
				return err
			}
			return feed(writer, [][]Value{{Text("a"), Text("b")}, {Text("c"), Text("d"), Text("e")}, {Text("f")}, {Text("g"), Number(2)}, {Text("h")}})
		}},
		{name: "rowspan open and empty rows", write: func(writer *Writer, feed valuesFeed) error {
			first := Row{Cells: []Cell{{Value: Text("tall"), Rowspan: 3}}}
			if err := writer.WriteRows([]Row{first}); err != nil {
				return err
			}
			return feed(writer, [][]Value{nil, {}, {Text("x")}, {Text("y")}})
		}},
		{name: "rowspan open at the end of the sheet", write: func(writer *Writer, feed valuesFeed) error {
			first := Row{Cells: []Cell{{Value: Text("tall"), Rowspan: 10}, {Value: Text("wide"), Colspan: 3}}}
			if err := writer.WriteRows([]Row{first}); err != nil {
				return err
			}
			return feed(writer, [][]Value{{Text("x")}, {Text("y"), Text("z")}})
		}},
		{name: "header, then values", options: Options{FreezeRows: 1, AutoFilter: true}, write: func(writer *Writer, feed valuesFeed) error {
			header := []Cell{{Value: Text("id")}, {Value: Text("name")}, {Value: Text("when")}}
			if err := writer.WriteHeaderRows([]Row{{Cells: header}}); err != nil {
				return err
			}
			return feed(writer, everyKindRows(120, 0))
		}},
		{name: "header with column types, then text values", write: func(writer *Writer, feed valuesFeed) error {
			header := []Cell{
				{Value: Text("number"), Type: TypeNumber},
				{Value: Text("date"), Type: TypeDate},
				{Value: Text("flag"), Type: TypeBoolean},
				{Value: Text("money"), Style: Style{NumberFormat: "#,##0.00"}},
				{Value: Text("text"), Type: TypeText},
			}
			if err := writer.WriteHeaderRows([]Row{{Cells: header}}); err != nil {
				return err
			}
			rows := [][]Value{
				{Text("1,234.5"), Text("2026-12-18"), Text("yes"), Number(1234.5), Number(7)},
				{Text("abc"), Text("2026-12-18T10:30:00"), Text("false"), Text("5"), Bool(true)},
				{Number(3), Date(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)), Bool(false), Empty(), Text("007")},
				{Text("42"), Text("not a date"), Text("TRUE")},
			}
			return feed(writer, rows)
		}},
		{name: "header with a rowspan, then values", write: func(writer *Writer, feed valuesFeed) error {
			header := []Row{
				{Cells: []Cell{{Value: Text("Total"), Rowspan: 2}, {Value: Text("Group"), Colspan: 2}}},
				{Cells: []Cell{{Value: Text("A")}, {Value: Text("B")}}},
			}
			if err := writer.WriteHeaderRows(header); err != nil {
				return err
			}
			return feed(writer, everyKindRows(10, 0))
		}},
		{name: "header from html, then values", write: func(writer *Writer, feed valuesFeed) error {
			if err := writer.WriteHeader(`<tr><th rowspan="3">Id</th><th>Name</th></tr>`); err != nil {
				return err
			}
			return feed(writer, everyKindRows(10, 0))
		}},
		{name: "values between other row calls", write: func(writer *Writer, feed valuesFeed) error {
			if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("first"), Style: Style{FontWeight: "bold"}}, {Value: Int(1), Link: "https://example.com"}}}}); err != nil {
				return err
			}
			if err := feed(writer, everyKindRows(5, 0)); err != nil {
				return err
			}
			if err := writer.WriteChunk(`<tr><td>html</td><td colspan="2">span</td></tr>`); err != nil {
				return err
			}
			if err := feed(writer, everyKindRows(5, 9)); err != nil {
				return err
			}
			return writer.WriteRows([]Row{{SkipRows: 3, Cells: []Cell{{Value: Text("after skip")}}}})
		}},
		{name: "several sheets", options: Options{SheetName: "First", ExpectedRows: 40}, write: func(writer *Writer, feed valuesFeed) error {
			if err := feed(writer, everyKindRows(40, 0)); err != nil {
				return err
			}
			if err := writer.AddSheet("Second", WithColumnWidths(9, 9), WithFreezeRows(1)); err != nil {
				return err
			}
			if err := writer.WriteHeaderRows([]Row{{Cells: []Cell{{Value: Text("h1")}, {Value: Text("h2")}}}}); err != nil {
				return err
			}
			if err := feed(writer, everyKindRows(60, 3)); err != nil {
				return err
			}
			if err := writer.AddSheet("Third", WithAutoWidth(AutoWidthOn)); err != nil {
				return err
			}
			if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("tall"), Rowspan: 5}}}}); err != nil {
				return err
			}
			if err := feed(writer, everyKindRows(2, 3)); err != nil {
				return err
			}
			if err := writer.AddSheet("Fourth", WithSheetState(SheetHidden)); err != nil {
				return err
			}
			return feed(writer, everyKindRows(20, 1))
		}},
		{name: "row limit reached exactly", options: Options{MaxRows: 25}, write: func(writer *Writer, feed valuesFeed) error {
			return feed(writer, everyKindRows(25, 0))
		}},
		{name: "row limit passed in one call", options: Options{MaxRows: 25}, fails: true, write: func(writer *Writer, feed valuesFeed) error {
			return feed(writer, everyKindRows(40, 0))
		}},
		{name: "row limit passed in several calls", options: Options{MaxRows: 25}, fails: true, write: func(writer *Writer, feed valuesFeed) error {
			for range 5 {
				if err := feed(writer, everyKindRows(8, 0)); err != nil {
					return err
				}
			}
			return nil
		}},
		{name: "row limit with a header", options: Options{MaxRows: 10}, fails: true, write: func(writer *Writer, feed valuesFeed) error {
			if err := writer.WriteHeaderRows([]Row{{Cells: []Cell{{Value: Text("h")}}}}); err != nil {
				return err
			}
			return feed(writer, everyKindRows(10, 0))
		}},
		{name: "row limit with an open rowspan", options: Options{MaxRows: 5}, fails: true, write: func(writer *Writer, feed valuesFeed) error {
			if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("tall"), Rowspan: 9}}}}); err != nil {
				return err
			}
			return feed(writer, [][]Value{nil, nil, nil, nil, nil, nil})
		}},
		{name: "too many columns", fails: true, write: func(writer *Writer, feed valuesFeed) error {
			if err := feed(writer, everyKindRows(2, 0)); err != nil {
				return err
			}
			return feed(writer, [][]Value{make([]Value, maxColumns+1)})
		}},
		{name: "the last column", write: func(writer *Writer, feed valuesFeed) error {
			row := make([]Value, maxColumns)
			row[maxColumns-1] = Text("last")
			return feed(writer, [][]Value{row, {Text("next")}})
		}},
		{name: "formula that is too long", fails: true, write: func(writer *Writer, feed valuesFeed) error {
			return feed(writer, [][]Value{{Text("ok")}, {Formula(strings.Repeat("A1+", 4000) + "1").Value()}})
		}},
		{name: "array range that is not a range", fails: true, write: func(writer *Writer, feed valuesFeed) error {
			return feed(writer, [][]Value{{Text("ok"), Formula("A1").WithArray("not a range").Value()}})
		}},
		{name: "array range that overlaps", fails: true, write: func(writer *Writer, feed valuesFeed) error {
			return feed(writer, [][]Value{
				{Formula("SEQUENCE(2)").WithArray("A1:A2").Value()},
				{Formula("1+1").Value()},
			})
		}},
		{name: "array range that is valid", write: func(writer *Writer, feed valuesFeed) error {
			return feed(writer, [][]Value{
				{Formula("SEQUENCE(2,2)").WithResult(Number(1)).WithArray("A1:B2").Value(), Text("x")},
				{Text("y")},
				{Formula("1+1").WithResult(Number(2)).Value()},
			})
		}},
		{name: "header after values", fails: true, write: func(writer *Writer, feed valuesFeed) error {
			if err := feed(writer, everyKindRows(2, 0)); err != nil {
				return err
			}
			return writer.WriteHeaderRows([]Row{{Cells: []Cell{{Value: Text("late")}}}})
		}},
	}
}

type valuesOutcome struct {
	sum    [32]byte
	result Result
	err    string
}

func runValuesScenario(t *testing.T, scenario valuesScenario, feed valuesFeed, async bool) valuesOutcome {
	t.Helper()
	options := scenario.options
	options.Async = async
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	if err != nil {
		t.Fatal(err)
	}
	if err := scenario.write(writer, feed); err != nil {
		writer.Abort(err)
		return valuesOutcome{err: err.Error()}
	}
	result, err := writer.Close()
	if err != nil {
		return valuesOutcome{err: err.Error()}
	}
	return valuesOutcome{sum: sha256.Sum256(output.Bytes()), result: result}
}

func TestWriteValuesGivesTheBytesOfWriteRows(t *testing.T) {
	for _, scenario := range valuesScenarios() {
		for _, async := range []bool{false, true} {
			t.Run(scenario.name+" async="+strconv.FormatBool(async), func(t *testing.T) {
				expected := runValuesScenario(t, scenario, feedAsRows, async)
				actual := runValuesScenario(t, scenario, feedAsValues, async)
				if (expected.err != "") != scenario.fails {
					t.Fatalf("WriteRows error %q, fails is %v", expected.err, scenario.fails)
				}
				if expected.err != actual.err {
					t.Fatalf("WriteRows error %q, WriteValues error %q", expected.err, actual.err)
				}
				if expected.sum != actual.sum {
					t.Fatal("the bytes differ")
				}
				if !reflect.DeepEqual(expected.result, actual.result) {
					t.Fatalf("WriteRows result %+v, WriteValues result %+v", expected.result, actual.result)
				}
			})
		}
	}
}

func TestWriteValuesRowLimitErrorKeepsItsType(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{MaxRows: 3})
	if err != nil {
		t.Fatal(err)
	}
	err = writer.WriteValues(everyKindRows(5, 0))
	var limit *SheetRowLimitError
	if !errors.As(err, &limit) || !errors.Is(err, ErrSheetRowLimit) || limit.Limit != 3 {
		t.Fatalf("error %v", err)
	}
}

func TestWriteValuesCountsRowsLikeWriteRows(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{MaxRows: 100})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteValues([][]Value{{Text("a")}, nil, {}, {Text("b")}}); err != nil {
		t.Fatal(err)
	}
	if writer.RowCount() != 2 || writer.RemainingRows() != 98 {
		t.Fatalf("RowCount %d, RemainingRows %d", writer.RowCount(), writer.RemainingRows())
	}
}

func TestWriteValuesAfterCloseAndAfterFailureFails(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteValues(everyKindRows(2, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteValues(everyKindRows(1, 0)); err == nil || !strings.Contains(err.Error(), "the writer is closed") {
		t.Fatalf("after Close: %v", err)
	}
	writer, err = NewWriter(io.Discard, Options{MaxRows: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteValues(everyKindRows(2, 0)); err == nil {
		t.Fatal("no error at the row limit")
	}
	if err := writer.WriteValues(everyKindRows(1, 0)); err == nil || !strings.Contains(err.Error(), "the writer is closed") {
		t.Fatalf("after failure: %v", err)
	}
}

func TestWriteValuesWithNoRowsStillMarksTheDataStart(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteValues(nil); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteValues([][]Value{}); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteHeaderRows([]Row{{Cells: []Cell{{Value: Text("late")}}}}); err == nil {
		t.Fatal("the header after WriteValues must fail, as after WriteRows")
	}
}

func clobberValues(rows [][]Value) {
	for _, row := range rows {
		for column := range row {
			row[column] = Text("CLOBBERED")
		}
	}
}

func writeValuesWorkbook(t *testing.T, reuse bool, async bool) [32]byte {
	t.Helper()
	const rows = 3000
	const batchRows = 100
	const columns = 17
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{Async: async})
	if err != nil {
		t.Fatal(err)
	}
	shared := make([][]Value, batchRows)
	for index := range shared {
		shared[index] = make([]Value, columns)
	}
	for start := 0; start < rows; start += batchRows {
		batch := shared
		if !reuse {
			batch = make([][]Value, batchRows)
		}
		for offset := range batch {
			if !reuse {
				batch[offset] = make([]Value, columns)
			}
			copy(batch[offset], everyKindRow(start+offset))
		}
		if err := writer.WriteValues(batch); err != nil {
			t.Fatal(err)
		}
		if reuse {
			clobberValues(batch)
		}
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(output.Bytes())
}

func TestReusedValueSlicesGiveTheSameFileAsNewValueSlices(t *testing.T) {
	for _, async := range []bool{false, true} {
		t.Run("async="+strconv.FormatBool(async), func(t *testing.T) {
			if writeValuesWorkbook(t, false, async) != writeValuesWorkbook(t, true, async) {
				t.Fatal("the file changes when the caller overwrites its slices after WriteValues")
			}
		})
	}
}

func TestReusedValueSlicesWithOpenRowspansAndWidthSampling(t *testing.T) {
	build := func(reuse bool) [32]byte {
		var output bytes.Buffer
		writer, err := NewWriter(&output, Options{AutoWidth: AutoWidthOn, WidthSampleRows: 10})
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("tall"), Rowspan: 30}}}}); err != nil {
			t.Fatal(err)
		}
		shared := make([][]Value, 4)
		for index := range shared {
			shared[index] = make([]Value, 3)
		}
		for start := 0; start < 40; start += 4 {
			batch := shared
			if !reuse {
				batch = make([][]Value, 4)
				for index := range batch {
					batch[index] = make([]Value, 3)
				}
			}
			for offset := range batch {
				batch[offset][0] = Text("row " + strconv.Itoa(start+offset))
				batch[offset][1] = Number(float64(start + offset))
				batch[offset][2] = Text(strings.Repeat("x", (start+offset)%9))
			}
			if err := writer.WriteValues(batch); err != nil {
				t.Fatal(err)
			}
			if reuse {
				clobberValues(batch)
			}
		}
		if _, err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(output.Bytes())
	}
	if build(false) != build(true) {
		t.Fatal("the file changes when the caller overwrites its slices after WriteValues")
	}
}

func valuesAllocationBatch(rows int) [][]Value {
	batch := make([][]Value, rows)
	for index := range batch {
		batch[index] = []Value{
			Int(int64(index)),
			Text("Customer " + strconv.Itoa(index)),
			Text("customer" + strconv.Itoa(index) + "@example.com"),
			Number(float64(index) * 13.37),
			Text("paid"),
		}
	}
	return batch
}

func TestWriteValuesAllocationsPerRowOnBothWriters(t *testing.T) {
	for _, async := range []bool{false, true} {
		t.Run("async="+strconv.FormatBool(async), func(t *testing.T) {
			const batchRows = 1000
			batch := valuesAllocationBatch(batchRows)
			writer, err := NewWriter(io.Discard, Options{Async: async, ExpectedRows: 1000 * batchRows})
			if err != nil {
				t.Fatal(err)
			}
			for range 20 {
				if err := writer.WriteValues(batch); err != nil {
					t.Fatal(err)
				}
			}
			perBatch := testing.AllocsPerRun(50, func() {
				if err := writer.WriteValues(batch); err != nil {
					t.Error(err)
				}
			})
			if _, err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			if perRow := perBatch / batchRows; perRow > 0.01 {
				t.Fatalf("%.4f allocations per row, want at most 0.01", perRow)
			}
		})
	}
}

func TestWriteValuesHeapStaysFlat(t *testing.T) {
	for _, async := range []bool{false, true} {
		t.Run("async="+strconv.FormatBool(async), func(t *testing.T) {
			writer, err := NewWriter(io.Discard, Options{Async: async})
			if err != nil {
				t.Fatal(err)
			}
			batch := valuesAllocationBatch(1000)
			var samples []uint64
			for step := range 300 {
				if err := writer.WriteValues(batch); err != nil {
					t.Fatal(err)
				}
				if step%30 == 29 {
					samples = append(samples, heapAfterCollection())
				}
			}
			if _, err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			steady := samples[2:]
			low, high := steady[0], steady[0]
			for _, sample := range steady {
				low = min(low, sample)
				high = max(high, sample)
			}
			if high-low > 4<<20 {
				t.Fatalf("heap moved from %d to %d bytes", low, high)
			}
		})
	}
}

func TestWriteValuesWithFastCompressionGivesTheRowsOfDefaultCompression(t *testing.T) {
	var normal, fast bytes.Buffer
	for _, target := range []struct {
		mode   Compression
		output *bytes.Buffer
	}{{CompressionDefault, &normal}, {CompressionFast, &fast}} {
		writer, err := NewWriter(target.output, Options{Compression: target.mode})
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.WriteValues(everyKindRows(500, 0)); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(readAllRows(t, normal.Bytes()), readAllRows(t, fast.Bytes())) {
		t.Fatal("the rows differ")
	}
}

func BenchmarkWriteValues(b *testing.B) {
	batch := valuesAllocationBatch(1000)
	b.ReportAllocs()
	for b.Loop() {
		writer, err := NewWriter(io.Discard, Options{ExpectedRows: 1000001})
		if err != nil {
			b.Fatal(err)
		}
		for range 1000 {
			if err := writer.WriteValues(batch); err != nil {
				b.Fatal(err)
			}
		}
		if _, err := writer.Close(); err != nil {
			b.Fatal(err)
		}
	}
}

func TestWriteValuesTooWideRowFailsWithBoundedMemory(t *testing.T) {
	wide := make([]Value, 2000000)
	for index := range wide {
		wide[index] = Number(1)
	}
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	err = writer.WriteValues([][]Value{wide})
	runtime.ReadMemStats(&after)
	if err == nil || !strings.Contains(err.Error(), "row 1 has more than 16384 columns") {
		t.Fatalf("got %v, want the column limit error", err)
	}
	if grown := after.TotalAlloc - before.TotalAlloc; grown > 64<<20 {
		t.Fatalf("WriteValues allocated %d bytes for a row past the column limit", grown)
	}
}

func TestANestedValueWithoutAJSONFormIsAnErrorAndNoText(t *testing.T) {
	for name, value := range map[string]any{
		"NaN":      map[string]any{"a": math.NaN()},
		"infinity": []any{1, math.Inf(1)},
		"channel":  map[string]any{"a": make(chan int)},
	} {
		writer, err := NewWriter(io.Discard, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.WriteObjects([]map[string]any{{"nested": value}}); err == nil {
			t.Errorf("%s: no error", name)
		}
		writer.Abort(nil)
	}
}
