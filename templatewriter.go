package xlsx

import (
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/faber-eng/xlsx-tools-go/internal/outfile"
	"github.com/faber-eng/xlsx-tools-go/internal/samefile"
)

const (
	maxListedObjectKeys = 10
	maxListedAreaKeys   = 20
	maxCachedPlans      = 8
	mergePieceChars     = 65536
)

type TemplateWriterOptions struct {
	Values        map[string]any
	Async         bool
	MaxRows       int
	DetectNumbers bool
	Location      *time.Location
	Logger        func(string)
	MaxHTMLCells  int64
	Password      string
	RichText      bool

	defaultCells   int64
	maxSealedBytes int64
	random         io.Reader
}

type TemplateAreaResult struct {
	Name     string
	Sheet    string
	Rows     int
	FirstRow int
	LastRow  int
}

type TemplateResult struct {
	Rows      int
	Sheet     string
	FirstRow  int
	LastRow   int
	MovedRows int
	Areas     []TemplateAreaResult
}

type cachedPlan struct {
	signature string
	plan      *templatePlan
}

func (t *Template) planFor(choices []areaChoice) (*templatePlan, error) {
	signature := areaSignature(choices)
	t.plansMu.Lock()
	defer t.plansMu.Unlock()
	for index := range t.plans {
		if t.plans[index].signature == signature {
			hit := t.plans[index]
			t.plans = append(append(t.plans[:index], t.plans[index+1:]...), hit)
			return hit.plan, nil
		}
	}
	plan, err := analyzeAreas(t.base, choices)
	if err != nil {
		return nil, err
	}
	if len(t.plans) >= maxCachedPlans {
		t.plans = append(t.plans[:0], t.plans[1:]...)
	}
	t.plans = append(t.plans, cachedPlan{signature: signature, plan: plan})
	return plan, nil
}

func (t *Template) release(writer *TemplateWriter) {
	t.writersMu.Lock()
	delete(t.writers, writer)
	t.writersMu.Unlock()
}

func (t *Template) abortWriters() {
	t.writersMu.Lock()
	open := make([]*TemplateWriter, 0, len(t.writers))
	for writer := range t.writers {
		open = append(open, writer)
	}
	t.writersMu.Unlock()
	cause := readError(CodeClosed, "The template is closed")
	for _, writer := range open {
		writer.Abort(cause)
	}
}

func (t *Template) register(writer *TemplateWriter) error {
	t.writersMu.Lock()
	defer t.writersMu.Unlock()
	if t.closed.Load() {
		return readError(CodeClosed, "The template is closed")
	}
	if t.writers == nil {
		t.writers = map[*TemplateWriter]struct{}{}
	}
	t.writers[writer] = struct{}{}
	return nil
}

func (t *Template) NewWriter(output io.Writer, options TemplateWriterOptions) (*TemplateWriter, error) {
	if output == nil {
		return nil, errors.New("xlsx: the output of the template writer is nil")
	}
	return t.newWriter(output, nil, options)
}

func (t *Template) CreateFile(path string, options TemplateWriterOptions) (*TemplateWriter, error) {
	return t.newWriter(nil, &path, options)
}

func (t *Template) refuseAsOutput(path string) error {
	if t.temporary || !samefile.IsOpenFile(t.file, path) {
		return nil
	}
	return readError(CodeIO, fmt.Sprintf("The output is the template file: %s. Use another output file.", path))
}

