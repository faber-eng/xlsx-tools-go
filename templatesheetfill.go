package xlsx

import (
	"fmt"
	"io"
	"iter"
	"math"
	"strconv"
)

var tailAfterMerges = map[string]struct{}{
	"phoneticPr": {}, "conditionalFormatting": {}, "dataValidations": {}, "hyperlinks": {}, "printOptions": {}, "pageMargins": {}, "pageSetup": {}, "headerFooter": {},
	"rowBreaks": {}, "colBreaks": {}, "customProperties": {}, "cellWatches": {}, "ignoredErrors": {}, "smartTags": {}, "drawing": {}, "legacyDrawing": {},
	"legacyDrawingHF": {}, "drawingHF": {}, "picture": {}, "oleObjects": {}, "controls": {}, "webPublishItems": {}, "tableParts": {}, "extLst": {},
}

var rangeAttributeElements = map[string]string{
	"autoFilter": "ref", "sortState": "ref", "sortCondition": "ref", "conditionalFormatting": "sqref", "dataValidation": "sqref",
	"ignoredError": "sqref", "protectedRange": "sqref",
}

type rowTagParts struct {
	prefix      string
	suffix      string
	name        string
	childPrefix string
}

func missingRowTag(childPrefix string) rowTagParts {
	name := "row"
	if childPrefix != "" {
		name = childPrefix + ":row"
	}
	return rowTagParts{prefix: "<" + name + ` r="`, suffix: `">`, name: name, childPrefix: childPrefix}
}

type sheetFillArea struct {
	row           int
	exists        bool
	previousRow   int
	sharedMasters []sharedMasterCell
}

type sheetFillOptions struct {
	sheetName          string
	partName           string
	scanBlockBytes     int
	areas              []sheetFillArea
	getPlan            func() (*rowInsertPlan, error)
	moveFormula        func(text string, where func() string, rule bool) (string, error)
	maxExpandedChars   int64
	farMerges          []int
	farValidations     []int
	hyperlinkCount     int
	hyperlinkRanges    []int
	hyperlinksLost     bool
	markers            map[int64]markerCell
	markerXML          func(marker markerCell, row int) (string, error)
	mergeCount         int
	templateMergeCount int
	addedMergeCount    func() int
	writeAddedMerges   func(output io.Writer, prefix string) error
}

type reachedArea struct {
	index int
	tag   rowTagParts
}

type sheetFill struct {
	options      sheetFillOptions
	onArea       func(index int, tag rowTagParts, output io.Writer) error
	reached      []reachedArea
	drainReached func(output io.Writer) error
	nextArea     int
	inSheetData  bool
	afterData    bool
	inRowBreaks  bool
	mergeSeen    bool
	row          int
	rowShift     int64
	movedRows    bool
	cellColumn   int
	inFormula    bool
	cellHeld     bool
	shared       *sharedFormulaTable
	lastRow      int
	inSparkline  bool
	scratch      []byte
	ruleSqref    string
	ruleFlag     bool

	formulaShared bool
	formulaHasRef bool
	formulaIndex  int
	formulaRef    string

	whereCell      func() string
	whereRule      func() string
	whereHyperlink func() string
	formulaChange  func(text string) (string, error)
	ruleChange     func(text string) (string, error)
	rangeChange    func(text string) (string, error)
	rangePlan      *rowInsertPlan
}

func newSheetFill(options sheetFillOptions) *sheetFill {
	fill := &sheetFill{options: options, shared: newSharedFormulaTable(options.maxExpandedChars, options.sheetName)}
	fill.drainReached = fill.drain
	fill.whereCell = fill.describeCurrentCell
	fill.whereRule = fill.describeRule
	fill.whereHyperlink = fill.describeHyperlink
	fill.formulaChange = fill.changeCellFormula
	fill.ruleChange = fill.changeRuleFormula
	fill.rangeChange = fill.changeExtensionRange
	return fill
}

