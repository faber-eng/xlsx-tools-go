package xlsx

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
)

const (
	maxTrackedHyperlinks = 100000
	maxTemplateMerges    = 1048576
	maxMarkerBytes       = 3*maxKeyChars + len("{{}}")
)

type markerCell struct {
	sheetIndex int
	row        int
	column     int
	key        string
	style      int
}

type sharedMasterCell struct {
	index  int
	column int
	text   string
	ref    string
}

type columnSpan struct {
	first int
	last  int
}

type rawTemplateCell struct {
	column      int
	style       int
	cellType    string
	value       string
	inlineText  string
	formula     string
	formulaType string
	formulaRef  string
	marker      string
}

type sheetScanOptions struct {
	partName         string
	sheetName        string
	sheetIndex       int
	placeholders     map[int]string
	markerBudget     *int
	check            func(text, where string, rule bool) (bool, error)
	maxExpandedChars int64
	expandedBudget   *int64
	areaRows         []int
	detail           bool
}

type areaRowScan struct {
	seen          bool
	previousRow   int
	rowsBelow     int
	cells         []rawTemplateCell
	sharedMasters []sharedMasterCell
	chars         int
	merges        []columnSpan
}

type sheetScanResult struct {
	markers             []markerCell
	crossSheetFormula   bool
	hasFormula          bool
	affected            bool
	lastRow             int
	mergeCount          int
	farMerges           []int
	farValidations      []int
	hyperlinkCount      int
	hyperlinkRanges     []int
	hyperlinkRangesLost bool
	areas               []areaRowScan
}

func describeCell(sheetName string, row, column int) string {
	return fmt.Sprintf("cell %s%d on the sheet \"%s\"", appendColumnName(nil, column-1), row, sheetName)
}

func refuseFeature(sheetName, what, fix string) error {
	return templateError(TemplateUnsupportedFeature, fmt.Sprintf("The sheet \"%s\" has %s. The library cannot move it when it adds rows. %s", sheetName, what, fix))
}

const (
	targetNone = iota
	targetValue
	targetInline
	targetFormula
	targetTail
	targetSparkline
)

type worksheetScan struct {
	options      sheetScanOptions
	result       sheetScanResult
	shared       *sharedFormulaTable
	areaRows     []int
	detail       bool
	reading      bool
	nextArea     int
	current      int
	rowsSeen     int
	lastSeen     int
	inSheetData  bool
	sheetDataEnd bool
	scanner      *xmlScanner
	inRow        bool
	inInline     bool
	phonetic     int
	inCell       bool
	row          int
	column       int
	textTarget   int
	buffer       []byte
	bufferUnits  int
	cellStyle    int
	cellType     string
	value        string
	inlineText   []byte
	shownText    []byte
	formula      string
	formulaType  string
	formulaRef   string
	formulaIndex int
	hasFormula   bool
	valueSeen    bool
	inSparkline  bool
	ruleRange    string
}

func newWorksheetScan(options sheetScanOptions) *worksheetScan {
	scan := &worksheetScan{
		options:  options,
		shared:   newSharedFormulaTable(options.maxExpandedChars, options.sheetName),
		areaRows: options.areaRows,
		detail:   options.detail,
		current:  -1,
	}
	if options.expandedBudget != nil {
		scan.shared.expandedChars = options.expandedBudget
	}
	if scan.detail {
		scan.result.areas = make([]areaRowScan, len(options.areaRows))
	}
	return scan
}

func (s *worksheetScan) attach(scanner *xmlScanner) {
	s.scanner = scanner
}

func (s *worksheetScan) checkPrefix() error {
	if s.scanner == nil {
		return nil
	}
	_, err := s.scanner.mainPrefix(s.scanner.tagName())
	return err
}

func (s *worksheetScan) inMainNamespace() bool {
	if s.scanner == nil {
		return true
	}
	qualified := s.scanner.tagName()
	colon := bytes.IndexByte(qualified, ':')
	if colon < 0 {
		return s.scanner.isMainBound("")
	}
	return s.scanner.isMainBound(string(qualified[:colon]))
}

func (s *worksheetScan) assertComplete() error {
	if !s.sheetDataEnd {
		return readError(CodeBadXML, s.options.partName+" ends before the end of the sheet data")
	}
	return nil
}

func (s *worksheetScan) wantsText() bool {
	return s.reading
}

