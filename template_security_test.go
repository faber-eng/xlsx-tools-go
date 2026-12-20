package xlsx

import (
	"fmt"
	"strings"
	"testing"
)

func securityBase(options tplSheetOptions) tplPackage {
	return tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, options)
}

func TestSecurityCaseVariantVBAProjectPartIsMacros(t *testing.T) {
	source := securityBase(tplSheetOptions{parts: map[string]string{"XL/VBAPROJECT.BIN": "binary"}}).build(t)
	_, err := tplOpen(t, source, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateMacros)
}

func TestSecurityCaseVariantActiveFolderIsActiveContent(t *testing.T) {
	source := securityBase(tplSheetOptions{parts: map[string]string{"XL/EXTERNALLINKS/externalLink1.xml": "<externalLink/>"}}).build(t)
	_, err := tplOpen(t, source, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateActiveContent, "XL/EXTERNALLINKS/externalLink1.xml")
}

func TestSecurityVBAProjectContentTypeWithoutAPartIsActiveContent(t *testing.T) {
	source := securityBase(tplSheetOptions{overrides: map[string]string{"xl/vbaProject.bin": "application/vnd.ms-office.vbaProject"}}).build(t)
	_, err := tplOpen(t, source, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateActiveContent, "xl/vbaproject.bin")
}

func TestSecurityVBAProjectRelationshipWithoutAPartIsActiveContent(t *testing.T) {
	source := securityBase(tplSheetOptions{parts: map[string]string{
		"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId9" Type="http://schemas.microsoft.com/office/2006/relationships/vbaProject" Target="vbaProject.bin"/>`),
	}}).build(t)
	_, err := tplOpen(t, source, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateActiveContent, "xl/_rels/workbook.xml.rels (vbaProject)")
}

func TestSecurityUpperCaseContentTypeIsActiveContent(t *testing.T) {
	source := securityBase(tplSheetOptions{overrides: map[string]string{"xl/externalLinks/externalLink1.xml": strings.ToUpper(tplCT + ".spreadsheetml.externalLink+xml")}}).build(t)
	_, err := tplOpen(t, source, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateActiveContent, "xl/externallinks/externallink1.xml")
}

func TestSecurityMoreActivePartsThanTheOverflowLimitListOnlyTheLimit(t *testing.T) {
	overrides := map[string]string{}
	for index := 0; index < 1500; index++ {
		overrides[fmt.Sprintf("xl/externalLinks/externalLink%d.xml", index)] = tplCT + ".spreadsheetml.externalLink+xml"
	}
	source := securityBase(tplSheetOptions{overrides: overrides}).build(t)
	_, err := tplOpen(t, source, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateActiveContent, " and 1000 more.")
}

func TestSecurityMoreTableOwnersThanTheLimitIsALimitError(t *testing.T) {
	const perSheet = 7500
	parts := map[string]string{}
	overrides := map[string]string{}
	var sheets, workbookRels strings.Builder
	for sheet := 1; sheet <= 3; sheet++ {
		fmt.Fprintf(&sheets, `<sheet name="S%d" sheetId="%d" r:id="rId%d"/>`, sheet, sheet, sheet)
		fmt.Fprintf(&workbookRels, `<Relationship Id="rId%d" Type="%s/worksheet" Target="worksheets/sheet%d.xml"/>`, sheet, tplRelNS, sheet)
		parts[fmt.Sprintf("xl/worksheets/sheet%d.xml", sheet)] = `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData><row r="5">` + tplInline("A5", "{{x}}") + `</row></sheetData></worksheet>`
		overrides[fmt.Sprintf("xl/worksheets/sheet%d.xml", sheet)] = tplWorksheet
		var rels strings.Builder
		for index := 0; index < perSheet; index++ {
			fmt.Fprintf(&rels, `<Relationship Id="r%d" Type="%s/table" Target="../tables/t%d_%d.xml"/>`, index, tplRelNS, sheet, index)
		}
		parts[fmt.Sprintf("xl/worksheets/_rels/sheet%d.xml.rels", sheet)] = tplRels(rels.String())
	}
	parts["xl/workbook.xml"] = `<?xml version="1.0"?><workbook xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheets>` + sheets.String() + `</sheets></workbook>`
	parts["xl/_rels/workbook.xml.rels"] = tplRels(workbookRels.String())
	source := tplPackage{parts: parts, overrides: overrides}.build(t)
	_, err := tplOpen(t, source, TemplateOptions{Area: TableArea("Sales")})
	tplExpectReadError(t, err, CodeLimit, "The workbook has more than 20000 table relationships")
}

func TestSecurityMixedCaseWorkbookTargetStillFindsTheMacroType(t *testing.T) {
	package_ := securityBase(tplSheetOptions{})
	package_.mainType = "application/vnd.ms-excel.sheet.macroEnabled.main+xml"
	source := tplEdited(t, package_.build(t), map[string][][2]string{
		"_rels/.rels": {{`Target="xl/workbook.xml"`, `Target="xl/WorkBook.xml"`}},
	})
	_, err := tplOpen(t, source, TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateMacros)
}
