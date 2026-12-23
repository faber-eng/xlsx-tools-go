package xlsx

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

type rowRecorder struct {
	rows    [][]gridCell
	shapes  []packedShape
	skipped int
}

func (r *rowRecorder) writeRow(cells []gridCell) error {
	r.rows = append(r.rows, slices.Clone(cells))
	return nil
}

func (r *rowRecorder) writePackedRow(cells []gridCell, shape packedShape) error {
	r.rows = append(r.rows, slices.Clone(cells))
	r.shapes = append(r.shapes, packedShape{columns: slices.Clone(shape.columns), width: shape.width})
	return nil
}

func (r *rowRecorder) skipRows(count int) error {
	r.skipped += count
	return nil
}

func (r *rowRecorder) addMerge(int, int, int, int) error { return nil }

func packedOf(skip int, values ...Value) *packedRow {
	row := &packedRow{}
	row.fill(values, time.UTC)
	row.skipRows = skip
	return row
}

func TestPackedRowKeepsOnlyTheCellsWithAValue(t *testing.T) {
	cases := []struct {
		name    string
		values  []Value
		columns []int
		width   int
	}{
		{"no values", nil, nil, 1},
		{"all empty", make([]Value, 5), nil, 5},
		{"gaps", []Value{{}, Int(1), {}, {}, Text("a"), {}}, []int{1, 4}, 6},
		{"dense", []Value{Int(1), Bool(true)}, []int{0, 1}, 2},
		{"empty text is blank", []Value{Text(""), Int(1)}, []int{1}, 2},
	}
	for _, test := range cases {
		target := &rowRecorder{}
		layout := newTableLayout(target, typingOptions{location: time.UTC}, 0)
		if err := layout.addPackedRow(packedOf(0, test.values...)); err != nil {
			t.Fatal(err)
		}
		shape := target.shapes[0]
		if !slices.Equal(shape.columns, test.columns) || len(target.rows[0]) != len(test.columns) || shape.width != test.width || layout.width != test.width || layout.nextRow != 1 {
			t.Errorf("%s: columns %v, width %d, layout width %d", test.name, shape.columns, shape.width, layout.width)
		}
	}
}

func TestPackedRowSkipsRowsAndRefusesTooManyColumns(t *testing.T) {
	target := &rowRecorder{}
	layout := newTableLayout(target, typingOptions{location: time.UTC}, 0)
	if err := layout.addPackedRow(packedOf(3, Int(1))); err != nil {
		t.Fatal(err)
	}
	if target.skipped != 3 || layout.nextRow != 4 {
		t.Errorf("skipped %d, next row %d", target.skipped, layout.nextRow)
	}
	if err := layout.addPackedRow(packedOf(0, make([]Value, maxColumns+1)...)); err == nil {
		t.Error("a row with too many columns was accepted")
	}
}

type packedSource struct {
	gap    int
	values []Value
}

func packedSources() []packedSource {
	moment := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	long := Text(strings.Repeat("wide text ", 20))
	far := make([]Value, 40)
	far[39] = long
	return []packedSource{
		{0, []Value{Text("a"), {}, Int(1)}},
		{2, []Value{{}, {}, {}, Number(2.5), Bool(true)}},
		{0, nil},
		{0, make([]Value, 7)},
		{5, []Value{Date(moment), {}, Text("line one\nline two"), {}, {}}},
		{0, far},
		{1, []Value{{}, Text(""), long, {}, Number(math.Pi)}},
		{0, []Value{{}, {}, {}, {}, {}, {}, {}, {}, {}, Text("late column")}},
		{0, []Value{Text("last")}},
	}
}

func writeSources(t *testing.T, options Options, header []Value, packed bool) map[string][]byte {
	t.Helper()
	options.Location = time.UTC
	var output bytes.Buffer
	target := newXlsxTarget(&output, options, OverflowNewSheet)
	var headerRow *Row
	if header != nil {
		built := xlsHeaderRow(header, time.UTC)
		headerRow = &built
		if err := target.writeHeader(built); err != nil {
			t.Fatal(err)
		}
	}
	var body packedRow
	for _, source := range packedSources() {
		gap := source.gap
		next, err := target.needsNextSheetFor(gap)
		if err != nil {
			t.Fatal(err)
		}
		if next {
			if err := target.nextSheet(headerRow); err != nil {
				t.Fatal(err)
			}
			gap = 0
		}
		if packed {
			body.fill(source.values, time.UTC)
			body.skipRows = gap
			err = target.writePacked(&body)
		} else {
			cells := []Cell{{}}
			if len(source.values) > 0 {
				cells = make([]Cell, len(source.values))
				for index := range source.values {
					cells[index] = xlsCell(source.values[index], time.UTC, false)
				}
			}
			err = target.writeRow(Row{Cells: cells, Sparse: true, SkipRows: gap})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := target.finish(); err != nil {
		t.Fatal(err)
	}
	return unzipAll(t, output.Bytes())
}

func TestPackedRowsGiveTheSamePartsAsFullRows(t *testing.T) {
	header := []Value{Text("name"), {}, Text("count"), Date(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))}
	cases := map[string]struct {
		options Options
		header  []Value
	}{
		"plain":                    {Options{}, nil},
		"header, freeze, filter":   {Options{FreezeRows: 1, AutoFilter: true}, header},
		"new sheets":               {Options{MaxRows: 6, FreezeRows: 1, AutoFilter: true}, header},
		"skip past the sheet":      {Options{MaxRows: 3}, header},
		"column formats":           {Options{Columns: []Column{{Width: 4, Wrap: WrapOn}, {VerticalAlign: "top"}, {Wrap: WrapOff}}}, header},
		"fixed widths":             {Options{ColumnWidths: []float64{5, 8, 30}}, header},
		"columns empty in sample":  {Options{WidthSampleRows: 1}, header},
		"two sampled rows":         {Options{WidthSampleRows: 2, MaxRows: 8}, nil},
		"automatic width is off":   {Options{AutoWidth: AutoWidthOff}, header},
		"small maximum width":      {Options{MaxColumnWidth: 12, MaxRowHeight: 40}, nil},
		"every row is in a sample": {Options{WidthSampleRows: 100}, nil},
	}
	for name, test := range cases {
		full := writeSources(t, test.options, test.header, false)
		packed := writeSources(t, test.options, test.header, true)
		if len(full) != len(packed) {
			t.Errorf("%s: %d and %d parts", name, len(full), len(packed))
		}
		for part, content := range full {
			if !bytes.Equal(content, packed[part]) {
				t.Errorf("%s: %s differs\n%s\n%s", name, part, content, packed[part])
			}
		}
	}
}
