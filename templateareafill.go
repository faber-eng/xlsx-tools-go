package xlsx

import (
	"fmt"
	"io"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"
)

type keyLookup struct {
	caseFree   bool
	unique     []bool
	remembered []string
}

func newKeyLookup(keys []string, caseFree bool) *keyLookup {
	lookup := &keyLookup{caseFree: caseFree, unique: make([]bool, len(keys)), remembered: make([]string, len(keys))}
	if !caseFree {
		return lookup
	}
	spellings := map[string]map[string]struct{}{}
	for _, key := range keys {
		if key == "" {
			continue
		}
		lower := jsToLower(key)
		set := spellings[lower]
		if set == nil {
			set = map[string]struct{}{}
			spellings[lower] = set
		}
		set[key] = struct{}{}
	}
	for column, key := range keys {
		if key != "" {
			lookup.unique[column] = len(spellings[jsToLower(key)]) == 1
		}
	}
	return lookup
}

func (l *keyLookup) sourceKey(object map[string]any, key string, column int) (string, bool) {
	if _, has := object[key]; has {
		return key, true
	}
	if !l.caseFree || !l.unique[column] {
		return "", false
	}
	if last := l.remembered[column]; last != "" {
		if _, has := object[last]; has {
			return last, true
		}
	}
	lower := jsToLower(key)
	for name := range object {
		if jsToLower(name) == lower {
			l.remembered[column] = name
			return name, true
		}
	}
	return "", false
}

type areaFill struct {
	plan        *templateAreaPlan
	index       int
	owner       *TemplateWriter
	output      io.Writer
	layout      *tableLayout
	merges      mergeList
	prefix      string
	suffix      string
	rowEnd      string
	childPrefix string
	runPrefix   string
	bodies      []string
	tags        *cellTags
	width       int
	rowOffset   int
	columnKeys  []string
	lookup      *keyLookup
	formulas    []compiledFormula
	columnNames [][]byte
	emitted     int
	finished    bool
	buffer      []byte
	rowText     []byte
	shifted     []byte
	cells       []Cell
	numbers     rowNumbers
	mergeBase   int
}

func newAreaFill(plan *templateAreaPlan, index int, owner *TemplateWriter, tag rowTagParts, output io.Writer) (*areaFill, error) {
	fill := &areaFill{
		plan: plan, index: index, owner: owner, output: output, prefix: tag.prefix, suffix: tag.suffix,
		rowEnd: "</" + tag.name + ">", childPrefix: tag.childPrefix,
		width: plan.lastColumn - plan.firstColumn + 1, rowOffset: owner.planSet.offsetOf(index),
	}
	fill.columnKeys = make([]string, fill.width)
	for _, key := range plan.keys {
		for _, slot := range plan.keySlots[key] {
			cell := plan.cells[slot]
			if cell.column >= plan.firstColumn && cell.column <= plan.lastColumn {
				fill.columnKeys[cell.column-plan.firstColumn] = key
			}
		}
	}
	fill.lookup = newKeyLookup(fill.columnKeys, plan.kind == areaFromTable)
	fill.tags = &cellTags{cStart: "<c", cEnd: "</c>", fStart: "<f", fEnd: "</f>"}
	if tag.childPrefix != "" {
		fill.runPrefix = tag.childPrefix + ":"
		fill.tags = newCellTags(tag.childPrefix)
		fill.bodies = make([]string, len(plan.cells))
		for position := range plan.cells {
			fill.bodies[position] = string(appendPrefixedElements(nil, plan.cells[position].body, tag.childPrefix))
		}
	}
	fill.formulas = make([]compiledFormula, len(plan.cells))
	fill.columnNames = make([][]byte, len(plan.cells))
	for position := range plan.cells {
		cell := &plan.cells[position]
		fill.columnNames[position] = appendColumnName(nil, cell.column-1)
		if cell.kind != cellFormula {
			continue
		}
		moved, err := owner.planSet.move(cell.formula.text, moveOptions{
			owner: plan.sheetIndex, where: describeCell(plan.sheetName, plan.row, cell.column), inside: index, template: true,
		})
		if err != nil {
			return nil, err
		}
		if moved == cell.formula.text {
			fill.formulas[position] = cell.formula
		} else {
			fill.formulas[position] = compileFormula(moved)
		}
	}
	fill.layout = newTableLayout(fill, owner.typing, 0)
	fill.layout.refuseComments = "Comments in the rows of a template are not supported yet."
	sheet := owner.areaSheetOf(plan.sheetIndex)
	fill.mergeBase = sheet.mergeCount
	for _, earlier := range sheet.areas {
		if earlier >= index {
			break
		}
		if before := owner.fillOf(earlier); before != nil {
			fill.mergeBase += before.extraRows()*len(owner.plan.areas[earlier].merges) + before.merges.length()
		}
	}
	owner.tailRows.Store(int64(sheet.lastRow - plan.row))
	fill.publishRows()
	return fill, nil
}

