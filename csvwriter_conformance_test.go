package xlsx

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type csvWriterCell struct {
	Kind   string          `json:"t"`
	Value  json.RawMessage `json:"v"`
	Repeat string          `json:"repeat"`
	Count  int             `json:"count"`
}

type csvWriterRow struct {
	Cells    []csvWriterCell
	Sequence int
	Many     int
}

func (r *csvWriterRow) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '[' {
		return json.Unmarshal(data, &r.Cells)
	}
	var object struct {
		Sequence int `json:"sequence"`
		Many     int `json:"many"`
	}
	if err := json.Unmarshal(data, &object); err != nil {
		return err
	}
	r.Sequence, r.Many = object.Sequence, object.Many
	return nil
}

type csvWriterCase struct {
	Options map[string]any `json:"options"`
	Rows    []csvWriterRow `json:"rows"`
	Result  struct {
		Rows  int   `json:"rows"`
		Bytes int64 `json:"bytes"`
	} `json:"result"`
	Error *struct {
		Code   string `json:"code"`
		Record int    `json:"record"`
	} `json:"error"`
}

func csvWriterValue(t *testing.T, cell csvWriterCell) Value {
	t.Helper()
	switch cell.Kind {
	case "text":
		if cell.Repeat != "" {
			return Text(strings.Repeat(cell.Repeat, cell.Count))
		}
		var text string
		if err := json.Unmarshal(cell.Value, &text); err != nil {
			t.Fatal(err)
		}
		return Text(text)
	case "number":
		var named string
		if json.Unmarshal(cell.Value, &named) == nil {
			switch named {
			case "NaN":
				return Number(math.NaN())
			case "Infinity":
				return Number(math.Inf(1))
			case "-Infinity":
				return Number(math.Inf(-1))
			}
			t.Fatalf("unknown number %q", named)
		}
		number, err := strconv.ParseFloat(string(cell.Value), 64)
		if err != nil {
			t.Fatal(err)
		}
		return Number(number)
	case "bool":
		return Bool(string(cell.Value) == "true")
	case "date":
		var text string
		if err := json.Unmarshal(cell.Value, &text); err != nil {
			t.Fatal(err)
		}
		moment, err := time.Parse("2006-01-02T15:04:05.000Z", text)
		if err != nil {
			t.Fatal(err)
		}
		return Date(moment)
	}
	return Empty()
}

func csvWriterRows(t *testing.T, definition csvWriterCase) [][]Value {
	t.Helper()
	var rows [][]Value
	for _, row := range definition.Rows {
		switch {
		case row.Many > 0:
			for index := range row.Many {
				rows = append(rows, []Value{
					Number(float64(index)),
					Text("Customer " + strconv.Itoa(index) + ", \"x\""),
					Number(float64(index) * 13.37),
					Bool(index%2 == 0),
					Empty(),
				})
			}
		case row.Sequence > 0:
			values := make([]Value, row.Sequence)
			for index := range values {
				values[index] = Number(float64(index))
			}
			rows = append(rows, values)
		default:
			values := make([]Value, len(row.Cells))
			for index, cell := range row.Cells {
				values[index] = csvWriterValue(t, cell)
			}
			rows = append(rows, values)
		}
	}
	return rows
}

func csvWriterOptionsFrom(options map[string]any) CSVWriterOptions {
	return CSVWriterOptions{
		Delimiter:        optionText(options, "delimiter"),
		EOL:              optionText(options, "lineEnding"),
		NoBOM:            optionFalse(options, "bom"),
		NoEscapeFormulas: optionFalse(options, "escapeFormulas"),
		Location:         time.UTC,
	}
}

func TestCSVWriterConformance(t *testing.T) {
	directories, err := filepath.Glob(filepath.Join("testdata", "csvwriter", "*"))
	if err != nil || len(directories) == 0 {
		t.Fatalf("no cases: %v", err)
	}
	for _, directory := range directories {
		t.Run(filepath.Base(directory), func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(directory, "case.json"))
			if err != nil {
				t.Fatal(err)
			}
			var definition csvWriterCase
			if err := json.Unmarshal(raw, &definition); err != nil {
				t.Fatal(err)
			}
			rows := csvWriterRows(t, definition)
			options := csvWriterOptionsFrom(definition.Options)
			var expected []byte
			if definition.Error == nil {
				if expected, err = os.ReadFile(filepath.Join(directory, "expected.csv")); err != nil {
					t.Fatal(err)
				}
			}
			for _, batched := range []bool{false, true} {
				var output bytes.Buffer
				writer, err := NewCSVWriter(&output, options)
				if err != nil {
					t.Fatal(err)
				}
				var failure error
				var summary CSVSummary
				if batched {
					failure = writer.WriteRows(rows)
				} else {
					for _, row := range rows {
						if failure = writer.WriteRow(row); failure != nil {
							break
						}
					}
				}
				if failure == nil {
					summary, failure = writer.Close()
				}
				if definition.Error != nil {
					var converted *ConvertError
					if !errors.As(failure, &converted) || string(converted.Code) != definition.Error.Code || converted.Record != definition.Error.Record {
						t.Fatalf("batched %v: want %+v, got %v", batched, *definition.Error, failure)
					}
					continue
				}
				if failure != nil {
					t.Fatalf("batched %v: %v", batched, failure)
				}
				if !bytes.Equal(output.Bytes(), expected) {
					t.Fatalf("batched %v: output differs from the npm package\n got %q\nwant %q", batched, csvWriterExcerpt(output.Bytes()), csvWriterExcerpt(expected))
				}
				if summary.Rows != definition.Result.Rows || summary.Bytes != definition.Result.Bytes {
					t.Fatalf("batched %v: summary %+v, npm %+v", batched, summary, definition.Result)
				}
			}
		})
	}
}

func csvWriterExcerpt(data []byte) []byte {
	if len(data) > 600 {
		return data[:600]
	}
	return data
}