func (f *sheetFill) describeCurrentCell() string {
	return describeCell(f.options.sheetName, f.row, f.cellColumn)
}

func (f *sheetFill) describeRule() string {
	return fmt.Sprintf("rule or validation on the sheet \"%s\" (range %s)", f.options.sheetName, f.ruleSqref)
}

func (f *sheetFill) describeHyperlink() string {
	return fmt.Sprintf("hyperlink on the sheet \"%s\"", f.options.sheetName)
}

func (f *sheetFill) handler() *xmlRewriteHandler {
	return &xmlRewriteHandler{wantsText: false, open: f.open, close: f.close}
}

func (f *sheetFill) hasMovedRows() bool {
	return f.movedRows
}

func (f *sheetFill) drain(output io.Writer) error {
	for len(f.reached) > 0 {
		next := f.reached[0]
		f.reached = f.reached[1:]
		if f.onArea == nil {
			return templateError(TemplateNoArea, fmt.Sprintf("The sheet \"%s\" has an area row, but no writer takes the rows.", f.options.sheetName))
		}
		if err := f.onArea(next.index, next.tag, output); err != nil {
			return err
		}
	}
	f.reached = nil
	return nil
}

func (f *sheetFill) reachArea(edit *xmlTagEdit, tag rowTagParts) {
	f.reached = append(f.reached, reachedArea{index: f.nextArea, tag: tag})
	f.nextArea++
	edit.pauseAfterTag(f.drainReached)
}

func (f *sheetFill) reachMissingAreas(edit *xmlTagEdit, afterRow int) {
	areas := f.options.areas
	for f.nextArea < len(areas) && !areas[f.nextArea].exists && areas[f.nextArea].previousRow == afterRow {
		f.reachArea(edit, missingRowTag(edit.insertPrefix()))
	}
}

func (f *sheetFill) isAreaSheet() bool {
	return len(f.options.areas) > 0
}

func (f *sheetFill) plan() (*rowInsertPlan, error) {
	return f.options.getPlan()
}

func isCachedValueType(value []byte) bool {
	switch string(value) {
	case "str", "b", "e", "n":
		return true
	}
	return false
}

func isFormulaElement(name []byte) bool {
	switch string(name) {
	case "f", "formula", "formula1", "formula2":
		return true
	}
	return false
}

func (f *sheetFill) open(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
	if f.inSheetData {
		switch string(name) {
		case "row":
			f.cellHeld = false
			return f.openRow(attributes, edit)
		case "c":
			return f.openCell(attributes, edit)
		case "f":
			return f.openCellFormula(attributes, edit)
		case "v":
			if f.inFormula {
				edit.drop()
			} else if f.cellHeld {
				edit.keepHeld()
			}
			return nil
		}
		f.cellHeld = false
		return nil
	}
	if string(name) == "sheetData" {
		f.inSheetData = true
		areas := f.options.areas
		if f.nextArea < len(areas) && !areas[f.nextArea].exists && areas[f.nextArea].previousRow == 0 {
			tag := edit.rawTag()
			if len(tag) >= 2 && tag[len(tag)-2] == '/' {
				return templateError(TemplateNoArea, fmt.Sprintf("The sheet \"%s\" has no rows. Add a cell to the area row, so the library finds the place for the rows.", f.options.sheetName))
			}
			f.reachMissingAreas(edit, 0)
		}
		return nil
	}
	if f.isAreaSheet() && string(name) == "dimension" {
		edit.drop()
		return nil
	}
	return f.openOutside(name, attributes, edit)
}