func (s *worksheetScan) open(name []byte, attributes *xmlAttributes) error {
	if !s.inSheetData {
		return s.openOutsideData(string(name), attributes)
	}
	switch string(name) {
	case "row":
		s.inRow = true
		return s.openRow(attributes)
	case "c":
		return s.openCell(attributes)
	case "v":
		if s.inCell {
			s.valueSeen = true
			s.startText(targetValue)
		}
	case "is":
		s.inInline = true
	case "rPh":
		s.phonetic++
	case "t":
		if s.inInline && s.phonetic == 0 {
			s.startText(targetInline)
		}
	case "f":
		if s.inCell {
			return s.openFormula(attributes)
		}
	}
	return nil
}

func (s *worksheetScan) text(text []byte) error {
	s.bufferUnits += utf16UnitsOfBytes(text)
	if s.bufferUnits > maxXMLTokenBytes {
		return readError(CodeLimit, fmt.Sprintf("An element of %s has more than %d characters of text", s.options.partName, maxXMLTokenBytes))
	}
	s.buffer = append(s.buffer, text...)
	return nil
}

func (s *worksheetScan) close(name []byte) error {
	if s.inSheetData {
		switch string(name) {
		case "sheetData":
			s.inSheetData = false
			s.sheetDataEnd = true
			s.finishRows()
		case "row":
			s.inRow = false
		case "c":
			return s.closeCell()
		case "v":
			s.endText(targetValue)
		case "t":
			s.endText(targetInline)
		case "f":
			s.endText(targetFormula)
		case "is":
			s.inInline = false
		case "rPh":
			s.phonetic--
		}
		return nil
	}
	switch string(name) {
	case "f", "formula", "formula1", "formula2":
		return s.endTail()
	case "sqref":
		return s.endSparkline()
	case "sparkline":
		s.inSparkline = false
	}
	return nil
}

func (s *worksheetScan) startText(target int) {
	s.textTarget = target
	s.buffer = s.buffer[:0]
	s.bufferUnits = 0
	s.reading = true
}

func (s *worksheetScan) takeText(target int) (string, bool) {
	if s.textTarget != target {
		return "", false
	}
	s.textTarget = targetNone
	s.reading = false
	text := string(s.buffer)
	s.buffer = s.buffer[:0]
	s.bufferUnits = 0
	return text, true
}

func (s *worksheetScan) openOutsideData(name string, attributes *xmlAttributes) error {
	switch name {
	case "worksheet", "mergeCells":
		return s.checkPrefix()
	case "sheetData":
		s.inSheetData = true
		return s.checkPrefix()
	case "row":
		if s.sheetDataEnd && s.inMainNamespace() {
			return readError(CodeBadXML, s.options.partName+" has a row after the end of the sheet data")
		}
	case "mergeCell":
		ref, _ := attributes.get("ref")
		return s.readMerge(string(ref))
	case "dataValidation":
		sqref, found := attributes.get("sqref")
		s.ruleRange = " (range " + string(sqref) + ")"
		if s.detail && found {
			return s.readValidation(string(sqref))
		}
	case "sparkline":
		s.inSparkline = true
	case "conditionalFormatting":
		sqref, _ := attributes.get("sqref")
		s.ruleRange = " (range " + string(sqref) + ")"
	case "hyperlink":
		location, found := attributes.get("location")
		if found {
			if err := s.readHyperlink(string(location)); err != nil {
				return err
			}
		}
		if s.detail {
			ref, _ := attributes.get("ref")
			s.readHyperlinkRange(string(ref))
		}
	case "sqref":
		if s.inSparkline && s.detail {
			s.startText(targetSparkline)
		}
	case "f", "formula", "formula1", "formula2":
		s.startText(targetTail)
	case "oleObjects", "controls":
		if s.detail {
			return refuseFeature(s.options.sheetName, fmt.Sprintf("an object (%s) such as an OLE object or a form control", name), "Remove it, or put it on another sheet.")
		}
	case "scenarios", "dataConsolidate":
		if s.detail {
			return refuseFeature(s.options.sheetName, fmt.Sprintf("a %s element", name), "Remove it, or put the area on another sheet.")
		}
	}
	return nil
}

