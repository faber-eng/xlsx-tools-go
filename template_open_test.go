package xlsx

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

var tplFullOpen = TemplateOptions{Area: CellArea("Data", "A5")}

const tplSheetEnd = `</sheetData></worksheet>`

func tplAreaRow(extra string) string {
	return `<row r="5">` + tplInline("A5", "{{date}}") + tplInline("B5", "{{item}}") + tplInline("C5", "{{qty}}") + extra + `</row>`
}

func tplWithRows(rows, tail string, extra tplFullOptions) tplPackage {
	extra.sheet1Rows = rows
	extra.sheet1Tail = tail
	return tplFullTemplate(extra)
}

func tplExpectFullOpenError(t *testing.T, source tplPackage, code TemplateErrorCode, parts ...string) {
	t.Helper()
	_, err := tplOpen(t, source.build(t), tplFullOpen)
	tplExpectTemplateError(t, err, code, parts...)
}

func tplNoMarkers() []byte {
	return tplOneSheet(`<row r="1">`+tplInline("A1", "Report")+`</row>`, tplSheetOptions{}).build(nil)
}

func TestTemplateOpenNoAreaMessage(t *testing.T) {
	data := tplOneSheet(`<row r="1">`+tplInline("A1", "Report")+`</row>`, tplSheetOptions{}).build(t)
	_, err := tplOpen(t, data, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateNoArea, "no area to fill", "{{key}}", "Fix:", "TableArea", "CellArea")
}

func TestTemplateKeyWithWhiteSpaceAtAnEndIsNotAMarker(t *testing.T) {
	texts := []string{"{{ date }}", "{{date }}", "{{ date}}", "{{\u00a0date}}", "{{date\u2003}}", "{{\u3000date}}", "{{ }}", "{{\u00a0}}", "{{  }}",
		"{{\tdate}}", "{{date\n}}", "{{\u2028date}}", "{{date\u2029}}", "{{\ufeffdate}}", "{{\u1680date}}", "{{date\u202f}}", "{{\u205fdate}}", "{{\u200adate}}"}
	for _, text := range texts {
		data := tplOneSheet(`<row r="1">`+tplInline("A1", text)+`</row>`, tplSheetOptions{}).build(t)
		_, err := tplOpen(t, data, TemplateOptions{})
		if err == nil {
			t.Fatalf("%q opened", text)
		}
		tplExpectTemplateError(t, err, TemplateNoArea)
	}
}

func TestTemplateKeyWithInnerWhiteSpaceIsAMarker(t *testing.T) {
	data := tplOneSheet(`<row r="1">`+tplInline("A1", "{{first name}}")+tplInline("B1", "{{ skipped }}")+tplInline("C1", "{{a}}")+`</row>`, tplSheetOptions{}).build(t)
	template := tplMustOpen(t, data, TemplateOptions{})
	var found []string
	for _, marker := range template.Markers() {
		found = append(found, marker.Cell+"="+marker.Key)
	}
	if !reflect.DeepEqual(found, []string{"A1=first name", "C1=a"}) {
		t.Fatalf("markers %v", found)
	}
}

