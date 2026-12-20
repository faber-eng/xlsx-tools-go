package xlsx

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

func tplPlanSheets() []templateSheetPlan {
	return []templateSheetPlan{{name: "Data", index: 0}, {name: "Other", index: 1}}
}

func tplMove(t *testing.T, set *planSet, text string, options moveOptions) string {
	t.Helper()
	moved, err := set.move(text, options)
	if err != nil {
		t.Fatalf("move %q: %v", text, err)
	}
	return moved
}

func tplMoveError(t *testing.T, set *planSet, text string, options moveOptions) error {
	t.Helper()
	moved, err := set.move(text, options)
	if err == nil {
		t.Fatalf("move %q gave %q and no error", text, moved)
	}
	return err
}

func TestPlanSetFlagsDoNotLeakFromOneFormulaToTheNext(t *testing.T) {
	set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}}, tplPlanSheets(), newHiddenNames(1))
	set.setExtra(0, 2)
	err := tplMoveError(t, set, "SUM(Data:Other!A1:A9)", moveOptions{owner: 1, where: `cell A1 on the sheet "Other"`, inside: -1})
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "cell A1")
	if got := tplMove(t, set, "Data!A9", moveOptions{owner: 1, where: `cell A2 on the sheet "Other"`, inside: -1}); got != "Data!A11" {
		t.Fatalf("after the 3-D refusal: %q", got)
	}
	long := strings.Repeat("Data!A9+", 1023) + "Data!A9"
	err = tplMoveError(t, set, long, moveOptions{owner: 1, where: `cell A3 on the sheet "Other"`, inside: -1})
	tplExpectReadError(t, err, CodeLimit, "cell A3", "longer than 8192 characters after the rows moved")
	if got := tplMove(t, set, "Data!A9", moveOptions{owner: 1, where: `cell A4 on the sheet "Other"`, inside: -1}); got != "Data!A11" {
		t.Fatalf("after the length refusal: %q", got)
	}
	err = tplMoveError(t, set, "SUM(Data:Other!A1:A9)", moveOptions{owner: 1, where: `cell A5 on the sheet "Other"`, inside: -1})
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "cell A5")
	if strings.Contains(err.Error(), "cell A1") {
		t.Fatalf("the message blames an earlier cell: %v", err)
	}
	for _, entry := range set.sheetPlans {
		if entry.low.threeDHit || entry.low.formulaTooLong || entry.high.threeDHit || entry.high.formulaTooLong {
			t.Fatal("a flag stays on after move")
		}
	}
}

func TestPlanSetFormulaAfterAFailureIsNotBlamedForTheFailure(t *testing.T) {
	set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}}, tplPlanSheets(), newHiddenNames(1))
	set.setExtra(0, 1)
	for index := 0; index < 3; index++ {
		where := fmt.Sprintf("cell A%d on the sheet \"Other\"", index+1)
		err := tplMoveError(t, set, "Data:Other!A1", moveOptions{owner: 1, where: where, inside: -1})
		tplExpectTemplateError(t, err, TemplateUnsupportedFeature, where)
		if got := tplMove(t, set, "Data!B7", moveOptions{owner: 1, where: where, inside: -1}); got != "Data!B8" {
			t.Fatalf("clean formula after refusal %d: %q", index, got)
		}
	}
}

func TestPlanSetMovesWithKnownAreas(t *testing.T) {
	sheets := []templateSheetPlan{{name: "Summary"}, {name: "Data"}}
	set := newPlanSet([]planArea{{sheetIndex: 1, row: 5}}, sheets, newHiddenNames(1))
	set.setExtra(0, 2)
	cases := map[string]string{
		"SUM(Data!B5:B5)": "SUM(Data!B5:B7)",
		"Data!B6":         "Data!B8",
		"Data!B4":         "Data!B4",
		"Data!B5":         "Data!B5",
		"SUM(B1:B2)":      "SUM(B1:B2)",
	}
	for text, want := range cases {
		if got := tplMove(t, set, text, moveOptions{owner: 0, where: "x", inside: -1}); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
	if got := tplMove(t, set, "SUM(B5:B6)+B9", moveOptions{owner: 1, where: "x", inside: -1}); got != "SUM(B5:B8)+B11" {
		t.Errorf("own sheet: %q", got)
	}
	if got := tplMove(t, set, "SUM(B5:B5)", moveOptions{owner: 1, where: "x", inside: 0}); got != "SUM(B5:B5)" {
		t.Errorf("running total in the area row: %q", got)
	}
	if len(set.names.definitions) != 0 {
		t.Fatal("a known plan made a hidden name")
	}
}

func TestPlanSetReturnsTheTextWhenThereIsNothingToMove(t *testing.T) {
	empty := newPlanSet(nil, tplPlanSheets(), newHiddenNames(1))
	if got := tplMove(t, empty, "Data!A9", moveOptions{owner: 1, inside: -1}); got != "Data!A9" {
		t.Fatalf("no areas: %q", got)
	}
	set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}}, tplPlanSheets(), newHiddenNames(1))
	set.setExtra(0, 3)
	if got := tplMove(t, set, "", moveOptions{owner: 1, inside: -1}); got != "" {
		t.Fatalf("empty text: %q", got)
	}
	if got := tplMove(t, set, "A9+1", moveOptions{owner: 1, inside: -1}); got != "A9+1" {
		t.Fatalf("a formula of another sheet without a sheet name: %q", got)
	}
}

