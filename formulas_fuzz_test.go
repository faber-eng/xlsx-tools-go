package xlsx

import (
	"bytes"
	"math/rand"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	formulaFuzzModes      = 5
	formulaFuzzInputLimit = 1 << 16
	formulaFuzzTextLimit  = 16 << 20
)

type formulaFuzzSeed struct {
	mode byte
	data string
}

var formulaFuzzSeeds = []formulaFuzzSeed{
	{0, `SUM(A1:B2)+'My Sheet'!R[1]C+"A1"&Table1[[#This Row],[A1]]`},
	{0, `IF(A1>0,$B$2:C$3,#N/A)+1.5E+3+日本語1+XFD1048576`},
	{1, `B1*$C$1+SUM(D1:E1)+Sheet2!A:A+1:1`},
	{2, `RC[1]+R[-1]C:R[1]C+'R1C1'!R2C3+LOG10(RC)+R`},
	{3, `<row r="1"><c r="B1"><f t="shared" ref="B1:C3" si="0">A1*$D$1+E$1</f><v>1</v></c><c r="C1"><f t="shared" si="0"/><v>2</v></c></row><row r="2"><c r="B2"><f t="shared" si="0"/><v>3</v></c></row>`},
	{3, `<row r="2"><c r="C2"><f t="array" ref="C2:C4">A2:A4*2</f><v>2</v></c></row><row r="3"><c r="C3"><v>4</v></c></row><row r="4"><c r="C4" t="str"><v>ab</v></c><c r="D4" t="str"><f>"a"&amp;"b"</f><v>ab</v></c></row>`},
	{3, `<row r="1"><c r="A1"><f t="dataTable" ref="A1:A2" dt2D="0"/><v>7</v></c><c r="B1" t="inlineStr"><is><t>ab<f/>cd</t></is></c><c r="C1"><f>A1<v/>+B1</f><v>1</v></c></row>`},
	{3, `<row r="1"><c r="A1"><f t="shared" si="0" ref="A1:A1048576">` + strings.Repeat("A1+", 600) + `1</f></c></row><row r="1048000"><c><f t="shared" si="0"/></c><c><f t="shared" si="0"/></c></row>`},
	{4, `<Row><Cell ss:Formula="=RC[1]+R[-1]C"><Data ss:Type="Number">3</Data></Cell><Cell ss:MergeAcross="2" ss:Formula="=SUM(R1C1:R2C2)"><Data ss:Type="Number">1</Data></Cell></Row>`},
	{4, `<Row ss:Index="2"><Cell ss:Formula="=R[-1]C" ss:ArrayRange="RC:R[1]C"><Data ss:Type="Number">1</Data></Cell></Row><Row><Cell><Data ss:Type="Number">2</Data></Cell></Row><Row><Cell ss:Formula="=1+1"><Data ss:Type="Number">2</Data></Cell></Row>`},
}

func escapeFormulaText(text string) string {
	var escaped strings.Builder
	for index := 0; index < len(text); index++ {
		switch text[index] {
		case '&':
			escaped.WriteString("&amp;")
		case '<':
			escaped.WriteString("&lt;")
		case '>':
			escaped.WriteString("&gt;")
		default:
			escaped.WriteByte(text[index])
		}
	}
	return escaped.String()
}

func formulaFuzzFile(t testing.TB, mode byte, data []byte) []byte {
	text := escapeFormulaText(string(data))
	switch mode % formulaFuzzModes {
	case 0:
		return formulaFile(t, `<row r="1"><c r="A1"><f>`+text+`</f><v>1</v></c></row>`)
	case 1:
		return formulaFile(t, `<row r="1"><c r="B1"><f t="shared" ref="B1:D4" si="0">`+text+`</f><v>1</v></c><c r="C1"><f t="shared" si="0"/></c></row><row r="4"><c r="D4"><f t="shared" si="0"/></c></row>`)
	case 2:
		return spreadsheetMLFile(`<Row ss:Index="3"><Cell ss:Index="2" ss:Formula="=` + strings.ReplaceAll(text, `"`, "&quot;") + `"><Data ss:Type="Number">1</Data></Cell></Row>`)
	case 3:
		return formulaFile(t, string(data))
	}
	return spreadsheetMLFile(string(data))
}

