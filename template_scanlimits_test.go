package xlsx

import (
	"fmt"
	"strings"
	"testing"
)

func stylesWithCellXf(numberFormats, firstXf string) string {
	return `<?xml version="1.0"?><styleSheet xmlns="` + tplMainNS + `">` + numberFormats +
		`<fonts count="1"><font><sz val="11"/><name val="Calibri"/></font></fonts><fills count="1"><fill><patternFill patternType="none"/></fill></fills><borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
		`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="3">` + firstXf +
		`<xf numFmtId="14" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"><alignment horizontal="center"/></xf></cellXfs></styleSheet>`
}

func scanFill(t testing.TB, source []byte) error {
	t.Helper()
	_, err := tplTryFill(t, source, tplItems(1), map[string]any{"customer": "x"}, TemplateOptions{})
	return err
}

func TestScanPhoneticTextOfASharedStringIsNotAKey(t *testing.T) {
	source := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`<c r="B5" t="s"><v>0</v></c></row>`, tplSheetOptions{
		parts: map[string]string{
			"xl/sharedStrings.xml":       `<?xml version="1.0"?><sst xmlns="` + tplMainNS + `" count="1" uniqueCount="1"><si><rPh sb="0" eb="1"><t>{{ghost}}</t></rPh></si></sst>`,
			"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/sharedStrings" Target="sharedStrings.xml"/>`),
		},
		overrides: map[string]string{"xl/sharedStrings.xml": tplCT + ".spreadsheetml.sharedStrings+xml"},
	}).build(t)
	template := tplMustOpen(t, source, TemplateOptions{})
	if keys := tplMarkerKeys(template); len(keys) != 1 || keys[0] != "x" {
		t.Fatalf("keys %v", keys)
	}
}

func TestScanMoreThan40000ContentTypeOverridesIsALimitError(t *testing.T) {
	overrides := map[string]string{}
	for index := 0; index <= 40000; index++ {
		overrides[fmt.Sprintf("xl/part%d.xml", index)] = "application/xml"
	}
	source := securityBase(tplSheetOptions{overrides: overrides}).build(t)
	_, err := tplOpen(t, source, TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "[Content_Types].xml has more than 40000 overrides")
}

func TestScanCellStylesOfTheAreaRowAboveAMillionCharactersIsALimitError(t *testing.T) {
	children := strings.Repeat(`<alignment horizontal="center" vertical="center" wrapText="1"/>`, 20000)
	styles := stylesWithCellXf("", `<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0">`+children+`</xf>`)
	source := tplFullTemplate(tplFullOptions{extraParts: map[string]string{"xl/styles.xml": styles}}).build(t)
	err := scanFill(t, source)
	tplExpectReadError(t, err, CodeLimit, "The cell styles of the area row have more than 1048576 characters")
}

func TestScanMoreThan65536NumberFormatsIsALimitError(t *testing.T) {
	var formats strings.Builder
	formats.WriteString(`<numFmts count="65537">`)
	for index := 0; index <= 65536; index++ {
		fmt.Fprintf(&formats, `<numFmt numFmtId="%d" formatCode="0"/>`, 164+index)
	}
	formats.WriteString(`</numFmts>`)
	styles := stylesWithCellXf(formats.String(), `<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>`)
	source := tplFullTemplate(tplFullOptions{extraParts: map[string]string{"xl/styles.xml": styles}}).build(t)
	err := scanFill(t, source)
	tplExpectReadError(t, err, CodeLimit, "The workbook has more than 65536 number formats")
}

func TestScanTableWith16385ColumnsIsALimitError(t *testing.T) {
	var columns strings.Builder
	for index := 0; index <= 16384; index++ {
		fmt.Fprintf(&columns, `<tableColumn id="%d" name="c%d"/>`, index+1, index)
	}
	table := `<?xml version="1.0"?><table xmlns="` + tplMainNS + `" id="1" name="Sales" displayName="Sales" ref="A4:C5"><tableColumns count="16385">` + columns.String() + `</tableColumns></table>`
	source := tplFullTemplate(tplFullOptions{extraParts: map[string]string{"xl/tables/table1.xml": table}}).build(t)
	_, err := tplOpen(t, source, TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "A table has more than 16384 columns")
}

func TestScanMoreThan1048576MergedRangesIsALimitError(t *testing.T) {
	merges := strings.Repeat(`<mergeCell ref="A1:B1"/>`, 1048577)
	source := securityBase(tplSheetOptions{tail: `<mergeCells count="1048577">` + merges + `</mergeCells>`}).build(t)
	err := hostileFill(t, source, 1)
	tplExpectReadError(t, err, CodeLimit, `The sheet "Data" has more than 1,048,576 merged ranges`)
}

func TestScanMoreThan1048576FarDataValidationsIsALimitError(t *testing.T) {
	validations := strings.Repeat(`<dataValidation sqref="A9"/>`, 1048577)
	source := securityBase(tplSheetOptions{tail: `<dataValidations count="1048577">` + validations + `</dataValidations>`}).build(t)
	err := hostileFill(t, source, 1)
	tplExpectReadError(t, err, CodeLimit, `The sheet "Data" has more than 1,048,576 data validations`)
}

func TestScanRowNumbersOutsideTheSheetAreBadValues(t *testing.T) {
	for _, number := range []string{"0", "1048577", "-1", "1.5", "many"} {
		t.Run(number, func(t *testing.T) {
			source := tplOneSheet(`<row r="`+number+`">`+tplInline("A1", "{{x}}")+`</row>`, tplSheetOptions{}).build(t)
			_, err := tplOpen(t, source, TemplateOptions{})
			tplExpectReadError(t, err, CodeBadValue, `has a row with the number "`+number+`"`)
		})
	}
}

func TestScanRowNumbersAtTheEdgesOfTheSheetOpen(t *testing.T) {
	for _, number := range []string{"1", "1048576"} {
		source := tplOneSheet(`<row r="`+number+`">`+tplInline("A"+number, "{{x}}")+`</row>`, tplSheetOptions{}).build(t)
		tplMustOpen(t, source, TemplateOptions{})
	}
}

func TestScanCellFormulaOf8193CharactersIsALimitError(t *testing.T) {
	formula := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData><row r="1"><c r="A1"><f>` + strings.Repeat("1+", 4096) + `1</f></c></row></sheetData></worksheet>`
	source := tplFullTemplate(tplFullOptions{sheet2: formula}).build(t)
	_, err := tplOpen(t, source, TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "has a formula longer than 8,192 characters")
}

func TestScanMoreThan100000HyperlinksKeepTheHyperlinksElement(t *testing.T) {
	element := func(count int) string {
		return `<hyperlinks>` + strings.Repeat(`<hyperlink ref="A5" display="x"/>`, count) + `</hyperlinks>`
	}
	dropped := securityBase(tplSheetOptions{tail: element(100000)}).build(t)
	kept := securityBase(tplSheetOptions{tail: element(100001)}).build(t)
	droppedSheet := tplFill(t, dropped, tplItemsFor("x", 2), nil, TemplateOptions{}).files["xl/worksheets/sheet1.xml"]
	keptSheet := tplFill(t, kept, tplItemsFor("x", 2), nil, TemplateOptions{}).files["xl/worksheets/sheet1.xml"]
	if strings.Contains(droppedSheet, "<hyperlinks") {
		t.Fatal("100000 hyperlinks on the area row: the element stays")
	}
	if !strings.Contains(keptSheet, "<hyperlinks") {
		t.Fatal("100001 hyperlinks on the area row: the element is gone")
	}
}
