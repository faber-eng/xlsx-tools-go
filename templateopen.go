package xlsx

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	maxPlaceholderStrings = 16384
	maxTemplateRowChars   = 1048576
	maxRawXfChars         = 1048576
	maxTemplateCellXfs    = 65490
	maxKeyChars           = 255
	maxNameFormulaChars   = 8192
	maxListedNames        = 20
	maxAreas              = 64
	defaultAreaName       = "default"
	maxActiveNames        = 10
	maxActiveOverflow     = 1000
	maxContentIDTarget    = 1024
	maxActiveTargetUnits  = 80
	maxTableOwnerParts    = 20000
)

const (
	mainTypeSuffix        = "spreadsheetml.sheet.main+xml"
	templateTypeSuffix    = "spreadsheetml.template.main+xml"
	chartType             = "application/vnd.openxmlformats-officedocument.drawingml.chart+xml"
	chartExType           = "application/vnd.ms-office.chartex+xml"
	tableType             = "application/vnd.openxmlformats-officedocument.spreadsheetml.table+xml"
	drawingType           = "application/vnd.openxmlformats-officedocument.drawing+xml"
	pivotCacheType        = "application/vnd.openxmlformats-officedocument.spreadsheetml.pivotCacheDefinition+xml"
	imageRelationshipType = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/image"
)

var worksheetRefusedRelationships = map[string]struct{}{
	"pivotTable": {}, "queryTable": {}, "oleObject": {}, "ctrlProp": {}, "control": {}, "activeXControl": {},
}

var activeRelationshipKinds = map[string]struct{}{
	"externallink": {}, "externallinkpath": {}, "oleobject": {}, "control": {}, "activexcontrol": {}, "ctrlprop": {}, "connections": {},
	"querytable": {}, "webextension": {}, "webextensiontaskpanes": {}, "xlmacrosheet": {}, "xlintlmacrosheet": {}, "dialogsheet": {}, "vbaproject": {},
}

var activePartTypes = map[string]struct{}{
	"application/vnd.openxmlformats-officedocument.spreadsheetml.externallink+xml": {},
	"application/vnd.openxmlformats-officedocument.spreadsheetml.connections+xml":  {},
	"application/vnd.openxmlformats-officedocument.spreadsheetml.querytable+xml":   {},
	"application/vnd.openxmlformats-officedocument.spreadsheetml.dialogsheet+xml":  {},
	"application/vnd.ms-office.activex+xml":                                        {},
	"application/vnd.ms-office.activex":                                            {},
	"application/vnd.ms-excel.macrosheet+xml":                                      {},
	"application/vnd.ms-excel.intlmacrosheet+xml":                                  {},
	"application/vnd.ms-office.webextension+xml":                                   {},
	"application/vnd.ms-office.webextensiontaskpanes+xml":                          {},
	"application/vnd.ms-office.vbaproject":                                         {},
}

var activePartFolders = []string{"xl/externallinks/", "xl/activex/", "xl/embeddings/", "xl/querytables/", "xl/macrosheets/", "xl/dialogsheets/", "xl/webextensions/"}

type areaKind int

const (
	areaFromMarkers areaKind = iota
	areaFromTable
	areaFromCell
)

type areaChoice struct {
	name         string
	sheetIndex   int
	row          int
	kind         areaKind
	tablePart    string
	firstColumn  int
	lastColumn   int
	tableColumns []string
}

type templateSheetPlan struct {
	name      string
	shownName string
	index     int
	part      string
	state     SheetState
}

type templateBase struct {
	archive          *zipArchive
	closed           *atomic.Bool
	maxUncompressed  int64
	workbookPart     string
	workbookRelsPart string
	contentTypesPart string
	sheets           []templateSheetPlan
	stylesPart       string
	calcChainPart    string
	templateMainType bool
	contentTypes     *contentTypesScan
	placeholders     map[int]string
	markers          []markerCell
	crossSheet       map[int]struct{}
	formulaSheets    map[int]struct{}
	firstHiddenName  int64
	onlySheet        int
	explicit         *areaChoice
}

type templateCellKind int

const (
	cellPlaceholder templateCellKind = iota
	cellFormula
	cellConstant
	cellEmpty
)

type templateRowCell struct {
	column     int
	style      int
	kind       templateCellKind
	key        string
	formula    compiledFormula
	arrayCell  bool
	attributes string
	body       string
}

type templateAreaPlan struct {
	name          string
	sheetIndex    int
	sheetName     string
	sheetPart     string
	row           int
	firstColumn   int
	lastColumn    int
	keys          []string
	kind          areaKind
	tablePart     string
	cells         []templateRowCell
	keySlots      map[string][]int
	merges        []columnSpan
	rowsBelow     int
	sharedMasters []sharedMasterCell
	rowExists     bool
	previousRow   int
	hasKeys       bool
}

type areaSheetPlan struct {
	sheetIndex          int
	name                string
	part                string
	areas               []int
	lastRow             int
	mergeCount          int
	farMerges           []int
	farValidations      []int
	hyperlinkCount      int
	hyperlinkRanges     []int
	hyperlinkRangesLost bool
	tables              []string
	drawing             string
}

type templateStylesPlan struct {
	part             string
	cellXfCount      int
	maxNumberFormat  int
	hasNumberFormats bool
	dates            dateStyleFlags
	rawXf            map[int]*rawXf
	fonts            []runFont
}

type templatePlan struct {
	*templateBase
	areas           []templateAreaPlan
	areaSheets      []areaSheetPlan
	styles          *templateStylesPlan
	markerSheets    map[int][]markerCell
	markerKeys      map[string]struct{}
	candidateParts  map[string]string
	candidateOrder  []string
	partOwners      map[string]int
	otherSheetParts map[int]string
}

func newInflateBudget(limit int64) *inflateBudget {
	budget := &inflateBudget{limit: limit}
	budget.remaining.Store(limit)
	return budget
}

func (a *zipArchive) withBudget(limit int64) *zipArchive {
	copied := *a
	copied.budget = newInflateBudget(limit)
	return &copied
}

func listNames(names []string) string {
	return listNamesCounted(names[:min(len(names), maxListedNames)], len(names))
}

func listNamesCounted(shown []string, total int) string {
	if total <= maxListedNames {
		return strings.Join(shown, ", ")
	}
	return strings.Join(shown, ", ") + fmt.Sprintf(" and %d more", total-maxListedNames)
}

func listActiveNames(found []string, more int) string {
	shown := strings.Join(found, ", ")
	if more > 0 {
		return fmt.Sprintf("%s and %d more", shown, more)
	}
	return shown
}