func (f *sheetFill) close(name []byte, edit *xmlTagEdit) error {
	if f.inSheetData {
		isValue := string(name) == "v"
		if isValue && f.cellHeld {
			edit.keepHeld()
		} else if !isValue {
			f.cellHeld = false
		}
		switch string(name) {
		case "row":
			if f.isAreaSheet() {
				f.reachMissingAreas(edit, f.row)
			}
		case "sheetData":
			f.inSheetData = false
			f.afterData = true
			if f.nextArea < len(f.options.areas) {
				return templateError(TemplateNoArea, fmt.Sprintf("The library did not find the area row in the sheet \"%s\". The template changed after it was opened.", f.options.sheetName))
			}
		}
		return nil
	}
	switch string(name) {
	case "sparkline":
		f.inSparkline = false
	case "rowBreaks":
		f.inRowBreaks = false
	case "worksheet":
		if f.needsNewMergeCells() {
			f.insertMergeCells(edit)
		}
	}
	return nil
}

func (f *sheetFill) openRow(attributes *xmlAttributes, edit *xmlTagEdit) error {
	options := &f.options
	row := f.lastRow + 1
	given, hasGiven := attributes.get("r")
	if hasGiven {
		number, valid := wholeNumberIn(given, 1, maxSheetRows)
		if !valid {
			return badRowNumber(options.sheetName, string(given))
		}
		row = number
	} else if row > maxSheetRows {
		return badRowNumber(options.sheetName, strconv.Itoa(row))
	}
	f.lastRow = row
	f.row = row
	f.cellColumn = 0
	f.shared.advance(row)
	f.rowShift = 0
	areas := options.areas
	if len(areas) == 0 {
		return nil
	}
	if f.nextArea < len(areas) {
		next := &areas[f.nextArea]
		if next.exists && row == next.row {
			prefix, suffix := edit.tagAround("r")
			if len(suffix) >= 2 && suffix[len(suffix)-2:] == "/>" {
				suffix = suffix[:len(suffix)-2] + ">"
			}
			edit.drop()
			for index := range next.sharedMasters {
				master := &next.sharedMasters[index]
				if err := f.shared.register(master.index, row, master.column, master.text, master.ref, master.ref != ""); err != nil {
					return err
				}
			}
			f.reachArea(edit, rowTagParts{prefix: prefix, suffix: suffix, name: edit.rewriter.tagName(), childPrefix: edit.insertPrefix()})
			f.reachMissingAreas(edit, row)
			return nil
		}
		if row > next.row {
			return templateError(TemplateNoArea, fmt.Sprintf("The library did not find the area row in the sheet \"%s\". The template changed after it was opened.", options.sheetName))
		}
	}
	if row > areas[0].row {
		plan, err := f.plan()
		if err != nil {
			return err
		}
		shift := plan.cumulative[plan.countBefore(row)]
		f.rowShift = shift
		f.movedRows = f.movedRows || shift != 0
		if shift != 0 || !hasGiven {
			f.scratch = strconv.AppendInt(f.scratch[:0], int64(row)+shift, 10)
			edit.setAttributeBytes("r", f.scratch, false)
		}
	}
	return nil
}

func (f *sheetFill) openCell(attributes *xmlAttributes, edit *xmlTagEdit) error {
	reference, hasReference := attributes.get("r")
	parsed := false
	if hasReference {
		if column, _, ok := parseCellPosition(string(reference)); ok {
			f.cellColumn = column
			parsed = true
		}
	}
	if !parsed {
		f.cellColumn++
	}
	if f.cellColumn > maxSheetColumns {
		return readError(CodeLimit, fmt.Sprintf("Row %d of the sheet \"%s\" has more than %d cells", f.row, f.options.sheetName, maxSheetColumns))
	}
	f.inFormula = false
	f.cellHeld = false
	if f.options.markers != nil {
		if marker, found := f.options.markers[markerKey(f.row, f.cellColumn)]; found {
			xml, err := f.options.markerXML(marker, f.row+int(f.rowShift))
			if err != nil {
				return err
			}
			edit.insertBefore(xml)
			edit.drop()
			return nil
		}
	}
	if f.rowShift != 0 && hasReference {
		f.scratch = appendColumnName(f.scratch[:0], f.cellColumn-1)
		f.scratch = strconv.AppendInt(f.scratch, int64(f.row)+f.rowShift, 10)
		edit.setAttributeBytes("r", f.scratch, false)
	}
	if cellType, found := attributes.get("t"); found && isCachedValueType(cellType) {
		edit.holdForChild()
		f.cellHeld = true
	}
	return nil
}

