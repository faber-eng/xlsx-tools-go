package xlsx

import (
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/faber-eng/xlsx-tools-go/internal/outfile"
)

const progressRowInterval = 100000

var htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

type Options struct {
	SheetName       string
	SheetState      SheetState
	ColumnWidths    []float64
	Columns         []Column
	FreezeRows      int
	AutoFilter      bool
	MaxRowHeight    float64
	AutoWidth       AutoWidth
	MaxColumnWidth  float64
	WidthSampleRows int
	ExpectedRows    int
	MaxRows         int
	DetectNumbers   bool
	Location        *time.Location
	Logger          func(message string)
	Async           bool
	Compression     Compression
	MaxHTMLCells    int64
	Password        string
	RichText        bool

	Protection         *SheetProtection
	ConditionalFormats []ConditionalFormat

	ResolveImage       func(src string) (ImageSource, error)
	TempDir            string
	MaxImageBytes      int64
	MaxImages          int
	MaxImageFiles      int
	MaxImageTotalBytes int64
	OnImageError       ImageErrorMode

	maxZipBytes    int64
	maxEntryBytes  int64
	defaultCells   int64
	maxSealedBytes int64
	random         io.Reader
	rules          *sheetRules
}

type Compression uint8

const (
	CompressionDefault Compression = iota
	CompressionFast
)

func checkCompression(compression Compression) error {
	if compression > CompressionFast {
		return errors.New("xlsx: compression must be CompressionDefault or CompressionFast")
	}
	return nil
}

type sheetSettings struct {
	position       int
	state          SheetState
	hasPosition    bool
	expectedRows   int
	columnWidths   []float64
	columns        []Column
	freezeRows     int
	hasFreezeRows  bool
	autoFilter     bool
	hasAutoFilter  bool
	maxRowHeight   float64
	autoWidth      AutoWidth
	maxColumnWidth float64
	protection     *SheetProtection
	hasProtection  bool
	formats        []ConditionalFormat
	hasFormats     bool
	shared         *sheetRules
}

type SheetOption func(*sheetSettings)

func AtPosition(position int) SheetOption {
	return func(settings *sheetSettings) {
		settings.position = position
		settings.hasPosition = true
	}
}

func WithColumnWidths(widths ...float64) SheetOption {
	owned := append([]float64{}, widths...)
	return func(settings *sheetSettings) {
		settings.columnWidths = owned
	}
}

func WithColumns(columns ...Column) SheetOption {
	owned := append([]Column{}, columns...)
	return func(settings *sheetSettings) {
		settings.columns = owned
	}
}

func WithFreezeRows(rows int) SheetOption {
	return func(settings *sheetSettings) {
		settings.freezeRows = rows
		settings.hasFreezeRows = true
	}
}

func WithAutoFilter(enabled bool) SheetOption {
	return func(settings *sheetSettings) {
		settings.autoFilter = enabled
		settings.hasAutoFilter = true
	}
}

func WithMaxRowHeight(points float64) SheetOption {
	return func(settings *sheetSettings) {
		settings.maxRowHeight = points
	}
}

func WithAutoWidth(mode AutoWidth) SheetOption {
	return func(settings *sheetSettings) {
		settings.autoWidth = mode
	}
}

func WithMaxColumnWidth(characters float64) SheetOption {
	return func(settings *sheetSettings) {
		settings.maxColumnWidth = characters
	}
}

func WithSheetState(state SheetState) SheetOption {
	return func(settings *sheetSettings) {
		settings.state = state
	}
}

func WithExpectedRows(rows int) SheetOption {
	return func(settings *sheetSettings) {
		settings.expectedRows = rows
	}
}

type Writer struct {
	callCounter
	destination     io.Writer
	workbook        *workbook
	layout          *tableLayout
	typing          typingOptions
	styles          *cssCache
	log             func(message string)
	file            *outfile.File
	maxRows         int
	expectedRows    int
	headerWritten   bool
	dataWritten     bool
	closed          bool
	nextProgressRow int
	objectColumns   []ObjectColumn
	openKeys        sheetKeys
	closedKeys      map[string]sheetKeys
	storedKeyUnits  int
	valueCells      []Cell
	imageTagBytes   int
	htmlCells       cellAllowance
}

func Escape(text string) string {
	return htmlEscaper.Replace(text)
}

func NewWriter(output io.Writer, options Options) (*Writer, error) {
	settings, err := resolveOptions(options)
	if err != nil {
		return nil, err
	}
	sink, err := sinkFor(options)
	if err != nil {
		return nil, err
	}
	writer := newWriter(sink.wrap(output), options, settings)
	writer.destination = output
	return writer, nil
}

