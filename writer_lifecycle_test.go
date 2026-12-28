package xlsx

import (
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type lifecycleWriter struct {
	write  func(random *rand.Rand) error
	empty  func() error
	finish func() error
	abort  func(cause error) error
	stream func() sheetSink
}

func (w lifecycleWriter) hasNoWork() bool {
	stream, async := w.stream().(*asyncWriter)
	return !async || len(stream.free) == asyncBufferCount-1
}

type lifecycleKind struct {
	name string
	open func(t *testing.T, output io.Writer, path string, logger func(string)) lifecycleWriter
}

func lifecycleText(random *rand.Rand, length int) string {
	text := make([]byte, length)
	for index := range text {
		text[index] = byte('0' + random.IntN(75))
	}
	return string(text)
}

func lifecycleKinds() []lifecycleKind {
	kinds := []lifecycleKind{}
	for _, async := range []bool{false, true} {
		suffix := map[bool]string{false: "", true: " async"}[async]
		kinds = append(kinds, lifecycleKind{"xlsx" + suffix, func(t *testing.T, output io.Writer, path string, logger func(string)) lifecycleWriter {
			options := Options{Async: async, Logger: logger, TempDir: t.TempDir(), WidthSampleRows: 1}
			var writer *Writer
			var err error
			if output == nil {
				writer, err = CreateFile(path, options)
			} else {
				writer, err = NewWriter(output, options)
			}
			mustWrite(t, err)
			return lifecycleWriter{
				write: func(random *rand.Rand) error {
					return writer.WriteValues([][]Value{{Text(lifecycleText(random, 20000))}})
				},
				empty:  func() error { return writer.WriteRows(nil) },
				finish: func() error { _, err := writer.Close(); return err },
				abort:  writer.Abort,
				stream: func() sheetSink { return writer.workbook.sheet.stream },
			}
		}})
		kinds = append(kinds, lifecycleKind{"template" + suffix, func(t *testing.T, output io.Writer, path string, logger func(string)) lifecycleWriter {
			template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
			t.Cleanup(func() { template.Close() })
			options := TemplateWriterOptions{Async: async, Logger: logger}
			var writer *TemplateWriter
			var err error
			if output == nil {
				writer, err = template.CreateFile(path, options)
			} else {
				writer, err = template.NewWriter(output, options)
			}
			mustWrite(t, err)
			return lifecycleWriter{
				write: func(random *rand.Rand) error {
					objects := keepOutputObjects()
					for _, object := range objects {
						for key, value := range object {
							if _, isText := value.(string); isText {
								object[key] = lifecycleText(random, 20000)
							}
						}
					}
					return writer.WriteObjects(objects)
				},
				empty:  func() error { return writer.WriteObjects(nil) },
				finish: func() error { _, err := writer.Close(); return err },
				abort:  writer.Abort,
				stream: func() sheetSink { return writer.out.entry.stream },
			}
		}})
	}
	return append(kinds, lifecycleKind{"csv", func(t *testing.T, output io.Writer, path string, _ func(string)) lifecycleWriter {
		var writer *CSVWriter
		var err error
		if output == nil {
			writer, err = CreateCSVFile(path, CSVWriterOptions{})
		} else {
			writer, err = NewCSVWriter(output, CSVWriterOptions{})
		}
		mustWrite(t, err)
		return lifecycleWriter{
			write:  func(random *rand.Rand) error { return writer.WriteRow([]Value{Text(lifecycleText(random, 20000))}) },
			empty:  func() error { return writer.WriteRows(nil) },
			finish: func() error { _, err := writer.Close(); return err },
			abort:  writer.Abort,
		}
	}})
}

func withinTime(t *testing.T, name string, operation func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		operation()
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatalf("%s waits for ever", name)
	}
}

