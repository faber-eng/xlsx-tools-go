package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func formulaCell(formula string, result Value) Value {
	return Formula(formula).WithResult(result).Value()
}

func arrayFormulaCell(formula string, result Value, array string) Value {
	return Formula(formula).WithResult(result).WithArray(array).Value()
}

func formulaFile(t testing.TB, rows string) []byte {
	t.Helper()
	return buildTestXLSX(t, testSheet(rows), buildOptions{})
}

func spreadsheetMLFile(rows string) []byte {
	return []byte(`<?xml version="1.0"?><Workbook xmlns="urn:schemas-microsoft-com:office:spreadsheet" xmlns:ss="urn:schemas-microsoft-com:office:spreadsheet"><Worksheet ss:Name="Sheet1"><Table>` + rows + `</Table></Worksheet></Workbook>`)
}

func readFormulaRows(file []byte, options ReadOptions) ([][]Value, error) {
	workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		return nil, err
	}
	defer workbook.Close()
	var rows [][]Value
	for row, err := range workbook.Rows(options) {
		if err != nil {
			return nil, err
		}
		rows = append(rows, row.Values)
	}
	return rows, nil
}

func withFormulas() ReadOptions {
	return ReadOptions{Formulas: true, Location: time.UTC}
}

func mustReadFormulas(t *testing.T, file []byte) [][]Value {
	t.Helper()
	rows, err := readFormulaRows(file, withFormulas())
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func formulaFailure(t *testing.T, file []byte) *ReadError {
	t.Helper()
	_, err := readFormulaRows(file, withFormulas())
	var failure *ReadError
	if !errors.As(err, &failure) {
		t.Fatalf("want a ReadError, got %v", err)
	}
	return failure
}

func formulaOf(t *testing.T, value Value) FormulaValue {
	t.Helper()
	formula, ok := value.AsFormula()
	if !ok {
		t.Fatalf("want a formula value, got kind %d", value.Kind())
	}
	return formula
}

func sameFormulaRows(t *testing.T, got, want [][]Value) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows differ\ngot:  %#v\nwant: %#v", got, want)
	}
}

func TestPlainFormulaGivesTextAndSavedResult(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t, `<row r="1"><c r="A1"><f>SUM(B1:B3)</f><v>6</v></c><c r="B1" t="str"><f>"a"&amp;"b"</f><v>ab</v></c><c r="C1" t="b"><f>TRUE()</f><v>1</v></c><c r="D1" t="e"><f>1/0</f><v>#DIV/0!</v></c></row>`))
	sameFormulaRows(t, rows, [][]Value{{formulaCell("SUM(B1:B3)", Number(6)), formulaCell(`"a"&"b"`, Text("ab")), formulaCell("TRUE()", Bool(true)), formulaCell("1/0", Text("#DIV/0!"))}})
}

func TestFormulaWithoutSavedResultHasEmptyResult(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t, `<row r="1"><c r="A1"><f>A2+1</f></c><c r="B1"><f>A2+1</f><v></v></c></row>`))
	sameFormulaRows(t, rows, [][]Value{{formulaCell("A2+1", Empty()), formulaCell("A2+1", Empty())}})
}

func TestFormulaTextLosesOneEqualsSignAndDecodesEscapes(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t, `<row r="1"><c r="A1"><f>=A2+1</f><v>1</v></c><c r="B1"><f>"_x0041_"</f><v>1</v></c><c r="C1"><f>==A1</f><v>1</v></c></row>`))
	if formulaOf(t, rows[0][0]).Formula != "A2+1" || formulaOf(t, rows[0][1]).Formula != `"A"` || formulaOf(t, rows[0][2]).Formula != "=A1" {
		t.Fatalf("got %#v", rows)
	}
}

func TestEmptyFElementGivesPlainResult(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t, `<row r="1"><c r="A1"><f/><v>5</v></c><c r="B1"><f></f><v>6</v></c><c r="C1"><f>=</f><v>7</v></c></row>`))
	sameFormulaRows(t, rows, [][]Value{{Number(5), Number(6), Number(7)}})
}

