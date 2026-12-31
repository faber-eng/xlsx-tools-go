package xlsx

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

var largeIntegers = []struct {
	number int64
	digits string
	kind   ValueKind
}{
	{1 << 53, "9007199254740992", ValueNumber},
	{-(1 << 53), "-9007199254740992", ValueNumber},
	{1<<53 + 1, "9007199254740993", ValueText},
	{-(1<<53 + 1), "-9007199254740993", ValueText},
	{1234567890123456789, "1234567890123456789", ValueText},
	{math.MaxInt64, "9223372036854775807", ValueText},
	{math.MinInt64, "-9223372036854775808", ValueText},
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
		if item.kind == ValueNumber {
			continue
		}
		value := Int(item.number)
		values := readShownCells(t, Options{DetectNumbers: true}, Row{Cells: []Cell{
			{Value: value},
			{Value: value, Type: TypeNumber},
			{Value: Formula("A9").WithResult(value).Value()},
			{Value: Comment("note").On(value)},
		}})
		if len(values) != 4 {
			t.Fatalf("%d cells", len(values))
		}
		for index, found := range values {
			if text, isText := found.AsText(); !isText || text != item.digits {
				t.Errorf("%s, cell %d: kind %v, text %q", item.digits, index, found.Kind(), text)
			}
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
