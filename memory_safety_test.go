package xlsx

import (
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func writeHTMLRows(t *testing.T, html string) error {
	t.Helper()
	writer, err := NewWriter(io.Discard, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteChunk(html); err != nil {
		return err
	}
	_, err = writer.Close()
	return err
}

func TestHugeColspanStopsAtTheLastColumn(t *testing.T) {
	if err := writeHTMLRows(t, `<tr><td colspan="1000000000">wide</td></tr><tr><td>next</td></tr>`); err != nil {
		t.Fatal(err)
	}
}

func TestColspanKeepsTheLastColumnInTheSheet(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteChunk(`<tr><td colspan="20000">wide</td></tr>`); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	sheet := sheetXML(t, output.Bytes(), 1)
	if !strings.Contains(sheet, `r="XFD1"`) || strings.Contains(sheet, `r="XFE1"`) {
		t.Error("the row must end at column XFD")
	}
	if !strings.Contains(sheet, `<mergeCell ref="A1:XFD1"/>`) {
		t.Error("the merge must end at column XFD")
	}
}

func TestCellPastTheLastColumnFails(t *testing.T) {
	err := writeHTMLRows(t, `<tr><td colspan="16384">a</td><td>b</td></tr>`)
	want := "xlsx: row 1 has more than 16384 columns. Excel cannot show more columns"
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}

func TestTooManyCellStylesFail(t *testing.T) {
	var html strings.Builder
	for index := 0; index < maxCellStyles-1; index++ {
		color := strconv.FormatInt(int64(index)+0x1000000, 16)[1:]
		html.WriteString(`<tr><td style="color:#` + color + `">x</td></tr>`)
	}
	writer, err := NewWriter(io.Discard, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteChunk(html.String()); err != nil {
		t.Fatal(err)
	}
	err = writer.WriteChunk(`<tr><td style="color:#ffffff">x</td></tr>`)
	var limit *WorkbookLimitError
	if !errors.As(err, &limit) || limit.Code != "LIMIT" || !strings.HasPrefix(err.Error(), "xlsx: the workbook has more than 65490 different cell styles") {
		t.Fatalf("got %v", err)
	}
}

func TestLongNumberFormatFails(t *testing.T) {
	format := strings.Repeat("0", maxNumberFormatLength+1)
	err := writeHTMLRows(t, `<tr><td data-format="`+format+`">1</td></tr>`)
	if err == nil || !strings.Contains(err.Error(), "longer than 255 characters") {
		t.Fatalf("got %v", err)
	}
	if err := writeHTMLRows(t, `<tr><td data-format="`+format[:maxNumberFormatLength]+`">1</td></tr>`); err != nil {
		t.Fatal(err)
	}
}

func TestHTMLCellTextStopsAtTheExcelLimit(t *testing.T) {
	var cells []Cell
	rows, _, err := collectHTMLRows(`<tr><td>   `+strings.Repeat("a&amp;", 40000)+`</td></tr>`, newCSSCache())
	if err != nil {
		t.Fatal(err)
	}
	cells = rows[0].Cells
	if got := len(cells[0].Value.text); got > maxCellTextLength {
		t.Fatalf("text has %d characters", got)
	}
	if !strings.HasPrefix(cells[0].Value.text, "a&a&") {
		t.Error("leading space must go before the limit")
	}
}

type blockedOutput struct {
	entered chan struct{}
	release chan error
	once    sync.Once
}

func (b *blockedOutput) Write(data []byte) (int, error) {
	b.once.Do(func() { close(b.entered) })
	return 0, <-b.release
}

func (b *blockedOutput) CloseWithError(cause error) error {
	b.release <- cause
	return nil
}

func TestAbortDoesNotWaitForABlockedOutput(t *testing.T) {
	output := &blockedOutput{entered: make(chan struct{}), release: make(chan error, 1)}
	writer, err := NewWriter(output, Options{WidthSampleRows: 1, Async: true})
	if err != nil {
		t.Fatal(err)
	}
	random := rand.New(rand.NewPCG(1, 2))
	for attempt := 0; attempt < 200; attempt++ {
		text := make([]byte, 30000)
		for index := range text {
			text[index] = byte(0x30 + random.IntN(0x4a))
		}
		if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text(string(text))}}}}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-output.entered:
			attempt = 200
		case <-time.After(20 * time.Millisecond):
		}
	}
	stopped := make(chan error, 1)
	go func() { stopped <- writer.Abort(errors.New("stop")) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Abort waits for the blocked output")
	}
}