func (f *sheetFill) openCellFormula(attributes *xmlAttributes, edit *xmlTagEdit) error {
	typeBytes, hasType := attributes.get("t")
	f.inFormula = true
	f.cellHeld = false
	edit.removeHeldAttribute("t")
	edit.dropHeld()
	if hasType && string(typeBytes) == "dataTable" {
		return nil
	}
	isShared := hasType && string(typeBytes) == "shared"
	isArray := hasType && string(typeBytes) == "array"
	f.formulaShared = isShared
	f.formulaIndex = -1
	f.formulaRef = ""
	refBytes, hasRef := attributes.get("ref")
	f.formulaHasRef = hasRef
	if isShared {
		if given, has := attributes.get("si"); has {
			number, valid := wholeNumberIn(given, -1, math.MaxInt32)
			if !valid {
				return readError(CodeBadValue, fmt.Sprintf("The sheet \"%s\" has a shared formula with the index \"%s\".", f.options.sheetName, given))
			}
			f.formulaIndex = number
		}
		f.formulaRef = string(refBytes)
		edit.removeAttribute("t", false)
		edit.removeAttribute("si", false)
		edit.removeAttribute("ref", false)
	} else if isArray && hasRef && f.rowShift != 0 {
		plan, err := f.plan()
		if err != nil {
			return err
		}
		edit.setAttribute("ref", moveRangeList(string(refBytes), plan), false)
	}
	edit.transformContent(f.formulaChange, maxFormulaChars+1)
	return nil
}

func (f *sheetFill) changeCellFormula(raw string) (string, error) {
	text := raw
	if len(text) > 0 && text[0] == '=' {
		text = text[1:]
	}
	if f.formulaShared {
		if len(text) > 0 {
			if err := f.shared.register(f.formulaIndex, f.row, f.cellColumn, text, f.formulaRef, f.formulaHasRef); err != nil {
				return "", err
			}
		} else {
			expanded, _, err := f.shared.expand(f.formulaIndex, f.row, f.cellColumn)
			if err != nil {
				return "", err
			}
			text = expanded
		}
	}
	if len(text) > maxFormulaChars && utf16UnitsOfBytes([]byte(text)) > maxFormulaChars {
		return "", formulaTooLong(fmt.Sprintf("Cell %s%d", appendColumnName(nil, f.cellColumn-1), f.row), maxFormulaChars)
	}
	return f.options.moveFormula(text, f.whereCell, false)
}

func (f *sheetFill) changeRuleFormula(text string) (string, error) {
	if len(text) == 0 {
		return text, nil
	}
	return f.options.moveFormula(text, f.whereRule, f.ruleFlag)
}

func (f *sheetFill) changeExtensionRange(text string) (string, error) {
	return f.movedExtensionRange(text, f.rangePlan)
}

