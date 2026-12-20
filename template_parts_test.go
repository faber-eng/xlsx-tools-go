package xlsx

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type templatePartsCase struct {
	Values           map[string]any `json:"values"`
	HiddenReferences []string       `json:"hiddenReferences"`
	StyleCalls       []struct {
		Base   int    `json:"base"`
		Format string `json:"format"`
	} `json:"styleCalls"`
	Writes []struct {
		Area  *string `json:"area"`
		Count int     `json:"count"`
	} `json:"writes"`
	templateCaseFile
}

var templatePartsHiddenReferences = map[string][]string{
	"two-areas-r0":                        {"'Data'!$B$5:$B$5", "'Data'!$B$10:$B$10", "'Data'!$B$6"},
	"two-areas-r3":                        {"'Data'!$B$5:$B$5", "'Data'!$B$10:$B$10", "'Data'!$B$6"},
	"two-areas-r1000":                     {"'Data'!$B$5:$B$5", "'Data'!$B$10:$B$10", "'Data'!$B$6"},
	"basic-r0":                            {"'Sales Data'!$E$5:$E$5"},
	"basic-r1":                            {"'Sales Data'!$E$5:$E$5"},
	"basic-r3":                            {"'Sales Data'!$E$5:$E$5"},
	"basic-r1000":                         {"'Sales Data'!$E$5:$E$5"},
	"date-utc-r3":                         {"'Sales Data'!$E$5:$E$5"},
	"prefix-a-root-prefix-merges":         {"'Data'!$B$5:$B$5"},
	"prefix-a-root-prefix-no-merge-cells": {"'Data'!$B$5:$B$5"},
	"prefix-a-root-prefix-objects":        {"'Data'!$B$5:$B$5"},
	"prefix-b-default-and-prefix-merges":  {"'Data'!$B$5:$B$5"},
	"prefix-b-default-and-prefix-objects": {"'Data'!$B$5:$B$5"},
	"prefix-c-sheet-data-rebinds-merges":  {"'Data'!$B$5:$B$5"},
	"prefix-c-sheet-data-rebinds-objects": {"'Data'!$B$5:$B$5"},
	"prefix-d-two-prefixes-merges":        {"'Data'!$B$5:$B$5"},
	"prefix-e-fallback-x-first-merges":    {"'Data'!$B$5:$B$5"},
	"prefix-e-fallback-y-first-merges":    {"'Data'!$B$5:$B$5"},
	"prefix-d-two-prefixes-objects":       {"'Data'!$B$5:$B$5"},
}

func rewriteTemplatePart(t *testing.T, plan *templatePlan, name string, handler *xmlRewriteHandler) []byte {
	t.Helper()
	archive := plan.archive.withBudget(plan.maxUncompressed)
	entry, found := archive.find(name)
	if !found {
		t.Fatalf("part %s is not in the input", name)
	}
	reader, err := archive.open(entry, plan.closed)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var output bytes.Buffer
	if err := rewriteXMLStrict(reader, handler, entry.name, &output); err != nil {
		t.Fatalf("%s: %v", entry.name, err)
	}
	return output.Bytes()
}

func partDifference(got, want []byte) string {
	limit := min(len(got), len(want))
	at := 0
	for at < limit && got[at] == want[at] {
		at++
	}
	from := max(0, at-60)
	return "at byte " + itoa(at) + "\n got: " + string(got[from:min(len(got), at+120)]) + "\nwant: " + string(want[from:min(len(want), at+120)])
}

func itoa(value int) string {
	return jsNumberText(float64(value))
}

