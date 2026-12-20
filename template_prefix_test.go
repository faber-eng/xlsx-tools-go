package xlsx

import (
	"bytes"
	"math"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

const (
	prefixXML       = `<?xml version="1.0"?>`
	prefixSheet     = "xl/worksheets/sheet1.xml"
	badPrefixText   = " has an element with a prefix that is not bound to the main namespace"
	prefixTail      = `<mergeCells count="1"><mergeCell ref="C5:D5"/></mergeCells><conditionalFormatting sqref="B5:B6"><cfRule type="expression" dxfId="0" priority="1"><formula>$B5&gt;$B$6</formula></cfRule></conditionalFormatting><hyperlinks><hyperlink ref="A2" location="Data!A6"/></hyperlinks>`
	prefixHyperOnly = `<hyperlinks><hyperlink ref="A2" location="Data!A6"/></hyperlinks>`
	prefixWorkbook  = `<workbook xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets><calcPr calcId="191029"/></workbook>`
)

var (
	prefixRows = `<row r="1"><c r="A1"><f>SUM(B5:B5)</f></c></row>` +
		`<row r="2">` + tplInline("A2", "Report") + `</row>` +
		`<row r="5">` + tplInline("A5", "{{when}}", 1) + tplInline("B5", "{{amount}}") + `<c r="E5"><f>B5*2</f></c></row>` +
		`<row r="6">` + tplInline("A6", "Total") + `<c r="B6"><f>SUM(B5:B5)</f></c></row>`
	elementStart = regexp.MustCompile(`<(/?)([A-Za-z_])`)
)

type prefixVariant struct {
	sheet    string
	workbook string
	styles   string
}

func plainVariant(tail string) prefixVariant {
	return prefixVariant{
		sheet:    prefixXML + `<worksheet xmlns="` + tplMainNS + `"><sheetData>` + prefixRows + `</sheetData>` + tail + `</worksheet>`,
		workbook: prefixXML + prefixWorkbook,
		styles:   tplStyles,
	}
}

func prefixedPart(text string) string {
	body := strings.TrimPrefix(text, prefixXML)
	body = elementStart.ReplaceAllString(body, "<${1}x:${2}")
	return prefixXML + strings.Replace(body, `xmlns="`+tplMainNS+`"`, `xmlns:x="`+tplMainNS+`"`, 1)
}

func prefixedVariant(tail string) prefixVariant {
	plain := plainVariant(tail)
	return prefixVariant{sheet: prefixedPart(plain.sheet), workbook: prefixedPart(plain.workbook), styles: prefixedPart(plain.styles)}
}

func prefixPackage(t testing.TB, variant prefixVariant) []byte {
	t.Helper()
	return tplPackage{
		overrides: map[string]string{prefixSheet: tplWorksheet, "xl/styles.xml": tplCT + ".spreadsheetml.styles+xml"},
		parts: map[string]string{
			"xl/workbook.xml":            variant.workbook,
			"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/styles" Target="styles.xml"/>`),
			prefixSheet:                  variant.sheet,
			"xl/styles.xml":              variant.styles,
		},
	}.build(t)
}

type prefixFilled struct {
	files map[string]string
	rows  map[int][]Value
}

func fillPrefixed(t testing.TB, source []byte, withMerges bool) prefixFilled {
	t.Helper()
	template := tplMustOpen(t, source, TemplateOptions{})
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if withMerges {
		err = writer.WriteRows([]Row{
			{Cells: []Cell{{Value: Text("spanned"), Colspan: 2}}},
			{Cells: []Cell{{Value: Text("b"), Link: "https://example.com"}, {Value: Date(time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC))}}},
		})
	} else {
		err = writer.WriteObjects([]map[string]any{
			{"when": time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), "amount": 10},
			{"when": time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC), "amount": 20},
			{"when": time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC), "amount": 30},
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	assertPackageStrict(t, output.Bytes())
	return prefixFilled{files: tplFileTexts(t, output.Bytes()), rows: tplRowsOf(t, output.Bytes(), 0)}
}

var unprefixedElement = regexp.MustCompile(`<(c|row|v|f|is|t|mergeCells|mergeCell|definedNames|definedName|numFmts|numFmt|xf|calcPr|sheetData|worksheet)[ >/]`)

func assertNoUnprefixedElements(t testing.TB, files map[string]string) {
	t.Helper()
	for _, part := range []string{prefixSheet, "xl/workbook.xml", "xl/styles.xml"} {
		if match := unprefixedElement.FindString(files[part]); match != "" {
			t.Errorf("%s has the unprefixed element %s", part, match)
		}
	}
}

func mustMatch(t testing.TB, text, pattern string) {
	t.Helper()
	if !regexp.MustCompile(pattern).MatchString(text) {
		t.Errorf("no match for %s in %.600s", pattern, text)
	}
}

func mustNotMatch(t testing.TB, text, pattern string) {
	t.Helper()
	if regexp.MustCompile(pattern).MatchString(text) {
		t.Errorf("unexpected match for %s", pattern)
	}
}

func TestPrefixedTemplateFillsAndReadsBackAsThePlainTemplate(t *testing.T) {
	for _, withMerges := range []bool{false, true} {
		label := "objects"
		if withMerges {
			label = "rows with a colspan (added merges)"
		}
		t.Run(label, func(t *testing.T) {
			plain := fillPrefixed(t, prefixPackage(t, plainVariant(prefixTail)), withMerges)
			prefixed := fillPrefixed(t, prefixPackage(t, prefixedVariant(prefixTail)), withMerges)
			if !reflect.DeepEqual(prefixed.rows, plain.rows) {
				t.Fatalf("rows differ:\nprefixed %v\nplain %v", prefixed.rows, plain.rows)
			}
			if len(prefixed.rows) < 5 {
				t.Fatalf("%d rows", len(prefixed.rows))
			}
			if withMerges {
				mustMatch(t, prefixed.files["xl/styles.xml"], `<x:numFmt `)
			} else {
				mustMatch(t, prefixed.files["xl/styles.xml"], `<x:xf `)
			}
			assertNoUnprefixedElements(t, prefixed.files)
			sheet := prefixed.files[prefixSheet]
			mustMatch(t, sheet, `<x:mergeCell ref="C6:D6"/>`)
			mustMatch(t, sheet, `<x:f>`)
			mustMatch(t, sheet, `<x:hyperlink ref="A2" location="Data!A\d+"/>`)
			mustMatch(t, sheet, `<x:conditionalFormatting sqref="B5:B\d+">`)
			if withMerges {
				mustMatch(t, sheet, `<x:mergeCell ref="A5:B5"/>`)
				mustMatch(t, sheet, `<x:f>HYPERLINK\(`)
			}
			mustMatch(t, prefixed.files["xl/workbook.xml"], `<x:definedName name="_fill_1" hidden="1">`)
		})
	}
}

func TestPrefixedRowsAreThePlainRowsWithThePrefix(t *testing.T) {
	for _, withMerges := range []bool{false, true} {
		plain := fillPrefixed(t, prefixPackage(t, plainVariant(prefixTail)), withMerges)
		prefixed := fillPrefixed(t, prefixPackage(t, prefixedVariant(prefixTail)), withMerges)
		between := func(sheet, name string) string {
			start := strings.Index(sheet, "<"+name+">") + len(name) + 2
			return sheet[start:strings.Index(sheet, "</"+name+">")]
		}
		want := elementStart.ReplaceAllString(between(plain.files[prefixSheet], "sheetData"), "<${1}x:${2}")
		got := between(prefixed.files[prefixSheet], "x:sheetData")
		if got != want {
			t.Fatalf("rows differ (merges %v):\n%s\n%s", withMerges, got, want)
		}
	}
}

func TestTemplateWithoutMergeCellsGetsAPrefixedMergeCells(t *testing.T) {
	prefixed := fillPrefixed(t, prefixPackage(t, prefixedVariant(prefixHyperOnly)), true)
	plain := fillPrefixed(t, prefixPackage(t, plainVariant(prefixHyperOnly)), true)
	if !reflect.DeepEqual(prefixed.rows, plain.rows) {
		t.Fatalf("rows differ:\nprefixed %v\nplain %v", prefixed.rows, plain.rows)
	}
	assertNoUnprefixedElements(t, prefixed.files)
	mustMatch(t, prefixed.files[prefixSheet], `<x:mergeCells count="1"><x:mergeCell ref="A5:B5"/></x:mergeCells>`)
}

func TestSheetWithDefaultAndPrefixForTheMainNamespaceGetsUnprefixedElements(t *testing.T) {
	variant := prefixedVariant(prefixTail)
	variant.sheet = strings.Replace(variant.sheet, `<x:worksheet xmlns:x="`+tplMainNS+`">`, `<x:worksheet xmlns:x="`+tplMainNS+`" xmlns="`+tplMainNS+`">`, 1)
	result := fillPrefixed(t, prefixPackage(t, variant), false)
	plain := fillPrefixed(t, prefixPackage(t, plainVariant(prefixTail)), false)
	if !reflect.DeepEqual(result.rows, plain.rows) {
		t.Fatalf("rows differ:\n%v\n%v", result.rows, plain.rows)
	}
	sheet := result.files[prefixSheet]
	mustMatch(t, sheet, `<c r="A6"`)
	mustMatch(t, sheet, `<mergeCell ref="C6:D6"/>`)
	mustNotMatch(t, sheet, `<x:c r="A6"`)
}

func TestPrefixThatSheetDataBindsAgainGivesItsElementsThatPrefix(t *testing.T) {
	variant := prefixedVariant(prefixTail)
	start := strings.Index(variant.sheet, "<x:sheetData>")
	end := strings.Index(variant.sheet, "</x:sheetData>") + len("</x:sheetData>")
	inner := strings.ReplaceAll(variant.sheet[start:end], "<x:", "<y:")
	inner = strings.ReplaceAll(inner, "</x:", "</y:")
	inner = strings.Replace(inner, "<y:sheetData>", `<y:sheetData xmlns:y="`+tplMainNS+`">`, 1)
	variant.sheet = variant.sheet[:start] + inner + variant.sheet[end:]
	result := fillPrefixed(t, prefixPackage(t, variant), false)
	plain := fillPrefixed(t, prefixPackage(t, plainVariant(prefixTail)), false)
	if !reflect.DeepEqual(result.rows, plain.rows) {
		t.Fatalf("rows differ:\n%v\n%v", result.rows, plain.rows)
	}
	sheet := result.files[prefixSheet]
	mustMatch(t, sheet, `<y:c r="A7"`)
	mustNotMatch(t, sheet, `<x:c `)
	mustMatch(t, sheet, `<x:mergeCell ref="C7:D7"/>`)
}

func TestMainNamespaceBoundToTwoPrefixesUsesThePrefixOfTheElement(t *testing.T) {
	variant := prefixedVariant(prefixTail)
	variant.sheet = strings.Replace(variant.sheet, `<x:worksheet xmlns:x="`+tplMainNS+`">`, `<x:worksheet xmlns:x="`+tplMainNS+`" xmlns:w="`+tplMainNS+`">`, 1)
	start := strings.Index(variant.sheet, "<x:sheetData>")
	end := strings.Index(variant.sheet, "</x:sheetData>") + len("</x:sheetData>")
	inner := strings.ReplaceAll(variant.sheet[start:end], "<x:", "<w:")
	inner = strings.ReplaceAll(inner, "</x:", "</w:")
	variant.sheet = variant.sheet[:start] + inner + variant.sheet[end:]
	result := fillPrefixed(t, prefixPackage(t, variant), false)
	plain := fillPrefixed(t, prefixPackage(t, plainVariant(prefixTail)), false)
	if !reflect.DeepEqual(result.rows, plain.rows) {
		t.Fatalf("rows differ:\n%v\n%v", result.rows, plain.rows)
	}
	sheet := result.files[prefixSheet]
	mustMatch(t, sheet, `<w:c r="A7"`)
	mustMatch(t, sheet, `<x:mergeCell ref="C7:D7"/>`)
}

func TestPrefixRebuiltForAnotherNamespaceOnTheAreaRowIsBadXMLAtOpen(t *testing.T) {
	variant := prefixedVariant(prefixTail)
	variant.sheet = strings.Replace(variant.sheet, `<x:worksheet xmlns:x="`+tplMainNS+`">`, `<x:worksheet xmlns:x="`+tplMainNS+`" xmlns:z="urn:other">`, 1)
	variant.sheet = strings.Replace(variant.sheet, `<x:row r="5">`, `<x:row r="5" xmlns:x="urn:other">`, 1)
	_, err := tplOpen(t, prefixPackage(t, variant), TemplateOptions{})
	expectBadXML(t, err, prefixSheet+badPrefixText)
}

func TestWorksheetPrefixThatIsNotTheMainNamespaceIsBadXMLAtOpen(t *testing.T) {
	variant := prefixedVariant(prefixTail)
	variant.sheet = strings.Replace(variant.sheet, `xmlns:x="`+tplMainNS+`"`, `xmlns:x="urn:other"`, 1)
	_, err := tplOpen(t, prefixPackage(t, variant), TemplateOptions{})
	expectBadXML(t, err, prefixSheet+badPrefixText)
}

func TestWorkbookOrStylesPrefixThatIsNotTheMainNamespaceIsBadXMLAtOpen(t *testing.T) {
	for _, part := range []string{"workbook", "styles"} {
		variant := prefixedVariant(prefixTail)
		name := "xl/workbook.xml"
		if part == "workbook" {
			variant.workbook = strings.Replace(variant.workbook, `xmlns:x="`+tplMainNS+`"`, `xmlns:x="urn:other"`, 1)
		} else {
			name = "xl/styles.xml"
			variant.styles = strings.Replace(variant.styles, `xmlns:x="`+tplMainNS+`"`, `xmlns:x="urn:other"`, 1)
		}
		_, err := tplOpen(t, prefixPackage(t, variant), TemplateOptions{})
		expectBadXML(t, err, name+badPrefixText)
	}
}

func TestPrefixedElementsHelperMatchesTheRegularExpression(t *testing.T) {
	texts := []string{
		"", "<c/>", `<c r="A1" s="2" t="inlineStr"><is><t xml:space="preserve">a &lt;b&gt; &amp; "c"</t></is></c>`,
		`<c r="A1"><f t="array" ref="A1:B2">SUM(A1)</f><v>1</v></c>`, "<_a><b-c.d/></_a>", "a < b", "<", "</", "<1/>", "<!-- x --><?p?>",
		`<numFmts count="1"><numFmt numFmtId="164" formatCode="0.0"/></numFmts>`,
	}
	for _, text := range texts {
		want := elementStart.ReplaceAllString(text, "<${1}x:${2}")
		if got := string(appendPrefixedElements(nil, text, "x")); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
		if got := string(appendPrefixedElements(nil, text, "")); got != text {
			t.Errorf("%q: the empty prefix changed it to %q", text, got)
		}
	}
}

func TestPrefixedCellsEqualThePlainCellsWithThePrefix(t *testing.T) {
	cells := []gridCell{
		{kind: kindEmpty}, {kind: kindNumber, number: 12.5}, {kind: kindBoolean, flag: true}, {kind: kindText, text: `a <b> & "c"`},
		{kind: kindEmpty, formula: "A1+1"}, {kind: kindNumber, number: 3, formula: "A1+1"}, {kind: kindText, text: "text", formula: `A1&"x"`},
		{kind: kindBoolean, flag: false, formula: "A1>1"}, {kind: kindEmpty, formula: "A1", array: &arrayFormula{rangeText: "C3:D4"}},
		{kind: kindText, text: "#N/A", formula: "NA()", array: &arrayFormula{errorResult: true}},
		{kind: kindNumber, number: math.NaN()}, {kind: kindNumber, number: math.Inf(1), formula: "1/0"},
		{kind: kindBoolean, flag: true, formula: "TRUE()"}, {kind: kindNumber, number: 2, formula: "A1", array: &arrayFormula{rangeText: "C3:C3"}},
	}
	tags := newCellTags("x")
	var numbers rowNumbers
	for index := range cells {
		plain := appendCellXML(nil, []byte("B"), []byte("7"), 4, &cells[index], &numbers, 1)
		want := elementStart.ReplaceAllString(string(plain), "<${1}x:${2}")
		if got := string(appendPrefixedElements(nil, string(plain), "x")); got != want {
			t.Errorf("cell %d: got %s, want %s", index, got, want)
		}
		if got := string(appendPrefixedCellXML(nil, tags, []byte("B"), []byte("7"), 4, &cells[index], &numbers, 1)); got != want {
			t.Errorf("cell %d: tags got %s, want %s", index, got, want)
		}
	}
}

func TestPrefixRebuiltInsideAClosedElementIsMainAgainAfterIt(t *testing.T) {
	variant := prefixedVariant(prefixTail)
	variant.sheet = strings.Replace(variant.sheet, "<x:sheetData>", `<x:sheetPr xmlns:x="urn:o"><x:tabColor/></x:sheetPr><x:sheetData>`, 1)
	result := fillPrefixed(t, prefixPackage(t, variant), false)
	plain := fillPrefixed(t, prefixPackage(t, plainVariant(prefixTail)), false)
	if !reflect.DeepEqual(result.rows, plain.rows) {
		t.Fatalf("rows differ:\n%v\n%v", result.rows, plain.rows)
	}
	sheet := result.files[prefixSheet]
	mustMatch(t, sheet, `<x:c r="A7"`)
	mustMatch(t, sheet, `<x:mergeCell ref="C7:D7"/>`)
	mustNotMatch(t, sheet, `<c `)
}

func TestFirstPrefixOfTheMainNamespaceIsTheFallbackForAnElementOfAnotherNamespace(t *testing.T) {
	cases := []struct {
		bindings string
		want     string
	}{
		{`xmlns:x="` + tplMainNS + `" xmlns:y="` + tplMainNS + `"`, "x"},
		{`xmlns:y="` + tplMainNS + `" xmlns:x="` + tplMainNS + `"`, "y"},
	}
	for _, each := range cases {
		variant := prefixedVariant(prefixHyperOnly)
		variant.sheet = strings.Replace(variant.sheet, `<x:worksheet xmlns:x="`+tplMainNS+`">`, `<x:worksheet `+each.bindings+`>`, 1)
		variant.sheet = strings.Replace(variant.sheet, "<x:hyperlinks>", `<o:phoneticPr xmlns:o="urn:o"/><x:hyperlinks>`, 1)
		result := fillPrefixed(t, prefixPackage(t, variant), true)
		sheet := result.files[prefixSheet]
		mustMatch(t, sheet, `<`+each.want+`:mergeCells count="1"><`+each.want+`:mergeCell ref="A5:B5"/></`+each.want+`:mergeCells>`)
		mustMatch(t, sheet, `<x:c r="A5"`)
	}
}