func (f *areaFill) publishRows() {
	f.owner.rowCount.Store(int64(f.plan.row - 1 + f.rowOffset + f.layout.nextRow))
}

func (f *areaFill) extraRows() int {
	return max(f.layout.nextRow, 1) - 1
}

func (f *areaFill) writeRow(cells []gridCell) error {
	if len(cells) > f.width {
		return templateError(TemplateTooManyCells, fmt.Sprintf("The row has %d cells, but the area has %d columns (%s to %s).",
			len(cells), f.width, appendColumnName(nil, f.plan.firstColumn-1), appendColumnName(nil, f.plan.lastColumn-1)))
	}
	index := f.layout.nextRow
	if err := f.owner.assertCanWrite(f.index, index+1); err != nil {
		return err
	}
	if total := f.mergeBase + index*len(f.plan.merges) + f.merges.length(); total > maxMergesPerSheet {
		return mergeLimitError(int64(total))
	}
	return f.emit(index, cells)
}

func (f *areaFill) skipRows(count int) error {
	return f.owner.assertCanWrite(f.index, f.layout.nextRow+count)
}

func (f *areaFill) addMerge(firstRow, firstColumn, lastRow, lastColumn int) error {
	base := f.plan.row - 1 + f.rowOffset
	columnBase := f.plan.firstColumn - 1
	if err := f.merges.add(base+firstRow, columnBase+firstColumn, base+lastRow, columnBase+lastColumn); err != nil {
		return err
	}
	return f.owner.checkMerges(f.plan.sheetIndex)
}

func (f *areaFill) emit(index int, cells []gridCell) error {
	if err := f.owner.checkStop(); err != nil {
		return err
	}
	row, err := f.buildRow(index, cells)
	if err != nil {
		return err
	}
	if _, err := f.output.Write(row); err != nil {
		return err
	}
	f.owner.countRow()
	return nil
}

func (f *areaFill) buildRow(index int, cells []gridCell) ([]byte, error) {
	plan := f.plan
	f.rowText = strconv.AppendInt(f.rowText[:0], int64(plan.row+f.rowOffset+index), 10)
	buffer := append(f.buffer[:0], f.prefix...)
	buffer = append(buffer, f.rowText...)
	buffer = append(buffer, f.suffix...)
	for position := range plan.cells {
		template := &plan.cells[position]
		var given *gridCell
		if template.column >= plan.firstColumn && template.column <= plan.lastColumn {
			if offset := template.column - plan.firstColumn; offset < len(cells) {
				given = &cells[offset]
			}
		}
		if given == nil || (given.formula == "" && given.kind == kindEmpty) {
			buffer = f.appendTemplateCell(buffer, template, position, index)
			continue
		}
		style, err := f.owner.deriver.styleFor(template.style, given.style.NumberFormat, given.kind == kindNumber)
		if err != nil {
			return nil, err
		}
		if given.extra != nil && given.extra.runs != nil {
			font := f.owner.deriver.runFont(template.style)
			buffer = appendRichCell(buffer, f.runPrefix, f.columnNames[position], f.rowText, style, given.text, given.extra.runs, font)
		} else if f.childPrefix == "" {
			buffer = appendCellXML(buffer, f.columnNames[position], f.rowText, style, given, &f.numbers, template.column-1)
		} else {
			buffer = appendPrefixedCellXML(buffer, f.tags, f.columnNames[position], f.rowText, style, given, &f.numbers, template.column-1)
		}
	}
	buffer = append(buffer, f.rowEnd...)
	f.buffer = buffer
	return buffer, nil
}

