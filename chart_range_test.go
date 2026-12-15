package xlsx

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

const chartRangeSeedStep = 25

var chartRangeFormula = regexp.MustCompile(`<c:val><c:numRef><c:f>(.*?)</c:f>`)

func goChartRangeVerdict(input string) string {
	reference, err := parseChartReference(input, "series 1")
	if err != nil {
		var chartErr *ChartError
		if !errors.As(err, &chartErr) {
			return "other:" + err.Error()
		}
		return string(chartErr.Code) + ":" + chartErr.Message
	}
	chart := &resolvedChart{chartType: ChartColumn, grouping: ChartClustered, legend: LegendRight, series: []resolvedSeries{{values: reference, color: "4472C4"}}}
	part := chartPartXML(chart, chartDataSheet{name: "Sheet1", rows: 13, headerRows: 1})
	return "ok:" + chartRangeFormula.FindStringSubmatch(string(part))[1]
}

func loadChartRangeCorpus(t testing.TB) [][2]string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", "conformance", "chart-range-corpus.json"))
	if err != nil {
		t.Fatal(err)
	}
	var corpus [][2]string
	if err := json.Unmarshal(content, &corpus); err != nil {
		t.Fatal(err)
	}
	return corpus
}

func TestChartRangeVerdictsMatchNpm(t *testing.T) {
	corpus := loadChartRangeCorpus(t)
	if len(corpus) < 20000 {
		t.Fatalf("the corpus has %d inputs", len(corpus))
	}
	accepted := 0
	for _, entry := range corpus {
		input, want := entry[0], entry[1]
		if !utf8.ValidString(input) {
			continue
		}
		got := goChartRangeVerdict(input)
		if strings.HasPrefix(want, "ok:") {
			accepted++
		}
		if got != want {
			t.Errorf("%q: go %q, npm %q", input, got, want)
		}
	}
	if accepted < 1000 {
		t.Fatalf("only %d accepted inputs", accepted)
	}
}

var (
	oracleColumnOnly = regexp.MustCompile(`^\$?([A-Z]{1,3})$`)
	oracleRange      = regexp.MustCompile(`^\$?([A-Z]{1,3})\$?(\d{1,7})(?::\$?([A-Z]{1,3})\$?(\d{1,7}))?$`)
)

func oracleVerdict(input string) string {
	if utf16Length(input) > 40 {
		return "BAD_RANGE:long"
	}
	if match := oracleColumnOnly.FindStringSubmatch(input); match != nil {
		column := columnNumber(match[1])
		if column >= 16384 {
			return "BAD_RANGE:past"
		}
		return fmt.Sprintf("ok:'Sheet1'!$%s$2:$%s$13", match[1], match[1])
	}
	match := oracleRange.FindStringSubmatch(input)
	if match == nil {
		return "BAD_RANGE:shape"
	}
	firstColumn, firstRow := columnNumber(match[1]), mustAtoi(match[2])
	lastColumn, lastRow := firstColumn, firstRow
	if match[3] != "" {
		lastColumn, lastRow = columnNumber(match[3]), mustAtoi(match[4])
	}
	if max(firstColumn, lastColumn) >= 16384 || min(firstRow, lastRow) < 1 || max(firstRow, lastRow) > 1048576 {
		return "BAD_RANGE:outside"
	}
	if firstColumn != lastColumn && firstRow != lastRow {
		return "BAD_RANGE:two-dimensional"
	}
	letters := func(column int) string { return string(appendColumnName(nil, column)) }
	first := fmt.Sprintf("$%s$%d", letters(min(firstColumn, lastColumn)), min(firstRow, lastRow))
	last := fmt.Sprintf("$%s$%d", letters(max(firstColumn, lastColumn)), max(firstRow, lastRow))
	if first == last {
		return "ok:'Sheet1'!" + first
	}
	return "ok:'Sheet1'!" + first + ":" + last
}

func mustAtoi(text string) int {
	value, _ := strconv.Atoi(text)
	return value
}

func classify(verdict string) string {
	switch {
	case strings.HasPrefix(verdict, "ok:"):
		return verdict
	case strings.Contains(verdict, "is too long"):
		return "BAD_RANGE:long"
	case strings.Contains(verdict, "is past XFD"):
		return "BAD_RANGE:past"
	case strings.Contains(verdict, "is outside the sheet"):
		return "BAD_RANGE:outside"
	case strings.Contains(verdict, "more than one column and more than one row"):
		return "BAD_RANGE:two-dimensional"
	case strings.Contains(verdict, "is not a column such as B"):
		return "BAD_RANGE:shape"
	}
	return verdict
}

func FuzzChartRange(f *testing.F) {
	for index, entry := range loadChartRangeCorpus(f) {
		if utf8.ValidString(entry[0]) && (strings.HasPrefix(entry[1], "ok:") || index%chartRangeSeedStep == 0) {
			f.Add(entry[0])
		}
	}
	f.Fuzz(func(t *testing.T, input string) {
		if !utf8.ValidString(input) {
			return
		}
		verdict := goChartRangeVerdict(input)
		if strings.HasPrefix(verdict, "other:") {
			t.Fatalf("%q: %s", input, verdict)
		}
		if got, want := classify(verdict), oracleVerdict(input); got != want {
			t.Fatalf("%q: go %q, oracle %q", input, got, want)
		}
		if strings.HasPrefix(verdict, "ok:") {
			reference := strings.TrimPrefix(verdict, "ok:'Sheet1'!")
			again := goChartRangeVerdict(strings.ReplaceAll(reference, "$", ""))
			if again != verdict {
				t.Fatalf("%q: normalized %q gives %q", input, verdict, again)
			}
		}
	})
}
