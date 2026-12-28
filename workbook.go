package xlsx

import (
	"archive/zip"
	"bufio"
	"compress/flate"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	MaxRows                = 1048576
	defaultWidthSampleRows = 1000
	widthSampleCells       = 131072
	widthSampleChars       = 1048576
	rowPieceLength         = 256 * 1024
	pendingFlushLength     = 64 * 1024
	outputBufferSize       = 64 * 1024
	minRowHeight           = 15
	maxRowHeight           = 409.5
	defaultColumnWidth     = 8.43
	maxCellTextLength      = 32767
	charactersPerLine      = 30
	lineHeightFactor       = 1.2
	lineFeedHeightFactor   = 1.375
	minColumnCharacters    = 10
	maxColumnCharacters    = 50
	maxDigitWidth          = 6
	maxSheetNameLength     = 31
	xmlDeclaration         = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`
	spreadsheetNamespace   = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	relationshipNamespace  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	packageRelationshipNS  = "http://schemas.openxmlformats.org/package/2006/relationships"
	worksheetContentType   = "application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"
	pageMarginsElement     = `<pageMargins left="0.7" right="0.7" top="0.75" bottom="0.75" header="0.3" footer="0.3"/>`
	sheetEnd               = `</worksheet>`
	invalidSheetNameRunes  = `[]:*?/\`
)

var ErrSheetRowLimit = errors.New("xlsx: sheet row limit")

var ErrExportStopped = errors.New("xlsx: the export stopped before it was complete")

const MaxColumnWidth = 255

type errorCloser interface {
	CloseWithError(err error) error
}

type Column struct {
	Width         float64
	Wrap          TextWrap
	VerticalAlign string
	Locked        Lock
}

type sheetLayout struct {
	state          SheetState
	columnWidths   []float64
	columns        []Column
	freezeRows     int
	autoFilter     bool
	maxRowHeight   float64
	autoWidth      AutoWidth
	maxColumnWidth float64
	protection     *protectionPlan
	formats        *formatPlan
}

func validateColumnWidth(width float64, columnNumber int) error {
	if !(width > 0 && width <= MaxColumnWidth) {
		return fmt.Errorf("xlsx: column width %d must be more than 0 and not more than %d", columnNumber, MaxColumnWidth)
	}
	return nil
}

func validateColumnWidths(widths []float64) error {
	for index, width := range widths {
		if err := validateColumnWidth(width, index+1); err != nil {
			return err
		}
	}
	return nil
}

func validateColumns(columns []Column) error {
	for index, column := range columns {
		if column.Width != 0 {
			if err := validateColumnWidth(column.Width, index+1); err != nil {
				return err
			}
		}
		if column.Wrap > WrapOff {
			return fmt.Errorf("xlsx: column %d: wrap must be WrapDefault, WrapOn or WrapOff", index+1)
		}
		if column.Locked > LockOff {
			return fmt.Errorf("xlsx: column %d: locked must be LockDefault, LockOn or LockOff", index+1)
		}
		switch column.VerticalAlign {
		case "", "top", "center", "bottom":
		default:
			return fmt.Errorf("xlsx: column %d: vertical alignment must be \"top\", \"center\" or \"bottom\"", index+1)
		}
	}
	return nil
}

func validateSheetLayout(layout sheetLayout) error {
	switch layout.state {
	case "", SheetVisible, SheetHidden, SheetVeryHidden:
	default:
		return fmt.Errorf(`xlsx: The sheet state must be "visible", "hidden" or "veryHidden". The state is %q.`, string(layout.state))
	}
	if err := validateColumnWidths(layout.columnWidths); err != nil {
		return err
	}
	if err := validateColumns(layout.columns); err != nil {
		return err
	}
	if layout.freezeRows < 0 || layout.freezeRows >= MaxRows {
		return fmt.Errorf("xlsx: freeze rows must be a whole number from 0 to %d", MaxRows-1)
	}
	if layout.autoWidth > AutoWidthOff {
		return errors.New("xlsx: auto width must be AutoWidthDefault, AutoWidthOn or AutoWidthOff")
	}
	if layout.maxColumnWidth != 0 && !(layout.maxColumnWidth >= 1 && layout.maxColumnWidth <= MaxColumnWidth) {
		return fmt.Errorf("xlsx: the maximum column width must be a number from 1 to %d", MaxColumnWidth)
	}
	if layout.maxRowHeight != 0 && !(layout.maxRowHeight >= minRowHeight && layout.maxRowHeight <= maxRowHeight) {
		return fmt.Errorf("xlsx: the maximum row height must be a number from %d to %v", minRowHeight, maxRowHeight)
	}
	return nil
}

func fixedColumnWidths(layout sheetLayout) []float64 {
	hasColumnWidth := false
	for _, column := range layout.columns {
		if column.Width != 0 {
			hasColumnWidth = true
		}
	}
	if layout.columnWidths == nil && !hasColumnWidth {
		return nil
	}
	widths := append([]float64{}, layout.columnWidths...)
	for index, column := range layout.columns {
		if column.Width == 0 {
			continue
		}
		for len(widths) <= index {
			widths = append(widths, 0)
		}
		widths[index] = column.Width
	}
	return widths
}

func columnStyleOverrides(columns []Column) []Column {
	var overrides []Column
	for index, column := range columns {
		if column.Wrap == WrapDefault && column.VerticalAlign == "" {
			continue
		}
		for len(overrides) <= index {
			overrides = append(overrides, Column{})
		}
		overrides[index] = column
	}
	return overrides
}

func applyColumnStyle(style Style, columns []Column, columnIndex int) Style {
	column := columns[columnIndex]
	if style.Wrap == WrapDefault {
		style.Wrap = column.Wrap
	}
	if style.VerticalAlign == "" {
		style.VerticalAlign = column.VerticalAlign
	}
	return style
}

func frozenPaneXML(rows int) string {
	topLeftCell := "A" + strconv.Itoa(rows+1)
	return `<sheetViews><sheetView workbookViewId="0">` +
		`<pane ySplit="` + strconv.Itoa(rows) + `" topLeftCell="` + topLeftCell + `" activePane="bottomLeft" state="frozen"/>` +
		`<selection pane="bottomLeft" activeCell="` + topLeftCell + `" sqref="` + topLeftCell + `"/>` +
		`</sheetView></sheetViews>`
}

type SheetRowLimitError struct {
	Limit int
	Rows  int
}

func (e *SheetRowLimitError) Error() string {
	return fmt.Sprintf("xlsx: a sheet holds %d rows at most. The export has %d rows or more", e.Limit, e.Rows)
}

func (e *SheetRowLimitError) Is(target error) bool {
	return target == ErrSheetRowLimit
}

type SheetSummary struct {
	Name string
	Rows int
}

type Result struct {
	Rows          int
	Sheets        []SheetSummary
	Images        int
	SkippedImages int
}

type sheetRecord struct {
	name          string
	sheetID       int
	rows          int
	filterRange   string
	drawingNumber int
	hasComments   bool
	headerRows    int
	state         SheetState
}

type mergeRange struct {
	firstRow, firstColumn, lastRow, lastColumn int
}

type openSheet struct {
	record          *sheetRecord
	stream          sheetSink
	merges          mergeList
	sampleRows      [][]gridCell
	sampleIndexes   []int
	samplePacked    []packedShape
	sampleCells     int
	sampleChars     int
	sampling        bool
	pending         []byte
	fixedWidths     []float64
	fixedOverrides  []float64
	maxCharacters   float64
	rowWidths       []float64
	widthAware      bool
	columnOverrides []Column
	styledColumns   int
	protected       bool
	protection      string
	formats         *formatPlan
	maxRowHeight    float64
	autoFilter      bool
	headerRows      int
	columnCount     int
	columnLists     []columnList
	widths          []float64
	drawing         *drawingSheet
	comments        *commentSheet
	charts          []pendingChart
}

type columnList struct {
	formula  string
	firstRow int
	lastRow  int
}

type columnStyle struct {
	style Style
	index int
	known bool
}

type workbookState uint8

const (
	stateOpen workbookState = iota
	stateFinished
	stateAborted
)

type workbookOptions struct {
	sheetName       string
	layout          sheetLayout
	widthSampleRows int
	maxRows         int
	images          resolvedImageOptions
	maxZipBytes     int64
	maxEntryBytes   int64
	async           bool
	compression     Compression
	random          io.Reader
}

type workbook struct {
	target        io.Writer
	output        *bufio.Writer
	counter       *zipCounter
	archive       *zip.Writer
	images        *imageStore
	drawingSheets int
	drawingCount  int
	chartCount    int
	sealed        *encryptedSink

	commentCount        int
	commentUnits        int
	commentSheets       int
	sharedRelationships int
	nextShapeBlock      int

	drawingMu       sync.Mutex
	drawingFolder   string
	drawingsStopped bool

	directory     int64
	entryLimit    int64
	fast          bool
	fastEnabled   bool
	normalFlate   flateCache
	fastFlate     flateCache
	styles        *styleRegistry
	tabs          []*sheetRecord
	options       workbookOptions
	sheet         *openSheet
	createdSheets int
	totalRows     int
	stopCheck     func() error
	stopRequest   *atomic.Bool
	state         workbookState
	failure       error
	columnStyles  []columnStyle
	hasFormulas   bool
	numbers       rowNumbers
	rowText       []byte
	columnNames   [][]byte
	hashes        protectionHashes
	formatCount   int
	hasRunSizes   bool
}

type packedShape struct {
	columns []int
	width   int
}

type numberSpan struct {
	start, end int
}

type rowNumbers struct {
	text  []byte
	spans []numberSpan
}

func (n *rowNumbers) reset(columns int) {
	n.text = n.text[:0]
	n.spans = n.spans[:0]
	for range columns {
		n.spans = append(n.spans, numberSpan{})
	}
}

func (n *rowNumbers) resetPacked(shape packedShape) {
	n.text = n.text[:0]
	n.spans = slices.Grow(n.spans[:0], shape.width)[:shape.width]
	for _, columnIndex := range shape.columns {
		n.spans[columnIndex] = numberSpan{}
	}
}

func (n *rowNumbers) format(columnIndex int, number float64) []byte {
	start := len(n.text)
	n.text = appendJSNumber(n.text, number)
	n.spans[columnIndex] = numberSpan{start, len(n.text)}
	return n.text[start:]
}

func (n *rowNumbers) lookup(columnIndex int) ([]byte, bool) {
	if columnIndex >= len(n.spans) || n.spans[columnIndex].end == 0 {
		return nil, false
	}
	span := n.spans[columnIndex]
	return n.text[span.start:span.end], true
}

func (w *workbook) columnName(columnIndex int) []byte {
	for len(w.columnNames) <= columnIndex {
		w.columnNames = append(w.columnNames, appendColumnName(nil, len(w.columnNames)))
	}
	return w.columnNames[columnIndex]
}

func newWorkbook(output io.Writer, options workbookOptions) *workbook {
	buffered := bufio.NewWriterSize(output, outputBufferSize)
	zipLimit := int64(maxZip32Bytes)
	if options.maxZipBytes > 0 {
		zipLimit = min(options.maxZipBytes, maxZip32Bytes)
	}
	entryLimit := int64(maxZip32Bytes)
	if options.maxEntryBytes > 0 {
		entryLimit = min(options.maxEntryBytes, maxZip32Bytes)
	}
	book := &workbook{
		target:     output,
		output:     buffered,
		styles:     newStyleRegistry(),
		options:    options,
		directory:  zipEndRecordBytes,
		entryLimit: entryLimit,

		nextShapeBlock: 1,
	}
	book.sealed, _ = output.(*encryptedSink)
	book.normalFlate.level = zipDefaultLevel
	book.fastFlate.level = flate.BestSpeed
	book.counter = &zipCounter{target: buffered, limit: zipLimit, reserved: &book.directory}
	book.archive = zip.NewWriter(book.counter)
	return book
}

func (w *workbook) rowCount() int {
	if w.sheet == nil {
		return 0
	}
	return w.sheet.record.rows
}

func (w *workbook) remainingRows() int {
	return w.options.maxRows - w.rowCount()
}

func validateSheetName(name string) error {
	length := utf16Length(name)
	invalid := length == 0 ||
		length > maxSheetNameLength ||
		strings.ContainsAny(name, invalidSheetNameRunes) ||
		strings.HasPrefix(name, "'") ||
		strings.HasSuffix(name, "'") ||
		strings.ToLower(name) == "history"
	if invalid {
		return fmt.Errorf(`xlsx: sheet name %q is not valid. Use 1 to 31 characters, without [ ] : * ? / \, without ' at the start or the end, and not "History"`, name)
	}
	if hasInvalidXMLCharacter(name) {
		return errors.New("xlsx: the sheet name is not valid. It has a control character, a lone surrogate, U+FFFE or U+FFFF, which XML cannot hold. Remove the character")
	}
	return nil
}