func (f *sheetFill) openOutside(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
	element := string(name)
	if element == "sparkline" {
		f.inSparkline = true
	}
	if isFormulaElement(name) {
		f.ruleFlag = !f.inSparkline
		edit.transformContent(f.ruleChange, maxFormulaChars+1)
		return nil
	}
	if element == "hyperlinks" && f.isAreaSheet() && f.afterData {
		gone, err := f.allHyperlinksGone()
		if err != nil {
			return err
		}
		if gone {
			if f.needsNewMergeCells() {
				f.insertMergeCells(edit)
			}
			edit.drop()
			return nil
		}
	}
	if element == "hyperlink" {
		return f.openHyperlink(attributes, edit)
	}
	if element == "conditionalFormatting" || element == "dataValidation" {
		sqref, _ := attributes.get("sqref")
		f.ruleSqref = string(sqref)
	}
	if !f.isAreaSheet() || !f.afterData {
		return nil
	}
	if _, isTail := tailAfterMerges[element]; isTail && f.needsNewMergeCells() {
		f.insertMergeCells(edit)
	}
	plan, err := f.plan()
	if err != nil {
		return err
	}
	if rangeAttribute, has := rangeAttributeElements[element]; has {
		value, found := attributes.get(rangeAttribute)
		if !found {
			return nil
		}
		moved := moveRangeList(string(value), plan)
		if moved == "" {
			edit.drop()
		} else if moved != string(value) {
			edit.setAttribute(rangeAttribute, moved, false)
		}
		return nil
	}
	switch element {
	case "mergeCells":
		return f.openMergeCells(edit)
	case "mergeCell":
		ref, found := attributes.get("ref")
		if found {
			return f.openMergeCell(string(ref), edit)
		}
	case "dataValidations":
		f.openValidations(attributes, edit, plan)
	case "rowBreaks":
		f.inRowBreaks = true
	case "brk":
		if f.inRowBreaks {
			if given, found := attributes.get("id"); found {
				if number, valid := wholeNumberIn(given, 1, math.MaxInt32); valid {
					edit.setAttribute("id", strconv.FormatInt(movedRow(number, plan), 10), false)
				}
			}
		}
	case "cellWatch":
		if reference, found := attributes.get("r"); found {
			if column, row, ok := parseCellPosition(string(reference)); ok {
				f.scratch = appendColumnName(f.scratch[:0], column-1)
				f.scratch = strconv.AppendInt(f.scratch, movedRow(row, plan), 10)
				edit.setAttributeBytes("r", f.scratch, false)
			}
		}
	case "sqref":
		f.rangePlan = plan
		edit.transformContent(f.rangeChange, maxFormulaChars*4)
	}
	return nil
}

func (f *sheetFill) needsNewMergeCells() bool {
	return !f.mergeSeen && f.options.mergeCount == 0 && f.options.addedMergeCount() > 0
}

func (f *sheetFill) insertMergeCells(edit *xmlTagEdit) {
	f.mergeSeen = true
	count := f.options.addedMergeCount()
	write := f.options.writeAddedMerges
	existing := f.options.mergeCount - f.options.templateMergeCount
	prefix := edit.insertPrefix()
	name := qualifiedElementName(prefix, "mergeCells")
	edit.pauseBefore(func(output io.Writer) error {
		if err := checkMergeLimit(int64(existing), int64(count)); err != nil {
			return err
		}
		if _, err := io.WriteString(output, "<"+name+` count="`+strconv.Itoa(count)+`">`); err != nil {
			return err
		}
		if err := write(output, prefix); err != nil {
			return err
		}
		_, err := io.WriteString(output, "</"+name+">")
		return err
	})
}

func qualifiedElementName(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + ":" + name
}

func checkMergeLimit(existing, added int64) error {
	if total := existing + added; total > maxMergesPerSheet {
		return mergeLimitError(total)
	}
	return nil
}

func mergeLimitError(total int64) error {
	return newWorkbookLimitError(fmt.Sprintf(
		"The sheet would have %d merged cells. The limit is %d. Use fewer merges in the area row and in the rows that you write.", total, maxMergesPerSheet))
}

func (f *sheetFill) openMergeCells(edit *xmlTagEdit) error {
	options := &f.options
	f.mergeSeen = true
	plan, err := f.plan()
	if err != nil {
		return err
	}
	added := options.addedMergeCount()
	if err := checkMergeLimit(int64(options.mergeCount-options.templateMergeCount), int64(added)); err != nil {
		return err
	}
	count := options.mergeCount - options.templateMergeCount - droppedBelow(options.farMerges, plan) + added
	if count == 0 {
		edit.drop()
		return nil
	}
	edit.setAttribute("count", strconv.Itoa(count), false)
	tag := edit.rawTag()
	selfClosing := len(tag) >= 2 && tag[len(tag)-2] == '/'
	if selfClosing && added > 0 {
		return templateError(TemplateUnsupportedFeature, fmt.Sprintf("The sheet \"%s\" has an empty mergeCells element. The library cannot add merges to it.", options.sheetName))
	}
	if added > 0 {
		prefix := edit.insertPrefix()
		edit.pauseAfterTag(func(output io.Writer) error { return options.writeAddedMerges(output, prefix) })
	}
	return nil
}

