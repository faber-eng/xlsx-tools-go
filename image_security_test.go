package xlsx

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

type abortingReader struct {
	head   []byte
	tail   []byte
	onTail func()
	sent   int
}

func (r *abortingReader) Read(target []byte) (int, error) {
	switch r.sent {
	case 0:
		r.sent = 1
		return copy(target, r.head), nil
	case 1:
		r.sent = 2
		if r.onTail != nil {
			r.onTail()
		}
		return copy(target, r.tail), nil
	}
	return 0, io.EOF
}

func TestAbortDuringImageReadWritesNothingToAReusedFileAndRemovesTheSpool(t *testing.T) {
	folder := t.TempDir()
	victim := writeFile(t, folder, "victim.txt", []byte("VICTIM FILE CONTENT\n"))
	spool := filepath.Join(folder, "spool")
	if err := os.Mkdir(spool, 0o700); err != nil {
		t.Fatal(err)
	}
	writer, err := CreateFile(filepath.Join(folder, "out.xlsx"), Options{TempDir: spool})
	if err != nil {
		t.Fatal(err)
	}
	png := buildPNG(4, 4)
	var reused *os.File
	reader := &abortingReader{head: png[:40], tail: bytes.Repeat([]byte{0x58}, 8)}
	reader.onTail = func() {
		if err := writer.Abort(nil); err != nil {
			t.Error(err)
		}
		file, err := os.OpenFile(victim, os.O_RDWR, 0)
		if err != nil {
			t.Error(err)
			return
		}
		reused = file
	}
	failure := writer.WriteRows([]Row{plainImageRow(ImageReader(reader))})
	if failure == nil {
		t.Fatal("the write must fail after the abort")
	}
	if reused != nil {
		reused.Close()
	}
	content, err := os.ReadFile(victim)
	if err != nil || string(content) != "VICTIM FILE CONTENT\n" {
		t.Fatalf("the victim file changed: %q %v", content, err)
	}
	if names := leftovers(t, spool); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
	if names := leftovers(t, folder); len(names) != 2 {
		t.Fatalf("the output file must be removed, got %v", names)
	}
}

type gatedReader struct {
	head    []byte
	tail    []byte
	started chan struct{}
	release chan struct{}
	stage   int
}

func (r *gatedReader) Read(target []byte) (int, error) {
	switch r.stage {
	case 0:
		r.stage = 1
		return copy(target, r.head), nil
	case 1:
		r.stage = 2
		close(r.started)
		<-r.release
		return copy(target, r.tail), nil
	}
	return 0, io.EOF
}

func TestAbortFromAnotherGoroutineDuringAReadStopsTheWrite(t *testing.T) {
	folder := t.TempDir()
	spool := filepath.Join(folder, "spool")
	if err := os.Mkdir(spool, 0o700); err != nil {
		t.Fatal(err)
	}
	writer, err := NewWriter(io.Discard, Options{TempDir: spool})
	if err != nil {
		t.Fatal(err)
	}
	png := buildPNG(4, 4)
	reader := &gatedReader{head: png[:40], tail: png[40:], started: make(chan struct{}), release: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		done <- writer.WriteRows([]Row{plainImageRow(ImageReader(reader)), plainImageRow(ImageBytes(buildPNG(9, 9)))})
	}()
	<-reader.started
	if err := writer.Abort(nil); err != nil {
		t.Fatal(err)
	}
	close(reader.release)
	if err := <-done; err == nil {
		t.Fatal("the write must fail after the abort")
	}
	if names := leftovers(t, spool); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
}

func TestImageAfterAbortFailsAndMakesNoFile(t *testing.T) {
	folder := t.TempDir()
	writer, _ := NewWriter(io.Discard, Options{TempDir: folder})
	if err := writer.Abort(nil); err != nil {
		t.Fatal(err)
	}
	if err := writer.AddImage(ImageBytes(buildPNG(2, 2)), "A1"); err == nil {
		t.Fatal("AddImage must fail after the abort")
	}
	if err := writer.WriteRows([]Row{plainImageRow(ImageBytes(buildPNG(2, 2)))}); err == nil {
		t.Fatal("WriteRows must fail after the abort")
	}
	if names := leftovers(t, folder); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
}

