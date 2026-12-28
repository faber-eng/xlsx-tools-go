package xlsx

import (
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var errAbortTest = errors.New("stop from the test")

const abortOldContent = "the old file"

type abortFolders struct {
	output string
	temp   string
	path   string
}

func newAbortFolders(t testing.TB) abortFolders {
	t.Helper()
	folders := abortFolders{output: t.TempDir(), temp: t.TempDir()}
	folders.path = writeFile(t, folders.output, "out.bin", []byte(abortOldContent))
	return folders
}

func (f abortFolders) expectNoLeftovers(t testing.TB) {
	t.Helper()
	if names := leftovers(t, f.output); len(names) != 1 {
		t.Fatalf("output folder has %v", names)
	}
	if names := leftovers(t, f.temp); len(names) != 0 {
		t.Fatalf("temporary folder has %v", names)
	}
}

func (f abortFolders) expectOldFile(t testing.TB) {
	t.Helper()
	content, err := os.ReadFile(f.path)
	if err != nil || string(content) != abortOldContent {
		t.Fatalf("the old file changed: %v", err)
	}
	f.expectNoLeftovers(t)
}

func expectStopped(t testing.TB, name string, err, cause error) {
	t.Helper()
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeClosed || !errors.Is(err, cause) {
		t.Fatalf("%s: got %v", name, err)
	}
}

func expectClosedBy(t testing.TB, name string, err, cause error) {
	t.Helper()
	if cause != nil {
		expectStopped(t, name, err, cause)
		return
	}
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeClosed || err.Error() != "xlsx: The writer is closed" {
		t.Fatalf("%s: got %v", name, err)
	}
}

func expectGoroutines(t testing.TB, before int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before {
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines, %d before", runtime.NumGoroutine(), before)
		}
		time.Sleep(time.Millisecond)
	}
}

func abortNoise(length int, seed uint64) string {
	source := rand.New(rand.NewPCG(seed, 1))
	text := make([]byte, length)
	for index := range text {
		text[index] = byte('a' + source.IntN(26))
	}
	return string(text)
}

func abortPlainRows(count int) []Row {
	rows := make([]Row, count)
	for index := range rows {
		rows[index] = Row{Cells: []Cell{{Value: Text(abortNoise(200, uint64(index)))}}}
	}
	return rows
}

func abortRichRows(count int) []Row {
	rows := make([]Row, count)
	picture := Image(ImageBytes(buildPNG(8, 8)))
	for index := range rows {
		rows[index] = Row{Cells: []Cell{
			{Value: Text(abortNoise(200, uint64(index)))},
			{Value: Comment("note").On(Int(int64(index)))},
			{Image: picture},
		}}
	}
	return rows
}

type abortCase struct {
	name    string
	options Options
	rows    func(int) []Row
}

func abortCases() []abortCase {
	return []abortCase{
		{"sync", Options{}, abortPlainRows},
		{"async", Options{Async: true}, abortPlainRows},
		{"pictures and comments", Options{}, abortRichRows},
		{"async pictures and comments", Options{Async: true}, abortRichRows},
		{"password", Options{Password: "secret"}, abortPlainRows},
		{"async password pictures", Options{Password: "secret", Async: true}, abortRichRows},
	}
}