func TestTemplateMarkerRuleIsTheSameForEveryTextPath(t *testing.T) {
	sheet := `<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>` +
		`<row r="2"><c r="A2" t="str"><v>{{ b }}</v></c><c r="B2" t="str"><v>{{x y}}</v></c></row>` +
		`<row r="3">` + tplInline("A3", "{{ c }}") + tplInline("B3", "{{p q}}") + tplInline("C3", "{{\u3000d}}") + `</row>` +
		`<row r="5">` + tplInline("A5", "{{item}}") + `</row>`
	source := tplOneSheet(sheet, tplSheetOptions{
		overrides: map[string]string{"xl/sharedStrings.xml": tplCT + ".spreadsheetml.sharedStrings+xml"},
		parts: map[string]string{
			"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/sharedStrings" Target="sharedStrings.xml"/>`),
			"xl/sharedStrings.xml":       `<?xml version="1.0"?><sst xmlns="` + tplMainNS + `" count="2" uniqueCount="2"><si><t>{{ a }}</t></si><si><t>{{first name}}</t></si></sst>`,
		},
	})
	template := tplMustOpen(t, source.build(t), TemplateOptions{})
	if got := tplMarkerKeys(template); !reflect.DeepEqual(got, []string{"first name", "x y", "p q", "item"}) {
		t.Fatalf("markers %v", got)
	}
}

func TestTemplateMatchPlaceholder(t *testing.T) {
	long255 := strings.Repeat("a", 255)
	astral := strings.Repeat("\U0001F600", 127) + "a"
	cases := []struct {
		text string
		key  string
		ok   bool
	}{
		{"{{a}}", "a", true},
		{"{{first name}}", "first name", true},
		{"{{items.price}}", "items.price", true},
		{"{{" + long255 + "}}", long255, true},
		{"{{" + long255 + "b}}", "", false},
		{"{{" + astral + "}}", astral, true},
		{"{{" + astral + "b}}", "", false},
		{"{{}}", "", false},
		{"{{a}", "", false},
		{"{a}}", "", false},
		{"{{a{b}}", "", false},
		{"{{a}b}}", "", false},
		{"{{a\x01b}}", "", false},
		{"{{a\x7fb}}", "a\x7fb", true},
		{"{{a}}\n", "", false},
		{"x{{a}}", "", false},
		{"{{ a}}", "", false},
		{"{{a }}", "", false},
		{"{{a\u00a0}}", "", false},
		{"{{\u00e9}}", "\u00e9", true},
	}
	for _, item := range cases {
		key, ok := matchPlaceholder(item.text)
		if ok != item.ok || key != item.key {
			t.Errorf("%q: got %q %v, want %q %v", item.text, key, ok, item.key, item.ok)
		}
	}
}

func TestTemplateInvisibleKeyEnds(t *testing.T) {
	for _, hidden := range []rune{0xad, 0x61c, 0x180e, 0x200b, 0x200c, 0x200d, 0x200e, 0x200f, 0x202a, 0x202e, 0x2060, 0x2064, 0x206f, 0xfeff} {
		for _, text := range []string{"{{" + string(hidden) + "date}}", "{{date" + string(hidden) + "}}", "{{" + string(hidden) + "}}", "{{items" + string(hidden) + ".price}}", "{{items." + string(hidden) + "price}}"} {
			if key, ok := matchPlaceholder(text); ok {
				t.Errorf("%+q is a marker with the key %+q", text, key)
			}
		}
	}
	for _, key := range []string{"a.b\u200b.c", "a.b.\u200bc", "St. Name", "a\u200cb", "a\u00adb", "\u00acx\u00ae", "\u2010x\u2027", "\u2070x\u2070", "\U0001f3f4\U000e0067\U000e007f"} {
		if got, ok := matchPlaceholder("{{" + key + "}}"); !ok || got != key {
			t.Errorf("%+q: got %+q %v", key, got, ok)
		}
	}
}

func TestTemplateAreaOptionErrors(t *testing.T) {
	data := tplFullTemplate(tplFullOptions{}).build(t)
	_, err := tplOpen(t, data, TemplateOptions{Area: TableArea("Nope")})
	tplExpectTemplateError(t, err, TemplateNoArea, `"Nope"`, "Sales")
	_, err = tplOpen(t, data, TemplateOptions{Area: CellArea("Nope", "A5")})
	tplExpectTemplateError(t, err, TemplateNoArea, `"Nope"`, "Data", "Summary")
	_, err = tplOpen(t, data, TemplateOptions{Area: CellArea("Data", "five")})
	tplExpectTemplateError(t, err, TemplateNoArea, `"five"`, "A5")
	_, err = tplOpen(t, data, TemplateOptions{Area: CellArea("Data", "A5:B6")})
	tplExpectTemplateError(t, err, TemplateNoArea, `"A5:B6"`)
	_, err = tplOpen(t, data, TemplateOptions{Area: CellArea("Data", "")})
	tplExpectTemplateError(t, err, TemplateNoArea, `The area cell "" is not a cell reference such as A5.`)
	_, err = tplOpen(t, data, TemplateOptions{Sheet: "Nope"})
	tplExpectTemplateError(t, err, TemplateNoArea, `"Nope"`, "Data, Summary")
}

func TestTemplateTableAndSheetOptionsPickTheArea(t *testing.T) {
	data := tplFullTemplate(tplFullOptions{}).build(t)
	byTable := tplMustOpen(t, data, TemplateOptions{Area: TableArea("sales")})
	areas := byTable.Areas()
	if len(areas) != 1 || areas[0].Name != "default" || areas[0].Row != 5 || areas[0].FirstColumn != 1 || areas[0].LastColumn != 3 || !reflect.DeepEqual(areas[0].Keys, []string{"date", "item", "qty"}) {
		t.Fatalf("areas %+v", areas)
	}
	byCell := tplMustOpen(t, data, TemplateOptions{Sheet: "data", Area: CellArea("", "A5")})
	if got := byCell.Areas(); len(got) != 1 || got[0].LastColumn != 5 || got[0].Sheet != "Data" {
		t.Fatalf("areas %+v", got)
	}
}

func TestTemplateSeveralRowsOfPlainKeysAreNotOneArea(t *testing.T) {
	data := tplOneSheet(`<row r="3">`+tplInline("A3", "{{a}}")+`</row><row r="7">`+tplInline("A7", "{{b}}")+`</row>`, tplSheetOptions{}).build(t)
	template := tplMustOpen(t, data, TemplateOptions{})
	if len(template.Areas()) != 0 {
		t.Fatalf("areas %+v", template.Areas())
	}
	_, err := deriveAreas(template.base, nil)
	tplExpectTemplateError(t, err, TemplateBadArea, "more than one row", "row 3", "row 7", "Fix:", "values")
	choices, err := deriveAreas(template.base, map[string]any{"a": 1})
	if err != nil || len(choices) != 1 || choices[0].row != 7 {
		t.Fatalf("choices %+v %v", choices, err)
	}
}

func TestTemplateBadAreaMessagesNameRowsAndSheets(t *testing.T) {
	first := `<row r="2">` + tplInline("A2", "{{customer}}") + `</row><row r="5">` + tplInline("A5", "{{item}}") + `</row>`
	data := tplTwoSheets(first, `<row r="1">`+tplInline("A1", "{{x}}")+`</row>`, "", "").build(t)
	template := tplMustOpen(t, data, TemplateOptions{})
	_, err := deriveAreas(template.base, nil)
	tplExpectTemplateError(t, err, TemplateBadArea, `sheet "One" row 2`, `sheet "One" row 5`, `sheet "Two" row 1`, "{{area.key}}")
	if _, err := deriveAreas(template.base, map[string]any{"customer": "x", "x": 1}); err != nil {
		t.Fatal(err)
	}
}

func TestTemplateTwoNamedAreasInOneRowOrOneNameInTwoRows(t *testing.T) {
	side := tplOneSheet(`<row r="5">`+tplInline("A5", "{{one.a}}")+tplInline("B5", "{{two.b}}")+`</row>`, tplSheetOptions{}).build(t)
	template := tplMustOpen(t, side, TemplateOptions{})
	if len(template.Areas()) != 0 {
		t.Fatalf("areas %+v", template.Areas())
	}
	_, err := deriveAreas(template.base, nil)
	tplExpectTemplateError(t, err, TemplateBadArea, `"one"`, `"two"`, "same row 5", "side by side")

	spread := tplOneSheet(`<row r="3">`+tplInline("A3", "{{a.x}}")+`</row><row r="6">`+tplInline("A6", "{{a.y}}")+`</row>`, tplSheetOptions{}).build(t)
	second := tplMustOpen(t, spread, TemplateOptions{})
	_, err = deriveAreas(second.base, nil)
	tplExpectTemplateError(t, err, TemplateBadArea, `"a"`, "more than one row")
}

func TestTemplateSingleValueInTheAreaRowIsBadArea(t *testing.T) {
	data := tplOneSheet(`<row r="5">`+tplInline("A5", "{{a}}")+tplInline("B5", "{{title}}")+`</row>`, tplSheetOptions{}).build(t)
	template := tplMustOpen(t, data, TemplateOptions{})
	if len(template.Areas()) != 1 {
		t.Fatalf("areas %+v", template.Areas())
	}
	_, err := deriveAreas(template.base, map[string]any{"title": "x"})
	tplExpectTemplateError(t, err, TemplateBadArea, "B5", "{{title}}", "area row")
}

func TestTemplateMarkersAreKeptNextToAPlainAreaAndNamedAreas(t *testing.T) {
	rows := `<row r="2">` + tplInline("A2", "{{customer}}") + `<c r="B2"><f>SUM(C5:C6)</f></c></row><row r="5">` + tplInline("C5", "{{items.qty}}") + `</row><row r="6"><c r="C6"><v>0</v></c></row>`
	template := tplMustOpen(t, tplOneSheet(rows, tplSheetOptions{}).build(t), TemplateOptions{})
	if len(template.Areas()) != 0 {
		t.Fatalf("areas %+v", template.Areas())
	}
	markers := template.Markers()
	if len(markers) != 2 || markers[0].Area != "" || markers[1].Area != "items" || markers[1].Cell != "C5" {
		t.Fatalf("markers %+v", markers)
	}
}

func TestTemplateNamedAreasKeepTheKeysWithoutTheNamePrefix(t *testing.T) {
	template := tplMustOpen(t, tplTwoAreaTemplate(t), TemplateOptions{})
	areas := template.Areas()
	if len(areas) != 2 || areas[0].Name != "sales" || areas[1].Name != "costs" ||
		!reflect.DeepEqual(areas[0].Keys, []string{"item", "amount"}) || areas[1].Row != 10 {
		t.Fatalf("areas %+v", areas)
	}
	areas[0].Keys[0] = "changed"
	if template.Areas()[0].Keys[0] != "item" {
		t.Fatal("Areas shares the key slice")
	}
}

func tplTwoAreaTemplate(t testing.TB) []byte {
	rows := `<row r="1"><c r="A1"><f>SUM(B5:B5)+SUM(B10:B10)</f></c></row>` +
		`<row r="5">` + tplInline("A5", "{{sales.item}}") + tplInline("B5", "{{sales.amount}}") + `<c r="C5"><f>B5/$B$6</f></c></row>` +
		`<row r="6">` + tplInline("A6", "Sales total") + `<c r="B6"><f>SUM(B5:B5)</f></c></row>` +
		`<row r="10">` + tplInline("A10", "{{costs.item}}") + tplInline("B10", "{{costs.amount}}") + `</row>` +
		`<row r="11">` + tplInline("A11", "Costs total") + `<c r="B11"><f>SUM(B10:B10)</f></c></row>`
	return tplOneSheet(rows, tplSheetOptions{}).build(t)
}

func TestTemplateAreaCapIs64(t *testing.T) {
	var rows strings.Builder
	for index := 1; index <= 200; index++ {
		fmt.Fprintf(&rows, `<row r="%d">%s</row>`, index, tplInline(fmt.Sprintf("A%d", index), fmt.Sprintf("{{a%d.x}}", index)))
	}
	_, err := tplOpen(t, tplOneSheet(rows.String(), tplSheetOptions{}).build(t), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "64 areas")

	rows.Reset()
	for index := 1; index <= 64; index++ {
		fmt.Fprintf(&rows, `<row r="%d">%s</row>`, index, tplInline(fmt.Sprintf("A%d", index), fmt.Sprintf("{{a%d.x}}", index)))
	}
	template := tplMustOpen(t, tplOneSheet(rows.String(), tplSheetOptions{}).build(t), TemplateOptions{})
	if len(template.Areas()) != 64 {
		t.Fatalf("%d areas", len(template.Areas()))
	}
}

func TestTemplateMergeAcrossTheAreaRowIsBadArea(t *testing.T) {
	source := tplWithRows(tplAreaRow(""), `</sheetData><mergeCells count="1"><mergeCell ref="A5:A6"/></mergeCells></worksheet>`, tplFullOptions{})
	tplExpectFullOpenError(t, source, TemplateBadArea, "A5:A6", "cross the area row 5", "Fix:")
}

func TestTemplateMacrosAreRefused(t *testing.T) {
	data := tplFullTemplate(tplFullOptions{mainType: tplCT + ".spreadsheetml.sheet.macroEnabled.main+xml"}).build(t)
	_, err := tplOpen(t, data, tplFullOpen)
	tplExpectTemplateError(t, err, TemplateMacros, ".xlsm", "Fix:", ".xlsx")
	data = tplFullTemplate(tplFullOptions{extraParts: map[string]string{"xl/vbaProject.bin": "x"}}).build(t)
	_, err = tplOpen(t, data, tplFullOpen)
	tplExpectTemplateError(t, err, TemplateMacros, "macros")
}

func TestTemplateMainTypeOfATemplateIsNoted(t *testing.T) {
	data := tplFullTemplate(tplFullOptions{mainType: tplCT + ".spreadsheetml.template.main+xml"}).build(t)
	template := tplMustOpen(t, data, tplFullOpen)
	if !template.base.templateMainType {
		t.Fatal("an .xltx main type is not noted")
	}
	plain := tplMustOpen(t, tplFullTemplate(tplFullOptions{}).build(t), tplFullOpen)
	if plain.base.templateMainType {
		t.Fatal("an .xlsx main type is noted as a template")
	}
}

func TestTemplateActiveContentNamesThePartAndTheOption(t *testing.T) {
	source := tplFullTemplate(tplFullOptions{
		extraParts:     map[string]string{"xl/externalLinks/externalLink1.xml": `<?xml version="1.0"?><externalLink xmlns="` + tplMainNS + `"><externalBook/></externalLink>`},
		extraOverrides: map[string]string{"xl/externalLinks/externalLink1.xml": tplCT + ".spreadsheetml.externalLink+xml"},
	})
	tplExpectFullOpenError(t, source, TemplateActiveContent, "externalLink1", "active content", "TemplateOptions.AllowActiveContent", "Fix:")
	allowed := TemplateOptions{Area: CellArea("Data", "A5"), AllowActiveContent: true}
	tplMustOpen(t, source.build(t), allowed)
}

const tplExternalTarget = `file:///\\attacker\share\data.xlsx`

func tplActiveCase(parts, overrides map[string]string, rootExtra string) []byte {
	return tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{parts: parts, overrides: overrides, rootExtra: rootExtra}).build(nil)
}

func tplExpectActive(t *testing.T, data []byte, parts ...string) {
	t.Helper()
	_, err := tplOpen(t, data, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateActiveContent, parts...)
}

func TestTemplateEveryRelationshipsPartIsRead(t *testing.T) {
	chart := tplActiveCase(map[string]string{
		"xl/charts/chart1.xml":            `<?xml version="1.0"?><c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" xmlns:r="` + tplRelNS + `"><c:chart/><c:externalData r:id="rId1"/></c:chartSpace>`,
		"xl/charts/_rels/chart1.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/oleObject" Target="` + tplExternalTarget + `" TargetMode="External"/>`),
	}, map[string]string{"xl/charts/chart1.xml": tplCT + ".drawingml.chart+xml"}, "")
	tplExpectActive(t, chart, "xl/charts/_rels/chart1.xml.rels")

	picture := tplActiveCase(map[string]string{
		"xl/drawings/_rels/drawing1.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/image" Target="` + tplExternalTarget + `" TargetMode="External"/>`),
	}, nil, "")
	tplExpectActive(t, picture, "drawing1.xml.rels")

	taskPane := tplActiveCase(nil, nil, `<Relationship Id="rId9" Type="http://schemas.microsoft.com/office/2011/relationships/webextensiontaskpanes" Target="xl/webextensions/taskpanes.xml"/>`)
	tplExpectActive(t, taskPane, "_rels/.rels")
}

func TestTemplateMacroSheetsDialogSheetsAndOtherLetterCaseAreRefused(t *testing.T) {
	macro := tplTwoSheets(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, "", "", "")
	macro.parts["xl/_rels/workbook.xml.rels"] = strings.Replace(macro.parts["xl/_rels/workbook.xml.rels"], tplRelNS+`/worksheet" Target="worksheets/sheet2.xml"`, tplRelNS+`/XLMACROSHEET" Target="worksheets/sheet2.xml"`, 1)
	tplExpectActive(t, macro.build(t), "XLMACROSHEET")

	dialog := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{
		parts:     map[string]string{"xl/dialogsheets/sheet1.xml": "<dialogsheet/>"},
		overrides: map[string]string{"xl/dialogsheets/sheet1.xml": tplCT + ".spreadsheetml.dialogsheet+xml"},
	})
	tplExpectActive(t, dialog.build(t))

	upper := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{sheetRels: `<Relationship Id="rId1" Type="` + tplRelNS + `/OLEOBJECT" Target="../embeddings/o.bin"/>`})
	tplExpectActive(t, upper.build(t))

	connections := tplActiveCase(map[string]string{"xl/connections.xml": "<connections/>"}, map[string]string{"xl/connections.xml": tplCT + ".spreadsheetml.connections+xml"}, "")
	tplExpectActive(t, connections)
	embedded := tplActiveCase(map[string]string{"xl/embeddings/o.bin": "x"}, nil, "")
	tplExpectActive(t, embedded, "xl/embeddings/o.bin")
}