func (t *Template) newWriter(output io.Writer, path *string, options TemplateWriterOptions) (*TemplateWriter, error) {
	if t.closed.Load() {
		return nil, readError(CodeClosed, "The template is closed")
	}
	if options.MaxRows < 0 {
		return nil, errors.New("xlsx: MaxRows of the template writer must be 1 or more, or 0 for the limit of Excel")
	}
	htmlCells, err := newHTMLAllowance(options.MaxHTMLCells, options.defaultCells)
	if err != nil {
		return nil, err
	}
	if err := checkOutputPassword(options.Password); err != nil {
		return nil, err
	}
	values := maps.Clone(options.Values)
	choices, err := deriveAreas(t.base, values)
	if err != nil {
		return nil, err
	}
	for _, marker := range singleMarkers(t.base, choices) {
		raw, has := values[marker.key]
		if !has {
			return nil, templateError(TemplateMissingValue, fmt.Sprintf(
				"The template has a {{%s}} cell outside the area, and NewWriter got no value for it. "+
					"Fix: pass TemplateWriterOptions{Values: map[string]any{\"%s\": ...}} to NewWriter or CreateFile, or remove the cell from the template.", marker.key, marker.key))
		}
		kind := markerValueKind(raw)
		if kind == ValueComment {
			return nil, templateError(TemplateUnsupportedFeature, fmt.Sprintf(
				"The value of {{%s}} has a comment. Comments in a template are not supported yet. Fix: give a plain value.", marker.key))
		}
		if kind == ValueRichText {
			return nil, templateError(TemplateUnsupportedFeature, fmt.Sprintf(
				"The value of {{%s}} is rich text. Rich text in a cell outside the area is not supported yet. Fix: give a plain value.", marker.key))
		}
	}
	plan, err := t.planFor(choices)
	if err != nil {
		return nil, err
	}
	var seal *packageSeal
	if options.Password != "" {
		if seal, err = newPackageSeal(options.Password, options.random); err != nil {
			return nil, err
		}
		options.Password = ""
	}
	writer := &TemplateWriter{
		seal:      seal,
		htmlCells: htmlCells,
		template:  t, plan: plan, options: options, values: values, current: -1, openSheet: -1,
		typing:  typingOptions{detectNumbers: options.DetectNumbers, location: options.Location},
		maxRows: MaxRows, nextProgress: progressRowInterval, styles: newCSSCache(),
	}
	if writer.typing.location == nil {
		writer.typing.location = time.UTC
	}
	if options.MaxRows > 0 {
		writer.maxRows = min(options.MaxRows, MaxRows)
	}
	for _, area := range plan.areas {
		writer.names = append(writer.names, area.name)
	}
	for index := range plan.areas {
		writer.handles = append(writer.handles, &TemplateAreaWriter{owner: writer, index: index})
	}
	if options.RichText {
		writer.styles.rich = newHTMLRichText(options.Logger)
	}
	if path != nil {
		writer.path = absolutePath(*path)
		if err := t.refuseAsOutput(writer.path); err != nil {
			return nil, err
		}
	} else {
		writer.output = output
		writer.target = output
	}
	first := &plan.areas[0]
	writer.rowCount.Store(int64(first.row - 1))
	writer.tailRows.Store(int64(writer.areaSheetOf(first.sheetIndex).lastRow - first.row))
	if err := t.register(writer); err != nil {
		return nil, err
	}
	return writer, nil
}

var errWriterBusy = errors.New("xlsx: the template writer is busy. A Write call, Close or a callback of the writer is running. " +
	"Fix: call the Write methods and Close one at a time, and not from the iterator or the Logger of the writer. Abort is safe at any time")

type writerState int

const (
	writerOpen writerState = iota
	writerEnded
	writerAborted
)

type TemplateWriter struct {
	busy        atomic.Bool
	done        atomic.Bool
	output      io.Writer
	path        string
	rowCount    atomic.Int64
	tailRows    atomic.Int64
	template    *Template
	plan        *templatePlan
	options     TemplateWriterOptions
	values      map[string]any
	typing      typingOptions
	maxRows     int
	target      io.Writer
	file        *outfile.File
	names       []string
	handles     []*TemplateAreaWriter
	fills       []*areaFill
	current     int
	state       writerState
	closeReason error
	started     bool
	stopping    atomic.Bool
	stopMu      sync.Mutex
	stopCause   error
	committed   bool

	out          *templateOutput
	archive      *zipArchive
	deriver      *styleDeriver
	planSet      *planSet
	run          *sheetRun
	sheetReader  io.Closer
	sheetEntry   *templateEntry
	openSheet    int
	written      int
	nextProgress int
	styles       *cssCache
	htmlCells    cellAllowance
	seal         *packageSeal
}

type TemplateAreaWriter struct {
	owner *TemplateWriter
	index int
}

func (w *TemplateWriter) log(message string) {
	if w.options.Logger != nil {
		w.options.Logger(message)
	}
}

func (w *TemplateWriter) closedError() error {
	reason := w.closeReason
	var readFailure *ReadError
	if errors.As(reason, &readFailure) && readFailure.Code == CodeClosed {
		return readFailure
	}
	if reason == nil {
		return readError(CodeClosed, "The writer is closed")
	}
	return readErrorCause(CodeClosed, "The writer is closed: "+reason.Error(), reason)
}

func (w *TemplateWriter) requestStop(cause error) {
	w.stopMu.Lock()
	if !w.committed && !w.stopping.Load() {
		w.stopCause = cause
		w.stopping.Store(true)
	}
	w.stopMu.Unlock()
}

