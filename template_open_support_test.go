package xlsx

import (
	"archive/zip"
	"bytes"
	"errors"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const (
	tplMainNS    = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	tplRelNS     = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	tplPackageNS = "http://schemas.openxmlformats.org/package/2006/relationships"
	tplCT        = "application/vnd.openxmlformats-officedocument"
	tplWorksheet = tplCT + ".spreadsheetml.worksheet+xml"
	tplStyles    = `<?xml version="1.0"?><styleSheet xmlns="` + tplMainNS + `"><fonts count="1"><font><sz val="11"/><name val="Calibri"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="3"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="14" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"><alignment horizontal="center"/></xf></cellXfs></styleSheet>`
)

type tplPackage struct {
	parts     map[string]string
	overrides map[string]string
	mainType  string
	rootExtra string
	rootType  string
	deflate   bool
}

func (p tplPackage) build(t testing.TB) []byte {
	if t != nil {
		t.Helper()
	}
	mainType := p.mainType
	if mainType == "" {
		mainType = tplCT + ".spreadsheetml.sheet.main+xml"
	}
	overrideKeys := make([]string, 0, len(p.overrides))
	for key := range p.overrides {
		overrideKeys = append(overrideKeys, key)
	}
	sort.Strings(overrideKeys)
	rootType := p.rootType
	if rootType == "" {
		rootType = tplRelNS + "/officeDocument"
	}
	var overrideText strings.Builder
	overrideText.WriteString(`<Override PartName="/xl/workbook.xml" ContentType="` + mainType + `"/>`)
	for _, key := range overrideKeys {
		overrideText.WriteString(`<Override PartName="/` + key + `" ContentType="` + p.overrides[key] + `"/>`)
	}
	overrides := overrideText.String()
	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` + overrides + `</Types>`,
		"_rels/.rels":         `<?xml version="1.0"?><Relationships xmlns="` + tplPackageNS + `"><Relationship Id="rId1" Type="` + rootType + `" Target="xl/workbook.xml"/>` + p.rootExtra + `</Relationships>`,
	}
	for name, text := range p.parts {
		files[name] = text
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, name := range names {
		entry, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: p.method()})
		if err != nil {
			panic(err)
		}
		if _, err := entry.Write([]byte(files[name])); err != nil {
			panic(err)
		}
	}
	if err := writer.Close(); err != nil {
		panic(err)
	}
	return buffer.Bytes()
}

func (p tplPackage) method() uint16 {
	if p.deflate {
		return zip.Deflate
	}
	return zip.Store
}

func tplRels(extra string) string {
	return `<?xml version="1.0"?><Relationships xmlns="` + tplPackageNS + `">` + extra + `</Relationships>`
}

func tplInline(reference, text string, style ...int) string {
	index := "0"
	if len(style) > 0 {
		index = strconv.Itoa(style[0])
	}
	return `<c r="` + reference + `" s="` + index + `" t="inlineStr"><is><t>` + text + `</t></is></c>`
}

type tplSheetOptions struct {
	tail          string
	workbookExtra string
	parts         map[string]string
	overrides     map[string]string
	sheetRels     string
	head          string
	rootExtra     string
}

func tplOneSheet(rows string, options tplSheetOptions) tplPackage {
	parts := map[string]string{
		"xl/workbook.xml":            `<?xml version="1.0"?><workbook xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets>` + options.workbookExtra + `<calcPr calcId="1"/></workbook>`,
		"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/>`),
		"xl/worksheets/sheet1.xml":   `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `">` + options.head + `<sheetData>` + rows + `</sheetData>` + options.tail + `</worksheet>`,
	}
	for name, text := range options.parts {
		parts[name] = text
	}
	if options.sheetRels != "" {
		parts["xl/worksheets/_rels/sheet1.xml.rels"] = tplRels(options.sheetRels)
	}
	overrides := map[string]string{"xl/worksheets/sheet1.xml": tplWorksheet}
	for name, kind := range options.overrides {
		overrides[name] = kind
	}
	return tplPackage{parts: parts, overrides: overrides, rootExtra: options.rootExtra}
}