func TestAnEmptyWriteAfterTheEndIsAnError(t *testing.T) {
	for _, kind := range lifecycleKinds() {
		for _, stop := range []string{"close", "abort"} {
			t.Run(kind.name+" "+stop, func(t *testing.T) {
				writer := kind.open(t, io.Discard, "", nil)
				mustWrite(t, writer.write(rand.New(rand.NewPCG(1, 1))))
				if stop == "close" {
					mustWrite(t, writer.finish())
				} else {
					mustWrite(t, writer.abort(nil))
				}
				if writer.empty() == nil {
					t.Fatal("an empty write gave no error")
				}
			})
		}
	}
	writer, err := NewWriter(io.Discard, Options{})
	mustWrite(t, err)
	mustWrite(t, writer.WriteRows(abortPlainRows(1)))
	_, err = writer.Close()
	mustWrite(t, err)
	for name, call := range map[string]func() error{
		"WriteValues": func() error { return writer.WriteValues(nil) },
		"WriteChunk":  func() error { return writer.WriteChunk("") },
		"WriteHTML":   func() error { return writer.WriteHTML(strings.NewReader("")) },
	} {
		if err := call(); !errors.Is(err, errWriterClosed) {
			t.Fatalf("%s gave %v", name, err)
		}
	}
}

type heldOutput struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	abort   func()
	writes  atomic.Int32
	closed  atomic.Int32
}

func newHeldOutput() *heldOutput {
	return &heldOutput{entered: make(chan struct{}), release: make(chan struct{}), abort: func() {}}
}

func (o *heldOutput) Write(chunk []byte) (int, error) {
	o.once.Do(func() {
		close(o.entered)
		<-o.release
		o.abort()
	})
	o.writes.Add(1)
	return len(chunk), nil
}

func (o *heldOutput) CloseWithError(error) error {
	o.closed.Add(1)
	return nil
}

func writeUntilHeld(t *testing.T, writer lifecycleWriter, output *heldOutput) {
	t.Helper()
	random := rand.New(rand.NewPCG(2, 2))
	for range 200 {
		mustWrite(t, writer.write(random))
		for held := false; !held && !writer.hasNoWork(); {
			select {
			case <-output.entered:
				held = true
			case <-time.After(time.Millisecond):
			}
		}
		select {
		case <-output.entered:
			return
		default:
		}
	}
	t.Fatal("the output got no bytes")
}

func asyncKinds() []lifecycleKind {
	kinds := []lifecycleKind{}
	for _, kind := range lifecycleKinds() {
		if strings.HasSuffix(kind.name, " async") {
			kinds = append(kinds, kind)
		}
	}
	return kinds
}

func TestAbortInTheWriteOfTheSecondGoroutineEnds(t *testing.T) {
	for _, kind := range asyncKinds() {
		t.Run(kind.name, func(t *testing.T) {
			stopped := make(chan string, 1)
			output := newHeldOutput()
			writer := kind.open(t, output, "", func(message string) {
				if strings.Contains(message, "stopped") {
					stopped <- message
				}
			})
			returned := make(chan struct{})
			output.abort = func() {
				writer.abort(errAbortTest)
				close(returned)
			}
			writeUntilHeld(t, writer, output)
			close(output.release)
			withinTime(t, "Abort", func() { <-returned })
			withinTime(t, "the cleanup", func() { <-stopped })
			if output.closed.Load() == 0 {
				t.Fatal("the output got no error")
			}
			if err := writer.write(rand.New(rand.NewPCG(3, 3))); !errors.Is(err, errAbortTest) {
				t.Fatalf("a write after the abort gave %v", err)
			}
			withinTime(t, "a second Abort", func() { writer.abort(nil) })
		})
	}
}

func TestAPanicOfTheLoggerInTheSecondGoroutineDoesNotStopTheProcess(t *testing.T) {
	for _, kind := range asyncKinds() {
		t.Run(kind.name, func(t *testing.T) {
			logged := make(chan struct{}, 2)
			output := newHeldOutput()
			writer := kind.open(t, output, "", func(message string) {
				if strings.Contains(message, "stopped") {
					logged <- struct{}{}
					panic("logger")
				}
			})
			output.abort = func() { writer.abort(errAbortTest) }
			writeUntilHeld(t, writer, output)
			close(output.release)
			withinTime(t, "the cleanup", func() { <-logged })
			if err := writer.empty(); !errors.Is(err, errAbortTest) {
				t.Fatalf("a write after the abort gave %v", err)
			}
		})
	}
}

