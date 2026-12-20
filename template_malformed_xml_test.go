package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const (
	malformedPart   = "xl/worksheets/sheet1.xml"
	fuzzSheet77     = "<0><sheetData></><row><c t=\"inlineStr\"><is><t>{{m}}</t></></c></sheetData></>"
	sheetOpenText   = `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData>`
	markerRowText   = `<row r="1"><c r="A1" s="0" t="inlineStr"><is><t>{{m}}</t></is></c></row>`
	nameMessage     = malformedPart + " is not valid XML: an element or attribute name is not valid"
	endTagMessage   = malformedPart + " is not valid XML: an end tag does not name the open element"
	rootMessage     = malformedPart + " is not valid XML: the part has more than one root element"
	outsideMessage  = malformedPart + " is not valid XML: text is outside the root element"
	repeatedMessage = malformedPart + " is not valid XML: an element has the same attribute twice"
)

func singleSheetPackage(t testing.TB, sheet string) []byte {
	t.Helper()
	return tplPackage{
		overrides: map[string]string{malformedPart: tplWorksheet},
		parts: map[string]string{
			"xl/workbook.xml":            `<?xml version="1.0"?><workbook xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`,
			"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/>`),
			malformedPart:                sheet,
		},
	}.build(t)
}

func mutatedRealSheetPackage(t testing.TB) []byte {
	t.Helper()
	return mutatedRealSheetPackageWith(t, false)
}

func mutatedRealSheetPackageWith(t testing.TB, replaceBadBytes bool) []byte {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("testdata", "template-xml", "fuzz-mutated-sheet1.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if replaceBadBytes {
		for index, code := range text {
			if code >= 0x80 || code < 0x20 && code != '\t' && code != '\n' && code != '\r' {
				text[index] = 'x'
			}
		}
	}
	return tplFullTemplate(tplFullOptions{extraParts: map[string]string{malformedPart: string(text)}}).build(t)
}

type malformedCase struct {
	label   string
	build   func(t testing.TB) []byte
	message string
}

func sheetCase(label, sheet, message string) malformedCase {
	return malformedCase{label: label, message: message, build: func(t testing.TB) []byte { return singleSheetPackage(t, sheet) }}
}

func malformedCases() []malformedCase {
	return []malformedCase{
		sheetCase("fuzz input of 77 bytes", fuzzSheet77, nameMessage),
		{label: "fuzz input, a mutated real worksheet (bad bytes before the wrong end tag)", build: mutatedRealSheetPackage, message: malformedPart + utf8Tail},
		{label: "fuzz input, a mutated real worksheet with the bad bytes replaced", build: func(t testing.TB) []byte { return mutatedRealSheetPackageWith(t, true) }, message: endTagMessage},
		sheetCase("empty end tag", sheetOpenText+`<row r="1"><c t="inlineStr"><is><t>{{m}}</t></is></c></></row></sheetData></worksheet>`, endTagMessage),
		sheetCase("wrong end tag", sheetOpenText+`<row r="1"></c></row></sheetData></worksheet>`, endTagMessage),
		sheetCase("end tag with the wrong case", sheetOpenText+markerRowText+`</sheetdata></worksheet>`, endTagMessage),
		sheetCase("element name that starts with a digit", sheetOpenText+markerRowText+`</sheetData><0/></worksheet>`, nameMessage),
		sheetCase("attribute name that starts with a digit", sheetOpenText+`<row 1r="1">`+tplInline("A1", "{{m}}")+`</row></sheetData></worksheet>`, nameMessage),
		sheetCase("row after the end of the sheet data", sheetOpenText+markerRowText+`</sheetData><row r="9"/></worksheet>`, malformedPart+" has a row after the end of the sheet data"),
		sheetCase("sheet data not closed at the end of the part", sheetOpenText+markerRowText, malformedPart+" is not valid XML: the file ends before all elements close"),
		sheetCase("sheet without the end of the sheet data", `<?xml version="1.0"?><worksheet xmlns="`+tplMainNS+`"><dimension ref="A1"/></worksheet>`, malformedPart+" ends before the end of the sheet data"),
		sheetCase("second root element", sheetOpenText+markerRowText+`</sheetData></worksheet><worksheet/>`, rootMessage),
		sheetCase("text after the root element", sheetOpenText+markerRowText+`</sheetData></worksheet>text`, outsideMessage),
		sheetCase("text before the root element", `text<worksheet xmlns="`+tplMainNS+`"><sheetData>`+markerRowText+`</sheetData></worksheet>`, outsideMessage),
		sheetCase("CDATA outside the root element", sheetOpenText+markerRowText+`</sheetData></worksheet><![CDATA[x]]>`, outsideMessage),
		sheetCase("no root element", `<?xml version="1.0"?>`, malformedPart+" is not valid XML: the part has no root element"),
	}
}