func TestWithoutOptionFormulaCellGivesOnlyResult(t *testing.T) {
	file := formulaFile(t, `<row r="1"><c r="A1"><f>SUM(B1:B3)</f><v>6</v></c><c r="B1"><f>A1</f></c></row>`)
	rows, err := readFormulaRows(file, ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sameFormulaRows(t, rows, [][]Value{{Number(6)}})
}

func TestFormulaResultFollowsTheDateOptions(t *testing.T) {
	file := formulaFile(t, `<row r="1"><c r="A1" t="d"><f>DATE(2024,1,2)</f><v>2024-01-02T00:00:00Z</v></c></row>`)
	rows := mustReadFormulas(t, file)
	if _, isDate := formulaOf(t, rows[0][0]).Result.AsTime(); !isDate {
		t.Fatalf("got %#v", rows)
	}
}

func TestSharedFormulaShiftsForEachDependant(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t,
		`<row r="1"><c r="B1"><f t="shared" ref="B1:C3" si="0">A1*$D$1+E$1</f><v>1</v></c><c r="C1"><f t="shared" si="0"/><v>2</v></c></row>`+
			`<row r="2"><c r="B2"><f t="shared" si="0"/><v>3</v></c><c r="C2"><f t="shared" si="0"/><v>4</v></c></row>`+
			`<row r="3"><c r="B3"><f t="shared" si="0"/><v>5</v></c></row>`))
	sameFormulaRows(t, rows, [][]Value{
		{Empty(), formulaCell("A1*$D$1+E$1", Number(1)), formulaCell("B1*$D$1+F$1", Number(2))},
		{Empty(), formulaCell("A2*$D$1+E$1", Number(3)), formulaCell("B2*$D$1+F$1", Number(4))},
		{Empty(), formulaCell("A3*$D$1+E$1", Number(5))},
	})
}

func TestDependantOutsideTheSheetGivesRefError(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t, `<row r="1"><c r="A1"><f t="shared" ref="A1:B1" si="0">Sheet2!XFD1+$A1</f><v>1</v></c><c r="B1"><f t="shared" si="0"/><v>2</v></c></row>`))
	if formulaOf(t, rows[0][0]).Formula != "Sheet2!XFD1+$A1" || formulaOf(t, rows[0][1]).Formula != "Sheet2!#REF!+$A1" {
		t.Fatalf("got %#v", rows)
	}
}

func TestSharedElementWithOwnTextKeepsIt(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t, `<row r="1"><c r="B1"><f t="shared" ref="B1:B2" si="0">A1+1</f><v>1</v></c></row><row r="2"><c r="B2"><f t="shared" si="0">A2+10</f><v>2</v></c></row>`))
	if formulaOf(t, rows[1][1]).Formula != "A2+10" {
		t.Fatalf("got %#v", rows)
	}
}

func TestSharedIndexCanBeReusedAfterTheGroupEnds(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t,
		`<row r="1"><c r="B1"><f t="shared" ref="B1:B2" si="0">A1</f><v>1</v></c></row>`+
			`<row r="2"><c r="B2"><f t="shared" si="0"/><v>2</v></c></row>`+
			`<row r="3"><c r="B3"><f t="shared" ref="B3:B4" si="0">A3*2</f><v>3</v></c></row>`+
			`<row r="4"><c r="B4"><f t="shared" si="0"/><v>4</v></c></row>`))
	if formulaOf(t, rows[1][1]).Formula != "A2" || formulaOf(t, rows[3][1]).Formula != "A4*2" {
		t.Fatalf("got %#v", rows)
	}
}