func TestTemplateHyperlinkToAnotherFileIsAllowed(t *testing.T) {
	link := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{
		tail:      `<hyperlinks><hyperlink ref="A1" r:id="rId1"/></hyperlinks>`,
		sheetRels: `<Relationship Id="rId1" Type="` + tplRelNS + `/hyperlink" Target="https://example.com/" TargetMode="External"/>`,
	})
	tplMustOpen(t, link.build(t), TemplateOptions{})
}

func tplImageLink(target, kind string) []byte {
	if kind == "" {
		kind = "image"
	}
	return tplActiveCase(map[string]string{
		"xl/drawings/_rels/drawing1.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/` + kind + `" Target="` + target + `" TargetMode="External"/>`),
	}, nil, "")
}

func TestTemplateActiveContentListStopsAtTenNames(t *testing.T) {
	duplicate := tplActiveCase(
		map[string]string{"xl/externalLinks/externalLink1.xml": "<externalLink/>", "xl/externalLinks/externalLink2.xml": "<externalLink/>"},
		map[string]string{
			"xl/externalLinks/externalLink1.xml": tplCT + ".spreadsheetml.externalLink+xml",
			"xl/externalLinks/externalLink2.xml": tplCT + ".spreadsheetml.externalLink+xml",
		}, "")
	_, err := tplOpen(t, duplicate, TemplateOptions{})
	var failure *TemplateError
	if !asTemplate(err, &failure) {
		t.Fatalf("error %v", err)
	}
	list := strings.SplitN(strings.SplitN(failure.Message, "active content: ", 2)[1], ". External links", 2)[0]
	names := strings.Split(list, ", ")
	if len(names) != 2 || names[0] == names[1] {
		t.Fatalf("list %q", list)
	}

	parts := map[string]string{}
	overrides := map[string]string{}
	for index := 1; index <= 15; index++ {
		name := fmt.Sprintf("xl/externalLinks/externalLink%d.xml", index)
		parts[name] = "<externalLink/>"
		overrides[name] = tplCT + ".spreadsheetml.externalLink+xml"
	}
	_, err = tplOpen(t, tplActiveCase(parts, overrides, ""), TemplateOptions{})
	if !asTemplate(err, &failure) {
		t.Fatalf("error %v", err)
	}
	list = strings.SplitN(strings.SplitN(failure.Message, "active content: ", 2)[1], ". External links", 2)[0]
	if !strings.HasSuffix(list, " and 5 more") || len(strings.Split(list, ", ")) != 10 || !strings.Contains(failure.Message, "Fix: remove them") {
		t.Fatalf("list %q", list)
	}
}

func TestTemplateContentIDPictureIsAllowedOnlyForImages(t *testing.T) {
	for _, target := range []string{"cid:image002.png@01D8FD9C.F41DAA60", "CID:image002.png", "cid:x"} {
		tplMustOpen(t, tplImageLink(target, ""), TemplateOptions{})
	}
	refused := [][]byte{
		tplImageLink("cid:object1", "oleObject"),
		tplImageLink("cid:x", "hlinkClick"),
		tplImageLink("cid:x", "video"),
		tplImageLink("cid:x", "audio"),
		tplImageLink("file:///x.png", ""),
		tplImageLink(`\\host\share\x.png`, ""),
		tplImageLink("http://x/y.png", ""),
		tplImageLink(" cid:x.png", ""),
		tplImageLink("&#9;cid:x.png", ""),
		tplImageLink("&#10;cid:x.png", ""),
		tplImageLink("cid:x&#9;.png", ""),
		tplImageLink(`cid:x\y.png`, ""),
		tplImageLink("%63id:x.png", ""),
		tplImageLink("cid:"+strings.Repeat("a", 1030), ""),
	}
	for index, data := range refused {
		_, err := tplOpen(t, data, TemplateOptions{})
		if err == nil {
			t.Fatalf("case %d opened", index)
		}
		tplExpectTemplateError(t, err, TemplateActiveContent)
	}
	for _, target := range []string{"file:///x.png", `\\host\share\x.png`, "//host/x.png", "http://x/y.png", "https://x/y.png", "ftp://x/y.png", "smb://x/y.png",
		"mhtml:x", "ms-excel:x", "javascript:x", "data:image/png;base64,AA", "../x.png", "x.png", ""} {
		_, err := tplOpen(t, tplImageLink(target, ""), TemplateOptions{})
		tplExpectTemplateError(t, err, TemplateActiveContent)
	}
}

func TestTemplateContentIDBoundaryIs1024Units(t *testing.T) {
	if !isContentIDPicture(imageRelationshipType, "cid:"+strings.Repeat("a", 1020)) {
		t.Fatal("1024 units are refused")
	}
	if isContentIDPicture(imageRelationshipType, "cid:"+strings.Repeat("a", 1021)) {
		t.Fatal("1025 units are allowed")
	}
	if isContentIDPicture(imageRelationshipType, "cid:") == false {
		t.Fatal("bare cid: is refused")
	}
}

func TestTemplateActiveContentCutsALongLinkTargetAt80Units(t *testing.T) {
	target := "https://example.com/" + strings.Repeat("a", 100)
	data := tplActiveCase(map[string]string{
		"xl/drawings/_rels/drawing1.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/oleLink" Target="` + target + `" TargetMode="External"/>`),
	}, nil, "")
	_, err := tplOpen(t, data, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateActiveContent, "(a link to "+target[:80]+")")
	var failure *TemplateError
	if asTemplate(err, &failure) && strings.Contains(failure.Message, target[:81]) {
		t.Fatal("the target is not cut")
	}
}