func isContentIDPicture(kind, target string) bool {
	if kind != imageRelationshipType || len(target) < 4 || utf16Length(target) > maxContentIDTarget {
		return false
	}
	if lowerASCIIByte(target[0]) != 'c' || lowerASCIIByte(target[1]) != 'i' || lowerASCIIByte(target[2]) != 'd' || target[3] != ':' {
		return false
	}
	for index := 0; index < len(target); index++ {
		code := target[index]
		if code <= 0x1f || code == 0x7f || code == '\\' {
			return false
		}
	}
	return true
}

func noAreaError() error {
	return templateError(TemplateNoArea,
		"The template has no area to fill. The library looked for a row of {{key}} cells on all sheets and found none. "+
			"Fix: type {{key}} in each column of one row, for example {{date}} in A5 and {{amount}} in B5. "+
			"Or name the area: TemplateOptions{Area: xlsx.TableArea(\"Sales\")} or TemplateOptions{Area: xlsx.CellArea(\"Data\", \"A5\")}. "+
			"A {{key}} cell whose key is in TemplateWriterOptions.Values is a single value, not part of an area.")
}

func splitAreaKey(key string) (name, rest string, ok bool) {
	dot := strings.IndexByte(key, '.')
	if dot <= 0 || dot == len(key)-1 {
		return "", "", false
	}
	return key[:dot], key[dot+1:], true
}

type markerRow struct {
	sheetIndex int
	row        int
	markers    []markerCell
}

type markerGroup struct {
	name string
	rows []*markerRow
}

func describeRows(rows []*markerRow, sheets []templateSheetPlan) string {
	var parts []string
	for _, row := range rows {
		if len(parts) >= maxListedNames {
			break
		}
		var keys []string
		for index := 0; index < len(row.markers) && index < 4; index++ {
			keys = append(keys, "{{"+row.markers[index].key+"}}")
		}
		more := ""
		if len(row.markers) > 4 {
			more = ", ..."
		}
		parts = append(parts, fmt.Sprintf("sheet \"%s\" row %d (%s%s)", sheets[row.sheetIndex].shownName, row.row, strings.Join(keys, ", "), more))
	}
	return strings.Join(parts, "; ")
}

func deriveAreas(base *templateBase, values map[string]any) ([]areaChoice, error) {
	if base.explicit != nil {
		return []areaChoice{*base.explicit}, nil
	}
	var groups []*markerGroup
	groupIndex := map[string]*markerGroup{}
	rowIndex := map[string]*markerRow{}
	for _, marker := range base.markers {
		if _, has := values[marker.key]; has || (base.onlySheet >= 0 && marker.sheetIndex != base.onlySheet) {
			continue
		}
		groupName := ""
		if name, _, ok := splitAreaKey(marker.key); ok {
			groupName = name
		}
		group := groupIndex[groupName]
		if group == nil {
			group = &markerGroup{name: groupName}
			groupIndex[groupName] = group
			groups = append(groups, group)
		}
		rowKey := fmt.Sprintf("%s\x00%d:%d", groupName, marker.sheetIndex, marker.row)
		row := rowIndex[rowKey]
		if row == nil {
			row = &markerRow{sheetIndex: marker.sheetIndex, row: marker.row}
			rowIndex[rowKey] = row
			group.rows = append(group.rows, row)
		}
		row.markers = append(row.markers, marker)
	}
	if len(groups) == 0 {
		return nil, noAreaError()
	}
	choices := make([]areaChoice, 0, len(groups))
	for _, group := range groups {
		label := group.name
		if label == "" {
			label = defaultAreaName
		}
		if len(group.rows) > 1 {
			if group.name == "" {
				return nil, templateError(TemplateBadArea, fmt.Sprintf(
					"The template has {{key}} cells in more than one row that are not single values: %s. The library cannot tell which row is the area. "+
						"Fix: give the single values in TemplateWriterOptions.Values, or write the keys of an area as {{area.key}} (for example {{items.price}}), "+
						"or name the area: TemplateOptions{Area: xlsx.TableArea(\"Sales\")} or TemplateOptions{Area: xlsx.CellArea(\"Data\", \"A5\")}.", describeRows(group.rows, base.sheets)))
			}
			return nil, templateError(TemplateBadArea, fmt.Sprintf(
				"The area \"%s\" has {{%s.key}} cells in more than one row: %s. Fix: put all cells of one area in one row.", label, label, describeRows(group.rows, base.sheets)))
		}
		first := group.rows[0]
		choices = append(choices, areaChoice{name: label, sheetIndex: first.sheetIndex, row: first.row, kind: areaFromMarkers})
	}
	if len(choices) > maxAreas {
		return nil, readError(CodeLimit, fmt.Sprintf("The template has more than %d areas", maxAreas))
	}
	sort.SliceStable(choices, func(left, right int) bool {
		if choices[left].sheetIndex != choices[right].sheetIndex {
			return choices[left].sheetIndex < choices[right].sheetIndex
		}
		return choices[left].row < choices[right].row
	})
	for index := range choices {
		for other := index + 1; other < len(choices); other++ {
			if choices[index].name == choices[other].name {
				return nil, templateError(TemplateBadArea, fmt.Sprintf("The template has two areas with the name \"%s\". Fix: use another name in the {{name.key}} cells.", choices[index].name))
			}
			if choices[index].sheetIndex == choices[other].sheetIndex && choices[index].row == choices[other].row {
				return nil, templateError(TemplateBadArea, fmt.Sprintf(
					"The areas \"%s\" and \"%s\" are in the same row %d of the sheet \"%s\". The library cannot fill areas that are side by side. Fix: put each area in its own rows.",
					choices[index].name, choices[other].name, choices[index].row, base.sheets[choices[index].sheetIndex].shownName))
			}
		}
	}
	for _, marker := range base.markers {
		if _, has := values[marker.key]; !has {
			continue
		}
		for _, choice := range choices {
			if choice.sheetIndex == marker.sheetIndex && choice.row == marker.row {
				return nil, templateError(TemplateBadArea, fmt.Sprintf(
					"The cell %s%d on the sheet \"%s\" has {{%s}}, a single value, in the row of the area \"%s\". Fix: move the cell out of the area row, or remove the key from values.",
					appendColumnName(nil, marker.column-1), marker.row, base.sheets[marker.sheetIndex].shownName, marker.key, choice.name))
			}
		}
	}
	return choices, nil
}

func singleMarkers(base *templateBase, choices []areaChoice) []markerCell {
	var singles []markerCell
	for _, marker := range base.markers {
		inArea := false
		for _, choice := range choices {
			if choice.sheetIndex == marker.sheetIndex && choice.row == marker.row {
				inArea = true
				break
			}
		}
		if !inArea {
			singles = append(singles, marker)
		}
	}
	return singles
}

