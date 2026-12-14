package xlsx

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	fuzzInputLimit      = 4 << 20
	fuzzSeedFileLimit   = 600 << 10
	fuzzTimeLimit       = 5 * time.Second
	fuzzAllocationLimit = 512 << 20
	fuzzHangLimit       = 20 * time.Second
)

func fuzzBuilderSeeds() [][]byte {
	strs := []sstString{{text: "alpha"}, {text: "beta gamma delta epsilon"}, {text: "zeta"}, {text: "eta theta iota kappa lambda mu"}, {text: "unicode üïö text", forceHigh: true}, {text: "rich", runs: 2, ext: 6}}
	numberRows := func(count int) [][]byte {
		var records [][]byte
		for row := 0; row < count; row++ {
			records = append(records, xNumber(row, 0, float64(row)*1.5, 0), xLabelSST(row, 1, row%6, 0))
		}
		return records
	}
	return [][]byte{
		buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: numberRows(40)}}, sst: sstRecords(strs, sstOptions{maxRecordBytes: 24, splitInHeader: 2})}, cfbOptions{}),
		buildXls(xlsSpec{xfFormats: []int{0, 14}, sheets: []xlsSheetSpec{{name: "Data", records: [][]byte{
			xMulRK(0, 0, []rkCell{{mustRK(1), 0}, {mustRK(2.5), 1}, {mustRK(-7), 0}}),
			xMulBlank(1, 0, 3), xNumber(1, 4, 3.25, 1), xBoolErr(2, 0, 1, false, 0), xBoolErr(2, 1, 15, true, 0), xLabel(2, 2, "lbl", 0),
		}}}}, cfbOptions{}),
		buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: append(append(append([][]byte{
			xFormulaNumber(0, 0, 4.5, 0), xFormulaSpecial(0, 1, 0, 0, 0)}, xStringResult("computed text", 4, 9)...),
			xFormulaSpecial(1, 0, 1, 1, 0), xFormulaSpecial(1, 1, 2, 7, 0), xFormulaSpecial(1, 2, 3, 0, 0), xRow(1), xDBCell()), nil...)}}}, cfbOptions{}),
		buildXls(xlsSpec{sheets: []xlsSheetSpec{
			{name: "One", records: numberRows(30)},
			{name: "Hidden", state: 1, records: [][]byte{xLabel(0, 0, "h", 0)}},
			{name: "Chart", dt: 1},
			{name: "Two", records: [][]byte{xLabel(0, 0, "two", 0), xNumber(5, 3, 9, 0)}},
		}, sst: sstRecords(strs, sstOptions{})}, cfbOptions{}),
		buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: [][]byte{xLabel(0, 0, "small", 0), xNumber(1, 0, 2, 0), xNumber(2, 0, 3, 0)}}}}, cfbOptions{hasMinimum: true}),
		buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: numberRows(300)}}, sst: sstRecords(strs, sstOptions{})}, cfbOptions{version: 4}),
		buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: numberRows(60)}}, sst: sstRecords(strs, sstOptions{})}, cfbOptions{interleaveSectors: true}),
		buildXls(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: numberRows(60)}}}, cfbOptions{reverseSectors: true, truncateLastSect: true}),
	}
}

func fuzzFixtureSeeds(t testing.TB) [][]byte {
	files, err := filepath.Glob(filepath.Join("testdata", "read", "xls", "files", "*"))
	if err != nil {
		t.Fatal(err)
	}
	var seeds [][]byte
	for _, file := range files {
		info, err := os.Stat(file)
		if err != nil || info.Size() > fuzzSeedFileLimit {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		seeds = append(seeds, data)
	}
	return seeds
}

func expectOnlyReadError(t *testing.T, err error, label string) {
	t.Helper()
	var failure *ReadError
	if !errors.As(err, &failure) {
		t.Fatalf("%s: expected a ReadError, got %T %v", label, err, err)
	}
}

func abortOnHang() {
	stack := make([]byte, 1<<20)
	stack = stack[:runtime.Stack(stack, true)]
	os.Stderr.Write(stack)
	os.Exit(2)
}

func exerciseXls(t *testing.T, data []byte) {
	t.Helper()
	watchdog := time.AfterFunc(fuzzHangLimit, abortOnHang)
	defer watchdog.Stop()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	started := time.Now()
	workbook, err := OpenWorkbookReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		expectOnlyReadError(t, err, "open")
	} else {
		for index := range workbook.Sheets() {
			for _, rowErr := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(index), Location: time.UTC}) {
				if rowErr != nil {
					expectOnlyReadError(t, rowErr, "read")
					break
				}
			}
		}
	}
	readTime := time.Since(started)
	var afterRead runtime.MemStats
	runtime.ReadMemStats(&afterRead)
	if workbook != nil {
		if _, err := workbook.ToXlsx(io.Discard, XlsToXlsxOptions{}); err != nil {
			expectOnlyReadError(t, err, "convert")
		}
		if err := workbook.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
	}
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if elapsed := time.Since(started); elapsed > fuzzTimeLimit {
		t.Fatalf("took %v: read %v with %d bytes allocated, convert %v with %d bytes allocated, %d garbage collections, %d bytes of input", elapsed, readTime,
			afterRead.TotalAlloc-before.TotalAlloc, elapsed-readTime, after.TotalAlloc-afterRead.TotalAlloc, after.NumGC-before.NumGC, len(data))
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > fuzzAllocationLimit {
		t.Fatalf("allocated %d bytes", allocated)
	}
}

func FuzzXLS(f *testing.F) {
	for _, seed := range fuzzBuilderSeeds() {
		f.Add(seed)
	}
	for _, seed := range fuzzFixtureSeeds(f) {
		f.Add(seed)
	}
	f.Add([]byte("<html><table><tr><td>1</td></tr></table></html>"))
	f.Add([]byte(strings.Repeat("PK", 10)))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > fuzzInputLimit {
			t.Skip()
		}
		exerciseXls(t, data)
	})
}