func tplTwoSheets(first, second, firstTail, secondTail string) tplPackage {
	return tplPackage{
		overrides: map[string]string{"xl/worksheets/sheet1.xml": tplWorksheet, "xl/worksheets/sheet2.xml": tplWorksheet},
		parts: map[string]string{
			"xl/workbook.xml":            `<?xml version="1.0"?><workbook xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheets><sheet name="One" sheetId="1" r:id="rId1"/><sheet name="Two" sheetId="2" r:id="rId2"/></sheets><calcPr calcId="1"/></workbook>`,
			"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet2.xml"/>`),
			"xl/worksheets/sheet1.xml":   `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheetData>` + first + `</sheetData>` + firstTail + `</worksheet>`,
			"xl/worksheets/sheet2.xml":   `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheetData>` + second + `</sheetData>` + secondTail + `</worksheet>`,
		},
	}
}

func tplAnchor(row, id int) string {
	return `<xdr:twoCellAnchor><xdr:from><xdr:col>5</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>` + strconv.Itoa(row) + `</xdr:row><xdr:rowOff>0</xdr:rowOff></xdr:from><xdr:to><xdr:col>9</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>` + strconv.Itoa(row+3) + `</xdr:row><xdr:rowOff>0</xdr:rowOff></xdr:to><xdr:graphicFrame macro=""><xdr:nvGraphicFramePr><xdr:cNvPr id="` + strconv.Itoa(id) + `" name="Chart ` + strconv.Itoa(id) + `"/><xdr:cNvGraphicFramePr/></xdr:nvGraphicFramePr><xdr:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/></xdr:xfrm><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" r:id="rId1"/></a:graphicData></a:graphic></xdr:graphicFrame><xdr:clientData/></xdr:twoCellAnchor>`
}

type tplFullOptions struct {
	mainType       string
	sheet1Rows     string
	sheet1Tail     string
	extraParts     map[string]string
	extraOverrides map[string]string
	sheet1Rels     string
	sheet2         string
}

func tplFullTemplate(options tplFullOptions) tplPackage {
	rows := options.sheet1Rows
	if rows == "" {
		rows = `<row r="1">` + tplInline("A1", "Report") + `</row>` +
			`<row r="2" ht="20" customHeight="1">` + tplInline("A2", "Customer: {{customer}}") + tplInline("C2", "{{customer}}") + `</row>` +
			`<row r="4">` + tplInline("A4", "Date") + tplInline("B4", "Item") + tplInline("C4", "Qty") + tplInline("D4", "Double") + `</row>` +
			`<row r="5" ht="18" customHeight="1">` + tplInline("A5", "{{date}}", 1) + tplInline("B5", "{{item}}") + tplInline("C5", "{{qty}}") + `<c r="D5" s="2"><f>C5*2</f></c><c r="E5"><v>7</v></c></row>` +
			`<row r="6">` + tplInline("A6", "Total") + `<c r="C6"><f>SUM(C5:C5)</f></c><c r="D6"><f>$C$6+C6</f></c></row>`
	}
	tail := options.sheet1Tail
	if tail == "" {
		tail = `</sheetData><mergeCells count="2"><mergeCell ref="A1:C1"/><mergeCell ref="A6:B6"/></mergeCells>` +
			`<conditionalFormatting sqref="A5:C5"><cfRule type="expression" dxfId="0" priority="1"><formula>$C5&gt;$C$6</formula></cfRule></conditionalFormatting>` +
			`<dataValidations count="1"><dataValidation type="whole" sqref="C5"><formula1>0</formula1></dataValidation></dataValidations>` +
			`<drawing r:id="rId1"/><tableParts count="1"><tablePart r:id="rId2"/></tableParts></worksheet>`
	}
	sheet2 := options.sheet2
	if sheet2 == "" {
		sheet2 = `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData><row r="1"><c r="A1"><f>Data!C6*2</f></c><c r="B1"><f>SUM(Data!C5:C5)</f></c><c r="C1"><f>Data!C3</f></c></row></sheetData></worksheet>`
	}
	sheet1Rels := options.sheet1Rels
	if sheet1Rels == "" {
		sheet1Rels = `<Relationship Id="rId1" Type="` + tplRelNS + `/drawing" Target="../drawings/drawing1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/table" Target="../tables/table1.xml"/>`
	}
	table := `<?xml version="1.0"?><table xmlns="` + tplMainNS + `" id="1" name="Sales" displayName="Sales" ref="A4:C5"><autoFilter ref="A4:C5"/><tableColumns count="3"><tableColumn id="1" name="date"/><tableColumn id="2" name="item"/><tableColumn id="3" name="qty"/></tableColumns></table>`
	chart := `<?xml version="1.0"?><c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart><c:plotArea><c:barChart><c:ser><c:val><c:numRef><c:f>Data!$C$5:$C$5</c:f><c:numCache><c:ptCount val="1"/><c:pt idx="0"><c:v>1</c:v></c:pt></c:numCache></c:numRef></c:val></c:ser><c:ser><c:val><c:numRef><c:f>Data!$C$1:$C$3</c:f><c:numCache><c:ptCount val="1"/></c:numCache></c:numRef></c:val></c:ser></c:barChart></c:plotArea></c:chart></c:chartSpace>`
	drawing := `<?xml version="1.0"?><xdr:wsDr xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="` + tplRelNS + `">` + tplAnchor(0, 2) + tplAnchor(7, 3) + `</xdr:wsDr>`
	overrides := map[string]string{
		"xl/worksheets/sheet1.xml": tplWorksheet,
		"xl/worksheets/sheet2.xml": tplWorksheet,
		"xl/styles.xml":            tplCT + ".spreadsheetml.styles+xml",
		"xl/tables/table1.xml":     tplCT + ".spreadsheetml.table+xml",
		"xl/charts/chart1.xml":     tplCT + ".drawingml.chart+xml",
		"xl/drawings/drawing1.xml": tplCT + ".drawing+xml",
		"xl/calcChain.xml":         tplCT + ".spreadsheetml.calcChain+xml",
	}
	for name, kind := range options.extraOverrides {
		overrides[name] = kind
	}
	parts := map[string]string{
		"xl/workbook.xml":                     `<?xml version="1.0"?><workbook xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/><sheet name="Summary" sheetId="2" r:id="rId2"/></sheets><definedNames><definedName name="Total">Data!$C$6</definedName><definedName name="_xlnm.Print_Area" localSheetId="0">Data!$A$1:$C$6</definedName><definedName name="Header">Data!$A$1:$D$4</definedName></definedNames><calcPr calcId="191029"/></workbook>`,
		"xl/_rels/workbook.xml.rels":          tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet2.xml"/><Relationship Id="rId3" Type="` + tplRelNS + `/styles" Target="styles.xml"/><Relationship Id="rId4" Type="` + tplRelNS + `/calcChain" Target="calcChain.xml"/>`),
		"xl/worksheets/sheet1.xml":            `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><dimension ref="A1:D6"/><sheetData>` + rows + tail,
		"xl/worksheets/sheet2.xml":            sheet2,
		"xl/worksheets/_rels/sheet1.xml.rels": tplRels(sheet1Rels),
		"xl/styles.xml":                       tplStyles,
		"xl/tables/table1.xml":                table,
		"xl/charts/chart1.xml":                chart,
		"xl/drawings/drawing1.xml":            drawing,
		"xl/drawings/_rels/drawing1.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/chart" Target="../charts/chart1.xml"/>`),
		"xl/calcChain.xml":                    `<?xml version="1.0"?><calcChain xmlns="` + tplMainNS + `"><c r="D5" i="1"/></calcChain>`,
		"docProps/app.xml":                    `<?xml version="1.0"?><Properties/>`,
	}
	for name, text := range options.extraParts {
		parts[name] = text
	}
	return tplPackage{parts: parts, overrides: overrides, mainType: options.mainType}
}

func tplOpen(t testing.TB, data []byte, options TemplateOptions, open ...OpenOption) (*Template, error) {
	t.Helper()
	return OpenTemplateReader(bytes.NewReader(data), int64(len(data)), options, open...)
}

func tplMustOpen(t testing.TB, data []byte, options TemplateOptions, open ...OpenOption) *Template {
	t.Helper()
	template, err := tplOpen(t, data, options, open...)
	if err != nil {
		t.Fatalf("open failed: %v", err)
	}
	t.Cleanup(func() { template.Close() })
	return template
}

func tplExpectTemplateError(t testing.TB, err error, code TemplateErrorCode, parts ...string) {
	t.Helper()
	var failure *TemplateError
	if !errors.As(err, &failure) {
		t.Fatalf("want TemplateError %s, got %v", code, err)
	}
	if failure.Code != code {
		t.Fatalf("code %s, want %s: %s", failure.Code, code, failure.Message)
	}
	for _, part := range parts {
		if !strings.Contains(failure.Message, part) {
			t.Fatalf("%q is not in: %s", part, failure.Message)
		}
	}
}

func tplExpectReadError(t testing.TB, err error, code ReadErrorCode, parts ...string) {
	t.Helper()
	var failure *ReadError
	if !errors.As(err, &failure) {
		t.Fatalf("want ReadError %s, got %v", code, err)
	}
	if failure.Code != code {
		t.Fatalf("code %s, want %s: %s", failure.Code, code, failure.Message)
	}
	for _, part := range parts {
		if !strings.Contains(failure.Message, part) {
			t.Fatalf("%q is not in: %s", part, failure.Message)
		}
	}
}

func tplMarkerKeys(template *Template) []string {
	var keys []string
	for _, marker := range template.Markers() {
		keys = append(keys, marker.Key)
	}
	return keys
}
