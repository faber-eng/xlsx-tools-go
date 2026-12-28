package xlsx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

type convertCaseError struct {
	Name   string `json:"name"`
	Code   string `json:"code"`
	Record int    `json:"record"`
}

type convertCaseFile struct {
	Kind    string           `json:"kind"`
	Input   string           `json:"input"`
	Source  string           `json:"source"`
	Options map[string]any   `json:"options"`
	Output  string           `json:"output"`
	Error   convertCaseError `json:"error"`
}

func optionText(options map[string]any, key string) string {
	text, _ := options[key].(string)
	return text
}

func optionInt(options map[string]any, key string) int {
	number, _ := options[key].(float64)
	return int(number)
}

func optionFalse(options map[string]any, key string) bool {
	flag, found := options[key].(bool)
	return found && !flag
}

func optionTrue(options map[string]any, key string) bool {
	flag, _ := options[key].(bool)
	return flag
}

func writerOptionsFrom(options map[string]any) Options {
	result := Options{SheetName: optionText(options, "sheetName"), SheetState: SheetState(optionText(options, "sheetState")), FreezeRows: optionInt(options, "freezeRows"), MaxRows: optionInt(options, "maxRows")}
	if widths, found := options["columnWidths"].([]any); found {
		for _, width := range widths {
			result.ColumnWidths = append(result.ColumnWidths, width.(float64))
		}
	}
	if optionText(options, "dateTimeZone") == "utc" {
		result.Location = time.UTC
	}
	return result
}

type convertObjectColumn struct {
	Key         string   `json:"key"`
	Header      string   `json:"header"`
	Type        CellType `json:"type"`
	Format      string   `json:"format"`
	Style       Style    `json:"style"`
	List        []string `json:"list"`
	ListFormula string   `json:"listFormula"`
	ListLastRow int      `json:"listLastRow"`
}

