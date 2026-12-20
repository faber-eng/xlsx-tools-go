package xlsx

import (
	"bytes"
	"errors"
	"io"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func tplWithin(t testing.TB, limit time.Duration, name string, run func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		run()
	}()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("%s did not return in %s", name, limit)
	}
}

func tplCountedSeq(count int, each func(index int)) iter.Seq[map[string]any] {
	return func(yield func(map[string]any) bool) {
		for index := 0; index < count; index++ {
			if each != nil {
				each(index)
			}
			if !yield(map[string]any{"date": index, "item": "x", "qty": index}) {
				return
			}
		}
	}
}

func TestTemplateTableAreaKeyWinnerIsTheSameInEveryRun(t *testing.T) {
	source := tplEdited(t, tplFullTemplate(tplFullOptions{}).build(t), map[string][][2]string{
		"xl/tables/table1.xml": {{`<tableColumn id="3" name="qty"/>`, `<tableColumn id="3" name="Date"/>`}},
	})
	object := map[string]any{"date": 1, "Date": 2, "item": "a", "qty": 9}
	var first string
	for run := 0; run < 200; run++ {
		filled, err := tplTryFill(t, source, []map[string]any{object}, map[string]any{"customer": "x"}, TemplateOptions{Area: TableArea("Sales")})
		if err != nil {
			t.Fatal(err)
		}
		sheet := filled.files["xl/worksheets/sheet1.xml"]
		if run == 0 {
			first = sheet
			continue
		}
		if sheet != first {
			t.Fatalf("run %d differs", run)
		}
	}
}

type tplSignalWriter struct {
	*io.PipeWriter
	once    sync.Once
	reached chan struct{}
}

func (w *tplSignalWriter) Write(data []byte) (int, error) {
	w.once.Do(func() { close(w.reached) })
	return w.PipeWriter.Write(data)
}

func tplPipeWriter(t testing.TB, async bool) (*Template, *TemplateWriter, chan error) {
	t.Helper()
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	reader, pipe := io.Pipe()
	t.Cleanup(func() { reader.Close() })
	signal := &tplSignalWriter{PipeWriter: pipe, reached: make(chan struct{})}
	writer, err := template.NewWriter(signal, TemplateWriterOptions{Async: async})
	if err != nil {
		t.Fatal(err)
	}
	failed := make(chan error, 1)
	go func() { failed <- writer.WriteObjects(tplItems(100000)) }()
	select {
	case <-signal.reached:
	case <-time.After(10 * time.Second):
		t.Fatal("the writer did not reach the output")
	}
	return template, writer, failed
}

func tplExpectWriteFailure(t testing.TB, failed chan error) {
	t.Helper()
	select {
	case err := <-failed:
		if err == nil {
			t.Fatal("the write works")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the write did not return")
	}
}

func TestTemplateAbortReturnsWhileTheOutputBlocks(t *testing.T) {
	for _, async := range []bool{false, true} {
		_, writer, failed := tplPipeWriter(t, async)
		tplWithin(t, 2*time.Second, "Abort", func() { writer.Abort(errors.New("stop")) })
		tplExpectWriteFailure(t, failed)
	}
}

func TestTemplateCloseReturnsWhileTheOutputBlocks(t *testing.T) {
	for _, async := range []bool{false, true} {
		template, _, failed := tplPipeWriter(t, async)
		tplWithin(t, 2*time.Second, "Template.Close", func() { template.Close() })
		tplExpectWriteFailure(t, failed)
	}
}

func TestTemplateAWriteWhileAnotherWriteRunsIsBusy(t *testing.T) {
	const rowsBeforeTheBlock = 5
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	reached := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan error, 1)
	rows := tplCountedSeq(rowsBeforeTheBlock+3, func(index int) {
		if index == rowsBeforeTheBlock {
			close(reached)
			<-release
		}
	})
	go func() { finished <- writer.WriteObjectSeq(rows) }()
	<-reached
	if err := writer.WriteObjects(tplItems(1)); !errors.Is(err, errWriterBusy) {
		t.Errorf("a second write: %v", err)
	}
	if _, err := writer.Close(); !errors.Is(err, errWriterBusy) {
		t.Errorf("Close during a write: %v", err)
	}
	close(release)
	if err := <-finished; err != nil {
		t.Fatalf("the first write: %v", err)
	}
	reference, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := reference.WriteObjectSeq(tplCountedSeq(rowsBeforeTheBlock+3, nil)); err != nil {
		t.Fatal(err)
	}
	if count, want := writer.RowCount(), reference.RowCount(); count != want {
		t.Errorf("%d rows, want %d", count, want)
	}
	reference.Abort(nil)
	if _, err := writer.Close(); err != nil {
		t.Fatalf("Close after the write: %v", err)
	}
}