func (w *TemplateWriter) stoppedError() error {
	w.stopMu.Lock()
	cause := w.stopCause
	w.stopMu.Unlock()
	var readFailure *ReadError
	if errors.As(cause, &readFailure) && readFailure.Code == CodeClosed {
		return readFailure
	}
	if cause == nil {
		return readError(CodeClosed, "The writer is closed")
	}
	return readErrorCause(CodeClosed, "The writer is closed: "+cause.Error(), cause)
}

func (w *TemplateWriter) commitOutput() error {
	w.stopMu.Lock()
	w.committed = !w.stopping.Load()
	w.stopMu.Unlock()
	return w.checkStop()
}

func (w *TemplateWriter) checkStop() error {
	if w.stopping.Load() {
		return w.stoppedError()
	}
	return nil
}

func (w *TemplateWriter) guard(operation func() error) (result error) {
	if !w.busy.CompareAndSwap(false, true) {
		return errWriterBusy
	}
	defer w.releaseBusy()
	defer func() {
		if recovered := recover(); recovered != nil {
			w.abortLocked(fmt.Errorf("xlsx: the template writer stopped on a panic: %v", recovered))
			panic(recovered)
		}
	}()
	if w.state != writerOpen {
		return w.closedError()
	}
	if err := w.checkStop(); err != nil {
		w.abortLocked(err)
		return err
	}
	if w.template.closed.Load() {
		w.abortLocked(readError(CodeClosed, "The template is closed"))
		return w.closedError()
	}
	if err := operation(); err != nil {
		if abortErr := w.abortLocked(err); abortErr != nil {
			return errors.Join(err, abortErr)
		}
		return err
	}
	if w.state == writerOpen && w.stopping.Load() {
		err := w.stoppedError()
		w.abortLocked(err)
		return err
	}
	return nil
}

func (w *TemplateWriter) releaseBusy() {
	w.busy.Store(false)
	if !w.stopping.Load() || w.done.Load() || !w.busy.CompareAndSwap(false, true) {
		return
	}
	w.abortLocked(w.stoppedError())
	w.busy.Store(false)
}

func (w *TemplateWriter) AreaNames() []string {
	return slices.Clone(w.names)
}

func (w *TemplateWriter) Area(name string) (*TemplateAreaWriter, error) {
	for index, known := range w.names {
		if known == name {
			return w.handles[index], nil
		}
	}
	return nil, templateError(TemplateNoArea, fmt.Sprintf("The template has no area named \"%s\". The areas are: %s.", name, strings.Join(w.names, ", ")))
}

func (w *TemplateWriter) RowCount() int {
	return int(w.rowCount.Load())
}

func (w *TemplateWriter) RemainingRows() int {
	return w.maxRows - int(w.rowCount.Load()) - int(w.tailRows.Load())
}

func (w *TemplateWriter) areaSheetOf(sheetIndex int) *areaSheetPlan {
	for index := range w.plan.areaSheets {
		if w.plan.areaSheets[index].sheetIndex == sheetIndex {
			return &w.plan.areaSheets[index]
		}
	}
	return nil
}

func (w *TemplateWriter) fillOf(index int) *areaFill {
	if index < len(w.fills) {
		return w.fills[index]
	}
	return nil
}

func (w *TemplateWriter) assertCanWrite(areaIndex, areaRows int) error {
	area := &w.plan.areas[areaIndex]
	sheet := w.areaSheetOf(area.sheetIndex)
	return sheetRowLimit(w.maxRows, sheet.lastRow, w.planSet.extraRowsOnSheet(area.sheetIndex), areaRows)
}

func (w *TemplateWriter) countRow() {
	w.written++
	if w.written >= w.nextProgress {
		w.log(fmt.Sprintf("Rows written: %d", w.written))
		w.nextProgress += progressRowInterval
	}
}

func (w *TemplateWriter) addedMerges(sheet *areaSheetPlan) int {
	total := 0
	for _, index := range sheet.areas {
		if fill := w.fillOf(index); fill != nil {
			total += (fill.extraRows()+1)*len(w.plan.areas[index].merges) + fill.merges.length()
		}
	}
	return total
}

func (w *TemplateWriter) checkMerges(sheetIndex int) error {
	sheet := w.areaSheetOf(sheetIndex)
	added := 0
	for _, index := range sheet.areas {
		if fill := w.fillOf(index); fill != nil {
			added += fill.extraRows()*len(w.plan.areas[index].merges) + fill.merges.length()
		}
	}
	return checkMergeLimit(int64(sheet.mergeCount), int64(added))
}

