package xlsx

import (
	"errors"
	"fmt"
	"io"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const sheetFillHead = `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `">`

func sheetFillSheet(rows, tail string) string {
	return sheetFillHead + "<sheetData>" + rows + "</sheetData>" + tail + "</worksheet>"
}

func sheetFillInline(reference, text string) string {
	return `<c r="` + reference + `" t="inlineStr"><is><t>` + text + `</t></is></c>`
}

type sheetFillRun struct {
	xml       string
	areas     []sheetFillArea
	counts    []int
	tweak     func(options *sheetFillOptions)
	rowXML    func(areaIndex, rowNumber, index int) string
	fill      *sheetFill
	set       *planSet
	areaTags  []rowTagParts
	areaCalls int
}

func (r *sheetFillRun) run(t *testing.T) (string, error) {
	t.Helper()
	planAreas := make([]planArea, len(r.areas))
	for index, area := range r.areas {
		planAreas[index] = planArea{sheetIndex: 0, row: area.row}
	}
	sheets := []templateSheetPlan{{name: "Data", index: 0, part: "xl/worksheets/sheet1.xml"}}
	r.set = newPlanSet(planAreas, sheets, newHiddenNames(1))
	options := sheetFillOptions{
		sheetName: "Data",
		areas:     r.areas,
		getPlan:   func() (*rowInsertPlan, error) { return r.set.planOf(0) },
		moveFormula: func(text string, where func() string, rule bool) (string, error) {
			return r.set.move(text, moveOptions{owner: 0, where: where(), inside: -1, rule: rule})
		},
		maxExpandedChars: 1 << 30,
		addedMergeCount:  func() int { return 0 },
		writeAddedMerges: func(io.Writer, string) error { return nil },
		markerXML:        func(marker markerCell, row int) (string, error) { return "", nil },
	}
	if r.tweak != nil {
		r.tweak(&options)
	}
	r.fill = newSheetFill(options)
	var output strings.Builder
	run := newSheetRun(strings.NewReader(r.xml), r.fill, "xl/worksheets/sheet1.xml", &output)
	defer run.close()
	for {
		step, more, err := run.advance()
		if err != nil {
			return output.String(), err
		}
		if !more {
			break
		}
		r.areaTags = append(r.areaTags, step.tag)
		r.areaCalls++
		count := 1
		if step.index < len(r.counts) {
			count = r.counts[step.index]
		}
		offset := r.set.offsetOf(step.index)
		for index := 0; index < max(count, 1); index++ {
			rowNumber := r.areas[step.index].row + offset + index
			text := step.tag.prefix + strconv.Itoa(rowNumber) + step.tag.suffix
			if r.rowXML != nil {
				text += r.rowXML(step.index, rowNumber, index)
			} else {
				text += `<c r="A` + strconv.Itoa(rowNumber) + `"><v>` + strconv.Itoa(index) + `</v></c>`
			}
			if _, err := io.WriteString(step.output, text+"</row>"); err != nil {
				return output.String(), err
			}
		}
		r.set.setExtra(step.index, max(count, 1)-1)
	}
	return output.String(), nil
}

func sheetFillRows(t *testing.T, xml string, areas []sheetFillArea, counts []int, tweak func(options *sheetFillOptions)) (string, *sheetFillRun) {
	t.Helper()
	run := &sheetFillRun{xml: xml, areas: areas, counts: counts, tweak: tweak}
	output, err := run.run(t)
	if err != nil {
		t.Fatal(err)
	}
	return output, run
}

func expectContains(t *testing.T, text string, wanted ...string) {
	t.Helper()
	for _, item := range wanted {
		if !strings.Contains(text, item) {
			t.Fatalf("missing %q in\n%s", item, text)
		}
	}
}

func expectAbsent(t *testing.T, text string, unwanted ...string) {
	t.Helper()
	for _, item := range unwanted {
		if strings.Contains(text, item) {
			t.Fatalf("unexpected %q in\n%s", item, text)
		}
	}
}

func basicFillSheet() string {
	return sheetFillSheet(
		`<row r="1"><c r="A1"><f>SUM(A5:A5)</f><v>9</v></c></row>`+
			`<row r="5">`+sheetFillInline("A5", "{{a}}")+`</row>`+
			`<row r="6"><c r="A6"><f>SUM(A5:A5)</f></c></row>`, "")
}

func TestSheetFillMovesRowsBelowTheArea(t *testing.T) {
	areas := []sheetFillArea{{row: 5, exists: true}}
	output, run := sheetFillRows(t, basicFillSheet(), areas, []int{3}, nil)
	expectContains(t, output,
		`<c r="A5"><v>0</v></c></row><row r="6"><c r="A6"><v>1</v></c></row><row r="7"><c r="A7"><v>2</v></c></row><row r="8">`,
		`<c r="A8"><f>SUM(A5:A7)</f></c>`,
		`<c r="A1"><f>SUM(_fill_1)</f></c>`)
	expectAbsent(t, output, "{{a}}", "<v>9</v>")
	if !run.fill.hasMovedRows() {
		t.Fatal("rows moved but the flag is false")
	}
}

func TestSheetFillOneRowAndZeroRowsKeepTheRowNumbers(t *testing.T) {
	areas := []sheetFillArea{{row: 5, exists: true}}
	for _, count := range []int{0, 1} {
		output, run := sheetFillRows(t, basicFillSheet(), areas, []int{count}, nil)
		expectContains(t, output, `<row r="5"><c r="A5"><v>0</v></c></row><row r="6"><c r="A6"><f>SUM(A5:A5)</f></c></row>`)
		if run.fill.hasMovedRows() {
			t.Fatalf("count %d moved rows", count)
		}
	}
}

func TestSheetFillDropsTheDimensionOfAnAreaSheet(t *testing.T) {
	xml := sheetFillHead + `<dimension ref="A1:A6"/><sheetData><row r="5">` + sheetFillInline("A5", "{{a}}") + `</row></sheetData></worksheet>`
	output, _ := sheetFillRows(t, xml, []sheetFillArea{{row: 5, exists: true}}, []int{2}, nil)
	expectAbsent(t, output, "dimension")
}

func TestSheetFillRowTagAroundTheRowNumber(t *testing.T) {
	xml := sheetFillSheet(`<row r="5" spans="1:2" ht="20"/>`, "")
	_, run := sheetFillRows(t, xml, []sheetFillArea{{row: 5, exists: true}}, []int{1}, nil)
	if run.areaTags[0].prefix != `<row r="` || run.areaTags[0].suffix != `" spans="1:2" ht="20">` {
		t.Fatalf("%#v", run.areaTags[0])
	}
	xml = sheetFillSheet(`<row spans="1:2" r='5' >`+sheetFillInline("A5", "{{a}}")+`</row>`, "")
	_, run = sheetFillRows(t, xml, []sheetFillArea{{row: 5, exists: true}}, []int{1}, nil)
	if run.areaTags[0].prefix != `<row spans="1:2" r='` || run.areaTags[0].suffix != `' >` {
		t.Fatalf("%#v", run.areaTags[0])
	}
}

func TestSheetFillDropsStaleCachedValues(t *testing.T) {
	rows := `<row r="1"><c r="A1" t="str"><f>B5</f><v>old</v></c>` +
		`<c r="C1" t="b"><f>1=1</f><v>1</v></c>` +
		`<c r="D1" t="str"><v>keep</v></c><c r="E1" t="str"><v>old</v><is><t>x</t></is></c></row>` +
		`<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
	output, _ := sheetFillRows(t, sheetFillSheet(rows, ""), []sheetFillArea{{row: 5, exists: true}}, []int{2}, nil)
	expectContains(t, output,
		`<c r="A1"><f>B5</f></c>`,
		`<c r="C1"><f>1=1</f></c>`,
		`<c r="D1" t="str"><v>keep</v></c>`,
		`<c r="E1" t="str"><v>old</v><is>`)
	expectAbsent(t, output, "<v>old</v></c><c r=\"C1\"")
}

func TestSheetFillKeepsAHeldTagWithTheNumberTypeOfAValue(t *testing.T) {
	rows := `<row r="1"><c r="A1" t="n"><v>5</v></c><c r="B1" t="e"><v>#N/A</v></c><c r="C1" t="n"/></row><row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
	output, _ := sheetFillRows(t, sheetFillSheet(rows, ""), []sheetFillArea{{row: 5, exists: true}}, []int{1}, nil)
	expectContains(t, output, `<c r="A1" t="n"><v>5</v></c><c r="B1" t="e"><v>#N/A</v></c><c r="C1" t="n"/>`)
}

func TestSheetFillDataTableCellOnASheetWithoutAnAreaLosesItsCachedValue(t *testing.T) {
	xml := sheetFillHead + `<sheetData><row r="1"><c r="B6" t="n"><f t="dataTable" ref="B6:B7" dt2D="0" dtr="0" r1="A1"/><v>41</v></c><c r="C6"><v>42</v></c></row></sheetData></worksheet>`
	output, _ := sheetFillRows(t, xml, nil, nil, nil)
	expectAbsent(t, output, "<v>41</v>")
	expectContains(t, output, "<v>42</v>", `<c r="B6"><f t="dataTable"`)
}

func TestSheetFillSharedFormulasBecomePlainFormulas(t *testing.T) {
	rows := `<row r="2">` + sheetFillInline("A2", "{{a}}") + `</row>` +
		`<row r="4"><c r="A4"><f t="shared" ref="A4:A6" si="0">B9+1</f><v>1</v></c></row>` +
		`<row r="5"><c r="A5"><f t="shared" si="0"/><v>2</v></c></row>` +
		`<row r="6"><c r="A6"><f t="shared" si="0"/></c></row>`
	output, _ := sheetFillRows(t, sheetFillSheet(rows, ""), []sheetFillArea{{row: 2, exists: true}}, []int{3}, nil)
	expectAbsent(t, output, "shared", `si=`)
	expectContains(t, output, `<c r="A6"><f>B11+1</f></c>`, `<c r="A7"><f>B12+1</f></c>`, `<c r="A8"><f>B13+1</f></c>`)
}

func TestSheetFillSharedMastersOfTheAreaRowReachTheRowsBelow(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `<c r="B5"><f t="shared" ref="B5:B6" si="3">A5*2</f></c></row><row r="6"><c r="B6"><f t="shared" si="3"/></c></row>`
	areas := []sheetFillArea{{row: 5, exists: true, sharedMasters: []sharedMasterCell{{index: 3, column: 2, text: "A5*2", ref: "B5:B6"}}}}
	output, _ := sheetFillRows(t, sheetFillSheet(rows, ""), areas, []int{2}, nil)
	expectContains(t, output, `<c r="B7"><f>A7*2</f></c>`)
}

func TestSheetFillArrayFormulaRangeMoves(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row><row r="6"><c r="B6"><f t="array" ref="B6:B7">A6:A7</f></c></row>`
	output, _ := sheetFillRows(t, sheetFillSheet(rows, ""), []sheetFillArea{{row: 5, exists: true}}, []int{3}, nil)
	expectContains(t, output, `<c r="B8"><f t="array" ref="B8:B9">`)
}

func TestSheetFillMovesRangesAndBreaks(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row><row r="9"><c r="A9"><v>1</v></c></row>`
	tail := `<autoFilter ref="A4:C6"/><conditionalFormatting sqref="A5:A9"><cfRule type="expression" priority="1"><formula>A5&gt;A$9</formula></cfRule></conditionalFormatting>` +
		`<rowBreaks count="1" manualBreakCount="1"><brk id="9" max="16383" man="1"/></rowBreaks><cellWatches><cellWatch r="B9"/></cellWatches>`
	output, _ := sheetFillRows(t, sheetFillSheet(rows, tail), []sheetFillArea{{row: 5, exists: true}}, []int{3}, nil)
	expectContains(t, output,
		`<autoFilter ref="A4:C8"/>`,
		`sqref="A5:A11"`,
		`<formula>A5&gt;A$11</formula>`,
		`<brk id="11"`,
		`<cellWatch r="B11"/>`,
		`<row r="11">`)
}

func TestSheetFillMovesTheRowOfACellWithoutARowNumber(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row><row><c><v>1</v></c><c r="C6"><v>2</v></c></row>`
	output, _ := sheetFillRows(t, sheetFillSheet(rows, ""), []sheetFillArea{{row: 5, exists: true}}, []int{3}, nil)
	expectContains(t, output, `<row r="8"><c><v>1</v></c><c r="C8"><v>2</v></c></row>`)
}

func TestSheetFillReplacesAMarkerCellAndMovesItsRow(t *testing.T) {
	rows := `<row r="2">` + sheetFillInline("B2", "{{one}}") + `</row><row r="5">` + sheetFillInline("A5", "{{a}}") + `</row><row r="6">` + sheetFillInline("C6", "{{two}}") + `</row>`
	markers := map[int64]markerCell{
		markerKey(2, 2): {row: 2, column: 2, key: "one"},
		markerKey(6, 3): {row: 6, column: 3, key: "two"},
	}
	output, _ := sheetFillRows(t, sheetFillSheet(rows, ""), []sheetFillArea{{row: 5, exists: true}}, []int{3}, func(options *sheetFillOptions) {
		options.markers = markers
		options.markerXML = func(marker markerCell, row int) (string, error) {
			return fmt.Sprintf(`<c r="%s%d" s="1"><v>%s</v></c>`, appendColumnName(nil, marker.column-1), row, marker.key), nil
		}
	})
	expectContains(t, output, `<c r="B2" s="1"><v>one</v></c>`, `<c r="C8" s="1"><v>two</v></c>`)
	expectAbsent(t, output, "{{one}}", "{{two}}")
}

func TestSheetFillMarkerKeysOfFarRowsNeverCollide(t *testing.T) {
	const farRow = 1 + 262128
	if markerKey(1, 1) == markerKey(farRow, 17) {
		t.Fatal("equal keys")
	}
	rows := `<row r="1">` + sheetFillInline("A1", "{{one}}") + `</row><row r="5">` + sheetFillInline("A5", "{{a}}") + `</row><row r="262129"><c r="Q262129"><v>7</v></c></row>`
	markers := map[int64]markerCell{markerKey(1, 1): {row: 1, column: 1, key: "one"}}
	output, _ := sheetFillRows(t, sheetFillSheet(rows, ""), []sheetFillArea{{row: 5, exists: true}}, []int{1}, func(options *sheetFillOptions) {
		options.markers = markers
		options.markerXML = func(marker markerCell, row int) (string, error) {
			return fmt.Sprintf(`<c r="%s%d" s="1"><v>%s</v></c>`, appendColumnName(nil, marker.column-1), row, marker.key), nil
		}
	})
	expectContains(t, output, `<c r="A1" s="1"><v>one</v></c>`, `<c r="Q262129"><v>7</v></c>`)
}

func TestSheetFillMarkerErrorStopsTheRun(t *testing.T) {
	rows := `<row r="2">` + sheetFillInline("B2", "{{one}}") + `</row><row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
	failure := errors.New("no picture")
	run := &sheetFillRun{xml: sheetFillSheet(rows, ""), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{1}, tweak: func(options *sheetFillOptions) {
		options.markers = map[int64]markerCell{2*16385 + 2: {row: 2, column: 2, key: "one"}}
		options.markerXML = func(markerCell, int) (string, error) { return "", failure }
	}}
	if _, err := run.run(t); !errors.Is(err, failure) {
		t.Fatalf("%v", err)
	}
}

func TestSheetFillHyperlinksThatAllLeaveTheSheetAreDroppedBesideNewMerges(t *testing.T) {
	rows := `<row r="1">` + sheetFillInline("A1", "x") + `</row><row r="5">` + sheetFillInline("A5", "{{a}}") + sheetFillInline("B5", "{{b}}") + `</row>`
	tail := `<hyperlinks><hyperlink ref="A1048576" location="Data!A1"/></hyperlinks><pageMargins left="1" right="1" top="1" bottom="1" header="0" footer="0"/>`
	output, _ := sheetFillRows(t, sheetFillSheet(rows, tail), []sheetFillArea{{row: 5, exists: true}}, []int{2}, func(options *sheetFillOptions) {
		options.hyperlinkCount = 1
		options.hyperlinkRanges = []int{1048576, 1048576}
		options.addedMergeCount = func() int { return 2 }
		options.writeAddedMerges = func(output io.Writer, _ string) error {
			_, err := io.WriteString(output, `<mergeCell ref="A5:B5"/><mergeCell ref="A6:B6"/>`)
			return err
		}
	})
	after := output[strings.Index(output, "</sheetData>"):]
	if !strings.HasPrefix(after, `</sheetData><mergeCells count="2"><mergeCell ref="A5:B5"/><mergeCell ref="A6:B6"/></mergeCells><pageMargins`) {
		t.Fatal(after)
	}
	expectAbsent(t, after, "hyperlink")
}

func TestSheetFillKeepsHyperlinksWhenTheListWasTooLong(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
	tail := `<hyperlinks><hyperlink ref="B1" location="Data!A9"/></hyperlinks>`
	output, _ := sheetFillRows(t, sheetFillSheet(rows, tail), []sheetFillArea{{row: 5, exists: true}}, []int{3}, func(options *sheetFillOptions) {
		options.hyperlinkCount = 1
		options.hyperlinksLost = true
	})
	expectContains(t, output, `<hyperlink ref="B1" location="Data!A11"/>`)
}

func TestSheetFillMovesAndDropsHyperlinks(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row><row r="7">` + sheetFillInline("A7", "x") + `</row>`
	tail := `<hyperlinks><hyperlink ref="A7" location="Data!B1"/><hyperlink ref="A5" location="Data!B1"/><hyperlink ref="A1048576" location="Data!B1"/></hyperlinks>`
	output, _ := sheetFillRows(t, sheetFillSheet(rows, tail), []sheetFillArea{{row: 5, exists: true}}, []int{3}, func(options *sheetFillOptions) {
		options.hyperlinkCount = 3
		options.hyperlinkRanges = []int{7, 7, 5, 5, 1048576, 1048576}
	})
	expectContains(t, output, `<hyperlink ref="A9" location="Data!B1"/>`)
	expectAbsent(t, output, `ref="A5"`, `ref="A1048576"`)
}

func TestSheetFillMergeCellsMoveDropAndAdd(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + sheetFillInline("B5", "{{b}}") + `</row><row r="8">` + sheetFillInline("A8", "t") + `</row>`
	tail := `<mergeCells count="3"><mergeCell ref="A5:B5"/><mergeCell ref="A8:B8"/><mergeCell ref="A1:B1"/></mergeCells>`
	output, _ := sheetFillRows(t, sheetFillSheet(rows, tail), []sheetFillArea{{row: 5, exists: true}}, []int{3}, func(options *sheetFillOptions) {
		options.mergeCount = 3
		options.templateMergeCount = 1
		options.addedMergeCount = func() int { return 3 }
		options.writeAddedMerges = func(output io.Writer, _ string) error {
			_, err := io.WriteString(output, `<mergeCell ref="A5:B5"/><mergeCell ref="A6:B6"/><mergeCell ref="A7:B7"/>`)
			return err
		}
	})
	expectContains(t, output, `<mergeCells count="5"><mergeCell ref="A5:B5"/><mergeCell ref="A6:B6"/><mergeCell ref="A7:B7"/><mergeCell ref="A10:B10"/><mergeCell ref="A1:B1"/></mergeCells>`)
}

func TestSheetFillMergeCellsWithoutRowsLeftAreDropped(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
	tail := `<mergeCells count="1"><mergeCell ref="A5:B5"/></mergeCells><pageMargins left="1" right="1" top="1" bottom="1" header="0" footer="0"/>`
	output, _ := sheetFillRows(t, sheetFillSheet(rows, tail), []sheetFillArea{{row: 5, exists: true}}, []int{1}, func(options *sheetFillOptions) {
		options.mergeCount = 1
		options.templateMergeCount = 1
	})
	expectAbsent(t, output, "mergeCell")
	expectContains(t, output, "<pageMargins")
}

func TestSheetFillEmptyMergeCellsCannotTakeNewMerges(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
	run := &sheetFillRun{xml: sheetFillSheet(rows, `<mergeCells count="1"/>`), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{2}, tweak: func(options *sheetFillOptions) {
		options.mergeCount = 1
		options.addedMergeCount = func() int { return 1 }
	}}
	_, err := run.run(t)
	var failure *TemplateError
	if !errors.As(err, &failure) || failure.Code != TemplateUnsupportedFeature || !strings.Contains(failure.Message, "empty mergeCells") {
		t.Fatalf("%v", err)
	}
}

func TestSheetFillMergeCellsLimit(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
	run := &sheetFillRun{xml: sheetFillSheet(rows, `<mergeCells count="1"><mergeCell ref="A1:B1"/></mergeCells>`), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{2}, tweak: func(options *sheetFillOptions) {
		options.mergeCount = 1
		options.addedMergeCount = func() int { return maxMergesPerSheet }
	}}
	_, err := run.run(t)
	var failure *WorkbookLimitError
	if !errors.As(err, &failure) || !strings.Contains(failure.Message, "1048577 merged cells") {
		t.Fatalf("%v", err)
	}
}

func TestSheetFillInsertsMergeCellsBeforeTheEndOfTheSheet(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
	output, _ := sheetFillRows(t, sheetFillSheet(rows, ""), []sheetFillArea{{row: 5, exists: true}}, []int{2}, func(options *sheetFillOptions) {
		options.addedMergeCount = func() int { return 1 }
		options.writeAddedMerges = func(output io.Writer, _ string) error {
			_, err := io.WriteString(output, `<mergeCell ref="A5:B5"/>`)
			return err
		}
	})
	expectContains(t, output, `</sheetData><mergeCells count="1"><mergeCell ref="A5:B5"/></mergeCells></worksheet>`)
}

func TestSheetFillDataValidationsCountAndFarValidations(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
	tail := `<dataValidations count="2"><dataValidation type="list" sqref="A1048570"><formula1>"a,b"</formula1></dataValidation><dataValidation type="list" sqref="B1"><formula1>"c"</formula1></dataValidation></dataValidations>`
	output, _ := sheetFillRows(t, sheetFillSheet(rows, tail), []sheetFillArea{{row: 5, exists: true}}, []int{12}, func(options *sheetFillOptions) {
		options.farValidations = []int{1048570}
	})
	expectContains(t, output, `<dataValidations count="1">`, `sqref="B1"`)
	expectAbsent(t, output, "A1048570")
	tail = `<dataValidations count="1"><dataValidation type="list" sqref="A1048570"><formula1>"a,b"</formula1></dataValidation></dataValidations><pageMargins left="1" right="1" top="1" bottom="1" header="0" footer="0"/>`
	output, _ = sheetFillRows(t, sheetFillSheet(rows, tail), []sheetFillArea{{row: 5, exists: true}}, []int{12}, func(options *sheetFillOptions) {
		options.farValidations = []int{1048570}
	})
	expectAbsent(t, output, "dataValidation")
	expectContains(t, output, "<pageMargins")
}

func TestSheetFillRuleFormulasUseTheRuleFlag(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
	var flags []bool
	tail := `<conditionalFormatting sqref="A5"><cfRule type="expression"><formula>A5&gt;0</formula></cfRule></conditionalFormatting>` +
		`<dataValidations count="1"><dataValidation type="whole" sqref="B5"><formula1>A5</formula1><formula2>A6</formula2></dataValidation></dataValidations>` +
		`<extLst><ext><x14:sparklineGroups xmlns:x14="u"><x14:sparklineGroup><x14:sparklines><x14:sparkline><xm:f xmlns:xm="v">Data!A5:A5</xm:f><xm:sqref>B5</xm:sqref></x14:sparkline></x14:sparklines></x14:sparklineGroup></x14:sparklineGroups></ext></extLst>`
	_, _ = sheetFillRows(t, sheetFillSheet(rows, tail), []sheetFillArea{{row: 5, exists: true}}, []int{2}, func(options *sheetFillOptions) {
		inner := options.moveFormula
		options.moveFormula = func(text string, where func() string, rule bool) (string, error) {
			flags = append(flags, rule)
			return inner(text, where, rule)
		}
	})
	want := []bool{true, true, true, false}
	if !slices.Equal(flags, want) {
		t.Fatalf("%v, want %v", flags, want)
	}
}

func TestSheetFillExtensionRangeBelowTheLastRowIsALimitError(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
	tail := `<extLst><ext><x14:cf xmlns:x14="u" xmlns:xm="v"><xm:sqref>A1048575</xm:sqref></x14:cf></ext></extLst>`
	run := &sheetFillRun{xml: sheetFillSheet(rows, tail), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{5}}
	_, err := run.run(t)
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeLimit || !strings.Contains(failure.Message, "extension") {
		t.Fatalf("%v", err)
	}
}

func TestSheetFillAFormulaTooLongAfterTheMoveIsALimitError(t *testing.T) {
	rows := `<row r="1"><c r="A1"><f>` + strings.Repeat("A9+", 2900) + `A9</f></c></row><row r="5">` + sheetFillInline("A5", "{{a}}") + `</row><row r="9"><c r="A9"><v>1</v></c></row>`
	run := &sheetFillRun{xml: sheetFillSheet(rows, ""), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{3}}
	_, err := run.run(t)
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeLimit {
		t.Fatalf("%v", err)
	}
}

func TestSheetFillHeldTagLimit(t *testing.T) {
	comments := strings.Repeat("<!--c-->", 4194304/8+1000)
	rows := `<row r="1"><c r="B1" t="str">` + comments + `<f>A5</f><v>old</v></c></row><row r="5">` + sheetFillInline("A5", "{{item}}") + `</row>`
	run := &sheetFillRun{xml: sheetFillSheet(rows, ""), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{1}}
	_, err := run.run(t)
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeLimit || !strings.Contains(failure.Message, "more than 4194304 characters after a held tag") {
		t.Fatalf("%v", err)
	}
}

func TestSheetFillAreaInEmptySheetData(t *testing.T) {
	xml := sheetFillHead + `<sheetData></sheetData><tableParts count="1"><tablePart r:id="rId2"/></tableParts></worksheet>`
	output, run := sheetFillRows(t, xml, []sheetFillArea{{row: 2, exists: false, previousRow: 0}}, []int{2}, nil)
	expectContains(t, output, `<sheetData><row r="2"><c r="A2"><v>0</v></c></row><row r="3"><c r="A3"><v>1</v></c></row></sheetData>`)
	if run.areaTags[0] != missingRowTag("") {
		t.Fatalf("%#v", run.areaTags[0])
	}
}

func TestSheetFillRefusesASelfClosingSheetData(t *testing.T) {
	run := &sheetFillRun{xml: sheetFillHead + `<sheetData/></worksheet>`, areas: []sheetFillArea{{row: 2, exists: false}}, counts: []int{2}}
	_, err := run.run(t)
	var failure *TemplateError
	if !errors.As(err, &failure) || failure.Code != TemplateNoArea {
		t.Fatalf("%v", err)
	}
}

func TestSheetFillPutsAMissingAreaRowAfterThePreviousRow(t *testing.T) {
	rows := "\n" + `<row r="1"><c r="A1"><v>1</v></c></row>` + "\n" + `<row r="9"><c r="A9"><f>SUM(A4:A4)</f></c></row>` + "\n"
	output, _ := sheetFillRows(t, sheetFillSheet(rows, ""), []sheetFillArea{{row: 4, exists: false, previousRow: 1}}, []int{2}, nil)
	expectContains(t, output,
		`<row r="1"><c r="A1"><v>1</v></c></row><row r="4"><c r="A4"><v>0</v></c></row><row r="5"><c r="A5"><v>1</v></c></row>`+"\n"+`<row r="10">`)
	expectContains(t, output, `<f>SUM(A4:A5)</f>`)
}

func TestSheetFillTwoAreasInOneSheet(t *testing.T) {
	rows := `<row r="2">` + sheetFillInline("A2", "{{one.a}}") + `</row><row r="4"><c r="A4"><f>SUM(A2:A2)</f></c></row><row r="6">` + sheetFillInline("A6", "{{two.a}}") + `</row><row r="7"><c r="A7"><f>SUM(A6:A6)</f></c></row>`
	areas := []sheetFillArea{{row: 2, exists: true}, {row: 6, exists: true}}
	output, run := sheetFillRows(t, sheetFillSheet(rows, ""), areas, []int{3, 2}, nil)
	if run.areaCalls != 2 {
		t.Fatalf("%d area calls", run.areaCalls)
	}
	expectContains(t, output,
		`<row r="2"><c r="A2"><v>0</v></c></row><row r="3"><c r="A3"><v>1</v></c></row><row r="4"><c r="A4"><v>2</v></c></row>`,
		`<row r="6"><c r="A6"><f>SUM(A2:A4)</f></c></row>`,
		`<row r="8"><c r="A8"><v>0</v></c></row><row r="9"><c r="A9"><v>1</v></c></row><row r="10"><c r="A10"><f>SUM(A8:A9)</f></c></row>`)
}

func TestSheetFillTwoMissingAreasAtTheSamePlace(t *testing.T) {
	areas := []sheetFillArea{{row: 3, exists: false, previousRow: 1}, {row: 5, exists: false, previousRow: 1}}
	rows := `<row r="1"><c r="A1"><v>1</v></c></row>`
	output, run := sheetFillRows(t, sheetFillSheet(rows, ""), areas, []int{1, 1}, nil)
	if run.areaCalls != 2 {
		t.Fatalf("%d area calls", run.areaCalls)
	}
	expectContains(t, output, `</row><row r="3"><c r="A3"><v>0</v></c></row><row r="5"><c r="A5"><v>0</v></c></row></sheetData>`)
}

func TestSheetFillAreaRowNotFoundIsNoArea(t *testing.T) {
	rows := `<row r="3"><c r="A3"><v>1</v></c></row><row r="7"><c r="A7"><v>1</v></c></row>`
	run := &sheetFillRun{xml: sheetFillSheet(rows, ""), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{1}}
	_, err := run.run(t)
	var failure *TemplateError
	if !errors.As(err, &failure) || failure.Code != TemplateNoArea || !strings.Contains(failure.Message, "did not find the area row") {
		t.Fatalf("%v", err)
	}
	run = &sheetFillRun{xml: sheetFillSheet(rows[:len(`<row r="3"><c r="A3"><v>1</v></c></row>`)], ""), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{1}}
	_, err = run.run(t)
	if !errors.As(err, &failure) || failure.Code != TemplateNoArea {
		t.Fatalf("%v", err)
	}
}

func TestSheetFillErrorOfThePlanStopsTheRun(t *testing.T) {
	failure := errors.New("plan")
	run := &sheetFillRun{xml: basicFillSheet(), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{2}, tweak: func(options *sheetFillOptions) {
		options.getPlan = func() (*rowInsertPlan, error) { return nil, failure }
	}}
	if _, err := run.run(t); !errors.Is(err, failure) {
		t.Fatalf("%v", err)
	}
}

func TestSheetRunStopsWhileWaitingAtTheArea(t *testing.T) {
	areas := []sheetFillArea{{row: 5, exists: true}}
	set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}}, []templateSheetPlan{{name: "Data"}}, newHiddenNames(1))
	fill := newSheetFill(sheetFillOptions{
		sheetName: "Data", areas: areas,
		getPlan:         func() (*rowInsertPlan, error) { return set.planOf(0) },
		moveFormula:     func(text string, where func() string, rule bool) (string, error) { return text, nil },
		addedMergeCount: func() int { return 0 },
	})
	var output strings.Builder
	run := newSheetRun(strings.NewReader(basicFillSheet()), fill, "sheet1.xml", &output)
	if _, more, err := run.advance(); !more || err != nil {
		t.Fatal(more, err)
	}
	run.close()
	if _, more, err := run.advance(); more || err != nil {
		t.Fatal(more, err)
	}
}

func newWaitingRun(t *testing.T, source string) (*sheetRun, sheetRunStep) {
	t.Helper()
	areas := []sheetFillArea{{row: 5, exists: true}}
	set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}}, []templateSheetPlan{{name: "Data"}}, newHiddenNames(1))
	fill := newSheetFill(sheetFillOptions{
		sheetName: "Data", areas: areas,
		getPlan:         func() (*rowInsertPlan, error) { return set.planOf(0) },
		moveFormula:     func(text string, where func() string, rule bool) (string, error) { return text, nil },
		addedMergeCount: func() int { return 0 },
	})
	run := newSheetRun(strings.NewReader(source), fill, "sheet1.xml", io.Discard)
	step, more, err := run.advance()
	if !more || err != nil {
		t.Fatal(more, err)
	}
	return run, step
}

func TestSheetRunCloseReleasesTheGoroutineOfEachRunStoppedAtTheArea(t *testing.T) {
	runtime.GC()
	before := runtime.NumGoroutine()
	for range 2000 {
		run, _ := newWaitingRun(t, basicFillSheet())
		run.close()
	}
	runtime.GC()
	if after := runtime.NumGoroutine(); after > before+5 {
		t.Fatalf("goroutines %d before, %d after", before, after)
	}
}

func TestSheetRunCloseIsSafeInEveryState(t *testing.T) {
	newRun := func(source string) *sheetRun {
		areas := []sheetFillArea{{row: 5, exists: true}}
		set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}}, []templateSheetPlan{{name: "Data"}}, newHiddenNames(1))
		fill := newSheetFill(sheetFillOptions{
			sheetName: "Data", areas: areas,
			getPlan:         func() (*rowInsertPlan, error) { return set.planOf(0) },
			moveFormula:     func(text string, where func() string, rule bool) (string, error) { return text, nil },
			addedMergeCount: func() int { return 0 },
		})
		return newSheetRun(strings.NewReader(source), fill, "sheet1.xml", io.Discard)
	}
	fresh := newRun(basicFillSheet())
	fresh.close()
	fresh.close()
	if _, more, err := fresh.advance(); more || err != nil {
		t.Fatal(more, err)
	}
	finished := newRun(basicFillSheet())
	for {
		step, more, err := finished.advance()
		if err != nil {
			t.Fatal(err)
		}
		if !more {
			break
		}
		io.WriteString(step.output, "<row/>")
	}
	finished.close()
	finished.close()
	broken := newRun(`<worksheet><sheetData><row r="5">`)
	for {
		_, more, err := broken.advance()
		if err != nil {
			break
		}
		if !more {
			t.Fatal("no error")
		}
	}
	broken.close()
	broken.close()
	waiting, _ := newWaitingRun(t, basicFillSheet())
	waiting.close()
	waiting.close()
}

func TestSheetRunStepOutputRefusesAWriteAfterTheNextAdvanceAndAfterClose(t *testing.T) {
	run, step := newWaitingRun(t, basicFillSheet())
	if _, err := io.WriteString(step.output, "<row/>"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run.advance(); err != nil {
		t.Fatal(err)
	}
	count, err := io.WriteString(step.output, "<row/>")
	if !errors.Is(err, errSheetStepClosed) || count != 0 {
		t.Fatal(count, err)
	}
	run.close()
	other, otherStep := newWaitingRun(t, basicFillSheet())
	other.close()
	if _, err := io.WriteString(otherStep.output, "x"); !errors.Is(err, errSheetStepClosed) {
		t.Fatal(err)
	}
}

func TestSheetRowLimit(t *testing.T) {
	if err := sheetRowLimit(MaxRows, 10, 0, 1); err != nil {
		t.Fatal(err)
	}
	if err := sheetRowLimit(MaxRows, 10, 5, MaxRows-14); err != nil {
		t.Fatal(err)
	}
	err := sheetRowLimit(MaxRows, 10, 5, MaxRows-13)
	var failure *SheetRowLimitError
	if !errors.As(err, &failure) || failure.Limit != MaxRows || failure.Rows != MaxRows+1 {
		t.Fatalf("%v", err)
	}
	if err := sheetRowLimit(100, 100, 0, 0); err != nil {
		t.Fatal(err)
	}
}

func TestSheetFillRowLimitOfTheSharedFormulaTable(t *testing.T) {
	rows := `<row r="1"><c r="A1"><f t="shared" ref="A1:A9" si="0">B1</f></c></row>`
	for index := 2; index <= 4; index++ {
		rows += fmt.Sprintf(`<row r="%d"><c r="A%d"><f t="shared" si="0"/></c></row>`, index, index)
	}
	rows += `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
	run := &sheetFillRun{xml: sheetFillSheet(rows, ""), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{1}, tweak: func(options *sheetFillOptions) {
		options.maxExpandedChars = 3
	}}
	_, err := run.run(t)
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeLimit || !strings.Contains(failure.Message, "expand to more than 3 characters") {
		t.Fatalf("%v", err)
	}
}

func TestSheetFillEachTailElementFirstAfterSheetDataMovesTheSameWithAndWithoutNewMerges(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row><row r="9"><c r="A9"><v>1</v></c></row>`
	cases := []struct {
		name   string
		tail   string
		counts int
		far    func(options *sheetFillOptions)
		wanted []string
		absent []string
	}{
		{
			name:   "conditionalFormatting",
			tail:   `<conditionalFormatting sqref="A9"><cfRule type="expression" priority="1"><formula>$A$9&gt;0</formula></cfRule></conditionalFormatting>`,
			counts: 3,
			wanted: []string{`<conditionalFormatting sqref="A11">`, `<formula>$A$11&gt;0</formula>`},
		},
		{
			name:   "rowBreaks",
			tail:   `<rowBreaks count="1" manualBreakCount="1"><brk id="9" max="16383" man="1"/></rowBreaks>`,
			counts: 3,
			wanted: []string{`<rowBreaks count="1" manualBreakCount="1"><brk id="11"`},
		},
		{
			name:   "dataValidations",
			tail:   `<dataValidations count="2"><dataValidation type="list" sqref="A1048570"><formula1>"a,b"</formula1></dataValidation><dataValidation type="list" sqref="A9"><formula1>"c"</formula1></dataValidation></dataValidations>`,
			counts: 12,
			far:    func(options *sheetFillOptions) { options.farValidations = []int{1048570} },
			wanted: []string{`<dataValidations count="1">`, `sqref="A20"`},
			absent: []string{"A1048570"},
		},
		{
			name:   "hyperlinks",
			tail:   `<hyperlinks><hyperlink ref="A9" location="Data!A9"/></hyperlinks>`,
			counts: 3,
			far: func(options *sheetFillOptions) {
				options.hyperlinkCount = 1
				options.hyperlinkRanges = []int{9, 9}
			},
			wanted: []string{`<hyperlink ref="A11" location="Data!A11"/>`},
		},
		{
			name:   "ignoredErrors",
			tail:   `<ignoredErrors><ignoredError sqref="A9" formula="1"/></ignoredErrors>`,
			counts: 3,
			wanted: []string{`<ignoredError sqref="A11" formula="1"/>`},
		},
		{
			name:   "extLst",
			tail:   `<extLst><ext uri="u"><xm:sqref xmlns:xm="v">A9</xm:sqref></ext></extLst>`,
			counts: 3,
			wanted: []string{`<xm:sqref xmlns:xm="v">A11</xm:sqref>`},
		},
		{
			name:   "pageMargins",
			tail:   `<pageMargins left="1" right="1" top="1" bottom="1" header="0" footer="0"/>`,
			counts: 3,
			wanted: []string{`<pageMargins left="1"`},
		},
	}
	areas := []sheetFillArea{{row: 5, exists: true}}
	for _, test := range cases {
		plain, _ := sheetFillRows(t, sheetFillSheet(rows, test.tail), areas, []int{test.counts}, test.far)
		withMerges, _ := sheetFillRows(t, sheetFillSheet(rows, test.tail), areas, []int{test.counts}, func(options *sheetFillOptions) {
			if test.far != nil {
				test.far(options)
			}
			options.addedMergeCount = func() int { return 3 }
			options.writeAddedMerges = func(output io.Writer, _ string) error {
				_, err := io.WriteString(output, `<mergeCell ref="A5:B5"/><mergeCell ref="A6:B6"/><mergeCell ref="A7:B7"/>`)
				return err
			}
		})
		expectContains(t, plain, test.wanted...)
		expectAbsent(t, plain, test.absent...)
		expectContains(t, withMerges, append([]string{`</sheetData><mergeCells count="3"><mergeCell ref="A5:B5"/><mergeCell ref="A6:B6"/><mergeCell ref="A7:B7"/></mergeCells>`}, test.wanted...)...)
		expectAbsent(t, withMerges, test.absent...)
		start := strings.Index(withMerges, "<mergeCells")
		end := strings.Index(withMerges, "</mergeCells>") + len("</mergeCells>")
		if withMerges[:start]+withMerges[end:] != plain {
			t.Fatalf("%s:\n with merges: %s\n plain: %s", test.name, withMerges, plain)
		}
	}
}

func TestSheetFillAFirstTailElementWithNewMergesKeepsItsOwnEditExactly(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row><row r="9"><c r="A9"><v>1</v></c></row>`
	tail := `<conditionalFormatting sqref="A9"><cfRule type="expression" priority="1"><formula>$A$9&gt;0</formula></cfRule></conditionalFormatting>` +
		`<rowBreaks count="1" manualBreakCount="1"><brk id="9" max="16383" man="1"/></rowBreaks>`
	output, _ := sheetFillRows(t, sheetFillSheet(rows, tail), []sheetFillArea{{row: 5, exists: true}}, []int{3}, func(options *sheetFillOptions) {
		options.addedMergeCount = func() int { return 3 }
		options.writeAddedMerges = func(output io.Writer, _ string) error {
			_, err := io.WriteString(output, `<mergeCell ref="A5:B5"/><mergeCell ref="A6:B6"/><mergeCell ref="A7:B7"/>`)
			return err
		}
	})
	expectContains(t, output,
		`<row r="11"><c r="A11"><v>1</v></c></row>`,
		`<conditionalFormatting sqref="A11"><cfRule type="expression" priority="1"><formula>$A$11&gt;0</formula>`,
		`<rowBreaks count="1" manualBreakCount="1"><brk id="11"`)
}

func TestSheetFillMergeLimitIsCheckedBeforeTheRowsAndWithoutMergeCells(t *testing.T) {
	if err := checkMergeLimit(5, maxMergesPerSheet-5); err != nil {
		t.Fatal(err)
	}
	err := checkMergeLimit(5, maxMergesPerSheet-4)
	var failure *WorkbookLimitError
	if !errors.As(err, &failure) || !strings.Contains(failure.Message, "1048577 merged cells") {
		t.Fatalf("%v", err)
	}
	if err := checkMergeLimit(1<<40, 1<<40); err == nil {
		t.Fatal("no error")
	}
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
	run := &sheetFillRun{xml: sheetFillSheet(rows, `<pageMargins left="1"/>`), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{2}, tweak: func(options *sheetFillOptions) {
		options.addedMergeCount = func() int { return maxMergesPerSheet + 4 }
	}}
	_, err = run.run(t)
	if !errors.As(err, &failure) || !strings.Contains(failure.Message, "1048580 merged cells") {
		t.Fatalf("%v", err)
	}
}

func TestSheetFillMergeCountDoesNotSubtractTheDroppedMergesInTheLimit(t *testing.T) {
	rows := `<row r="5">` + sheetFillInline("A5", "{{a}}") + `</row><row r="9">` + sheetFillInline("A9", "t") + `</row>`
	tail := `<mergeCells count="2"><mergeCell ref="A1:B1"/><mergeCell ref="A1048570:B1048570"/></mergeCells>`
	run := &sheetFillRun{xml: sheetFillSheet(rows, tail), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{12}, tweak: func(options *sheetFillOptions) {
		options.mergeCount = 2
		options.farMerges = []int{1048570}
		options.addedMergeCount = func() int { return maxMergesPerSheet - 1 }
		options.writeAddedMerges = func(io.Writer, string) error { return nil }
	}}
	_, err := run.run(t)
	var failure *WorkbookLimitError
	if !errors.As(err, &failure) || !strings.Contains(failure.Message, "1048577 merged cells") {
		t.Fatalf("%v", err)
	}
}

func TestSheetFillRefusesARowNumberThatIsNotAWholeNumberInTheRange(t *testing.T) {
	for _, given := range []string{"0", "-1", "1048577", "1.5", "abc", "", "1e400", "NaN", "99999999999999999999"} {
		rows := `<row r="` + given + `"><c r="A1"><v>1</v></c></row><row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
		run := &sheetFillRun{xml: sheetFillSheet(rows, ""), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{1}, tweak: func(options *sheetFillOptions) {
			options.partName = "xl/worksheets/sheet1.xml"
		}}
		_, err := run.run(t)
		var failure *ReadError
		want := `The sheet "Data" has a row with the number "` + given + `".`
		if !errors.As(err, &failure) || failure.Code != CodeBadValue || failure.Message != want {
			t.Fatalf("%q: %v", given, err)
		}
	}
	for _, given := range []string{"1", "5.0", "1048576", "0x10", "1e1"} {
		rows := `<row r="` + given + `"><c r="A1"><v>1</v></c></row>`
		run := &sheetFillRun{xml: sheetFillSheet(rows, "")}
		if _, err := run.run(t); err != nil {
			t.Fatalf("%q: %v", given, err)
		}
	}
}

func TestSheetFillRefusesASharedIndexThatIsNotAWholeNumber(t *testing.T) {
	sharedRow := func(attribute string) string {
		return `<row r="1"><c r="A1"><f t="shared" ref="A1:A2"` + attribute + `>B1</f></c></row><row r="5">` + sheetFillInline("A5", "{{a}}") + `</row>`
	}
	for _, given := range []string{"1.5", "-2", "NaN", "1e400", "abc", "99999999999999999999"} {
		run := &sheetFillRun{xml: sheetFillSheet(sharedRow(` si="`+given+`"`), ""), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{1}}
		_, err := run.run(t)
		var failure *ReadError
		want := `The sheet "Data" has a shared formula with the index "` + given + `".`
		if !errors.As(err, &failure) || failure.Code != CodeBadValue || failure.Message != want {
			t.Fatalf("%q: %v", given, err)
		}
	}
	for _, attribute := range []string{"", ` si="-1"`, ` si="0"`, ` si="3"`} {
		run := &sheetFillRun{xml: sheetFillSheet(sharedRow(attribute), ""), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{1}}
		if _, err := run.run(t); err != nil {
			t.Fatalf("%q: %v", attribute, err)
		}
	}
}

func TestWholeNumberInNeverConvertsAFloatOutOfRange(t *testing.T) {
	cases := []struct {
		given string
		value int
		valid bool
	}{
		{"7", 7, true}, {"007", 7, true}, {"7.0", 7, true}, {"7.5", 0, false}, {"1e400", 0, false}, {"-1e400", 0, false}, {"NaN", 0, false},
		{"2147483648", 0, false}, {"4294967297", 0, false}, {"1048577", 0, false}, {"0", 0, false},
	}
	for _, test := range cases {
		value, valid := wholeNumberIn([]byte(test.given), 1, maxSheetRows)
		if value != test.value || valid != test.valid {
			t.Fatalf("%q: %d %v", test.given, value, valid)
		}
	}
	if _, valid := wholeNumberIn([]byte("2147483647"), 0, math.MaxInt32); !valid {
		t.Fatal("max int32")
	}
}

func TestSheetRowLimitSumsInInt64(t *testing.T) {
	err := sheetRowLimit(MaxRows, 2_000_000_000, 2_000_000_000, 100_000_000)
	var failure *SheetRowLimitError
	if !errors.As(err, &failure) || failure.Rows <= MaxRows {
		t.Fatalf("%v", err)
	}
	if err := sheetRowLimit(MaxRows, 1, 1, 1); err != nil {
		t.Fatal(err)
	}
}

func TestSheetFillRefusesACellAfterTheLastColumn(t *testing.T) {
	bareCells := func(count int) string {
		var cells strings.Builder
		for index := 0; index < count; index++ {
			cells.WriteString(`<c/>`)
		}
		return cells.String()
	}
	refused := []string{
		`<row r="2">` + bareCells(maxSheetColumns+1) + `</row>`,
		`<row r="2"><c r="XFD2"/><c/><c/></row>`,
		`<row r="2"><c r="XFC2"/><c/><c/></row>`,
	}
	for _, row := range refused {
		run := &sheetFillRun{xml: sheetFillSheet(row+`<row r="5">`+sheetFillInline("A5", "{{a}}")+`</row>`, ""), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{1}}
		_, err := run.run(t)
		var failure *ReadError
		if !errors.As(err, &failure) || failure.Code != CodeLimit || failure.Message != `Row 2 of the sheet "Data" has more than 16384 cells` {
			t.Fatalf("%.40s: %v", row, err)
		}
	}
	allowed := []string{
		`<row r="2">` + bareCells(maxSheetColumns) + `</row>`,
		`<row r="2"><c r="XFC2"/><c/></row>`,
		`<row r="2">` + strings.Repeat(`<c r="A2"/>`, maxSheetColumns+1) + `</row>`,
	}
	for _, row := range allowed {
		run := &sheetFillRun{xml: sheetFillSheet(row+`<row r="5">`+sheetFillInline("A5", "{{a}}")+`</row>`, ""), areas: []sheetFillArea{{row: 5, exists: true}}, counts: []int{1}}
		if _, err := run.run(t); err != nil {
			t.Fatalf("%.40s: %v", row, err)
		}
	}
}

func TestSheetFillAllocationsPerTemplateRowStayLow(t *testing.T) {
	var rows strings.Builder
	rows.WriteString(`<row r="1">` + sheetFillInline("A1", "{{a}}") + `</row>`)
	const below = 2000
	for index := 0; index < below; index++ {
		number := strconv.Itoa(index + 2)
		rows.WriteString(`<row r="` + number + `"><c r="A` + number + `" t="str"><f>A1</f><v>x</v></c><c r="B` + number + `"><v>1</v></c></row>`)
	}
	source := sheetFillSheet(rows.String(), "")
	areas := []sheetFillArea{{row: 1, exists: true}}
	run := func() {
		set := newPlanSet([]planArea{{sheetIndex: 0, row: 1}}, []templateSheetPlan{{name: "Data"}}, newHiddenNames(1))
		fill := newSheetFill(sheetFillOptions{
			sheetName: "Data", areas: areas,
			getPlan:         func() (*rowInsertPlan, error) { return set.planOf(0) },
			moveFormula:     func(text string, where func() string, rule bool) (string, error) { return text, nil },
			addedMergeCount: func() int { return 0 },
		})
		sheet := newSheetRun(strings.NewReader(source), fill, "sheet1.xml", io.Discard)
		defer sheet.close()
		for {
			step, more, err := sheet.advance()
			if err != nil {
				t.Fatal(err)
			}
			if !more {
				return
			}
			io.WriteString(step.output, step.tag.prefix+"1"+step.tag.suffix+"</row>")
			set.setExtra(step.index, 2)
		}
	}
	perRun := testing.AllocsPerRun(5, run)
	if perRow := perRun / below; perRow > 5 {
		t.Fatalf("%.2f allocations per template row", perRow)
	}
}