func flattenFormulaRow(values []Value) []Value {
	flat := make([]Value, len(values))
	for index, value := range values {
		if formula, ok := value.AsFormula(); ok {
			value = formula.Result
		}
		flat[index] = value
	}
	for len(flat) > 0 && flat[len(flat)-1].IsEmpty() {
		flat = flat[:len(flat)-1]
	}
	return flat
}

func collectFuzzRows(workbook *Workbook, options ReadOptions) ([][]Value, error) {
	var rows [][]Value
	for row, err := range workbook.Rows(options) {
		if err != nil {
			return rows, err
		}
		rows = append(rows, row.Values)
	}
	return rows, nil
}

func checkFormulaText(t testing.TB, text string) {
	compiled := compileFormula(text)
	references := compiled.references
	if len(references)%referenceStride != 0 {
		t.Fatalf("%q: %d reference numbers", text, len(references))
	}
	last := 0
	for at := 0; at < len(references); at += referenceStride {
		start, end := int(references[at+1]), int(references[at+2])
		if start < last || end <= start || end > len(text) {
			t.Fatalf("%q: bad reference span %d to %d after %d", text, start, end, last)
		}
		last = end
		if int(references[at+5])&flagRangeStart != 0 {
			if int(references[at+11])&flagRangeEnd == 0 || text[end] != ':' || int(references[at+7]) != end+1 {
				t.Fatalf("%q: bad range pair at %d", text, at)
			}
		}
	}
	if got := string(appendShifted(nil, compiled, 0, 0)); got != text {
		t.Fatalf("a shift by zero changed %q to %q", text, got)
	}
	for _, offsets := range [][2]int{{1, 1}, {-1, -1}, {2000000, -20000}, {-3, 7}} {
		appendShifted(nil, compiled, offsets[0], offsets[1])
	}
	for _, position := range [][2]int{{5, 2}, {1, 1}, {1048576, 16384}} {
		converted := r1c1ToA1(text, position[0], position[1])
		if len(converted) > 8*len(text)+16 {
			t.Fatalf("%q grew to %d bytes", text, len(converted))
		}
		if !strings.ContainsAny(text, "RrCc") && converted != text {
			t.Fatalf("%q without R or C changed to %q", text, converted)
		}
	}
	r1c1RangeToA1(text, 5, 2)
}

func exerciseFormula(t *testing.T, mode byte, data []byte) {
	t.Helper()
	checkFormulaText(t, string(data))
	watchdog := time.AfterFunc(fuzzHangLimit, abortOnHang)
	defer watchdog.Stop()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	started := time.Now()
	file := formulaFuzzFile(t, mode, data)
	open := func() *Workbook {
		workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), WithMaxTextBytes(formulaFuzzTextLimit), WithMaxCells(2000000))
		if err != nil {
			expectOnlyReadError(t, err, "open")
			return nil
		}
		return workbook
	}
	if workbook := open(); workbook != nil {
		withFormulas, formulaErr := collectFuzzRows(workbook, ReadOptions{Formulas: true, Location: time.UTC})
		if formulaErr != nil {
			expectOnlyReadError(t, formulaErr, "read with formulas")
		}
		plain, plainErr := collectFuzzRows(workbook, ReadOptions{Location: time.UTC})
		if plainErr != nil {
			expectOnlyReadError(t, plainErr, "read")
			if formulaErr == nil {
				t.Fatalf("the plain read failed with %v, but the read with formulas did not", plainErr)
			}
		}
		if formulaErr == nil && plainErr == nil {
			if len(plain) != len(withFormulas) {
				t.Fatalf("the plain read has %d rows, the read with formulas has %d", len(plain), len(withFormulas))
			}
			for index := range plain {
				if got, want := flattenFormulaRow(withFormulas[index]), flattenFormulaRow(plain[index]); !reflect.DeepEqual(got, want) {
					t.Fatalf("row %d: results %#v differ from the plain values %#v", index, got, want)
				}
			}
		}
		for _, objectErr := range workbook.Objects(ReadOptions{Formulas: true, Location: time.UTC}) {
			if objectErr != nil {
				expectOnlyReadError(t, objectErr, "objects")
				break
			}
		}
		if err := workbook.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
	}
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if elapsed := time.Since(started); elapsed > fuzzTimeLimit {
		t.Fatalf("took %v for %d bytes of input", elapsed, len(data))
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > fuzzAllocationLimit {
		t.Fatalf("allocated %d bytes", allocated)
	}
}

