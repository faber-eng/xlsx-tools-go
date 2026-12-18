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

var fuzzEncodingLabels = []string{
	"", "shift_jis", "euc-jp", "gbk", "gb18030", "big5", "euc-kr", "windows-1251", "iso-8859-2", "utf-16le", "utf-16be", "koi8-r", "windows-1252", "utf-8",
}

func encodedFuzzSeeds() (seeds [][]byte, choices []uint8) {
	cells := map[string][]byte{
		"shift_jis": []byte("\x93\xfa\x96\x7b\x8c\xea\xb1\x5c"), "euc-jp": []byte("\xc6\xfc\xcb\xdc\x8e\xb1\x8f\xb0\xa1"),
		"gbk": []byte("\xd6\xd0\xce\xc4\x80"), "gb18030": []byte("\xd6\xd0\x81\x30\x81\x30\x90\x30\x81\x30"),
		"big5": []byte("\xa4\xa4\xa4\xe5\x87\x40"), "euc-kr": []byte("\xc7\xd1\xb1\xdb\x81\x41"),
		"windows-1251": []byte("\xcf\xf0\xe8\xe2\xe5\xf2"), "iso-8859-2": []byte("\xa3\xf3\x64\xbc"), "koi8-r": []byte("\xf0\xd2\xc9\xd7"),
		"windows-1252": []byte("caf\xe9\x80"),
	}
	xmlHead := `<?xml version="1.0"?>`
	for index, label := range fuzzEncodingLabels {
		cell, found := cells[label]
		if !found {
			continue
		}
		html := append(append([]byte("<meta charset="+label+"><table><tr><td>"), cell...), "</td><td>12</td></tr></table>"...)
		tsv := append(append(append([]byte("a\tb\n"), cell...), '\t', '1', '\n'), cell...)
		sml := append([]byte(`<?xml version="1.0" encoding="`+label+`"?>`+spreadsheetMLHead[len(xmlHead):]+`<Worksheet ss:Name="a"><Table><Row><Cell><Data ss:Type="String">`), cell...)
		sml = append(sml, `</Data></Cell></Row></Table></Worksheet>`+spreadsheetMLTail...)
		for _, seed := range [][]byte{html, tsv, sml} {
			seeds = append(seeds, seed)
			choices = append(choices, uint8(index))
		}
	}
	return seeds, choices
}

func exerciseText(t *testing.T, data []byte, choice uint8) {
	t.Helper()
	watchdog := time.AfterFunc(fuzzHangLimit, abortOnHang)
	defer watchdog.Stop()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	started := time.Now()
	open := []OpenOption{WithMaxCells(textFuzzCellLimit)}
	if label := fuzzEncodingLabels[int(choice)%len(fuzzEncodingLabels)]; label != "" {
		open = append(open, WithEncoding(label))
	}
	workbook, err := OpenWorkbookReader(bytes.NewReader(data), int64(len(data)), open...)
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
		f.Add(seed, uint8(0))
	}
	f.Add([]byte("<table><tr><td>1</td><td rowspan=3 colspan=999999>2</td></tr></table>"), uint8(0))
	f.Add([]byte("a\tb\n1\t2\n"), uint8(0))
	for _, seed := range htmlFuzzSeeds {
		f.Add([]byte(seed), uint8(0))
	}
	f.Add(append([]byte{0xff, 0xfe}, []byte("<\x00t\x00a\x00b\x00l\x00e\x00>\x00")...), uint8(0))
	encoded, choices := encodedFuzzSeeds()
	for index, seed := range encoded {
		f.Add(seed, choices[index])
	}
	f.Fuzz(func(t *testing.T, data []byte, choice uint8) {
		if len(data) > fuzzInputLimit {
			t.Skip()
		}
		exerciseText(t, data, choice)
	})
}

var textMutationInserts = []string{
	"<table>", "</table>", "<td colspan=999999 rowspan=999999>", "<tr>", "<!--", "<script>", "<style>", "<![CDATA[", "&#xD800;", "&#0;", "&amp", "&ge;", "&notit;", "&NotNestedGreaterGreater;", "&copy2", "&#169", "&#x41", "&#X41;", "&#128", "&#" + strings.Repeat("0", 31), "&Amp;", "<", "&",
	`<Row ss:Index="1048576">`, `<Cell ss:Index="16384">`, `<Worksheet ss:Name="x">`, `<!DOCTYPE x [<!ENTITY a "b">]>`, "\x00",
	"\xff\xfe", "\xfe\xff", `<meta charset=windows-1252>`, `<meta charset=utf-16>`, `<meta charset=shift_jis>`, `<meta charset=gb18030>`, `<meta charset=euc-jp>`, "\x81\x30\x81", "\x8f\xb0", "\x93", "\xa4\xa4", `<?xml version="1.0" encoding="big5"?>`, "\t", "\"", "&#xD83D;&#xDE00;", "\xc0\x80", "\xe2\x82",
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
	encoded, choices := encodedFuzzSeeds()
	choiceOf := make(map[int]uint8, len(encoded))
	for index := range encoded {
		choiceOf[len(seeds)] = choices[index]
		seeds = append(seeds, encoded[index])
	}
	random := rand.New(rand.NewSource(20261214))
	count := 3000
	if testing.Short() {
		count = 200
	}
	for index := 0; index < count; index++ {
		pick := random.Intn(len(seeds))
		seed := seeds[pick]
		if len(seed) > 80000 {
			continue
		}
		exerciseText(t, mutateText(random, seed), choiceOf[pick])
	}
}