type failAfterWriter struct {
	limit   int
	written int
	failed  atomic.Bool
}

func (w *failAfterWriter) Write(chunk []byte) (int, error) {
	if w.written+len(chunk) > w.limit {
		w.failed.Store(true)
		return 0, errors.New("disk full")
	}
	w.written += len(chunk)
	return len(chunk), nil
}

func openDescriptorCount() int {
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return -1
	}
	return len(entries)
}

func TestOutputErrorDuringCloseClosesTheAnchorFileAndRemovesTheFolder(t *testing.T) {
	for _, limit := range []int{0, 1000, 5000, 15000} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			folder := t.TempDir()
			before := openDescriptorCount()
			output := &failAfterWriter{limit: limit}
			writer, err := NewWriter(output, Options{TempDir: folder, WidthSampleRows: 1})
			if err != nil {
				t.Fatal(err)
			}
			png := buildPNG(4, 4)
			rows := make([]Row, 4000)
			for index := range rows {
				rows[index] = imageRow(ImageBytes(png), [2]int{}, "", fmt.Sprintf("r%d", index))
			}
			failure := writer.WriteRows(rows)
			if failure == nil {
				_, failure = writer.Close()
			}
			if failure == nil || !strings.Contains(failure.Error(), "disk full") {
				t.Fatalf("want a disk error, got %v", failure)
			}
			if names := leftovers(t, folder); len(names) != 0 {
				t.Fatalf("left over %v", names)
			}
			if after := openDescriptorCount(); before >= 0 && after > before {
				t.Fatalf("descriptors %d before, %d after", before, after)
			}
		})
	}
}

func TestResolveImageRunsOnceForEachSrc(t *testing.T) {
	for _, good := range []bool{false, true} {
		calls := 0
		png := buildPNG(3, 3)
		options := Options{TempDir: t.TempDir(), ResolveImage: func(string) (ImageSource, error) {
			calls++
			if good {
				return ImageBytes(png), nil
			}
			return ImageBytes([]byte("not an image")), nil
		}}
		writer, _ := NewWriter(io.Discard, options)
		var html strings.Builder
		for range 100 {
			html.WriteString(`<tr><td><img src="a.png"></td></tr>`)
		}
		if err := writer.WriteChunk(html.String()); err != nil {
			t.Fatal(err)
		}
		result, err := writer.Close()
		if err != nil {
			t.Fatal(err)
		}
		if calls != 1 {
			t.Fatalf("good %v: %d calls", good, calls)
		}
		if good && result.Images != 100 || !good && result.SkippedImages != 100 {
			t.Fatalf("good %v: result %+v", good, result)
		}
	}
}

func TestSkippedImagesCountTowardMaxImages(t *testing.T) {
	writer, _ := NewWriter(io.Discard, Options{TempDir: t.TempDir(), MaxImages: 3, ResolveImage: func(string) (ImageSource, error) { return nil, nil }})
	var html strings.Builder
	for range 10 {
		html.WriteString(`<tr><td><img src="a.png"></td></tr>`)
	}
	if imageErrorOf(t, writer.WriteChunk(html.String())).Code != CodeTooManyImages {
		t.Fatal("code")
	}
}

