package xlsx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var (
	goldenCellAddress   = regexp.MustCompile(`^([A-Z]+)(\d+)$`)
	goldenPrefixes      = regexp.MustCompile(`_xlfn\.|_xlws\.`)
	goldenThisRow       = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_.]*\[\[#This Row\],\[([^\]]+)\]\]`)
	goldenDeletedSheet  = regexp.MustCompile(`#REF!\$?[A-Z]+\$?\d+(?::\$?[A-Z]+\$?\d+)?`)
	goldenStructuredRef = regexp.MustCompile(`[A-Za-z]*\[@[^\]]+\]|[A-Za-z]+\[[^\]]+\]`)
)

func normalizedGoldenText(text string) string {
	return goldenThisRow.ReplaceAllString(goldenPrefixes.ReplaceAllString(text, ""), "[@$1]")
}

func expectedGoldenText(file, formula string) string {
	text := goldenDeletedSheet.ReplaceAllString(formula[1:], "#REF!")
	if file != "excel-formulas.xml" {
		return text
	}
	return goldenStructuredRef.ReplaceAllString(text, "#REF!")
}

func goldenColumn(letters string) int {
	column := 0
	for index := 0; index < len(letters); index++ {
		column = column*26 + int(letters[index]-'A') + 1
	}
	return column - 1
}

func plainResult(value Value) any {
	switch value.Kind() {
	case ValueText:
		text, _ := value.AsText()
		return text
	case ValueNumber:
		number, _ := value.AsNumber()
		return number
	case ValueBoolean:
		flag, _ := value.AsBool()
		return flag
	}
	return ""
}

func TestFormulasMatchTheTextOfExcel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "formulas", "excel-formulas.json"))
	if err != nil {
		t.Fatal(err)
	}
	var golden map[string][]struct {
		Address string  `json:"address"`
		Kind    string  `json:"kind"`
		Formula string  `json:"formula"`
		Array   *string `json:"array"`
		Value   any     `json:"value"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"excel-formulas.xlsx", "excel-formulas.xml"} {
		workbook, err := OpenWorkbook(filepath.Join("testdata", "formulas", "files", file))
		if err != nil {
			t.Fatal(err)
		}
		defer workbook.Close()
		checked := 0
		for sheet, cells := range golden {
			rows := map[int][]Value{}
			for row, err := range workbook.Rows(ReadOptions{Sheet: SheetByName(sheet), Formulas: true, SerialDates: true, Location: time.UTC}) {
				if err != nil {
					t.Fatalf("%s %s: %v", file, sheet, err)
				}
				rows[row.Number] = row.Values
			}
			for _, cell := range cells {
				match := goldenCellAddress.FindStringSubmatch(cell.Address)
				column, rowNumber := goldenColumn(match[1]), 0
				for _, digit := range match[2] {
					rowNumber = rowNumber*10 + int(digit-'0')
				}
				var value Value
				if values := rows[rowNumber]; column < len(values) {
					value = values[column]
				}
				where := file + " " + sheet + "!" + cell.Address + " (" + cell.Formula + ")"
				want := cell.Value
				if want == nil {
					want = ""
				}
				if cell.Kind == "dataTable" {
					if value.Kind() == ValueFormula || plainResult(value) != want {
						t.Errorf("%s: data table cell gave %#v, want %v", where, value, want)
					}
					continue
				}
				formula, isFormula := value.AsFormula()
				if !isFormula {
					t.Errorf("%s: want a formula value, got kind %d", where, value.Kind())
					continue
				}
				checked++
				if got := normalizedGoldenText(formula.Formula); got != expectedGoldenText(file, cell.Formula) {
					t.Errorf("%s: formula %q, want %q", where, got, expectedGoldenText(file, cell.Formula))
				}
				if got := plainResult(formula.Result); got != want {
					t.Errorf("%s: result %#v, want %#v", where, got, want)
				}
				wantArray := ""
				if cell.Array != nil {
					wantArray = *cell.Array
				}
				if formula.Array != wantArray {
					t.Errorf("%s: array %q, want %q", where, formula.Array, wantArray)
				}
			}
		}
		if checked < 100 {
			t.Errorf("%s: only %d formula cells were checked", file, checked)
		}
	}
}

func TestExcelFixtureWritesSharedMastersBeforeDependants(t *testing.T) {
	file := filepath.Join("testdata", "formulas", "files", "excel-formulas.xlsx")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	parts := unzipParts(t, raw)
	pattern := regexp.MustCompile(`<f t="shared"([^>]*?)/?>`)
	index := regexp.MustCompile(`si="(\d+)"`)
	shared := 0
	for name, content := range parts {
		if !strings.HasPrefix(name, "xl/worksheets/sheet") {
			continue
		}
		masters := map[string]bool{}
		for _, match := range pattern.FindAllStringSubmatch(string(content), -1) {
			si := index.FindStringSubmatch(match[1])
			if si == nil {
				t.Fatal(name)
			}
			shared++
			if strings.Contains(match[1], `ref="`) {
				masters[si[1]] = true
			} else if !masters[si[1]] {
				t.Errorf("%s: a dependant of si %s comes before its master", name, si[1])
			}
		}
	}
	if shared <= 40 {
		t.Fatalf("only %d shared cells", shared)
	}
}
