package xlsx

import (
	"bytes"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
)

func TestArrayAreasMatchTheColumnByColumnRules(t *testing.T) {
	random := rand.New(rand.NewSource(7))
	for round := 0; round < 200; round++ {
		var areas arrayAreas
		lastRows := make([]int, 40)
		for step := 0; step < 300; step++ {
			row := random.Intn(30)
			column := random.Intn(40)
			if random.Intn(3) == 0 {
				want := ""
				if lastRows[column] > row {
					want = "is inside the range of an array formula. Only the top left cell of an array range can have a formula."
				}
				if got := areas.formulaProblem(row, column); got != want {
					t.Fatalf("round %d step %d: formula at %d,%d gave %q, want %q", round, step, row, column, got, want)
				}
				continue
			}
			bounds := arrayBounds{firstColumn: column, firstRow: row, lastColumn: column + random.Intn(40-column), lastRow: row + random.Intn(6)}
			want := ""
			for position := bounds.firstColumn; position <= bounds.lastColumn; position++ {
				if lastRows[position] > row {
					want = "overlaps the range of another array formula"
				}
			}
			if got := areas.claim(bounds); got != want {
				t.Fatalf("round %d step %d: claim %v gave %q, want %q", round, step, bounds, got, want)
			}
			if want == "" {
				for position := bounds.firstColumn; position <= bounds.lastColumn; position++ {
					lastRows[position] = bounds.lastRow + 1
				}
			}
		}
	}
}

func TestArrayAreasKeepTheWholeSheetWidth(t *testing.T) {
	var areas arrayAreas
	if problem := areas.claim(arrayBounds{firstColumn: 0, firstRow: 0, lastColumn: 16383, lastRow: 0}); problem != "" {
		t.Fatal(problem)
	}
	if areas.formulaProblem(0, 16383) == "" || areas.formulaProblem(1, 16383) != "" || areas.formulaProblem(0, 16384) != "" {
		t.Fatal("the last column must be inside the range for one row")
	}
	if areas.claim(arrayBounds{firstColumn: 16383, firstRow: 0, lastColumn: 16383, lastRow: 0}) == "" {
		t.Fatal("the last column must overlap")
	}
}

func wideArrayRows(count int) string {
	var rows strings.Builder
	for index := 1; index <= count; index++ {
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d"><f t="array" ref="A%d:XFD%d">1</f><v>1</v></c></row>`, index, index, index, index)
	}
	return rows.String()
}

func timeFormulaRead(t *testing.T, file []byte, options ReadOptions) time.Duration {
	t.Helper()
	best := time.Duration(1<<63 - 1)
	for attempt := 0; attempt < 5; attempt++ {
		workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)))
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		for _, err := range workbook.Rows(options) {
			if err != nil {
				t.Fatal(err)
			}
		}
		best = min(best, time.Since(start))
		workbook.Close()
	}
	return best
}

func TestWideArrayRangesCostAboutAsMuchAsNarrowOnes(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	file := formulaFile(t, wideArrayRows(60000))
	off := timeFormulaRead(t, file, ReadOptions{Location: time.UTC})
	on := timeFormulaRead(t, file, withFormulas())
	t.Logf("formulas off %v, on %v", off, on)
	if on > 6*off+50*time.Millisecond {
		t.Fatalf("formulas on %v, off %v", on, off)
	}
}

func TestSharedIndexParsesWithoutOverflow(t *testing.T) {
	cases := map[string]int{
		"0": 0, "2147483647": 2147483647, "2147483648": -1, "4294967296": -1, "4294967297": -1,
		"99999999999": -1, "9999999999": -1, "": -1, "1a": -1, "-1": -1,
	}
	for text, want := range cases {
		if got := parseSharedIndex(text); got != want {
			t.Errorf("parseSharedIndex(%q) = %d, want %d", text, got, want)
		}
	}
}

func TestSharedIndexPastThirtyTwoBitsIsAnError(t *testing.T) {
	for _, index := range []string{"4294967296", "2147483648", "99999999999"} {
		file := formulaFile(t, `<row r="1"><c r="A1"><f t="shared" si="`+index+`">1+1</f></c></row>`)
		failure := formulaFailure(t, file)
		if failure.Code != CodeBadValue || !strings.Contains(failure.Message, "is not a number") {
			t.Errorf("%s: %s %q", index, failure.Code, failure.Message)
		}
	}
}