func TestPlanSetAnUnknownAreaGivesHiddenNamesAndEqualReferencesShareOne(t *testing.T) {
	set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}}, tplPlanSheets(), newHiddenNames(1))
	options := moveOptions{owner: 0, where: "x", inside: -1}
	if got := tplMove(t, set, "SUM(B5:B5)", options); got != "SUM(_fill_1)" {
		t.Fatalf("total: %q", got)
	}
	if got := tplMove(t, set, "SUM(B5:B5)*2", options); got != "SUM(_fill_1)*2" {
		t.Fatalf("same reference: %q", got)
	}
	if got := tplMove(t, set, "B6+1", options); got != "_fill_2+1" {
		t.Fatalf("single cell below: %q", got)
	}
	if got := tplMove(t, set, "B2", options); got != "B2" {
		t.Fatalf("cell above: %q", got)
	}
	if got := tplMove(t, set, "Data!B9+Other!B9", moveOptions{owner: 1, where: "x", inside: -1}); got != "_fill_3+Other!B9" {
		t.Fatalf("sheet prefix: %q", got)
	}
	want := []hiddenNameDefinition{
		{"_fill_1", "'Data'!$B$5:$B$5"},
		{"_fill_2", "'Data'!$B$6"},
		{"_fill_3", "Data!$B$9"},
	}
	if len(set.names.definitions) != len(want) {
		t.Fatalf("definitions %+v", set.names.definitions)
	}
	for index, definition := range want {
		if set.names.definitions[index] != definition {
			t.Errorf("definition %d: %+v, want %+v", index, set.names.definitions[index], definition)
		}
	}
}

func TestPlanSetAKnownAreaBesideAnUnknownOneNamesOnlyTheUnknown(t *testing.T) {
	set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}, {sheetIndex: 0, row: 20}}, tplPlanSheets(), newHiddenNames(1))
	set.setExtra(0, 2)
	if set.allKnown() || !set.isKnown(0) || set.isKnown(1) {
		t.Fatal("known state")
	}
	options := moveOptions{owner: 1, where: "x", inside: -1}
	if got := tplMove(t, set, "Data!B6", options); got != "Data!B8" {
		t.Fatalf("between the areas: %q", got)
	}
	if got := tplMove(t, set, "Data!B21", options); got != "_fill_1" {
		t.Fatalf("below the unknown area: %q", got)
	}
	set.setExtra(1, 1)
	if !set.allKnown() {
		t.Fatal("all areas are set")
	}
	if got := tplMove(t, set, "Data!B21", options); got != "Data!B24" {
		t.Fatalf("after the last area is known: %q", got)
	}
}

func TestPlanSetHiddenNameNumberStartsAfterTheTemplateNames(t *testing.T) {
	set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}}, tplPlanSheets(), newHiddenNames(8))
	if got := tplMove(t, set, "SUM(A5:A5)", moveOptions{owner: 0, where: "x", inside: -1}); got != "SUM(_fill_8)" {
		t.Fatalf("name: %q", got)
	}
}

func TestPlanSetTemplateRowRefusesARelativeReferenceBelow(t *testing.T) {
	set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}}, tplPlanSheets(), newHiddenNames(1))
	err := tplMoveError(t, set, "A5/A6", moveOptions{owner: 0, where: "cell B5 on the sheet \"Data\"", inside: 0, template: true})
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "cell B5", "area row and has a relative reference to a row below the area (A6)", "$A$6", "absolute")
	if got := tplMove(t, set, "A5/$A$6", moveOptions{owner: 0, where: "x", inside: 0, template: true}); got != "A5/_fill_1" {
		t.Fatalf("absolute reference: %q", got)
	}
	if got := tplMove(t, set, "A5*2", moveOptions{owner: 0, where: "x", inside: 0, template: true}); got != "A5*2" {
		t.Fatalf("own row: %q", got)
	}
}

