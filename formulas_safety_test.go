package xlsx

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func mastersOnePerRow(count int, text func(int) string) string {
	var rows strings.Builder
	for index := 1; index <= count; index++ {
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d"><f t="shared" si="%d" ref="A%d:A1048576">%s</f><v>1</v></c></row>`, index, index, index, index, text(index))
	}
	return rows.String()
}

func childCells(count int) string {
	return strings.Repeat(`<c><f t="shared" si="0"/></c>`, count)
}

func columnLetter(index int) string {
	return string(rune('A' + index))
}

func TestSharedMasterLimits(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t, mastersOnePerRow(65536, func(int) string { return "B1" })))
	if len(rows) != 65536 {
		t.Fatalf("read %d rows", len(rows))
	}
	failure := formulaFailure(t, formulaFile(t, mastersOnePerRow(65537, func(int) string { return "B1" })))
	if failure.Code != CodeLimit || !strings.Contains(failure.Message, "more than 65,536 shared formulas at one time") {
		t.Fatalf("got %s %q", failure.Code, failure.Message)
	}
}

func TestSharedFormulaByteLimit(t *testing.T) {
	long := `"` + strings.Repeat("x", 7990) + `"`
	rows := mustReadFormulas(t, formulaFile(t, mastersOnePerRow(2000, func(int) string { return long })))
	if len(rows) != 2000 {
		t.Fatalf("read %d rows", len(rows))
	}
	failure := formulaFailure(t, formulaFile(t, mastersOnePerRow(2200, func(int) string { return long })))
	if failure.Code != CodeLimit || !strings.Contains(failure.Message, "more than 33,554,432 bytes of shared formulas") {
		t.Fatalf("got %s %q", failure.Code, failure.Message)
	}
}

func TestMasterWithTheSameIndexReplacesTheOldGroupAndItsBytes(t *testing.T) {
	long := `"` + strings.Repeat("x", 7990) + `"`
	var rows strings.Builder
	for index := 1; index <= 5000; index++ {
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d"><f t="shared" si="0" ref="A%d:A1048576">%s</f><v>1</v></c></row>`, index, index, index, long)
	}
	if got := mustReadFormulas(t, formulaFile(t, rows.String())); len(got) != 5000 {
		t.Fatalf("read %d rows", len(got))
	}
}

func TestRowOfShiftedFormulasFailsWithTheRowTextLimit(t *testing.T) {
	text := strings.Repeat("A1+", 1500)
	var cells strings.Builder
	fmt.Fprintf(&cells, `<c r="A1"><f t="shared" si="0" ref="A1:XFD1">%s</f><v>1</v></c>`, text)
	for column := 2; column <= 16383; column++ {
		fmt.Fprintf(&cells, `<c r="%s1"><f t="shared" si="0"/><v>1</v></c>`, string(appendColumnName(nil, column-1)))
	}
	failure := formulaFailure(t, formulaFile(t, `<row r="1">`+cells.String()+`</row>`))
	if failure.Code != CodeLimit || !strings.Contains(failure.Message, "Row 1 holds more than 67108864 bytes of text") {
		t.Fatalf("got %s %q", failure.Code, failure.Message)
	}
}

func TestShiftedFormulaPast8192CharactersFailsWithLimit(t *testing.T) {
	rows := fmt.Sprintf(`<row r="1"><c r="A1"><f t="shared" si="0" ref="A1:XFD1">%s</f><v>1</v></c><c r="XFD1"><f t="shared" si="0"/><v>1</v></c></row>`, strings.Repeat("A1+", 2730))
	failure := formulaFailure(t, formulaFile(t, rows))
	if failure.Code != CodeLimit || !strings.Contains(failure.Message, "Cell XFD1 has a formula longer than 8,192 characters") {
		t.Fatalf("got %s %q", failure.Code, failure.Message)
	}
}

func TestShiftedFormulaUnder8192CharactersIsRead(t *testing.T) {
	rows := fmt.Sprintf(`<row r="1"><c r="A1"><f t="shared" si="0" ref="A1:XFD1">%s</f><v>1</v></c><c r="XFD1"><f t="shared" si="0"/><v>1</v></c></row>`, strings.Repeat("A1+", 1500))
	values := mustReadFormulas(t, formulaFile(t, rows))
	if length := len(formulaOf(t, values[0][16383]).Formula); length <= 7000 || length > 8192 {
		t.Fatalf("shifted formula has %d characters", length)
	}
}

func TestSheetWithOneGroupForEachRowGivesShiftedTextOfLastRows(t *testing.T) {
	var rows strings.Builder
	for index := 1; index <= 200000; index++ {
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d"><f t="shared" si="%d" ref="A%d:A%d">B%d*2</f><v>%d</v></c><c r="B%d"><v>%d</v></c></row>`, index, index, index, index, index, index, index, index, index)
	}
	count := 0
	workbook := openTestWorkbook(t, formulaFile(t, rows.String()))
	defer workbook.Close()
	for row, err := range workbook.Rows(withFormulas()) {
		if err != nil {
			t.Fatal(err)
		}
		count++
		if count == 3 && formulaOf(t, row.Values[0]).Formula != "B3*2" {
			t.Fatalf("got %#v", row.Values[0])
		}
	}
	if count != 200000 {
		t.Fatalf("read %d rows", count)
	}
}

