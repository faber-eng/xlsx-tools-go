package xlsx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func encodeFormulaConformanceValue(value Value) any {
	formula, isFormula := value.AsFormula()
	if !isFormula {
		return encodeConformanceValue(value)
	}
	encoded := map[string]any{"formula": formula.Formula, "result": encodeFormulaConformanceValue(formula.Result)}
	if formula.Array != "" {
		encoded["array"] = formula.Array
	}
	return encoded
}

func formulaConformanceRows(workbook *Workbook, sheet int, options ReadOptions, objects bool) map[string]any {
	options.Sheet = SheetByIndex(sheet)
	rows := []any{}
	if objects {
		for object, err := range workbook.Objects(options) {
			if err != nil {
				return map[string]any{"error": errorCode(err)}
			}
			keys := append([]string(nil), object.Keys...)
			sort.Strings(keys)
			pairs := make([]any, 0, len(keys))
			for _, key := range keys {
				value, _ := object.Get(key)
				pairs = append(pairs, []any{key, encodeFormulaConformanceValue(value)})
			}
			rows = append(rows, pairs)
		}
		return map[string]any{"rows": rows}
	}
	for row, err := range workbook.Rows(options) {
		if err != nil {
			return map[string]any{"error": errorCode(err)}
		}
		values := make([]any, len(row.Values))
		for index, value := range row.Values {
			values[index] = encodeFormulaConformanceValue(value)
		}
		rows = append(rows, map[string]any{"number": row.Number, "values": values})
	}
	return map[string]any{"rows": rows}
}

func formulaConformanceResult(t *testing.T, path string) map[string]any {
	t.Helper()
	workbook, err := OpenWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	sheets := []any{}
	reads := []any{}
	base := ReadOptions{Location: time.UTC}
	for _, sheet := range workbook.Sheets() {
		sheets = append(sheets, map[string]any{"name": sheet.Name, "index": sheet.Index, "state": string(sheet.State)})
		variants := []struct {
			mode    string
			serial  bool
			formula bool
			objects bool
		}{{"formulas", false, true, false}, {"formulas-serial", true, true, false}, {"formulas-objects", false, true, true}, {"plain", false, false, false}}
		for _, variant := range variants {
			options := base
			options.SerialDates = variant.serial
			options.Formulas = variant.formula
			read := formulaConformanceRows(workbook, sheet.Index, options, variant.objects)
			read["sheet"] = sheet.Index
			read["mode"] = variant.mode
			reads = append(reads, read)
		}
	}
	return map[string]any{"sheets": sheets, "reads": reads}
}

func TestFormulaConformance(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "formulas", "files", "*"))
	if err != nil || len(files) < 80 {
		t.Fatalf("formula conformance files: %v (%d)", err, len(files))
	}
	for _, file := range files {
		name := filepath.Base(file)
		t.Run(strings.TrimSuffix(name, filepath.Ext(name)), func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", "formulas", "expected", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var expected map[string]any
			if err := json.Unmarshal(raw, &expected); err != nil {
				t.Fatal(err)
			}
			actual, _ := normalizeJSON(t, formulaConformanceResult(t, file)).(map[string]any)
			compareConformance(t, expected, actual)
		})
	}
}
