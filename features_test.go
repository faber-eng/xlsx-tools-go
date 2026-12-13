package xlsx

import (
	"bytes"
	"strings"
	"testing"
)

func TestFeatureLimits(t *testing.T) {
	tests := []struct {
		name string
		cell Cell
		want string
	}{
		{"formula too long", Cell{Formula: strings.Repeat("1+", 4097)}, "has more than 8192 characters"},
		{"link too long", Cell{Link: "https://x.test/" + strings.Repeat("a", 250)}, "has more than 255 characters"},
		{"formula and link", Cell{Formula: "1+1", Link: "https://x.test"}, "has a formula and a link"},
		{"list item with comma", Cell{List: []string{"a,b"}}, "contains a comma"},
		{"list too long", Cell{List: []string{strings.Repeat("a", 200), strings.Repeat("b", 100)}}, "has more than 255 characters"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			writer, err := NewWriter(&output, Options{})
			if err != nil {
				t.Fatal(err)
			}
			rows := []Row{{Cells: []Cell{test.cell}}}
			if strings.HasPrefix(test.name, "list") {
				err = writer.WriteHeaderRows(rows)
			} else {
				err = writer.WriteRows(rows)
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("want an error with %q, got %v", test.want, err)
			}
		})
	}
}

func TestObjectsNeverMakeFormulas(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	objects := []map[string]any{{"a": map[string]any{"formula": "=1+1"}, "b": "=2+2", "c": map[string]any{"link": "https://x.test"}}}
	if err := writer.WriteObjects(objects); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	parts := unzipParts(t, output.Bytes())
	sheet := string(parts["xl/worksheets/sheet1.xml"])
	if strings.Contains(sheet, "<f>") || strings.Contains(string(parts["xl/workbook.xml"]), "calcPr") {
		t.Fatalf("a plain object made a formula: %s", sheet)
	}
}