func (s *worksheetScan) readHyperlinkRange(ref string) {
	s.result.hyperlinkCount++
	if s.result.hyperlinkRangesLost {
		return
	}
	bounds, ok := parseRangeText(ref)
	if !ok {
		return
	}
	if len(s.result.hyperlinkRanges) >= maxTrackedHyperlinks*2 {
		s.result.hyperlinkRanges = nil
		s.result.hyperlinkRangesLost = true
		return
	}
	s.result.hyperlinkRanges = append(s.result.hyperlinkRanges, bounds.firstRow, bounds.lastRow)
}

func (s *worksheetScan) readHyperlink(location string) error {
	if strings.IndexByte(location, '!') < 0 || len(location) > 4*maxFormulaChars || utf16Length(location) > maxFormulaChars {
		return nil
	}
	s.result.crossSheetFormula = true
	return s.checkFormula(location, fmt.Sprintf("hyperlink on the sheet \"%s\"", s.options.sheetName), false)
}

func (s *worksheetScan) lowestFreeRow() int {
	if len(s.areaRows) == 0 {
		return s.result.lastRow
	}
	return max(s.result.lastRow, s.areaRows[len(s.areaRows)-1])
}

func (s *worksheetScan) readMerge(ref string) error {
	s.result.mergeCount++
	if !s.detail {
		return nil
	}
	if s.result.mergeCount > maxTemplateMerges {
		return readError(CodeLimit, fmt.Sprintf("The sheet \"%s\" has more than %s merged ranges", s.options.sheetName, groupedInteger(maxTemplateMerges)))
	}
	bounds, ok := parseRangeText(ref)
	if !ok {
		return nil
	}
	if bounds.firstRow > s.lowestFreeRow() {
		s.result.farMerges = append(s.result.farMerges, bounds.firstRow)
		return nil
	}
	rows := s.areaRows
	low := sort.SearchInts(rows, bounds.firstRow)
	if low >= len(rows) || rows[low] > bounds.lastRow {
		return nil
	}
	if bounds.firstRow == bounds.lastRow {
		s.result.areas[low].merges = append(s.result.areas[low].merges, columnSpan{first: bounds.firstColumn, last: bounds.lastColumn})
		return nil
	}
	return templateError(TemplateBadArea, fmt.Sprintf(
		"The merged cells %s on the sheet \"%s\" cross the area row %d. The library cannot repeat a merge over several rows. Fix: unmerge these cells, or merge cells inside one row only.",
		ref, s.options.sheetName, rows[low]))
}

func (s *worksheetScan) readValidation(sqref string) error {
	lowest := maxSheetRows + 1
	found := false
	for _, part := range strings.FieldsFunc(sqref, isJSSpace) {
		bounds, ok := parseRangeText(part)
		if !ok {
			return nil
		}
		found = true
		lowest = min(lowest, bounds.firstRow)
	}
	if found && lowest > s.lowestFreeRow() {
		if len(s.result.farValidations) >= maxTemplateMerges {
			return readError(CodeLimit, fmt.Sprintf("The sheet \"%s\" has more than %s data validations", s.options.sheetName, groupedInteger(maxTemplateMerges)))
		}
		s.result.farValidations = append(s.result.farValidations, lowest)
	}
	return nil
}

func (s *worksheetScan) openRow(attributes *xmlAttributes) error {
	row := s.result.lastRow + 1
	if given, found := attributes.get("r"); found {
		number, valid := jsToNumber(given)
		if !valid || number != float64(int(number)) || number < 1 || number > maxSheetRows {
			return readError(CodeBadValue, fmt.Sprintf("%s has a row with the number \"%s\"", s.options.partName, string(given)))
		}
		row = int(number)
	}
	s.row = row
	s.column = 0
	if row > s.result.lastRow {
		s.result.lastRow = row
	}
	s.current = -1
	rows := s.areaRows
	for s.nextArea < len(rows) && rows[s.nextArea] <= row {
		data := &s.result.areas[s.nextArea]
		data.previousRow = s.lastSeen
		data.rowsBelow = s.rowsSeen
		if rows[s.nextArea] == row {
			data.seen = true
			data.rowsBelow++
			s.current = s.nextArea
			if err := s.checkPrefix(); err != nil {
				return err
			}
		}
		s.nextArea++
	}
	s.lastSeen = row
	s.rowsSeen++
	s.shared.advance(row)
	return nil
}

func (s *worksheetScan) finishRows() {
	rows := s.areaRows
	for s.nextArea < len(rows) {
		data := &s.result.areas[s.nextArea]
		data.previousRow = s.lastSeen
		data.rowsBelow = s.rowsSeen
		s.nextArea++
	}
	for index := range rows {
		s.result.areas[index].rowsBelow = s.rowsSeen - s.result.areas[index].rowsBelow
	}
}