func TestPlanSetRuleRefusesARelativeReferenceToAnUnknownArea(t *testing.T) {
	sheets := []templateSheetPlan{{name: "First"}, {name: "Second"}}
	set := newPlanSet([]planArea{{sheetIndex: 1, row: 5}}, sheets, newHiddenNames(1))
	err := tplMoveError(t, set, "Second!B6>1", moveOptions{owner: 0, where: `rule or validation on the sheet "First" (range A1:A3)`, inside: -1, rule: true})
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "relative reference", "(B6)", "A1:A3", "for example $B$6", "earlier sheet")
	if got := tplMove(t, set, "Second!$B$6>1", moveOptions{owner: 0, where: "x", inside: -1, rule: true}); got != "_fill_1>1" {
		t.Fatalf("absolute reference: %q", got)
	}
}

func TestPlanSetNamerErrorComesBeforeAThreeDRefusal(t *testing.T) {
	sheets := []templateSheetPlan{{name: "First"}, {name: "Second"}}
	set := newPlanSet([]planArea{{sheetIndex: 1, row: 5}}, sheets, newHiddenNames(1))
	err := tplMoveError(t, set, "SUM(First:Second!A1)+Second!B6", moveOptions{owner: 0, where: "x", inside: -1, rule: true})
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "relative reference")
}

func TestPlanSetHiddenNameLimits(t *testing.T) {
	names := newHiddenNames(1)
	for index := 0; index < maxHiddenNames; index++ {
		if _, err := names.nameFor(fmt.Sprintf("Data!$A$%d", index+1)); err != nil {
			t.Fatalf("name %d: %v", index, err)
		}
	}
	if name, err := names.nameFor("Data!$A$1"); err != nil || name != "_fill_1" {
		t.Fatalf("a known reference at the cap: %q %v", name, err)
	}
	_, err := names.nameFor("Data!$B$1")
	tplExpectReadError(t, err, CodeLimit, "more than 65536 hidden names")

	last := newHiddenNames(maxHiddenNameNumber - 1)
	if name, err := last.nameFor("Data!$A$1"); err != nil || name != "_fill_999999999999999" {
		t.Fatalf("the last number: %q %v", name, err)
	}
	_, err = last.nameFor("Data!$A$2")
	tplExpectReadError(t, err, CodeLimit, "_fill_<n>", "limit is 999999999999999")
}

func TestPlanSetHiddenNameLimitStopsAMoveAtOnce(t *testing.T) {
	set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}}, tplPlanSheets(), newHiddenNames(maxHiddenNameNumber))
	err := tplMoveError(t, set, "SUM(A5:A5)+SUM(A6:A6)", moveOptions{owner: 0, where: "x", inside: -1})
	tplExpectReadError(t, err, CodeLimit, "_fill_<n>")
}

func TestPlanSetOffsetsAndPlans(t *testing.T) {
	areas := []planArea{{sheetIndex: 0, row: 5}, {sheetIndex: 0, row: 10}, {sheetIndex: 1, row: 3}}
	set := newPlanSet(areas, tplPlanSheets(), newHiddenNames(1))
	set.setExtra(0, 4)
	set.setExtra(1, 2)
	set.setExtra(2, 7)
	if set.offsetOf(0) != 0 || set.offsetOf(1) != 4 || set.offsetOf(2) != 0 {
		t.Fatalf("offsets %d %d %d", set.offsetOf(0), set.offsetOf(1), set.offsetOf(2))
	}
	if set.extraRowsOnSheet(0) != 6 || set.extraRowsOnSheet(1) != 7 || set.extraRowsOnSheet(2) != 0 {
		t.Fatalf("extra rows %d %d %d", set.extraRowsOnSheet(0), set.extraRowsOnSheet(1), set.extraRowsOnSheet(2))
	}
	plan, err := set.planOf(0)
	if err != nil || plan == nil || movedRow(11, plan) != 17 || movedRow(10, plan) != 14 || movedRow(5, plan) != 5 {
		t.Fatalf("plan of sheet 0: %+v %v", plan, err)
	}
	if none, err := set.planOf(5); err != nil || none != nil {
		t.Fatalf("plan of a sheet without an area: %v %v", none, err)
	}
	set.setExtra(1, 0)
	plan, _ = set.planOf(0)
	if movedRow(11, plan) != 15 {
		t.Fatalf("the plan is not rebuilt after setExtra: %d", movedRow(11, plan))
	}
}