func checkTemplatePart(t *testing.T, base, name string, got []byte) {
	t.Helper()
	want, err := os.ReadFile(filepath.Join(base, "parts", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs, %d bytes against %d, %s", name, len(got), len(want), partDifference(got, want))
	}
}

func TestTemplatePartsMatchNpm(t *testing.T) {
	roots := []string{
		filepath.Join("testdata", "conformance", "template"),
		filepath.Join("testdata", "conformance", "template-parts"),
	}
	compared := map[string]int{}
	for _, root := range roots {
		folders, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, folder := range folders {
			base := filepath.Join(root, folder.Name())
			if _, err := os.Stat(filepath.Join(base, "result.json")); err != nil {
				continue
			}
			name := folder.Name()
			t.Run(name, func(t *testing.T) {
				if name == "shared-formula-budget-one-sheet" {
					t.Skip("TestTemplateConformance covers this case: it needs 500 hidden names")
				}
				var info templatePartsCase
				readTemplateJSON(t, filepath.Join(base, "case.json"), &info)
				input, err := os.ReadFile(filepath.Join(base, "input.xlsx"))
				if err != nil {
					t.Fatal(err)
				}
				template, err := OpenTemplateReader(bytes.NewReader(input), int64(len(input)), templateOptionsOfCase(info.templateCaseFile), templateOpenOptionsOfCase(info.templateCaseFile)...)
				if err != nil {
					t.Fatal(err)
				}
				defer template.Close()
				choices, err := deriveAreas(template.base, info.Values)
				if err != nil {
					t.Fatal(err)
				}
				plan, err := analyzeAreas(template.base, choices)
				if err != nil {
					t.Fatal(err)
				}
				references := make([]planArea, len(plan.areas))
				for index, area := range plan.areas {
					references[index] = planArea{sheetIndex: area.sheetIndex, row: area.row}
				}
				set := newPlanSet(references, plan.sheets, newHiddenNames(plan.firstHiddenName))
				hidden := info.HiddenReferences
				if len(hidden) == 0 {
					hidden = templatePartsHiddenReferences[name]
				}
				for _, reference := range hidden {
					if _, err := set.names.nameFor(reference); err != nil {
						t.Fatal(err)
					}
				}
				anyExtra := false
				for index := range plan.areas {
					extra := 0
					for _, write := range info.Writes {
						if (write.Area == nil && index == 0) || (write.Area != nil && *write.Area == plan.areas[index].name) {
							extra = max(write.Count, 1) - 1
						}
					}
					set.setExtra(index, extra)
					anyExtra = anyExtra || extra > 0
				}

				checkTemplatePart(t, base, plan.contentTypesPart, rewriteTemplatePart(t, plan, plan.contentTypesPart, contentTypesFix(plan)))
				checkTemplatePart(t, base, plan.workbookRelsPart, rewriteTemplatePart(t, plan, plan.workbookRelsPart, workbookRelationshipsFix()))
				checkTemplatePart(t, base, plan.workbookPart, rewriteTemplatePart(t, plan, plan.workbookPart, workbookFix(set, plan.workbookPart)))
				compared["content types"]++
				compared["workbook relationships"]++
				compared["workbook"]++

				if len(info.StyleCalls) > 0 {
					deriver := newStyleDeriver(plan.styles)
					for _, call := range info.StyleCalls {
						if _, err := deriver.styleFor(call.Base, call.Format, true); err != nil {
							t.Fatal(err)
						}
					}
					handler := stylesFix(deriver.formats, deriver.xfs, plan.styles.hasNumberFormats)
					checkTemplatePart(t, base, plan.styles.part, rewriteTemplatePart(t, plan, plan.styles.part, handler))
					compared["styles"]++
				}

				areaSheetKeys := make([]string, 0, len(plan.areaSheets))
				for _, sheet := range plan.areaSheets {
					areaSheetKeys = append(areaSheetKeys, sheet.name)
				}
				areaSheetKeys = sheetMentionKeys(areaSheetKeys)
				for key, kind := range plan.candidateParts {
					entry, found := plan.archive.find(key)
					if !found || kind == "sheet" {
						continue
					}
					if !anyExtra && kind != "chart" {
						continue
					}
					var handler *xmlRewriteHandler
					switch kind {
					case "table":
						owner, owned := plan.partOwners[key]
						if !owned {
							owner = -1
						}
						handler, err = tableFix(set, owner, entry.name)
					case "chart":
						handler = chartFix(set, entry.name, areaSheetKeys)
					case "drawing":
						handler, err = drawingFix(set, plan.partOwners[key])
					}
					if err != nil {
						t.Fatal(err)
					}
					checkTemplatePart(t, base, entry.name, rewriteTemplatePart(t, plan, entry.name, handler))
					compared[kind]++
				}
			})
		}
	}
	for _, kind := range []string{"content types", "workbook relationships", "workbook", "styles", "table", "chart", "drawing"} {
		if compared[kind] == 0 {
			t.Errorf("no case compared a %s part", kind)
		}
	}
}

func partsSet(extra int) *planSet {
	set := newPlanSet([]planArea{{sheetIndex: 0, row: 5}}, []templateSheetPlan{{name: "Data", index: 0}}, newHiddenNames(1))
	set.setExtra(0, extra)
	return set
}

func runPartHandler(xml string, handler *xmlRewriteHandler) (string, error) {
	var output bytes.Buffer
	err := rewriteXML(strings.NewReader(xml), handler, "test.xml", &output)
	return output.String(), err
}

func TestTemplateTableFixRefusesATableBelowTheLastRow(t *testing.T) {
	set := partsSet(100)
	handler, err := tableFix(set, 0, "xl/tables/table1.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, err = runPartHandler(`<table ref="A1048570:B1048575"/>`, handler)
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeLimit || !strings.Contains(failure.Message, "The table in xl/tables/table1.xml lies below the last row") {
		t.Fatalf("got %v", err)
	}
}

func TestTemplateTableFixDropsAFilterBelowTheLastRow(t *testing.T) {
	set := partsSet(100)
	handler, err := tableFix(set, 0, "xl/tables/table1.xml")
	if err != nil {
		t.Fatal(err)
	}
	got, err := runPartHandler(`<table ref="A1:B4"><sortState ref="A1048570:A1048571"><sortCondition ref="A1048570:A1048571"/></sortState><autoFilter ref="A1:B4"/></table>`, handler)
	if err != nil {
		t.Fatal(err)
	}
	if got != `<table ref="A1:B4"><autoFilter ref="A1:B4"/></table>` {
		t.Fatalf("got %s", got)
	}
}

func TestTemplateFormulaLimitInAPart(t *testing.T) {
	set := partsSet(2)
	move := partFormulaMover(set, -1, "xl/charts/chart1.xml", maxNameFormulaChars)
	if _, err := move(strings.Repeat("A", maxNameFormulaChars)); err != nil {
		t.Fatal(err)
	}
	_, err := move(strings.Repeat("A", maxNameFormulaChars+1))
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeLimit || failure.Message != "A formula in xl/charts/chart1.xml is longer than 8192 characters" {
		t.Fatalf("got %v", err)
	}
}

func TestTemplateDerivedXfKeepsChildrenAndEscapes(t *testing.T) {
	raw := &rawXf{
		attributes: []rawXfAttribute{{"numFmtId", "0"}, {"note", `a<&"b`}, {"applyNumberFormat", "0"}},
		children:   []byte(`<alignment horizontal="center"/>`),
	}
	want := `<xf numFmtId="170" note="a&lt;&amp;&quot;b" applyNumberFormat="1"><alignment horizontal="center"/></xf>`
	if got := derivedXfXML(raw, 170); got != want {
		t.Fatalf("got %s", got)
	}
	bare := &rawXf{attributes: []rawXfAttribute{{"fontId", "1"}}}
	if got := derivedXfXML(bare, 165); got != `<xf fontId="1" numFmtId="165" applyNumberFormat="1"/>` {
		t.Fatalf("got %s", got)
	}
}

func TestTemplateStyleDeriverLimit(t *testing.T) {
	plan := &templateStylesPlan{cellXfCount: maxTemplateCellXfs, maxNumberFormat: 163, rawXf: map[int]*rawXf{0: {}}}
	deriver := newStyleDeriver(plan)
	if _, err := deriver.derive(0, "yyyy-mm-dd"); !errors.Is(err, errTemplateStyleLimit) {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(errTemplateStyleLimit.Error(), "65490 different cell styles") {
		t.Fatal(errTemplateStyleLimit)
	}
}

func TestTemplateStyleDeriverReusesIndexesAndFormats(t *testing.T) {
	plan := &templateStylesPlan{cellXfCount: 3, maxNumberFormat: 170, rawXf: map[int]*rawXf{0: {}, 2: {}}}
	deriver := newStyleDeriver(plan)
	first, _ := deriver.derive(0, "a")
	second, _ := deriver.derive(2, "a")
	third, _ := deriver.derive(0, "b")
	again, _ := deriver.derive(0, "a")
	missing, _ := deriver.derive(9, "a")
	if first != 3 || second != 4 || third != 5 || again != 3 || missing != 9 {
		t.Fatalf("got %d %d %d %d %d", first, second, third, again, missing)
	}
	if len(deriver.formats) != 2 || deriver.formats[0].id != 171 || deriver.formats[1].id != 172 {
		t.Fatalf("formats %+v", deriver.formats)
	}
	if index, _ := deriver.styleFor(0, "yyyy", true); index != 0 {
		t.Fatalf("a format that is not a date format changed the style: %d", index)
	}
	if index, _ := deriver.styleFor(0, defaultDateFormat, false); index != 0 {
		t.Fatalf("a value that is not a number changed the style: %d", index)
	}
}