func abortBlockedCall(t *testing.T, reader *io.PipeReader, call func() error, abort func(error) error) {
	t.Helper()
	result := make(chan error, 1)
	go func() { result <- call() }()
	if _, err := io.ReadFull(reader, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	if err := abort(errAbortTest); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	select {
	case err := <-result:
		expectStopped(t, "blocked call", err, errAbortTest)
	case <-time.After(10 * time.Second):
		t.Fatal("the blocked call did not end")
	}
	if _, err := io.ReadAll(reader); !errors.Is(err, errAbortTest) {
		t.Fatalf("the reader got %v", err)
	}
}

func TestWriterAbortFromAnotherGoroutineEndsABlockedCall(t *testing.T) {
	for _, item := range abortCases() {
		for _, during := range []string{"WriteRows", "Close"} {
			if during == "WriteRows" && item.options.Password != "" {
				continue
			}
			t.Run(item.name+" "+during, func(t *testing.T) {
				before := runtime.NumGoroutine()
				temp := t.TempDir()
				options := item.options
				options.TempDir = temp
				reader, output := io.Pipe()
				writer, err := NewWriter(output, options)
				if err != nil {
					t.Fatal(err)
				}
				call := func() error { return writer.WriteRows(item.rows(3000)) }
				if during == "Close" {
					mustWrite(t, writer.WriteRows(item.rows(20)))
					call = func() error {
						_, err := writer.Close()
						return err
					}
				}
				abortBlockedCall(t, reader, call, writer.Abort)
				if names := leftovers(t, temp); len(names) != 0 {
					t.Fatalf("temporary folder has %v", names)
				}
				if err := writer.WriteRows(item.rows(1)); err == nil {
					t.Fatal("WriteRows after the stop must fail")
				}
				expectGoroutines(t, before)
			})
		}
	}
}

func TestCSVWriterAbortFromAnotherGoroutineEndsABlockedCall(t *testing.T) {
	rows := make([][]Value, 2000)
	for index := range rows {
		rows[index] = []Value{Text(abortNoise(200, uint64(index)))}
	}
	for _, during := range []string{"WriteRow", "WriteRows", "Close"} {
		t.Run(during, func(t *testing.T) {
			reader, output := io.Pipe()
			writer, err := NewCSVWriter(output, CSVWriterOptions{})
			if err != nil {
				t.Fatal(err)
			}
			call := func() error { return writer.WriteRows(rows) }
			switch during {
			case "WriteRow":
				call = func() error {
					for _, row := range rows {
						if err := writer.WriteRow(row); err != nil {
							return err
						}
					}
					return nil
				}
			case "Close":
				mustWrite(t, writer.WriteRows(rows[:3]))
				call = func() error {
					_, err := writer.Close()
					return err
				}
			}
			abortBlockedCall(t, reader, call, writer.Abort)
			expectStopped(t, "the next call", writer.WriteRow(rows[0]), errAbortTest)
		})
	}
}

type abortingOutput struct {
	abort func()
}

func (o *abortingOutput) Write(chunk []byte) (int, error) {
	o.abort()
	return len(chunk), nil
}

func TestWriterAbortFromACallbackStopsTheCall(t *testing.T) {
	png := buildPNG(4, 4)
	type callback struct {
		name    string
		options func(abort func()) Options
		call    func(writer *Writer, abort func()) error
	}
	logger := func(prefix string) func(func()) Options {
		return func(abort func()) Options {
			return Options{Logger: func(message string) {
				if strings.HasPrefix(message, prefix) {
					abort()
				}
			}}
		}
	}
	plain := func(func()) Options { return Options{} }
	rowsOf := func(abort func(), count, stopAt int) func(func(Row) bool) {
		return func(yield func(Row) bool) {
			for index := range count {
				if index == stopAt {
					abort()
				}
				if !yield(Row{Cells: []Cell{{Value: Int(int64(index))}}}) {
					return
				}
			}
		}
	}
	callbacks := []callback{
		{"iterator", plain, func(writer *Writer, abort func()) error {
			return writer.WriteSeq(rowsOf(abort, 100, 50))
		}},
		{"iterator after the last row", plain, func(writer *Writer, abort func()) error {
			return writer.WriteSeq(func(yield func(Row) bool) {
				yield(Row{})
				abort()
			})
		}},
		{"object iterator", plain, func(writer *Writer, abort func()) error {
			return writer.WriteObjectSeq(func(yield func(map[string]any) bool) {
				yield(map[string]any{"a": 1})
				abort()
				yield(map[string]any{"a": 2})
			})
		}},
		{"logger of AddSheet", logger("Sheet started"), func(writer *Writer, abort func()) error {
			return writer.AddSheet("Two")
		}},
		{"logger of the progress", logger("Rows written"), func(writer *Writer, abort func()) error {
			return writer.WriteSeq(rowsOf(abort, progressRowInterval, -1))
		}},
		{"image resolver", func(abort func()) Options {
			return Options{ResolveImage: func(string) (ImageSource, error) {
				abort()
				return ImageBytes(png), nil
			}}
		}, func(writer *Writer, abort func()) error {
			return writer.WriteChunk(`<tr><td><img src="a.png"></td></tr><tr><td>next</td></tr>`)
		}},
		{"image reader", plain, func(writer *Writer, abort func()) error {
			return writer.AddImage(ImageReader(&abortingReader{head: png[:40], tail: png[40:], onTail: abort}), "A1")
		}},
	}
	for _, item := range callbacks {
		for _, async := range []bool{false, true} {
			for _, password := range []string{"", "secret"} {
				t.Run(item.name+" "+strconv.FormatBool(async)+" "+password, func(t *testing.T) {
					before := runtime.NumGoroutine()
					folders := newAbortFolders(t)
					var writer *Writer
					calls := 0
					abort := func() {
						calls++
						if err := writer.Abort(errAbortTest); err != nil {
							t.Errorf("Abort: %v", err)
						}
					}
					options := item.options(abort)
					options.TempDir, options.Async, options.Password = folders.temp, async, password
					writer, err := CreateFile(folders.path, options)
					if err != nil {
						t.Fatal(err)
					}
					expectStopped(t, "call", item.call(writer, abort), errAbortTest)
					if calls == 0 {
						t.Fatal("the callback did not run")
					}
					folders.expectOldFile(t)
					if _, err := writer.Close(); err == nil {
						t.Fatal("Close must fail")
					}
					expectGoroutines(t, before)
				})
			}
		}
	}
}

func TestWriterAbortFromTheWriteOfTheOutput(t *testing.T) {
	for _, item := range abortCases() {
		t.Run(item.name, func(t *testing.T) {
			options := item.options
			options.TempDir = t.TempDir()
			output := &abortingOutput{}
			writer, err := NewWriter(output, options)
			if err != nil {
				t.Fatal(err)
			}
			output.abort = func() { writer.Abort(errAbortTest) }
			mustWrite(t, writer.WriteRows(item.rows(3)))
			_, err = writer.Close()
			expectStopped(t, "Close", err, errAbortTest)
			if names := leftovers(t, options.TempDir); len(names) != 0 {
				t.Fatalf("temporary folder has %v", names)
			}
		})
	}
}

func TestWriterAbortAfterTheCommitChangesNothing(t *testing.T) {
	folders := newAbortFolders(t)
	var writer *Writer
	writer, err := CreateFile(folders.path, Options{Logger: func(message string) {
		if strings.HasPrefix(message, "Export complete") {
			writer.Abort(errAbortTest)
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, writer.WriteRows(abortPlainRows(3)))
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	committed, _ := os.ReadFile(folders.path)
	if err := writer.Abort(errAbortTest); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(folders.path)
	if string(after) != string(committed) || string(after) == abortOldContent {
		t.Fatal("the committed file changed")
	}
	if _, err := writer.Close(); err == nil || err.Error() != "xlsx: the writer is closed" {
		t.Fatalf("got %v", err)
	}
	folders.expectNoLeftovers(t)

	reader, output := io.Pipe()
	read := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, reader)
		read <- err
	}()
	stream, err := NewWriter(output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	if err := stream.Abort(errAbortTest); err != nil {
		t.Fatal(err)
	}
	output.Close()
	if err := <-read; err != nil {
		t.Fatalf("the reader got %v", err)
	}
}

func TestPlainAbortKeepsItsResults(t *testing.T) {
	for _, cause := range []error{nil, errAbortTest} {
		reader, output := io.Pipe()
		var messages []string
		writer, err := NewWriter(output, Options{Logger: func(message string) { messages = append(messages, message) }})
		if err != nil {
			t.Fatal(err)
		}
		mustWrite(t, writer.WriteRows(abortPlainRows(1)))
		if err := writer.Abort(cause); err != nil {
			t.Fatal(err)
		}
		want := cause
		if cause == nil {
			want = ErrExportStopped
		}
		if _, err := io.ReadAll(reader); !errors.Is(err, want) {
			t.Fatalf("the reader got %v", err)
		}
		calls := map[string]error{
			"WriteRows":   writer.WriteRows(abortPlainRows(1)),
			"WriteValues": writer.WriteValues([][]Value{{Int(1)}}),
			"AddSheet":    writer.AddSheet("Two"),
		}
		for name, err := range calls {
			expectClosedBy(t, name, err, cause)
		}
		if writer.RowCount() != 0 || writer.RemainingRows() != MaxRows {
			t.Fatalf("rows %d, remaining %d", writer.RowCount(), writer.RemainingRows())
		}
		if (cause != nil) != (len(messages) > 0 && messages[0] == "Export stopped: "+errAbortTest.Error()) {
			t.Fatalf("messages %v", messages)
		}
	}
}

func TestAPanicInACallbackAbortsTheWriter(t *testing.T) {
	folders := newAbortFolders(t)
	writer, err := CreateFile(folders.path, Options{TempDir: folders.temp, Async: true, Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if recover() != "boom" {
				t.Error("the panic did not go on")
			}
		}()
		writer.WriteSeq(func(yield func(Row) bool) {
			yield(Row{Cells: []Cell{{Value: Int(1)}}})
			panic("boom")
		})
	}()
	folders.expectOldFile(t)
	if _, err := writer.Close(); err == nil || err.Error() != "xlsx: the writer is closed" {
		t.Fatalf("got %v", err)
	}
}

func TestAbortWithALazyFileFromAnotherGoroutine(t *testing.T) {
	folders := newAbortFolders(t)
	writer, err := NewWriter(NewLazyFile(folders.path), Options{TempDir: folders.temp})
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	aborted := make(chan struct{})
	go func() {
		defer close(aborted)
		<-started
		writer.Abort(errAbortTest)
	}()
	expectStopped(t, "WriteSeq", writer.WriteSeq(func(yield func(Row) bool) {
		close(started)
		for _, row := range abortPlainRows(5000) {
			if !yield(row) {
				return
			}
		}
		<-aborted
	}), errAbortTest)
	folders.expectOldFile(t)
}

type abortMoments struct {
	source             *rand.Rand
	longest            time.Duration
	end                time.Time
	completed, stopped int
}

func newAbortRandom(seed uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, 9))
}

func newAbortMoments(source *rand.Rand) *abortMoments {
	return &abortMoments{source: source, longest: time.Millisecond, end: time.Now().Add(4 * time.Second)}
}

func abortGoroutines() int {
	return runtime.NumGoroutine()
}

func (m *abortMoments) running() bool {
	if m.stopped == 0 || m.completed == 0 {
		return time.Now().Before(m.end.Add(time.Minute))
	}
	return time.Now().Before(m.end)
}

func (m *abortMoments) run(t *testing.T, folders abortFolders, call func() error, abort func(error) error) {
	t.Helper()
	delay := time.Duration(m.source.Int64N(int64(m.longest)))
	done := make(chan error, 1)
	go func() {
		for start := time.Now(); time.Since(start) < delay; {
			runtime.Gosched()
		}
		done <- abort(errAbortTest)
	}()
	start := time.Now()
	err := call()
	if abortErr := <-done; abortErr != nil {
		t.Fatalf("Abort: %v", abortErr)
	}
	if err == nil {
		m.completed++
		m.longest = max(time.Millisecond, 2*time.Since(start))
		content, _ := os.ReadFile(folders.path)
		if string(content) == abortOldContent {
			t.Fatal("a successful Close left the old file")
		}
		folders.expectNoLeftovers(t)
	} else {
		m.stopped++
		m.longest += m.longest / 8
		if !errors.Is(err, errAbortTest) && !strings.Contains(err.Error(), "closed") {
			t.Fatalf("got %v", err)
		}
		folders.expectOldFile(t)
	}
	os.RemoveAll(filepath.Dir(folders.path))
}

func (m *abortMoments) expectBothResults(t *testing.T) {
	t.Helper()
	t.Logf("%d completed, %d stopped", m.completed, m.stopped)
	if m.stopped == 0 || m.completed == 0 {
		t.Fatal("the moments did not cover both results")
	}
}

func TestAbortAtRandomMoments(t *testing.T) {
	before := abortGoroutines()
	cases := abortCases()
	rowSets := make([][]Row, len(cases))
	for index := range cases {
		rowSets[index] = cases[index].rows(40)
	}
	moments := newAbortMoments(newAbortRandom(7))
	for round := 0; moments.running(); round++ {
		index := round % (len(cases) + 1)
		folders := newAbortFolders(t)
		var call func() error
		var abort func(error) error
		if index < len(cases) {
			options := cases[index].options
			options.TempDir = folders.temp
			writer, err := CreateFile(folders.path, options)
			if err != nil {
				t.Fatal(err)
			}
			abort = writer.Abort
			call = func() error {
				for _, row := range rowSets[index] {
					if err := writer.WriteRows([]Row{row}); err != nil {
						return err
					}
				}
				_, err := writer.Close()
				return err
			}
		} else {
			writer, err := CreateCSVFile(folders.path, CSVWriterOptions{})
			if err != nil {
				t.Fatal(err)
			}
			abort = writer.Abort
			call = func() error {
				for _, row := range rowSets[0] {
					if err := writer.WriteRow([]Value{row.Cells[0].Value}); err != nil {
						return err
					}
				}
				_, err := writer.Close()
				return err
			}
		}
		moments.run(t, folders, call, abort)
	}
	moments.expectBothResults(t)
	expectGoroutines(t, before)
}

func TestTheNextCallAfterAnAbortHasTheCause(t *testing.T) {
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	defer template.Close()
	values := [][]Value{{Int(1)}}
	objects := keepOutputObjects()
	for _, cause := range []error{nil, errAbortTest} {
		writer, err := NewWriter(io.Discard, Options{})
		mustWrite(t, err)
		sheet, err := NewCSVWriter(io.Discard, CSVWriterOptions{})
		mustWrite(t, err)
		fill, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
		mustWrite(t, err)
		calls := []struct {
			name string
			run  func() error
		}{
			{"WriteHeader", func() error { return writer.WriteHeader("<tr><th>a</th></tr>") }},
			{"WriteHeaderRows", func() error { return writer.WriteHeaderRows(abortPlainRows(1)) }},
			{"WriteChunk", func() error { return writer.WriteChunk("<tr><td>a</td></tr>") }},
			{"WriteHTML", func() error { return writer.WriteHTML(strings.NewReader("<tr><td>a</td></tr>")) }},
			{"WriteRows", func() error { return writer.WriteRows(abortPlainRows(1)) }},
			{"WriteRows, no row", func() error { return writer.WriteRows(nil) }},
			{"WriteValues", func() error { return writer.WriteValues(values) }},
			{"WriteSeq", func() error { return writer.WriteSeq(slices.Values(abortPlainRows(1))) }},
			{"WriteObjects", func() error { return writer.WriteObjects(objects) }},
			{"WriteObjectSeq", func() error { return writer.WriteObjectSeq(slices.Values(objects)) }},
			{"AddSheet", func() error { return writer.AddSheet("Two") }},
			{"AddImage", func() error { return writer.AddImage(ImageFile("none.png"), "A1") }},
			{"AddChart", func() error { return writer.AddChart("A1", Chart{}) }},
			{"Close", func() error { _, err := writer.Close(); return err }},
			{"CSV WriteRow", func() error { return sheet.WriteRow(values[0]) }},
			{"CSV WriteRows", func() error { return sheet.WriteRows(values) }},
			{"CSV Close", func() error { _, err := sheet.Close(); return err }},
			{"template WriteObjects", func() error { return fill.WriteObjects(objects) }},
			{"template WriteValues", func() error { return fill.WriteValues(values) }},
			{"template Close", func() error { _, err := fill.Close(); return err }},
		}
		for _, abort := range []func(error) error{writer.Abort, sheet.Abort, fill.Abort} {
			mustWrite(t, abort(cause))
		}
		for _, call := range calls {
			expectClosedBy(t, call.name, call.run(), cause)
		}
	}
}
