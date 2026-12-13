package xlsx

import (
	"archive/zip"
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
)

const (
	MaxRows                = 1048576
	defaultWidthSampleRows = 1000
	pendingFlushLength     = 64 * 1024
	outputBufferSize       = 64 * 1024
	minRowHeight           = 15
	maxRowHeight           = 409.5
	maxCellTextLength      = 32767
	charactersPerLine      = 30
	lineHeightFactor       = 1.2
	minColumnCharacters    = 10
	maxColumnCharacters    = 50
	maxDigitWidth          = 6
	maxSheetNameLength     = 31
	xmlDeclaration         = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`
	spreadsheetNamespace   = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	relationshipNamespace  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	packageRelationshipNS  = "http://schemas.openxmlformats.org/package/2006/relationships"
	worksheetContentType   = "application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"
	pageMarginsAndSheetEnd = `<pageMargins left="0.7" right="0.7" top="0.75" bottom="0.75" header="0.3" footer="0.3"/></worksheet>`
	invalidSheetNameRunes  = `[]:*?/\`
)

var ErrSheetRowLimit = errors.New("xlsx: sheet row limit")

var ErrExportStopped = errors.New("xlsx: the export stopped before it was complete")

const MaxColumnWidth = 255

type errorCloser interface {
	CloseWithError(err error) error
}

func validateColumnWidths(widths []float64) error {
	for index, width := range widths {
		if !(width > 0 && width <= MaxColumnWidth) {
			return fmt.Errorf("xlsx: column width %d must be more than 0 and not more than %d", index+1, MaxColumnWidth)
		}
	}
	return nil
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
	Rows   int
	Sheets []SheetSummary
}

type sheetRecord struct {
	name    string
	sheetID int
	rows    int
}

type mergeRange struct {
	firstRow, firstColumn, lastRow, lastColumn int
}

type openSheet struct {
	record     *sheetRecord
	stream     *asyncWriter
	merges     []mergeRange
	sampleRows [][]gridCell
	sampling   bool
	pending    []byte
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
	columnWidths    []float64
	widthSampleRows int
	maxRows         int
}

type workbook struct {
	target        io.Writer
	output        *bufio.Writer
	archive       *zip.Writer
	styles        *styleRegistry
	tabs          []*sheetRecord
	options       workbookOptions
	sheet         *openSheet
	createdSheets int
	totalRows     int
	state         workbookState
	failure       error
	columnStyles  []columnStyle
}

func newWorkbook(output io.Writer, options workbookOptions) *workbook {
	buffered := bufio.NewWriterSize(output, outputBufferSize)
	return &workbook{
		target:  output,
		output:  buffered,
		archive: zip.NewWriter(buffered),
		styles:  newStyleRegistry(),
		options: options,
	}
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

func (w *workbook) startSheet(name string, position int, columnWidths []float64) error {
	if err := w.assertOpen(); err != nil {
		return err
	}
	if err := validateSheetName(name); err != nil {
		return err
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
	if err := validateColumnWidths(columnWidths); err != nil {
		return err
	}
	if err := w.closeSheet(); err != nil {
		return err
	}
	return w.openNewSheet(name, min(position, len(w.tabs)), columnWidths)
}

func (w *workbook) openNewSheet(name string, position int, columnWidths []float64) error {
	w.createdSheets++
	record := &sheetRecord{name: name, sheetID: w.createdSheets}
	w.tabs = append(w.tabs, nil)
	copy(w.tabs[position+1:], w.tabs[position:])
	w.tabs[position] = record

	entry, err := w.archive.CreateHeader(&zip.FileHeader{Name: "xl/" + sheetTarget(record.sheetID), Method: zip.Deflate})
	if err != nil {
		return err
	}
	stream, pending := startAsyncWriter(entry, pendingFlushLength+outputBufferSize)
	sheet := &openSheet{record: record, stream: stream, pending: pending, sampling: true}
	w.sheet = sheet
	w.append(xmlDeclaration + `<worksheet xmlns="` + spreadsheetNamespace + `" xmlns:r="` + relationshipNamespace + `">`)
	if columnWidths != nil {
		return w.startSheetData(sheet, columnWidths)
	}
	return nil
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
		if err := w.startSheet(w.options.sheetName, len(w.tabs), w.options.columnWidths); err != nil {
			return nil, err
		}
	}
	return w.sheet, nil
}

func (w *workbook) writeRow(cells []gridCell) error {
	sheet, err := w.openSheetForWrite()
	if err != nil {
		return err
	}
	if err := w.assertCanWrite(1); err != nil {
		return err
	}
	sheet.record.rows++
	w.totalRows++

	if sheet.sampling {
		sheet.sampleRows = append(sheet.sampleRows, slices.Clone(cells))
		if len(sheet.sampleRows) >= w.options.widthSampleRows {
			return w.startSheetData(sheet, nil)
		}
		return nil
	}
	return w.appendRow(cells, sheet.record.rows-1)
}

func (w *workbook) addMerge(firstRow, firstColumn, lastRow, lastColumn int) {
	if w.sheet == nil {
		return
	}
	w.sheet.merges = append(w.sheet.merges, mergeRange{firstRow, firstColumn, lastRow, lastColumn})
}

func (w *workbook) finish() (Result, error) {
	if _, err := w.openSheetForWrite(); err != nil {
		return Result{}, err
	}
	if err := w.closeSheet(); err != nil {
		return Result{}, err
	}
	if err := w.addPart("xl/styles.xml", w.styles.xml()); err != nil {
		return Result{}, err
	}
	for _, part := range workbookParts(w.tabs) {
		if err := w.addPart(part.path, []byte(part.content)); err != nil {
			return Result{}, err
		}
	}
	if err := w.archive.Close(); err != nil {
		return Result{}, err
	}
	if err := w.output.Flush(); err != nil {
		return Result{}, err
	}
	w.state = stateFinished
	return w.result(), nil
}

func (w *workbook) result() Result {
	sheets := make([]SheetSummary, 0, len(w.tabs))
	for _, tab := range w.tabs {
		sheets = append(sheets, SheetSummary{Name: tab.name, Rows: tab.rows})
	}
	return Result{Rows: w.totalRows, Sheets: sheets}
}

func (w *workbook) abort(cause error) error {
	if w.state != stateOpen {
		return nil
	}
	w.state = stateAborted
	sheet := w.sheet
	w.sheet = nil
	var streamErr error
	if sheet != nil && sheet.stream != nil {
		streamErr = sheet.stream.finish(nil)
	}
	closer, ok := w.target.(errorCloser)
	if !ok {
		return streamErr
	}
	if cause == nil {
		cause = ErrExportStopped
	}
	return errors.Join(streamErr, closer.CloseWithError(cause))
}

func (w *workbook) addPart(path string, content []byte) error {
	entry, err := w.archive.CreateHeader(&zip.FileHeader{Name: path, Method: zip.Deflate})
	if err != nil {
		return err
	}
	_, err = entry.Write(content)
	return err
}

func (w *workbook) closeSheet() error {
	sheet := w.sheet
	if sheet == nil {
		return nil
	}
	if sheet.sampling {
		if err := w.startSheetData(sheet, nil); err != nil {
			return err
		}
	}
	w.append("</sheetData>")
	w.appendMerges(sheet)
	w.append(pageMarginsAndSheetEnd)
	if sheet.stream != nil {
		w.failure = sheet.stream.finish(sheet.pending)
		sheet.stream = nil
	}
	w.sheet = nil
	return w.failure
}

func (w *workbook) appendMerges(sheet *openSheet) {
	if len(sheet.merges) == 0 {
		return
	}
	sheet.pending = append(sheet.pending, `<mergeCells count="`...)
	sheet.pending = strconv.AppendInt(sheet.pending, int64(len(sheet.merges)), 10)
	sheet.pending = append(sheet.pending, `">`...)
	for _, merge := range sheet.merges {
		sheet.pending = append(sheet.pending, `<mergeCell ref="`...)
		sheet.pending = appendCellReference(sheet.pending, merge.firstRow, merge.firstColumn)
		sheet.pending = append(sheet.pending, ':')
		sheet.pending = appendCellReference(sheet.pending, merge.lastRow, merge.lastColumn)
		sheet.pending = append(sheet.pending, `"/>`...)
		w.flushWhenFull(sheet)
	}
	sheet.pending = append(sheet.pending, "</mergeCells>"...)
}

