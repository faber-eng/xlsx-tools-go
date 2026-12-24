package xlsx

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

const odsFixtureFolder = "testdata/read/ods"

func odsConformanceFiles(t *testing.T) map[string][]byte {
	t.Helper()
	plain := func(tables string) []byte { return buildTestODS(t, tables, odsFile{}) }
	one := func(rows string) []byte { return plain(odsTestTable("A", rows, "")) }
	date := func(text string) string { return odsTyped("date", "date-value", text, "shown "+text) }
	duration := func(text string) string { return odsTyped("time", "time-value", text, "shown "+text) }
	number := func(text string) string { return odsTyped("float", "value", text, text) }
	each := func(cell func(string) string, texts ...string) string {
		var rows strings.Builder
		for _, text := range texts {
			rows.WriteString(odsRow(cell(text)))
		}
		return rows.String()
	}
	header := odsRow(odsWord("name") + odsWord("value") + odsWord("name") + odsWord(""))
	repeats := header + odsRow(odsWord("a", odsColumns(3))+number("2"), odsRepeated(3)) + odsRow(odsCell(""), odsRepeated(2)) +
		odsRow(odsWord("m", ` table:number-columns-spanned="2"`)+"<table:covered-table-cell/>"+odsWord("z")) + odsRow("", odsRepeated(1000)) + odsRow(odsWord("end")+odsCell("", odsColumns(16000)))
	groups := `<table:table-column table:number-columns-repeated="4"/><table:table-header-rows>` + header + "</table:table-header-rows><table:table-row-group><table:table-row-group><table:table-rows>" +
		odsRow(odsWord("a")) + "</table:table-rows></table:table-row-group></table:table-row-group>"
	text := each(func(content string) string { return odsCell(content) },
		"<text:p>a</text:p><text:p/><text:p>b</text:p>", "<text:p>  a \n\t b  </text:p>", "<text:p> a   <text:span> b</text:span></text:p><text:p> c </text:p>", "<text:p>a  \n  b   </text:p><text:p>   </text:p>",
		`<text:p>a<text:s/>b<text:s text:c="3"/>c<text:tab/>d<text:line-break/>e</text:p>`, "<text:p>a <text:span>b</text:span> <text:a>c</text:a></text:p>",
		"<text:p>a<text:note><text:p>no</text:p></text:note>b</text:p>", "<office:annotation><text:p>note</text:p></office:annotation><text:p>a</text:p>",
		"<text:list><text:list-item><text:p>a</text:p></text:list-item></text:list><text:h>c</text:h>", "<text:p><text:ruby><text:ruby-base>a</text:ruby-base><text:ruby-text>no</text:ruby-text></text:ruby></text:p>",
		"<text:p>&lt;&amp;é日😀<![CDATA[<b>]]></text:p>")
	formula := ` table:formula="of:=1/0"`
	values := odsRow(number("1.5")+number("-0")+number("1e300")+number(".5")+number("  7  ")) +
		odsRow(odsTyped("currency", "value", "-2", "s")+odsTyped("percentage", "value", "0.5", "s")+odsTyped("boolean", "boolean-value", "true", "s")+odsTyped("boolean", "boolean-value", "false", "s")+odsTyped("boolean", "boolean-value", "1", "s")+odsTyped("string", "string-value", "real &#x41;&#10;x", "shown")) +
		odsRow(odsCell("<text:p>1</text:p>", ` office:value-type="float"`)+odsTyped("date", "date-value", "", "d")+odsTyped("other", "value", "5", "o")+odsTyped("string", "string-value", "hidden", "#DIV/0!", ` calcext:value-type="error"`)+odsTyped("float", "value", "0", "Err:502", formula)+odsCell("<text:p>#REF!</text:p>", ` office:value-type="float"`+formula))
	dates := each(date, "2026-12-25", "2026-12-25T10:30:00", "2026-12-25T10:30:00.5", "2026-12-25T10:30:00.1239", "2026-12-25T10:30:00Z", "2026-12-25T10:30:00+05:30",
		"1899-12-30", "1899-12-31T08:30:00", "1900-01-01", "1900-02-28", "1900-03-01", "1850-06-15T12:00:00", "0001-01-01", "1904-01-01", "2026-12-25T24:00:00", "9999-12-31T24:00:00", "2026-12-25T25:00:00", "2026-02-30", "not a date")
	durations := each(duration, "PT00H00M00S", "PT08H30M00S", "PT36H", "P1DT2H", "PT1.25S", "-PT1H", "P2D", "PT99999999H", "P1Y", "PT", "nothing")
	flat := `<?xml version="1.0" encoding="UTF-8"?><office:document xmlns:office="` + testODF + `:office:1.0"><office:body/></office:document>`
	var many strings.Builder
	for index := range 20 {
		many.WriteString(odsTestTable("S"+string(rune('A'+index)), odsRow(number("1")+odsWord("é"))+odsRow(date("2026-12-25")), ""))
	}
	other := `<t:table xmlns:t="` + testODF + `:table:1.0" t:name="P" xmlns="` + testODF + `:text:1.0"><t:table-row><t:table-cell><p>default<s c="2"/>space</p></t:table-cell></t:table-row></t:table>`
	limited := odsTestTable("A", odsRow(odsWord("abc", odsColumns(2)), odsRepeated(10)), "")
	manifest := `<m:manifest xmlns:m="urn:m"><m:file-entry m:full-path="content.xml"><m:encryption-data/></m:file-entry></m:manifest>`
	return map[string][]byte{
		"values.ods":    one(values),
		"dates.ods":     one(dates),
		"durations.ods": one(durations),
		"text.ods":      one(text),
		"repeats.ods":   one(repeats),
		"groups.ods":    one(groups),
		"sheets.ods": buildTestODS(t, "", odsFile{content: odsTestContent(odsTestTable("Secret", odsRow(odsWord("s")), ` table:style-name="h"`)+odsTestTable("Empty", "", "")+
			odsTestTable("'file:///C:/x.ods'#S", odsRow(odsWord("cached")), "")+other, odsHiddenStyle)}),
		"many-sheets.ods":                       plain(many.String()),
		"error-bad-number.ods":                  one(odsRow(odsWord("a")) + odsRow(odsWord("a")+number("1x"))),
		"error-bad-boolean.ods":                 one(odsRow(odsTyped("boolean", "boolean-value", "yes", "s"))),
		"error-infinity.ods":                    one(odsRow(number("INF"))),
		"error-not-a-number.ods":                one(odsRow(number("NaN"))),
		"error-row-past-limit.ods":              one(odsRow(odsWord("a")) + odsRow("", odsRepeated(1048576)) + odsRow(odsWord("z"))),
		"error-too-many-cells.ods":              one(odsRow(odsWord("a")) + odsRow(odsWord("z", odsColumns(16385)))),
		"error-long-text.ods":                   one(odsRow(odsCell(`<text:p>a<text:s text:c="2000000000"/></text:p>`))),
		"error-long-row.ods":                    one(odsRow(odsWord(strings.Repeat("x", 2100), odsColumns(16000)))),
		"error-entity.ods":                      one(odsRow(odsWord("&no;"))),
		"error-truncated.ods":                   buildTestODS(t, "", odsFile{content: `<office:document-content ` + testODSDeclarations + `><office:body><office:spreadsheet><table:table table:name="A">`}),
		"error-root.ods":                        buildTestODS(t, "", odsFile{content: "<a/>"}),
		"error-encrypted.ods":                   buildTestODS(t, "", odsFile{content: "\x01\x02\x03", stored: true, manifest: manifest}),
		"error-text-document.ods":               buildTestODS(t, "", odsFile{mimetype: "application/vnd.oasis.opendocument.text"}),
		"error-openoffice1.ods":                 buildTestODS(t, "", odsFile{mimetype: "application/vnd.sun.xml.calc"}),
		"error-no-content.ods":                  buildTestODS(t, "", odsFile{noContent: true}),
		"error-crc.ods":                         patchCentralEntry(t, one(odsRow(odsWord("a"))), "content.xml", 16, 4, 12345),
		"error-flat.ods":                        []byte(flat),
		"error-other-xml.ods":                   []byte("<document/>"),
		"error-plain.ods":                       []byte("plain"),
		"limit-maxCells-7.ods":                  plain(limited),
		"limit-maxCells-0.ods":                  plain(limited),
		"limit-maxTextChars-20.ods":             plain(limited),
		"limit-maxUncompressedBytes-400.ods":    plain(limited),
		"limit-maxUncompressedBytes-100000.ods": plain(limited),
	}
}