func TestBytesSourceIsHashedOnce(t *testing.T) {
	source := ImageBytes(buildPNG(5, 5))
	writer, _ := NewWriter(io.Discard, Options{TempDir: t.TempDir()})
	mustWriteRows(t, writer, plainImageRow(source))
	owned := source.(*bytesSource)
	if owned.owner == nil || owned.owner.count() != 1 {
		t.Fatal("the source is not cached")
	}
	mustWriteRows(t, writer, plainImageRow(source), plainImageRow(source))
	if owned.owner.count() != 1 || owned.owner.attempts != 3 {
		t.Fatalf("count %d attempts %d", owned.owner.count(), owned.owner.attempts)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeTextRows(t *testing.T, writer *Writer, rows int) error {
	t.Helper()
	for start := 0; start < rows; start += 200 {
		batch := make([]Row, 200)
		for index := range batch {
			batch[index] = Row{Cells: []Cell{{Value: Text(fmt.Sprintf("row %d %s", start+index, strings.Repeat("x", 40)))}}}
		}
		if err := writer.WriteRows(batch); err != nil {
			return err
		}
	}
	_, err := writer.Close()
	return err
}

func TestOutputNeverPassesTheZipLimit(t *testing.T) {
	var full bytes.Buffer
	writer, _ := NewWriter(&full, Options{})
	if err := writeTextRows(t, writer, 4000); err != nil {
		t.Fatal(err)
	}
	var same bytes.Buffer
	exact, _ := NewWriter(&same, Options{maxZipBytes: int64(full.Len())})
	if err := writeTextRows(t, exact, 4000); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(same.Bytes(), full.Bytes()) {
		t.Fatal("a limit of the exact size must not change the output")
	}
	var smaller bytes.Buffer
	limited, _ := NewWriter(&smaller, Options{maxZipBytes: int64(full.Len() - 1)})
	failure := writeTextRows(t, limited, 4000)
	var limitErr *WorkbookLimitError
	if !errors.As(failure, &limitErr) || limitErr.Code != "LIMIT" || !strings.Contains(limitErr.Message, "Zip64") {
		t.Fatalf("want a LIMIT error, got %v", failure)
	}
	if smaller.Len() >= full.Len() {
		t.Fatalf("wrote %d bytes of %d", smaller.Len(), full.Len())
	}
}

func TestOneZipEntryIsNotBiggerThanTheEntryLimit(t *testing.T) {
	writer, _ := NewWriter(io.Discard, Options{maxZipBytes: 1000000, maxEntryBytes: 2000})
	failure := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text(strings.Repeat("x", 30000))}}}})
	if failure == nil {
		_, failure = writer.Close()
	}
	var limitErr *WorkbookLimitError
	if !errors.As(failure, &limitErr) {
		t.Fatalf("want a limit error, got %v", failure)
	}
}

func TestWriterRefusesSheet4097(t *testing.T) {
	writer, _ := NewWriter(io.Discard, Options{})
	var failure error
	for sheet := 0; sheet < 4097 && failure == nil; sheet++ {
		if sheet > 0 {
			failure = writer.AddSheet(fmt.Sprintf("S%d", sheet))
			if failure != nil {
				break
			}
		}
		failure = writer.WriteRows([]Row{{Cells: []Cell{{Value: Int(int64(sheet))}}}})
	}
	var limitErr *WorkbookLimitError
	if !errors.As(failure, &limitErr) || !strings.Contains(limitErr.Message, "4096 sheets") {
		t.Fatalf("want a limit error, got %v", failure)
	}
}

func TestAnchorNeverPassesColumnXFD(t *testing.T) {
	widths := make([]float64, 16384)
	for index := range widths {
		widths[index] = 8.43
	}
	widths[16383] = 0.01
	built := buildImages(t, Options{TempDir: t.TempDir(), ColumnWidths: widths}, func(writer *Writer) {
		cells := make([]Cell, 16384)
		cells[16383] = Cell{Value: Text("x"), Image: Image(ImageBytes(buildPNG(20, 20)))}
		mustWriteRows(t, writer, Row{Cells: cells})
		if err := writer.AddImage(ImageBytes(buildPNG(20, 20)), "XFD1048576", WithImageOffset(65535, 65535)); err != nil {
			t.Fatal(err)
		}
	})
	drawing := string(built.parts["xl/drawings/drawing1.xml"])
	for _, tag := range []string{"col", "row", "colOff", "rowOff"} {
		limit := map[string]int{"col": 16383, "row": 1048575, "colOff": 1790 * 9525, "rowOff": 546 * 9525}[tag]
		for _, value := range tagValues(drawing, "xdr:"+tag) {
			if value > limit {
				t.Fatalf("%s %d is past %d", tag, value, limit)
			}
		}
	}
}