func areaSignature(choices []areaChoice) string {
	var signature strings.Builder
	for _, choice := range choices {
		fmt.Fprintf(&signature, "%s|%d|%d;", choice.name, choice.sheetIndex, choice.row)
	}
	return signature.String()
}

func hasPlainAreaNextToNamedAreas(choices []areaChoice) bool {
	plain := false
	named := false
	for _, choice := range choices {
		if choice.kind != areaFromMarkers {
			continue
		}
		if choice.name == defaultAreaName {
			plain = true
		} else {
			named = true
		}
	}
	return plain && named
}

func sheetKey(name string) string {
	return foldSheetName(name)
}

func sheetIndexByName(sheets []templateSheetPlan, name string, worksheetIndexes []int) (int, error) {
	key := sheetKey(name)
	for _, index := range worksheetIndexes {
		if sheetKey(sheets[index].shownName) == key {
			return index, nil
		}
	}
	names := make([]string, 0, len(worksheetIndexes))
	for _, index := range worksheetIndexes {
		names = append(names, sheets[index].shownName)
	}
	return -1, templateError(TemplateNoArea, fmt.Sprintf("The template has no sheet named \"%s\". The sheets are: %s.", name, listNames(names)))
}

func chooseExplicitArea(base *templateBase, options TemplateOptions, worksheetIndexes []int) (*areaChoice, error) {
	area := options.Area
	if area.isZero() {
		return nil, nil
	}
	if area.isTable() {
		return findTable(base, area.table, worksheetIndexes)
	}
	sheetName := area.sheet
	if sheetName == "" {
		sheetName = options.Sheet
	}
	index := -1
	if sheetName == "" {
		if len(worksheetIndexes) == 0 {
			return nil, templateError(TemplateNoArea, "The template has no worksheet.")
		}
		index = worksheetIndexes[0]
	} else {
		var err error
		index, err = sheetIndexByName(base.sheets, sheetName, worksheetIndexes)
		if err != nil {
			return nil, err
		}
	}
	bounds, ok := parseRangeText(area.cell)
	if !ok || bounds.firstColumn != bounds.lastColumn || bounds.firstRow != bounds.lastRow {
		return nil, templateError(TemplateNoArea, fmt.Sprintf("The area cell \"%s\" is not a cell reference such as A5.", area.cell))
	}
	return &areaChoice{name: defaultAreaName, sheetIndex: index, row: bounds.firstRow, kind: areaFromCell, firstColumn: bounds.firstColumn, lastColumn: -1}, nil
}

func findTable(base *templateBase, name string, worksheetIndexes []int) (*areaChoice, error) {
	archive := base.archive
	owners := map[string]int{}
	for _, index := range worksheetIndexes {
		part := base.sheets[index].part
		relationships, err := scanArchiveRelationships(archive, base.closed, relationshipsPartOf(part))
		if err != nil {
			return nil, err
		}
		directory := directoryOf(part)
		for _, item := range relationships.items {
			if !item.external && strings.HasSuffix(item.kind, "/table") {
				if len(owners) >= maxTableOwnerParts {
					return nil, readError(CodeLimit, fmt.Sprintf("The workbook has more than %d table relationships", maxTableOwnerParts))
				}
				owners[jsToLower(resolveTarget(directory, item.target))] = index
			}
		}
	}
	key := sheetKey(name)
	var names []string
	nameCount := 0
	for _, part := range base.contentTypes.order {
		if base.contentTypes.types[part] != tableType {
			continue
		}
		entry, found := archive.find(part)
		if !found {
			continue
		}
		scan := newTableScan()
		if _, err := scanArchivePart(archive, base.closed, entry.name, scan, true); err != nil {
			return nil, err
		}
		nameCount++
		if len(names) < maxListedNames {
			names = append(names, scan.displayName)
		}
		if sheetKey(scan.displayName) != key && sheetKey(scan.name) != key {
			continue
		}
		sheetIndex, owned := owners[jsToLower(entry.name)]
		if !owned {
			continue
		}
		bounds, ok := parseRangeText(scan.ref)
		if !ok {
			return nil, templateError(TemplateNoArea, fmt.Sprintf("The table %s has the bad range \"%s\".", scan.displayName, scan.ref))
		}
		row := bounds.firstRow + scan.headerRowCount
		if scan.badRowCounts || row > bounds.lastRow-scan.totalsRowCount {
			return nil, templateError(TemplateNoArea, fmt.Sprintf("The table %s has no data row. The library repeats the first data row. Fix: add one data row to the table.", scan.displayName))
		}
		return &areaChoice{
			name: defaultAreaName, sheetIndex: sheetIndex, row: row, kind: areaFromTable, tablePart: entry.name,
			firstColumn: bounds.firstColumn, lastColumn: bounds.lastColumn, tableColumns: scan.columns,
		}, nil
	}
	tables := "The file has no tables."
	if nameCount > 0 {
		tables = fmt.Sprintf("The tables are: %s.", listNamesCounted(names, nameCount))
	}
	return nil, templateError(TemplateNoArea, fmt.Sprintf("The template has no table named \"%s\". %s", name, tables))
}