func (w *TemplateWriter) requireSingleArea() (int, error) {
	areas := w.plan.areas
	if len(areas) != 1 {
		return 0, templateError(TemplateBadArea, fmt.Sprintf(
			"The template has %d areas (%s). Fix: use writer.Area(name) and its WriteRows, WriteObjects or WriteChunk.", len(areas), strings.Join(w.names, ", ")))
	}
	return 0, nil
}

func (w *TemplateWriter) writeSingle(operation func(fill *areaFill) error) error {
	return w.guard(func() error {
		index, err := w.requireSingleArea()
		if err != nil {
			return err
		}
		if err := w.ensureStarted(); err != nil {
			return err
		}
		if err := w.activate(index); err != nil {
			return err
		}
		return operation(w.fills[index])
	})
}

func (w *TemplateWriter) WriteRows(rows []Row) error {
	return w.writeSingle(func(fill *areaFill) error { return fill.addRows(rows) })
}

func (w *TemplateWriter) WriteValues(rows [][]Value) error {
	return w.writeSingle(func(fill *areaFill) error { return fill.addValues(rows) })
}

func (w *TemplateWriter) WriteObjects(objects []map[string]any) error {
	return w.writeSingle(func(fill *areaFill) error { return fill.addObjects(slices.Values(objects)) })
}

func (w *TemplateWriter) WriteObjectSeq(objects iter.Seq[map[string]any]) error {
	return w.writeSingle(func(fill *areaFill) error { return fill.addObjects(objects) })
}

func (w *TemplateWriter) WriteChunk(htmlRows string) error {
	return w.writeSingle(func(fill *areaFill) error { return fill.addHTMLText(htmlRows) })
}

func (w *TemplateWriter) WriteHTML(input io.Reader) error {
	return w.writeSingle(func(fill *areaFill) error { return fill.addHTMLReader(input) })
}

func (w *TemplateWriter) writeToArea(index int, operation func(fill *areaFill) error) error {
	return w.guard(func() error {
		if err := w.activate(index); err != nil {
			return err
		}
		return operation(w.fills[index])
	})
}

func (a *TemplateAreaWriter) WriteRows(rows []Row) error {
	return a.owner.writeToArea(a.index, func(fill *areaFill) error { return fill.addRows(rows) })
}

func (a *TemplateAreaWriter) WriteValues(rows [][]Value) error {
	return a.owner.writeToArea(a.index, func(fill *areaFill) error { return fill.addValues(rows) })
}

func (a *TemplateAreaWriter) WriteObjects(objects []map[string]any) error {
	return a.owner.writeToArea(a.index, func(fill *areaFill) error { return fill.addObjects(slices.Values(objects)) })
}

func (a *TemplateAreaWriter) WriteObjectSeq(objects iter.Seq[map[string]any]) error {
	return a.owner.writeToArea(a.index, func(fill *areaFill) error { return fill.addObjects(objects) })
}

func (a *TemplateAreaWriter) WriteChunk(htmlRows string) error {
	return a.owner.writeToArea(a.index, func(fill *areaFill) error { return fill.addHTMLText(htmlRows) })
}

func (a *TemplateAreaWriter) WriteHTML(input io.Reader) error {
	return a.owner.writeToArea(a.index, func(fill *areaFill) error { return fill.addHTMLReader(input) })
}

func (w *TemplateWriter) Close() (TemplateResult, error) {
	var result TemplateResult
	err := w.guard(func() error {
		if err := w.ensureStarted(); err != nil {
			return err
		}
		if err := w.activate(len(w.plan.areas) - 1); err != nil {
			return err
		}
		if err := w.finishArea(w.current); err != nil {
			return err
		}
		if err := w.completeSheet(); err != nil {
			return err
		}
		if err := w.writeDeferredParts(); err != nil {
			return err
		}
		if err := w.out.finish(w.checkStop); err != nil {
			return err
		}
		if err := w.closeFile(); err != nil {
			return err
		}
		w.state = writerEnded
		w.done.Store(true)
		w.template.release(w)
		result = w.result()
		w.log(fmt.Sprintf("Template filled: %d rows", result.Rows))
		return nil
	})
	if err != nil {
		return TemplateResult{}, err
	}
	return result, nil
}

func (w *TemplateWriter) Abort(cause error) error {
	w.requestStop(cause)
	if w.output != nil && !w.done.Load() {
		if closer, closable := w.output.(errorCloser); closable {
			if cause == nil {
				cause = ErrExportStopped
			}
			closer.CloseWithError(cause)
		}
	}
	if !w.busy.CompareAndSwap(false, true) {
		return nil
	}
	defer w.releaseBusy()
	return w.abortLocked(cause)
}