func (w *workbook) assertOpen() error {
	switch w.state {
	case stateFinished:
		return errors.New("xlsx: the writer is finished")
	case stateAborted:
		return errors.New("xlsx: the writer is aborted")
	}
	return nil
}

func (w *workbook) startSheet(name string, position int, layout sheetLayout) error {
	if err := w.assertOpen(); err != nil {
		return err
	}
	if err := validateSheetName(name); err != nil {
		return err
	}
	if len(w.tabs) >= maxSheets {
		return newWorkbookLimitError(fmt.Sprintf("The workbook has more than %d sheets. The reader of this library cannot open such a file.", maxSheets))
	}
	lowerCaseName := strings.ToLower(name)
	for _, tab := range w.tabs {
		if strings.ToLower(tab.name) == lowerCaseName {
			return fmt.Errorf("xlsx: a sheet with the name %q already exists", tab.name)
		}
	}
	if position < 0 {
		return fmt.Errorf("xlsx: the sheet position must be 0 or more. The position is %d", position)
	}
	if err := validateSheetLayout(layout); err != nil {
		return err
	}
	if err := w.countFormats(layout.formats); err != nil {
		return err
	}
	if err := w.closeSheet(); err != nil {
		return err
	}
	return w.openNewSheet(name, min(position, len(w.tabs)), layout)
}