func TestPlanSetAreasOnTwoSheetsAndThreeDRule(t *testing.T) {
	sheets := []templateSheetPlan{{name: "Items"}, {name: "Payments"}, {name: "Notes"}}
	set := newPlanSet([]planArea{{sheetIndex: 0, row: 3}, {sheetIndex: 1, row: 3}}, sheets, newHiddenNames(1))
	options := moveOptions{owner: 0, where: "x", inside: -1}
	if got := tplMove(t, set, "SUM(Payments!B3:B3)", options); got != "SUM(_fill_1)" {
		t.Fatalf("first: %q", got)
	}
	if got := tplMove(t, set, "SUM(A3:A3)", options); got != "SUM(_fill_2)" {
		t.Fatalf("second: %q", got)
	}
	want := []hiddenNameDefinition{{"_fill_1", "Payments!$B$3:$B$3"}, {"_fill_2", "'Items'!$A$3:$A$3"}}
	for index, definition := range want {
		if set.names.definitions[index] != definition {
			t.Errorf("definition %d: %+v, want %+v", index, set.names.definitions[index], definition)
		}
	}

	rule := threeDRule(sheets, "Payments")
	cases := []struct {
		first, last string
		want        bool
	}{
		{"Items", "Notes", true},
		{"Notes", "Items", true},
		{"Items", "Payments", true},
		{"Payments", "Payments", true},
		{"Items", "Items", false},
		{"Notes", "Notes", false},
		{"payments", "ITEMS", true},
		{"Gone", "Notes", false},
		{"Gone", "Payments", true},
		{"Notes", "gone", false},
	}
	for _, item := range cases {
		if got := rule(item.first, item.last); got != item.want {
			t.Errorf("%s:%s is %v, want %v", item.first, item.last, got, item.want)
		}
	}
}

func TestPlanSetQuotedSheetNames(t *testing.T) {
	if got := quoteSheetName("it's"); got != "'it''s'" {
		t.Fatalf("quote %q", got)
	}
	sheets := []templateSheetPlan{{name: "Sales Q1"}, {name: "It's"}}
	set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}}, sheets, newHiddenNames(1))
	if got := tplMove(t, set, "SUM(A5:A5)", moveOptions{owner: 0, where: "x", inside: -1}); got != "SUM(_fill_1)" {
		t.Fatalf("own sheet: %q", got)
	}
	if got := tplMove(t, set, "'Sales Q1'!A9", moveOptions{owner: 1, where: "x", inside: -1}); got != "_fill_2" {
		t.Fatalf("other sheet: %q", got)
	}
	if set.names.definitions[0].reference != "'Sales Q1'!$A$5:$A$5" || set.names.definitions[1].reference != "'Sales Q1'!$A$9" {
		t.Fatalf("definitions %+v", set.names.definitions)
	}
}

func TestPlanSetSingleCellGrowsForChartData(t *testing.T) {
	set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}}, tplPlanSheets(), newHiddenNames(1))
	set.setExtra(0, 2)
	if got := tplMove(t, set, "Data!$C$5", moveOptions{owner: -1, where: "x", inside: -1, singleCellGrows: true}); got != "Data!$C$5:$C$7" {
		t.Fatalf("series data: %q", got)
	}
	if got := tplMove(t, set, "Data!$C$5", moveOptions{owner: -1, where: "x", inside: -1}); got != "Data!$C$5" {
		t.Fatalf("series name: %q", got)
	}
}

func TestPlanSetsOfManyGoroutinesAreIndependent(t *testing.T) {
	var group sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		group.Add(1)
		go func(extra int) {
			defer group.Done()
			set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}}, tplPlanSheets(), newHiddenNames(1))
			set.setExtra(0, extra)
			for round := 0; round < 200; round++ {
				moved, err := set.move("SUM(Data!A5:A9)+Data!A10", moveOptions{owner: 1, where: "x", inside: -1})
				want := fmt.Sprintf("SUM(Data!A5:A%d)+Data!A%d", 9+extra, 10+extra)
				if err != nil || moved != want {
					t.Errorf("worker %d: %q %v, want %q", extra, moved, err, want)
					return
				}
			}
		}(worker)
	}
	group.Wait()
}