func TestSharedMasterWithoutRangeLivesToTheEnd(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t, `<row r="1"><c r="B1"><f t="shared" si="3">A1</f><v>1</v></c></row><row r="500"><c r="B500"><f t="shared" si="3"/><v>2</v></c></row>`))
	if formulaOf(t, rows[1][1]).Formula != "A500" {
		t.Fatalf("got %#v", rows)
	}
}

func TestSharedProblems(t *testing.T) {
	cases := []struct {
		name    string
		rows    string
		message string
	}{
		{"after the range", `<row r="1"><c r="B1"><f t="shared" ref="B1:B2" si="0">A1</f><v>1</v></c></row><row r="3"><c r="B3"><f t="shared" si="0"/><v>2</v></c></row>`, "Cell B3 is not valid: it uses the shared formula 0, which has no master cell before it"},
		{"before the master", `<row r="1"><c r="B1"><f t="shared" si="3"/><v>1</v></c></row><row r="2"><c r="B2"><f t="shared" ref="B2:B3" si="3">A2</f><v>2</v></c></row>`, "Cell B1 is not valid: it uses the shared formula 3, which has no master cell before it"},
		{"no index", `<row r="1"><c r="B1"><f t="shared">A1</f><v>1</v></c></row>`, "Cell B1 is not valid: the shared formula index"},
	}
	for _, index := range []string{"x", "-1", "1e3", "12345678901234567890", "2147483648", ""} {
		cases = append(cases, struct {
			name    string
			rows    string
			message string
		}{"index " + index, fmt.Sprintf(`<row r="1"><c r="B1"><f t="shared" si="%s">A1</f><v>1</v></c></row>`, index), "Cell B1 is not valid: the shared formula index"})
	}
	for _, c := range cases {
		failure := formulaFailure(t, formulaFile(t, c.rows))
		if failure.Code != CodeBadValue || !strings.Contains(failure.Message, c.message) {
			t.Errorf("%s: got %s %q", c.name, failure.Code, failure.Message)
		}
	}
	rows := mustReadFormulas(t, formulaFile(t, `<row r="1"><c r="B1"><f t="shared" si="2147483647">A1</f><v>1</v></c></row>`))
	if len(rows) != 1 {
		t.Fatal("the largest index must pass")
	}
}

func TestArrayFormulaKeepsRangeAndOtherCellsGiveResults(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t,
		`<row r="2"><c r="C2"><f t="array" ref="C2:C4">A2:A4*2</f><v>2</v></c></row><row r="3"><c r="C3"><v>4</v></c></row><row r="4"><c r="C4"><v>6</v></c></row>`))
	sameFormulaRows(t, rows, [][]Value{{Empty(), Empty(), arrayFormulaCell("A2:A4*2", Number(2), "C2:C4")}, {Empty(), Empty(), Number(4)}, {Empty(), Empty(), Number(6)}})
}

func TestArrayFormulaWithBadRangeFails(t *testing.T) {
	for _, bad := range []string{"", "C2:", "XFE1", "A0", "A1048577", "A1:B2:C3", "x", "A1B2"} {
		failure := formulaFailure(t, formulaFile(t, fmt.Sprintf(`<row r="2"><c r="C2"><f t="array" ref="%s">A2</f><v>2</v></c></row>`, bad)))
		if failure.Code != CodeBadValue || !strings.Contains(failure.Message, "Cell C2 is not valid: it has an array formula with") {
			t.Errorf("%q: got %s %q", bad, failure.Code, failure.Message)
		}
	}
	if failure := formulaFailure(t, formulaFile(t, `<row r="2"><c r="C2"><f t="array">A2</f><v>2</v></c></row>`)); failure.Code != CodeBadValue {
		t.Fatalf("got %s", failure.Code)
	}
}

func TestDataTableCellGivesItsResult(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t, `<row r="1"><c r="B1"><f t="dataTable" ref="B1:B2" dt2D="0" dtr="0" r1="A1"/><v>7</v></c></row><row r="2"><c r="B2"><v>8</v></c></row>`))
	sameFormulaRows(t, rows, [][]Value{{Empty(), Number(7)}, {Empty(), Number(8)}})
}