func TestMasterThatChangesItsRangeOftenKeepsTheEvictionListsCorrect(t *testing.T) {
	var rows strings.Builder
	for index := 1; index <= 140000; index++ {
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d"><f t="shared" si="0" ref="A%d:A%d">B%d</f><v>1</v></c></row>`, index, index, index, index+1+index%2, index)
	}
	rows.WriteString(`<row r="140001"><c r="A140001"><f t="shared" si="0"/><v>1</v></c></row>`)
	values := mustReadFormulas(t, formulaFile(t, rows.String()))
	if formulaOf(t, values[140000][0]).Formula != "B140001" {
		t.Fatalf("got %#v", values[140000][0])
	}
}

func liveHeapBytes() uint64 {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}

type heapRun struct {
	rows    int
	samples []float64
	err     error
}

func heapGrowthMB(baseline uint64) float64 {
	current := liveHeapBytes()
	if current < baseline {
		return 0
	}
	return float64(current-baseline) / 1048576
}

func readWithHeapSamples(t *testing.T, rows string, every int) heapRun {
	t.Helper()
	path := filepath.Join(t.TempDir(), "heap.xlsx")
	if err := os.WriteFile(path, formulaFile(t, rows), 0o600); err != nil {
		t.Fatal(err)
	}
	rows = ""
	workbook, err := OpenWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	baseline := liveHeapBytes()
	run := heapRun{}
	defer func() { t.Logf("live heap growth in MB: %.1f", run.samples) }()
	for _, err := range workbook.Rows(withFormulas()) {
		if err != nil {
			run.err = err
			run.samples = append(run.samples, heapGrowthMB(baseline))
			return run
		}
		run.rows++
		if run.rows%every == 0 {
			run.samples = append(run.samples, heapGrowthMB(baseline))
		}
	}
	return run
}

func maxOf(values []float64) float64 {
	result := 0.0
	for _, value := range values {
		result = max(result, value)
	}
	return result
}

func TestHeapStaysFlatForOneGroupForEachRow(t *testing.T) {
	var rows strings.Builder
	for index := 1; index <= 200000; index++ {
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d"><f t="shared" si="%d" ref="A%d:A%d">B%d*2</f><v>%d</v></c><c r="B%d"><v>%d</v></c></row>`, index, index, index, index, index, index, index, index, index)
	}
	run := readWithHeapSamples(t, rows.String(), 25000)
	if run.err != nil || run.rows != 200000 || len(run.samples) < 4 {
		t.Fatalf("rows %d samples %d error %v", run.rows, len(run.samples), run.err)
	}
	if maxOf(run.samples) > 8 {
		t.Fatalf("live heap grew to %v MB", run.samples)
	}
}

func TestHeapStaysFlatForASharedFormulaInFourColumns(t *testing.T) {
	var rows strings.Builder
	for index := 1; index <= 200000; index++ {
		fmt.Fprintf(&rows, `<row r="%d">`, index)
		for column := 0; column < 4; column++ {
			if index == 1 {
				fmt.Fprintf(&rows, `<c r="%s1"><f t="shared" si="%d" ref="%s1:%s200000">$E1+%s1</f><v>1</v></c>`, columnLetter(column), column, columnLetter(column), columnLetter(column), columnLetter(column+5))
			} else {
				fmt.Fprintf(&rows, `<c r="%s%d"><f t="shared" si="%d"/><v>%d</v></c>`, columnLetter(column), index, column, index)
			}
		}
		rows.WriteString(`</row>`)
	}
	run := readWithHeapSamples(t, rows.String(), 25000)
	if run.err != nil || run.rows != 200000 || maxOf(run.samples) > 8 {
		t.Fatalf("rows %d error %v samples %v", run.rows, run.err, run.samples)
	}
}

func TestHeapWith65536LiveMasters(t *testing.T) {
	run := readWithHeapSamples(t, mastersOnePerRow(65536, func(index int) string {
		return fmt.Sprintf("B%d*$C$1+SUM(D%d:E%d)", index, index, index)
	}), 10000)
	if run.err != nil || run.rows != 65536 {
		t.Fatalf("rows %d error %v", run.rows, run.err)
	}
	if peak := maxOf(run.samples); peak > 44 {
		t.Fatalf("live heap %v MB", run.samples)
	}
}

func TestHeapWithMastersNearTheByteLimit(t *testing.T) {
	long := `"` + strings.Repeat("x", 7990) + `"`
	run := readWithHeapSamples(t, mastersOnePerRow(2000, func(int) string { return long }), 500)
	if run.err != nil || run.rows != 2000 || maxOf(run.samples) > 44 {
		t.Fatalf("rows %d error %v samples %v", run.rows, run.err, run.samples)
	}
}