func TestTemplateUnsupportedFeaturesOfTheAreaSheet(t *testing.T) {
	arrayFormula := tplWithRows(tplAreaRow(`<c r="D5"><f t="array" ref="D5:D6">1</f></c>`), "", tplFullOptions{})
	tplExpectFullOpenError(t, arrayFormula, TemplateUnsupportedFeature, "array formula", "D5", `"Data"`, "Fix:")

	vm := tplWithRows(tplAreaRow(`<c r="D5" vm="1"><v>1</v></c>`), "", tplFullOptions{})
	tplExpectFullOpenError(t, vm, TemplateUnsupportedFeature, "D5", "vm or cm", "Fix:")
	cm := tplWithRows(tplAreaRow(`<c r="D5" cm="1"><f>1</f><v>1</v></c>`), "", tplFullOptions{})
	tplExpectFullOpenError(t, cm, TemplateUnsupportedFeature, "D5", "vm or cm")

	dataTable := tplWithRows(tplAreaRow("")+`<row r="6"><c r="B6"><f t="dataTable" ref="B6:B7" dt2D="0" dtr="0" r1="A1"/><v>1</v></c></row>`, "", tplFullOptions{})
	tplExpectFullOpenError(t, dataTable, TemplateUnsupportedFeature, "B6", "data table", "Fix:")

	extension := `<extLst><ext uri="{05C60535-1F16-4fd2-B633-F4F36F0B64E0}" xmlns:x14="http://schemas.microsoft.com/office/spreadsheetml/2009/9/main" xmlns:xm="http://schemas.microsoft.com/office/excel/2006/main">` +
		`<x14:sparklineGroups><x14:sparklineGroup><x14:sparklines><x14:sparkline><xm:f>Data!A5:C5</xm:f><xm:sqref>D7</xm:sqref></x14:sparkline></x14:sparklines></x14:sparklineGroup></x14:sparklineGroups></ext></extLst>`
	tplExpectFullOpenError(t, tplWithRows(tplAreaRow(""), "</sheetData>"+extension+"</worksheet>", tplFullOptions{}), TemplateUnsupportedFeature, "sparkline", "D7", "area row 5", "Move the sparkline")

	tplExpectFullOpenError(t, tplWithRows(tplAreaRow(""), `</sheetData><scenarios><scenario name="a" count="0"/></scenarios></worksheet>`, tplFullOptions{}), TemplateUnsupportedFeature, "scenarios element", `"Data"`)
	tplExpectFullOpenError(t, tplWithRows(tplAreaRow(""), `</sheetData><dataConsolidate function="sum"/></worksheet>`, tplFullOptions{}), TemplateUnsupportedFeature, "dataConsolidate element", `"Data"`)
	tplExpectFullOpenError(t, tplWithRows(tplAreaRow(""), `</sheetData><oleObjects><oleObject progId="x" shapeId="1"/></oleObjects></worksheet>`, tplFullOptions{}), TemplateUnsupportedFeature, "oleObjects", "OLE object", "Remove it")
	tplExpectFullOpenError(t, tplWithRows(tplAreaRow(""), `</sheetData><controls><control shapeId="1"/></controls></worksheet>`, tplFullOptions{}), TemplateUnsupportedFeature, "(controls)", "form control")
}

