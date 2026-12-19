package xlsx

import (
	"errors"
	"strings"
	"testing"
)

func shiftText(text string, rowOffset, columnOffset int) string {
	return string(appendShifted(nil, compileFormula(text), rowOffset, columnOffset))
}

func countReferences(text string) int {
	return len(compileFormula(text).references) / referenceStride
}

type textCase struct {
	input    string
	expected string
}

func checkCases(t *testing.T, name string, convert func(string) string, cases []textCase) {
	t.Helper()
	for _, c := range cases {
		if got := convert(c.input); got != c.expected {
			t.Errorf("%s(%q) = %q, want %q", name, c.input, got, c.expected)
		}
	}
}

func TestShiftEveryKindOfReference(t *testing.T) {
	checkCases(t, "shift 1,1", func(text string) string { return shiftText(text, 1, 1) }, []textCase{
		{"A1", "B2"}, {"a1", "B2"}, {"SUM(A1:B2)", "SUM(B2:C3)"}, {"$1:3", "$1:4"}, {"1:1", "2:2"}, {"$1:$3", "$1:$3"},
		{"A1:B2:C3", "B2:C3:D4"}, {"A1B2", "A1B2"},
	})
	checkCases(t, "shift 5,5", func(text string) string { return shiftText(text, 5, 5) }, []textCase{{"$A$1", "$A$1"}})
	checkCases(t, "shift 5,1", func(text string) string { return shiftText(text, 5, 1) }, []textCase{{"A$1", "B$1"}})
	checkCases(t, "shift 1,5", func(text string) string { return shiftText(text, 1, 5) }, []textCase{{"$A1", "$A2"}})
	checkCases(t, "shift 1,0", func(text string) string { return shiftText(text, 1, 0) }, []textCase{{"SUM(A1,B2)", "SUM(A2,B3)"}, {"A9", "A10"}})
	checkCases(t, "shift 3,1", func(text string) string { return shiftText(text, 3, 1) }, []textCase{{"A:A", "B:B"}, {"$A:$C", "$A:$C"}, {"B:$C", "C:$C"}})
	checkCases(t, "shift 0,1", func(text string) string { return shiftText(text, 0, 1) }, []textCase{{"Z1", "AA1"}, {"XFC1", "XFD1"}})
}