func TestNoWriteOfTheOutputRunsAfterAbort(t *testing.T) {
	for _, kind := range asyncKinds() {
		t.Run(kind.name, func(t *testing.T) {
			output := newHeldOutput()
			writer := kind.open(t, output, "", nil)
			writeUntilHeld(t, writer, output)
			time.AfterFunc(20*time.Millisecond, func() { close(output.release) })
			withinTime(t, "Abort", func() { mustWrite(t, writer.abort(errAbortTest)) })
			writes := output.writes.Load()
			if writes == 0 {
				t.Fatal("Abort did not wait for the Write")
			}
			time.Sleep(20 * time.Millisecond)
			if output.writes.Load() != writes {
				t.Fatal("the output got bytes after Abort")
			}
		})
	}
}

func TestTwoAbortsAtTheSameTime(t *testing.T) {
	for _, kind := range lifecycleKinds() {
		t.Run(kind.name, func(t *testing.T) {
			for round := range 5 {
				folder := t.TempDir()
				path := filepath.Join(folder, "a.out")
				writer := kind.open(t, nil, path, nil)
				mustWrite(t, writer.write(rand.New(rand.NewPCG(uint64(round), 4))))
				var group sync.WaitGroup
				for range 2 {
					group.Go(func() { writer.abort(errAbortTest) })
				}
				withinTime(t, "Abort", group.Wait)
				if names := leftovers(t, folder); len(names) != 0 {
					t.Fatalf("the folder has %v", names)
				}
			}
		})
	}
}

func TestAPanicOfTheLoggerDoesNotStopTheCleanup(t *testing.T) {
	for _, kind := range lifecycleKinds() {
		if kind.name == "csv" {
			continue
		}
		t.Run(kind.name, func(t *testing.T) {
			folder := t.TempDir()
			writer := kind.open(t, nil, filepath.Join(folder, "a.out"), func(message string) {
				if strings.Contains(message, "stopped") {
					panic("logger")
				}
			})
			mustWrite(t, writer.write(rand.New(rand.NewPCG(5, 5))))
			func() {
				defer func() {
					if recover() == nil {
						t.Fatal("the panic did not go on")
					}
				}()
				writer.abort(errAbortTest)
			}()
			if names := leftovers(t, folder); len(names) != 0 {
				t.Fatalf("the folder has %v", names)
			}
		})
	}
}

type writeHook struct {
	hook   func()
	closed []error
}

func (o *writeHook) Write(chunk []byte) (int, error) {
	o.hook()
	return len(chunk), nil
}

func (o *writeHook) CloseWithError(cause error) error {
	o.closed = append(o.closed, cause)
	return nil
}

func TestAFailedRemovalOfPicturesTellsTheOutput(t *testing.T) {
	output := &writeHook{}
	writer, err := NewWriter(output, Options{TempDir: t.TempDir()})
	mustWrite(t, err)
	mustWrite(t, writer.WriteRows(abortPlainRows(3)))
	mustWrite(t, writer.AddImage(ImageBytes(buildPNG(8, 8)), "C3"))
	output.hook = func() { writer.workbook.images.spool.Close() }
	if _, err := writer.Close(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("Close gave %v", err)
	}
	if len(output.closed) != 1 || !errors.Is(output.closed[0], os.ErrClosed) {
		t.Fatalf("the output got %v", output.closed)
	}
}

type abortThenFail struct {
	abort func()
}

func (r abortThenFail) Read([]byte) (int, error) {
	r.abort()
	return 0, errors.New("from the reader")
}

func TestACallbackThatAbortsAndThenFailsEndsTheCall(t *testing.T) {
	const page = `<tr><td><img src="a.png"></td></tr>`
	calls := map[string]func(writer *Writer) error{
		"resolver": func(writer *Writer) error { return writer.WriteChunk(page) },
		"reader": func(writer *Writer) error {
			return writer.AddImage(ImageReader(abortThenFail{func() { writer.Abort(errAbortTest) }}), "A1")
		},
	}
	for name, call := range calls {
		for _, async := range []bool{false, true} {
			t.Run(fmt.Sprint(name, " async ", async), func(t *testing.T) {
				folder := t.TempDir()
				var writer *Writer
				var err error
				writer, err = CreateFile(filepath.Join(folder, "a.xlsx"), Options{Async: async, TempDir: folder, ResolveImage: func(string) (ImageSource, error) {
					writer.Abort(errAbortTest)
					return nil, errors.New("from the resolver")
				}})
				mustWrite(t, err)
				withinTime(t, name, func() { err = call(writer) })
				if !errors.Is(err, errAbortTest) {
					t.Fatalf("the call gave %v", err)
				}
				mustWrite(t, writer.Abort(nil))
				if names := leftovers(t, folder); len(names) != 0 {
					t.Fatalf("the folder has %v", names)
				}
			})
		}
	}
}