func (w *workbook) startSheetData(sheet *openSheet, fixedWidths []float64) error {
	rows := sheet.sampleRows
	sheet.sampleRows = nil
	sheet.sampling = false

	widths := fixedWidths
	if widths == nil {
		widths = columnWidths(rows)
	}
	if len(widths) > 0 {
		sheet.pending = append(sheet.pending, "<cols>"...)
		for index, width := range widths {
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
		if err := w.appendRow(row, index); err != nil {
			return err
		}
	}
	return nil
}

func (w *workbook) appendRow(cells []gridCell, rowIndex int) error {
	sheet := w.sheet
	xml := sheet.pending
	xml = append(xml, `<row r="`...)
	xml = strconv.AppendInt(xml, int64(rowIndex+1), 10)
	xml = append(xml, `" ht="`...)
	xml = appendJSNumber(xml, rowHeight(cells))
	xml = append(xml, `" customHeight="1">`...)
	for columnIndex := range cells {
		xml = w.appendCell(xml, &cells[columnIndex], rowIndex, columnIndex)
	}
	sheet.pending = append(xml, "</row>"...)
	w.flushWhenFull(sheet)
	return w.failure
}

func (w *workbook) appendCell(xml []byte, cell *gridCell, rowIndex, columnIndex int) []byte {
	xml = append(xml, `<c r="`...)
	xml = appendCellReference(xml, rowIndex, columnIndex)
	xml = append(xml, `" s="`...)
	xml = strconv.AppendInt(xml, int64(w.styleIndex(cell.style, columnIndex)), 10)
	switch {
	case cell.kind == kindEmpty:
		return append(xml, `"/>`...)
	case cell.kind == kindNumber && !math.IsNaN(cell.number) && !math.IsInf(cell.number, 0):
		xml = append(xml, `"><v>`...)
		xml = appendJSNumber(xml, cell.number)
		return append(xml, "</v></c>"...)
	case cell.kind == kindBoolean:
		return appendBooleanValue(xml, cell.flag)
	}
	xml = append(xml, `" t="inlineStr"><is><t xml:space="preserve">`...)
	xml = appendEscapedXML(xml, truncateUTF16(cellDisplayText(cell), maxCellTextLength))
	return append(xml, "</t></is></c>"...)
}

func (w *workbook) styleIndex(style Style, columnIndex int) int {
	for len(w.columnStyles) <= columnIndex {
		w.columnStyles = append(w.columnStyles, columnStyle{})
	}
	cached := &w.columnStyles[columnIndex]
	if cached.known && cached.style == style {
		return cached.index
	}
	*cached = columnStyle{style: style, index: w.styles.indexOf(style), known: true}
	return cached.index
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

func displayLength(cell *gridCell) int {
	switch cell.kind {
	case kindEmpty:
		return 0
	case kindText:
		return utf16Length(cell.text)
	case kindBoolean:
		return len(strconv.FormatBool(cell.flag))
	}
	var scratch [32]byte
	length := len(appendJSNumber(scratch[:0], cell.number))
	if cell.style.NumberFormat != "" {
		return max(length, utf16Length(cell.style.NumberFormat))
	}
	return length
}

func rowHeight(cells []gridCell) float64 {
	height := float64(minRowHeight)
	for index := range cells {
		length := displayLength(&cells[index])
		if length == 0 {
			continue
		}
		lineHeight := fontSizeOf(cells[index].style) * lineHeightFactor
		lines := math.Ceil(float64(length) / charactersPerLine)
		height = math.Max(height, math.Max(lineHeight, lines*lineHeight))
	}
	return math.Min(height, maxRowHeight)
}

func columnWidths(rows [][]gridCell) []float64 {
	var longest []int
	for _, row := range rows {
		for columnIndex := range row {
			for len(longest) <= columnIndex {
				longest = append(longest, 0)
			}
			longest[columnIndex] = max(longest[columnIndex], displayLength(&row[columnIndex]))
		}
	}
	widths := make([]float64, len(longest))
	for columnIndex, characters := range longest {
		clamped := float64(min(max(characters+2, minColumnCharacters), maxColumnCharacters))
		widths[columnIndex] = math.Floor((clamped*maxDigitWidth+5)/maxDigitWidth*256) / 256
	}
	return widths
}

type workbookPart struct {
	path    string
	content string
}

func workbookParts(tabs []*sheetRecord) []workbookPart {
	var overrides, sheetElements, relationships strings.Builder
	for _, tab := range tabs {
		target := sheetTarget(tab.sheetID)
		id := strconv.Itoa(tab.sheetID)
		overrides.WriteString(`<Override PartName="/xl/` + target + `" ContentType="` + worksheetContentType + `"/>`)
		sheetElements.WriteString(`<sheet name="` + escapeXML(tab.name) + `" sheetId="` + id + `" r:id="rId` + id + `"/>`)
		relationships.WriteString(`<Relationship Id="rId` + id + `" Type="` + relationshipNamespace + `/worksheet" Target="` + target + `"/>`)
	}
	return []workbookPart{
		{"xl/workbook.xml", xmlDeclaration +
			`<workbook xmlns="` + spreadsheetNamespace + `" xmlns:r="` + relationshipNamespace + `">` +
			"<sheets>" + sheetElements.String() + "</sheets></workbook>"},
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
			`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
			overrides.String() +
			`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`},
	}
}