func TestShiftTextThatIsNotAReferenceStays(t *testing.T) {
	same := []string{
		`"A1"`, `"say ""A1"" now"`, `"A1`, `'A1'`, `'It''s'`, "XFE1", "A1048577", "A0", "A1.5", "1E3", "1.5E+3", "1.5:2", "TRUE:FALSE",
		"{1,2;3,4}", "Table1[[#This Row],[A1]]", "Table1[A1]", "Table1[Col'[A1']]", "[1]", "#REF!", "#N/A", "#DIV/0!", "#NAME?", "#GETTING_DATA",
		"1A1", ".A1", "A1_", `A1\`, "X.A1", "日本語1", "A", "$", "$$$$", "()", "", "R[1]C[1]", "$A$", "$1$",
	}
	for _, text := range same {
		if got := shiftText(text, 3, 2); got != text {
			t.Errorf("shift(%q) = %q", text, got)
		}
	}
}

func TestShiftTrapsWithNamesFunctionsStringsAndSheets(t *testing.T) {
	checkCases(t, "shift 1,1", func(text string) string { return shiftText(text, 1, 1) }, []textCase{
		{"LOG10(A1)", "LOG10(B2)"}, {"XFE1+A1", "XFE1+B2"}, {`"A1"&A1`, `"A1"&B2`}, {"'A1'!A1", "'A1'!B2"}, {"'It''s'!B2", "'It''s'!C3"},
		{"'My ''Sheet'''!B2:C3", "'My ''Sheet'''!C3:D4"}, {"Table1[[#This Row],[A1]]+A1", "Table1[[#This Row],[A1]]+B2"}, {"[1]Sheet1!A1", "[1]Sheet1!B2"},
		{"A1#", "B2#"}, {"@A1", "@B2"}, {"_xlfn.XLOOKUP(A1,B:B,C:C)", "_xlfn.XLOOKUP(B2,C:C,D:D)"}, {"E3+1E3", "F4+1E3"}, {"1.5E-3*A1", "1.5E-3*B2"},
		{"Sheet1:Sheet3!A1", "Sheet1:Sheet3!B2"}, {"Sheet1!A1:Sheet1!B2", "Sheet1!B2:Sheet1!C3"}, {"IFERROR(A1,#N/A)+#REF!", "IFERROR(B2,#N/A)+#REF!"},
		{"{A1,B2}", "{B2,C3}"}, {"Größe+A1", "Größe+B2"}, {"'Überblick ☃'!A1", "'Überblick ☃'!B2"}, {`"unterminated A1`, `"unterminated A1`},
		{"'unterminated A1", "'unterminated A1"}, {"Table1[unterminated A1", "Table1[unterminated A1"},
	})
	if got := shiftText("TAX2023", 1, 0); got != "TAX2024" {
		t.Errorf("TAX2023 shifted to %q", got)
	}
}

func TestShiftOutsideTheSheetBecomesRefError(t *testing.T) {
	cases := []struct {
		input    string
		row, col int
		expected string
	}{
		{"A1", -1, 0, "#REF!"}, {"A1", 0, -1, "#REF!"}, {"A1048576", 1, 0, "#REF!"}, {"XFD1", 0, 1, "#REF!"}, {"Sheet2!A1", -1, 0, "Sheet2!#REF!"},
		{"SUM(A1:A3)", -1, 0, "SUM(#REF!)"}, {"SUM(A2:A3)", -1, 0, "SUM(A1:A2)"}, {"A1048575:A1048576", 1, 0, "#REF!"}, {"$A$1", -5, -5, "$A$1"},
		{"A$1", -5, 0, "A$1"}, {"$A1", 0, -5, "$A1"}, {"1:3", -1, 0, "#REF!"}, {"1:3", 0, -9, "1:3"}, {"A:C", 0, -1, "#REF!"}, {"B:C", 0, -1, "A:B"},
		{"A:A", -9, 0, "A:A"}, {"A1+B1", -1, 0, "#REF!+#REF!"}, {"A2+A1", -1, 0, "A1+#REF!"}, {"A1", 1000000000, 0, "#REF!"},
		{"a1+$b$2", 0, 0, "a1+$b$2"}, {"$a$1+a1", 5, 5, "$a$1+F6"},
	}
	for _, c := range cases {
		if got := shiftText(c.input, c.row, c.col); got != c.expected {
			t.Errorf("shift(%q, %d, %d) = %q, want %q", c.input, c.row, c.col, got, c.expected)
		}
	}
}

func TestCompileReferenceTable(t *testing.T) {
	counts := map[string]int{"A1:B2": 2, "A1:B2:C3": 3, "A:C": 2, "1:3": 2, "SUM(A1,B2)": 2, "LOG10(1)": 0}
	for text, want := range counts {
		if got := countReferences(text); got != want {
			t.Errorf("%q has %d references, want %d", text, got, want)
		}
	}
	if got := compileFormula("SUM(A1:B2)").bytes(); got != 20+2*24+320 {
		t.Errorf("bytes = %d", got)
	}
	if got := compileFormula(strings.Repeat("€", 10)).bytes(); got != 30+320 {
		t.Errorf("two-byte bytes = %d", got)
	}
	if got := compileFormula(strings.Repeat("😀", 10)).bytes(); got != 40+320 {
		t.Errorf("four-byte bytes = %d", got)
	}
}

func TestFormulaTooLongIsALimitError(t *testing.T) {
	err := formulaTooLong("Cell B5", maxFormulaChars)
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeLimit || failure.Message != "Cell B5 has a formula longer than 8,192 characters" {
		t.Fatalf("got %v", err)
	}
}

func TestR1C1EachRowOfTheTable(t *testing.T) {
	cases := []textCase{
		{"R2C3", "$C$2"}, {"R[-1]C", "B4"}, {"RC[2]", "D5"}, {"R[1]C[-1]", "A6"}, {"RC", "B5"}, {"R2", "$2:$2"}, {"R[1]", "6:6"}, {"R", "5:5"},
		{"C3", "$C:$C"}, {"C[-1]", "A:A"}, {"C", "B:B"}, {"R1C1:R2C2", "$A$1:$B$2"}, {"R[-1]C:R[1]C", "B4:B6"}, {"R[-9999999]C", "#REF!"},
		{"RC[20000]", "#REF!"}, {"R[-5]C", "#REF!"}, {"R[1048572]C", "#REF!"}, {"R[1048571]C", "B1048576"}, {"R[1048570]C", "B1048575"},
		{"RC[-2]", "#REF!"}, {"RC[16382]", "XFD5"}, {"RC[16383]", "#REF!"}, {"r2c3", "$C$2"}, {"R2:R3", "$2:$3"}, {"C1:C2", "$A:$B"},
		{"RC:RC[1]", "B5:C5"}, {"R[-1]C[-1]:R[1]C[1]", "A4:C6"}, {"R[-5]C:R[1]C", "#REF!"},
	}
	checkCases(t, "r1c1", func(text string) string { return r1c1ToA1(text, 5, 2) }, cases)
}

func TestR1C1TextThatIsNotAReferenceStays(t *testing.T) {
	same := []string{
		`"R1C1"`, "'R1C1'", "R12345678C1", "R[-12345678]C", "R1C12345678", "R0C1", "R1C0", "R1048577C1", "R1C16385", "RCX", "XR1C1", "1R1C1", "R1C1(", "RC[1](",
		"R[1", "R[-]C", "R[+1]C", "R[1]C[", "ROW()", "COUNT(1)", "Table1[[#This Row],[R1C1]]", "[1]", "#REF!", "#N/A", "R1C1!", "C.1", "1E3", "A1", "A1:B2", "", "R.", "R_", `R\`,
	}
	for _, text := range same {
		if got := r1c1ToA1(text, 5, 2); got != text {
			t.Errorf("r1c1(%q) = %q", text, got)
		}
	}
}

func TestR1C1ReferencesInsideFormulas(t *testing.T) {
	checkCases(t, "r1c1 B5", func(text string) string { return r1c1ToA1(text, 5, 2) }, []textCase{
		{"ROUND(R[1]C,0)", "ROUND(B6,0)"}, {"SUM(R[-3]C:R[-1]C)", "SUM(B2:B4)"}, {"RC[1]+RC[-1]", "C5+A5"}, {"'R1C1'!R1C1", "'R1C1'!$A$1"},
		{"Sheet1!R[1]C", "Sheet1!B6"}, {"LOG10(RC)", "LOG10(B5)"}, {"Table1[[#This Row],[R1C1]]+RC", "Table1[[#This Row],[R1C1]]+B5"},
		{`IF(RC[1]="R1C1",#N/A,RC)`, `IF(C5="R1C1",#N/A,B5)`}, {"SUM(R[-4]C:R[-1]C)", "SUM(B1:B4)"}, {"SUM(R[-5]C:R[-1]C)", "SUM(#REF!)"},
	})
	checkCases(t, "r1c1 A1", func(text string) string { return r1c1ToA1(text, 1, 1) }, []textCase{{"R[1]C[1]+1.5E+3", "B2+1.5E+3"}, {"{1,2;3,4}+RC", "{1,2;3,4}+A1"}})
	if got := r1c1ToA1("RC[1]", 1, 16384); got != "#REF!" {
		t.Errorf("got %q", got)
	}
	if got := r1c1ToA1("Größe+RC", 2, 3); got != "Größe+C2" {
		t.Errorf("got %q", got)
	}
}