func appendTemplateFormula(dst []byte, tags *cellTags, column, row []byte, template *templateRowCell, formula []byte) []byte {
	dst = append(dst, tags.cStart...)
	dst = append(dst, ` r="`...)
	dst = append(dst, column...)
	dst = append(dst, row...)
	dst = append(dst, `" s="`...)
	dst = strconv.AppendInt(dst, int64(template.style), 10)
	dst = append(dst, `">`...)
	dst = append(dst, tags.fStart...)
	if template.arrayCell {
		dst = append(dst, ` t="array" ref="`...)
		dst = append(dst, column...)
		dst = append(dst, row...)
		dst = append(dst, '"')
	}
	dst = append(dst, '>')
	dst = appendEscapedXML(dst, string(formula))
	dst = append(dst, tags.fEnd...)
	return append(dst, tags.cEnd...)
}

func (f *areaFill) appendPrefixedTemplateCell(buffer []byte, template *templateRowCell, position, index int) []byte {
	switch template.kind {
	case cellFormula:
		f.shifted = appendShifted(f.shifted[:0], f.formulas[position], index, 0)
		return appendTemplateFormula(buffer, f.tags, f.columnNames[position], f.rowText, template, f.shifted)
	case cellConstant:
		buffer = append(buffer, f.tags.cStart...)
		buffer = append(buffer, ` r="`...)
		buffer = append(buffer, f.columnNames[position]...)
		buffer = append(buffer, f.rowText...)
		buffer = append(buffer, `" s="`...)
		buffer = strconv.AppendInt(buffer, int64(template.style), 10)
		buffer = append(buffer, '"')
		buffer = append(buffer, template.attributes...)
		buffer = append(buffer, '>')
		buffer = append(buffer, f.bodies[position]...)
		buffer = append(buffer, f.tags.cEnd...)
		return buffer
	}
	buffer = append(buffer, f.tags.cStart...)
	buffer = append(buffer, ` r="`...)
	buffer = append(buffer, f.columnNames[position]...)
	buffer = append(buffer, f.rowText...)
	buffer = append(buffer, `" s="`...)
	buffer = strconv.AppendInt(buffer, int64(template.style), 10)
	return append(buffer, `"/>`...)
}

func (f *areaFill) appendTemplateCell(buffer []byte, template *templateRowCell, position, index int) []byte {
	if f.childPrefix != "" {
		return f.appendPrefixedTemplateCell(buffer, template, position, index)
	}
	switch template.kind {
	case cellFormula:
		f.shifted = appendShifted(f.shifted[:0], f.formulas[position], index, 0)
		return appendTemplateFormula(buffer, f.tags, f.columnNames[position], f.rowText, template, f.shifted)
	case cellConstant:
		buffer = append(buffer, `<c r="`...)
		buffer = append(buffer, f.columnNames[position]...)
		buffer = append(buffer, f.rowText...)
		buffer = append(buffer, `" s="`...)
		buffer = strconv.AppendInt(buffer, int64(template.style), 10)
		buffer = append(buffer, '"')
		buffer = append(buffer, template.attributes...)
		buffer = append(buffer, '>')
		buffer = append(buffer, template.body...)
		return append(buffer, "</c>"...)
	}
	buffer = append(buffer, `<c r="`...)
	buffer = append(buffer, f.columnNames[position]...)
	buffer = append(buffer, f.rowText...)
	buffer = append(buffer, `" s="`...)
	buffer = strconv.AppendInt(buffer, int64(template.style), 10)
	return append(buffer, `"/>`...)
}

func checkTemplateRow(row *Row) error {
	if row.Header {
		return templateError(TemplateUnsupportedFeature, "A template has no header rows to write. The header is in the template. Remove the header row.")
	}
	for index := range row.Cells {
		if row.Cells[index].Image.spec != nil {
			return templateError(TemplateUnsupportedFeature, "Pictures in the rows of a template are not supported yet.")
		}
	}
	return nil
}

func (f *areaFill) addRow(row Row) error {
	if err := checkTemplateRow(&row); err != nil {
		return err
	}
	err := f.layout.addRow(row)
	f.publishRows()
	return err
}

