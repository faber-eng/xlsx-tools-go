package xlsx

import (
	"bytes"
	"testing"
)

func TestCellWithoutAValueIsEmpty(t *testing.T) {
	const url = "https://example.com/a"
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	cells := []Cell{{}, {Formula: "=1+1"}, {Link: url}, {Type: TypeNumber}, {Value: Number(5)}}
	if err := writer.WriteRows([]Row{{Cells: cells}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	values := collectRows(t, output.Bytes(), ReadOptions{Formulas: true})[0].Values
	if len(values) != len(cells) {
		t.Fatalf("%d values", len(values))
	}
	for index, kind := range []ValueKind{ValueEmpty, ValueFormula, ValueFormula, ValueEmpty, ValueNumber} {
		if values[index].Kind() != kind {
			t.Errorf("cell %d has the kind %v, want %v", index, values[index].Kind(), kind)
		}
	}
	plain := collectRows(t, output.Bytes(), ReadOptions{})[0].Values
	if text, _ := plain[2].AsText(); text != url || plain[1].Kind() != ValueEmpty {
		t.Errorf("link %q, formula result %v", text, plain[1].Kind())
	}
}
