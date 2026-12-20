package xlsx

import "testing"

const (
	xdrNS         = "http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing"
	anchorSheetRt = `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `" xmlns:xdr="` + xdrNS + `" xmlns:x14="http://schemas.microsoft.com/office/spreadsheetml/2009/9/main" xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"><sheetData>`
	anchorFrom    = `<anchor moveWithCells="1"><from><xdr:col>1</xdr:col><xdr:colOff>38100</xdr:colOff><xdr:row>2</xdr:row><xdr:rowOff>0</xdr:rowOff></from><to><xdr:col>3</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>4</xdr:row><xdr:rowOff>0</xdr:rowOff></to></anchor>`
	controlsTail  = `</sheetData><controls><mc:AlternateContent><mc:Choice Requires="x14"><control shapeId="1025" r:id="rId3" name="Button 1"><controlPr defaultSize="0" print="0">` + anchorFrom + `</controlPr></control></mc:Choice></mc:AlternateContent></controls></worksheet>`
	oleTail       = `</sheetData><oleObjects><mc:AlternateContent><mc:Choice Requires="x14"><oleObject progId="x" shapeId="1"><objectPr>` + anchorFrom + `</objectPr></oleObject></mc:Choice></mc:AlternateContent></oleObjects></worksheet>`
)

func anchorPackage(tail string, macro bool) tplPackage {
	options := tplFullOptions{extraParts: map[string]string{"xl/worksheets/sheet1.xml": anchorSheetRt + tplAreaRow("") + tail}}
	if macro {
		options.extraParts["xl/activeX/activeX1.xml"] = `<?xml version="1.0"?><ocx/>`
	}
	return tplFullTemplate(options)
}

func TestAnAnchorRowAfterTheSheetDataIsNotASheetRow(t *testing.T) {
	tplExpectFullOpenError(t, anchorPackage(controlsTail, true), TemplateActiveContent)
	tplExpectFullOpenError(t, anchorPackage(oleTail, true), TemplateActiveContent)
	tplExpectFullOpenError(t, anchorPackage(controlsTail, false), TemplateUnsupportedFeature, "an object (controls) such as an OLE object or a form control")
	tplExpectFullOpenError(t, anchorPackage(oleTail, false), TemplateUnsupportedFeature, "an object (oleObjects) such as an OLE object or a form control")
}

func TestARowOfTheMainNamespaceAfterTheSheetDataIsRefused(t *testing.T) {
	rowText := malformedPart + " has a row after the end of the sheet data"
	for label, tail := range map[string]string{
		"main row":                        `</sheetData><row r="9"/></worksheet>`,
		"prefixed row":                    `</sheetData><x:row xmlns:x="` + tplMainNS + `" r="9"/></worksheet>`,
		"row with the main default":       `</sheetData><row xmlns="` + tplMainNS + `" r="9"/></worksheet>`,
		"xdr bound to the main namespace": `</sheetData><xdr:row xmlns:xdr="` + tplMainNS + `">3</xdr:row></worksheet>`,
		"anchor row then a main row":      `</sheetData><extLst><anchor><xdr:row>3</xdr:row></anchor></extLst><row r="9"/></worksheet>`,
	} {
		t.Run(label, func(t *testing.T) {
			_, err := tplOpen(t, anchorPackage(tail, false).build(t), tplFullOpen)
			expectBadXML2(t, err, rowText)
		})
	}
	for label, tail := range map[string]string{
		"row of another namespace": `</sheetData><row xmlns="urn:other" r="9"/></worksheet>`,
		"xdr row":                  `</sheetData><xdr:row>3</xdr:row></worksheet>`,
		"prefixed other row":       `</sheetData><o:row xmlns:o="urn:other"/></worksheet>`,
		"row inside an element of another namespace": `</sheetData><foo xmlns="urn:o"><row/></foo></worksheet>`,
	} {
		t.Run("opens "+label, func(t *testing.T) {
			if _, err := tplOpen(t, anchorPackage(tail, false).build(t), tplFullOpen); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func expectBadXML2(t *testing.T, err error, message string) {
	t.Helper()
	tplExpectReadError(t, err, CodeBadXML, message)
}