func FuzzFormula(f *testing.F) {
	for _, seed := range formulaFuzzSeeds {
		f.Add(seed.mode, []byte(seed.data))
	}
	f.Fuzz(func(t *testing.T, mode byte, data []byte) {
		if len(data) > formulaFuzzInputLimit {
			t.Skip()
		}
		exerciseFormula(t, mode, data)
	})
}

var formulaMutationInserts = []string{
	`<f t="shared" si="0" ref="A1:A9">`, `<f t="shared" si="0"/>`, `<f t="shared" si="99999999999">`, `<f t="array" ref="A1:B2">`, `<f t="array" ref="B2:A1">`,
	`<f t="dataTable">`, `</f>`, `<f>`, `<v>`, `</v>`, `<is><t>`, `</t></is>`, ` si="2147483647"`, ` ref="A1:XFD1048576"`, ` ref="`, `<c r="XFD1">`, `<c r="A1">`,
	`<row r="1048576">`, `<row r="2">`, `<row>`, `1:1+`, `A1+`, `R[1]C[1]+`, `"`, `'`, `[`, `#REF!`, `_x0041_`, "\x00", "\xff", "&#xD800;", "&", ` ss:ArrayRange="RC:R[2]C"`, ` ss:Formula="=RC"`,
	` ss:MergeAcross="99999"`, `<Cell ss:Index="16384">`, `<Row ss:Index="1048576">`,
}

func mutateFormula(random *rand.Rand, seed []byte) []byte {
	data := append([]byte(nil), seed...)
	for step := random.Intn(4) + 1; step > 0; step-- {
		switch random.Intn(5) {
		case 0:
			if len(data) > 0 {
				data[random.Intn(len(data))] ^= byte(1 << random.Intn(8))
			}
		case 1:
			insert := formulaMutationInserts[random.Intn(len(formulaMutationInserts))]
			position := random.Intn(len(data) + 1)
			data = append(data[:position], append([]byte(insert), data[position:]...)...)
		case 2:
			if len(data) > 2 {
				start := random.Intn(len(data))
				end := start + random.Intn(min(len(data)-start, 2000))
				position := random.Intn(len(data) + 1)
				copyOf := append([]byte(nil), data[start:end]...)
				data = append(data[:position], append(copyOf, data[position:]...)...)
			}
		case 3:
			data = data[:random.Intn(len(data)+1)]
		default:
			if len(data) > 0 {
				data[random.Intn(len(data))] = byte(random.Intn(256))
			}
		}
	}
	return data
}

func TestFormulaMutants(t *testing.T) {
	random := rand.New(rand.NewSource(20261216))
	count := 4000
	if testing.Short() {
		count = 300
	}
	for index := 0; index < count; index++ {
		seed := formulaFuzzSeeds[random.Intn(len(formulaFuzzSeeds))]
		exerciseFormula(t, seed.mode, mutateFormula(random, []byte(seed.data)))
	}
}

func TestFormulaSeedsRead(t *testing.T) {
	for index, seed := range formulaFuzzSeeds {
		file := formulaFuzzFile(t, seed.mode, []byte(seed.data))
		if _, err := readFormulaRows(file, withFormulas()); err != nil {
			t.Errorf("seed %d does not read: %v", index, err)
		}
	}
}