func TestArrayCellCountUsesSixtyFourBits(t *testing.T) {
	for _, text := range []string{"A1:XFD262144", "A1:XFD524288", "A1:XFD1048576"} {
		bounds, ok := parseArrayBounds(text)
		if !ok {
			t.Fatal(text)
		}
		if problem := arrayRangeProblem(bounds, 0, 0); problem != "has more than 1048576 cells" {
			t.Errorf("%s: %q", text, problem)
		}
	}
	bounds, _ := parseArrayBounds("A1:XFD64")
	if problem := arrayRangeProblem(bounds, 0, 0); problem != "" {
		t.Errorf("exact cap: %q", problem)
	}
	_, err := writeFormulaRows(t, [][]Value{{arrayFormulaCell("1", Number(1), "A1:XFD262144")}})
	if err == nil || !strings.Contains(err.Error(), "has more than 1048576 cells") {
		t.Fatalf("writer error %v", err)
	}
	failure := formulaFailure(t, formulaFile(t, `<row r="1"><c r="A1"><f t="array" ref="A1:XFD262144">1</f><v>1</v></c></row>`))
	if failure.Code != CodeBadValue {
		t.Fatalf("reader %s %q", failure.Code, failure.Message)
	}
}

func TestSpreadsheetMLFormulaOutputHasTheSameLimitAsTheInput(t *testing.T) {
	text := "=" + strings.Repeat("R+", 16383) + "R"
	failure := formulaFailure(t, spreadsheetMLFile(`<Row ss:Index="1048576">`+spreadsheetMLNumber(text, "1", "")+`</Row>`))
	if failure.Code != CodeLimit || failure.Message != "Cell A1048576 has a formula longer than 32,768 characters" {
		t.Fatalf("got %s %q", failure.Code, failure.Message)
	}
	converted, ok := r1c1ToA1Limited(strings.Repeat("R+", 100000), 1048576, 16384, 3*maxR1C1FormulaChars)
	if ok || converted != "" {
		t.Fatal("conversion must stop early")
	}
	short := mustReadFormulas(t, spreadsheetMLFile(`<Row ss:Index="1048576">`+spreadsheetMLNumber("="+strings.Repeat("R+", 1000)+"R", "1", "")+`</Row>`))
	if len(formulaOf(t, short[0][0]).Formula) != 16*1000+15 {
		t.Fatalf("got %d", len(formulaOf(t, short[0][0]).Formula))
	}
}

func TestFormulasOffReadsNestedTextLikeNpm(t *testing.T) {
	rows, err := readFormulaRows(formulaFile(t, `<row r="1"><c r="A1" t="inlineStr"><is><t>ab<v>1</v>cd</t></is></c></row>`), ReadOptions{})
	if err != nil || len(rows) != 1 || rows[0][0] != Text("abcd") {
		t.Fatalf("got %#v %v", rows, err)
	}
	_, err = readFormulaRows(formulaFile(t, `<row r="1"><c r="A1"><v>ab<is><t>x</t></is>cd</v></c></row>`), ReadOptions{})
	if err == nil || !strings.Contains(err.Error(), `"abxcd" is not a number`) {
		t.Fatalf("got %v", err)
	}
}

func TestMasterBudgetCountsUTF8Bytes(t *testing.T) {
	cjk := compileFormula(`"` + strings.Repeat("日", 100) + `"`)
	if cjk.bytes() != 302+320 {
		t.Fatalf("cjk %d", cjk.bytes())
	}
	ascii := compileFormula(`"` + strings.Repeat("x", 100) + `"`)
	if ascii.bytes() != 204+320 {
		t.Fatalf("ascii %d", ascii.bytes())
	}
}

func TestMergeOverAnArrayRangeIsAllowedLikeNpm(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	rows := []Row{
		{Cells: []Cell{{Value: arrayFormulaCell("SUM(1)", Number(1), "A1:B2"), Colspan: 2}}},
		{Cells: []Cell{{Value: Number(1)}, {Value: Number(2)}}},
	}
	if err := writer.WriteRows(rows); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	sheet := writtenSheet(t, output.Bytes())
	if !strings.Contains(sheet, `<f t="array" ref="A1:B2">SUM(1)</f>`) || !strings.Contains(sheet, `<mergeCell ref="A1:B1"/>`) {
		t.Fatal(sheet)
	}
}

func TestWriterEscapesEscapeLookingFormulaText(t *testing.T) {
	file := mustWriteFormulaRows(t, [][]Value{{Text("_x0041_"), formulaCell(`"_x0041_"&"_x0000_"`, Number(1))}})
	sheet := writtenSheet(t, file)
	if !strings.Contains(sheet, `<f>&quot;_x005F_x0041_&quot;&amp;&quot;_x005F_x0000_&quot;</f>`) || !strings.Contains(sheet, `<t xml:space="preserve">_x005F_x0041_</t>`) {
		t.Fatal(sheet)
	}
}