func TestR1C1PositionsUseTheRealRowAndColumn(t *testing.T) {
	cases := []struct {
		input    string
		row, col int
		expected string
	}{
		{"R[-1]C[-1]", 2, 2, "A1"}, {"R[-1]C[-1]", 1, 2, "#REF!"}, {"RC", 1048576, 16384, "XFD1048576"}, {"R", 1048576, 16384, "1048576:1048576"},
	}
	for _, c := range cases {
		if got := r1c1ToA1(c.input, c.row, c.col); got != c.expected {
			t.Errorf("r1c1(%q, %d, %d) = %q", c.input, c.row, c.col, got)
		}
	}
}

func TestR1C1ArrayRange(t *testing.T) {
	good := []textCase{{"R2C3:R4C3", "C2:C4"}, {"R[1]C[1]", "C6"}, {"RC:R[2]C", "B5:B7"}}
	for _, c := range good {
		if got, ok := r1c1RangeToA1(c.input, 5, 2); !ok || got != c.expected {
			t.Errorf("range(%q) = %q %v", c.input, got, ok)
		}
	}
	if got, ok := r1c1RangeToA1("R2C3", 1, 1); !ok || got != "C2" {
		t.Errorf("got %q %v", got, ok)
	}
	for _, text := range []string{"", "R2", "C2", "R1C1:R2", "R[-5]C", "R1C1:R[-9]C", "x", "R1C1:R2C2x", "R1C1:", "R1C1R2C2", "R1C1:R2C2:R3C3", "R1C1("} {
		if got, ok := r1c1RangeToA1(text, 5, 2); ok {
			t.Errorf("range(%q) = %q, want a failure", text, got)
		}
	}
}