func (f *sheetFill) openMergeCell(ref string, edit *xmlTagEdit) error {
	bounds, ok := parseRangeText(ref)
	if !ok {
		return nil
	}
	if bounds.firstRow == bounds.lastRow && f.touchesAreaRow(bounds.firstRow, bounds.firstRow) {
		edit.drop()
		return nil
	}
	plan, err := f.plan()
	if err != nil {
		return err
	}
	moved, kept := movedBounds(bounds, plan)
	if !kept {
		edit.drop()
		return nil
	}
	edit.setAttribute("ref", formatRange(moved), false)
	return nil
}

func (f *sheetFill) openHyperlink(attributes *xmlAttributes, edit *xmlTagEdit) error {
	options := &f.options
	if ref, found := attributes.get("ref"); f.isAreaSheet() && f.afterData && found {
		if bounds, ok := parseRangeText(string(ref)); ok {
			if f.touchesAreaRow(bounds.firstRow, bounds.lastRow) {
				edit.drop()
				return nil
			}
			plan, err := f.plan()
			if err != nil {
				return err
			}
			moved, kept := movedBounds(bounds, plan)
			if !kept {
				edit.drop()
				return nil
			}
			edit.setAttribute("ref", formatRange(moved), false)
		}
	}
	locationBytes, found := attributes.get("location")
	if !found || len(locationBytes) == 0 || len(locationBytes) > maxFormulaChars*3 {
		return nil
	}
	location := string(locationBytes)
	if utf16UnitsOfBytes(locationBytes) > maxFormulaChars {
		return nil
	}
	moved, err := options.moveFormula(location, f.whereHyperlink, false)
	if err != nil {
		return err
	}
	if moved != location {
		edit.setAttribute("location", moved, false)
	}
	return nil
}

func (f *sheetFill) allHyperlinksGone() (bool, error) {
	options := &f.options
	if options.hyperlinksLost {
		return false, nil
	}
	plan, err := f.plan()
	if err != nil {
		return false, err
	}
	gone := 0
	for index := 0; index+1 < len(options.hyperlinkRanges); index += 2 {
		first := options.hyperlinkRanges[index]
		if f.touchesAreaRow(first, options.hyperlinkRanges[index+1]) || int64(first)+plan.cumulative[plan.countBefore(first)] > maxSheetRows {
			gone++
		}
	}
	return gone == options.hyperlinkCount, nil
}

func (f *sheetFill) openValidations(attributes *xmlAttributes, edit *xmlTagEdit, plan *rowInsertPlan) {
	dropped := droppedBelow(f.options.farValidations, plan)
	given, found := attributes.get("count")
	if dropped == 0 || !found {
		return
	}
	count, valid := wholeNumberIn(given, 0, math.MaxInt32)
	if !valid || count < dropped {
		return
	}
	if count == dropped {
		edit.drop()
	} else {
		edit.setAttribute("count", strconv.Itoa(count-dropped), false)
	}
}

func droppedBelow(firstRows []int, plan *rowInsertPlan) int {
	dropped := 0
	for _, first := range firstRows {
		if int64(first)+plan.cumulative[plan.countBefore(first)] > maxSheetRows {
			dropped++
		}
	}
	return dropped
}

