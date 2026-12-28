package xlsx

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const limitStopRows = 100000

type limitStopCase struct {
	label    string
	part     string
	parts    map[string]string
	options  []OpenOption
	template bool
}

func limitStopArchive(t testing.TB, parts map[string]string) []byte {
	t.Helper()
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	for _, name := range []string{"mimetype", "[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/sharedStrings.xml", damageSheetPart, "content.xml", "META-INF/manifest.xml"} {
		content, found := parts[name]
		if !found {
			continue
		}
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func limitStopWorkbook(firstRow, sharedStrings string) map[string]string {
	parts := map[string]string{
		"_rels/.rels":                tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/officeDocument" Target="xl/workbook.xml"/>`),
		"xl/workbook.xml":            `<?xml version="1.0"?><workbook xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/sharedStrings" Target="sharedStrings.xml"/>`),
		"xl/sharedStrings.xml":       sharedStrings,
		"[Content_Types].xml": `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
			`<Override PartName="/xl/sharedStrings.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml"/>` +
			`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`,
	}
	parts[damageSheetPart] = damageSheetXML(false, limitStopRows)
	if firstRow != "" {
		row := `<row r="1">` + tplInline("A1", "{{m}}") + `</row>`
		parts[damageSheetPart] = strings.Replace(parts[damageSheetPart], row, firstRow, 1)
	}
	return parts
}

func limitStopODS(name, firstText string) map[string]string {
	row := `<table:table-row><table:table-cell office:value-type="float" office:value="1"/></table:table-row>`
	rows := `<table:table-row><table:table-cell><text:p>` + firstText + `</text:p></table:table-cell></table:table-row>` + strings.Repeat(row, limitStopRows)
	return map[string]string{
		"mimetype":    testODSType,
		"content.xml": odsTestContent(odsTestTable(name, rows, ""), ""),
	}
}

func limitStopCases() []limitStopCase {
	long := strings.Repeat("x", 1048577)
	noStrings := `<?xml version="1.0"?><sst xmlns="` + tplMainNS + `"/>`
	manyStrings := `<?xml version="1.0"?><sst xmlns="` + tplMainNS + `"><si><t>` + long + `</t></si>` + strings.Repeat(`<si><t>`+strings.Repeat("y", 100)+`</t></si>`, limitStopRows) + `</sst>`
	longRow := `<row r="1">` + tplInline("A1", long) + `</row>`
	return []limitStopCase{
		{label: "WithMaxCells", part: damageSheetPart, parts: limitStopWorkbook("", noStrings), options: []OpenOption{WithMaxCells(3)}},
		{label: "WithMaxTextBytes", part: damageSheetPart, parts: limitStopWorkbook("", noStrings), options: []OpenOption{WithMaxTextBytes(10)}},
		{label: "a long text in a sheet", part: damageSheetPart, parts: limitStopWorkbook(longRow, noStrings)},
		{label: "a long text in the shared strings", part: "xl/sharedStrings.xml", parts: limitStopWorkbook(`<row r="1"><c r="A1" t="s"><v>0</v></c></row>`, manyStrings)},
		{label: "a long text in a template", part: damageSheetPart, parts: limitStopWorkbook(longRow, noStrings), template: true},
		{label: "a long sheet name in an .ods file", part: "content.xml", parts: limitStopODS(strings.Repeat("x", 100000), "a")},
	}
}

func limitStopRead(source *countingSource, options []OpenOption) error {
	workbook, err := OpenWorkbookReader(source, int64(len(source.data)), options...)
	if err != nil {
		return err
	}
	defer workbook.Close()
	return limitStopRowsError(workbook)
}

func limitStopRowsError(workbook *Workbook) error {
	for _, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			return err
		}
	}
	return nil
}

func TestALimitStopsTheReadOfAnEntryAtOnce(t *testing.T) {
	for _, item := range limitStopCases() {
		good := limitStopArchive(t, item.parts)
		for _, data := range [][]byte{good, damageEntry(t, good, item.part, damageChange{crc: true})} {
			source := &countingSource{data: data}
			var err error
			if item.template {
				var template *Template
				template, err = OpenTemplateReader(source, int64(len(data)), TemplateOptions{})
				if err == nil {
					template.Close()
				}
			} else {
				err = limitStopRead(source, item.options)
			}
			if code := damageCode(err); code != "LIMIT" {
				t.Errorf("%s: got %s, want LIMIT", item.label, code)
			}
			if size, read := int64(len(item.parts[item.part])), source.read.Load(); read > size/4 {
				t.Errorf("%s: read %d bytes for an entry of %d bytes", item.label, read, size)
			}
		}
	}
}

func TestALimitStopsTheReadOfODSRowsAtOnce(t *testing.T) {
	parts := limitStopODS("Data", strings.Repeat("x", 1048577))
	source := &countingSource{data: limitStopArchive(t, parts)}
	workbook, err := OpenWorkbookReader(source, int64(len(source.data)))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	opened := source.read.Load()
	if code := damageCode(limitStopRowsError(workbook)); code != "LIMIT" {
		t.Errorf("got %s, want LIMIT", code)
	}
	if size, read := int64(len(parts["content.xml"])), source.read.Load()-opened; read > size/4 {
		t.Errorf("read %d bytes for an entry of %d bytes", read, size)
	}
}

func TestAFileCanBeRemovedAfterALimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.xlsx")
	noStrings := `<?xml version="1.0"?><sst xmlns="` + tplMainNS + `"/>`
	if err := os.WriteFile(path, limitStopArchive(t, limitStopWorkbook("", noStrings)), 0o600); err != nil {
		t.Fatal(err)
	}
	workbook, err := OpenWorkbook(path, WithMaxCells(3))
	if err != nil {
		t.Fatal(err)
	}
	if code := damageCode(limitStopRowsError(workbook)); code != "LIMIT" {
		t.Errorf("got %s, want LIMIT", code)
	}
	if err := workbook.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func TestTheLastDatesOf9999InBothDateSystems(t *testing.T) {
	systems := []struct {
		date1904 bool
		epoch    time.Time
		end      float64
	}{
		{false, time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC), 2958466},
		{true, time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC), 2957004},
	}
	zones := []*time.Location{time.UTC, time.FixedZone("east", 14*3600), time.FixedZone("west", -11*3600)}
	for _, system := range systems {
		for _, zone := range zones {
			for _, millisecond := range []int{990, 991, 992, 999} {
				moment := time.Date(9999, 12, 31, 23, 59, 59, millisecond*1e6, time.UTC)
				serial := float64(moment.UnixMilli()-system.epoch.UnixMilli()) / millisecondsPerDay
				got, valid := serialToDate(serial, system.date1904, zone)
				if want := fromUTCParts(moment, zone); !valid || !got.Equal(want) {
					t.Errorf("1904 %v, %s, .%d: got %v %v, want %v", system.date1904, zone, millisecond, got, valid, want)
				}
			}
			for _, serial := range []float64{system.end - 0.4/millisecondsPerDay, system.end, system.end + 1, 2958466, 1e15, 1e300} {
				if got, valid := isoSerialToDate(serial, system.date1904, zone); valid {
					t.Errorf("1904 %v, %s, %v: got the date %v", system.date1904, zone, serial, got)
				}
			}
		}
	}
}

func TestATextOfADateAfter9999StaysTextInEachFileFormat(t *testing.T) {
	texts := []string{"9999-12-31T24:00:00", "9999-12-31T23:30:00-05:00"}
	var html, xml, ods, sheet strings.Builder
	for _, text := range texts {
		html.WriteString("<tr><td>" + text + "</td></tr>")
		xml.WriteString(`<Row><Cell><Data ss:Type="DateTime">` + text + `</Data></Cell></Row>`)
		ods.WriteString(`<table:table-row><table:table-cell office:value-type="date" office:date-value="` + text + `"/></table:table-row>`)
		sheet.WriteString(`<row><c t="d"><v>` + text + `</v></c></row>`)
	}
	files := map[string][]byte{
		"html":          []byte("<table>" + html.String() + "</table>"),
		"SpreadsheetML": []byte(`<?xml version="1.0"?><Workbook xmlns="urn:schemas-microsoft-com:office:spreadsheet" xmlns:ss="urn:schemas-microsoft-com:office:spreadsheet"><Worksheet ss:Name="S"><Table>` + xml.String() + `</Table></Worksheet></Workbook>`),
		"an .ods file":  buildTestODS(t, odsTestTable("Data", ods.String(), ""), odsFile{}),
		"an .xlsx file": buildTestXLSX(t, testSheet(sheet.String()), buildOptions{}),
	}
	for label, file := range files {
		for index, values := range valuesOf(t, file, 0) {
			if got, isText := values[0].AsText(); !isText || got != texts[index] {
				t.Errorf("%s: got %v, want the text %s", label, values[0], texts[index])
			}
		}
	}
}

func TestAnISOTextAfter9999IsNoDate(t *testing.T) {
	for _, text := range []string{"9999-12-31T24:00:00", "9999-12-31T23:30:00-05:00"} {
		if got, valid := parseISODate(text, time.UTC); valid {
			t.Errorf("%s: got the date %v", text, got)
		}
	}
	if _, valid := parseISODate("9999-12-31T23:59:59.999Z", time.UTC); !valid {
		t.Error("the last millisecond of 9999 is not a date")
	}
}