func CreateFile(path string, options Options) (*Writer, error) {
	settings, err := resolveOptions(options)
	if err != nil {
		return nil, err
	}
	sink, err := sinkFor(options)
	if err != nil {
		return nil, err
	}
	file, err := outfile.Open(absolutePath(path))
	if err != nil {
		return nil, errors.Join(fmt.Errorf("xlsx: create file: %w", err), sink.dispose())
	}
	writer := newWriter(sink.wrap(file), options, settings)
	writer.file = file
	return writer, nil
}

func resolveOptions(options Options) (workbookOptions, error) {
	settings := workbookOptions{
		sheetName: options.SheetName,
		layout: sheetLayout{
			state:          options.SheetState,
			columnWidths:   options.ColumnWidths,
			columns:        options.Columns,
			freezeRows:     options.FreezeRows,
			autoFilter:     options.AutoFilter,
			maxRowHeight:   options.MaxRowHeight,
			autoWidth:      options.AutoWidth,
			maxColumnWidth: options.MaxColumnWidth,
		},
		widthSampleRows: options.WidthSampleRows,
		maxRows:         options.MaxRows,
		maxZipBytes:     options.maxZipBytes,
		maxEntryBytes:   options.maxEntryBytes,
		async:           options.Async,
		compression:     options.Compression,
		random:          options.random,
	}
	if err := checkCompression(options.Compression); err != nil {
		return settings, err
	}
	if err := checkOutputPassword(options.Password); err != nil {
		return settings, err
	}
	if _, err := newHTMLAllowance(options.MaxHTMLCells, options.defaultCells); err != nil {
		return settings, err
	}
	images, err := resolveImageOptions(options)
	if err != nil {
		return settings, err
	}
	settings.images = images
	if settings.sheetName == "" {
		settings.sheetName = "Sheet1"
	}
	if settings.widthSampleRows < 1 {
		settings.widthSampleRows = defaultWidthSampleRows
	}
	if settings.maxRows < 1 || settings.maxRows > MaxRows {
		settings.maxRows = MaxRows
	}
	if err := checkExpectedRows(options.ExpectedRows, settings.maxRows); err != nil {
		return settings, err
	}
	if err := validateSheetName(settings.sheetName); err != nil {
		return settings, err
	}
	if err := validateSheetLayout(settings.layout); err != nil {
		return settings, err
	}
	rules := options.rules
	if rules == nil {
		if rules, err = planSheetRules(options); err != nil {
			return settings, err
		}
	}
	settings.layout.protection, settings.layout.formats = rules.protection, rules.formats
	if settings.layout.columnWidths != nil {
		settings.layout.columnWidths = append([]float64{}, settings.layout.columnWidths...)
	}
	if settings.layout.columns != nil {
		settings.layout.columns = append([]Column{}, settings.layout.columns...)
	}
	return settings, nil
}

func checkExpectedRows(expectedRows, maxRows int) error {
	if expectedRows > maxRows {
		return &SheetRowLimitError{Limit: maxRows, Rows: expectedRows}
	}
	return nil
}

func typingFrom(options Options) typingOptions {
	location := options.Location
	if location == nil {
		location = time.Local
	}
	return typingOptions{detectNumbers: options.DetectNumbers, location: location}
}

func newWriter(output io.Writer, options Options, settings workbookOptions) *Writer {
	log := options.Logger
	if log == nil {
		log = func(string) {}
	}
	book := newWorkbook(output, settings)
	typing := typingFrom(options)
	htmlCells, _ := newHTMLAllowance(options.MaxHTMLCells, options.defaultCells)
	writer := &Writer{
		htmlCells:       htmlCells,
		workbook:        book,
		layout:          newTableLayout(book, typing, 0),
		typing:          typing,
		styles:          newWriterCSSCache(options),
		log:             log,
		maxRows:         settings.maxRows,
		expectedRows:    options.ExpectedRows,
		nextProgressRow: progressRowInterval,
		imageTagBytes:   imageTagLimit(settings.images.maxImageBytes),
	}
	book.stopCheck = writer.checkStop
	book.stopRequest = &writer.stopping
	return writer
}

func imageTagLimit(maxImageBytes int64) int {
	limit := maxImageBytes/3*4 + 4 + maxHTMLTagBytes
	if limit > math.MaxInt32 {
		limit = math.MaxInt32
	}
	return max(int(limit), maxHTMLTagBytes)
}

func (w *Writer) RowCount() int {
	if w.done.Load() {
		return 0
	}
	return w.workbook.rowCount()
}

func (w *Writer) RemainingRows() int {
	return w.maxRows - w.RowCount()
}

func (w *Writer) WriteHeader(htmlRows string) (result error) {
	if err := w.enter(); err != nil {
		return err
	}
	result = errCallDidNotReturn
	defer w.leave(&result)
	if err := w.startHeader(); err != nil {
		return err
	}
	rows, _, err := collectHTMLRows(htmlRows, w.htmlStyles())
	if err != nil {
		return w.fail(err)
	}
	return w.writeHeaderRows(rows, w.addHTMLRow)
}