func TestTemplateRangeMoves(t *testing.T) {
	plan, err := newRowInsertPlan([]insertPoint{{row: 5, extra: 2}, {row: 20, extra: 3}}, "Data")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"A1":                "A1",
		"A5":                "A5:A7",
		"A6":                "A8",
		"A4:A5":             "A4:A7",
		"B5:C19":            "B5:C21",
		"B6:C21":            "B8:C26",
		"A5 A6:B7 junk C20": "A5:A7 A8:B9 junk C22:C25",
		"  A9   ":           "A11",
		"A1:A1048576":       "A1:A1048576",
		"1:3":               "1:3",
	}
	for text, want := range cases {
		if got := moveRangeList(text, plan); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
	if got := moveRangeList("A1048575", plan); got != "" {
		t.Errorf("a range that leaves the sheet stays: %q", got)
	}
	if got := moveRangeList("A1 A1048575 B2", plan); got != "A1 B2" {
		t.Errorf("a range that leaves the sheet is dropped: %q", got)
	}
	if got := moveRangeList("A5\u00a0A9", plan); got != "A5:A7 A11" {
		t.Errorf("no-break space: %q", got)
	}
	empty, _ := newRowInsertPlan(nil, "Data")
	if got := moveRangeList("A5  A6", empty); got != "A5  A6" {
		t.Errorf("a plan without points keeps the text: %q", got)
	}
	if movedRow(5, plan) != 5 || movedRow(6, plan) != 8 || movedRow(21, plan) != 26 {
		t.Errorf("movedRow %d %d %d", movedRow(5, plan), movedRow(6, plan), movedRow(21, plan))
	}
	bounds, kept := movedBounds(rangeBounds{firstColumn: 2, firstRow: 1, lastColumn: 3, lastRow: maxSheetRows}, plan)
	if !kept || bounds.lastRow != maxSheetRows || bounds.firstRow != 1 {
		t.Errorf("a range to the last row stays there: %+v %v", bounds, kept)
	}
	if text := formatRange(rangeBounds{firstColumn: 1, firstRow: 2, lastColumn: 1, lastRow: 2}); text != "A2" {
		t.Errorf("single cell %q", text)
	}
	if text := formatRange(rangeBounds{firstColumn: 27, firstRow: 2, lastColumn: 28, lastRow: 9}); text != "AA2:AB9" {
		t.Errorf("range %q", text)
	}
}

func TestTemplateSharedFormulaTableLimits(t *testing.T) {
	table := newSharedFormulaTable(1<<30, "Data")
	for index := 0; index < maxSharedFormulas; index++ {
		if err := table.register(index, 1, 1, "A1", "", false); err != nil {
			t.Fatalf("master %d: %v", index, err)
		}
	}
	tplExpectReadError(t, table.register(maxSharedFormulas, 1, 1, "A1", "", false), CodeLimit, "more than 65,536 shared formulas at one time")
	if err := table.register(7, 1, 1, "A1+1", "", false); err != nil {
		t.Fatalf("a master with a known index replaces the old one: %v", err)
	}

	big := newSharedFormulaTable(1<<30, "Data")
	text := strings.Repeat("A1+", 2700) + "A1"
	var failure error
	registered := 0
	for index := 0; index < maxSharedFormulas && failure == nil; index++ {
		failure = big.register(index, 1, 1, text, "", false)
		registered++
	}
	tplExpectReadError(t, failure, CodeLimit, "more than 33,554,432 bytes of shared formulas")
	if registered >= maxSharedFormulas || big.bytes > maxSharedFormulaBytes {
		t.Fatalf("registered %d, bytes %d", registered, big.bytes)
	}
}

func TestTemplateSharedFormulaTableUnsharingGrowthCountsUnits(t *testing.T) {
	table := newSharedFormulaTable(20, "Data")
	if err := table.register(0, 1, 1, "\u00e9A1", "", false); err != nil {
		t.Fatal(err)
	}
	for row := 2; row < 12; row++ {
		_, _, err := table.expand(0, row, 1)
		if err != nil {
			tplExpectReadError(t, err, CodeLimit, `expand to more than 20 characters. The count passed the limit in the sheet "Data"`)
			return
		}
	}
	t.Fatal("the growth limit did not stop the table")
}

func tplPlanOpen(t *testing.T, source tplPackage, options TemplateOptions) error {
	t.Helper()
	_, err := tplOpen(t, source.build(t), options)
	return err
}

func tplSheet2(formula string) string {
	return `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData><row r="1"><c r="A1"><f>` + formula + `</f></c></row></sheetData></worksheet>`
}