func TestFormulaTextCountsAgainstTheTextLimit(t *testing.T) {
	file := formulaFile(t, `<row r="1"><c r="A1"><f>SUM(B1:B3)</f><v>6</v></c></row>`)
	for limit, wantFailure := range map[int64]bool{9: true, 10: false} {
		workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), WithMaxTextBytes(limit))
		if err != nil {
			t.Fatal(err)
		}
		var failure error
		for _, err := range workbook.Rows(withFormulas()) {
			if err != nil {
				failure = err
			}
		}
		workbook.Close()
		var readErr *ReadError
		if wantFailure != errors.As(failure, &readErr) || (wantFailure && readErr.Code != CodeLimit) {
			t.Errorf("limit %d: got %v", limit, failure)
		}
	}
	workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), WithMaxTextBytes(0))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	for _, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			t.Fatalf("a read without formulas must not charge the formula: %v", err)
		}
	}
}

func TestFormulaLengthLimitIs8192Characters(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t, fmt.Sprintf(`<row r="1"><c r="A1"><f>"%s"</f><v>1</v></c></row>`, strings.Repeat("x", 8190))))
	if len(formulaOf(t, rows[0][0]).Formula) != 8192 {
		t.Fatal("8,192 characters must pass")
	}
	failure := formulaFailure(t, formulaFile(t, fmt.Sprintf(`<row r="1"><c r="B5"><f>"%s"</f><v>1</v></c></row>`, strings.Repeat("x", 8191))))
	if failure.Code != CodeLimit || failure.Message != "Cell B1 has a formula longer than 8,192 characters" {
		t.Fatalf("got %s %q", failure.Code, failure.Message)
	}
	emoji := mustReadFormulas(t, formulaFile(t, fmt.Sprintf(`<row r="1"><c r="A1"><f>"%s"</f><v>1</v></c></row>`, strings.Repeat("😀", 4095))))
	if len(emoji) != 1 {
		t.Fatal("4,095 emoji with two quotes are 8,192 units and must pass")
	}
	if failure := formulaFailure(t, formulaFile(t, fmt.Sprintf(`<row r="1"><c r="A1"><f>"%s"</f><v>1</v></c></row>`, strings.Repeat("😀", 4096)))); failure.Code != CodeLimit {
		t.Fatalf("got %s", failure.Code)
	}
}

func TestObjectsUseTheResultOfAFormulaHeader(t *testing.T) {
	file := formulaFile(t,
		`<row r="1"><c r="A1" t="str"><f>"Total"</f><v>Total</v></c><c r="B1"><f>1+1</f></c><c r="C1" t="str"><v>Name</v></c></row>`+
			`<row r="2"><c r="A2"><f>SUM(C2:C3)</f><v>9</v></c><c r="B2"><v>2</v></c><c r="C2" t="str"><v>x</v></c></row>`)
	workbook := openTestWorkbook(t, file)
	defer workbook.Close()
	var objects []ReadObject
	for object, err := range workbook.Objects(withFormulas()) {
		if err != nil {
			t.Fatal(err)
		}
		objects = append(objects, object)
	}
	if len(objects) != 1 || !reflect.DeepEqual(objects[0].Keys, []string{"Total", "B", "Name"}) {
		t.Fatalf("got %#v", objects)
	}
	total, _ := objects[0].Get("Total")
	if !reflect.DeepEqual(total, formulaCell("SUM(C2:C3)", Number(9))) {
		t.Fatalf("got %#v", total)
	}
}

