package xlsx

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const noDataRowText = "has no data row. The library repeats the first data row. Fix: add one data row to the table."

func TestTemplateTableRowCountsOutsideTheSheetAreNoArea(t *testing.T) {
	source := tplFullTemplate(tplFullOptions{}).build(t)
	cases := []struct{ label, header, totals string }{
		{"huge header count", "9223372036854774784", "0"},
		{"huge totals count", "1", "9223372036854774784"},
		{"header count past the sheet", "1048577", "0"},
		{"totals count past the sheet", "1", "1048577"},
		{"fraction", "1.5", "0"},
		{"text", "many", "0"},
		{"negative header count", "-4", "0"},
		{"exponent past the sheet", "1e30", "0"},
	}
	for _, item := range cases {
		t.Run(item.label, func(t *testing.T) {
			edited := tplEdited(t, source, map[string][][2]string{
				"xl/tables/table1.xml": {{`ref="A4:C5"`, `ref="A2000:C2001" headerRowCount="` + item.header + `" totalsRowCount="` + item.totals + `"`}},
			})
			template, err := tplOpen(t, edited, TemplateOptions{Area: TableArea("Sales")})
			if err == nil {
				areas := template.Areas()
				template.Close()
				t.Fatalf("the template opened with the row %d", areas[0].Row)
			}
			tplExpectTemplateError(t, err, TemplateNoArea, "The table Sales "+noDataRowText)
		})
	}
}

func TestTemplateTableRowCountsInsideTheSheetKeepTheArea(t *testing.T) {
	source := tplFullTemplate(tplFullOptions{}).build(t)
	edited := tplEdited(t, source, map[string][][2]string{
		"xl/tables/table1.xml": {{`ref="A4:C5"`, `ref="A2000:C2003" headerRowCount="2" totalsRowCount="1"`}},
	})
	template := tplMustOpen(t, edited, TemplateOptions{Area: TableArea("Sales")})
	if row := template.Areas()[0].Row; row != 2002 {
		t.Fatalf("row %d, want 2002", row)
	}
}

func TestTemplateOpenStreamAndWorkbookStreamAcceptTheLargestSourceLimit(t *testing.T) {
	source := tplFullTemplate(tplFullOptions{}).build(t)
	template, err := OpenTemplateStream(bytes.NewReader(source), TemplateOptions{}, WithMaxSourceBytes(math.MaxInt64))
	if err != nil {
		t.Fatalf("template: %v", err)
	}
	template.Close()
	workbook, err := OpenWorkbookStream(bytes.NewReader(source), WithMaxSourceBytes(math.MaxInt64))
	if err != nil {
		t.Fatalf("workbook: %v", err)
	}
	workbook.Close()
}

func TestSourceReadLimitStaysBelowOverflow(t *testing.T) {
	cases := []struct{ limit, want int64 }{{0, 1}, {10, 11}, {math.MaxInt64 - 1, math.MaxInt64}, {math.MaxInt64, math.MaxInt64}}
	for _, item := range cases {
		if got := (openLimits{maxSource: item.limit}).sourceReadLimit(); got != item.want {
			t.Errorf("limit %d: got %d, want %d", item.limit, got, item.want)
		}
	}
}

func cjkText(count int) string {
	return strings.Repeat("\u6f22", count)
}

func TestSheetNameOf400CJKCharactersOpensInTheReaderAndTheTemplate(t *testing.T) {
	name := cjkText(400)
	source := tplEdited(t, tplFullTemplate(tplFullOptions{}).build(t), map[string][][2]string{
		"xl/workbook.xml": {{`<sheet name="Summary"`, `<sheet name="` + name + `"`}},
	})
	workbook, err := OpenWorkbookReader(bytes.NewReader(source), int64(len(source)))
	if err != nil {
		t.Fatalf("reader: %v", err)
	}
	sheets := workbook.Sheets()
	workbook.Close()
	if len(sheets) != 2 || sheets[1].Name != name {
		t.Fatalf("sheets %+v", sheets)
	}
	tplMustOpen(t, source, TemplateOptions{})
}

func TestSheetNameOf1025UnitsIsALimitErrorInTheReaderAndTheTemplate(t *testing.T) {
	source := tplEdited(t, tplFullTemplate(tplFullOptions{}).build(t), map[string][][2]string{
		"xl/workbook.xml": {{`<sheet name="Summary"`, `<sheet name="` + strings.Repeat("a", 1025) + `"`}},
	})
	_, err := OpenWorkbookReader(bytes.NewReader(source), int64(len(source)))
	tplExpectReadError(t, err, CodeLimit, "A sheet name is longer than 1024 characters")
	_, err = tplOpen(t, source, TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "A sheet name is longer than 1024 characters")
	astral := strings.Repeat("\U0001F600", 513)
	source = tplEdited(t, tplFullTemplate(tplFullOptions{}).build(t), map[string][][2]string{
		"xl/workbook.xml": {{`<sheet name="Summary"`, `<sheet name="` + astral + `"`}},
	})
	_, err = OpenWorkbookReader(bytes.NewReader(source), int64(len(source)))
	tplExpectReadError(t, err, CodeLimit, "A sheet name is longer than 1024 characters")
}

