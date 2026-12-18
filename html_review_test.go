package xlsx

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"io"
	"math/rand"
	"runtime"
	"strings"
	"testing"
)

func scanTableTag(text string, size int) (string, bool, int) {
	var scanner tableTagScanner
	name, found := "", false
	longestCarry := 0
	for offset := 0; offset < len(text) && !found; offset += size {
		end := min(offset+size, len(text))
		name, found = scanner.feed([]byte(text[offset:end]), false)
		longestCarry = max(longestCarry, len(scanner.carry))
	}
	if !found {
		name, found = scanner.feed(nil, true)
	}
	return name, found, longestCarry
}

func TestTableTagScannerCarryIsBounded(t *testing.T) {
	text := "<" + strings.Repeat("a", 3<<20) + " <table><tr><td>x</td></tr></table>"
	for _, size := range []int{1, 7, 100, htmlBlockSize} {
		if size < 100 && len(text) > 1<<20 {
			continue
		}
		name, found, carry := scanTableTag(text, size)
		if !found || name != "table" {
			t.Fatalf("size %d: got %q %v", size, name, found)
		}
		if carry > 16 {
			t.Fatalf("size %d: the scanner carries %d bytes", size, carry)
		}
	}
	short := "<" + strings.Repeat("a", 3000) + " <table>"
	for _, size := range []int{1, 3, 50} {
		name, found, carry := scanTableTag(short, size)
		if !found || name != "table" || carry > 16 {
			t.Fatalf("size %d: got %q %v carry %d", size, name, found, carry)
		}
	}
}

func TestTableTagScannerSplitNames(t *testing.T) {
	for _, text := range []string{"<table>", "<TABLE >", "<td>", "<thead\n>", "xx<tfoot\t>", "<tbodyx><tr>", "<tabl", "<tablex <th>"} {
		whole, wholeFound, _ := scanTableTag(text, 1<<20)
		for size := 1; size <= len(text); size++ {
			name, found, _ := scanTableTag(text, size)
			if name != whole || found != wholeFound {
				t.Fatalf("%q size %d: got %q %v want %q %v", text, size, name, found, whole, wholeFound)
			}
		}
	}
}

func TestWriteChunkLongLetterRun(t *testing.T) {
	text := "<" + strings.Repeat("a", 24<<20) + "> <table><tr><td>x</td></tr></table>"
	rows, _, err := collectHTMLRows(text, newCSSCache())
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %d err %v", len(rows), err)
	}
}

func TestWriteHTMLManyCellsInOneRow(t *testing.T) {
	input := "<table><tr>" + strings.Repeat("<td>", 2_000_000)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	peak := uint64(0)
	rows := 0
	var failure error
	_, failure = parseHTMLText(input, newCSSCache(), func(row Row) error {
		rows++
		runtime.ReadMemStats(&after)
		peak = after.HeapInuse
		if len(row.Cells) > maxColumns+1 {
			t.Errorf("row has %d cells", len(row.Cells))
		}
		return NewWriterForTest().addRow(row)
	})
	if failure == nil || !strings.Contains(failure.Error(), "has more than 16384 columns") {
		t.Fatalf("got %v", failure)
	}
	if rows != 1 {
		t.Fatalf("emit calls %d", rows)
	}
	if peak > before.HeapInuse+64<<20 {
		t.Fatalf("heap grew from %d to %d", before.HeapInuse, peak)
	}
}

func NewWriterForTest() *Writer {
	writer, err := NewWriter(io.Discard, Options{})
	if err != nil {
		panic(err)
	}
	return writer
}

func TestWriteHTMLColumnLimitMessage(t *testing.T) {
	for _, api := range []string{"chunk", "reader", "convert"} {
		input := "<table><tr><td>a</td></tr><tr>" + strings.Repeat("<td>", maxColumns+1) + "</tr></table>"
		var err error
		switch api {
		case "convert":
			err = Convert(io.Discard, input, Options{})
		default:
			writer := NewWriterForTest()
			if api == "chunk" {
				err = writer.WriteChunk(input)
			} else {
				err = writer.WriteHTML(strings.NewReader(input))
			}
		}
		if err == nil || !strings.Contains(err.Error(), "row 2 has more than 16384 columns") {
			t.Fatalf("%s: %v", api, err)
		}
	}
	exact := "<table><tr>" + strings.Repeat("<td>", maxColumns) + "</tr></table>"
	if err := NewWriterForTest().WriteChunk(exact); err != nil {
		t.Fatal(err)
	}
}

func TestWriteHTMLLargeDataURIImage(t *testing.T) {
	picture := image.NewNRGBA(image.Rect(0, 0, 590, 590))
	random := rand.New(rand.NewSource(1))
	random.Read(picture.Pix)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(encoded.Bytes())
	if len(uri) < 1<<20+1<<19 {
		t.Fatalf("the data URI has %d bytes", len(uri))
	}
	input := `<table><tr><td><img src="` + uri + `"></td></tr></table>`
	for _, api := range []string{"chunk", "reader"} {
		var output bytes.Buffer
		writer, err := NewWriter(&output, Options{OnImageError: ImageErrorStop})
		if err != nil {
			t.Fatal(err)
		}
		if api == "chunk" {
			err = writer.WriteChunk(input)
		} else {
			err = writer.WriteHTML(strings.NewReader(input))
		}
		if err != nil {
			t.Fatalf("%s: %v", api, err)
		}
		if _, err := writer.Close(); err != nil {
			t.Fatalf("%s: %v", api, err)
		}
	}
	limited, err := NewWriter(io.Discard, Options{MaxImageBytes: 1000})
	if err != nil {
		t.Fatal(err)
	}
	var limit *WorkbookLimitError
	if err := limited.WriteHTML(strings.NewReader(input)); !errors.As(err, &limit) {
		t.Fatalf("got %v", err)
	}
}