func (w *Writer) WriteHeaderRows(rows []Row) (result error) {
	if err := w.enter(); err != nil {
		return err
	}
	result = errCallDidNotReturn
	defer w.leave(&result)
	if err := w.startHeader(); err != nil {
		return err
	}
	return w.writeHeaderRows(rows, w.addRow)
}

func (w *Writer) startHeader() error {
	if w.headerWritten {
		return errors.New("xlsx: the header is already written")
	}
	if w.dataWritten {
		return errors.New("xlsx: write the header before the data rows")
	}
	w.headerWritten = true
	return nil
}

func (w *Writer) writeHeaderRows(rows []Row, add func(Row) error) error {
	if w.expectedRows > 0 {
		if err := checkExpectedRows(w.expectedRows+len(rows), w.maxRows); err != nil {
			return w.fail(err)
		}
	}
	for _, row := range rows {
		row.Header = true
		if err := add(row); err != nil {
			return w.fail(err)
		}
	}
	w.workbook.markHeaderRows()
	return w.afterRows()
}

func (w *Writer) WriteChunk(htmlRows string) (result error) {
	if err := w.enter(); err != nil {
		return err
	}
	result = errCallDidNotReturn
	defer w.leave(&result)
	w.dataWritten = true
	if _, err := parseHTMLText(htmlRows, w.htmlStyles(), w.addHTMLRow); err != nil {
		return w.fail(err)
	}
	return w.afterRows()
}

func (w *Writer) WriteHTML(input io.Reader) (result error) {
	if err := w.enter(); err != nil {
		return err
	}
	result = errCallDidNotReturn
	defer w.leave(&result)
	w.dataWritten = true
	if _, err := parseHTMLRows(input, w.htmlStyles(), maxHTMLTagBytes, w.imageTagBytes, w.addHTMLRow); err != nil {
		return w.fail(err)
	}
	return w.afterRows()
}

func (w *Writer) htmlStyles() *cssCache {
	if sheet := w.workbook.sheet; sheet != nil {
		w.styles.readsLocked = sheet.protected
	} else {
		w.styles.readsLocked = w.workbook.options.layout.protection != nil
	}
	return w.styles
}

func (w *Writer) WriteRows(rows []Row) (result error) {
	if err := w.enter(); err != nil {
		return err
	}
	result = errCallDidNotReturn
	defer w.leave(&result)
	w.dataWritten = true
	for _, row := range rows {
		if err := w.addRow(row); err != nil {
			return w.fail(err)
		}
	}
	return w.afterRows()
}

func (w *Writer) WriteValues(rows [][]Value) (result error) {
	if err := w.enter(); err != nil {
		return err
	}
	result = errCallDidNotReturn
	defer w.leave(&result)
	w.dataWritten = true
	for _, values := range rows {
		if err := w.addValueRow(values); err != nil {
			return w.fail(err)
		}
	}
	return w.afterRows()
}

func (w *Writer) WriteSeq(rows iter.Seq[Row]) (result error) {
	if err := w.enter(); err != nil {
		return err
	}
	result = errCallDidNotReturn
	defer w.leave(&result)
	w.dataWritten = true
	for row := range rows {
		if err := w.addRow(row); err != nil {
			return w.fail(err)
		}
	}
	return w.afterRows()
}

func (w *Writer) AddSheet(name string, options ...SheetOption) (result error) {
	if err := w.enter(); err != nil {
		return err
	}
	result = errCallDidNotReturn
	defer w.leave(&result)
	if w.closed {
		return errors.New("xlsx: the writer is closed")
	}
	var settings sheetSettings
	for _, apply := range options {
		apply(&settings)
	}
	if err := checkExpectedRows(settings.expectedRows, w.maxRows); err != nil {
		return w.fail(err)
	}
	namesFirstSheet := w.workbook.totalRows == 0 && len(w.workbook.tabs) == 0
	layout := settings.layout(namesFirstSheet, w.workbook.options.layout)
	if err := settings.planRules(&layout, name, w.typing.location); err != nil {
		return w.fail(err)
	}
	w.closeKeys()
	if err := w.layout.finish(); err != nil {
		return w.fail(err)
	}
	position := len(w.workbook.tabs)
	if settings.hasPosition {
		position = settings.position
	}
	if err := w.workbook.startSheet(name, position, layout); err != nil {
		return w.fail(err)
	}
	w.layout = newTableLayout(w.workbook, w.typing, 0)
	w.headerWritten = false
	w.dataWritten = false
	w.objectColumns = nil
	w.expectedRows = nextExpectedRows(namesFirstSheet, settings.expectedRows, w.expectedRows)
	w.log("Sheet started: " + name)
	return nil
}