func buildTemplateBase(archive *zipArchive, closed *atomic.Bool, maxUncompressed int64, options TemplateOptions) (*templateBase, error) {
	contentTypesEntry, found := archive.find("[Content_Types].xml")
	if !found {
		return nil, readError(CodeMissingPart, "The part [Content_Types].xml is not in the file. The file is not an .xlsx file.")
	}
	contentTypes := newContentTypesScan()
	if _, err := scanArchivePart(archive, closed, contentTypesEntry.name, contentTypes, true); err != nil {
		return nil, err
	}
	root, err := scanArchiveRelationships(archive, closed, "_rels/.rels")
	if err != nil {
		return nil, err
	}
	workbookPart := ""
	for _, item := range root.items {
		if !strings.HasSuffix(item.kind, "/officeDocument") || item.external {
			continue
		}
		if strings.HasPrefix(item.kind, "http://purl.oclc.org/ooxml") {
			return nil, readError(CodeUnsupported, "The file uses Strict Open XML. A template must use the Transitional format. Open the file in Excel and save it as Excel Workbook (.xlsx).")
		}
		workbookPart = resolveTarget("", item.target)
		break
	}
	if workbookPart == "" {
		return nil, readError(CodeMissingPart, "The zip file is not an .xlsx file. It has no workbook relationship.")
	}
	workbookEntry, found := archive.find(workbookPart)
	if !found {
		return nil, readError(CodeMissingPart, fmt.Sprintf("The workbook part %s is not in the file", workbookPart))
	}
	mainType := contentTypes.types[jsToLower(workbookPart)]
	if _, hasVBA := archive.find("xl/vbaProject.bin"); strings.Contains(mainType, "macroEnabled") || hasVBA {
		return nil, templateError(TemplateMacros,
			"The template has macros (.xlsm or .xltm). The library does not write macros, and removing them without notice would break buttons. Fix: save the template as .xlsx or .xltx without macros.")
	}
	workbook := &workbookHandler{}
	if _, err := scanArchivePart(archive, closed, workbookEntry.name, workbook, true); err != nil {
		return nil, err
	}
	hidden := &hiddenNameScan{}
	if _, err := scanArchivePart(archive, closed, workbookEntry.name, hidden, true); err != nil {
		return nil, err
	}
	if _, err := scanArchivePart(archive, closed, workbookEntry.name, &mainNamespaceScan{}, true); err != nil {
		return nil, err
	}
	for _, part := range contentTypes.order {
		if contentTypes.types[part] != tableType {
			continue
		}
		entry, exists := archive.find(part)
		if !exists {
			continue
		}
		table := newTableScan()
		if _, err := scanArchivePart(archive, closed, entry.name, table, true); err != nil {
			return nil, err
		}
		hidden.observe(table.name)
		hidden.observe(table.displayName)
	}
	for _, part := range contentTypes.order {
		switch contentTypes.types[part] {
		case chartType, chartExType, drawingType:
			if _, err := scanArchivePart(archive, closed, part, wellFormedScan{}, false); err != nil {
				return nil, err
			}
		}
	}
	workbookRelsPart := relationshipsPartOf(workbookPart)
	workbookRels, err := scanArchiveRelationships(archive, closed, workbookRelsPart)
	if err != nil {
		return nil, err
	}
	baseDirectory := directoryOf(workbookPart)
	sheets := make([]templateSheetPlan, 0, len(workbook.sheets))
	for index, item := range workbook.sheets {
		part := ""
		if position, exists := workbookRels.index[item.relationshipID]; exists {
			related := workbookRels.items[position]
			if !related.external && strings.HasSuffix(related.kind, "/worksheet") {
				part = resolveTarget(baseDirectory, related.target)
			}
		}
		sheets = append(sheets, templateSheetPlan{name: item.name, shownName: decodeEscapes(item.name), index: index, part: part, state: item.state})
	}
	sharedStringsPart, stylesPart, calcChainPart := "", "", ""
	for _, item := range workbookRels.items {
		if item.external {
			continue
		}
		target := resolveTarget(baseDirectory, item.target)
		switch {
		case strings.HasSuffix(item.kind, "/sharedStrings"):
			sharedStringsPart = target
		case strings.HasSuffix(item.kind, "/styles"):
			stylesPart = target
		case strings.HasSuffix(item.kind, "/calcChain"):
			calcChainPart = target
		}
	}
	if stylesPart != "" {
		if _, err := scanArchivePart(archive, closed, stylesPart, &mainNamespaceScan{}, false); err != nil {
			return nil, err
		}
	}
	placeholders := newPlaceholderScan()
	if sharedStringsPart != "" {
		if _, err := scanArchivePart(archive, closed, sharedStringsPart, placeholders, false); err != nil {
			return nil, err
		}
	}
	var worksheetIndexes []int
	for index := range sheets {
		if sheets[index].part != "" {
			worksheetIndexes = append(worksheetIndexes, index)
		}
	}
	base := &templateBase{
		archive: archive, closed: closed, maxUncompressed: maxUncompressed,
		workbookPart: workbookEntry.name, workbookRelsPart: workbookRelsPart, contentTypesPart: contentTypesEntry.name,
		sheets: sheets, stylesPart: stylesPart, contentTypes: contentTypes, placeholders: placeholders.found,
		crossSheet: map[int]struct{}{}, formulaSheets: map[int]struct{}{}, firstHiddenName: hidden.largest + 1, onlySheet: -1,
		templateMainType: strings.HasSuffix(mainType, templateTypeSuffix) && !strings.HasSuffix(mainType, mainTypeSuffix),
	}
	if calcChainPart != "" {
		if entry, exists := archive.find(calcChainPart); exists {
			base.calcChainPart = entry.name
		}
	}
	if options.Sheet != "" {
		index, err := sheetIndexByName(sheets, options.Sheet, worksheetIndexes)
		if err != nil {
			return nil, err
		}
		base.onlySheet = index
	}
	explicit, err := chooseExplicitArea(base, options, worksheetIndexes)
	if err != nil {
		return nil, err
	}
	base.explicit = explicit
	budget := 0
	var expandedBudget int64
	for _, index := range worksheetIndexes {
		scan := newWorksheetScan(sheetScanOptions{
			partName: sheets[index].part, sheetName: sheets[index].shownName, sheetIndex: index, placeholders: placeholders.found,
			markerBudget: &budget, maxExpandedChars: maxUncompressed, expandedBudget: &expandedBudget,
		})
		if _, err := scanArchivePart(archive, closed, sheets[index].part, scan, true); err != nil {
			return nil, err
		}
		base.markers = append(base.markers, scan.result.markers...)
		if scan.result.crossSheetFormula {
			base.crossSheet[index] = struct{}{}
		}
		if scan.result.hasFormula {
			base.formulaSheets[index] = struct{}{}
		}
	}
	return base, nil
}

type activeNotes struct {
	found    []string
	listed   map[string]struct{}
	overflow map[string]struct{}
}

func (n *activeNotes) note(text string) {
	if _, seen := n.listed[text]; seen {
		return
	}
	if len(n.found) < maxActiveNames {
		n.listed[text] = struct{}{}
		n.found = append(n.found, text)
	} else if len(n.overflow) < maxActiveOverflow {
		n.overflow[text] = struct{}{}
	}
}