func (f *areaFill) addRows(rows []Row) error {
	for index := range rows {
		if err := f.addRow(rows[index]); err != nil {
			return err
		}
	}
	return f.owner.checkMerges(f.plan.sheetIndex)
}

func (f *areaFill) addValues(rows [][]Value) error {
	for _, values := range rows {
		values = values[:min(len(values), maxColumns+1)]
		if len(f.cells) < len(values) {
			f.cells = slices.Grow(f.cells, len(values)-len(f.cells))[:len(values)]
		}
		cells := f.cells[:len(values)]
		for index := range values {
			cells[index] = Cell{Value: values[index]}
		}
		err := f.layout.addRow(Row{Cells: cells})
		f.publishRows()
		clear(cells)
		if err != nil {
			return err
		}
	}
	return f.owner.checkMerges(f.plan.sheetIndex)
}

func (f *areaFill) addObjects(objects iter.Seq[map[string]any]) error {
	if !f.plan.hasKeys {
		return templateError(TemplateNoKeys,
			"The area has no keys, so WriteObjects cannot find the columns. "+
				"Fix: put {{key}} in the cells of the area row, name a table with TemplateOptions{Area: xlsx.TableArea(\"Sales\")}, or use WriteRows.")
	}
	if len(f.cells) < f.width {
		f.cells = make([]Cell, f.width)
	}
	cells := f.cells[:f.width]
	for object := range objects {
		matched := false
		for column := range cells {
			cells[column] = Cell{}
			key := f.columnKeys[column]
			if key == "" {
				continue
			}
			source, found := f.lookup.sourceKey(object, key, column)
			if !found {
				continue
			}
			matched = true
			if err := fillObjectCell(&cells[column], object[source]); err != nil {
				clear(cells)
				return err
			}
		}
		if !matched {
			if err := f.checkKnownKeys(object); err != nil {
				clear(cells)
				return err
			}
		}
		err := f.addRow(Row{Cells: cells})
		clear(cells)
		if err != nil {
			return err
		}
	}
	return f.owner.checkMerges(f.plan.sheetIndex)
}

func listedKeys(keys []string, limit int) string {
	shown := strings.Join(keys[:min(len(keys), limit)], ", ")
	if len(keys) > limit {
		shown += fmt.Sprintf(" and %d more", len(keys)-limit)
	}
	return shown
}

func (f *areaFill) checkKnownKeys(object map[string]any) error {
	if len(object) == 0 {
		return nil
	}
	objectKeys := slices.Sorted(maps.Keys(object))
	fix := "Fix: use the key names of the area"
	if f.plan.kind == areaFromTable {
		fix += " (a table area also accepts a name that differs only in upper and lower case, when one column has it)"
	}
	return templateError(TemplateUnknownKeys, fmt.Sprintf(
		"The object has the keys %s, and none of them is a key of the area \"%s\". The keys of the area are %s. %s.",
		listedKeys(objectKeys, maxListedObjectKeys), f.plan.name, listedKeys(f.plan.keys, maxListedAreaKeys), fix))
}

func (f *areaFill) addHTMLRow(row Row) error {
	f.layout.allowance = &f.owner.htmlCells
	err := f.addRow(row)
	f.layout.allowance = nil
	return err
}

func (f *areaFill) addHTMLText(text string) error {
	if _, err := parseHTMLText(text, f.owner.styles, f.addHTMLRow); err != nil {
		return err
	}
	return f.owner.checkMerges(f.plan.sheetIndex)
}

func (f *areaFill) addHTMLReader(input io.Reader) error {
	if _, err := parseHTMLRows(input, f.owner.styles, maxHTMLTagBytes, maxHTMLTagBytes, f.addHTMLRow); err != nil {
		return err
	}
	return f.owner.checkMerges(f.plan.sheetIndex)
}

func (f *areaFill) finish() error {
	if err := f.layout.finish(); err != nil {
		return err
	}
	if f.layout.nextRow == 0 && f.emitted == 0 {
		if err := f.emit(0, nil); err != nil {
			return err
		}
		f.emitted++
	}
	f.finished = true
	f.publishRows()
	return nil
}