func TestOtherFormatsIgnoreTheOption(t *testing.T) {
	html := []byte("<table><tr><td>1</td><td>b</td></tr></table>")
	rows, err := readFormulaRows(html, withFormulas())
	if err != nil {
		t.Fatal(err)
	}
	sameFormulaRows(t, rows, [][]Value{{Number(1), Text("b")}})
	tsv := []byte("1\t=SUM(A1)\nx\ty\n")
	rows, err = readFormulaRows(tsv, withFormulas())
	if err != nil {
		t.Fatal(err)
	}
	sameFormulaRows(t, rows, [][]Value{{Number(1), Text("=SUM(A1)")}, {Text("x"), Text("y")}})
}

func TestArrayRangesThatExcelWouldRepairFail(t *testing.T) {
	cases := map[string]string{
		"reversed range":                    `<row r="4"><c r="C4"><f t="array" ref="C4:C2">1</f><v>1</v></c></row>`,
		"range without the cell":            `<row r="2"><c r="C2"><f t="array" ref="D9">1</f><v>1</v></c></row>`,
		"formula not in the top left cell":  `<row r="3"><c r="C3"><f t="array" ref="C2:C4">1</f><v>1</v></c></row>`,
		"same row, not the top left cell":   `<row r="1"><c r="B1"><f t="array" ref="A1:B2">1</f><v>1</v></c></row>`,
		"more than 1,048,576 cells":         `<row r="1"><c r="A1"><f t="array" ref="A1:XFD1048576">1</f><v>1</v></c></row>`,
		"overlap":                           `<row r="1"><c r="C1"><f t="array" ref="C1:C3">1</f><v>1</v></c></row><row r="2"><c r="C2"><f t="array" ref="C2:C4">1</f><v>1</v></c></row>`,
		"plain formula inside":              `<row r="1"><c r="C1"><f t="array" ref="C1:C3">1</f><v>1</v></c></row><row r="2"><c r="C2"><f>1+1</f><v>2</v></c></row>`,
		"shared formula inside":             `<row r="1"><c r="C1"><f t="array" ref="C1:D1">1</f><v>1</v></c><c r="D1"><f t="shared" si="0">1</f><v>1</v></c></row>`,
		"overlap in one row":                `<row r="1"><c r="A1"><f t="array" ref="A1:B1">1</f><v>1</v></c><c r="B1"><f t="array" ref="B1">1</f><v>1</v></c></row>`,
		"formula in a later row of a range": `<row r="1"><c r="C1"><f t="array" ref="C1:D3">1</f><v>1</v></c></row><row r="3"><c r="D3"><f>2</f><v>2</v></c></row>`,
	}
	for name, rows := range cases {
		if failure := formulaFailure(t, formulaFile(t, rows)); failure.Code != CodeBadValue {
			t.Errorf("%s: got %s", name, failure.Code)
		}
	}
}

func TestValuesAndFormulasOutsideAnArrayRangePass(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t,
		`<row r="1"><c r="C1"><f t="array" ref="C1:C2">A1:A2</f><v>1</v></c><c r="D1"><f>1+1</f><v>2</v></c></row>`+
			`<row r="2"><c r="C2"><v>4</v></c></row>`+
			`<row r="3"><c r="C3"><f t="array" ref="C3">1</f><v>1</v></c></row>`))
	if formulaOf(t, rows[0][2]).Array != "C1:C2" || !reflect.DeepEqual(rows[1][2], Number(4)) || formulaOf(t, rows[2][2]).Array != "C3" {
		t.Fatalf("got %#v", rows)
	}
}

func TestFormulaElementInsideTextKeepsTheText(t *testing.T) {
	inline := mustReadFormulas(t, formulaFile(t, `<row r="1"><c r="A1" t="inlineStr"><is><t>ab<f/>cd</t></is></c></row>`))
	sameFormulaRows(t, inline, [][]Value{{Text("abcd")}})
	plain, err := readFormulaRows(formulaFile(t, `<row r="1"><c r="A1" t="inlineStr"><is><t>ab<f/>cd</t></is></c></row>`), ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sameFormulaRows(t, plain, [][]Value{{Text("abcd")}})
	value := mustReadFormulas(t, formulaFile(t, `<row r="1"><c r="A1" t="str"><f>1</f><v>ab<f t="dataTable"/>cd</v></c></row>`))
	sameFormulaRows(t, value, [][]Value{{formulaCell("1", Text("abcd"))}})
}

func TestValueInsideFormulaTextKeepsTheFormulaText(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t, `<row r="1"><c r="A1"><f>A1<v/>+B1</f><v>1</v></c></row>`))
	sameFormulaRows(t, rows, [][]Value{{formulaCell("A1+B1", Number(1))}})
}

