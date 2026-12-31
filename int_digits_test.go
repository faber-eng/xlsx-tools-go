package xlsx

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"
)

var largeIntegers = []struct {
	number int64
	digits string
	kind   ValueKind
}{
	{1<<53 - 1, "9007199254740991", ValueNumber},
	{-(1<<53 - 1), "-9007199254740991", ValueNumber},
	{1 << 53, "9007199254740992", ValueNumber},
	{-(1 << 53), "-9007199254740992", ValueNumber},
	{1<<53 + 1, "9007199254740993", ValueText},
	{-(1<<53 + 1), "-9007199254740993", ValueText},
	{1234567890123456789, "1234567890123456789", ValueText},
	{math.MaxInt64, "9223372036854775807", ValueText},
	{math.MinInt64, "-9223372036854775808", ValueText},
}

func expectInteger(t *testing.T, label string, found Value, number int64, digits string, kind ValueKind) {
	t.Helper()
	if found.Kind() != kind {
		t.Errorf("%s, %s: kind %v, want %v", label, digits, found.Kind(), kind)
		return
	}
	if text, isText := found.AsText(); isText && text != digits {
		t.Errorf("%s, %s: text %q", label, digits, text)
	}
	if value, isNumber := found.AsNumber(); isNumber && value != float64(number) {
		t.Errorf("%s, %s: number %v", label, digits, value)
	}
}

func readShownCells(t *testing.T, options Options, row Row) []Value {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{row}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	workbook, err := OpenWorkbookReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	var values []Value
	for row, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		values = append(values, row.Values...)
	}
	return values
}

func TestIntKeepsAllDigitsOfALargeInteger(t *testing.T) {
	for _, item := range largeIntegers {
		value := Int(item.number)
		if value.Kind() != item.kind {
			t.Errorf("%s: kind %v", item.digits, value.Kind())
		}
		if text, isText := value.AsText(); isText && text != item.digits {
			t.Errorf("%s: text %q", item.digits, text)
		}
		if number, isNumber := value.AsNumber(); isNumber && number != float64(item.number) {
			t.Errorf("%s: number %v", item.digits, number)
		}
	}
}

func TestIntKeepsItsDigitsInCSVWithoutAFormulaGuard(t *testing.T) {
	for _, noEscape := range []bool{false, true} {
		for _, item := range largeIntegers {
			var output bytes.Buffer
			writer, err := NewCSVWriter(&output, CSVWriterOptions{NoBOM: true, EOL: "\n", NoEscapeFormulas: noEscape})
			if err != nil {
				t.Fatal(err)
			}
			if err := writer.WriteRow([]Value{Int(item.number), Text(item.digits)}); err != nil {
				t.Fatal(err)
			}
			if _, err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			guarded := item.digits
			if !noEscape && item.number < 0 {
				guarded = "'" + guarded
			}
			if want := item.digits + "," + guarded + "\n"; output.String() != want {
				t.Errorf("no escape %t: got %q, want %q", noEscape, output.String(), want)
			}
		}
	}
}

func TestIntKeepsItsDigitsInEachKindOfCell(t *testing.T) {
	for _, item := range largeIntegers {
		value := Int(item.number)
		cells := []Cell{
			{Value: value},
			{Value: value, Type: TypeNumber},
			{Value: Formula("A9").WithResult(value).Value()},
			{Value: Comment("note").On(value)},
		}
		for _, header := range []bool{false, true} {
			values := readShownCells(t, Options{DetectNumbers: true}, Row{Cells: cells, Header: header})
			if len(values) != len(cells) {
				t.Fatalf("header %t: %d cells", header, len(values))
			}
			for index, found := range values {
				expectInteger(t, fmt.Sprintf("header %t, cell %d", header, index), found, item.number, item.digits, item.kind)
			}
		}
	}
}