func TestTemplateSparklineAboveTheAreaIsAllowed(t *testing.T) {
	extension := `<extLst><ext uri="{x}" xmlns:x14="http://schemas.microsoft.com/office/spreadsheetml/2009/9/main" xmlns:xm="http://schemas.microsoft.com/office/excel/2006/main">` +
		`<x14:sparklineGroups><x14:sparklineGroup><x14:sparklines><x14:sparkline><xm:f>Data!A5:C5</xm:f><xm:sqref>D2</xm:sqref></x14:sparkline></x14:sparklines></x14:sparklineGroup></x14:sparklineGroups></ext></extLst>`
	source := tplWithRows(tplAreaRow(""), "</sheetData>"+extension+"</worksheet>", tplFullOptions{})
	tplMustOpen(t, source.build(t), tplFullOpen)
}

func TestTemplateFeaturesOfOtherSheetsAreNotRefused(t *testing.T) {
	second := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData><scenarios><scenario name="a" count="0"/></scenarios></worksheet>`
	tplMustOpen(t, tplFullTemplate(tplFullOptions{sheet2: second}).build(t), tplFullOpen)
}

func TestTemplateQueryTableChartExAndPivotCacheAreRefused(t *testing.T) {
	table := `<?xml version="1.0"?><table xmlns="` + tplMainNS + `" id="1" name="Sales" displayName="Sales" ref="A4:C5" tableType="queryTable"><tableColumns count="1"><tableColumn id="1" name="date"/></tableColumns></table>`
	tplExpectFullOpenError(t, tplFullTemplate(tplFullOptions{extraParts: map[string]string{"xl/tables/table1.xml": table}}), TemplateUnsupportedFeature, "Sales", "query table", "Fix:")

	chartEx := `<?xml version="1.0"?><cx:chartSpace xmlns:cx="http://schemas.microsoft.com/office/drawing/2014/chartex"><cx:chart><cx:plotArea><cx:plotAreaRegion><cx:series><cx:data><cx:numDim type="val"><cx:f>Data!$C$5:$C$5</cx:f></cx:numDim></cx:data></cx:series></cx:plotAreaRegion></cx:plotArea></cx:chart></cx:chartSpace>`
	tplExpectFullOpenError(t, tplFullTemplate(tplFullOptions{
		extraParts:     map[string]string{"xl/charts/chartEx1.xml": chartEx},
		extraOverrides: map[string]string{"xl/charts/chartEx1.xml": "application/vnd.ms-office.chartex+xml"},
	}), TemplateUnsupportedFeature, "chartEx1", "newer chart type", "Fix:")

	cache := `<?xml version="1.0"?><pivotCacheDefinition xmlns="` + tplMainNS + `"><cacheSource type="worksheet"><worksheetSource ref="A4:C8" sheet="data"/></cacheSource></pivotCacheDefinition>`
	tplExpectFullOpenError(t, tplFullTemplate(tplFullOptions{
		extraParts:     map[string]string{"xl/pivotCache/pivotCacheDefinition1.xml": cache},
		extraOverrides: map[string]string{"xl/pivotCache/pivotCacheDefinition1.xml": tplCT + ".spreadsheetml.pivotCacheDefinition+xml"},
	}), TemplateUnsupportedFeature, "pivotCacheDefinition1", `"data"`, "Fix:")
}

func TestTemplateWorksheetRelationshipsThatCannotMoveAreRefused(t *testing.T) {
	for _, kind := range []string{"pivotTable", "queryTable", "oleObject", "ctrlProp", "control", "activeXControl"} {
		relationship := `<Relationship Id="rId1" Type="` + tplRelNS + `/` + kind + `" Target="../other/part1.xml"/>`
		source := tplWithRows(tplAreaRow(""), tplSheetEnd, tplFullOptions{sheet1Rels: relationship, extraParts: map[string]string{"xl/other/part1.xml": "<x/>"}})
		_, err := tplOpen(t, source.build(t), TemplateOptions{Area: CellArea("Data", "A5"), AllowActiveContent: true})
		tplExpectTemplateError(t, err, TemplateUnsupportedFeature, kind, `"Data"`, "Fix:")
	}
}

func TestTemplateCommentAtOrBelowTheAreaRowIsRefused(t *testing.T) {
	comments := `<comments xmlns="` + tplMainNS + `"><authors><author>a</author></authors><commentList><comment ref="A6" authorId="0"><text><t>x</t></text></comment></commentList></comments>`
	threaded := `<ThreadedComments xmlns="http://schemas.microsoft.com/office/spreadsheetml/2018/threadedcomments"><threadedComment ref="B5" id="{1}"><text>x</text></threadedComment></ThreadedComments>`
	tableRels := `<Relationship Id="rId1" Type="` + tplRelNS + `/drawing" Target="../drawings/drawing1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/table" Target="../tables/table1.xml"/>`
	first := tplWithRows(tplAreaRow(""), "", tplFullOptions{
		sheet1Rels:     tableRels + `<Relationship Id="rId9" Type="` + tplRelNS + `/comments" Target="../c1.xml"/>`,
		extraParts:     map[string]string{"xl/c1.xml": comments},
		extraOverrides: map[string]string{"xl/c1.xml": tplCT + ".spreadsheetml.comments+xml"},
	})
	tplExpectFullOpenError(t, first, TemplateUnsupportedFeature, "comment in A6", "area row 5", "xl/c1.xml", "Fix:")
	second := tplWithRows(tplAreaRow(""), "", tplFullOptions{
		sheet1Rels: tableRels + `<Relationship Id="rId9" Type="http://schemas.microsoft.com/office/2017/10/relationships/threadedComment" Target="../c1.xml"/>`,
		extraParts: map[string]string{"xl/c1.xml": threaded},
	})
	tplExpectFullOpenError(t, second, TemplateUnsupportedFeature, "comment in B5", "area row 5")

	above := strings.Replace(comments, `ref="A6"`, `ref="A2"`, 1)
	allowed := tplWithRows(tplAreaRow(""), "", tplFullOptions{
		sheet1Rels:     tableRels + `<Relationship Id="rId9" Type="` + tplRelNS + `/comments" Target="../c1.xml"/>`,
		extraParts:     map[string]string{"xl/c1.xml": above},
		extraOverrides: map[string]string{"xl/c1.xml": tplCT + ".spreadsheetml.comments+xml"},
	})
	tplMustOpen(t, allowed.build(t), tplFullOpen)
}

func TestTemplateFormulaTextLimitIs8192(t *testing.T) {
	rows := `<row r="5">` + tplInline("A5", "{{a}}") + `</row>`
	nameWith := func(length int) tplSheetOptions {
		return tplSheetOptions{workbookExtra: `<definedNames><definedName name="Long">"` + strings.Repeat("x", length-2) + `"</definedName></definedNames>`}
	}
	tplMustOpen(t, tplOneSheet(rows, nameWith(8192)).build(t), TemplateOptions{})
	_, err := tplOpen(t, tplOneSheet(rows, nameWith(8193)).build(t), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "xl/workbook.xml", "8192")

	chart := func(length int) []byte {
		return tplOneSheet(rows, tplSheetOptions{
			parts:     map[string]string{"xl/charts/chart1.xml": `<?xml version="1.0"?><c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart><c:f>` + strings.Repeat("x", length) + `</c:f></c:chart></c:chartSpace>`},
			overrides: map[string]string{"xl/charts/chart1.xml": tplCT + ".drawingml.chart+xml"},
		}).build(t)
	}
	tplMustOpen(t, chart(8192), TemplateOptions{})
	_, err = tplOpen(t, chart(8193), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "chart1.xml")

	table := func(length int) []byte {
		return tplOneSheet(rows, tplSheetOptions{
			tail:      `<tableParts count="1"><tablePart r:id="rId1"/></tableParts>`,
			sheetRels: `<Relationship Id="rId1" Type="` + tplRelNS + `/table" Target="../tables/table1.xml"/>`,
			parts:     map[string]string{"xl/tables/table1.xml": `<?xml version="1.0"?><table xmlns="` + tplMainNS + `" id="1" name="T" displayName="T" ref="A4:A5"><tableColumns count="1"><tableColumn id="1" name="a"><calculatedColumnFormula>` + strings.Repeat("x", length) + `</calculatedColumnFormula></tableColumn></tableColumns></table>`},
			overrides: map[string]string{"xl/tables/table1.xml": tplCT + ".spreadsheetml.table+xml"},
		}).build(t)
	}
	tplMustOpen(t, table(8192), TemplateOptions{})
	_, err = tplOpen(t, table(8193), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "table1.xml")
}

func TestTemplateSharedFormulaExpansionIsBoundedByTheInflateLimit(t *testing.T) {
	var master []string
	for index := 1; index <= 500; index++ {
		master = append(master, fmt.Sprintf("A%d", index))
	}
	var rows strings.Builder
	fmt.Fprintf(&rows, `<row r="1"><c r="B1"><f t="shared" ref="B1:B501" si="0">%s</f></c></row>`, strings.Join(master, "+"))
	for row := 2; row <= 501; row++ {
		fmt.Fprintf(&rows, `<row r="%d"><c r="B%d"><f t="shared" si="0"/></c></row>`, row, row)
	}
	rows.WriteString(`<row r="505">` + tplInline("A505", "{{x}}") + `</row>`)
	data := tplOneSheet(rows.String(), tplSheetOptions{}).build(t)
	_, err := tplOpen(t, data, TemplateOptions{}, WithMaxUncompressedBytes(600000))
	tplExpectReadError(t, err, CodeLimit, "shared formulas", "maxUncompressedBytes", "600,000")
	tplMustOpen(t, data, TemplateOptions{}, WithMaxUncompressedBytes(20000000))
}

func TestTemplateEachPassHasItsOwnInflateBudget(t *testing.T) {
	pad := `<row r="1">` + strings.Repeat(`<c t="inlineStr"><is><t>`+strings.Repeat("p", 200)+`</t></is></c>`, 12000) + `</row>`
	data := tplOneSheet(pad+`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{}).build(t)
	template := tplMustOpen(t, data, TemplateOptions{}, WithMaxUncompressedBytes(5000000))
	if len(template.Areas()) != 1 {
		t.Fatalf("areas %+v", template.Areas())
	}
	_, err := tplOpen(t, data, TemplateOptions{}, WithMaxUncompressedBytes(2000000))
	tplExpectReadError(t, err, CodeLimit, "MaxUncompressedBytes")
}

