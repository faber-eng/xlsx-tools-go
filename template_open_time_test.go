package xlsx

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func inlineRunsPackage(t testing.TB, after string, runs ...string) []byte {
	t.Helper()
	sheet := `<worksheet xmlns="` + tplMainNS + `"><sheetData><row r="1"><c r="A1" t="inlineStr"><is>` + strings.Join(runs, "") + `</is></c></row>` + after + `</sheetData></worksheet>`
	return tplPackage{
		parts: map[string]string{
			"xl/workbook.xml":            `<?xml version="1.0"?><workbook xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`,
			"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/styles" Target="styles.xml"/>`),
			"xl/styles.xml":              tplStyles,
			"xl/worksheets/sheet1.xml":   sheet,
		},
		overrides: map[string]string{"xl/worksheets/sheet1.xml": tplWorksheet, "xl/styles.xml": tplCT + ".spreadsheetml.styles+xml"},
	}.build(t)
}

func TestTheTimeToOpenATemplateGrowsWithItsSize(t *testing.T) {
	source := inlineRunsPackage(t, `<row r="2">`+tplInline("A2", "{{n}}")+`</row>`, strings.Repeat("<r><t>a</t></r>", 200000))
	start := processCPUTime()
	template, err := OpenTemplateReader(bytes.NewReader(source), int64(len(source)), TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer template.Close()
	if elapsed := processCPUTime() - start; elapsed > 5*time.Second {
		t.Errorf("the open took %s", elapsed)
	}
	if markers := template.Markers(); len(markers) != 1 || markers[0].Key != "n" {
		t.Errorf("markers %v", markers)
	}
}

func TestAMarkerInRunsHasTheLimitOfAKey(t *testing.T) {
	for _, letter := range []string{"k", "\u20ac"} {
		longest := strings.Repeat(letter, maxKeyChars)
		for key, isMarker := range map[string]bool{longest: true, longest + letter: false} {
			source := inlineRunsPackage(t, "", "<r><t>{{</t></r>", "<r><t>"+key+"</t></r>", "<r><t>}}</t></r>")
			template, err := OpenTemplateReader(bytes.NewReader(source), int64(len(source)), TemplateOptions{})
			if !isMarker {
				if err == nil || !strings.Contains(err.Error(), "found none") {
					t.Errorf("%d bytes: error %v", len(key), err)
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			if markers := template.Markers(); len(markers) != 1 || markers[0].Key != key {
				t.Errorf("%d bytes: markers %v", len(key), markers)
			}
			template.Close()
		}
	}
}
