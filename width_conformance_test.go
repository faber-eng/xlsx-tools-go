package xlsx

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func loadConformanceWidthCases(t *testing.T) []conformanceCase {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", "conformance", "width-cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []conformanceCase
	if err := json.Unmarshal(content, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func TestWidthConformanceCasesExist(t *testing.T) {
	cases := loadConformanceWidthCases(t)
	if len(cases) < 50 {
		t.Fatalf("only %d width cases", len(cases))
	}
}

type widthCorpus struct {
	Texts   [][]json.RawMessage `json:"texts"`
	Numbers [][]json.RawMessage `json:"numbers"`
}

func decodeWidthEntry[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestWidthRulesMatchNpm(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("testdata", "conformance", "width-corpus.json"))
	if err != nil {
		t.Fatal(err)
	}
	var corpus widthCorpus
	if err := json.Unmarshal(content, &corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus.Texts) < 1000 || len(corpus.Numbers) < 10000 {
		t.Fatalf("corpus too small: %d texts, %d numbers", len(corpus.Texts), len(corpus.Numbers))
	}
	for _, entry := range corpus.Texts {
		text, want := decodeWidthEntry[string](t, entry[0]), decodeWidthEntry[int](t, entry[1])
		if got := displayWidth(text); got != want {
			t.Fatalf("displayWidth(%q) = %d, npm gives %d", text, got, want)
		}
	}
	var calculator widthCalculator
	for _, entry := range corpus.Numbers {
		value := decodeWidthEntry[float64](t, entry[0])
		format := decodeWidthEntry[string](t, entry[1])
		fontSize := decodeWidthEntry[float64](t, entry[2])
		want := decodeWidthEntry[int](t, entry[3])
		cell := gridCell{kind: kindNumber, number: value, style: Style{NumberFormat: format, FontSize: fontSize}}
		if got := calculator.cellWidth(&cell); got != want {
			t.Fatalf("width of %v with format %q and font size %v = %d, npm gives %d", value, format, fontSize, got, want)
		}
	}
}

func TestWidthOfSpecialNumbers(t *testing.T) {
	var calculator widthCalculator
	for _, test := range []struct {
		value  float64
		format string
		want   int
	}{
		{math.NaN(), "0.00", 3},
		{math.Inf(1), "0.00", 8},
		{math.Inf(-1), "#,##0", 9},
		{math.NaN(), "", 3},
	} {
		if got := calculator.formattedNumberLength(test.value, test.format); got != test.want {
			t.Errorf("%v with %q: want %d, got %d", test.value, test.format, test.want, got)
		}
	}
}

func TestWidthCalculatorKeepsCacheBounded(t *testing.T) {
	var calculator widthCalculator
	for index := range 5000 {
		calculator.formattedNumberLength(1, "0."+strings.Repeat("0", index%200)+"\"x\"")
		calculator.formattedNumberLength(1, "\"v"+strconv.Itoa(index)+"\"0")
	}
	if len(calculator.formats) > maxCachedFormats {
		t.Fatalf("cache holds %d formats", len(calculator.formats))
	}
}