func TestTemplateHiddenNameNumberSkipsNamesOfTablesAndDefinedNames(t *testing.T) {
	source := tplOneSheet(`<row r="1"><c r="A1"><f>SUM(A5:A6)</f></c></row><row r="5">`+tplInline("A5", "{{a}}")+`</row><row r="6"><c r="A6"><v>1</v></c></row>`, tplSheetOptions{
		tail:      `<tableParts count="1"><tablePart r:id="rId1"/></tableParts>`,
		sheetRels: `<Relationship Id="rId1" Type="` + tplRelNS + `/table" Target="../tables/table1.xml"/>`,
		parts:     map[string]string{"xl/tables/table1.xml": `<?xml version="1.0"?><table xmlns="` + tplMainNS + `" id="1" name="_fill_1" displayName="_FILL_7" ref="C1:C2"><tableColumns count="1"><tableColumn id="1" name="x"/></tableColumns></table>`},
		overrides: map[string]string{"xl/tables/table1.xml": tplCT + ".spreadsheetml.table+xml"},
	})
	template := tplMustOpen(t, source.build(t), TemplateOptions{})
	if template.base.firstHiddenName != 8 {
		t.Fatalf("first hidden name %d", template.base.firstHiddenName)
	}
	named := tplOneSheet(`<row r="5">`+tplInline("A5", "{{a}}")+`</row>`, tplSheetOptions{workbookExtra: `<definedNames><definedName name="_fill_41">Data!$A$1</definedName><definedName name="_fill_0000000000000012">Data!$A$1</definedName><definedName name="fill_99">Data!$A$1</definedName></definedNames>`})
	if got := tplMustOpen(t, named.build(t), TemplateOptions{}).base.firstHiddenName; got != 42 {
		t.Fatalf("first hidden name %d", got)
	}
}