func TestFormulaCellStaysInPlaceInSparseRows(t *testing.T) {
	rows := mustReadFormulas(t, formulaFile(t, `<row r="3"><c r="C3"><f>1+1</f><v>2</v></c></row><row r="5"><c r="B5"><f>A3</f></c></row>`))
	sameFormulaRows(t, rows, [][]Value{{Empty(), Empty(), formulaCell("1+1", Number(2))}, {Empty(), formulaCell("A3", Empty())}})
}

func spreadsheetMLNumber(formula, text, extra string) string {
	attribute := ""
	if formula != "\x00" {
		attribute = ` ss:Formula="` + formula + `"`
	}
	return `<Cell` + attribute + extra + `><Data ss:Type="Number">` + text + `</Data></Cell>`
}

func spreadsheetMLFormulaOf(t *testing.T, formula string, row, column int) string {
	t.Helper()
	cell := fmt.Sprintf(`<Cell ss:Index="%d" ss:Formula="%s"><Data ss:Type="Number">1</Data></Cell>`, column, formula)
	rows, err := readFormulaRows(spreadsheetMLFile(fmt.Sprintf(`<Row ss:Index="%d">%s</Row>`, row, cell)), withFormulas())
	if err != nil {
		t.Fatal(err)
	}
	return formulaOf(t, rows[0][column-1]).Formula
}

func TestSpreadsheetMLFormulaKinds(t *testing.T) {
	file := spreadsheetMLFile(`<Row>` + spreadsheetMLNumber("=1+2", "3", "") +
		`<Cell ss:Formula="=&quot;a&quot;&amp;&quot;b&quot;"><Data ss:Type="String">ab</Data></Cell><Cell ss:Formula="=1=1"><Data ss:Type="Boolean">1</Data></Cell><Cell><Data ss:Type="Number">9</Data></Cell></Row>`)
	rows := mustReadFormulas(t, file)
	sameFormulaRows(t, rows, [][]Value{{formulaCell("1+2", Number(3)), formulaCell(`"a"&"b"`, Text("ab")), formulaCell("1=1", Bool(true)), Number(9)}})
}

func TestSpreadsheetMLNoDataAndEmptyFormula(t *testing.T) {
	rows := mustReadFormulas(t, spreadsheetMLFile(`<Row><Cell ss:Formula="=RC[1]"/>`+spreadsheetMLNumber("", "5", "")+spreadsheetMLNumber("=", "6", "")+`</Row>`))
	sameFormulaRows(t, rows, [][]Value{{formulaCell("B1", Empty()), Number(5), Number(6)}})
}