func TestTemplateOpenRefusesAThreeDReferenceThatIncludesTheAreaSheet(t *testing.T) {
	err := tplPlanOpen(t, tplFullTemplate(tplFullOptions{sheet2: tplSheet2("SUM(Data:Summary!A1:A9)")}), tplFullOpen)
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "3-D reference", "cell A1", `"Summary"`, "Fix:")

	err = tplPlanOpen(t, tplFullTemplate(tplFullOptions{sheet2: tplSheet2("SUM(Summary:Data!A1:A9)")}), tplFullOpen)
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "3-D reference")

	if err := tplPlanOpen(t, tplFullTemplate(tplFullOptions{sheet2: tplSheet2("SUM(Summary:Summary!A1:A9)")}), tplFullOpen); err != nil {
		t.Fatalf("a 3-D reference that does not include the area sheet: %v", err)
	}
}

func TestTemplateOpenRefusesAThreeDReferenceOfAHyperlinkAChartAndADefinedName(t *testing.T) {
	hyperlink := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData><hyperlinks><hyperlink ref="A1" location="Data:Summary!A1"/></hyperlinks></worksheet>`
	err := tplPlanOpen(t, tplFullTemplate(tplFullOptions{sheet2: hyperlink}), tplFullOpen)
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "3-D reference", `hyperlink on the sheet "Summary"`)

	chart := `<?xml version="1.0"?><c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart><c:plotArea><c:barChart><c:ser><c:val><c:numRef><c:f>Data:Summary!$C$5:$C$5</c:f></c:numRef></c:val></c:ser></c:barChart></c:plotArea></c:chart></c:chartSpace>`
	err = tplPlanOpen(t, tplFullTemplate(tplFullOptions{extraParts: map[string]string{"xl/charts/chart1.xml": chart}}), tplFullOpen)
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "3-D reference", "part xl/charts/chart1.xml")

	source := tplFullTemplate(tplFullOptions{})
	source.parts["xl/workbook.xml"] = strings.Replace(source.parts["xl/workbook.xml"], `<definedName name="Total">Data!$C$6</definedName>`, `<definedName name="Total">SUM(Data:Summary!$C$6)</definedName>`, 1)
	err = tplPlanOpen(t, source, tplFullOpen)
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "3-D reference", "part xl/workbook.xml")
}

func TestTemplateOpenRefusesAThreeDReferenceWithTheDottedCapitalI(t *testing.T) {
	source := tplFullTemplate(tplFullOptions{sheet2: tplSheet2("SUM('\u0130stanbul:Summary'!A1:A9)")})
	source.parts["xl/workbook.xml"] = strings.Replace(source.parts["xl/workbook.xml"], `<sheet name="Data"`, `<sheet name="`+"\u0130stanbul"+`"`, 1)
	source.parts["xl/workbook.xml"] = strings.ReplaceAll(source.parts["xl/workbook.xml"], "Data!", "'\u0130stanbul'!")
	err := tplPlanOpen(t, source, TemplateOptions{Area: CellArea("\u0130stanbul", "A5")})
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "3-D reference")
}

func TestTemplateOpenRefusesARelativeReferenceOfARuleToAnAreaOnALaterSheet(t *testing.T) {
	first := `<row r="5">` + tplInline("A5", "{{a.x}}") + `</row>`
	second := `<row r="5">` + tplInline("A5", "{{b.y}}") + `</row><row r="6"><c r="B6"><v>1</v></c></row>`
	rule := `<conditionalFormatting sqref="A1:A3"><cfRule type="expression" priority="1"><formula>Two!B6&gt;1</formula></cfRule></conditionalFormatting>`
	err := tplPlanOpen(t, tplTwoSheets(first, second, rule, ""), TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "relative reference", "B6", "A1:A3", "absolute", "earlier sheet")

	absolute := strings.Replace(rule, "Two!B6", "Two!$B$6", 1)
	if err := tplPlanOpen(t, tplTwoSheets(first, second, absolute, ""), TemplateOptions{}); err != nil {
		t.Fatalf("an absolute reference: %v", err)
	}
	validation := `<dataValidations count="1"><dataValidation type="custom" sqref="A1"><formula1>Two!B6</formula1></dataValidation></dataValidations>`
	err = tplPlanOpen(t, tplTwoSheets(first, second, validation, ""), TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "relative reference", "range A1")

	earlier := `<conditionalFormatting sqref="A1:A3"><cfRule type="expression" priority="1"><formula>One!B6&gt;1</formula></cfRule></conditionalFormatting>`
	if err := tplPlanOpen(t, tplTwoSheets(first, second, "", earlier), TemplateOptions{}); err != nil {
		t.Fatalf("a rule on a later sheet than the area: %v", err)
	}
}

func TestTemplateOpenRefusesARelativeReferenceBelowTheAreaInTheAreaRow(t *testing.T) {
	source := tplWithRows(tplAreaRow(`<c r="D5"><f>B9</f></c>`)+`<row r="9"><c r="B9"><v>1</v></c></row>`, tplSheetEnd, tplFullOptions{})
	tplExpectFullOpenError(t, source, TemplateUnsupportedFeature, "D5", "relative reference", "B9", "absolute")

	one := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`<c r="B5"><f>A5/A6</f></c></row><row r="6"><c r="A6"><v>10</v></c></row>`, tplSheetOptions{})
	err := tplPlanOpen(t, one, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateUnsupportedFeature, "cell B5", "A6", "$A$6")

	absolute := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`<c r="B5"><f>A5/$A$6</f></c></row><row r="6"><c r="A6"><v>10</v></c></row>`, tplSheetOptions{})
	if err := tplPlanOpen(t, absolute, TemplateOptions{}); err != nil {
		t.Fatalf("an absolute reference below: %v", err)
	}
}

func TestTemplateOpenAllowsATemplateRowOfALaterAreaWithReferencesToItsOwnRow(t *testing.T) {
	rows := `<row r="5">` + tplInline("A5", "{{a.v}}") + `</row><row r="6"><c r="A6"><f>SUM(A5:A5)</f></c></row>` +
		`<row r="10">` + tplInline("A10", "{{b.v}}") + `<c r="B10"><f>A10*2</f></c><c r="C10"><f>A10/$A$11</f></c></row><row r="11"><c r="A11"><f>SUM(A10:A10)</f></c></row>`
	template := tplMustOpen(t, tplOneSheet(rows, tplSheetOptions{}).build(t), TemplateOptions{})
	if got := len(template.Areas()); got != 2 {
		t.Fatalf("areas %d", got)
	}
}

func TestTemplateOpenRefusesAFormulaThatIsTooLongAfterTheRowsMove(t *testing.T) {
	long := strings.Repeat("Data!A9+", 1023) + "Data!A9"
	err := tplPlanOpen(t, tplFullTemplate(tplFullOptions{sheet2: tplSheet2(long)}), tplFullOpen)
	tplExpectReadError(t, err, CodeLimit, `cell A1 on the sheet "Summary"`, "longer than 8192 characters after the rows moved")

	fits := strings.Repeat("Data!A9+", 900) + "Data!A9"
	if err := tplPlanOpen(t, tplFullTemplate(tplFullOptions{sheet2: tplSheet2(fits)}), tplFullOpen); err != nil {
		t.Fatalf("a formula that still fits: %v", err)
	}
}

func tplPlanOf(t *testing.T, template *Template) *templatePlan {
	t.Helper()
	choices, err := deriveAreas(template.base, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := analyzeAreas(template.base, choices)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestTemplateAnalysisMarksTheAffectedParts(t *testing.T) {
	table := `<?xml version="1.0"?><table xmlns="` + tplMainNS + `" id="1" name="Sales" displayName="Sales" ref="A4:C5"><tableColumns count="3"><tableColumn id="1" name="date"/><tableColumn id="2" name="item"/><tableColumn id="3" name="qty"><calculatedColumnFormula>Data!C9</calculatedColumnFormula></tableColumn></tableColumns></table>`
	source := tplFullTemplate(tplFullOptions{extraParts: map[string]string{"xl/tables/table1.xml": table}})
	template := tplMustOpen(t, source.build(t), tplFullOpen)
	plan := tplPlanOf(t, template)
	for part, kind := range map[string]string{
		"xl/worksheets/sheet2.xml": "sheet",
		"xl/charts/chart1.xml":     "chart",
		"xl/tables/table1.xml":     "table",
		"xl/drawings/drawing1.xml": "drawing",
	} {
		if plan.candidateParts[part] != kind {
			t.Errorf("%s is %q, want %q", part, plan.candidateParts[part], kind)
		}
	}
	if plan.otherSheetParts[1] != "xl/worksheets/sheet2.xml" || len(plan.otherSheetParts) != 1 {
		t.Errorf("other sheet parts %v", plan.otherSheetParts)
	}
	if _, owned := plan.partOwners["xl/tables/table1.xml"]; !owned {
		t.Error("the table has no owner")
	}
}

func TestTemplateAnalysisKeepsAPartThatNothingMovesOutOfTheCandidates(t *testing.T) {
	plain := `<?xml version="1.0"?><table xmlns="` + tplMainNS + `" id="1" name="Sales" displayName="Sales" ref="A4:C5"><tableColumns count="3"><tableColumn id="1" name="date"/><tableColumn id="2" name="item"/><tableColumn id="3" name="qty"><calculatedColumnFormula>Data!C3</calculatedColumnFormula></tableColumn></tableColumns></table>`
	chart := `<?xml version="1.0"?><c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart><c:plotArea><c:barChart><c:ser><c:val><c:numRef><c:f>Elsewhere!$C$5:$C$5</c:f></c:numRef></c:val></c:ser></c:barChart></c:plotArea></c:chart></c:chartSpace>`
	sheet2 := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData></worksheet>`
	source := tplFullTemplate(tplFullOptions{
		sheet2:     sheet2,
		extraParts: map[string]string{"xl/tables/table1.xml": plain, "xl/charts/chart1.xml": chart},
	})
	template := tplMustOpen(t, source.build(t), tplFullOpen)
	plan := tplPlanOf(t, template)
	if kind, found := plan.candidateParts["xl/charts/chart1.xml"]; found {
		t.Errorf("the chart is a candidate: %q", kind)
	}
	if kind := plan.candidateParts["xl/tables/table1.xml"]; kind != "table" {
		t.Errorf("the table of the area sheet is always a candidate: %q", kind)
	}
	if len(plan.otherSheetParts) != 0 {
		t.Errorf("a sheet without a formula is a candidate: %v", plan.otherSheetParts)
	}
}