func TestR1C1OutputGrowsEightTimesAtMost(t *testing.T) {
	text := strings.Repeat("R+", 16384)
	output := r1c1ToA1(text, 1048576, 16384)
	if len(output) != 16*16384 || len(output) > 8*len(text) {
		t.Fatalf("output has %d bytes", len(output))
	}
}

func TestArrayBoundsParser(t *testing.T) {
	good := map[string]arrayBounds{
		"C2:C4": {2, 1, 2, 3}, "a1": {0, 0, 0, 0}, "XFD1048576": {16383, 1048575, 16383, 1048575}, "A1:B2": {0, 0, 1, 1}, "zzz9999999": {18277, 9999998, 18277, 9999998},
	}
	for text, want := range good {
		if got, ok := parseArrayBounds(text); !ok || got != want {
			t.Errorf("parse(%q) = %v %v, want %v", text, got, ok, want)
		}
	}
	for _, text := range []string{"", "A", "1", "A0", "A01", "A1:", ":A1", "A1:B", "A1:B2:C3", "AAAA1", "A12345678", "$A$1", " A1", "A1 ", "A1\n", "A1;B2"} {
		if got, ok := parseArrayBounds(text); ok {
			t.Errorf("parse(%q) = %v, want a failure", text, got)
		}
	}
}

func TestArrayAreasRules(t *testing.T) {
	var areas arrayAreas
	if areas.formulaProblem(0, 0) != "" {
		t.Fatal("a fresh sheet has no problem")
	}
	first, _ := parseArrayBounds("C1:C3")
	if problem := areas.claim(first); problem != "" {
		t.Fatal(problem)
	}
	if areas.formulaProblem(1, 2) == "" || areas.formulaProblem(3, 2) != "" || areas.formulaProblem(1, 3) != "" {
		t.Fatal("a formula inside the range must fail, and one outside must pass")
	}
	overlap, _ := parseArrayBounds("C2:C4")
	if areas.claim(overlap) == "" {
		t.Fatal("an overlap must fail")
	}
	if areas.formulaProblem(0, 20000) != "" {
		t.Fatal("a column past the sheet is not a problem of the areas")
	}
}

func TestUTF16UnitsOfBytesCountsEachInvalidByteAsOneUnit(t *testing.T) {
	cases := []struct {
		text string
		want int
	}{
		{"abc", 3},
		{"日本", 2},
		{"\U0001F600", 2},
		{"\x80\x80\x80", 3},
		{"a\xffb\xc3", 4},
		{"\xf0\x9f\x98", 3},
	}
	for _, c := range cases {
		if got := utf16UnitsOfBytes([]byte(c.text)); got != c.want {
			t.Errorf("%q: got %d want %d", c.text, got, c.want)
		}
	}
}

func TestInsertRowsFormulaWithInvalidBytesCountsThemAsUnitsForTheLengthLimit(t *testing.T) {
	text := "A2+\"" + strings.Repeat("\x80", 8190) + "\""
	if len(text) != 8195 {
		t.Fatalf("length %d", len(text))
	}
	plan, err := newRowInsertPlan([]insertPoint{{row: 1, extra: 1}}, "Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	result, err := insertRows(compileFormulaWithPrefixes(text), plan, true, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(result, "A3+") || !plan.formulaTooLong {
		t.Fatalf("result %q tooLong %v", result[:3], plan.formulaTooLong)
	}
}

func TestCompiledFormulaBytesCountThePrefixes(t *testing.T) {
	plain := compileFormula("Sheet2!A1+B2").bytes()
	with := compileFormulaWithPrefixes("Sheet2!A1+B2")
	want := plain + int64(len(with.prefixes))*4
	if len(with.prefixes) == 0 || with.bytes() != want {
		t.Fatalf("plain %d with %d want %d", plain, with.bytes(), want)
	}
}