func TestHeapWithMastersOf4096References(t *testing.T) {
	references := strings.Repeat("A1+", 2730)
	run := readWithHeapSamples(t, mastersOnePerRow(380, func(int) string { return references }), 100)
	if run.err != nil || run.rows != 380 || maxOf(run.samples) > 44 {
		t.Fatalf("rows %d error %v samples %v", run.rows, run.err, run.samples)
	}
}

func TestHeapStaysFlatForRowsOfLongFormulas(t *testing.T) {
	text := strings.Repeat("SUM(A1:B2)+", 744) + "A1"
	var rows strings.Builder
	for index := 1; index <= 4000; index++ {
		fmt.Fprintf(&rows, `<row r="%d">`, index)
		for column := 0; column < 4; column++ {
			fmt.Fprintf(&rows, `<c r="%s%d"><f>%s</f><v>1</v></c>`, columnLetter(column), index, text)
		}
		rows.WriteString(`</row>`)
	}
	run := readWithHeapSamples(t, rows.String(), 500)
	if run.err != nil || run.rows != 4000 || maxOf(run.samples) > 20 {
		t.Fatalf("rows %d error %v samples %v", run.rows, run.err, run.samples)
	}
}

func TestHeapStaysFlatForArrayFormulas(t *testing.T) {
	var rows strings.Builder
	for index := 1; index <= 200000; index++ {
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d"><f t="array" ref="A%d:A%d">B%d*2</f><v>%d</v></c><c r="C%d"><f t="array" ref="C%d:D%d">SUM(B%d)</f><v>1</v></c></row>`, index, index, index, index, index, index, index, index, index, index)
	}
	run := readWithHeapSamples(t, rows.String(), 25000)
	if run.err != nil || run.rows != 200000 || len(run.samples) < 4 || maxOf(run.samples) > 8 {
		t.Fatalf("rows %d error %v samples %v", run.rows, run.err, run.samples)
	}
}

func twoByteMasters(characters int) string {
	text := `"` + strings.Repeat("€", characters) + `"+B1`
	return mastersOnePerRow(65536, func(int) string { return text })
}

func TestHeapWith65536MastersOfTwoByteTextJustUnderTheByteLimit(t *testing.T) {
	run := readWithHeapSamples(t, twoByteMasters(60), 10000)
	if run.err != nil || run.rows != 65536 || maxOf(run.samples) > 44 {
		t.Fatalf("rows %d error %v samples %v", run.rows, run.err, run.samples)
	}
}

func TestMastersOfTwoByteTextOverTheByteLimitEndInLimitWithABoundedHeap(t *testing.T) {
	run := readWithHeapSamples(t, twoByteMasters(200), 10000)
	failure, ok := run.err.(*ReadError)
	if !ok || failure.Code != CodeLimit || !strings.Contains(failure.Message, "more than 33,554,432 bytes of shared formulas") {
		t.Fatalf("rows %d error %v", run.rows, run.err)
	}
	if peak := maxOf(run.samples); peak > 64 {
		t.Fatalf("live heap %v MB", run.samples)
	}
}

func TestDependantsOfALongSharedFormulaStayFlat(t *testing.T) {
	master := strings.Repeat("A1+", 700)
	rows := fmt.Sprintf(`<row r="1"><c r="A1"><f t="shared" si="0">%s</f><v>1</v></c></row>`, master)
	for row := 1048000; row <= 1048003; row++ {
		rows += fmt.Sprintf(`<row r="%d">%s</row>`, row, childCells(1000))
	}
	path := filepath.Join(t.TempDir(), "amplification.xlsx")
	if err := os.WriteFile(path, formulaFile(t, rows), 0o600); err != nil {
		t.Fatal(err)
	}
	rows = ""
	workbook, err := OpenWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	baseline := liveHeapBytes()
	characters, count := 0, 0
	var peak uint64
	for row, err := range workbook.Rows(withFormulas()) {
		if err != nil {
			t.Fatal(err)
		}
		count++
		for _, value := range row.Values {
			if formula, ok := value.AsFormula(); ok {
				characters += len(formula.Formula)
			}
		}
		peak = max(peak, liveHeapBytes())
	}
	if count != 5 || characters < 28000000 {
		t.Fatalf("rows %d characters %d", count, characters)
	}
	if peak > baseline+40<<20 {
		t.Fatalf("live heap grew by %d MB", (peak-baseline)>>20)
	}
}

func TestAmplificationInputOfTheSecurityReviewEndsWithATypedError(t *testing.T) {
	master := strings.Repeat("1:1+", 2047) + "1:1"
	rows := fmt.Sprintf(`<row r="1"><c r="A1"><f t="shared" si="0">%s</f><v>1</v></c></row><row r="1048000">%s</row>`, master, childCells(1000))
	rows += strings.Repeat(`<row>`+childCells(1000)+`</row>`, 3)
	failure := formulaFailure(t, formulaFile(t, rows))
	if failure.Code != CodeLimit {
		t.Fatalf("got %s %q", failure.Code, failure.Message)
	}
}