func (s sheetSettings) layout(useFallback bool, fallback sheetLayout) sheetLayout {
	layout := sheetLayout{
		state:          s.state,
		columnWidths:   s.columnWidths,
		columns:        s.columns,
		freezeRows:     s.freezeRows,
		autoFilter:     s.autoFilter,
		maxRowHeight:   s.maxRowHeight,
		autoWidth:      s.autoWidth,
		maxColumnWidth: s.maxColumnWidth,
	}
	s.inheritRules(&layout, useFallback, fallback)
	if !useFallback {
		return layout
	}
	if layout.state == "" {
		layout.state = fallback.state
	}
	if layout.columnWidths == nil {
		layout.columnWidths = fallback.columnWidths
	}
	if layout.columns == nil {
		layout.columns = fallback.columns
	}
	if !s.hasFreezeRows {
		layout.freezeRows = fallback.freezeRows
	}
	if !s.hasAutoFilter {
		layout.autoFilter = fallback.autoFilter
	}
	if layout.maxRowHeight == 0 {
		layout.maxRowHeight = fallback.maxRowHeight
	}
	if layout.autoWidth == AutoWidthDefault {
		layout.autoWidth = fallback.autoWidth
	}
	if layout.maxColumnWidth == 0 {
		layout.maxColumnWidth = fallback.maxColumnWidth
	}
	return layout
}

func nextExpectedRows(namesFirstSheet bool, requested, current int) int {
	if namesFirstSheet && requested == 0 {
		return current
	}
	return requested
}

func (w *Writer) Close() (result Result, failure error) {
	if err := w.enter(); err != nil {
		return Result{}, err
	}
	failure = errCallDidNotReturn
	defer w.leave(&failure)
	return w.close()
}

func (w *Writer) close() (Result, error) {
	if w.closed {
		return Result{}, errors.New("xlsx: the writer is closed")
	}
	if err := w.layout.finish(); err != nil {
		return Result{}, w.fail(err)
	}
	w.closed = true
	result, err := w.workbook.finish()
	if err != nil {
		return Result{}, w.fail(err)
	}
	if err := w.closeFile(); err != nil {
		return Result{}, w.fail(err)
	}
	w.done.Store(true)
	w.log(fmt.Sprintf("Export complete: %d rows in %d %s", result.Rows, len(result.Sheets), sheetWord(len(result.Sheets))))
	return result, nil
}

func sheetWord(count int) string {
	if count == 1 {
		return "sheet"
	}
	return "sheets"
}

func (w *Writer) addRow(row Row) error {
	if w.closed {
		return errors.New("xlsx: the writer is closed")
	}
	if w.stopping.Load() {
		return w.stoppedError()
	}
	if rowHasImage(row) {
		resolved, err := w.resolveRowImages(row)
		if err != nil {
			return err
		}
		row = resolved
	}
	return w.layout.addRow(row)
}

func (w *Writer) addHTMLRow(row Row) error {
	layout := w.layout
	layout.allowance = &w.htmlCells
	err := w.addRow(row)
	layout.allowance = nil
	return err
}

func (w *Writer) writePackedRow(row *packedRow) error {
	w.dataWritten = true
	if w.closed {
		return w.fail(errors.New("xlsx: the writer is closed"))
	}
	if err := w.layout.addPackedRow(row); err != nil {
		return w.fail(err)
	}
	return w.afterRows()
}

func (w *Writer) addValueRow(values []Value) error {
	if w.closed {
		return errors.New("xlsx: the writer is closed")
	}
	if w.stopping.Load() {
		return w.stoppedError()
	}
	values = values[:min(len(values), maxColumns+1)]
	if len(w.valueCells) < len(values) {
		w.valueCells = slices.Grow(w.valueCells, len(values)-len(w.valueCells))[:len(values)]
	}
	cells := w.valueCells[:len(values)]
	for index := range values {
		cells[index].Value = values[index]
	}
	err := w.layout.addRow(Row{Cells: cells})
	for index := range cells {
		cells[index].Value = Value{}
	}
	return err
}

func (w *Writer) afterRows() error {
	if w.workbook.totalRows >= w.nextProgressRow {
		w.log(fmt.Sprintf("Rows written: %d", w.workbook.totalRows))
		w.nextProgressRow += progressRowInterval
	}
	return nil
}

func (w *Writer) fail(err error) error {
	if w.stopRequested() {
		return err
	}
	if abortErr := w.abortLocked(err); abortErr != nil {
		return errors.Join(err, abortErr)
	}
	return err
}

func (w *Writer) closeFile() error {
	if w.file == nil {
		return w.commit()
	}
	return w.file.Commit(w.commit)
}

func (w *Writer) removeFile() error {
	if w.file == nil {
		return nil
	}
	return w.file.Discard()
}