func (f *sheetFill) movedExtensionRange(text string, plan *rowInsertPlan) (string, error) {
	moved := moveRangeList(text, plan)
	if moved == "" {
		return "", readError(CodeLimit, fmt.Sprintf(
			"The range \"%s\" in an extension of the sheet \"%s\" lies below the last row after the rows move. Fix: move the range up in the template.", text, f.options.sheetName))
	}
	return moved, nil
}

func (f *sheetFill) touchesAreaRow(first, last int) bool {
	for index := range f.options.areas {
		row := f.options.areas[index].row
		if row >= first && row <= last {
			return true
		}
	}
	return false
}

type sheetRunStep struct {
	index  int
	tag    rowTagParts
	output io.Writer
}

type sheetStepOutput struct {
	target io.Writer
	open   bool
}

func (o *sheetStepOutput) Write(chunk []byte) (int, error) {
	if !o.open {
		return 0, errSheetStepClosed
	}
	return o.target.Write(chunk)
}

type sheetRun struct {
	next    func() (sheetRunStep, bool)
	stop    func()
	failure error
	done    bool
	closed  bool
	current *sheetStepOutput
}

func newSheetRun(source io.Reader, fill *sheetFill, partName string, output io.Writer) *sheetRun {
	run := &sheetRun{}
	sequence := func(yield func(sheetRunStep) bool) {
		stopped := false
		fill.onArea = func(index int, tag rowTagParts, area io.Writer) error {
			step := &sheetStepOutput{target: area, open: true}
			run.current = step
			if !yield(sheetRunStep{index: index, tag: tag, output: step}) {
				stopped = true
				return errSheetRunStopped
			}
			return nil
		}
		rewriter := newStrictXMLRewriter(fill.handler(), partName, output)
		rewriter.scanner.minFill = fill.options.scanBlockBytes
		if err := rewriter.run(source); err != nil && !stopped {
			run.failure = err
		}
	}
	run.next, run.stop = iter.Pull(iter.Seq[sheetRunStep](sequence))
	return run
}

func (r *sheetRun) closeStep() {
	if r.current != nil {
		r.current.open = false
		r.current = nil
	}
}

func (r *sheetRun) advance() (sheetRunStep, bool, error) {
	if r.done {
		return sheetRunStep{}, false, r.failure
	}
	r.closeStep()
	step, more := r.next()
	if !more {
		r.done = true
		return sheetRunStep{}, false, r.failure
	}
	return step, true, nil
}

func (r *sheetRun) close() {
	if r.closed {
		return
	}
	r.closed = true
	r.closeStep()
	r.stop()
	r.done = true
}

var errSheetRunStopped = fmt.Errorf("the sheet run stopped")

var errSheetStepClosed = fmt.Errorf("the writer of this area step is closed: the sheet run went on or stopped")

const markerRowStride = maxSheetColumns + 1

func markerKey(row, column int) int64 {
	return int64(row)*markerRowStride + int64(column)
}

func badRowNumber(sheetName, given string) error {
	return readError(CodeBadValue, fmt.Sprintf("The sheet \"%s\" has a row with the number \"%s\".", sheetName, given))
}

func wholeNumberIn(given []byte, low, high int) (int, bool) {
	if len(given) > 0 && len(given) <= 9 {
		value := 0
		plain := true
		for _, character := range given {
			if character < '0' || character > '9' {
				plain = false
				break
			}
			value = value*10 + int(character-'0')
		}
		if plain {
			if value < low || value > high {
				return 0, false
			}
			return value, true
		}
	}
	number, valid := jsToNumber(given)
	if !valid || number != math.Trunc(number) || number < float64(low) || number > float64(high) {
		return 0, false
	}
	return int(number), true
}

func sheetRowLimit(maxRows, sheetLastRow, extraRowsOnSheet, areaRows int) error {
	total := int64(sheetLastRow) + int64(extraRowsOnSheet) + int64(max(areaRows, 1)) - 1
	if total > int64(maxRows) {
		return &SheetRowLimitError{Limit: maxRows, Rows: int(min(total, int64(math.MaxInt)))}
	}
	return nil
}
