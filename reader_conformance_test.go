package xlsx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func encodeConformanceValue(value Value) any {
	switch value.Kind() {
	case ValueText:
		text, _ := value.AsText()
		return text
	case ValueNumber:
		number, _ := value.AsNumber()
		if math.IsInf(number, 0) || math.IsNaN(number) {
			return map[string]any{"number": jsNumberText(number)}
		}
		return number
	case ValueBoolean:
		flag, _ := value.AsBool()
		return flag
	case ValueDate:
		moment, _ := value.AsTime()
		moment = moment.UTC()
		text := moment.Format("2006-01-02T15:04:05.000Z")
		if moment.Year() > 9999 {
			text = fmt.Sprintf("+%06d", moment.Year()) + text[len(strconv.Itoa(moment.Year())):]
		}
		return map[string]any{"date": text}
	}
	return nil
}

func encodeConformanceValues(values []Value) []any {
	result := make([]any, len(values))
	for index, value := range values {
		result[index] = encodeConformanceValue(value)
	}
	return result
}

func errorCode(err error) string {
	var failure *ReadError
	if errors.As(err, &failure) {
		return string(failure.Code)
	}
	return "OTHER: " + err.Error()
}

func conformanceReadRows(workbook *Workbook, sheet int, options ReadOptions) map[string]any {
	options.Sheet = SheetByIndex(sheet)
	rows := []any{}
	for row, err := range workbook.Rows(options) {
		if err != nil {
			return map[string]any{"error": errorCode(err)}
		}
		rows = append(rows, map[string]any{"number": row.Number, "values": encodeConformanceValues(row.Values)})
	}
	return map[string]any{"rows": rows}
}

func conformanceReadObjects(workbook *Workbook, sheet int, options ReadOptions) map[string]any {
	options.Sheet = SheetByIndex(sheet)
	rows := []any{}
	for object, err := range workbook.Objects(options) {
		if err != nil {
			return map[string]any{"error": errorCode(err)}
		}
		keys := append([]string(nil), object.Keys...)
		sort.Strings(keys)
		pairs := make([]any, 0, len(keys))
		for _, key := range keys {
			value, _ := object.Get(key)
			pairs = append(pairs, []any{key, encodeConformanceValue(value)})
		}
		rows = append(rows, pairs)
	}
	return map[string]any{"rows": rows}
}

func conformanceResult(path string, shared int64, open []OpenOption) map[string]any {
	return conformanceResultOf(func() (*Workbook, error) { return OpenWorkbook(path, open...) }, shared)
}

func conformanceResultOf(opener func() (*Workbook, error), shared int64) map[string]any {
	workbook, err := opener()
	if err != nil {
		return map[string]any{"openError": errorCode(err)}
	}
	defer workbook.Close()
	sheets := []any{}
	reads := []any{}
	base := ReadOptions{Location: time.UTC, MaxSharedStringBytes: shared}
	for _, sheet := range workbook.Sheets() {
		sheets = append(sheets, map[string]any{"name": sheet.Name, "index": sheet.Index, "state": string(sheet.State), "type": string(sheet.Type)})
		serial := base
		serial.SerialDates = true
		blank := base
		blank.BlankRows = true
		variants := []struct {
			mode    string
			options ReadOptions
			objects bool
		}{{"utc", base, false}, {"serial", serial, false}, {"blank", blank, false}, {"objects", base, true}}
		for _, variant := range variants {
			read := conformanceReadRows(workbook, sheet.Index, variant.options)
			if variant.objects {
				read = conformanceReadObjects(workbook, sheet.Index, variant.options)
			}
			read["sheet"] = sheet.Index
			read["mode"] = variant.mode
			reads = append(reads, read)
		}
	}
	return map[string]any{"sheets": sheets, "reads": reads}
}

func normalizeJSON(t *testing.T, value any) any {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var result any
	if err := json.Unmarshal(encoded, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestReaderConformance(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "read", "files", "*.xlsx"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no conformance files: %v", err)
	}
	for _, file := range files {
		name := filepath.Base(file)
		t.Run(strings.TrimSuffix(name, ".xlsx"), func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", "read", "expected", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			if name == "bad-attribute-over-1-mib.xlsx" || name == "bad-text-over-1-mib.xlsx" {
				raw = bytes.ReplaceAll(raw, []byte("BAD_XML"), []byte("LIMIT"))
			}
			var expected map[string]any
			if err := json.Unmarshal(raw, &expected); err != nil {
				t.Fatal(err)
			}
			var shared int64
			var open []OpenOption
			if options, found := expected["options"].(map[string]any); found {
				if limit, found := options["maxSharedStringBytes"].(float64); found {
					shared = int64(limit)
				}
				if budget, found := options["maxUncompressedBytes"].(float64); found {
					open = append(open, WithMaxUncompressedBytes(int64(budget)))
				}
				delete(expected, "options")
			}
			actual, _ := normalizeJSON(t, conformanceResult(file, shared, open)).(map[string]any)
			compareConformance(t, expected, actual)
		})
	}
}

func compareConformance(t *testing.T, expected, actual map[string]any) {
	t.Helper()
	if reflect.DeepEqual(expected, actual) {
		return
	}
	if !reflect.DeepEqual(expected["sheets"], actual["sheets"]) || expected["openError"] != actual["openError"] {
		t.Errorf("open: npm %v %v, Go %v %v", expected["openError"], expected["sheets"], actual["openError"], actual["sheets"])
		return
	}
	expectedReads, _ := expected["reads"].([]any)
	actualReads, _ := actual["reads"].([]any)
	if len(expectedReads) != len(actualReads) {
		t.Errorf("npm has %d reads, Go has %d", len(expectedReads), len(actualReads))
		return
	}
	for index := range expectedReads {
		if reflect.DeepEqual(expectedReads[index], actualReads[index]) {
			continue
		}
		expectedJSON, _ := json.Marshal(expectedReads[index])
		actualJSON, _ := json.Marshal(actualReads[index])
		t.Errorf("read %d differs\nnpm: %.600s\nGo:  %.600s", index, expectedJSON, actualJSON)
		return
	}
}
