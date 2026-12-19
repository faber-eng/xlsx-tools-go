package xlsx

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const insertTarget = "Sheet1"

var insertArea = []insertPoint{{row: 5, extra: 99}}

func insertWith(t testing.TB, text string, points []insertPoint, owner bool, inside int, target string) string {
	t.Helper()
	plan, err := newRowInsertPlan(points, target)
	if err != nil {
		t.Fatal(err)
	}
	result, err := insertRows(compileFormulaWithPrefixes(text), plan, owner, inside, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func insert(t testing.TB, text string, points []insertPoint) string {
	t.Helper()
	return insertWith(t, text, points, true, -1, insertTarget)
}

func insertAs(t testing.TB, text string, points []insertPoint, owner bool) string {
	t.Helper()
	return insertWith(t, text, points, owner, -1, insertTarget)
}

func expectInsert(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestInsertRowsExamplesOfTheDesign(t *testing.T) {
	expectInsert(t, insert(t, "SUM(D5:D5)", insertArea), "SUM(D5:D104)")
	expectInsert(t, insert(t, "$D$6", insertArea), "$D$105")
	expectInsert(t, insert(t, "D4:D5", insertArea), "D4:D104")
	expectInsert(t, insert(t, "D1:D3", insertArea), "D1:D3")
	expectInsert(t, insert(t, "D:D", insertArea), "D:D")
	expectInsert(t, insert(t, "SUM(Sales[Amount])", insertArea), "SUM(Sales[Amount])")
	expectInsert(t, insertWith(t, "B5*C5", insertArea, true, 0, insertTarget), "B5*C5")
	expectInsert(t, insertWith(t, "D5/$D$6", insertArea, true, 0, insertTarget), "D5/$D$105")
}

func TestInsertRowsInsideRuleKeepsTheEndOfARangeAtTheTemplateRowAndShiftFormulaMakesARunningTotal(t *testing.T) {
	inside := insertWith(t, "SUM($D$5:D5)", insertArea, true, 0, insertTarget)
	expectInsert(t, inside, "SUM($D$5:D5)")
	expectInsert(t, string(appendShifted(nil, compileFormula(inside), 7, 0)), "SUM($D$5:D12)")
	expectInsert(t, insertWith(t, "SUM(D5:D5)", insertArea, true, 0, insertTarget), "SUM(D5:D5)")
	expectInsert(t, insertWith(t, "SUM(D5:D9)", insertArea, true, 0, insertTarget), "SUM(D5:D108)")
}

func TestInsertRowsCellsAndRangeEndsFollowTheRule(t *testing.T) {
	cases := [][2]string{
		{"A5", "A5"}, {"A6", "A105"}, {"A4:A5", "A4:A104"}, {"A6:A7", "A105:A106"}, {"A5:A9", "A5:A108"},
		{"A1:A1048576", "A1:A1048576"}, {"$A$6:$B$7", "$A$105:$B$106"}, {"A9:A5", "A108:A5"}, {"SUM(A1)+A6", "SUM(A1)+A105"},
	}
	for _, item := range cases {
		expectInsert(t, insert(t, item[0], insertArea), item[1])
	}
	expectInsert(t, insert(t, "A6:A1048576", []insertPoint{{row: 5, extra: 1}}), "A7:A1048576")
}

func TestInsertRowsWholeRowsUseTheRangeRuleAndWholeColumnsDoNotChange(t *testing.T) {
	cases := [][2]string{{"5:9", "5:108"}, {"$6:$9", "$105:$108"}, {"1:4", "1:4"}, {"A:C", "A:C"}, {"$A:$C", "$A:$C"}}
	for _, item := range cases {
		expectInsert(t, insert(t, item[0], insertArea), item[1])
	}
}

func TestInsertRowsARowPastTheLastRowBecomesRefError(t *testing.T) {
	one := []insertPoint{{row: 5, extra: 1}}
	expectInsert(t, insert(t, "A1048576", one), "#REF!")
	expectInsert(t, insert(t, "A1048575", one), "A1048576")
	expectInsert(t, insert(t, "SUM(A6:A1048575)", []insertPoint{{row: 5, extra: 2}}), "SUM(#REF!)")
	expectInsert(t, insertAs(t, "Sheet1!A1048576+1", one, false), "Sheet1!#REF!+1")
}

func TestInsertRowsAReferenceCountsOnlyWithoutASheetNameInTheTargetSheetOrWhenItNamesTheTarget(t *testing.T) {
	expectInsert(t, insertAs(t, "A6", insertArea, false), "A6")
	expectInsert(t, insertAs(t, "Sheet1!A6", insertArea, false), "Sheet1!A105")
	expectInsert(t, insertAs(t, "sheet1!A6", insertArea, false), "sheet1!A105")
	expectInsert(t, insertAs(t, "'Sheet1'!A6", insertArea, false), "'Sheet1'!A105")
	expectInsert(t, insertAs(t, "Other!A6", insertArea, true), "Other!A6")
	expectInsert(t, insertAs(t, "'My Sheet'!A6+A6", insertArea, true), "'My Sheet'!A6+A105")
	expectInsert(t, insertWith(t, "'My Sheet'!A6", insertArea, true, -1, "My Sheet"), "'My Sheet'!A105")
	expectInsert(t, insertWith(t, "'It''s'!A6", insertArea, false, -1, "It's"), "'It''s'!A105")
	expectInsert(t, insertAs(t, "Sheet1!A6:B7", insertArea, false), "Sheet1!A105:B106")
	expectInsert(t, insertAs(t, "Sheet1!A6:Sheet1!B7", insertArea, false), "Sheet1!A105:Sheet1!B106")
}

func TestInsertRowsLongRangeFormWithTheSameSheetNameOnBothEndsFollowsTheRangeRule(t *testing.T) {
	cases := []struct {
		text, target, want string
	}{
		{"Sheet1!A1:Sheet1!A5", insertTarget, "Sheet1!A1:Sheet1!A104"},
		{"'Sheet1'!A1:'Sheet1'!A5", insertTarget, "'Sheet1'!A1:'Sheet1'!A104"},
		{"Sheet1!A9:Sheet1!A5", insertTarget, "Sheet1!A108:Sheet1!A5"},
		{"Sheet1!A1:Other!A5", insertTarget, "Sheet1!A1:Other!A5"},
		{"Sheet1!A1:sheet1!A5", insertTarget, "Sheet1!A1:sheet1!A104"},
		{"'Sheet1'!A1:Sheet1!A5", insertTarget, "'Sheet1'!A1:Sheet1!A104"},
		{"Sheet1!A1:'sheet1'!A5", insertTarget, "Sheet1!A1:'sheet1'!A104"},
		{"'it''s'!A1:'IT''S'!A5", "it's", "'it''s'!A1:'IT''S'!A104"},
		{"'it''s'!A1:'it''x'!A5", "it's", "'it''s'!A1:'it''x'!A5"},
		{"'it''s'!A1:'its'!A5", "it's", "'it''s'!A1:'its'!A5"},
		{"SUM(Sheet1!A1:Sheet1!A5,Sheet1!B5)", insertTarget, "SUM(Sheet1!A1:Sheet1!A104,Sheet1!B5)"},
	}
	for _, item := range cases {
		expectInsert(t, insertWith(t, item.text, insertArea, false, -1, item.target), item.want)
	}
	expectInsert(t, insertWith(t, "Other!A1:Other!A5", insertArea, true, -1, insertTarget), "Other!A1:Other!A5")
	expectInsert(t, insertAs(t, "Sheet1!A6:Sheet1!A1048576", []insertPoint{{row: 5, extra: 2000000}}, false), "Sheet1!#REF!")
}

func TestInsertRowsExternalReferencesDoNotChange(t *testing.T) {
	expectInsert(t, insertAs(t, "[1]Sheet1!A6", insertArea, true), "[1]Sheet1!A6")
	expectInsert(t, insertAs(t, "'[1]Sheet1'!A6", insertArea, true), "'[1]Sheet1'!A6")
	expectInsert(t, insertAs(t, "[1]Sheet1!A6+A6", insertArea, true), "[1]Sheet1!A6+A105")
	plan, err := newRowInsertPlan(insertArea, insertTarget)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"[1]Sheet1:Sheet3!A6", `'C:\path\[b.xlsx]Sheet1'!A6`, "'[1]Sheet1:Sheet3'!A6"} {
		result, err := insertRows(compileFormulaWithPrefixes(text), plan, true, -1, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		expectInsert(t, result, text)
	}
	if plan.threeDHit {
		t.Fatal("an external reference must not set threeDHit")
	}
}

func TestInsertRowsTheSearchForAColonInAQuotedNameStopsAtTheExclamationMark(t *testing.T) {
	long := strings.Repeat("'a'!A6+", 30000)
	plan, _ := newRowInsertPlan(insertArea, insertTarget)
	started := time.Now()
	if _, err := insertRows(compileFormulaWithPrefixes(long), plan, true, -1, nil, false); err != nil {
		t.Fatal(err)
	}
	if time.Since(started) > 2*time.Second {
		t.Fatal("too slow")
	}
}

func TestInsertRowsA3DReferenceIsReportedAndNotChanged(t *testing.T) {
	plan, _ := newRowInsertPlan(insertArea, insertTarget)
	run := func(plan *rowInsertPlan, text string, owner bool) string {
		result, err := insertRows(compileFormulaWithPrefixes(text), plan, owner, -1, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	expectInsert(t, run(plan, "SUM(Sheet2:Sheet4!A6)", true), "SUM(Sheet2:Sheet4!A6)")
	if plan.threeDHit {
		t.Fatal("Sheet2:Sheet4 does not name the target")
	}
	expectInsert(t, run(plan, "SUM(Sheet1:Sheet3!A6)", true), "SUM(Sheet1:Sheet3!A6)")
	if !plan.threeDHit {
		t.Fatal("Sheet1:Sheet3 names the target")
	}
	quoted, _ := newRowInsertPlan(insertArea, insertTarget)
	expectInsert(t, run(quoted, "SUM('Sheet0:Sheet1'!A6)", false), "SUM('Sheet0:Sheet1'!A6)")
	if !quoted.threeDHit {
		t.Fatal("quoted 3-D reference")
	}
	order, _ := newRowInsertPlan(insertArea, insertTarget)
	order.threeDIncludesTarget = func(first, last string) bool { return first == "Sheet0" && last == "Sheet9" }
	run(order, "SUM(Sheet0:Sheet9!A6)", true)
	if !order.threeDHit {
		t.Fatal("threeDIncludesTarget must decide")
	}
}

func TestInsertRowsTextNamesErrorsAndStructuredReferencesAreNotReferences(t *testing.T) {
	expectInsert(t, insert(t, `"A6"&A6&Sales[[#This Row],[A6]]&#REF!&Total_6`, insertArea), `"A6"&A105&Sales[[#This Row],[A6]]&#REF!&Total_6`)
	expectInsert(t, insertAs(t, "'A6'!B1+LOG10(A6)", insertArea, false), "'A6'!B1+LOG10(A6)")
	expectInsert(t, insert(t, "SUM(A6)", nil), "SUM(A6)")
	expectInsert(t, insert(t, "SUM(A6)", []insertPoint{{row: 5, extra: 0}}), "SUM(A6)")
}

func TestInsertRowsSeveralInsertPointsCompose(t *testing.T) {
	points := []insertPoint{{row: 3, extra: 10}, {row: 8, extra: 100}, {row: 20, extra: 1000}}
	expectInsert(t, insert(t, "A3+A4+A8+A9+A20+A21", points), "A3+A14+A18+A119+A130+A1131")
	expectInsert(t, insert(t, "A1:A3", points), "A1:A13")
	expectInsert(t, insert(t, "A4:A8", points), "A14:A118")
	expectInsert(t, insert(t, "A1:A25", points), "A1:A1135")
	expectInsert(t, insertWith(t, "SUM(A8:A8)", points, true, 1, insertTarget), "SUM(A18:A18)")
	expectInsert(t, insertWith(t, "SUM(A8:A8)", points, true, 0, insertTarget), "SUM(A18:A118)")
	if _, err := newRowInsertPlan([]insertPoint{{row: 5, extra: 1}, {row: 5, extra: 1}}, insertTarget); err == nil || !strings.Contains(err.Error(), "ascending") {
		t.Fatalf("got %v", err)
	}
	if _, err := newRowInsertPlan([]insertPoint{{row: 5, extra: -1}}, insertTarget); err == nil || !strings.Contains(err.Error(), "extra") {
		t.Fatalf("got %v", err)
	}
	if _, err := newRowInsertPlan([]insertPoint{{row: 1048577, extra: 1}}, insertTarget); err == nil {
		t.Fatal("a row past the last row must fail")
	}
}

func TestInsertRowsNeedsPrefixesAndTheReaderCompileHasNone(t *testing.T) {
	if compileFormula("Sheet1!A1").hasPrefixes || compileFormula("Sheet1!A1").prefixes != nil {
		t.Fatal("the reader compile must not record prefixes")
	}
	plan, _ := newRowInsertPlan(insertArea, insertTarget)
	if _, err := insertRows(compileFormula("A1"), plan, true, -1, nil, false); err == nil || !strings.Contains(err.Error(), "compileFormulaWithPrefixes") {
		t.Fatalf("got %v", err)
	}
}

func TestCompileFormulaWithPrefixesGivesTheSameReferencesAsTheReaderCompile(t *testing.T) {
	for _, text := range []string{"SUM(A1:B2)+Sheet1!C3", "'My Sheet'!A1:'My Sheet'!A5", "[1]Ext!A1", "Sheet1:Sheet3!A6", "A1+$B$2*C:D"} {
		plain := compileFormula(text)
		with := compileFormulaWithPrefixes(text)
		if len(plain.references) != len(with.references) || len(with.prefixes) != len(with.references)/referenceStride*prefixStride {
			t.Fatalf("%s: %d references, %d prefix values", text, len(with.references), len(with.prefixes))
		}
		for index := range plain.references {
			if plain.references[index] != with.references[index] {
				t.Fatalf("%s: reference value %d differs", text, index)
			}
		}
	}
}

func TestInsertRowsSheetNameIsComparedWithoutCaseWithQuotesAndDoubledApostrophesRemoved(t *testing.T) {
	expectInsert(t, insertAs(t, "'sheet1'!A6", insertArea, false), "'sheet1'!A105")
	expectInsert(t, insertWith(t, "'it''s a'!A6", insertArea, false, -1, "It's A"), "'it''s a'!A105")
	expectInsert(t, insertWith(t, "'it''s'!A6", insertArea, false, -1, "its"), "'it''s'!A6")
	expectInsert(t, insertAs(t, "Sheet1x!A6", insertArea, false), "Sheet1x!A6")
	expectInsert(t, insertAs(t, "Sheet!A6", insertArea, false), "Sheet!A6")
	expectInsert(t, insertWith(t, "'\u00dcber'!A6", insertArea, false, -1, "\u00fcber"), "'\u00dcber'!A105")
}

func TestInsertRowsSheetNameWhoseLowerCaseIsNotOneUnitIsFoundWithTheSameFoldOnBothSides(t *testing.T) {
	names := []string{"\u0130", "\u0130stanbul", "SATI\u015e \u0130ADE", "\u038c\u03a3\u039f\u03a3", "\U00010400"}
	for _, name := range names {
		quoted := strings.Contains(name, " ")
		prefix := name + "!"
		if quoted {
			prefix = "'" + name + "'!"
		}
		expectInsert(t, insertWith(t, prefix+"A6", insertArea, false, -1, name), prefix+"A105")
		expectInsert(t, insertWith(t, prefix+"A6:"+prefix+"A9", insertArea, false, -1, name), prefix+"A105:"+prefix+"A108")
		expectInsert(t, insertAs(t, prefix+"A6", insertArea, false), prefix+"A6")
		plan, _ := newRowInsertPlan(insertArea, name)
		threeD := "SUM(" + name + ":Other!A1)"
		if quoted {
			threeD = "SUM('" + name + ":Other'!A1)"
		}
		if _, err := insertRows(compileFormulaWithPrefixes(threeD), plan, false, -1, nil, false); err != nil {
			t.Fatal(err)
		}
		if !plan.threeDHit {
			t.Fatalf("%q: threeDHit", name)
		}
	}
}

func TestInsertRowsAReferenceAfterRefErrorIsNotOnTheTargetSheet(t *testing.T) {
	expectInsert(t, insertAs(t, "#REF!A6", insertArea, true), "#REF!A6")
	expectInsert(t, insertAs(t, "#REF!A6+A6", insertArea, true), "#REF!A6+A105")
	expectInsert(t, insertAs(t, "SUM(#REF!A6:A8)", insertArea, true), "SUM(#REF!A6:A8)")
	expectInsert(t, insertAs(t, "#REF!A6", insertArea, false), "#REF!A6")
}

func TestInsertRowsSheetNameWithAFinalSigmaMatchesTheSpellingInCapitals(t *testing.T) {
	expectInsert(t, insertWith(t, "\u038c\u03a3\u039f\u03a3!A6", insertArea, false, -1, "\u03cc\u03c3\u03bf\u03c2"), "\u038c\u03a3\u039f\u03a3!A105")
	expectInsert(t, insertWith(t, "\u03cc\u03c3\u03bf\u03c2!A6", insertArea, false, -1, "\u038c\u03a3\u039f\u03a3"), "\u03cc\u03c3\u03bf\u03c2!A105")
	expectInsert(t, insertWith(t, "\u03cc\u03c3\u03bf\u03c3!A6", insertArea, false, -1, "\u03cc\u03c3\u03bf\u03c2"), "\u03cc\u03c3\u03bf\u03c3!A105")
}

func TestInsertRowsAFormulaThatGrowsPastTheLimitSetsFormulaTooLong(t *testing.T) {
	text := strings.Repeat("A9+", 2047) + "A9"
	plan, _ := newRowInsertPlan([]insertPoint{{row: 5, extra: 1000000}}, insertTarget)
	result, err := insertRows(compileFormulaWithPrefixes(text), plan, true, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(text) != 6143 || len(result) != 18431 || len(result) <= maxFormulaChars {
		t.Fatalf("lengths %d %d", len(text), len(result))
	}
	if !plan.formulaTooLong {
		t.Fatal("formulaTooLong must be set")
	}
	small, _ := newRowInsertPlan(insertArea, insertTarget)
	if _, err := insertRows(compileFormulaWithPrefixes("A9+A9"), small, true, -1, nil, false); err != nil {
		t.Fatal(err)
	}
	if small.formulaTooLong {
		t.Fatal("a short result must not set formulaTooLong")
	}
	unchanged, _ := newRowInsertPlan([]insertPoint{{row: 5, extra: 1000000}}, insertTarget)
	if _, err := insertRows(compileFormulaWithPrefixes(strings.Repeat("A1+", 3000)+"A1"), unchanged, true, -1, nil, false); err != nil {
		t.Fatal(err)
	}
	if unchanged.formulaTooLong {
		t.Fatal("an unchanged long formula must not set formulaTooLong")
	}
}

func TestInsertRowsFormulaTooLongCountsUTF16UnitsAndNotBytes(t *testing.T) {
	filler := strings.Repeat("\u00e9", 4200)
	text := `"` + filler + `"&A9`
	plan, _ := newRowInsertPlan([]insertPoint{{row: 5, extra: 1000000}}, insertTarget)
	result, err := insertRows(compileFormulaWithPrefixes(text), plan, true, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) <= maxFormulaChars || utf16Length(result) > maxFormulaChars || plan.formulaTooLong {
		t.Fatalf("bytes %d units %d too long %v", len(result), utf16Length(result), plan.formulaTooLong)
	}
}

type namedReference struct {
	text  string
	names []string
}

func insertNamed(t *testing.T, text string, low, high []insertPoint, owner bool, inside int) namedReference {
	t.Helper()
	var result namedReference
	highPlan, err := newRowInsertPlan(high, insertTarget)
	if err != nil {
		t.Fatal(err)
	}
	namer := &referenceNamer{high: highPlan, name: func(sheet string, hasSheet bool, absolute string, rowRelative, _ bool) string {
		result.names = append(result.names, fmt.Sprintf("%s|%s|%v", sheet, absolute, rowRelative))
		return fmt.Sprintf("_n%d", len(result.names))
	}}
	plan, err := newRowInsertPlan(low, insertTarget)
	if err != nil {
		t.Fatal(err)
	}
	result.text, err = insertRows(compileFormulaWithPrefixes(text), plan, owner, inside, namer, false)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func expectNamed(t *testing.T, got namedReference, text string, names ...string) {
	t.Helper()
	if got.text != text || strings.Join(got.names, ";") != strings.Join(names, ";") {
		t.Fatalf("got %+v, want %q %q", got, text, names)
	}
}

func TestInsertRowsNamerReplacesTheReferencesWhosePlaceDependsOnExtraRowsThatAreNotKnown(t *testing.T) {
	unknown := []insertPoint{{row: 5, extra: 0}}
	guess := []insertPoint{{row: 5, extra: 1}}
	expectNamed(t, insertNamed(t, "SUM(D5:D5)+D9", unknown, guess, true, -1), "SUM(_n1)+_n2", "|$D$5:$D$5|true", "|$D$9|true")
	expectNamed(t, insertNamed(t, "SUM('Sheet1'!$D$5:$D$8)*2", unknown, guess, false, -1), "SUM(_n1)*2", "'Sheet1'|$D$5:$D$8|false")
	expectNamed(t, insertNamed(t, "Sheet1!A1:Sheet1!A9", unknown, guess, false, -1), "_n1", "Sheet1|$A$1:$A$9|true")
	expectNamed(t, insertNamed(t, "SUM(D1:D4)+Other!D9+D:D", unknown, guess, true, -1), "SUM(D1:D4)+Other!D9+D:D")
	expectNamed(t, insertNamed(t, "SUM($D$5:D5)+$D$6", unknown, guess, true, 0), "SUM($D$5:D5)+_n1", "|$D$6|false")
}

func TestInsertRowsNamerKeepsTheChangesThatTheKnownExtraRowsMake(t *testing.T) {
	known := []insertPoint{{row: 5, extra: 3}, {row: 9, extra: 0}}
	guess := []insertPoint{{row: 5, extra: 3}, {row: 9, extra: 1}}
	expectNamed(t, insertNamed(t, "D6+D12", known, guess, true, -1), "D9+_n1", "|$D$12|true")
}

func TestInsertRowsSingleCellGrowsMakesARangeOfTheRowOfAnInsertPoint(t *testing.T) {
	plan, _ := newRowInsertPlan([]insertPoint{{row: 5, extra: 3}}, insertTarget)
	result, err := insertRows(compileFormulaWithPrefixes("C5+C6"), plan, true, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	expectInsert(t, result, "C5:C8+C9")
}

type insertCorpus struct {
	Target string `json:"target"`
	Cases  []struct {
		Points []struct {
			Row   int `json:"row"`
			Extra int `json:"extra"`
		} `json:"points"`
		Inside int `json:"inside"`
	} `json:"cases"`
	Formulas [][]json.RawMessage `json:"formulas"`
}

func loadInsertCorpus(t testing.TB) insertCorpus {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", "conformance", "formula-insert-rows-corpus.json"))
	if err != nil {
		t.Fatal(err)
	}
	var corpus insertCorpus
	if err := json.Unmarshal(content, &corpus); err != nil {
		t.Fatal(err)
	}
	return corpus
}

func TestInsertRowsMatchesTheNpmCorpus(t *testing.T) {
	corpus := loadInsertCorpus(t)
	if len(corpus.Formulas) != 6500 || len(corpus.Cases) != 4 {
		t.Fatalf("the corpus has %d formulas and %d cases", len(corpus.Formulas), len(corpus.Cases))
	}
	plans := make([][]insertPoint, len(corpus.Cases))
	for index, item := range corpus.Cases {
		for _, point := range item.Points {
			plans[index] = append(plans[index], insertPoint{row: point.Row, extra: point.Extra})
		}
	}
	checked, changed, threeD := 0, 0, 0
	for number, entry := range corpus.Formulas {
		var text string
		var owner int
		var outputs []json.RawMessage
		var mask int
		for slot, target := range []any{&text, &owner, &outputs, &mask} {
			if err := json.Unmarshal(entry[slot], target); err != nil {
				t.Fatalf("formula %d: %v", number, err)
			}
		}
		compiled := compileFormulaWithPrefixes(text)
		for index, item := range corpus.Cases {
			plan, err := newRowInsertPlan(plans[index], corpus.Target)
			if err != nil {
				t.Fatal(err)
			}
			got, err := insertRows(compiled, plan, owner == 1, item.Inside, nil, false)
			if err != nil {
				t.Fatal(err)
			}
			want := text
			if string(outputs[index]) != "0" {
				if err := json.Unmarshal(outputs[index], &want); err != nil {
					t.Fatalf("formula %d: %v", number, err)
				}
				changed++
			}
			if got != want {
				t.Fatalf("formula %d %q case %d owner %d:\n got  %q\n want %q", number, text, index, owner, got, want)
			}
			if hit := mask>>index&1 == 1; plan.threeDHit != hit {
				t.Fatalf("formula %d %q case %d: threeDHit %v, want %v", number, text, index, plan.threeDHit, hit)
			}
			if plan.threeDHit {
				threeD++
			}
			checked++
		}
	}
	if checked != 26000 || changed < 5000 || threeD < 1000 {
		t.Fatalf("checked %d, changed %d, threeD %d", checked, changed, threeD)
	}
}

func TestInsertRowsPointsComposeOnTheCorpusFormulas(t *testing.T) {
	corpus := loadInsertCorpus(t)
	var points []insertPoint
	for _, point := range corpus.Cases[1].Points {
		points = append(points, insertPoint{row: point.Row, extra: point.Extra})
	}
	for number, entry := range corpus.Formulas[:3000] {
		var text string
		var owner int
		if err := json.Unmarshal(entry[0], &text); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(entry[1], &owner); err != nil {
			t.Fatal(err)
		}
		together := insertAs(t, text, points, owner == 1)
		step := text
		for index := len(points) - 1; index >= 0; index-- {
			step = insertAs(t, step, points[index:index+1], owner == 1)
		}
		if step != together {
			t.Fatalf("formula %d %q:\n step     %q\n together %q", number, text, step, together)
		}
	}
}

func TestInsertRowsWithNoExtraRowsKeepsTheTextOfTheCorpusFormulas(t *testing.T) {
	corpus := loadInsertCorpus(t)
	none := []insertPoint{{row: 5, extra: 0}, {row: 9, extra: 0}}
	for number, entry := range corpus.Formulas[:3000] {
		var text string
		if err := json.Unmarshal(entry[0], &text); err != nil {
			t.Fatal(err)
		}
		if got := insert(t, text, none); got != text {
			t.Fatalf("formula %d: %q became %q", number, text, got)
		}
	}
}

func FuzzInsertRows(f *testing.F) {
	for _, seed := range []string{"SUM(A5:A9)", "Sheet1!A6:Sheet1!A9", "'It''s'!A1", "[1]Ext!A1:B2", "Sheet1:Sheet3!A6", "5:9", "A:C", "#REF!A6", "\u0130!A6"} {
		f.Add(seed, uint8(1), 5, 10)
	}
	f.Fuzz(func(t *testing.T, text string, owner uint8, row, extra int) {
		if len(text) > maxFormulaChars || row < 1 || row > maxSheetRows || extra < 0 || extra > maxSheetRows {
			return
		}
		plan, err := newRowInsertPlan([]insertPoint{{row: row, extra: extra}}, "Sheet1")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := insertRows(compileFormulaWithPrefixes(text), plan, owner%2 == 1, -1, nil, false); err != nil {
			t.Fatal(err)
		}
	})
}

func TestInsertRowsTotalOfExtraRowsDoesNotOverflow(t *testing.T) {
	points := []insertPoint{{row: 1, extra: math.MaxInt}, {row: 2, extra: math.MaxInt}, {row: 3, extra: math.MaxInt}}
	expectInsert(t, insert(t, "A5", points), "#REF!")
	expectInsert(t, insert(t, "SUM(A1:A9)", points), "SUM(#REF!)")
}

func TestInsertRowsSheetNamesWithInvalidUTF8FoldEachBadByteToTheReplacementCharacter(t *testing.T) {
	points := []insertPoint{{row: 1, extra: 3}}
	expectInsert(t, insertWith(t, "'a\xfe'!A2", points, false, -1, "a\xff"), "'a\xfe'!A5")
	expectInsert(t, insertWith(t, "'a\xfe'!A2", points, false, -1, "a\ufffd"), "'a\xfe'!A5")
	expectInsert(t, insertWith(t, "'a\xfe'!A2", points, false, -1, "a"), "'a\xfe'!A2")
}