func (w *workbook) openNewSheet(name string, position int, layout sheetLayout) error {
	protection := ""
	if layout.protection != nil {
		element, err := layout.protection.element(&w.hashes, w.options.random)
		if err != nil {
			return err
		}
		protection = element
	}
	w.createdSheets++
	record := &sheetRecord{name: strings.Clone(name), sheetID: w.createdSheets, state: SheetVisible}
	if layout.state != "" {
		record.state = layout.state
	}
	w.tabs = append(w.tabs, nil)
	copy(w.tabs[position+1:], w.tabs[position:])
	w.tabs[position] = record

	if err := w.checkSheetEntryBudget(); err != nil {
		return err
	}
	entry, err := w.createEntry("xl/"+sheetTarget(record.sheetID), false)
	if err != nil {
		return err
	}
	var stream sheetSink
	var pending []byte
	if w.options.async {
		stream, pending = startAsyncWriter(entry, pendingFlushLength+outputBufferSize)
	} else {
		stream, pending = startSyncWriter(entry, pendingFlushLength+outputBufferSize)
	}
	fixedWidths := fixedColumnWidths(layout)
	immediateWidths := fixedWidths
	var fixedOverrides []float64
	if layout.autoWidth == AutoWidthOn && fixedWidths != nil {
		immediateWidths = nil
		fixedOverrides = fixedWidths
	} else if fixedWidths == nil && layout.autoWidth == AutoWidthOff {
		immediateWidths = []float64{}
	}
	maxCharacters := float64(maxColumnCharacters)
	if layout.maxColumnWidth != 0 {
		maxCharacters = layout.maxColumnWidth
	}
	sheet := &openSheet{
		record:          record,
		stream:          stream,
		pending:         pending,
		sampling:        true,
		fixedWidths:     immediateWidths,
		fixedOverrides:  fixedOverrides,
		maxCharacters:   maxCharacters,
		widthAware:      fixedWidths != nil || layout.columns != nil,
		columnOverrides: columnStyleOverrides(layout.columns),
		maxRowHeight:    layout.maxRowHeight,
		autoFilter:      layout.autoFilter,
		protected:       layout.protection != nil,
		protection:      protection,
		formats:         layout.formats,
	}
	sheet.styledColumns = len(sheet.columnOverrides)
	if sheet.protected {
		sheet.columnOverrides = layout.columns
		sheet.styledColumns = maxColumns
	}
	if sheet.maxRowHeight == 0 {
		sheet.maxRowHeight = maxRowHeight
	}
	w.sheet = sheet
	w.append(xmlDeclaration + `<worksheet xmlns="` + spreadsheetNamespace + `" xmlns:r="` + relationshipNamespace + `">`)
	if layout.freezeRows > 0 {
		w.append(frozenPaneXML(layout.freezeRows))
	}
	if immediateWidths != nil {
		return w.startSheetData(sheet)
	}
	return nil
}

func (w *workbook) markHeaderRows() {
	if w.sheet != nil {
		w.sheet.headerRows = w.sheet.record.rows
		w.sheet.record.headerRows = w.sheet.record.rows
	}
}

func sheetTarget(sheetID int) string {
	return "worksheets/sheet" + strconv.Itoa(sheetID) + ".xml"
}

func (w *workbook) assertCanWrite(additionalRows int) error {
	rows := w.rowCount() + additionalRows
	if rows > w.options.maxRows {
		return &SheetRowLimitError{Limit: w.options.maxRows, Rows: rows}
	}
	return nil
}

func (w *workbook) openSheetForWrite() (*openSheet, error) {
	if err := w.assertOpen(); err != nil {
		return nil, err
	}
	if w.sheet == nil {
		if err := w.startSheet(w.options.sheetName, len(w.tabs), w.options.layout); err != nil {
			return nil, err
		}
	}
	return w.sheet, nil
}

func (w *workbook) writeRow(cells []gridCell) error {
	sheet, err := w.startRow()
	if err != nil {
		return err
	}
	if sheet.sampling {
		return w.sampleRow(sheet, cells, packedShape{width: len(cells)})
	}
	return w.appendRow(cells, sheet.record.rows-1)
}

func (w *workbook) writePackedRow(cells []gridCell, shape packedShape) error {
	sheet, err := w.startRow()
	if err != nil {
		return err
	}
	if sheet.sampling {
		shape.columns = append(make([]int, 0, len(cells)), shape.columns...)
		return w.sampleRow(sheet, cells, shape)
	}
	return w.appendPackedRow(cells, sheet.record.rows-1, shape)
}

func (w *workbook) startRow() (*openSheet, error) {
	sheet, err := w.openSheetForWrite()
	if err != nil {
		return nil, err
	}
	if err := w.assertCanWrite(1); err != nil {
		return nil, err
	}
	sheet.record.rows++
	w.totalRows++
	return sheet, nil
}

func (w *workbook) sampleRow(sheet *openSheet, cells []gridCell, shape packedShape) error {
	sheet.sampleRows = append(sheet.sampleRows, slices.Clone(cells))
	sheet.sampleIndexes = append(sheet.sampleIndexes, sheet.record.rows-1)
	sheet.samplePacked = append(sheet.samplePacked, shape)
	sheet.sampleCells += shape.width
	sheet.sampleChars += sampleCharacters(cells)
	if len(sheet.sampleRows) >= w.options.widthSampleRows || sheet.sampleCells >= widthSampleCells || sheet.sampleChars >= widthSampleChars {
		return w.startSheetData(sheet)
	}
	return nil
}

func (w *workbook) skipRows(count int) error {
	sheet, err := w.openSheetForWrite()
	if err != nil {
		return err
	}
	if err := w.assertCanWrite(count); err != nil {
		return err
	}
	sheet.record.rows += count
	w.totalRows += count
	return nil
}

func (w *workbook) addMerge(firstRow, firstColumn, lastRow, lastColumn int) error {
	if w.sheet == nil {
		return nil
	}
	return w.sheet.merges.add(firstRow, firstColumn, lastRow, lastColumn)
}

func (w *workbook) finish() (result Result, failure error) {
	defer func() {
		disposeErr := errors.Join(w.disposeImages(), w.sealed.dispose())
		if failure != nil {
			return
		}
		if disposeErr != nil {
			result, failure = Result{}, disposeErr
			return
		}
		w.state = stateFinished
	}()
	return w.finishWorkbook()
}