func TestTemplateAnalysisScansASheetWithOnlyCrossSheetFormulasWithoutAreaChecks(t *testing.T) {
	sheet2 := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData><row r="1"><c r="A1"><f>Data!C3</f></c><c r="B1"><f>Data!C9</f></c></row></sheetData><oleObjects><oleObject progId="x" shapeId="1"/></oleObjects></worksheet>`
	template := tplMustOpen(t, tplFullTemplate(tplFullOptions{sheet2: sheet2}).build(t), tplFullOpen)
	plan := tplPlanOf(t, template)
	if plan.otherSheetParts[1] != "xl/worksheets/sheet2.xml" {
		t.Errorf("other sheet parts %v", plan.otherSheetParts)
	}
}

func TestTemplateOpenNamesTheSheetOfAFormulaThatIsNotAffected(t *testing.T) {
	sheet2 := tplSheet2("Data!C3+1")
	template := tplMustOpen(t, tplFullTemplate(tplFullOptions{sheet2: sheet2}).build(t), tplFullOpen)
	plan := tplPlanOf(t, template)
	if plan.otherSheetParts[1] != "xl/worksheets/sheet2.xml" || plan.candidateParts["xl/worksheets/sheet2.xml"] != "sheet" {
		t.Errorf("a sheet with a formula is rewritten on every fill: %v %v", plan.otherSheetParts, plan.candidateParts)
	}
}

func TestTemplateAnalysisMarksATableOfAnotherSheetOnlyWhenItsFormulaMoves(t *testing.T) {
	driftTable := func(formula string) string {
		return `<?xml version="1.0"?><table xmlns="` + tplMainNS + `" id="1" name="Other" displayName="Other" ref="A1:B2"><tableColumns count="2"><tableColumn id="1" name="a"/><tableColumn id="2" name="b"><calculatedColumnFormula>` + formula + `</calculatedColumnFormula></tableColumn></tableColumns><totalsRowFormula>` + formula + `</totalsRowFormula></table>`
	}
	drawingOnly := `<Relationship Id="rId1" Type="` + tplRelNS + `/drawing" Target="../drawings/drawing1.xml"/>`
	moved := tplFullTemplate(tplFullOptions{sheet1Rels: drawingOnly, extraParts: map[string]string{"xl/tables/table1.xml": driftTable("Data!C9")}})
	plan := tplPlanOf(t, tplMustOpen(t, moved.build(t), tplFullOpen))
	if plan.candidateParts["xl/tables/table1.xml"] != "table" {
		t.Errorf("a table whose formula moves: %q", plan.candidateParts["xl/tables/table1.xml"])
	}
	if _, owned := plan.partOwners["xl/tables/table1.xml"]; owned {
		t.Error("the table has an owner on the area sheet")
	}
	still := tplFullTemplate(tplFullOptions{sheet1Rels: drawingOnly, extraParts: map[string]string{"xl/tables/table1.xml": driftTable("Data!C3")}})
	plan = tplPlanOf(t, tplMustOpen(t, still.build(t), tplFullOpen))
	if kind, found := plan.candidateParts["xl/tables/table1.xml"]; found {
		t.Errorf("a table whose formula stays: %q", kind)
	}
}