func TestAnAbortAfterAFailedCleanupKeepsTheErrorOfTheCall(t *testing.T) {
	folder := t.TempDir()
	writer, err := CreateFile(filepath.Join(folder, "a.xlsx"), Options{TempDir: folder, OnImageError: ImageErrorStop})
	mustWrite(t, err)
	mustWrite(t, writer.AddImage(ImageBytes(buildPNG(8, 8)), "A1"))
	writer.workbook.images.spool.Close()
	failed := writer.AddImage(ImageBytes([]byte("not a picture")), "B2")
	var imageError *ImageError
	if !errors.As(failed, &imageError) || !errors.Is(failed, os.ErrClosed) {
		t.Fatalf("the call gave %v", failed)
	}
	mustWrite(t, writer.Abort(failed))
	if names := leftovers(t, folder); len(names) != 0 {
		t.Fatalf("the folder has %v", names)
	}
}

func TestAnAbortAfterTheCommitOfATemplateDoesNotTouchTheOutput(t *testing.T) {
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	defer template.Close()
	output := &writeHook{hook: func() {}}
	writer, err := template.NewWriter(output, TemplateWriterOptions{})
	mustWrite(t, err)
	mustWrite(t, writer.WriteObjects(keepOutputObjects()))
	writer.busy.Store(true)
	mustWrite(t, writer.commit())
	mustWrite(t, writer.Abort(errAbortTest))
	if output.closed != nil {
		t.Fatalf("the output got %v", output.closed)
	}
	writer.releaseBusy()
}

func TestCallsInRandomOrder(t *testing.T) {
	const seed = 20261228
	for number, kind := range lifecycleKinds() {
		t.Run(kind.name, func(t *testing.T) {
			for round := range 40 {
				random := rand.New(rand.NewPCG(seed, uint64(number*1000+round)))
				checkRandomOrder(t, kind, random, fmt.Sprintf("round %d", round))
			}
		})
	}
}

func checkRandomOrder(t *testing.T, kind lifecycleKind, random *rand.Rand, round string) {
	t.Helper()
	folder := t.TempDir()
	path := filepath.Join(folder, "a.out")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	var output io.Writer
	var inside *abortInWrite
	if random.IntN(2) == 0 {
		inside = &abortInWrite{at: int32(random.IntN(4))}
		output = inside
	}
	writer := kind.open(t, output, path, nil)
	if inside != nil {
		inside.abort = func() { writer.abort(errAbortTest) }
	}
	names := []string{"write", "write", "write", "empty", "close", "abort", "abort elsewhere"}
	var group sync.WaitGroup
	steps := []string{}
	ended, complete := false, false
	for range 1 + random.IntN(8) {
		step := names[random.IntN(len(names))]
		steps = append(steps, step)
		var err error
		withinTime(t, fmt.Sprintf("%s: %v", round, steps), func() {
			switch step {
			case "write":
				err = writer.write(random)
			case "empty":
				err = writer.empty()
			case "close":
				err = writer.finish()
			case "abort":
				writer.abort(errAbortTest)
			case "abort elsewhere":
				group.Go(func() { writer.abort(errAbortTest) })
			}
		})
		if ended && step != "abort" && step != "abort elsewhere" && err == nil {
			t.Fatalf("%s: %v gave no error after the end", round, steps)
		}
		complete = complete || step == "close" && err == nil
		ended = ended || step == "close" || step == "abort"
	}
	withinTime(t, round+": the last Abort", func() {
		group.Wait()
		writer.abort(nil)
	})
	if inside != nil {
		return
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if complete == (string(content) == "old") {
		t.Fatalf("%s: %v: complete is %v, but the file does not agree", round, steps, complete)
	}
	if found := leftovers(t, folder); len(found) != 1 {
		t.Fatalf("%s: %v: the folder has %v", round, steps, found)
	}
}

type abortInWrite struct {
	at    int32
	count atomic.Int32
	abort func()
}

func (o *abortInWrite) Write(chunk []byte) (int, error) {
	if o.count.Add(1) == o.at {
		o.abort()
	}
	return len(chunk), nil
}
