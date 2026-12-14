package xlsx

import (
	"testing"
	"time"
)

func TestWorkbookPrInTheExtensionListKeepsTheFirst1904Setting(t *testing.T) {
	const main = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	workbook := `<?xml version="1.0"?><workbook xmlns="` + main + `" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:x15="urn:x15"><workbookPr date1904="1"/>` +
		`<sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets><extLst><ext uri="{1}"><x15:workbookPr chartTrackingRefBase="1"/></ext></extLst></workbook>`
	styles := `<styleSheet xmlns="` + main + `"><cellXfs count="2"><xf numFmtId="0"/><xf numFmtId="14"/></cellXfs></styleSheet>`
	file := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1" s="1"><v>0</v></c></row>`), buildOptions{styles: styles, workbook: workbook})
	rows := collectRows(t, file, ReadOptions{Location: time.UTC})
	if moment, _ := rows[0].Values[0].AsTime(); !moment.Equal(time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("got %v", moment)
	}
}

func TestSecondWorkbookPrWithoutTheAttributeKeeps1900(t *testing.T) {
	const main = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	workbook := `<?xml version="1.0"?><workbook xmlns="` + main + `" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:x15="urn:x15"><workbookPr/>` +
		`<sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets><extLst><ext uri="{1}"><x15:workbookPr chartTrackingRefBase="1"/></ext></extLst></workbook>`
	styles := `<styleSheet xmlns="` + main + `"><cellXfs count="2"><xf numFmtId="0"/><xf numFmtId="14"/></cellXfs></styleSheet>`
	file := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1" s="1"><v>1</v></c></row>`), buildOptions{styles: styles, workbook: workbook})
	rows := collectRows(t, file, ReadOptions{Location: time.UTC})
	if moment, _ := rows[0].Values[0].AsTime(); !moment.Equal(time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("got %v", moment)
	}
}