func checkActiveContent(base *templateBase) error {
	notes := &activeNotes{listed: map[string]struct{}{}, overflow: map[string]struct{}{}}
	for _, part := range base.contentTypes.order {
		if _, active := activePartTypes[jsToLower(base.contentTypes.types[part])]; active {
			if entry, found := base.archive.find(part); found {
				notes.note(entry.name)
			} else {
				notes.note(part)
			}
		}
	}
	var relationshipParts []string
	for _, entry := range base.archive.entryList() {
		lower := jsToLower(entry.name)
		if lower == "xl/connections.xml" {
			notes.note(entry.name)
		} else if !strings.HasSuffix(lower, ".rels") {
			for _, folder := range activePartFolders {
				if strings.HasPrefix(lower, folder) {
					notes.note(entry.name)
					break
				}
			}
		}
		if strings.HasSuffix(lower, ".rels") {
			relationshipParts = append(relationshipParts, entry.name)
		}
	}
	for _, part := range relationshipParts {
		relationships, err := scanArchiveRelationships(base.archive, base.closed, part)
		if err != nil {
			return err
		}
		for _, item := range relationships.items {
			kind := item.kind[strings.LastIndexByte(item.kind, '/')+1:]
			lowerKind := jsToLower(kind)
			if _, active := activeRelationshipKinds[lowerKind]; active {
				notes.note(fmt.Sprintf("%s (%s)", part, kind))
			} else if item.external && lowerKind != "hyperlink" && !isContentIDPicture(item.kind, item.target) {
				notes.note(fmt.Sprintf("%s (a link to %s)", part, truncateUTF16Lossy(item.target, maxActiveTargetUnits)))
			}
		}
	}
	if len(notes.found) == 0 {
		return nil
	}
	return templateError(TemplateActiveContent, fmt.Sprintf(
		"The template has active content: %s. External links, OLE objects, form controls, data connections, macro sheets, web extensions and links to other files can read other files, call other computers or start programs when a person opens the output. "+
			"Fix: remove them from the template. Or, when you trust the template, set TemplateOptions.AllowActiveContent to true in OpenTemplate, OpenTemplateReader or OpenTemplateStream. The library then copies them as they are.",
		listActiveNames(notes.found, len(notes.overflow))))
}

func buildCells(raw []rawTemplateCell, firstColumn, lastColumn int, sheetName string, row, keyPrefixLength int) ([]templateRowCell, error) {
	sorted := make([]rawTemplateCell, len(raw))
	copy(sorted, raw)
	sort.SliceStable(sorted, func(left, right int) bool { return sorted[left].column < sorted[right].column })
	cells := make([]templateRowCell, 0, lastColumn-firstColumn+1+len(sorted))
	nextColumn := firstColumn
	fill := func(until int) {
		for ; nextColumn < until; nextColumn++ {
			cells = append(cells, templateRowCell{column: nextColumn, kind: cellEmpty})
		}
	}
	for index, item := range sorted {
		if index > 0 && sorted[index-1].column == item.column {
			continue
		}
		inside := item.column >= firstColumn && item.column <= lastColumn
		if inside {
			fill(item.column)
		}
		cell, err := newTemplateCell(item, sheetName, row, keyPrefixLength)
		if err != nil {
			return nil, err
		}
		cells = append(cells, cell)
		if inside {
			nextColumn = item.column + 1
		}
	}
	fill(lastColumn + 1)
	sort.SliceStable(cells, func(left, right int) bool { return cells[left].column < cells[right].column })
	return cells, nil
}

func newTemplateCell(item rawTemplateCell, sheetName string, row, keyPrefixLength int) (templateRowCell, error) {
	if item.marker != "" {
		return templateRowCell{column: item.column, style: item.style, kind: cellPlaceholder, key: item.marker[keyPrefixLength:]}, nil
	}
	if item.formula != "" {
		if item.formulaType == "array" {
			bounds, ok := parseRangeText(item.formulaRef)
			if !ok || bounds.firstRow != bounds.lastRow || bounds.firstColumn != bounds.lastColumn {
				return templateRowCell{}, templateError(TemplateUnsupportedFeature, fmt.Sprintf(
					"The %s has an array formula over more than one cell. The library cannot repeat it. Fix: use a normal formula in the area row.", describeCell(sheetName, row, item.column)))
			}
		}
		return templateRowCell{column: item.column, style: item.style, kind: cellFormula, formula: compileFormulaWithPrefixes(item.formula), arrayCell: item.formulaType == "array"}, nil
	}
	if item.cellType == "inlineStr" || item.cellType == "str" {
		text := item.value
		if item.cellType == "inlineStr" {
			text = item.inlineText
		}
		if text == "" {
			return templateRowCell{column: item.column, style: item.style, kind: cellEmpty}, nil
		}
		return templateRowCell{column: item.column, style: item.style, kind: cellConstant, attributes: ` t="inlineStr"`, body: `<is><t xml:space="preserve">` + escapeXML(text) + `</t></is>`}, nil
	}
	if item.value == "" {
		return templateRowCell{column: item.column, style: item.style, kind: cellEmpty}, nil
	}
	attributes := ""
	if item.cellType != "" && item.cellType != "n" {
		attributes = ` t="` + escapeXML(item.cellType) + `"`
	}
	return templateRowCell{column: item.column, style: item.style, kind: cellConstant, attributes: attributes, body: "<v>" + escapeXML(item.value) + "</v>"}, nil
}

func buildKeyMap(cells []templateRowCell, tableColumns []string, firstColumn int) ([]string, map[string][]int) {
	keySlots := map[string][]int{}
	var keys []string
	add := func(key string, slot int) {
		list, exists := keySlots[key]
		if !exists {
			keySlots[key] = []int{slot}
			keys = append(keys, key)
			return
		}
		for _, existing := range list {
			if existing == slot {
				return
			}
		}
		keySlots[key] = append(list, slot)
	}
	for slot, cell := range cells {
		if cell.kind == cellPlaceholder {
			add(cell.key, slot)
		}
		if tableColumns != nil {
			position := cell.column - firstColumn
			if position >= 0 && position < len(tableColumns) && tableColumns[position] != "" {
				add(tableColumns[position], slot)
			}
		}
	}
	return keys, keySlots
}

func resolveArea(choice areaChoice, target templateSheetPlan, scan areaRowScan) (templateAreaPlan, error) {
	var markerCells []rawTemplateCell
	for _, cell := range scan.cells {
		if cell.marker != "" {
			markerCells = append(markerCells, cell)
		}
	}
	firstColumn := choice.firstColumn
	lastColumn := choice.lastColumn
	if choice.kind == areaFromMarkers {
		if len(markerCells) == 0 {
			return templateAreaPlan{}, noAreaError()
		}
		firstColumn = markerCells[0].column
		lastColumn = firstColumn
	}
	for _, cell := range markerCells {
		firstColumn = min(firstColumn, cell.column)
		if lastColumn < 0 {
			lastColumn = firstColumn
		}
		lastColumn = max(lastColumn, cell.column)
	}
	if choice.kind == areaFromCell {
		for _, cell := range scan.cells {
			lastColumn = max(lastColumn, cell.column)
		}
		lastColumn = max(lastColumn, firstColumn)
	}
	prefixLength := 0
	if choice.kind == areaFromMarkers && choice.name != defaultAreaName {
		prefixLength = len(choice.name) + 1
	}
	cells, err := buildCells(scan.cells, firstColumn, lastColumn, target.shownName, choice.row, prefixLength)
	if err != nil {
		return templateAreaPlan{}, err
	}
	keys, keySlots := buildKeyMap(cells, choice.tableColumns, firstColumn)
	return templateAreaPlan{
		name: choice.name, sheetIndex: choice.sheetIndex, sheetName: target.shownName, sheetPart: target.part, row: choice.row,
		firstColumn: firstColumn, lastColumn: lastColumn, keys: keys, kind: choice.kind, tablePart: choice.tablePart, cells: cells,
		keySlots: keySlots, merges: scan.merges, rowsBelow: scan.rowsBelow, sharedMasters: scan.sharedMasters, rowExists: scan.seen,
		previousRow: scan.previousRow, hasKeys: len(keys) > 0,
	}, nil
}