func TestHyperlinkTargetOf1500CJKCharactersOpens(t *testing.T) {
	target := cjkText(1500)
	source := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{
		tail:      `<hyperlinks><hyperlink ref="A1" r:id="rId1"/></hyperlinks>`,
		sheetRels: `<Relationship Id="rId1" Type="` + tplRelNS + `/hyperlink" Target="` + target + `" TargetMode="External"/>`,
	}).build(t)
	template := tplMustOpen(t, source, TemplateOptions{})
	_ = template
	tplFill(t, source, tplItemsFor("x", 2), nil, TemplateOptions{})
}

func TestImageTargetOfCidAnd1400CJKCharactersIsActiveContent(t *testing.T) {
	target := "cid:" + cjkText(1400)
	source := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{
		parts: map[string]string{
			"xl/drawings/_rels/drawing1.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/image" Target="` + target + `" TargetMode="External"/>`),
		},
	}).build(t)
	_, err := tplOpen(t, source, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateActiveContent, "xl/drawings/_rels/drawing1.xml.rels (a link to cid:"+cjkText(76)+")")
}

func TestTokenOfMoreThanAMillionCharactersFailsWithTheCharactersWord(t *testing.T) {
	huge := strings.Repeat("x", 2*1048576)
	source := tplEdited(t, tplFullTemplate(tplFullOptions{}).build(t), map[string][][2]string{
		"xl/workbook.xml": {{`<sheet name="Summary"`, `<sheet name="` + huge + `"`}},
	})
	_, err := tplOpen(t, source, TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "a tag, a text or a comment longer than 1048576 characters")
}

func TestTemplateCellAreaWithoutACellNamesTheEmptyCell(t *testing.T) {
	source := tplFullTemplate(tplFullOptions{}).build(t)
	for _, area := range []TemplateAreaRef{CellArea("Data", ""), CellArea("", "")} {
		_, err := tplOpen(t, source, TemplateOptions{Area: area})
		tplExpectTemplateError(t, err, TemplateNoArea, `The area cell "" is not a cell reference such as A5.`)
	}
}

func TestTemplateMessagesNameTheGoAPI(t *testing.T) {
	_, err := tplOpen(t, tplOneSheet(`<row r="1">`+tplInline("A1", "Title")+`</row>`, tplSheetOptions{}).build(t), TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateNoArea,
		`TemplateOptions{Area: xlsx.TableArea("Sales")} or TemplateOptions{Area: xlsx.CellArea("Data", "A5")}`,
		"is in TemplateWriterOptions.Values is")
	for _, text := range []string{"createWriter", "{ area:", "openTemplate", "allowActiveContent: true"} {
		if err != nil && strings.Contains(err.Error(), text) {
			t.Errorf("%q is in: %v", text, err)
		}
	}
	external := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{
		parts: map[string]string{"xl/externalLinks/externalLink1.xml": "<externalLink/>"},
	}).build(t)
	_, err = tplOpen(t, external, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateActiveContent, "set TemplateOptions.AllowActiveContent to true in OpenTemplate, OpenTemplateReader or OpenTemplateStream.")
}

func TestTemplateMissingTablePastTwentyNamesKeepsTheCount(t *testing.T) {
	parts := map[string]string{}
	overrides := map[string]string{}
	var relationships strings.Builder
	for index := 0; index < 25; index++ {
		part := fmt.Sprintf("xl/tables/table%d.xml", index)
		parts[part] = fmt.Sprintf(`<?xml version="1.0"?><table xmlns="%s" id="%d" name="T%d" displayName="T%d" ref="A1:B2"><tableColumns count="1"><tableColumn id="1" name="a"/></tableColumns></table>`, tplMainNS, index+1, index, index)
		overrides[part] = tplCT + ".spreadsheetml.table+xml"
		fmt.Fprintf(&relationships, `<Relationship Id="t%d" Type="%s/table" Target="../tables/table%d.xml"/>`, index, tplRelNS, index)
	}
	source := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{parts: parts, overrides: overrides, sheetRels: relationships.String()}).build(t)
	_, err := tplOpen(t, source, TemplateOptions{Area: TableArea("Nope")})
	names := make([]string, 0, 25)
	for index := 0; index < 25; index++ {
		names = append(names, fmt.Sprintf("T%d", index))
	}
	sort.Strings(names)
	names = names[:20]
	tplExpectTemplateError(t, err, TemplateNoArea, "The tables are: "+strings.Join(names, ", ")+" and 5 more.")
}

func TestTemplateCloseReturnsTheErrorOfRemovingTheTemporaryFile(t *testing.T) {
	template := tplMustOpen(t, tplFullTemplate(tplFullOptions{}).build(t), TemplateOptions{})
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "inside"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	handle, err := os.Open(folder)
	if err != nil {
		t.Fatal(err)
	}
	template.file = handle
	template.temporary = true
	if err := template.Close(); err == nil {
		t.Fatal("Close returned no error")
	}
}