func (w *TemplateWriter) abortLocked(cause error) error {
	if w.state != writerOpen {
		return nil
	}
	w.state = writerAborted
	w.done.Store(true)
	w.closeReason = cause
	if cause != nil {
		w.log("Fill stopped: " + cause.Error())
	}
	w.template.release(w)
	if w.run != nil {
		w.run.close()
		w.run = nil
	}
	if w.sheetReader != nil {
		w.sheetReader.Close()
		w.sheetReader = nil
	}
	var failures []error
	if w.out != nil {
		failures = append(failures, w.out.abort(cause))
	} else if closer, closable := w.output.(errorCloser); closable {
		if cause == nil {
			cause = ErrExportStopped
		}
		failures = append(failures, closer.CloseWithError(cause))
	}
	failures = append(failures, w.removeFile())
	return errors.Join(failures...)
}

func (w *TemplateWriter) closeFile() error {
	if w.file == nil {
		return nil
	}
	return w.file.Commit(w.commitOutput)
}

func (w *TemplateWriter) removeFile() error {
	if w.file == nil {
		return nil
	}
	return w.file.Discard()
}

func (w *TemplateWriter) result() TemplateResult {
	plan := w.plan
	areas := make([]TemplateAreaResult, 0, len(plan.areas))
	for index := range plan.areas {
		area := &plan.areas[index]
		fill := w.fills[index]
		firstRow := area.row + fill.rowOffset
		areas = append(areas, TemplateAreaResult{Name: area.name, Sheet: area.sheetName, Rows: fill.layout.nextRow, FirstRow: firstRow, LastRow: firstRow + fill.extraRows()})
	}
	movedRows := 0
	for position := range plan.areaSheets {
		sheet := &plan.areaSheets[position]
		for item, areaIndex := range sheet.areas {
			if w.fills[areaIndex].extraRows() == 0 {
				continue
			}
			laterRows := 0
			for _, later := range sheet.areas[item+1:] {
				if plan.areas[later].rowExists {
					laterRows++
				}
			}
			movedRows += max(0, plan.areas[areaIndex].rowsBelow-laterRows)
			break
		}
	}
	first := areas[0]
	return TemplateResult{Rows: first.Rows, Sheet: first.Sheet, FirstRow: first.FirstRow, LastRow: first.LastRow, MovedRows: movedRows, Areas: areas}
}

func (w *TemplateWriter) deferredKeys() map[string]struct{} {
	plan := w.plan
	keys := map[string]struct{}{}
	add := func(name string) {
		if name != "" {
			keys[zipEntryKey(name)] = struct{}{}
		}
	}
	add(plan.contentTypesPart)
	add(plan.workbookPart)
	add(plan.workbookRelsPart)
	for index := range plan.areaSheets {
		add(plan.areaSheets[index].part)
	}
	if plan.styles != nil {
		add(plan.styles.part)
	}
	add(plan.calcChainPart)
	for _, part := range plan.otherSheetParts {
		add(part)
	}
	for sheetIndex := range plan.markerSheets {
		add(plan.sheets[sheetIndex].part)
	}
	for key := range plan.candidateParts {
		if entry, found := w.archive.find(key); found {
			add(entry.name)
		}
	}
	return keys
}

func (w *TemplateWriter) openOutput() (*encryptedSink, error) {
	if w.output == nil {
		if err := w.template.refuseAsOutput(w.path); err != nil {
			return nil, err
		}
	}
	var sink *encryptedSink
	if w.seal != nil {
		var err error
		if sink, err = w.seal.newSink("", w.options.maxSealedBytes); err != nil {
			return nil, err
		}
		w.seal = nil
	}
	if w.output == nil {
		file, err := outfile.Open(w.path)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("xlsx: create file: %w", err), sink.dispose())
		}
		w.file = file
		w.target = file
	}
	return sink, nil
}

func (w *TemplateWriter) ensureStarted() error {
	if w.started {
		return nil
	}
	w.started = true
	plan := w.plan
	sink, err := w.openOutput()
	if err != nil {
		return err
	}
	w.out = newTemplateOutput(sink.wrap(w.target), w.options.Async)
	w.deriver = newStyleDeriver(plan.styles)
	w.archive = plan.archive.withBudget(plan.maxUncompressed)
	references := make([]planArea, len(plan.areas))
	for index := range plan.areas {
		references[index] = planArea{sheetIndex: plan.areas[index].sheetIndex, row: plan.areas[index].row}
	}
	w.planSet = newPlanSet(references, plan.sheets, newHiddenNames(plan.firstHiddenName))
	w.fills = make([]*areaFill, len(plan.areas))
	deferred := w.deferredKeys()
	for _, key := range w.archive.order {
		if _, later := deferred[key]; later {
			continue
		}
		if err := w.checkStop(); err != nil {
			return err
		}
		if err := w.out.copyRaw(w.archive, w.archive.entries[key], &w.template.closed); err != nil {
			return err
		}
	}
	return nil
}