func tagValues(text, tag string) []int {
	var values []int
	open, closing := "<"+tag+">", "</"+tag+">"
	for {
		start := strings.Index(text, open)
		if start < 0 {
			return values
		}
		text = text[start+len(open):]
		end := strings.Index(text, closing)
		var value int
		fmt.Sscan(text[:end], &value)
		values = append(values, value)
		text = text[end:]
	}
}

func TestAddImageOffsetStaysInsideTheCell(t *testing.T) {
	built := buildImages(t, Options{TempDir: t.TempDir(), ColumnWidths: []float64{10}}, func(writer *Writer) {
		if err := writer.AddImage(ImageBytes(buildPNG(20, 20)), "A1", WithImageOffset(5000, 5000)); err != nil {
			t.Fatal(err)
		}
	})
	drawing := string(built.parts["xl/drawings/drawing1.xml"])
	if tagValues(drawing, "xdr:colOff")[0] >= 76*9525 || tagValues(drawing, "xdr:rowOff")[0] >= 546*9525 {
		t.Fatal("the offset is outside the cell")
	}
}

func TestAltTextCutsAt255UTF16UnitsWithoutSplittingAPair(t *testing.T) {
	if units := utf16Length(capAltText(strings.Repeat("a", 255))); units != 255 {
		t.Fatalf("units %d", units)
	}
	if units := utf16Length(capAltText(strings.Repeat("a", 300))); units != 255 {
		t.Fatalf("units %d", units)
	}
	cut := capAltText(strings.Repeat("a", 254) + "\U0001F600" + "b")
	if utf16Length(cut) != 254 || strings.ContainsRune(cut, '\U0001F600') {
		t.Fatalf("cut %d", utf16Length(cut))
	}
	if utf16Length(capAltText(strings.Repeat("a", 253)+"\U0001F600")) != 255 {
		t.Fatal("the pair fits")
	}
}

func TestHTMLAltTextIsCutInTheDrawing(t *testing.T) {
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		html := fmt.Sprintf(`<tr><td><img src="%s" alt="%s%s"></td></tr>`, dataURIOf(buildPNG(2, 2), "image/png"), strings.Repeat("a", 254), "\U0001F600tail")
		if err := writer.WriteChunk(html); err != nil {
			t.Fatal(err)
		}
	})
	drawing := string(built.parts["xl/drawings/drawing1.xml"])
	start := strings.Index(drawing, `descr="`) + len(`descr="`)
	description := drawing[start : start+strings.Index(drawing[start:], `"`)]
	if len(description) != 254 {
		t.Fatalf("description has %d bytes", len(description))
	}
}

func TestDecodeLenientBase64MatchesNode(t *testing.T) {
	cases := map[string]string{
		"QQ==": "41", "QUI=": "4142", "QUJD": "414243", "QUJDRA": "41424344", "QUJDRA==": "41424344", "Q": "", "QQ==QQ==": "41", "Q Q\n==": "41",
		"QU-_": "414fbf", "Q=Q": "", "!!QQ": "41", "QUJDéRA==": "41424344", "QUJDRA=": "41424344", "  QUJD  ": "414243", "====": "", "QQ=": "41",
		"QUJDREVGRw": "41424344454647", "A": "", "AA": "00", "AAA": "0000", "AAAA": "000000", "YQ": "61",
	}
	for input, want := range cases {
		if got := hex.EncodeToString(decodeLenientBase64(input)); got != want {
			t.Fatalf("%q: got %s, want %s", input, got, want)
		}
	}
}

func TestSpoolIsAPrivateFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not enforced")
	}
	folder := t.TempDir()
	writer, _ := NewWriter(io.Discard, Options{TempDir: folder})
	mustWriteRows(t, writer, plainImageRow(ImageBytes(buildPNG(4, 4))))
	entries, _ := os.ReadDir(folder)
	info, err := os.Stat(filepath.Join(folder, entries[0].Name()))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("the folder mode is %v %v", info.Mode(), err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}