func expectBadXML(t testing.TB, err error, message string) {
	t.Helper()
	var failure *ReadError
	if !errors.As(err, &failure) {
		t.Fatalf("want a ReadError, got %v", err)
	}
	if failure.Code != CodeBadXML || failure.Message != message {
		t.Fatalf("got %s %q, want BAD_XML %q", failure.Code, failure.Message, message)
	}
}

func expectReadLimit(t testing.TB, err error, message string) {
	t.Helper()
	var failure *ReadError
	if !errors.As(err, &failure) {
		t.Fatalf("want a ReadError, got %v", err)
	}
	if failure.Code != CodeLimit || failure.Message != message {
		t.Fatalf("got %s %q, want LIMIT %q", failure.Code, failure.Message, message)
	}
}

func fillAndReadBack(t testing.TB, source []byte) {
	t.Helper()
	template, err := tplOpen(t, source, TemplateOptions{})
	if err != nil {
		t.Fatalf("open failed: %v", err)
	}
	defer template.Close()
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteObjects([]map[string]any{{"m": 1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	assertPackageStrict(t, output.Bytes())
	if err := fuzzReadsEveryRow(output.Bytes()); err != nil {
		t.Fatalf("the output does not read: %v", err)
	}
}

func TestMalformedSheetIsBadXMLAtOpen(t *testing.T) {
	for _, item := range malformedCases() {
		t.Run(item.label, func(t *testing.T) {
			_, err := tplOpen(t, item.build(t), TemplateOptions{})
			expectBadXML(t, err, item.message)
		})
	}
}

func TestMalformedSheetsNeverOpenAndFill(t *testing.T) {
	for _, item := range malformedCases() {
		source := item.build(t)
		template, err := tplOpen(t, source, TemplateOptions{})
		if err == nil {
			template.Close()
			fillAndReadBack(t, source)
			t.Errorf("%s must not open", item.label)
		}
	}
}

func TestWellFormedControlSheetsOpenFillAndRead(t *testing.T) {
	const x14 = "http://schemas.microsoft.com/office/spreadsheetml/2009/9/main"
	prefixed := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `" xmlns:x14ac="urn:x14ac" xmlns:x14="` + x14 + `"><sheetPr/><sheetData><row r="1" x14ac:dyDescent="0.25">` + tplInline("A1", "{{m}}") + `</row></sheetData><pageMargins left="1" right="1" top="1" bottom="1" header="0" footer="0"/><extLst><ext uri="{1}"><x14:conditionalFormattings><x14:conditionalFormatting><x14:cfRule type="dataBar" id="{2}"/></x14:conditionalFormatting></x14:conditionalFormattings></ext></extLst></worksheet>`
	controls := map[string]string{
		"prefixed attributes and elements, and self-closing tags": prefixed,
		"comments and processing instructions after the root":     sheetOpenText + markerRowText + `</sheetData></worksheet><!-- end --><?note x?>` + "\n",
		"white space and a comment before the root":               "\n<!-- start -->\n" + `<worksheet xmlns="` + tplMainNS + `"><sheetData>` + markerRowText + `</sheetData></worksheet>`,
		"byte order mark before the declaration":                  "\ufeff" + sheetOpenText + markerRowText + `</sheetData></worksheet>`,
	}
	for label, sheet := range controls {
		t.Run(label, func(t *testing.T) {
			if err := strictXMLProblem([]byte(sheet)); err != nil {
				t.Fatal(err)
			}
			fillAndReadBack(t, singleSheetPackage(t, sheet))
		})
	}
}

func TestEndTagInEveryReadOrRewrittenPartIsBadXML(t *testing.T) {
	parts := []string{
		"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/worksheets/sheet1.xml", "xl/worksheets/sheet2.xml",
		"xl/worksheets/_rels/sheet1.xml.rels", "xl/styles.xml", "xl/tables/table1.xml", "xl/charts/chart1.xml", "xl/drawings/drawing1.xml", "xl/drawings/_rels/drawing1.xml.rels",
	}
	pkg := tplFullTemplate(tplFullOptions{})
	texts := tplFileTexts(t, pkg.build(t))
	for _, part := range parts {
		changed := map[string]string{}
		for name, text := range texts {
			changed[name] = text
		}
		text := texts[part]
		changed[part] = text[:strings.LastIndex(text, "</")] + "</zz>"
		source := tplPackage{parts: changed, overrides: pkg.overrides, mainType: pkg.mainType}.build(t)
		_, err := tplOpen(t, source, TemplateOptions{})
		expectBadXML(t, err, part+" is not valid XML: an end tag does not name the open element")
	}
}

func TestAttributeTwiceInOneElementIsBadXMLAtOpen(t *testing.T) {
	row := func(attributes, cellAttributes string) string {
		return sheetOpenText + `<row ` + attributes + `><c ` + cellAttributes + ` t="inlineStr"><is><t>{{m}}</t></is></c></row></sheetData></worksheet>`
	}
	var nine strings.Builder
	for index := 0; index < 9; index++ {
		nine.WriteString("a" + strconv.Itoa(index) + `="1" `)
	}
	cases := map[string]string{
		"row and cell with r twice":                   row(`r="2" r="2"`, `r="A2" r="A2"`),
		"row with r twice":                            row(`r="2" r="2"`, `r="A2"`),
		"cell with r twice":                           row(`r="2"`, `r="A2" r="A2"`),
		"the same attribute with a different value":   row(`r="2" r="3"`, `r="A2"`),
		"the same prefixed attribute":                 row(`r="2" x:y="1" x:y="2" xmlns:x="urn:x"`, `r="A2"`),
		"the same namespace declaration":              `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `" xmlns="` + tplMainNS + `"><sheetData>` + markerRowText + `</sheetData></worksheet>`,
		"an attribute again after 9 other attributes": row(nine.String()+`a3="2"`, `r="A2"`),
	}
	for label, sheet := range cases {
		_, err := tplOpen(t, singleSheetPackage(t, sheet), TemplateOptions{})
		if err == nil {
			t.Errorf("%s: the template opened", label)
			continue
		}
		var failure *ReadError
		if !errors.As(err, &failure) || failure.Code != CodeBadXML || failure.Message != repeatedMessage {
			t.Errorf("%s: %v", label, err)
		}
	}
	if strictXMLProblem([]byte(`<a r="1" r="2"/>`)) == nil {
		t.Error("the strict check must refuse a repeated attribute")
	}
	if err := strictXMLProblem([]byte(`<a r="1" x:r="2" xmlns:x="u"/>`)); err != nil {
		t.Error(err)
	}
}

func TestManyDifferentAttributesAreNotRepeatedAttributes(t *testing.T) {
	var attributes strings.Builder
	for index := 0; index < 40; index++ {
		attributes.WriteString(fmt.Sprintf(` a%d="1"`, index))
	}
	sheet := sheetOpenText + `<row r="1"` + attributes.String() + `>` + tplInline("A1", "{{m}}") + `</row></sheetData></worksheet>`
	fillAndReadBack(t, singleSheetPackage(t, sheet))
}

func TestFuzzSheet77BytesIsTheSavedInput(t *testing.T) {
	if len(fuzzSheet77) != 77 {
		t.Fatalf("the input has %d bytes", len(fuzzSheet77))
	}
	entries := tolerantZipEntries(mustReadFile(t, filepath.Join("testdata", "template-fuzz", "badxml-fuzz-77-byte-sheet.xlsx")))
	if string(entries[malformedPart]) != fuzzSheet77 {
		t.Fatalf("the saved package has the sheet %q", entries[malformedPart])
	}
}

func mustReadFile(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