func TestTemplateMarkerLimits(t *testing.T) {
	var rows strings.Builder
	for row := 1; row <= 3; row++ {
		fmt.Fprintf(&rows, `<row r="%d">`, row)
		for column := 0; column < 6000; column++ {
			reference := string(appendColumnName(nil, column)) + fmt.Sprint(row)
			rows.WriteString(tplInline(reference, fmt.Sprintf("{{k%d_%d}}", row, column)))
		}
		rows.WriteString(`</row>`)
	}
	_, err := tplOpen(t, tplOneSheet(rows.String(), tplSheetOptions{}).build(t), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "16384 cells with a {{key}} text")

	var strings16k strings.Builder
	var cells strings.Builder
	strings16k.WriteString(`<?xml version="1.0"?><sst xmlns="` + tplMainNS + `">`)
	for index := 0; index <= maxPlaceholderStrings; index++ {
		fmt.Fprintf(&strings16k, `<si><t>{{k%d}}</t></si>`, index)
	}
	strings16k.WriteString(`</sst>`)
	cells.WriteString(`<row r="1"><c r="A1" t="s"><v>0</v></c></row>`)
	source := tplOneSheet(cells.String(), tplSheetOptions{
		overrides: map[string]string{"xl/sharedStrings.xml": tplCT + ".spreadsheetml.sharedStrings+xml"},
		parts: map[string]string{
			"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/sharedStrings" Target="sharedStrings.xml"/>`),
			"xl/sharedStrings.xml":       strings16k.String(),
		},
	})
	_, err = tplOpen(t, source.build(t), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "shared strings have more than 16384")
}

func TestTemplateAreaRowLimits(t *testing.T) {
	var big strings.Builder
	big.WriteString(`<row r="5">` + tplInline("A5", "{{a}}"))
	for column := 1; column <= 11; column++ {
		reference := string(appendColumnName(nil, column)) + "5"
		big.WriteString(tplInline(reference, strings.Repeat("c", 100000)))
	}
	big.WriteString(`</row>`)
	_, err := tplOpen(t, tplOneSheet(big.String(), tplSheetOptions{}).build(t), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "area row has more than 1048576 characters")

	var many strings.Builder
	many.WriteString(`<row r="5">` + tplInline("A5", "{{a}}") + strings.Repeat(`<c r="B5"/>`, maxSheetColumns) + `</row>`)
	_, err = tplOpen(t, tplOneSheet(many.String(), tplSheetOptions{}).build(t), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "area row has more than 16384 cells")
}

func TestTemplateStylesLimits(t *testing.T) {
	var styles strings.Builder
	styles.WriteString(`<?xml version="1.0"?><styleSheet xmlns="` + tplMainNS + `"><cellXfs count="1">`)
	for index := 0; index <= maxTemplateCellXfs; index++ {
		styles.WriteString(`<xf numFmtId="0"/>`)
	}
	styles.WriteString(`</cellXfs></styleSheet>`)
	source := tplOneSheet(`<row r="5">`+tplInline("A5", "{{a}}")+`</row>`, tplSheetOptions{
		overrides: map[string]string{"xl/styles.xml": tplCT + ".spreadsheetml.styles+xml"},
		parts: map[string]string{
			"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/styles" Target="styles.xml"/>`),
			"xl/styles.xml":              styles.String(),
		},
	})
	_, err := tplOpen(t, source.build(t), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "65490 cell styles")
}

func TestTemplateStylesOfTheAreaRowAreKept(t *testing.T) {
	template := tplMustOpen(t, tplFullTemplate(tplFullOptions{}).build(t), tplFullOpen)
	plan, err := analyzeAreas(template.base, []areaChoice{*template.base.explicit})
	if err != nil {
		t.Fatal(err)
	}
	if plan.styles == nil || plan.styles.cellXfCount != 3 || plan.styles.maxNumberFormat != 163 {
		t.Fatalf("styles %+v", plan.styles)
	}
	if _, kept := plan.styles.rawXf[2]; !kept || string(plan.styles.rawXf[2].children) != `<alignment horizontal="center"/>` {
		t.Fatalf("raw xf %+v", plan.styles.rawXf)
	}
	if _, kept := plan.styles.rawXf[1]; !kept {
		t.Fatal("style 1 of the area row is not kept")
	}
	if plan.candidateParts["xl/drawings/drawing1.xml"] != "drawing" || plan.candidateParts["xl/tables/table1.xml"] != "table" || plan.candidateParts["xl/charts/chart1.xml"] != "chart" {
		t.Fatalf("candidate parts %v", plan.candidateParts)
	}
}

func TestTemplateSheetNameFoldingMatchesTheOptions(t *testing.T) {
	template := tplMustOpen(t, tplFullTemplate(tplFullOptions{}).build(t), TemplateOptions{Sheet: "DATA", Area: TableArea("SALES")})
	if got := template.Areas(); len(got) != 1 || got[0].Sheet != "Data" {
		t.Fatalf("areas %+v", got)
	}
}

func TestTemplateFormatErrors(t *testing.T) {
	_, err := tplOpen(t, []byte("a,b\n1,2\n"), TemplateOptions{})
	tplExpectReadError(t, err, CodeUnsupported, "not a workbook")
	_, err = tplOpen(t, []byte("<html><body><table><tr><td>1</td></tr></table></body></html>"), TemplateOptions{})
	tplExpectReadError(t, err, CodeUnsupported, "not an .xlsx or .xltx file", "html")
	_, err = tplOpen(t, bytes.Repeat([]byte("x"), 100), TemplateOptions{})
	if err == nil {
		t.Fatal("opened")
	}
}

func TestTemplateSourceLimitDefaultsAndOverrides(t *testing.T) {
	data := tplOneSheet(`<row r="5">`+tplInline("A5", "{{a}}")+`</row>`, tplSheetOptions{}).build(t)
	_, err := tplOpen(t, data, TemplateOptions{}, WithMaxSourceBytes(100))
	tplExpectReadError(t, err, CodeLimit, "MaxSourceBytes")
}

func TestTemplateStrictOpenXMLIsRefused(t *testing.T) {
	source := tplOneSheet(`<row r="5">`+tplInline("A5", "{{a}}")+`</row>`, tplSheetOptions{})
	source.rootType = "http://purl.oclc.org/ooxml/officeDocument/relationships/officeDocument"
	_, err := tplOpen(t, source.build(t), TemplateOptions{})
	tplExpectReadError(t, err, CodeUnsupported, "Strict Open XML")
}

func asTemplate(err error, target **TemplateError) bool {
	for err != nil {
		if failure, ok := err.(*TemplateError); ok {
			*target = failure
			return true
		}
		unwrapper, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = unwrapper.Unwrap()
	}
	return false
}

func TestTemplateOpenFromPathAndStream(t *testing.T) {
	data := tplTwoAreaTemplate(t)
	path := filepath.Join(t.TempDir(), "template.xlsx")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	fromPath, err := OpenTemplate(path, TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(fromPath.Areas()) != 2 {
		t.Fatalf("areas %+v", fromPath.Areas())
	}
	if err := fromPath.Close(); err != nil {
		t.Fatal(err)
	}
	if err := fromPath.Close(); err != nil {
		t.Fatal(err)
	}

	temp := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temp)
	}
	fromStream, err := OpenTemplateStream(bytes.NewReader(data), TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(temp); len(left) != 1 {
		t.Fatalf("%d temporary files while open", len(left))
	}
	if len(fromStream.Areas()) != 2 {
		t.Fatalf("areas %+v", fromStream.Areas())
	}
	if err := fromStream.Close(); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(temp); len(left) != 0 {
		t.Fatalf("%d temporary files after Close", len(left))
	}
}