func objectColumnsFrom(t *testing.T, options map[string]any) []ObjectColumn {
	t.Helper()
	raw, found := options["objectColumns"]
	if !found {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	var parsed []convertObjectColumn
	if err := json.Unmarshal(encoded, &parsed); err != nil {
		t.Fatal(err)
	}
	columns := make([]ObjectColumn, len(parsed))
	for index, column := range parsed {
		columns[index] = ObjectColumn{Key: column.Key, Header: column.Header, Type: column.Type, Format: column.Format, Style: column.Style, List: column.List, ListFormula: column.ListFormula, ListLastRow: column.ListLastRow}
	}
	return columns
}

func readOptionsFrom(options map[string]any) ReadOptions {
	result := ReadOptions{SerialDates: optionFalse(options, "dates"), NoTypes: optionFalse(options, "types"), BlankRows: optionTrue(options, "blankRows"), HeaderRow: optionInt(options, "headerRow")}
	if optionText(options, "dateTimeZone") == "utc" {
		result.Location = time.UTC
	}
	switch sheet := options["sheet"].(type) {
	case string:
		result.Sheet = SheetByName(sheet)
	case float64:
		result.Sheet = SheetByIndex(int(sheet))
	}
	return result
}

func openOptionsFrom(options map[string]any) []OpenOption {
	var result []OpenOption
	if limit, found := options["maxUncompressedBytes"].(float64); found {
		result = append(result, WithMaxUncompressedBytes(int64(limit)))
	}
	if limit, found := options["maxSourceBytes"].(float64); found {
		result = append(result, WithMaxSourceBytes(int64(limit)))
	}
	if limit, found := options["maxTextChars"].(float64); found {
		result = append(result, WithMaxTextChars(int64(limit)))
	}
	if limit, found := options["maxCells"].(float64); found {
		result = append(result, WithMaxCells(int64(limit)))
	}
	if label, found := options["encoding"].(string); found {
		result = append(result, WithEncoding(label))
	}
	return result
}

func convertCaseRun(t *testing.T, definition convertCaseFile, input []byte, source func([]byte) io.Reader) ([]byte, error) {
	t.Helper()
	options := definition.Options
	var output bytes.Buffer
	switch definition.Kind {
	case "csvToXlsx":
		_, err := CSVToXlsx(source(input), &output, CSVToXlsxOptions{
			Writer:         writerOptionsFrom(options),
			Delimiter:      optionText(options, "delimiter"),
			Encoding:       optionText(options, "encoding"),
			NoHeader:       optionFalse(options, "header"),
			NoTypes:        optionFalse(options, "types"),
			KeepEmptyLines: optionFalse(options, "skipEmptyLines"),
			SheetOverflow:  SheetOverflow(optionText(options, "sheetOverflow")),
		})
		return output.Bytes(), err
	case "jsonToXlsx":
		_, err := JSONToXlsx(source(input), &output, JSONToXlsxOptions{
			Writer:         writerOptionsFrom(options),
			Format:         JSONFormat(optionText(options, "format")),
			ObjectColumns:  objectColumnsFrom(t, options),
			ExtraKeys:      ExtraKeys(optionText(options, "extraKeys")),
			Types:          optionTrue(options, "types"),
			MaxRecordBytes: optionInt(options, "maxRecordBytes"),
			SheetOverflow:  SheetOverflow(optionText(options, "sheetOverflow")),
		})
		return output.Bytes(), err
	case "xlsToXlsx":
		_, err := XlsToXlsx(source(input), &output, XlsToXlsxOptions{
			ReadOptions:   readOptionsFrom(options),
			Open:          openOptionsFrom(options),
			Writer:        writerOptionsFrom(options),
			NoHeader:      optionFalse(options, "header"),
			SheetOverflow: SheetOverflow(optionText(options, "sheetOverflow")),
		})
		return output.Bytes(), err
	}
	workbook, err := OpenWorkbookReader(bytes.NewReader(input), int64(len(input)), openOptionsFrom(options)...)
	if err != nil {
		return nil, err
	}
	defer workbook.Close()
	switch definition.Kind {
	case "xlsxToCsv":
		_, err = workbook.ToCSV(&output, XlsxToCSVOptions{
			ReadOptions:    readOptionsFrom(options),
			Delimiter:      optionText(options, "delimiter"),
			EOL:            optionText(options, "eol"),
			BOM:            optionTrue(options, "bom"),
			EscapeFormulas: optionTrue(options, "escapeFormulas"),
		})
	case "xlsxToJson":
		_, err = workbook.ToJSON(&output, XlsxToJSONOptions{
			ReadOptions: readOptionsFrom(options),
			Format:      JSONFormat(optionText(options, "format")),
			Rows:        RowShape(optionText(options, "rows")),
		})
	default:
		t.Fatalf("unknown kind %q", definition.Kind)
	}
	return output.Bytes(), err
}

func describeConvertError(err error) convertCaseError {
	var converted *ConvertError
	var read *ReadError
	var limit *SheetRowLimitError
	switch {
	case errors.As(err, &converted):
		return convertCaseError{Name: "ConvertError", Code: string(converted.Code), Record: converted.Record}
	case errors.As(err, &read):
		return convertCaseError{Name: "XlsxReadError", Code: string(read.Code)}
	case errors.As(err, &limit):
		return convertCaseError{Name: "SheetRowLimitError"}
	}
	if strings.HasPrefix(err.Error(), "xlsx: Encoding must be one of: ") {
		return convertCaseError{Name: "TypeError"}
	}
	return convertCaseError{Name: "Error: " + err.Error()}
}

func compareConvertOutput(t *testing.T, directory string, definition convertCaseFile, got []byte) {
	t.Helper()
	if definition.Output == "text" {
		want, err := os.ReadFile(filepath.Join(directory, "expected.out"))
		if err != nil {
			t.Fatal(err)
		}
		comparePart(t, "output", want, got)
		return
	}
	want := readExpectedParts(t, filepath.Join(directory, "expected"))
	parts := unzipParts(t, got)
	if wantNames, gotNames := sortedKeys(want), sortedKeys(parts); strings.Join(wantNames, ",") != strings.Join(gotNames, ",") {
		t.Fatalf("parts differ\nwant: %v\ngot:  %v", wantNames, gotNames)
	}
	for _, name := range sortedKeys(want) {
		comparePart(t, name, want[name], parts[name])
	}
}

func TestConvertConformance(t *testing.T) {
	directories, err := filepath.Glob(filepath.Join("testdata", "convert", "*"))
	if err != nil || len(directories) == 0 {
		t.Fatalf("no conversion cases: %v", err)
	}
	sources := map[string]func([]byte) io.Reader{
		"whole": func(data []byte) io.Reader { return bytes.NewReader(data) },
		"bytes": func(data []byte) io.Reader { return iotest.OneByteReader(bytes.NewReader(data)) },
		"seven": func(data []byte) io.Reader { return &chunkReader{data: data, size: 7} },
	}
	for _, directory := range directories {
		content, err := os.ReadFile(filepath.Join(directory, "case.json"))
		if err != nil {
			t.Fatal(err)
		}
		var definition convertCaseFile
		if err := json.Unmarshal(content, &definition); err != nil {
			t.Fatal(err)
		}
		inputPath := filepath.Join(directory, definition.Input)
		if definition.Source != "" {
			inputPath = filepath.Join(directory, definition.Source)
		}
		input, err := os.ReadFile(inputPath)
		if err != nil {
			t.Fatal(err)
		}
		for sourceName, source := range sources {
			if sourceName != "whole" && !strings.HasSuffix(definition.Kind, "ToXlsx") {
				continue
			}
			t.Run(filepath.Base(directory)+"/"+sourceName, func(t *testing.T) {
				got, err := convertCaseRun(t, definition, input, source)
				if definition.Output == "error" {
					want := definition.Error
					if _, found := definition.Options["sheetState"]; found {
						want = convertCaseError{Name: "ConvertError", Code: string(ConvertBadOption)}
					}
					if err == nil {
						t.Fatalf("want %+v, got no error", want)
					}
					actual := describeConvertError(err)
					if actual != want {
						t.Fatalf("want %+v, got %+v (%v)", want, actual, err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				compareConvertOutput(t, directory, definition, got)
			})
		}
	}
}

type chunkReader struct {
	data []byte
	size int
}

func (r *chunkReader) Read(buffer []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	count := min(r.size, len(buffer), len(r.data))
	copy(buffer, r.data[:count])
	r.data = r.data[count:]
	return count, nil
}