func analyzeAreas(base *templateBase, choices []areaChoice) (*templatePlan, error) {
	archive := base.archive.withBudget(base.maxUncompressed)
	closed := base.closed
	sheets := base.sheets
	areasOfSheet := map[int][]int{}
	var sheetOrder []int
	for index, choice := range choices {
		if _, exists := areasOfSheet[choice.sheetIndex]; !exists {
			sheetOrder = append(sheetOrder, choice.sheetIndex)
		}
		areasOfSheet[choice.sheetIndex] = append(areasOfSheet[choice.sheetIndex], index)
	}
	references := make([]planArea, len(choices))
	for index, choice := range choices {
		references[index] = planArea{sheetIndex: choice.sheetIndex, row: choice.row}
	}
	hypothetical := newPlanSet(references, sheets, newHiddenNames(1))
	for index := range choices {
		hypothetical.setExtra(index, 1)
	}
	dry := newPlanSet(references, sheets, newHiddenNames(1))
	partialSets := map[int]*planSet{}
	partialSetOf := func(sheetIndex int) *planSet {
		set, exists := partialSets[sheetIndex]
		if !exists {
			set = newPlanSet(references, sheets, newHiddenNames(1))
			for index := range choices {
				if choices[index].sheetIndex <= sheetIndex {
					set.setExtra(index, 1)
				}
			}
			partialSets[sheetIndex] = set
		}
		return set
	}
	scanResults := map[int]*sheetScanResult{}
	affectedSheets := map[int]string{}
	var affectedOrder []int
	var expandedBudget int64
	for index := range sheets {
		part := sheets[index].part
		if part == "" {
			continue
		}
		areaIndexes, hasAreas := areasOfSheet[index]
		if _, crossSheet := base.crossSheet[index]; !hasAreas && !crossSheet {
			continue
		}
		sheetIndex := index
		options := sheetScanOptions{
			partName: part, sheetName: sheets[index].shownName, sheetIndex: index, placeholders: base.placeholders, markerBudget: new(int),
			maxExpandedChars: base.maxUncompressed, expandedBudget: &expandedBudget,
			check: func(text, where string, rule bool) (bool, error) {
				set := hypothetical
				if rule && hasAreas {
					set = partialSetOf(sheetIndex)
				}
				moved, err := set.move(text, moveOptions{owner: sheetIndex, where: where, inside: -1, rule: rule})
				return moved != text, err
			},
		}
		if hasAreas {
			rows := make([]int, len(areaIndexes))
			for position, area := range areaIndexes {
				rows[position] = choices[area].row
			}
			options.areaRows = rows
			options.detail = true
		}
		scan := newWorksheetScan(options)
		if _, err := scanArchivePart(archive, closed, part, scan, true); err != nil {
			return nil, err
		}
		scanResults[index] = &scan.result
		if !hasAreas && scan.result.affected {
			affectedSheets[index] = part
			affectedOrder = append(affectedOrder, index)
		}
	}
	singles := singleMarkers(base, choices)
	areas := make([]templateAreaPlan, 0, len(choices))
	for index, choice := range choices {
		result := scanResults[choice.sheetIndex]
		position := 0
		for offset, area := range areasOfSheet[choice.sheetIndex] {
			if area == index {
				position = offset
			}
		}
		area, err := resolveArea(choice, sheets[choice.sheetIndex], result.areas[position])
		if err != nil {
			return nil, err
		}
		areas = append(areas, area)
	}
	for index := range areas {
		area := &areas[index]
		if index > 0 {
			dry.setExtra(index-1, 0)
		}
		for _, cell := range area.cells {
			if cell.kind != cellFormula {
				continue
			}
			_, err := dry.move(cell.formula.text, moveOptions{
				owner: area.sheetIndex, where: describeCell(area.sheetName, area.row, cell.column), inside: index, template: true,
			})
			if err != nil {
				return nil, err
			}
		}
	}
	markerSheets := map[int][]markerCell{}
	markerKeys := map[string]struct{}{}
	for _, marker := range singles {
		markerSheets[marker.sheetIndex] = append(markerSheets[marker.sheetIndex], marker)
		markerKeys[marker.key] = struct{}{}
	}
	candidateParts := map[string]string{}
	var candidateOrder []string
	setCandidate := func(key, kind string) {
		if _, known := candidateParts[key]; !known {
			candidateOrder = append(candidateOrder, key)
		}
		candidateParts[key] = kind
	}
	partOwners := map[string]int{}
	otherSheetParts := map[int]string{}
	for index := range sheets {
		if _, formula := base.formulaSheets[index]; formula && sheets[index].part != "" {
			if _, hasAreas := areasOfSheet[index]; !hasAreas {
				if _, known := affectedSheets[index]; !known {
					affectedOrder = append(affectedOrder, index)
				}
				affectedSheets[index] = sheets[index].part
			}
		}
	}
	for _, index := range affectedOrder {
		part := affectedSheets[index]
		setCandidate(jsToLower(part), "sheet")
		otherSheetParts[index] = part
	}
	areaSheets := make([]areaSheetPlan, 0, len(sheetOrder))
	for _, sheetIndex := range sheetOrder {
		sheet := sheets[sheetIndex]
		part := sheet.part
		areaIndexes := areasOfSheet[sheetIndex]
		result := scanResults[sheetIndex]
		firstRow := areas[areaIndexes[0]].row
		relationships, err := scanArchiveRelationships(archive, closed, relationshipsPartOf(part))
		if err != nil {
			return nil, err
		}
		directory := directoryOf(part)
		var tables []string
		drawing := ""
		for _, item := range relationships.items {
			if item.external {
				continue
			}
			kind := item.kind[strings.LastIndexByte(item.kind, '/')+1:]
			target := resolveTarget(directory, item.target)
			if _, refused := worksheetRefusedRelationships[kind]; refused {
				return nil, templateError(TemplateUnsupportedFeature, fmt.Sprintf(
					"The sheet \"%s\" has a %s (%s), which is a pivot table, a query table, an OLE object or a form control. The library cannot move it when it adds rows. Fix: put the area on a sheet without it.",
					sheet.shownName, kind, target))
			}
			switch kind {
			case "drawing":
				drawing = target
			case "table":
				tables = append(tables, target)
			case "comments", "threadedComment":
				element := "comment"
				if kind == "threadedComment" {
					element = "threadedComment"
				}
				scan := &attributeScan{element: element, attribute: "ref", onValue: func(value string) error {
					return refuseCommentsBelow(target, value, firstRow, sheet.shownName)
				}}
				if _, err := scanArchivePart(archive, closed, target, scan, false); err != nil {
					return nil, err
				}
			}
		}
		if drawing != "" {
			setCandidate(jsToLower(drawing), "drawing")
			partOwners[jsToLower(drawing)] = sheetIndex
		}
		for _, table := range tables {
			entry, exists := archive.find(table)
			if !exists {
				continue
			}
			scan := newTableScan()
			if _, err := scanArchivePart(archive, closed, entry.name, scan, true); err != nil {
				return nil, err
			}
			if scan.tableType == "queryTable" {
				return nil, templateError(TemplateUnsupportedFeature, fmt.Sprintf(
					"The table %s is a query table (it comes from outside data). The library cannot move it. Fix: convert the table to a normal table.", scan.displayName))
			}
			setCandidate(jsToLower(entry.name), "table")
			partOwners[jsToLower(entry.name)] = sheetIndex
		}
		maxRow := result.lastRow
		for _, area := range areaIndexes {
			maxRow = max(maxRow, areas[area].row)
		}
		areaSheets = append(areaSheets, areaSheetPlan{
			sheetIndex: sheetIndex, name: sheet.name, part: part, areas: areaIndexes, lastRow: maxRow, mergeCount: result.mergeCount,
			farMerges: result.farMerges, farValidations: result.farValidations, hyperlinkCount: result.hyperlinkCount,
			hyperlinkRanges: result.hyperlinkRanges, hyperlinkRangesLost: result.hyperlinkRangesLost, tables: tables, drawing: drawing,
		})
	}
	sort.SliceStable(areaSheets, func(left, right int) bool { return areaSheets[left].sheetIndex < areaSheets[right].sheetIndex })

	nameScan := &formulaTextScan{names: map[string]struct{}{"definedName": {}}, mover: planMover{hypothetical}, owner: -1, where: base.workbookPart}
	if _, err := scanArchivePart(archive, closed, base.workbookPart, nameScan, true); err != nil {
		return nil, err
	}
	areaSheetNames := map[string]struct{}{}
	names := make([]string, 0, len(areaSheets))
	for _, sheet := range areaSheets {
		areaSheetNames[sheetKey(sheet.name)] = struct{}{}
		names = append(names, sheet.name)
	}
	areaSheetKeys := sheetMentionKeys(names)
	for _, part := range base.contentTypes.order {
		kind := base.contentTypes.types[part]
		switch kind {
		case tableType:
			entry, exists := archive.find(part)
			if !exists {
				continue
			}
			scan := &formulaTextScan{names: map[string]struct{}{"calculatedColumnFormula": {}, "totalsRowFormula": {}}, mover: planMover{hypothetical}, owner: -1, where: entry.name}
			if _, err := scanArchivePart(archive, closed, entry.name, scan, true); err != nil {
				return nil, err
			}
			if scan.affected {
				setCandidate(jsToLower(entry.name), "table")
			}
		case chartType, chartExType:
			entry, exists := archive.find(part)
			if !exists {
				continue
			}
			scan := &formulaTextScan{names: map[string]struct{}{"f": {}}, mover: planMover{hypothetical}, owner: -1, where: entry.name, sheetKeys: areaSheetKeys, isChart: true}
			if _, err := scanArchivePart(archive, closed, entry.name, scan, true); err != nil {
				return nil, err
			}
			if kind == chartExType && (scan.affected || scan.mentions) {
				return nil, templateError(TemplateUnsupportedFeature, fmt.Sprintf(
					"The chart %s is a newer chart type (waterfall, histogram, funnel, map and others) that reads the sheet of an area. The library cannot move its ranges or drop its cached values. Fix: remove the chart or use a column, bar, line or pie chart.", entry.name))
			}
			if scan.affected || scan.mentions {
				setCandidate(jsToLower(entry.name), "chart")
			}
		case pivotCacheType:
			entry, exists := archive.find(part)
			if !exists {
				continue
			}
			scan := &attributeScan{element: "worksheetSource", attribute: "sheet", onValue: func(value string) error {
				if _, hit := areaSheetNames[sheetKey(value)]; hit {
					return templateError(TemplateUnsupportedFeature, fmt.Sprintf(
						"The pivot table cache %s reads the sheet \"%s\", which has an area. The library cannot move its source. Fix: use another sheet as the source, or remove the pivot table.", entry.name, value))
				}
				return nil
			}}
			if _, err := scanArchivePart(archive, closed, entry.name, scan, true); err != nil {
				return nil, err
			}
		}
	}

	wanted := map[int]struct{}{}
	for _, area := range areas {
		for _, cell := range area.cells {
			wanted[cell.style] = struct{}{}
		}
	}
	for _, marker := range singles {
		wanted[marker.style] = struct{}{}
	}
	var styles *templateStylesPlan
	if base.stylesPart != "" {
		if entry, exists := archive.find(base.stylesPart); exists {
			scan := newStylesScan(wanted)
			if _, err := scanArchivePart(archive, closed, entry.name, scan, true); err != nil {
				return nil, err
			}
			styles = &templateStylesPlan{
				part: entry.name, cellXfCount: scan.cellXfCount, maxNumberFormat: scan.maxNumberFormat,
				hasNumberFormats: scan.hasNumberFormats, dates: scan.dates, rawXf: scan.rawXf, fonts: scan.fonts,
			}
		}
	}
	return &templatePlan{
		templateBase: base, areas: areas, areaSheets: areaSheets, styles: styles, markerSheets: markerSheets,
		markerKeys: markerKeys, candidateParts: candidateParts, candidateOrder: candidateOrder, partOwners: partOwners, otherSheetParts: otherSheetParts,
	}, nil
}

