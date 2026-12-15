package xlsx

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
)

func writeFormulaRows(t *testing.T, rows [][]Value) ([]byte, error) {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	batch := make([]Row, len(rows))
	for index, values := range rows {
		cells := make([]Cell, len(values))
		for position, value := range values {
			cells[position] = Cell{Value: value}
		}
		batch[index] = Row{Cells: cells}
	}
	if err := writer.WriteRows(batch); err != nil {
		writer.Abort(err)
		return nil, err
	}
	if _, err := writer.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func mustWriteFormulaRows(t *testing.T, rows [][]Value) []byte {
	t.Helper()
	file, err := writeFormulaRows(t, rows)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func writtenSheet(t *testing.T, file []byte) string {
	t.Helper()
	return string(unzipParts(t, file)["xl/worksheets/sheet1.xml"])
}

func trimRows(rows [][]Value) [][]Value {
	trimmed := make([][]Value, len(rows))
	for index, row := range rows {
		length := len(row)
		for length > 0 && row[length-1].IsEmpty() {
			length--
		}
		trimmed[index] = row[:length]
	}
	return trimmed
}

func TestReadWriteReadKeepsPlainStringBooleanAndErrorFormulas(t *testing.T) {
	original := formulaFile(t, `<row r="1"><c r="A1"><f>SUM(B1:B3)</f><v>6</v></c><c r="B1" t="str"><f>&quot;a&quot;&amp;&quot;b&quot;</f><v>ab</v></c><c r="C1" t="b"><f>TRUE()</f><v>1</v></c><c r="D1" t="e"><f>1/0</f><v>#DIV/0!</v></c><c r="E1" t="str"><f>&quot;42&quot;</f><v>42</v></c><c r="F1"><f>A2+1</f></c></row>`)
	first := mustReadFormulas(t, original)
	written := mustWriteFormulaRows(t, first)
	sameFormulaRows(t, mustReadFormulas(t, written), first)
	sheet := writtenSheet(t, written)
	for _, pattern := range []string{
		`<c r="D1" s="\d+" t="e"><f>1/0</f><v>#DIV/0!</v></c>`,
		`<c r="B1" s="\d+" t="str"><f>&quot;a&quot;&amp;&quot;b&quot;</f><v>ab</v></c>`,
		`<c r="C1" s="\d+" t="b"><f>TRUE\(\)</f><v>1</v></c>`,
		`<c r="E1" s="\d+" t="str"><f>&quot;42&quot;</f><v>42</v></c>`,
		`<c r="F1" s="\d+"><f>A2\+1</f></c>`,
	} {
		if !regexp.MustCompile(pattern).MatchString(sheet) {
			t.Errorf("no match for %s in %s", pattern, sheet)
		}
	}
}

func TestSharedFormulaIsWrittenAsPlainFormulaInEachCell(t *testing.T) {
	original := formulaFile(t,
		`<row r="1"><c r="B1"><f t="shared" ref="B1:B3" si="0">A1*2</f><v>2</v></c></row>`+
			`<row r="2"><c r="B2"><f t="shared" si="0"/><v>4</v></c></row>`+
			`<row r="3"><c r="B3"><f t="shared" si="0"/><v>6</v></c></row>`)
	first := mustReadFormulas(t, original)
	written := mustWriteFormulaRows(t, first)
	sameFormulaRows(t, mustReadFormulas(t, written), first)
	sheet := writtenSheet(t, written)
	if strings.Contains(sheet, `t="shared"`) || !strings.Contains(sheet, "<f>A2*2</f>") || !strings.Contains(sheet, "<f>A3*2</f>") {
		t.Fatal(sheet)
	}
}

func TestArrayFormulaIsWrittenOnTheAnchorWithItsRange(t *testing.T) {
	original := formulaFile(t,
		`<row r="1"><c r="C1"><f t="array" ref="C1:C3">A1:A3*2</f><v>2</v></c></row><row r="2"><c r="C2"><v>4</v></c></row><row r="3"><c r="C3"><v>6</v></c></row>`)
	first := mustReadFormulas(t, original)
	written := mustWriteFormulaRows(t, first)
	sameFormulaRows(t, mustReadFormulas(t, written), first)
	if !regexp.MustCompile(`<c r="C1" s="\d+"><f t="array" ref="C1:C3">A1:A3\*2</f><v>2</v></c>`).MatchString(writtenSheet(t, written)) {
		t.Fatal(writtenSheet(t, written))
	}
}

func TestArrayRangeInLowerCaseIsWrittenInUpperCase(t *testing.T) {
	written := mustWriteFormulaRows(t, [][]Value{{arrayFormulaCell("B1:B2", Number(1), "a1:a2")}, {Number(2)}})
	if !strings.Contains(writtenSheet(t, written), `<f t="array" ref="A1:A2">B1:B2</f>`) {
		t.Fatal(writtenSheet(t, written))
	}
}

func TestBadArrayRangeIsRefused(t *testing.T) {
	for _, bad := range []string{"A1:", "$A$1", "A0", "B1:B2", "A2:A1", "A1:XFE1", "A1:A1048577", "A1:XFD1048576", "x", "", "A1:B2:C3", " A1"} {
		if bad == "" {
			continue
		}
		_, err := writeFormulaRows(t, [][]Value{{arrayFormulaCell("SUM(B1)", Number(1), bad)}})
		if err == nil || !strings.Contains(err.Error(), "array range") {
			t.Errorf("%q: got %v", bad, err)
		}
	}
}

func TestEmptyArrayRangeWritesAPlainFormula(t *testing.T) {
	written := mustWriteFormulaRows(t, [][]Value{{arrayFormulaCell("SUM(B1)", Number(1), "")}})
	if !strings.Contains(writtenSheet(t, written), "<f>SUM(B1)</f>") {
		t.Fatal(writtenSheet(t, written))
	}
}

func TestFormulaValueAndFormulaOnOneCellAreRefused(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = writer.WriteRows([]Row{{Cells: []Cell{{Value: Formula("A1").Value(), Formula: "B1"}}}})
	writer.Abort(err)
	if err == nil || !strings.Contains(err.Error(), "formula value and a formula") {
		t.Fatalf("got %v", err)
	}
}

func TestWriteObjectsWritesTheArrayRangeOfAFormulaValue(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	object := map[string]any{"a": Formula("SUM(B2:B3)").WithResult(Number(3)).WithArray("A2"), "b": Formula("A2+1").WithResult(Number(4))}
	if err := writer.WriteObjects([]map[string]any{object}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	sheet := writtenSheet(t, output.Bytes())
	if !strings.Contains(sheet, `<f t="array" ref="A2">SUM(B2:B3)</f><v>3</v>`) || !strings.Contains(sheet, "<f>A2+1</f><v>4</v>") {
		t.Fatal(sheet)
	}
}

func TestArrayFormulaOutsideTheTopLeftCellIsRefused(t *testing.T) {
	_, err := writeFormulaRows(t, [][]Value{{Empty(), arrayFormulaCell("SUM(A1)", Number(1), "A1:B2")}})
	if err == nil || !strings.Contains(err.Error(), "must start at the cell of the formula") {
		t.Fatalf("got %v", err)
	}
	_, err = writeFormulaRows(t, [][]Value{{Number(1)}, {Empty(), arrayFormulaCell("SUM(A1)", Number(1), "B1:B3")}})
	if err == nil || !strings.Contains(err.Error(), "must start at the cell of the formula") {
		t.Fatalf("got %v", err)
	}
}

func TestOverlappingArrayRangesAreRefused(t *testing.T) {
	cases := [][][]Value{
		{{Empty(), Empty(), arrayFormulaCell("A1:A3*2", Number(2), "C1:C3")}, {Empty(), Empty(), arrayFormulaCell("A2:A4*2", Number(4), "C2:C4")}},
		{{arrayFormulaCell("1", Number(1), "A1:B1"), arrayFormulaCell("1", Number(1), "B1")}},
		{{arrayFormulaCell("1", Number(1), "A1:B2")}, {Empty(), arrayFormulaCell("1", Number(1), "B2:C2")}},
	}
	for index, rows := range cases {
		_, err := writeFormulaRows(t, rows)
		if err == nil || !strings.Contains(err.Error(), "overlaps the range of another array formula") {
			t.Errorf("case %d: got %v", index, err)
		}
	}
}

func TestFormulaInsideAnOpenArrayRangeIsRefusedAndValueIsNot(t *testing.T) {
	array := arrayFormulaCell("A1:A3*2", Number(2), "C1:C3")
	_, err := writeFormulaRows(t, [][]Value{{Empty(), Empty(), array}, {Empty(), Empty(), Formula("1+1").WithResult(Number(2)).Value()}})
	if err == nil || !strings.Contains(err.Error(), "is inside the range of an array formula") {
		t.Fatalf("got %v", err)
	}
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = writer.WriteRows([]Row{{Cells: []Cell{{}, {}, {Value: array}}}, {Cells: []Cell{{}, {}, {Value: Number(1), Formula: "1+1"}}}})
	writer.Abort(err)
	if err == nil || !strings.Contains(err.Error(), "is inside the range of an array formula") {
		t.Fatalf("a plain Cell.Formula inside a range must fail: %v", err)
	}
	rows := [][]Value{{Empty(), Empty(), array}, {Empty(), Empty(), Number(4)}, {Empty(), Empty(), Number(6)}}
	written := mustWriteFormulaRows(t, rows)
	sameFormulaRows(t, mustReadFormulas(t, written), trimRows(rows))
}

func TestFormulasNextToAnArrayRangeAndBelowItAreAccepted(t *testing.T) {
	rows := [][]Value{
		{arrayFormulaCell("A1:A3*2", Number(2), "A1:A3"), formulaCell("1+1", Number(2)), arrayFormulaCell("B1", Number(1), "C1:D1")},
		{Number(4), formulaCell("1+2", Number(3))},
		{Number(6)},
		{formulaCell("1+3", Number(4)), arrayFormulaCell("A1:A3*2", Number(2), "B4:B5")},
	}
	sameFormulaRows(t, mustReadFormulas(t, mustWriteFormulaRows(t, rows)), rows)
}

func TestErrorResultOfAFormulaValueIsWrittenAsAnErrorCell(t *testing.T) {
	written := mustWriteFormulaRows(t, [][]Value{{formulaCell("NA()", Text("#N/A")), formulaCell(`"#N/A"&""`, Text("not an error"))}})
	sheet := writtenSheet(t, written)
	if !strings.Contains(sheet, `t="e"><f>NA()</f><v>#N/A</v>`) || !strings.Contains(sheet, `t="str"><f>&quot;#N/A&quot;&amp;&quot;&quot;</f><v>not an error</v>`) {
		t.Fatal(sheet)
	}
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("#N/A"), Formula: "NA()"}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(writtenSheet(t, output.Bytes()), `t="str"><f>NA()</f><v>#N/A</v>`) {
		t.Fatal("a plain Cell.Formula keeps the str type")
	}
}

func TestFormulaResultTextIsNotTypedAsANumber(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{DetectNumbers: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: formulaCell(`"42"`, Text("42"))}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(writtenSheet(t, output.Bytes()), `t="str"><f>&quot;42&quot;</f><v>42</v>`) {
		t.Fatal(writtenSheet(t, output.Bytes()))
	}
}

func TestFormulaValueFlattensANestedResult(t *testing.T) {
	inner := formulaCell("1+1", Number(2))
	outer := Formula("A1").WithResult(inner).Value()
	formula, _ := outer.AsFormula()
	if formula.Result.Kind() != ValueNumber {
		t.Fatalf("kind %d", formula.Result.Kind())
	}
	if _, ok := Number(1).AsFormula(); ok {
		t.Fatal("a number is not a formula")
	}
}