func TestTemplateCountsAndCallbacksInsideTheIterator(t *testing.T) {
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	before := writer.RowCount()
	var counts, remaining []int
	var busy []error
	tplWithin(t, 5*time.Second, "iterator", func() {
		err = writer.WriteObjectSeq(tplCountedSeq(3, func(index int) {
			counts = append(counts, writer.RowCount())
			remaining = append(remaining, writer.RemainingRows())
			if index == 1 {
				busy = append(busy, writer.WriteObjects(tplItems(1)), writer.WriteRows(nil), writer.WriteValues(nil), writer.WriteChunk(""))
				_, closeErr := writer.Close()
				busy = append(busy, closeErr)
			}
		}))
	})
	if err != nil {
		t.Fatal(err)
	}
	if counts[0] != before || counts[1] != before+1 || counts[2] != before+2 || remaining[0]-remaining[2] != 2 {
		t.Fatalf("%v %v", counts, remaining)
	}
	for _, failure := range busy {
		if !errors.Is(failure, errWriterBusy) {
			t.Fatalf("%v", failure)
		}
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTemplateAbortInsideTheIteratorStopsTheWrite(t *testing.T) {
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var yielded int
	tplWithin(t, 5*time.Second, "iterator abort", func() {
		err = writer.WriteObjectSeq(tplCountedSeq(1000, func(index int) {
			yielded++
			if index == 2 {
				writer.Abort(errors.New("stop"))
			}
		}))
	})
	tplExpectReadError(t, err, CodeClosed)
	if yielded > 4 {
		t.Fatalf("%d", yielded)
	}
	tplExpectReadError(t, writer.WriteObjects(tplItems(1)), CodeClosed)
}

func TestTemplateTheLoggerRunsWithNoLockHeld(t *testing.T) {
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	var writer *TemplateWriter
	var messages []string
	var inside []error
	logger := func(message string) {
		messages = append(messages, message)
		writer.RowCount()
		writer.RemainingRows()
		inside = append(inside, writer.WriteObjects(tplItems(1)))
		if strings.HasPrefix(message, "Rows written") {
			writer.Abort(errors.New("stop"))
		}
	}
	var err error
	writer, err = template.NewWriter(io.Discard, TemplateWriterOptions{Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	tplWithin(t, 20*time.Second, "logger", func() {
		err = writer.WriteObjectSeq(tplCountedSeq(150000, nil))
	})
	tplExpectReadError(t, err, CodeClosed)
	if len(messages) == 0 || !strings.HasPrefix(messages[0], "Rows written") {
		t.Fatalf("%v", messages)
	}
	if !errors.Is(inside[0], errWriterBusy) {
		t.Fatalf("%v", inside[0])
	}
}

func TestTemplateTheLoggerOfCloseCanCallTheWriter(t *testing.T) {
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	var writer *TemplateWriter
	var inside []error
	logger := func(string) {
		writer.RowCount()
		writer.RemainingRows()
		inside = append(inside, writer.Abort(errors.New("late")), writer.WriteObjects(tplItems(1)))
	}
	var err error
	writer, err = template.NewWriter(io.Discard, TemplateWriterOptions{Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteObjects(tplItems(2)); err != nil {
		t.Fatal(err)
	}
	tplWithin(t, 5*time.Second, "close", func() { _, err = writer.Close() })
	if err != nil {
		t.Fatal(err)
	}
	if len(inside) == 0 {
		t.Fatal("no log")
	}
}

func tplOldReport(t testing.TB) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "report.xlsx")
	if err := os.WriteFile(path, []byte("old report"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func tplExpectOldReport(t testing.TB, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "old report" {
		t.Fatalf("%q %v", data, err)
	}
}

func tplExpectNoFile(t testing.TB, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%v", err)
	}
}

func TestTemplateCreateFileKeepsAnOldFileUntilTheFirstWrite(t *testing.T) {
	source := tplSimpleTemplate(t)
	path := tplOldReport(t)
	template := tplMustOpen(t, source, TemplateOptions{})
	writer, err := template.CreateFile(path, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	tplExpectOldReport(t, path)
	if err := writer.Abort(errors.New("stop")); err != nil {
		t.Fatal(err)
	}
	tplExpectOldReport(t, path)

	writer, err = template.CreateFile(path, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	template.Close()
	tplExpectOldReport(t, path)
	tplExpectReadError(t, writer.WriteObjects(tplItems(1)), CodeClosed)
	tplExpectOldReport(t, path)

	multiple := tplMustOpen(t, tplTwoNamedAreas(t), TemplateOptions{})
	writer, err = multiple.CreateFile(path, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	tplExpectTemplateError(t, writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("x")}}}}), TemplateBadArea)
	tplExpectOldReport(t, path)
}

func TestTemplateCreateFileRemovesTheFileOfAnErrorAfterTheFirstWrite(t *testing.T) {
	path := tplOldReport(t)
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	writer, err := template.CreateFile(path, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteObjects(tplItems(2)); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{}, {}, {}, {}, {}, {}, {}, {}}}}); err == nil {
		t.Fatal("a wide row works")
	}
	tplExpectNoFile(t, path)
}

func TestTemplateCreateFileRemovesTheFileOfAnAbortAfterTheFirstWrite(t *testing.T) {
	path := tplOldReport(t)
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	writer, err := template.CreateFile(path, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteObjects(tplItems(2)); err != nil {
		t.Fatal(err)
	}
	writer.Abort(nil)
	tplExpectNoFile(t, path)
}

func TestTemplateAnAbortDuringTheEndOfAWriteIsNeverLost(t *testing.T) {
	path := tplOldReport(t)
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	writer, err := template.CreateFile(path, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteObjects(tplItems(2)); err != nil {
		t.Fatal(err)
	}
	writer.busy.Store(true)
	if err := writer.Abort(nil); err != nil {
		t.Fatal(err)
	}
	if writer.done.Load() {
		t.Fatal("the abort ran while the writer was busy")
	}
	writer.releaseBusy()
	if !writer.done.Load() || writer.busy.Load() {
		t.Fatalf("done %v busy %v", writer.done.Load(), writer.busy.Load())
	}
	tplExpectNoFile(t, path)
	if err := writer.WriteObjects(tplItems(1)); err == nil {
		t.Fatal("a write after the lost abort worked")
	}
}

func TestTemplateAnAbortAtTheSameTimeAsAWriteAlwaysClosesTheWriter(t *testing.T) {
	for round := 0; round < 300; round++ {
		path := tplOldReport(t)
		template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
		writer, err := template.CreateFile(path, TemplateWriterOptions{})
		if err != nil {
			t.Fatal(err)
		}
		finished := make(chan struct{})
		go func() {
			writer.WriteObjects(tplItems(3))
			close(finished)
		}()
		writer.Abort(nil)
		<-finished
		if !writer.done.Load() {
			t.Fatalf("round %d: the writer is still open", round)
		}
		template.Close()
	}
}

func TestTemplateAPanicInTheIteratorAbortsTheWriterAndPanicsAgain(t *testing.T) {
	path := tplOldReport(t)
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	writer, err := template.CreateFile(path, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		writer.WriteObjectSeq(tplCountedSeq(10, func(index int) {
			if index == 3 {
				panic("boom")
			}
		}))
	}()
	if recovered != "boom" {
		t.Fatalf("%v", recovered)
	}
	tplExpectNoFile(t, path)
	tplExpectReadError(t, writer.WriteObjects(tplItems(1)), CodeClosed)
	template.writersMu.Lock()
	open := len(template.writers)
	template.writersMu.Unlock()
	if open != 0 {
		t.Fatalf("%d writers", open)
	}
}

func tplMergeSheet(t testing.TB) *Template {
	rows := `<row r="2">` + tplInline("A2", "{{a.v}}") + `</row><row r="3">` + tplFormulaCell("A3", "SUM(A2:A2)") + `</row>` +
		`<row r="5">` + tplInline("A5", "{{b.v}}") + `</row><row r="6">` + tplFormulaCell("A6", "SUM(A5:A5)") + `</row>`
	tail := `<mergeCells count="2"><mergeCell ref="A2:B2"/><mergeCell ref="A5:B5"/></mergeCells>`
	return tplMustOpen(t, tplWorkbookOf(t, []tplSheetSpec{{name: "Data", rows: rows, tail: tail}}, tplWorkbookOptions{}), TemplateOptions{})
}

func tplMergePlan(t testing.TB, template *Template, mergeCount int) {
	t.Helper()
	choices, err := deriveAreas(template.base, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := template.planFor(choices)
	if err != nil {
		t.Fatal(err)
	}
	plan.areaSheets[0].mergeCount = mergeCount
}

func TestTemplateMergeLimitCountsTheMergesOfAnUnfilledAreaLikeNpm(t *testing.T) {
	template := tplMergeSheet(t)
	tplMergePlan(t, template, maxMergesPerSheet-3)
	writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	area, err := writer.Area("a")
	if err != nil {
		t.Fatal(err)
	}
	rows := make([]map[string]any, 5)
	for index := range rows {
		rows[index] = map[string]any{"v": index}
	}
	err = area.WriteObjects(rows)
	var limit *WorkbookLimitError
	if !errors.As(err, &limit) || !strings.Contains(err.Error(), "would have 1048577 merged cells") {
		t.Fatalf("%v", err)
	}
}

func TestTemplateMergeLimitStopsASequenceAtTheLimitRow(t *testing.T) {
	template := tplMergeSheet(t)
	tplMergePlan(t, template, maxMergesPerSheet-10)
	writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	area, err := writer.Area("a")
	if err != nil {
		t.Fatal(err)
	}
	yielded := 0
	err = area.WriteObjectSeq(func(yield func(map[string]any) bool) {
		for index := 0; index < 5000; index++ {
			yielded++
			if !yield(map[string]any{"v": index}) {
				return
			}
		}
	})
	var limit *WorkbookLimitError
	if !errors.As(err, &limit) || !strings.Contains(err.Error(), "would have 1048577 merged cells") {
		t.Fatalf("%v", err)
	}
	if yielded != 12 {
		t.Fatalf("%d", yielded)
	}
}

type tplFailingOutput struct{}

func (tplFailingOutput) Write([]byte) (int, error) { return 0, errors.New("disk full") }