func TestSpreadsheetMLConversions(t *testing.T) {
	cases := []struct {
		formula  string
		row, col int
		expected string
	}{
		{"=R[-1]C+RC[2]+R[1]C[-1]", 5, 2, "B4+D5+A6"}, {"=RC", 3, 3, "C3"}, {"=R2C3", 9, 9, "$C$2"}, {"=R2C[1]+R[1]C3", 4, 4, "E$2+$C5"},
		{"=SUM(R[-3]C:R[-1]C)", 4, 1, "SUM(A1:A3)"}, {"=SUM(R1C1:R2C2)", 9, 9, "SUM($A$1:$B$2)"},
		{"=Sheet2!R[1]C+'My Sheet'!R1C1", 2, 2, "Sheet2!B3+'My Sheet'!$A$1"}, {"=SUM(R)", 5, 2, "SUM(5:5)"}, {"=SUM(C)", 5, 2, "SUM(B:B)"},
		{"=SUM(R2)+SUM(C[-1])", 5, 3, "SUM($2:$2)+SUM(B:B)"}, {"=SUM(C3)", 5, 3, "SUM($C:$C)"},
		{"=&quot;R1C1&quot;&amp;&apos;R1C1&apos;!RC&amp;LOG10(R[1]C)", 2, 2, `"R1C1"&'R1C1'!B2&LOG10(B3)`},
		{"=ROUND(1,2)+ROW()+COLUMN()+RC1+RCX+Rows", 1, 1, "ROUND(1,2)+ROW()+COLUMN()+$A1+RCX+Rows"}, {"=R[-5]C+RC[-5]", 2, 2, "#REF!+#REF!"},
	}
	for _, c := range cases {
		if got := spreadsheetMLFormulaOf(t, c.formula, c.row, c.col); got != c.expected {
			t.Errorf("%s at %d,%d = %q, want %q", c.formula, c.row, c.col, got, c.expected)
		}
	}
}

func TestSpreadsheetMLMergeAcrossSetsTheColumn(t *testing.T) {
	rows := mustReadFormulas(t, spreadsheetMLFile(`<Row><Cell ss:MergeAcross="2"><Data ss:Type="Number">1</Data></Cell>`+spreadsheetMLNumber("=RC[-1]", "2", "")+`</Row>`))
	if !reflect.DeepEqual(rows[0][3], formulaCell("C1", Number(2))) {
		t.Fatalf("got %#v", rows)
	}
}

func TestSpreadsheetMLArrayRange(t *testing.T) {
	rows := mustReadFormulas(t, spreadsheetMLFile(`<Row ss:Index="2">`+spreadsheetMLNumber("=R[-1]C", "1", ` ss:ArrayRange="RC:R[2]C"`)+`</Row>`))
	if !reflect.DeepEqual(rows[0][0], arrayFormulaCell("A1", Number(1), "A2:A4")) {
		t.Fatalf("got %#v", rows)
	}
	failure := formulaFailure(t, spreadsheetMLFile(`<Row>`+spreadsheetMLNumber("=1", "1", ` ss:ArrayRange="R[-5]C"`)+`</Row>`))
	if failure.Code != CodeBadValue || !strings.HasPrefix(failure.Message, "Cell A1 is not valid") {
		t.Fatalf("got %s %q", failure.Code, failure.Message)
	}
}

func TestSpreadsheetMLFormulaLimit(t *testing.T) {
	accepted := mustReadFormulas(t, spreadsheetMLFile(`<Row>`+spreadsheetMLNumber("="+strings.Repeat("1", 32767), "1", "")+`</Row>`))
	if len(formulaOf(t, accepted[0][0]).Formula) != 32767 {
		t.Fatal("32,767 characters must pass")
	}
	failure := formulaFailure(t, spreadsheetMLFile(`<Row>`+spreadsheetMLNumber("="+strings.Repeat("1", 32769), "1", "")+`</Row>`))
	if failure.Code != CodeLimit || failure.Message != "Cell A1 has a formula longer than 32,768 characters" {
		t.Fatalf("got %s %q", failure.Code, failure.Message)
	}
}

func TestSpreadsheetMLFormulaTextCountsAgainstTheTextLimit(t *testing.T) {
	file := spreadsheetMLFile(`<Row>` + spreadsheetMLNumber("="+strings.Repeat("1+", 20)+"1", "1", "") + `</Row>`)
	workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), WithMaxTextBytes(20))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	var failure error
	for _, err := range workbook.Rows(withFormulas()) {
		if err != nil {
			failure = err
		}
	}
	var readErr *ReadError
	if !errors.As(failure, &readErr) || readErr.Code != CodeLimit {
		t.Fatalf("got %v", failure)
	}
}