func (w *workbook) finishWorkbook() (Result, error) {
	if _, err := w.openSheetForWrite(); err != nil {
		return Result{}, err
	}
	if err := w.closeSheet(); err != nil {
		return Result{}, err
	}
	mediaTypes, err := w.writeMedia()
	if err != nil {
		return Result{}, err
	}
	if err := w.addPart("xl/styles.xml", w.styles.xml()); err != nil {
		return Result{}, err
	}
	parts, err := workbookParts(w.tabs, w.hasFormulas, mediaTypes, w.chartCount)
	if err != nil {
		return Result{}, err
	}
	for _, part := range parts {
		if err := w.addPart(part.path, []byte(part.content)); err != nil {
			return Result{}, err
		}
	}
	w.counter.ending = true
	if err := w.archive.Close(); err != nil {
		return Result{}, err
	}
	if err := w.output.Flush(); err != nil {
		return Result{}, err
	}
	if w.sealed != nil {
		if err := w.sealed.seal(w.stopCheck); err != nil {
			return Result{}, err
		}
	}
	return w.result(), nil
}

func (w *workbook) result() Result {
	sheets := make([]SheetSummary, 0, len(w.tabs))
	for _, tab := range w.tabs {
		sheets = append(sheets, SheetSummary{Name: tab.name, Rows: tab.rows})
	}
	result := Result{Rows: w.totalRows, Sheets: sheets}
	if w.images != nil {
		result.Images = w.images.placements
		result.SkippedImages = w.images.skipped
	}
	return result
}

func (w *workbook) abort(cause error) error {
	if w.state != stateOpen {
		return nil
	}
	w.state = stateAborted
	if w.images != nil {
		w.images.cancel()
	}
	disposeErr := w.disposeImages()
	sheet := w.sheet
	closer, closable := w.target.(errorCloser)
	var closeErr error
	if closable {
		if cause == nil {
			cause = ErrExportStopped
		}
		closeErr = closer.CloseWithError(cause)
	}
	var streamErr error
	if sheet != nil && sheet.stream != nil {
		streamErr = sheet.stream.finish(nil)
		sheet.stream, sheet.pending = nil, nil
	}
	if sheet != nil {
		sheet.sampleRows, sheet.sampleIndexes, sheet.samplePacked = nil, nil, nil
	}
	disposeErr = errors.Join(disposeErr, w.sealed.dispose())
	if closable {
		return errors.Join(closeErr, disposeErr)
	}
	return errors.Join(streamErr, disposeErr)
}

func (w *workbook) addPart(path string, content []byte) error {
	entry, err := w.createEntry(path, false)
	if err != nil {
		return err
	}
	_, err = entry.Write(content)
	return err
}

func (w *workbook) closeSheet() (failure error) {
	sheet := w.sheet
	if sheet == nil {
		return nil
	}
	defer func() {
		if sheet.drawing != nil {
			failure = errors.Join(failure, sheet.drawing.close())
		}
		if sheet.comments != nil {
			failure = errors.Join(failure, sheet.comments.close())
		}
	}()
	if sheet.sampling {
		if err := w.startSheetData(sheet); err != nil {
			return err
		}
	}
	drawing := sheet.drawing
	w.append("</sheetData>")
	w.append(sheet.protection)
	w.appendAutoFilter(sheet)
	w.appendMerges(sheet)
	w.appendConditionalFormats(sheet)
	w.appendDataValidations(sheet)
	w.append(pageMarginsElement)
	if drawing != nil {
		w.append(drawingElement)
	}
	comments := sheet.comments
	if comments != nil {
		if err := w.finishComments(sheet); err != nil {
			return err
		}
	}
	w.append(sheetEnd)
	if sheet.stream != nil {
		w.failure = sheet.stream.finish(sheet.pending)
		sheet.stream = nil
	}
	w.sheet = nil
	if w.failure != nil {
		return w.failure
	}
	if drawing != nil {
		if err := w.writeDrawing(sheet.record, drawing); err != nil {
			return err
		}
		if err := w.writeCharts(sheet.charts); err != nil {
			return err
		}
	}
	if !sheet.record.hasComments {
		return nil
	}
	return w.writeComments(sheet.record, comments)
}

func (w *workbook) appendAutoFilter(sheet *openSheet) {
	rows := sheet.record.rows
	if !sheet.autoFilter || rows == 0 || sheet.columnCount == 0 {
		return
	}
	firstRow := strconv.Itoa(min(max(sheet.headerRows, 1), rows))
	lastRow := strconv.Itoa(rows)
	lastColumn := string(appendColumnName(nil, sheet.columnCount-1))
	w.append(`<autoFilter ref="A` + firstRow + `:` + lastColumn + lastRow + `"/>`)
	sheet.record.filterRange = "$A$" + firstRow + ":$" + lastColumn + "$" + lastRow
}

func (w *workbook) appendMerges(sheet *openSheet) {
	if sheet.merges.length() == 0 {
		return
	}
	sheet.pending = append(sheet.pending, `<mergeCells count="`...)
	sheet.pending = strconv.AppendInt(sheet.pending, int64(sheet.merges.length()), 10)
	sheet.pending = append(sheet.pending, `">`...)
	for index := 0; index < sheet.merges.length(); index++ {
		sheet.pending = append(sheet.pending, `<mergeCell ref="`...)
		sheet.pending = sheet.merges.appendReference(sheet.pending, index)
		sheet.pending = append(sheet.pending, `"/>`...)
		w.flushWhenFull(sheet)
	}
	sheet.pending = append(sheet.pending, "</mergeCells>"...)
}

func (w *workbook) appendDataValidations(sheet *openSheet) {
	lastRow := sheet.record.rows
	count := 0
	for _, list := range sheet.columnLists {
		if list.formula != "" && max(list.firstRow, sheet.headerRows+1) <= list.rangeEnd(lastRow) {
			count++
		}
	}
	if count == 0 {
		return
	}
	sheet.pending = append(sheet.pending, `<dataValidations count="`...)
	sheet.pending = strconv.AppendInt(sheet.pending, int64(count), 10)
	sheet.pending = append(sheet.pending, `">`...)
	for index, list := range sheet.columnLists {
		firstRow := max(list.firstRow, sheet.headerRows+1)
		rangeEnd := list.rangeEnd(lastRow)
		if list.formula == "" || firstRow > rangeEnd {
			continue
		}
		sheet.pending = append(sheet.pending, `<dataValidation type="list" allowBlank="1" showErrorMessage="1" sqref="`...)
		sheet.pending = appendColumnName(sheet.pending, index)
		sheet.pending = strconv.AppendInt(sheet.pending, int64(firstRow), 10)
		sheet.pending = append(sheet.pending, ':')
		sheet.pending = appendColumnName(sheet.pending, index)
		sheet.pending = strconv.AppendInt(sheet.pending, int64(rangeEnd), 10)
		sheet.pending = append(sheet.pending, `"><formula1>`...)
		sheet.pending = appendExcelText(sheet.pending, list.formula)
		sheet.pending = append(sheet.pending, `</formula1></dataValidation>`...)
		w.flushWhenFull(sheet)
	}
	sheet.pending = append(sheet.pending, "</dataValidations>"...)
}