func TestTemplateStreamRemovesTheTemporaryFileOnEveryError(t *testing.T) {
	temp := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temp)
	}
	data := tplTwoAreaTemplate(t)
	if _, err := OpenTemplateStream(bytes.NewReader(data), TemplateOptions{}, WithMaxSourceBytes(100)); err == nil {
		t.Fatal("a stream over the limit opened")
	}
	if _, err := OpenTemplateStream(bytes.NewReader(tplNoMarkers()), TemplateOptions{}); err == nil {
		t.Fatal("a template without an area opened")
	}
	if _, err := OpenTemplateStream(strings.NewReader("not a zip"), TemplateOptions{}); err == nil {
		t.Fatal("garbage opened")
	}
	if left, _ := os.ReadDir(temp); len(left) != 0 {
		t.Fatalf("%d temporary files after the errors", len(left))
	}
}

func TestTemplateStreamIsBoundedByTheSourceLimit(t *testing.T) {
	temp := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temp)
	}
	endless := &countingReader{}
	_, err := OpenTemplateStream(endless, TemplateOptions{}, WithMaxSourceBytes(1000))
	tplExpectReadError(t, err, CodeLimit, "MaxSourceBytes")
	if endless.count > 1001+65536 {
		t.Fatalf("read %d bytes of an endless stream", endless.count)
	}
}

type countingReader struct{ count int64 }

func (r *countingReader) Read(buffer []byte) (int, error) {
	for index := range buffer {
		buffer[index] = 'x'
	}
	r.count += int64(len(buffer))
	return len(buffer), nil
}

func TestTemplateOpenPathErrors(t *testing.T) {
	_, err := OpenTemplate(filepath.Join(t.TempDir(), "missing.xlsx"), TemplateOptions{})
	tplExpectReadError(t, err, CodeIO)
	_, err = OpenTemplate(t.TempDir(), TemplateOptions{})
	tplExpectReadError(t, err, CodeIO, "is not a file")
	_, err = OpenTemplate("x.xlsx", TemplateOptions{}, WithMaxSourceBytes(-1))
	if err == nil {
		t.Fatal("negative limit accepted")
	}
}

func TestTemplateAreasAndMarkersAreSafeForManyReaders(t *testing.T) {
	template := tplMustOpen(t, tplTwoAreaTemplate(t), TemplateOptions{})
	var group sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for round := 0; round < 100; round++ {
				if len(template.Areas()) != 2 || len(template.Markers()) != 4 {
					t.Error("wrong areas or markers")
					return
				}
			}
		}()
	}
	group.Wait()
}

func TestTemplateParseRangeAndCellText(t *testing.T) {
	good := map[string]rangeBounds{
		"A1":         {1, 1, 1, 1},
		"$B$2":       {2, 2, 2, 2},
		"C3:A1":      {1, 1, 3, 3},
		"a5:b6":      {1, 5, 2, 6},
		"XFD1048576": {16384, 1048576, 16384, 1048576},
	}
	for text, want := range good {
		got, ok := parseRangeText(text)
		if !ok || got != want {
			t.Errorf("%s: %+v %v", text, got, ok)
		}
	}
	for _, text := range []string{"", "A", "1", "A:A", "1:1", "A1:", "A1:B", "XFE1", "A1048577", "A12345678", "ABCD1", "A1 ", "A1:B2:C3"} {
		if _, ok := parseRangeText(text); ok {
			t.Errorf("%q parsed", text)
		}
	}
	if column, row, ok := parseCellPosition("AB12"); !ok || column != 28 || row != 12 {
		t.Errorf("AB12: %d %d %v", column, row, ok)
	}
	for _, text := range []string{"", "A", "12", "A0", "A1048577", "XFE1", "A1B", "ABCD1", "$A$1"} {
		if _, _, ok := parseCellPosition(text); ok {
			t.Errorf("%q parsed as a cell", text)
		}
	}
}

func TestTemplateSharedFormulaTableEvictsAfterTheLastRow(t *testing.T) {
	table := newSharedFormulaTable(1<<20, "Data")
	if err := table.register(0, 5, 2, "A5*2", "B5:B6", true); err != nil {
		t.Fatal(err)
	}
	text, found, err := table.expand(0, 6, 2)
	if err != nil || !found || text != "A6*2" {
		t.Fatalf("expand %q %v %v", text, found, err)
	}
	table.advance(8)
	if _, found, _ := table.expand(0, 8, 2); found {
		t.Fatal("the master is still in the table")
	}
	limited := newSharedFormulaTable(5, "Data")
	if err := limited.register(0, 1, 1, "A1+A2+A3", "", false); err != nil {
		t.Fatal(err)
	}
	_, _, err = limited.expand(0, 2, 1)
	tplExpectReadError(t, err, CodeLimit, "expand to more than 5 characters")
}

func TestTemplateFormulaTextScanUsesTheMover(t *testing.T) {
	scan := &formulaTextScan{names: map[string]struct{}{"f": {}}, mover: stubMover{}, owner: -1, where: "xl/charts/chart1.xml", sheetKeys: []string{"data"}}
	xml := `<root><f>Data!A1</f><f></f><f>B2</f></root>`
	if err := newXMLScanner(scan, "x").scan(strings.NewReader(xml)); err != nil {
		t.Fatal(err)
	}
	if !scan.affected || !scan.mentions {
		t.Fatalf("affected %v mentions %v", scan.affected, scan.mentions)
	}
}

type stubMover struct{}

func (stubMover) move(text string, _ int, _ string) (string, error) {
	return text + "+1", nil
}

func TestTemplateRefuseCommentsBelow(t *testing.T) {
	if err := refuseCommentsBelow("xl/comments1.xml", "A4", 5, "Data"); err != nil {
		t.Fatal(err)
	}
	if err := refuseCommentsBelow("xl/comments1.xml", "not a cell", 5, "Data"); err != nil {
		t.Fatal(err)
	}
	tplExpectTemplateError(t, refuseCommentsBelow("xl/comments1.xml", "A5", 5, "Data"), TemplateUnsupportedFeature, `"Data"`, "comment in A5", "area row 5", "xl/comments1.xml")
}

func TestTemplateActiveContentCutInsideASurrogatePairKeepsTheHighHalf(t *testing.T) {
	target := "https://example.com/" + strings.Repeat("a", 59) + "\U0001F600tail"
	data := tplActiveCase(map[string]string{
		"xl/drawings/_rels/drawing1.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/oleLink" Target="` + target + `" TargetMode="External"/>`),
	}, nil, "")
	_, err := tplOpen(t, data, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateActiveContent, "(a link to https://example.com/"+strings.Repeat("a", 59)+"\uFFFD)")
	if got := truncateUTF16Lossy("ab\U0001F600", 3); got != "ab\uFFFD" {
		t.Fatalf("cut %q", got)
	}
	if got := truncateUTF16Lossy("ab\U0001F600", 4); got != "ab\U0001F600" {
		t.Fatalf("cut %q", got)
	}
}