func TestSpreadsheetMLWithoutOptionGivesPlainValues(t *testing.T) {
	file := spreadsheetMLFile(`<Row>` + spreadsheetMLNumber("=R[1]C", "3", "") + spreadsheetMLNumber("=1", "4", ` ss:ArrayRange="bad"`) + `</Row>`)
	rows, err := readFormulaRows(file, ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sameFormulaRows(t, rows, [][]Value{{Number(3), Number(4)}})
}

func TestSpreadsheetMLObjectsUseTheResultAsKey(t *testing.T) {
	file := spreadsheetMLFile(`<Row><Cell ss:Formula="=&quot;k&quot;"><Data ss:Type="String">key</Data></Cell></Row><Row>` + spreadsheetMLNumber("=R[-1]C", "7", "") + `</Row>`)
	workbook := openTestWorkbook(t, file)
	defer workbook.Close()
	count := 0
	for object, err := range workbook.Objects(withFormulas()) {
		if err != nil {
			t.Fatal(err)
		}
		value, found := object.Get("key")
		if !found || !reflect.DeepEqual(value, formulaCell("A1", Number(7))) {
			t.Fatalf("got %#v", object)
		}
		count++
	}
	if count != 1 {
		t.Fatalf("got %d objects", count)
	}
}

func TestSpreadsheetMLArrayRulesAndNeighbours(t *testing.T) {
	cases := map[string]string{
		"not the top left cell": `<Row ss:Index="2">` + spreadsheetMLNumber("=1", "1", ` ss:ArrayRange="R[-1]C:RC"`) + `</Row>`,
		"overlap":               `<Row>` + spreadsheetMLNumber("=1", "1", ` ss:ArrayRange="RC:R[2]C"`) + `</Row><Row>` + spreadsheetMLNumber("=1", "1", ` ss:ArrayRange="RC:R[2]C"`) + `</Row>`,
		"formula inside":        `<Row>` + spreadsheetMLNumber("=1", "1", ` ss:ArrayRange="RC:R[2]C"`) + `</Row><Row>` + spreadsheetMLNumber("=1+1", "2", "") + `</Row>`,
	}
	for name, rows := range cases {
		if failure := formulaFailure(t, spreadsheetMLFile(rows)); failure.Code != CodeBadValue {
			t.Errorf("%s: got %s", name, failure.Code)
		}
	}
	rows := mustReadFormulas(t, spreadsheetMLFile(`<Row>`+spreadsheetMLNumber("=1", "1", ` ss:ArrayRange="RC:R[1]C"`)+`</Row><Row>`+spreadsheetMLNumber("\x00", "2", "")+`</Row><Row>`+spreadsheetMLNumber("=1+1", "2", "")+`</Row>`))
	sameFormulaRows(t, rows, [][]Value{{arrayFormulaCell("1", Number(1), "A1:A2")}, {Number(2)}, {formulaCell("1+1", Number(2))}})
}

func TestConversionsIgnoreFormulas(t *testing.T) {
	file := formulaFile(t, `<row r="1"><c r="A1"><f>SUM(B1:B3)</f><v>6</v></c><c r="B1" t="str"><f>"a"&amp;"b"</f><v>ab</v></c></row>`)
	var csv bytes.Buffer
	if _, err := XlsxToCSV(bytes.NewReader(file), &csv, XlsxToCSVOptions{ReadOptions: ReadOptions{Formulas: true}}); err != nil {
		t.Fatal(err)
	}
	if csv.String() != "6,ab\n" && csv.String() != "6,ab\r\n" {
		t.Fatalf("got %q", csv.String())
	}
	var data bytes.Buffer
	if _, err := XlsxToJSON(bytes.NewReader(file), &data, XlsxToJSONOptions{ReadOptions: ReadOptions{Formulas: true}, Rows: RowsAsArrays}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(data.String(), "6") || strings.Contains(data.String(), "SUM") {
		t.Fatalf("got %q", data.String())
	}
}