type TemplateAreaInfo struct {
	Name        string
	Sheet       string
	Row         int
	FirstColumn int
	LastColumn  int
	Keys        []string
}

type TemplateMarkerInfo struct {
	Key   string
	Area  string
	Sheet string
	Cell  string
}

type Template struct {
	base      *templateBase
	options   TemplateOptions
	limits    openLimits
	file      *os.File
	temporary bool
	encrypted *encryptedSource
	closed    atomic.Bool
	closeOnce sync.Once
	closeErr  error
	areas     []TemplateAreaInfo
	markers   []TemplateMarkerInfo

	writersMu sync.Mutex
	writers   map[*TemplateWriter]struct{}
	plansMu   sync.Mutex
	plans     []cachedPlan
}

func OpenTemplate(path string, options TemplateOptions, open ...OpenOption) (*Template, error) {
	limits, err := resolveTemplateOpenOptions(open)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, readErrorCause(CodeIO, fmt.Sprintf("Cannot read %s: %s", path, err), err)
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		if err != nil {
			return nil, readErrorCause(CodeIO, fmt.Sprintf("Cannot read %s: %s", path, err), err)
		}
		return nil, readError(CodeIO, path+" is not a file")
	}
	return openTemplateFile(file, info.Size(), false, options, limits)
}