func (w *TemplateWriter) activate(index int) error {
	if err := w.ensureStarted(); err != nil {
		return err
	}
	if index < w.current {
		return templateError(TemplateAreaOrder, fmt.Sprintf(
			"The area \"%s\" comes before the area \"%s\", and you already wrote to the later area. "+
				"Fix: fill the areas in the order of the sheets (the tab order, then from the top to the bottom of each sheet).",
			w.plan.areas[index].name, w.plan.areas[w.current].name))
	}
	if index == w.current {
		return nil
	}
	if w.current >= 0 {
		if err := w.finishArea(w.current); err != nil {
			return err
		}
	}
	for next := w.current + 1; next <= index; next++ {
		if err := w.openArea(next); err != nil {
			return err
		}
		w.current = next
		if next < index {
			if err := w.finishArea(next); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *TemplateWriter) openArea(index int) error {
	plan := w.plan
	area := &plan.areas[index]
	if w.run == nil || w.openSheet != area.sheetIndex {
		if err := w.completeSheet(); err != nil {
			return err
		}
		if err := w.beginSheet(area); err != nil {
			return err
		}
	}
	step, more, err := w.run.advance()
	if err != nil {
		return err
	}
	if !more {
		return templateError(TemplateNoArea, fmt.Sprintf(
			"The library did not find the area row %d in the sheet \"%s\". The template changed after it was opened.", area.row, area.sheetName))
	}
	fill, err := newAreaFill(area, index, w, step.tag, step.output)
	if err != nil {
		return err
	}
	w.fills[index] = fill
	return nil
}

func (w *TemplateWriter) beginSheet(area *templateAreaPlan) error {
	entry, found := w.archive.find(area.sheetPart)
	if !found {
		return readError(CodeMissingPart, fmt.Sprintf("The part %s is not in the file", area.sheetPart))
	}
	reader, err := w.archive.open(entry, &w.template.closed)
	if err != nil {
		return err
	}
	output, err := w.out.beginEntry(entry.name, true)
	if err != nil {
		reader.Close()
		return err
	}
	w.sheetReader = reader
	w.sheetEntry = output
	w.run = newSheetRun(reader, newSheetFill(w.fillOptions(area.sheetIndex)), entry.name, output)
	w.openSheet = area.sheetIndex
	return nil
}

func (w *TemplateWriter) finishArea(index int) error {
	fill := w.fills[index]
	if fill.finished {
		return nil
	}
	if err := fill.finish(); err != nil {
		return err
	}
	area := &w.plan.areas[index]
	if err := w.assertCanWrite(index, max(fill.layout.nextRow, 1)); err != nil {
		return err
	}
	if err := w.checkMerges(area.sheetIndex); err != nil {
		return err
	}
	w.planSet.setExtra(index, fill.extraRows())
	return nil
}

func (w *TemplateWriter) completeSheet() error {
	if w.run == nil {
		return nil
	}
	_, more, err := w.run.advance()
	if err != nil {
		return err
	}
	if more {
		return templateError(TemplateNoArea, "The sheet has a second area row. The template changed after it was opened.")
	}
	if err := w.sheetEntry.end(); err != nil {
		return err
	}
	w.run.close()
	w.run = nil
	w.sheetEntry = nil
	err = w.sheetReader.Close()
	w.sheetReader = nil
	w.openSheet = -1
	return err
}

func (w *TemplateWriter) fillOptions(sheetIndex int) sheetFillOptions {
	plan := w.plan
	areaSheet := w.areaSheetOf(sheetIndex)
	options := sheetFillOptions{
		sheetName: plan.sheets[sheetIndex].shownName,
		partName:  plan.sheets[sheetIndex].part,
		getPlan:   func() (*rowInsertPlan, error) { return w.planSet.planOf(sheetIndex) },
		moveFormula: func(text string, where func() string, rule bool) (string, error) {
			return w.planSet.move(text, moveOptions{owner: sheetIndex, whereText: where, inside: -1, rule: rule})
		},
		maxExpandedChars: plan.maxUncompressed,
		addedMergeCount:  func() int { return 0 },
		writeAddedMerges: func(io.Writer, string) error { return nil },
	}
	if markers := plan.markerSheets[sheetIndex]; len(markers) > 0 {
		options.markers = make(map[int64]markerCell, len(markers))
		for _, marker := range markers {
			options.markers[markerKey(marker.row, marker.column)] = marker
		}
		options.markerXML = w.markerXML
	}
	if areaSheet == nil {
		return options
	}
	options.farMerges = areaSheet.farMerges
	options.farValidations = areaSheet.farValidations
	options.hyperlinkCount = areaSheet.hyperlinkCount
	options.hyperlinkRanges = areaSheet.hyperlinkRanges
	options.hyperlinksLost = areaSheet.hyperlinkRangesLost
	options.mergeCount = areaSheet.mergeCount
	for _, areaIndex := range areaSheet.areas {
		area := &plan.areas[areaIndex]
		options.areas = append(options.areas, sheetFillArea{row: area.row, exists: area.rowExists, previousRow: area.previousRow, sharedMasters: area.sharedMasters})
		options.templateMergeCount += len(area.merges)
	}
	options.addedMergeCount = func() int { return w.addedMerges(areaSheet) }
	options.writeAddedMerges = func(output io.Writer, prefix string) error { return w.writeAddedMerges(areaSheet, output, prefix) }
	return options
}

func markerValueKind(raw any) ValueKind {
	var cell Cell
	if fillObjectCell(&cell, raw) != nil {
		return ValueEmpty
	}
	return cell.Value.kind
}

type singleCellCapture struct {
	cell *gridCell
}

func (c singleCellCapture) writeRow(cells []gridCell) error {
	*c.cell = cells[0]
	return nil
}

func (c singleCellCapture) skipRows(int) error { return nil }

func (c singleCellCapture) addMerge(int, int, int, int) error { return nil }

func (w *TemplateWriter) markerXML(marker markerCell, row int) (string, error) {
	var cell Cell
	if raw, has := w.values[marker.key]; has {
		if err := fillObjectCell(&cell, raw); err != nil {
			return "", err
		}
	}
	if cell.Image.spec != nil {
		return "", templateError(TemplateUnsupportedFeature, "Pictures in the cells of a template are not supported yet.")
	}
	var captured gridCell
	layout := newTableLayout(singleCellCapture{cell: &captured}, w.typing, 0)
	layout.refuseComments = "Comments in the cells of a template are not supported yet."
	if err := layout.addRow(Row{Cells: []Cell{cell}}); err != nil {
		return "", err
	}
	style, err := w.deriver.styleFor(marker.style, captured.style.NumberFormat, captured.kind == kindNumber)
	if err != nil {
		return "", err
	}
	var numbers rowNumbers
	column := appendColumnName(nil, marker.column-1)
	return string(appendCellXML(nil, column, strconv.AppendInt(nil, int64(row), 10), style, &captured, &numbers, marker.column-1)), nil
}

func (w *TemplateWriter) writeAddedMerges(sheet *areaSheetPlan, output io.Writer, prefix string) error {
	mergeStart := `<` + qualifiedElementName(prefix, "mergeCell") + ` ref="`
	var piece []byte
	flush := func() error {
		if len(piece) == 0 {
			return nil
		}
		_, err := output.Write(piece)
		piece = piece[:0]
		return err
	}
	for _, index := range sheet.areas {
		area := &w.plan.areas[index]
		fill := w.fills[index]
		for step := 0; step <= fill.extraRows(); step++ {
			row := strconv.Itoa(area.row + fill.rowOffset + step)
			for _, merge := range area.merges {
				piece = append(piece, mergeStart...)
				piece = appendColumnName(piece, merge.first-1)
				piece = append(piece, row...)
				piece = append(piece, ':')
				piece = appendColumnName(piece, merge.last-1)
				piece = append(piece, row...)
				piece = append(piece, `"/>`...)
			}
			if len(piece) >= mergePieceChars {
				if err := flush(); err != nil {
					return err
				}
			}
		}
		for item := 0; item < fill.merges.length(); item++ {
			piece = append(piece, mergeStart...)
			piece = fill.merges.appendReference(piece, item)
			piece = append(piece, `"/>`...)
			if len(piece) >= mergePieceChars {
				if err := flush(); err != nil {
					return err
				}
			}
		}
	}
	return flush()
}

func (w *TemplateWriter) rewritePart(name string, handler *xmlRewriteHandler) error {
	if err := w.checkStop(); err != nil {
		return err
	}
	entry, found := w.archive.find(name)
	if !found {
		return nil
	}
	reader, err := w.archive.open(entry, &w.template.closed)
	if err != nil {
		return err
	}
	defer reader.Close()
	output, err := w.out.beginEntry(entry.name, false)
	if err != nil {
		return err
	}
	if err := rewriteXMLStrict(reader, handler, entry.name, output); err != nil {
		return err
	}
	return output.end()
}

func (w *TemplateWriter) copyPart(name string) error {
	if err := w.checkStop(); err != nil {
		return err
	}
	entry, found := w.archive.find(name)
	if !found {
		return nil
	}
	return w.out.copyRaw(w.archive, entry, &w.template.closed)
}

func (w *TemplateWriter) forcedSheetParts() []string {
	plan := w.plan
	present := map[[3]int]struct{}{}
	for sheetIndex, markers := range plan.markerSheets {
		for _, marker := range markers {
			present[[3]int{sheetIndex, marker.row, marker.column}] = struct{}{}
		}
	}
	seen := map[int]struct{}{}
	var parts []string
	for _, marker := range plan.markers {
		if _, single := present[[3]int{marker.sheetIndex, marker.row, marker.column}]; !single {
			continue
		}
		if _, done := seen[marker.sheetIndex]; done {
			continue
		}
		seen[marker.sheetIndex] = struct{}{}
		part := plan.sheets[marker.sheetIndex].part
		if part == "" || w.areaSheetOf(marker.sheetIndex) != nil {
			continue
		}
		parts = append(parts, jsToLower(part))
	}
	return parts
}

func (w *TemplateWriter) writeDeferredParts() error {
	plan := w.plan
	set := w.planSet
	anyExtra := false
	for index := range plan.areas {
		if w.fills[index].extraRows() > 0 {
			anyExtra = true
		}
	}
	if err := w.rewritePart(plan.contentTypesPart, contentTypesFix(plan)); err != nil {
		return err
	}
	if err := w.rewritePart(plan.workbookRelsPart, workbookRelationshipsFix()); err != nil {
		return err
	}
	if err := w.rewritePart(plan.workbookPart, workbookFix(set, plan.workbookPart)); err != nil {
		return err
	}
	if plan.styles != nil {
		var err error
		if len(w.deriver.xfs) > 0 {
			err = w.rewritePart(plan.styles.part, stylesFix(w.deriver.formats, w.deriver.xfs, plan.styles.hasNumberFormats))
		} else {
			err = w.copyPart(plan.styles.part)
		}
		if err != nil {
			return err
		}
	}
	areaSheetNames := make([]string, 0, len(plan.areaSheets))
	for index := range plan.areaSheets {
		areaSheetNames = append(areaSheetNames, plan.areaSheets[index].name)
	}
	areaSheetKeys := sheetMentionKeys(areaSheetNames)
	forced := w.forcedSheetParts()
	for _, key := range plan.candidateOrder {
		kind := plan.candidateParts[key]
		entry, found := w.archive.find(key)
		if !found {
			continue
		}
		isForced := false
		if position := slices.Index(forced, key); position >= 0 {
			isForced = true
			forced = slices.Delete(forced, position, position+1)
		}
		if !anyExtra && !isForced && kind != "sheet" && kind != "chart" {
			if err := w.copyPart(entry.name); err != nil {
				return err
			}
			continue
		}
		var err error
		switch kind {
		case "table":
			owner, has := plan.partOwners[key]
			if !has {
				owner = -1
			}
			var handler *xmlRewriteHandler
			if handler, err = tableFix(set, owner, entry.name); err == nil {
				err = w.rewritePart(entry.name, handler)
			}
		case "chart":
			err = w.rewritePart(entry.name, chartFix(set, entry.name, areaSheetKeys))
		case "drawing":
			var handler *xmlRewriteHandler
			if handler, err = drawingFix(set, plan.partOwners[key]); err == nil {
				err = w.rewritePart(entry.name, handler)
			}
		default:
			err = w.rewriteSheet(entry.name)
		}
		if err != nil {
			return err
		}
	}
	for _, key := range forced {
		if entry, found := w.archive.find(key); found {
			if err := w.rewriteSheet(entry.name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *TemplateWriter) rewriteSheet(name string) error {
	index := -1
	key := zipEntryKey(name)
	for position := range w.plan.sheets {
		if part := w.plan.sheets[position].part; part != "" && zipEntryKey(part) == key {
			index = position
		}
	}
	if index < 0 {
		return nil
	}
	return w.rewritePart(name, newSheetFill(w.fillOptions(index)).handler())
}