func TestWriteODSConformanceFiles(t *testing.T) {
	if os.Getenv("XLSX_TOOLS_WRITE_ODS_FIXTURES") == "" {
		t.Skip("set XLSX_TOOLS_WRITE_ODS_FIXTURES=1, then run conformance/ods.mjs")
	}
	folder := filepath.Join(odsFixtureFolder, "files")
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range odsConformanceFiles(t) {
		if err := os.WriteFile(filepath.Join(folder, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func odsConformanceError(err error) map[string]any {
	var failure *ReadError
	if !errors.As(err, &failure) {
		return map[string]any{"code": "OTHER", "message": err.Error()}
	}
	return map[string]any{"code": string(failure.Code), "message": failure.Message}
}

func odsConformanceRead(path string, sheet int, mode string, options ReadOptions, open []OpenOption) map[string]any {
	read := map[string]any{"sheet": sheet, "mode": mode}
	rows := []any{}
	options.Sheet = SheetByIndex(sheet)
	workbook, err := OpenWorkbook(path, open...)
	if err != nil {
		read["error"] = odsConformanceError(err)
		return read
	}
	defer workbook.Close()
	if mode == "objects" {
		for object, err := range workbook.Objects(options) {
			if err != nil {
				read["error"] = odsConformanceError(err)
				break
			}
			keys := append([]string(nil), object.Keys...)
			sort.Strings(keys)
			pairs := []any{}
			for _, key := range keys {
				value, _ := object.Get(key)
				pairs = append(pairs, []any{key, encodeConformanceValue(value)})
			}
			rows = append(rows, pairs)
		}
	} else {
		for row, err := range workbook.Rows(options) {
			if err != nil {
				read["error"] = odsConformanceError(err)
				break
			}
			rows = append(rows, map[string]any{"number": row.Number, "values": encodeConformanceValues(row.Values)})
		}
	}
	read["rows"] = rows
	return read
}

func odsConformanceResult(path string, open []OpenOption) map[string]any {
	workbook, err := OpenWorkbook(path, open...)
	if err != nil {
		return map[string]any{"openError": odsConformanceError(err)}
	}
	sheets, reads := []any{}, []any{}
	found := workbook.Sheets()
	workbook.Close()
	base := ReadOptions{Location: time.FixedZone("UTC+7", 7*3600)}
	serial, utcZone, blank, formulas := base, base, base, base
	serial.SerialDates = true
	utcZone.Location = time.UTC
	blank.BlankRows = true
	formulas.Formulas = true
	for _, sheet := range found {
		sheets = append(sheets, map[string]any{"name": sheet.Name, "index": sheet.Index, "state": string(sheet.State), "type": string(sheet.Type)})
		for _, variant := range []struct {
			mode    string
			options ReadOptions
		}{{"default", base}, {"serial", serial}, {"utc", utcZone}, {"blank", blank}, {"formulas", formulas}, {"objects", base}} {
			reads = append(reads, odsConformanceRead(path, sheet.Index, variant.mode, variant.options, open))
		}
	}
	return map[string]any{"sheets": sheets, "reads": reads}
}

func TestODSReaderConformance(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(odsFixtureFolder, "files", "*.ods"))
	written, writtenErr := filepath.Glob(filepath.Join(odsFixtureFolder, "*.ods"))
	files = append(files, written...)
	if err != nil || writtenErr != nil || len(written) != 2 || len(files) < len(odsConformanceFiles(t))+len(written) {
		t.Fatalf("%d conformance files: %v", len(files), err)
	}
	for _, file := range files {
		name := filepath.Base(file)
		t.Run(strings.TrimSuffix(name, ".ods"), func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(odsFixtureFolder, "expected", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var expected map[string]any
			if err := json.Unmarshal(raw, &expected); err != nil {
				t.Fatal(err)
			}
			var open []OpenOption
			if options, found := expected["options"].(map[string]any); found {
				for key, value := range options {
					limit := int64(value.(float64))
					open = append(open, map[string]OpenOption{"maxCells": WithMaxCells(limit), "maxTextChars": WithMaxTextChars(limit), "maxUncompressedBytes": WithMaxUncompressedBytes(limit)}[key])
				}
				delete(expected, "options")
			}
			actual, _ := normalizeJSON(t, odsConformanceResult(file, open)).(map[string]any)
			compareODSConformance(t, expected, actual, strings.HasPrefix(name, "error-"))
		})
	}
}

var goLimitNames = strings.NewReplacer("MaxCells", "maxCells", "MaxTextChars", "maxTextChars", "MaxUncompressedBytes", "maxUncompressedBytes")

func dropRowsBeforeAParseError(expected, actual any) {
	npm, _ := expected.(map[string]any)
	port, _ := actual.(map[string]any)
	if npm["error"] == nil {
		return
	}
	first, _ := npm["rows"].([]any)
	all, _ := port["rows"].([]any)
	if len(first) <= len(all) && reflect.DeepEqual(first, all[:len(first)]) {
		port["rows"] = first
	}
}

func compareODSConformance(t *testing.T, expected, actual map[string]any, parseErrors bool) {
	t.Helper()
	encode := func(value any) string {
		data, _ := json.Marshal(value)
		return goLimitNames.Replace(string(data))
	}
	for _, key := range []string{"openError", "sheets"} {
		if encode(expected[key]) != encode(actual[key]) {
			t.Errorf("%s\nnpm: %.900s\nGo:  %.900s", key, encode(expected[key]), encode(actual[key]))
		}
	}
	expectedReads, _ := expected["reads"].([]any)
	actualReads, _ := actual["reads"].([]any)
	if len(expectedReads) != len(actualReads) {
		t.Fatalf("npm has %d reads, Go has %d", len(expectedReads), len(actualReads))
	}
	for index := range expectedReads {
		if parseErrors {
			dropRowsBeforeAParseError(expectedReads[index], actualReads[index])
		}
		if encode(expectedReads[index]) != encode(actualReads[index]) {
			t.Errorf("read %d differs\nnpm: %.900s\nGo:  %.900s", index, encode(expectedReads[index]), encode(actualReads[index]))
		}
	}
}
