package xlsx

import (
	"bytes"
	"compress/gzip"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const textFuzzCellLimit = 2000000

func textFuzzSeeds(t testing.TB) [][]byte {
	files, err := filepath.Glob(filepath.Join("testdata", "read", "text", "files", "*"))
	if err != nil {
		t.Fatal(err)
	}
	var seeds [][]byte
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(file, ".gz") {
			reader, err := gzip.NewReader(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if data, err = io.ReadAll(reader); err != nil {
				t.Fatal(err)
			}
		}
		if len(data) <= fuzzSeedFileLimit {
			seeds = append(seeds, data)
		}
	}
	return seeds
}

func exerciseText(t *testing.T, data []byte) {
	t.Helper()
	watchdog := time.AfterFunc(fuzzHangLimit, abortOnHang)
	defer watchdog.Stop()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	started := time.Now()
	workbook, err := OpenWorkbookReader(bytes.NewReader(data), int64(len(data)), WithMaxCells(textFuzzCellLimit))
	if err != nil {
		expectOnlyReadError(t, err, "open")
	} else {
		variants := []ReadOptions{
			{Location: time.UTC},
			{Location: time.UTC, NoTypes: true, BlankRows: true},
			{Location: time.UTC, SerialDates: true},
		}
		for index := range workbook.Sheets() {
			for _, variant := range variants {
				variant.Sheet = SheetByIndex(index)
				for _, rowErr := range workbook.Rows(variant) {
					if rowErr != nil {
						expectOnlyReadError(t, rowErr, "read")
						break
					}
				}
			}
			for _, objectErr := range workbook.Objects(ReadOptions{Sheet: SheetByIndex(index), Location: time.UTC}) {
				if objectErr != nil {
					expectOnlyReadError(t, objectErr, "objects")
					break
				}
			}
		}
	}
	readTime := time.Since(started)
	var afterRead runtime.MemStats
	runtime.ReadMemStats(&afterRead)
	if workbook != nil {
		workbook.ToXlsx(io.Discard, XlsToXlsxOptions{})
		if err := workbook.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
	}
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if elapsed := time.Since(started); elapsed > fuzzTimeLimit {
		t.Fatalf("took %v: read %v with %d bytes allocated, %d bytes of input", elapsed, readTime, afterRead.TotalAlloc-before.TotalAlloc, len(data))
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > fuzzAllocationLimit {
		t.Fatalf("allocated %d bytes", allocated)
	}
}

func FuzzTextWorkbook(f *testing.F) {
	for _, seed := range textFuzzSeeds(f) {
		f.Add(seed)
	}
	f.Add([]byte("<table><tr><td>1</td><td rowspan=3 colspan=999999>2</td></tr></table>"))
	f.Add([]byte("a\tb\n1\t2\n"))
	f.Add(append([]byte{0xff, 0xfe}, []byte("<\x00t\x00a\x00b\x00l\x00e\x00>\x00")...))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > fuzzInputLimit {
			t.Skip()
		}
		exerciseText(t, data)
	})
}

var textMutationInserts = []string{
	"<table>", "</table>", "<td colspan=999999 rowspan=999999>", "<tr>", "<!--", "<script>", "<style>", "<![CDATA[", "&#xD800;", "&#0;", "&amp",
	`<Row ss:Index="1048576">`, `<Cell ss:Index="16384">`, `<Worksheet ss:Name="x">`, `<!DOCTYPE x [<!ENTITY a "b">]>`, "\x00",
	"\xff\xfe", "\xfe\xff", `<meta charset=windows-1252>`, `<meta charset=utf-16>`, `<meta charset=shift_jis>`, "\t", "\"", "&#xD83D;&#xDE00;", "\xc0\x80", "\xe2\x82",
}

func mutateText(random *rand.Rand, seed []byte) []byte {
	data := append([]byte(nil), seed...)
	for step := random.Intn(4) + 1; step > 0; step-- {
		switch random.Intn(5) {
		case 0:
			if len(data) > 0 {
				data[random.Intn(len(data))] ^= byte(1 << random.Intn(8))
			}
		case 1:
			insert := textMutationInserts[random.Intn(len(textMutationInserts))]
			position := random.Intn(len(data) + 1)
			data = append(data[:position], append([]byte(insert), data[position:]...)...)
		case 2:
			if len(data) > 2 {
				start := random.Intn(len(data))
				end := start + random.Intn(min(len(data)-start, 2000))
				position := random.Intn(len(data) + 1)
				copyOf := append([]byte(nil), data[start:end]...)
				data = append(data[:position], append(copyOf, data[position:]...)...)
			}
		case 3:
			data = data[:random.Intn(len(data)+1)]
		default:
			if len(data) > 0 {
				data[random.Intn(len(data))] = byte(random.Intn(256))
			}
		}
	}
	return data
}

func TestTextWorkbookMutants(t *testing.T) {
	seeds := textFuzzSeeds(t)
	random := rand.New(rand.NewSource(20261214))
	count := 3000
	if testing.Short() {
		count = 200
	}
	for index := 0; index < count; index++ {
		seed := seeds[random.Intn(len(seeds))]
		if len(seed) > 80000 {
			continue
		}
		exerciseText(t, mutateText(random, seed))
	}
}