func OpenTemplateReader(source io.ReaderAt, size int64, options TemplateOptions, open ...OpenOption) (*Template, error) {
	limits, err := resolveTemplateOpenOptions(open)
	if err != nil {
		return nil, err
	}
	return openTemplateSource(source, size, nil, false, options, limits)
}

func OpenTemplateStream(source io.Reader, options TemplateOptions, open ...OpenOption) (*Template, error) {
	limits, err := resolveTemplateOpenOptions(open)
	if err != nil {
		return nil, err
	}
	file, err := os.CreateTemp("", temporaryPattern)
	if err != nil {
		return nil, readErrorCause(CodeIO, "Cannot make a temporary file: "+err.Error(), err)
	}
	size, err := io.Copy(file, io.LimitReader(source, limits.sourceReadLimit()))
	if err != nil {
		removeTemporary(file)
		return nil, readErrorCause(CodeIO, "Cannot copy the input stream to a temporary file: "+err.Error(), err)
	}
	return openTemplateFile(file, size, true, options, limits)
}

func openTemplateFile(file *os.File, size int64, temporary bool, options TemplateOptions, limits openLimits) (*Template, error) {
	template, err := openTemplateSource(file, size, file, temporary, options, limits)
	if err == nil {
		return template, nil
	}
	if temporary {
		removeTemporary(file)
	} else {
		file.Close()
	}
	return nil, err
}

func notTemplate(format string) *ReadError {
	return readError(CodeUnsupported, fmt.Sprintf(
		"The file is not an .xlsx or .xltx file (it looks like %s). A template must be an .xlsx or .xltx file. Open the file in Excel and save it as .xlsx.", format))
}

func (t *Template) packageSource(source io.ReaderAt, size int64) (io.ReaderAt, int64, error) {
	head := make([]byte, max(0, min(size, encodingSniffBytes)))
	if err := readAtFull(source, 0, head); err != nil {
		return nil, 0, err
	}
	detected, err := detectSource(head, t.limits.encoding)
	if err != nil {
		return nil, 0, err
	}
	switch detected.format {
	case formatXLSX:
		return source, size, nil
	case formatXLS:
	default:
		return nil, 0, notTemplate(detected.format)
	}
	file, err := openCompoundFile(source, size, &t.closed)
	if err != nil {
		return nil, 0, err
	}
	if file.encryption == nil {
		return nil, 0, notTemplate(detected.format)
	}
	encrypted, err := openEncryptedSource(file, t.limits.password)
	if err != nil {
		return nil, 0, err
	}
	t.encrypted = encrypted
	return encrypted, encrypted.size, nil
}

func openTemplateSource(source io.ReaderAt, size int64, file *os.File, temporary bool, options TemplateOptions, limits openLimits) (*Template, error) {
	if err := limits.checkSourceSize(size); err != nil {
		return nil, err
	}
	template := &Template{options: options, limits: limits, file: file, temporary: temporary}
	if err := template.load(source, size); err != nil {
		if template.encrypted != nil {
			template.encrypted.close()
		}
		return nil, err
	}
	template.limits.password = ""
	return template, nil
}

func (t *Template) load(source io.ReaderAt, size int64) error {
	source, size, err := t.packageSource(source, size)
	if err != nil {
		return err
	}
	archive, err := openZipArchive(source, size)
	if err != nil {
		return err
	}
	archive.budget = t.limits.inflate
	if err := archive.validateForRawCopy(); err != nil {
		return err
	}
	base, err := buildTemplateBase(archive, &t.closed, t.limits.inflate.limit, t.options)
	if err != nil {
		return err
	}
	t.base = base
	if !t.options.AllowActiveContent {
		if err := checkActiveContent(base); err != nil {
			return err
		}
	}
	if err := t.prepare(); err != nil {
		return err
	}
	t.markers = listMarkers(base)
	return nil
}

func (t *Template) prepare() error {
	choices, err := deriveAreas(t.base, nil)
	if err != nil {
		var failure *TemplateError
		if errors.As(err, &failure) && failure.Code == TemplateBadArea {
			return nil
		}
		return err
	}
	if hasPlainAreaNextToNamedAreas(choices) {
		return nil
	}
	plan, err := t.planFor(choices)
	if err != nil {
		return err
	}
	for _, area := range plan.areas {
		t.areas = append(t.areas, TemplateAreaInfo{
			Name: area.name, Sheet: area.sheetName, Row: area.row, FirstColumn: area.firstColumn, LastColumn: area.lastColumn, Keys: area.keys,
		})
	}
	return nil
}

func listMarkers(base *templateBase) []TemplateMarkerInfo {
	list := make([]TemplateMarkerInfo, 0, len(base.markers))
	for _, marker := range base.markers {
		name, _, _ := splitAreaKey(marker.key)
		cell := string(appendColumnName(nil, marker.column-1)) + fmt.Sprint(marker.row)
		list = append(list, TemplateMarkerInfo{Key: marker.key, Area: name, Sheet: base.sheets[marker.sheetIndex].shownName, Cell: cell})
	}
	return list
}

func (t *Template) Areas() []TemplateAreaInfo {
	list := make([]TemplateAreaInfo, len(t.areas))
	for index, area := range t.areas {
		list[index] = area
		list[index].Keys = append([]string(nil), area.Keys...)
	}
	return list
}

func (t *Template) Markers() []TemplateMarkerInfo {
	return append([]TemplateMarkerInfo(nil), t.markers...)
}

func (t *Template) Close() error {
	t.closeOnce.Do(func() {
		t.closed.Store(true)
		t.abortWriters()
		if t.encrypted != nil {
			t.encrypted.close()
		}
		if t.file == nil {
			return
		}
		if t.temporary {
			t.closeErr = t.file.Close()
			if err := os.Remove(t.file.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.closeErr = errors.Join(t.closeErr, err)
			}
			return
		}
		t.closeErr = t.file.Close()
	})
	return t.closeErr
}