func (s *worksheetScan) openCell(attributes *xmlAttributes) error {
	if reference, found := attributes.get("r"); found {
		if column, _, ok := parseCellPosition(string(reference)); ok {
			s.column = column
		} else {
			s.column++
		}
	} else {
		s.column++
	}
	s.inCell = true
	s.cellStyle = 0
	if style, found := attributes.get("s"); found {
		if number, valid := jsToNumber(style); valid && number >= 0 && number == float64(int(number)) {
			s.cellStyle = int(number)
		}
	}
	kind, _ := attributes.get("t")
	s.cellType = string(kind)
	s.value = ""
	s.inlineText = s.inlineText[:0]
	s.shownText = s.shownText[:0]
	s.hasFormula = false
	s.valueSeen = false
	s.formula = ""
	s.formulaType = ""
	s.formulaRef = ""
	s.formulaIndex = -1
	if s.current >= 0 {
		_, hasVM := attributes.get("vm")
		_, hasCM := attributes.get("cm")
		if hasVM || hasCM {
			return templateError(TemplateUnsupportedFeature, fmt.Sprintf(
				"The %s has a rich value or a dynamic array (the attribute vm or cm). The library cannot repeat it. Fix: remove the value from the area row.",
				describeCell(s.options.sheetName, s.row, s.column)))
		}
	}
	return nil
}

func (s *worksheetScan) openFormula(attributes *xmlAttributes) error {
	if s.valueSeen {
		return readError(CodeBadXML, fmt.Sprintf(
			"Cell %s%d on the sheet \"%s\" has its value before its formula. Excel writes the formula first. Save the template again in Excel.",
			appendColumnName(nil, s.column-1), s.row, s.options.sheetName))
	}
	s.hasFormula = true
	s.result.hasFormula = true
	kind, _ := attributes.get("t")
	s.formulaType = string(kind)
	ref, _ := attributes.get("ref")
	s.formulaRef = string(ref)
	s.formulaIndex = -1
	if index, found := attributes.get("si"); found {
		if number, valid := jsToNumber(index); valid && number == float64(int(number)) {
			s.formulaIndex = int(number)
		}
	}
	if s.formulaType == "dataTable" && s.detail {
		return templateError(TemplateUnsupportedFeature, fmt.Sprintf(
			"The %s is a data table (what-if analysis). The library cannot move it. Fix: remove the data table from the sheet of the area.",
			describeCell(s.options.sheetName, s.row, s.column)))
	}
	s.startText(targetFormula)
	return nil
}

func (s *worksheetScan) endText(target int) {
	text, ok := s.takeText(target)
	if !ok {
		return
	}
	switch target {
	case targetValue:
		s.value = text
	case targetInline:
		s.inlineText = append(s.inlineText, text...)
		s.shownText = append(s.shownText, decodeEscapes(text)...)
	default:
		s.formula = text
	}
}

func (s *worksheetScan) endTail() error {
	text, ok := s.takeText(targetTail)
	if !ok || strings.IndexByte(text, '!') < 0 {
		return nil
	}
	s.result.crossSheetFormula = true
	where := fmt.Sprintf("rule or validation on the sheet \"%s\"%s", s.options.sheetName, s.ruleRange)
	if s.inSparkline {
		where = fmt.Sprintf("sparkline on the sheet \"%s\"", s.options.sheetName)
	}
	return s.checkFormula(text, where, !s.inSparkline)
}

func (s *worksheetScan) endSparkline() error {
	text, ok := s.takeText(targetSparkline)
	if !ok {
		return nil
	}
	areaRow := s.areaRows[0]
	for _, part := range strings.FieldsFunc(text, isJSSpace) {
		bounds, valid := parseRangeText(part)
		if valid && bounds.lastRow >= areaRow {
			return refuseFeature(s.options.sheetName, fmt.Sprintf("a sparkline in %s, at or below the area row %d", part, areaRow), "Move the sparkline above the area, or remove it.")
		}
	}
	return nil
}