func (w *workbook) startSheetData(sheet *openSheet) error {
	rows := sheet.sampleRows
	indexes := sheet.sampleIndexes
	shapes := sheet.samplePacked
	sheet.sampleRows = nil
	sheet.samplePacked = nil
	sheet.sampleIndexes = nil
	sheet.sampleCells = 0
	sheet.sampleChars = 0
	sheet.sampling = false

	widths := sheet.fixedWidths
	if widths == nil {
		widths = mergedWidths(columnWidths(rows, shapes, sheet.maxCharacters), sheet.fixedOverrides)
	}
	sheet.widths = widths
	if sheet.widthAware {
		sheet.rowWidths = widths
	}
	hasWidth := false
	for _, width := range widths {
		if width != 0 {
			hasWidth = true
		}
	}
	if hasWidth {
		sheet.pending = append(sheet.pending, "<cols>"...)
		for index, width := range widths {
			if width == 0 {
				continue
			}
			sheet.pending = append(sheet.pending, `<col min="`...)
			sheet.pending = strconv.AppendInt(sheet.pending, int64(index+1), 10)
			sheet.pending = append(sheet.pending, `" max="`...)
			sheet.pending = strconv.AppendInt(sheet.pending, int64(index+1), 10)
			sheet.pending = append(sheet.pending, `" width="`...)
			sheet.pending = appendJSNumber(sheet.pending, width)
			sheet.pending = append(sheet.pending, `" customWidth="1"/>`...)
		}
		sheet.pending = append(sheet.pending, "</cols>"...)
	}
	sheet.pending = append(sheet.pending, "<sheetData>"...)
	for index, row := range rows {
		var err error
		if shapes[index].columns == nil {
			err = w.appendRow(row, indexes[index])
		} else {
			err = w.appendPackedRow(row, indexes[index], shapes[index])
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func sampleCharacters(cells []gridCell) int {
	characters := 0
	for index := range cells {
		cell := &cells[index]
		if cell.kind == kindText {
			characters += utf16Length(cell.text)
		}
		if cell.formula != "" {
			characters += utf16Length(cell.formula)
		}
		if cell.extra != nil {
			characters += len(cell.extra.runs) * sampleCharactersPerRun
			if cell.extra.comment != nil {
				characters += cell.extra.comment.units
			}
		}
	}
	return characters
}

func (w *workbook) appendPackedRow(cells []gridCell, rowIndex int, shape packedShape) error {
	sheet := w.sheet
	sheet.columnCount = max(sheet.columnCount, shape.width)
	w.numbers.resetPacked(shape)
	height := packedRowHeight(sheet, cells, shape.columns, &w.numbers)
	w.rowText = strconv.AppendInt(w.rowText[:0], int64(rowIndex+1), 10)
	xml := sheet.pending
	xml = append(xml, `<row r="`...)
	xml = append(xml, w.rowText...)
	xml = append(xml, `" ht="`...)
	xml = appendJSNumber(xml, height)
	xml = append(xml, `" customHeight="1">`...)
	for index := range cells {
		var err error
		xml, err = w.appendCell(xml, &cells[index], rowIndex, shape.columns[index])
		if err != nil {
			return err
		}
		if len(xml) >= rowPieceLength {
			sheet.pending = xml
			w.flushPending()
			if w.failure != nil {
				return w.failure
			}
			xml = sheet.pending
		}
	}
	sheet.pending = append(xml, "</row>"...)
	w.flushWhenFull(sheet)
	return w.failure
}

func (w *workbook) measureRunSizes() {
	w.hasRunSizes = true
}

func (w *workbook) appendRow(cells []gridCell, rowIndex int) error {
	sheet := w.sheet
	sheet.columnCount = max(sheet.columnCount, len(cells))
	w.numbers.reset(len(cells))
	var height float64
	if sheet.widthAware {
		height = rowHeightForWidths(cells, sheet.rowWidths, sheet.columnOverrides, sheet.maxRowHeight, &w.numbers)
	} else {
		height = rowHeight(cells, sheet.maxRowHeight, &w.numbers)
	}
	if w.hasRunSizes {
		height = max(height, largeRunRowHeight(sheet, cells))
	}
	w.rowText = strconv.AppendInt(w.rowText[:0], int64(rowIndex+1), 10)
	hasImages := w.images != nil && rowHasPlacedImages(cells)
	if hasImages {
		height = min(max(height, w.imageRowHeight(sheet, cells)), sheet.maxRowHeight)
	}
	xml := sheet.pending
	xml = append(xml, `<row r="`...)
	xml = strconv.AppendInt(xml, int64(rowIndex+1), 10)
	xml = append(xml, `" ht="`...)
	xml = appendJSNumber(xml, height)
	xml = append(xml, `" customHeight="1">`...)
	for columnIndex := range cells {
		var err error
		if cells[columnIndex].extra == nil {
			xml, err = w.appendCell(xml, &cells[columnIndex], rowIndex, columnIndex)
		} else {
			xml, err = w.appendExtraCell(xml, &cells[columnIndex], rowIndex, columnIndex)
		}
		if err != nil {
			return err
		}
		if len(xml) >= rowPieceLength {
			sheet.pending = xml
			w.flushPending()
			if w.failure != nil {
				return w.failure
			}
			xml = sheet.pending
		}
	}
	sheet.pending = append(xml, "</row>"...)
	w.flushWhenFull(sheet)
	if hasImages {
		if err := w.anchorRowImages(sheet, cells, rowIndex, height); err != nil {
			return err
		}
	}
	if sheet.comments != nil || rowIndex >= firstTailRow {
		if err := w.commentsOf(sheet).addRow(rowIndex, rowPixels(height)); err != nil {
			return err
		}
	}
	return w.failure
}

func (w *workbook) appendCell(xml []byte, cell *gridCell, rowIndex, columnIndex int) ([]byte, error) {
	styleIndex, err := w.prepareCell(cell, rowIndex, columnIndex)
	if err != nil {
		return xml, err
	}
	return appendCellXML(xml, w.columnName(columnIndex), w.rowText, styleIndex, cell, &w.numbers, columnIndex), nil
}

func (w *workbook) appendExtraCell(xml []byte, cell *gridCell, rowIndex, columnIndex int) ([]byte, error) {
	if cell.extra == omittedCellExtra {
		return xml, nil
	}
	if cell.extra.comment != nil {
		if err := w.addComment(cell.extra.comment, rowIndex, columnIndex); err != nil {
			return xml, err
		}
	}
	if cell.extra.runs == nil {
		return w.appendCell(xml, cell, rowIndex, columnIndex)
	}
	styleIndex, err := w.prepareCell(cell, rowIndex, columnIndex)
	if err != nil {
		return xml, err
	}
	font := cellRunFont(&cell.style)
	return appendRichCell(xml, "", w.columnName(columnIndex), w.rowText, styleIndex, cell.text, cell.extra.runs, &font), nil
}

func (w *workbook) prepareCell(cell *gridCell, rowIndex, columnIndex int) (int, error) {
	var styleIndex int
	var err error
	if columnIndex < w.sheet.styledColumns {
		styleIndex, err = w.columnStyleIndex(&cell.style, columnIndex)
	} else {
		styleIndex, err = w.styleIndex(&cell.style, columnIndex)
	}
	if err != nil {
		return 0, err
	}
	if cell.listFormula != "" {
		w.sheet.setColumnList(columnIndex, cell.listFormula, rowIndex+2, cell.listLastRow)
	}
	if cell.formula != "" {
		w.hasFormulas = true
	}
	return styleIndex, nil
}

func (w *workbook) columnStyleIndex(style *Style, columnIndex int) (int, error) {
	if w.sheet.protected {
		return w.protectedStyleIndex(style, columnIndex)
	}
	if _, err := w.styles.indexOf(*style); err != nil {
		return 0, err
	}
	overridden := applyColumnStyle(*style, w.sheet.columnOverrides, columnIndex)
	return w.styleIndex(&overridden, columnIndex)
}

func appendCellXML(xml []byte, column, row []byte, styleIndex int, cell *gridCell, numbers *rowNumbers, columnIndex int) []byte {
	xml = append(xml, `<c r="`...)
	xml = append(xml, column...)
	xml = append(xml, row...)
	xml = append(xml, `" s="`...)
	xml = strconv.AppendInt(xml, int64(styleIndex), 10)
	if cell.formula != "" {
		return appendFormulaCell(xml, cell)
	}
	switch {
	case cell.kind == kindEmpty:
		return append(xml, `"/>`...)
	case cell.kind == kindNumber && !math.IsNaN(cell.number) && !math.IsInf(cell.number, 0):
		xml = append(xml, `"><v>`...)
		if text, found := numbers.lookup(columnIndex); found {
			xml = append(xml, text...)
		} else {
			xml = appendJSNumber(xml, cell.number)
		}
		return append(xml, "</v></c>"...)
	case cell.kind == kindBoolean:
		return appendBooleanValue(xml, cell.flag)
	}
	xml = append(xml, `" t="inlineStr"><is><t`...)
	xml = appendCellText(xml, truncateUTF16(cellDisplayText(cell), maxCellTextLength))
	return append(xml, "</t></is></c>"...)
}

type cellTags struct {
	cStart, cEnd, fStart, fEnd, vStart, vEnd, isStart, isEnd, tStart, tEnd string
}

func newCellTags(prefix string) *cellTags {
	name := prefix + ":"
	return &cellTags{
		cStart: "<" + name + "c", cEnd: "</" + name + "c>", fStart: "<" + name + "f", fEnd: "</" + name + "f>",
		vStart: "<" + name + "v", vEnd: "</" + name + "v>", isStart: "<" + name + "is>", isEnd: "</" + name + "is>",
		tStart: "<" + name + "t", tEnd: "</" + name + "t>",
	}
}

func appendPrefixedCellXML(xml []byte, tags *cellTags, column, row []byte, styleIndex int, cell *gridCell, numbers *rowNumbers, columnIndex int) []byte {
	xml = append(xml, tags.cStart...)
	xml = append(xml, ` r="`...)
	xml = append(xml, column...)
	xml = append(xml, row...)
	xml = append(xml, `" s="`...)
	xml = strconv.AppendInt(xml, int64(styleIndex), 10)
	if cell.formula != "" {
		return appendPrefixedFormulaCell(xml, tags, cell)
	}
	switch {
	case cell.kind == kindEmpty:
		return append(xml, `"/>`...)
	case cell.kind == kindNumber && !math.IsNaN(cell.number) && !math.IsInf(cell.number, 0):
		xml = append(xml, `">`...)
		xml = append(xml, tags.vStart...)
		xml = append(xml, '>')
		if text, found := numbers.lookup(columnIndex); found {
			xml = append(xml, text...)
		} else {
			xml = appendJSNumber(xml, cell.number)
		}
		xml = append(xml, tags.vEnd...)
		return append(xml, tags.cEnd...)
	case cell.kind == kindBoolean:
		xml = append(xml, `" t="b">`...)
		xml = append(xml, tags.vStart...)
		xml = append(xml, '>')
		if cell.flag {
			xml = append(xml, '1')
		} else {
			xml = append(xml, '0')
		}
		xml = append(xml, tags.vEnd...)
		return append(xml, tags.cEnd...)
	}
	xml = append(xml, `" t="inlineStr">`...)
	xml = append(xml, tags.isStart...)
	xml = append(xml, tags.tStart...)
	xml = appendCellText(xml, truncateUTF16(cellDisplayText(cell), maxCellTextLength))
	xml = append(xml, tags.tEnd...)
	xml = append(xml, tags.isEnd...)
	return append(xml, tags.cEnd...)
}

func appendPrefixedFormulaCell(xml []byte, tags *cellTags, cell *gridCell) []byte {
	valueTag := `">`
	switch cell.kind {
	case kindBoolean:
		valueTag = `" t="b">`
	case kindText:
		valueTag = `" t="str">`
		if cell.array != nil && cell.array.errorResult {
			valueTag = `" t="e">`
		}
	}
	xml = append(xml, valueTag...)
	xml = append(xml, tags.fStart...)
	if cell.array != nil && cell.array.rangeText != "" {
		xml = append(xml, ` t="array" ref="`...)
		xml = append(xml, cell.array.rangeText...)
		xml = append(xml, `">`...)
	} else {
		xml = append(xml, '>')
	}
	xml = appendExcelText(xml, cell.formula)
	xml = append(xml, tags.fEnd...)
	switch {
	case cell.kind == kindNumber && !math.IsNaN(cell.number) && !math.IsInf(cell.number, 0):
		xml = append(xml, tags.vStart...)
		xml = append(xml, '>')
		xml = appendJSNumber(xml, cell.number)
		xml = append(xml, tags.vEnd...)
	case cell.kind == kindBoolean:
		xml = append(xml, tags.vStart...)
		if cell.flag {
			xml = append(xml, ">1"...)
		} else {
			xml = append(xml, ">0"...)
		}
		xml = append(xml, tags.vEnd...)
	case cell.kind == kindText:
		xml = append(xml, tags.vStart...)
		xml = append(xml, '>')
		xml = appendExcelText(xml, truncateUTF16(cell.text, maxCellTextLength))
		xml = append(xml, tags.vEnd...)
	}
	return append(xml, tags.cEnd...)
}

func (s *openSheet) setColumnList(columnIndex int, formula string, firstRow, lastRow int) {
	for len(s.columnLists) <= columnIndex {
		s.columnLists = append(s.columnLists, columnList{})
	}
	s.columnLists[columnIndex] = columnList{formula: formula, firstRow: firstRow, lastRow: lastRow}
}

func appendFormulaCell(xml []byte, cell *gridCell) []byte {
	valueTag := ""
	switch cell.kind {
	case kindBoolean:
		valueTag = `" t="b">`
	case kindText:
		valueTag = `" t="str">`
		if cell.array != nil && cell.array.errorResult {
			valueTag = `" t="e">`
		}
	default:
		valueTag = `">`
	}
	xml = append(xml, valueTag...)
	if cell.array != nil && cell.array.rangeText != "" {
		xml = append(xml, `<f t="array" ref="`...)
		xml = append(xml, cell.array.rangeText...)
		xml = append(xml, `">`...)
	} else {
		xml = append(xml, "<f>"...)
	}
	xml = appendExcelText(xml, cell.formula)
	xml = append(xml, "</f>"...)
	switch {
	case cell.kind == kindNumber && !math.IsNaN(cell.number) && !math.IsInf(cell.number, 0):
		xml = append(xml, "<v>"...)
		xml = appendJSNumber(xml, cell.number)
		xml = append(xml, "</v>"...)
	case cell.kind == kindBoolean:
		if cell.flag {
			xml = append(xml, "<v>1</v>"...)
		} else {
			xml = append(xml, "<v>0</v>"...)
		}
	case cell.kind == kindText:
		xml = append(xml, "<v>"...)
		xml = appendExcelText(xml, truncateUTF16(cell.text, maxCellTextLength))
		xml = append(xml, "</v>"...)
	}
	return append(xml, "</c>"...)
}

func (w *workbook) styleIndex(style *Style, columnIndex int) (int, error) {
	for len(w.columnStyles) <= columnIndex {
		w.columnStyles = append(w.columnStyles, columnStyle{})
	}
	cached := &w.columnStyles[columnIndex]
	if cached.known && cached.style == *style {
		return cached.index, nil
	}
	index, err := w.styles.indexOf(*style)
	if err != nil {
		return 0, err
	}
	*cached = columnStyle{style: *style, index: index, known: true}
	return index, nil
}

func appendBooleanValue(xml []byte, flag bool) []byte {
	if flag {
		return append(xml, `" t="b"><v>1</v></c>`...)
	}
	return append(xml, `" t="b"><v>0</v></c>`...)
}

func cellDisplayText(cell *gridCell) string {
	switch cell.kind {
	case kindNumber:
		return jsNumberText(cell.number)
	case kindBoolean:
		return strconv.FormatBool(cell.flag)
	}
	return cell.text
}

func (w *workbook) append(xml string) {
	w.sheet.pending = append(w.sheet.pending, xml...)
	w.flushWhenFull(w.sheet)
}

func (w *workbook) flushWhenFull(sheet *openSheet) {
	if len(sheet.pending) >= pendingFlushLength {
		w.flushPending()
	}
}

func (w *workbook) flushPending() {
	sheet := w.sheet
	if sheet.stream == nil {
		sheet.pending = sheet.pending[:0]
		return
	}
	sheet.pending = sheet.stream.send(sheet.pending)
	if sheet.stream.hasFailed() {
		w.failure = sheet.stream.finish(nil)
		sheet.stream = nil
	}
}

func displayLength(cell *gridCell, numbers *rowNumbers, columnIndex int) int {
	switch cell.kind {
	case kindEmpty:
		return 0
	case kindText:
		return utf16Length(cell.text)
	case kindBoolean:
		return len(strconv.FormatBool(cell.flag))
	}
	var length int
	if numbers != nil {
		length = len(numbers.format(columnIndex, cell.number))
	} else {
		var scratch [32]byte
		length = len(appendJSNumber(scratch[:0], cell.number))
	}
	if cell.style.NumberFormat != "" {
		return max(length, utf16Length(cell.style.NumberFormat))
	}
	return length
}

func rowHeight(cells []gridCell, limit float64, numbers *rowNumbers) float64 {
	height := float64(minRowHeight)
	for index := range cells {
		length := displayLength(&cells[index], numbers, index)
		if length == 0 {
			continue
		}
		height = max(height, unsizedCellHeight(&cells[index], length))
	}
	return min(height, limit)
}

func unsizedCellHeight(cell *gridCell, length int) float64 {
	lineHeight := fontSizeOf(&cell.style) * lineHeightFactor
	if cell.style.Wrap == WrapOff {
		return lineHeight
	}
	if cell.kind == kindText && strings.IndexByte(cell.text, '\n') >= 0 {
		return lineFeedHeight(cell, charactersPerLine)
	}
	return max(1, math.Ceil(float64(length)/charactersPerLine)) * lineHeight
}

func sizedCellHeight(cell *gridCell, widths []float64, columns []Column, columnIndex int) float64 {
	lineHeight := fontSizeOf(&cell.style) * lineHeightFactor
	if cell.kind != kindText || !cellWraps(cell, columns, columnIndex) {
		return lineHeight
	}
	width := defaultColumnWidth
	if columnIndex < len(widths) && widths[columnIndex] != 0 {
		width = widths[columnIndex]
	}
	charactersInLine := math.Max(1, math.Floor(width))
	if strings.IndexByte(cell.text, '\n') >= 0 {
		return lineFeedHeight(cell, charactersInLine)
	}
	return wrappedLineCount(cell.text, charactersInLine) * lineHeight
}

func lineFeedHeight(cell *gridCell, charactersInLine float64) float64 {
	return wrappedLineCount(cell.text, charactersInLine) * fontSizeOf(&cell.style) * lineFeedHeightFactor
}

func wrappedLineCount(text string, charactersPerLine float64) float64 {
	lines := 0.0
	for {
		line, rest, found := strings.Cut(text, "\n")
		lines += math.Max(1, math.Ceil(float64(utf16Length(line))/charactersPerLine))
		if !found {
			return lines
		}
		text = rest
	}
}

func cellWraps(cell *gridCell, columns []Column, columnIndex int) bool {
	if cell.style.Wrap != WrapDefault {
		return cell.style.Wrap == WrapOn
	}
	if columnIndex < len(columns) && columns[columnIndex].Wrap != WrapDefault {
		return columns[columnIndex].Wrap == WrapOn
	}
	return true
}

func rowHeightForWidths(cells []gridCell, widths []float64, columns []Column, limit float64, numbers *rowNumbers) float64 {
	height := float64(minRowHeight)
	for columnIndex := range cells {
		cell := &cells[columnIndex]
		if displayLength(cell, numbers, columnIndex) == 0 {
			continue
		}
		height = math.Max(height, sizedCellHeight(cell, widths, columns, columnIndex))
		if height >= limit {
			return limit
		}
	}
	return math.Min(height, limit)
}

func packedRowHeight(sheet *openSheet, cells []gridCell, columns []int, numbers *rowNumbers) float64 {
	height := float64(minRowHeight)
	for index := range cells {
		cell := &cells[index]
		columnIndex := columns[index]
		length := displayLength(cell, numbers, columnIndex)
		if length == 0 {
			continue
		}
		if sheet.widthAware {
			height = max(height, sizedCellHeight(cell, sheet.rowWidths, sheet.columnOverrides, columnIndex))
		} else {
			height = max(height, unsizedCellHeight(cell, length))
		}
		if height >= sheet.maxRowHeight {
			return sheet.maxRowHeight
		}
	}
	return min(height, sheet.maxRowHeight)
}

func mergedWidths(calculated, fixed []float64) []float64 {
	if fixed == nil {
		return calculated
	}
	widths := make([]float64, max(len(calculated), len(fixed)))
	for index := range widths {
		if index < len(fixed) && fixed[index] != 0 {
			widths[index] = fixed[index]
		} else if index < len(calculated) {
			widths[index] = calculated[index]
		}
	}
	return widths
}

func columnWidths(rows [][]gridCell, shapes []packedShape, maxCharacters float64) []float64 {
	var longest []int
	var calculator widthCalculator
	for rowNumber, row := range rows {
		if shape := shapes[rowNumber]; shape.columns != nil {
			for len(longest) < shape.width {
				longest = append(longest, 0)
			}
			for index := range row {
				columnIndex := shape.columns[index]
				longest[columnIndex] = max(longest[columnIndex], calculator.cellWidth(&row[index]))
			}
			continue
		}
		for columnIndex := range row {
			for len(longest) <= columnIndex {
				longest = append(longest, 0)
			}
			if row[columnIndex].spanned {
				continue
			}
			length := calculator.cellWidth(&row[columnIndex])
			if image := row[columnIndex].image; image != nil && image.columns == 1 {
				length = max(length, (image.width+pixelsPerCharacter-1)/pixelsPerCharacter)
			}
			longest[columnIndex] = max(longest[columnIndex], length)
		}
	}
	widths := make([]float64, len(longest))
	for columnIndex, characters := range longest {
		clamped := math.Min(math.Max(float64(characters+2), math.Min(minColumnCharacters, maxCharacters)), maxCharacters)
		widths[columnIndex] = math.Floor((clamped*maxDigitWidth+5)/maxDigitWidth*256) / 256
	}
	return widths
}

type workbookPart struct {
	path    string
	content string
}

func filterDefinedNames(tabs []*sheetRecord) string {
	var names strings.Builder
	for index, tab := range tabs {
		if tab.filterRange == "" {
			continue
		}
		sheetName := "'" + strings.ReplaceAll(tab.name, "'", "''") + "'"
		names.WriteString(`<definedName name="_xlnm._FilterDatabase" localSheetId="` + strconv.Itoa(index) + `" hidden="1">` +
			escapeExcelText(sheetName) + "!" + tab.filterRange + "</definedName>")
	}
	if names.Len() == 0 {
		return ""
	}
	return "<definedNames>" + names.String() + "</definedNames>"
}

func firstVisibleTab(tabs []*sheetRecord) (int, error) {
	for index, tab := range tabs {
		if tab.state == SheetVisible {
			return index, nil
		}
	}
	return 0, fmt.Errorf(`xlsx: At least one sheet must be visible. The workbook has %d sheets, and all of them are "hidden" or "veryHidden".`, len(tabs))
}

func bookViewsXML(tabs []*sheetRecord) (string, error) {
	first, err := firstVisibleTab(tabs)
	if err != nil || first == 0 {
		return "", err
	}
	index := strconv.Itoa(first)
	return `<bookViews><workbookView firstSheet="` + index + `" activeTab="` + index + `"/></bookViews>`, nil
}

func workbookParts(tabs []*sheetRecord, hasFormulas bool, mediaTypes []imageType, chartCount int) ([]workbookPart, error) {
	bookViews, err := bookViewsXML(tabs)
	if err != nil {
		return nil, err
	}
	calculation := ""
	if hasFormulas {
		calculation = `<calcPr fullCalcOnLoad="1"/>`
	}
	var overrides, drawingOverrides, commentOverrides, mediaDefaults, sheetElements, relationships strings.Builder
	vmlDefault := ""
	for _, kind := range mediaTypes {
		mediaDefaults.WriteString(`<Default Extension="` + kind.extension() + `" ContentType="` + kind.contentType() + `"/>`)
	}
	for chart := 1; chart <= chartCount; chart++ {
		drawingOverrides.WriteString(`<Override PartName="/xl/charts/chart` + strconv.Itoa(chart) + `.xml" ContentType="` + chartContentType + `"/>`)
	}
	for _, tab := range tabs {
		target := sheetTarget(tab.sheetID)
		id := strconv.Itoa(tab.sheetID)
		overrides.WriteString(`<Override PartName="/xl/` + target + `" ContentType="` + worksheetContentType + `"/>`)
		if tab.drawingNumber != 0 {
			drawingOverrides.WriteString(`<Override PartName="/xl/drawings/drawing` + strconv.Itoa(tab.drawingNumber) + `.xml" ContentType="` + drawingContentType + `"/>`)
		}
		if tab.hasComments {
			vmlDefault = vmlContentDefault
			commentOverrides.WriteString(`<Override PartName="/xl/comments` + id + `.xml" ContentType="` + commentsContentType + `"/>`)
		}
		stateAttribute := ""
		if tab.state != SheetVisible {
			stateAttribute = ` state="` + string(tab.state) + `"`
		}
		sheetElements.WriteString(`<sheet name="` + escapeExcelText(tab.name) + `" sheetId="` + id + `"` + stateAttribute + ` r:id="rId` + id + `"/>`)
		relationships.WriteString(`<Relationship Id="rId` + id + `" Type="` + relationshipNamespace + `/worksheet" Target="` + target + `"/>`)
	}
	return []workbookPart{
		{"xl/workbook.xml", xmlDeclaration +
			`<workbook xmlns="` + spreadsheetNamespace + `" xmlns:r="` + relationshipNamespace + `">` +
			bookViews + "<sheets>" + sheetElements.String() + "</sheets>" + filterDefinedNames(tabs) + calculation + "</workbook>"},
		{"xl/_rels/workbook.xml.rels", xmlDeclaration +
			`<Relationships xmlns="` + packageRelationshipNS + `">` + relationships.String() +
			`<Relationship Id="rIdStyles" Type="` + relationshipNamespace + `/styles" Target="styles.xml"/></Relationships>`},
		{"_rels/.rels", xmlDeclaration +
			`<Relationships xmlns="` + packageRelationshipNS + `">` +
			`<Relationship Id="rId1" Type="` + relationshipNamespace + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"[Content_Types].xml", xmlDeclaration +
			`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			mediaDefaults.String() + vmlDefault +
			`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
			overrides.String() + drawingOverrides.String() + commentOverrides.String() +
			`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`},
	}, nil
}

func (l columnList) rangeEnd(lastRow int) int {
	if l.lastRow > 0 {
		return l.lastRow
	}
	return lastRow
}