func TestIntKeepsItsDigitsInObjects(t *testing.T) {
	for _, item := range largeIntegers {
		object := map[string]any{"a": Int(item.number), "b": item.number, "c": int(item.number)}
		if item.number > 0 {
			object["d"] = uint64(item.number)
		}
		var output bytes.Buffer
		writer, err := NewWriter(&output, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.WriteObjects([]map[string]any{object}); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		values := tplRowsOf(t, output.Bytes(), 0)[2]
		if len(values) != len(object) {
			t.Fatalf("%s: %d cells", item.digits, len(values))
		}
		for index, found := range values {
			expectInteger(t, fmt.Sprintf("object cell %d", index), found, item.number, item.digits, item.kind)
		}
	}
}

func TestIntKeepsItsDigitsInATemplate(t *testing.T) {
	source := tplSimpleTemplate(t)
	for _, item := range largeIntegers {
		filled := tplFill(t, source, []map[string]any{{"date": Int(item.number), "item": item.number, "qty": Int(item.number)}}, nil, TemplateOptions{})
		values := tplRowsOf(t, filled.data, 0)[5]
		if len(values) < 3 {
			t.Fatalf("%s: %d cells", item.digits, len(values))
		}
		for index, found := range values[:3] {
			expectInteger(t, fmt.Sprintf("template cell %d", index), found, item.number, item.digits, item.kind)
		}
	}
}

func TestAConditionalFormatRefusesAnIntPastTheExactRange(t *testing.T) {
	for _, item := range largeIntegers {
		_, err := NewWriter(&bytes.Buffer{}, Options{ConditionalFormats: []ConditionalFormat{
			CellValueFormat("A1:A5", OperatorGreaterThan, Int(item.number)).WithStyle(ConditionalStyle{Color: "#ff0000"}),
		}})
		if item.kind == ValueNumber && err != nil {
			t.Errorf("%s: %v", item.digits, err)
		}
		if item.kind == ValueText && (err == nil || !strings.Contains(err.Error(), "past 2^53")) {
			t.Errorf("%s: got %v", item.digits, err)
		}
	}
}

func TestIntKeepsItsDigitsAsTheTextOfALink(t *testing.T) {
	for _, item := range largeIntegers {
		var output bytes.Buffer
		writer, err := NewWriter(&output, Options{})
		if err != nil {
			t.Fatal(err)
		}
		link := Link("https://example.com/").WithText(Int(item.number))
		if err := writer.WriteObjects([]map[string]any{{"a": link}}); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		values := tplRowsOf(t, output.Bytes(), 0)[2]
		if len(values) != 1 {
			t.Fatalf("%s: %d cells", item.digits, len(values))
		}
		formula, isFormula := values[0].AsFormula()
		if !isFormula {
			t.Fatalf("%s: the link has the kind %v", item.digits, values[0].Kind())
		}
		expectInteger(t, "link text", formula.Result, item.number, item.digits, ValueText)
	}
}

func TestIntKeepsItsDigitsInASingleTemplateValue(t *testing.T) {
	var source bytes.Buffer
	writer, err := NewWriter(&source, Options{SheetName: "Data"})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("{{id}}")}, {Value: Text("{{plain}}")}}}}); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("{{item}}")}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	for _, item := range largeIntegers {
		filled := tplFill(t, source.Bytes(), []map[string]any{{"item": "x"}}, map[string]any{"id": Int(item.number), "plain": item.number}, TemplateOptions{Area: CellArea("Data", "A2")})
		values := tplRowsOf(t, filled.data, 0)[1]
		if len(values) != 2 {
			t.Fatalf("%s: %d cells", item.digits, len(values))
		}
		for index, found := range values {
			expectInteger(t, fmt.Sprintf("single value %d", index), found, item.number, item.digits, item.kind)
		}
	}
}

func TestAnUnsignedIntegerPastInt64KeepsItsDigits(t *testing.T) {
	object := map[string]any{"a": uint64(math.MaxUint64), "b": uint64(math.MaxInt64) + 1}
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteObjects([]map[string]any{object}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	values := tplRowsOf(t, output.Bytes(), 0)[2]
	if len(values) != 2 {
		t.Fatalf("%d cells", len(values))
	}
	for index, want := range []string{"18446744073709551615", "9223372036854775808"} {
		if text, isText := values[index].AsText(); !isText || text != want {
			t.Errorf("got %q, text %t, want %q", text, isText, want)
		}
	}
}