func (s *worksheetScan) closeCell() error {
	if !s.inCell {
		return nil
	}
	s.inCell = false
	options := s.options
	row := s.row
	column := s.column
	text := ""
	hasText := false
	if s.hasFormula {
		var err error
		text, hasText, err = s.resolveFormula()
		if err != nil {
			return err
		}
		if hasText {
			if err := s.checkFormulaOfCell(text, row, column); err != nil {
				return err
			}
		}
	}
	marker := s.markerOf()
	if marker != "" {
		if err := s.checkPrefix(); err != nil {
			return err
		}
		if !s.inRow {
			return readError(CodeBadXML, fmt.Sprintf("%s has a cell with a {{key}} text outside a row", options.partName))
		}
		*options.markerBudget++
		if *options.markerBudget > maxPlaceholderStrings {
			return readError(CodeLimit, fmt.Sprintf("The workbook has more than %d cells with a {{key}} text", maxPlaceholderStrings))
		}
		s.result.markers = append(s.result.markers, markerCell{sheetIndex: options.sheetIndex, row: row, column: column, key: marker, style: s.cellStyle})
	}
	if s.current < 0 {
		return nil
	}
	inlineText := string(s.inlineText)
	if shownText := string(s.shownText); decodeEscapes(inlineText) != shownText {
		inlineText = escapeForms(shownText)
	}
	data := &s.result.areas[s.current]
	data.chars += utf16Length(text) + utf16Length(s.value) + utf16Length(inlineText) + utf16Length(marker)
	if data.chars > maxTemplateRowChars {
		return readError(CodeLimit, fmt.Sprintf("The area row has more than %d characters of formulas, constants and keys", maxTemplateRowChars))
	}
	if len(data.cells) >= maxSheetColumns {
		return readError(CodeLimit, fmt.Sprintf("The area row has more than %d cells", maxSheetColumns))
	}
	if s.formulaType == "shared" && s.formulaIndex >= 0 && hasText {
		master := strings.TrimPrefix(s.formula, "=")
		if len(master) > 0 {
			data.sharedMasters = append(data.sharedMasters, sharedMasterCell{index: s.formulaIndex, column: column, text: master, ref: s.formulaRef})
		}
	}
	data.cells = append(data.cells, rawTemplateCell{
		column:      column,
		style:       s.cellStyle,
		cellType:    s.cellType,
		value:       s.value,
		inlineText:  inlineText,
		formula:     text,
		formulaType: s.formulaType,
		formulaRef:  s.formulaRef,
		marker:      marker,
	})
	return nil
}

func (s *worksheetScan) markerOf() string {
	kind := s.cellType
	if s.hasFormula || (kind != "s" && kind != "inlineStr" && kind != "str") {
		return ""
	}
	if kind == "s" {
		if s.value == "" {
			return ""
		}
		number, valid := jsToNumber([]byte(s.value))
		if !valid || number != float64(int(number)) {
			return ""
		}
		return s.options.placeholders[int(number)]
	}
	text := s.value
	if kind == "str" {
		text = decodeEscapes(text)
	} else if len(s.shownText) > maxMarkerBytes {
		return ""
	} else {
		text = string(s.shownText)
	}
	key, _ := matchPlaceholder(text)
	return key
}

func (s *worksheetScan) resolveFormula() (string, bool, error) {
	text := s.formula
	if len(text) > maxFormulaChars && utf16Length(text) > maxFormulaChars {
		return "", false, formulaTooLong(describeCell(s.options.sheetName, s.row, s.column), maxFormulaChars)
	}
	text = strings.TrimPrefix(text, "=")
	if s.formulaType == "shared" {
		if s.formulaIndex < 0 {
			return "", false, nil
		}
		if len(text) > 0 {
			if err := s.shared.register(s.formulaIndex, s.row, s.column, text, s.formulaRef, s.formulaRef != ""); err != nil {
				return "", false, err
			}
			return text, true, nil
		}
		return s.shared.expand(s.formulaIndex, s.row, s.column)
	}
	return text, len(text) > 0, nil
}

func (s *worksheetScan) checkFormulaOfCell(text string, row, column int) error {
	if strings.IndexByte(text, '!') < 0 {
		return nil
	}
	s.result.crossSheetFormula = true
	return s.checkFormula(text, describeCell(s.options.sheetName, row, column), false)
}

func (s *worksheetScan) checkFormula(text, where string, rule bool) error {
	check := s.options.check
	if check == nil {
		return nil
	}
	affected, err := check(text, where, rule)
	if err != nil {
		return err
	}
	if affected {
		s.result.affected = true
	}
	return nil
}
