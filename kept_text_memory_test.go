package xlsx

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	keptTextItems    = 1200
	keptTextPadding  = 65536
	keptTextMaxBytes = 16 << 20
	keptTextMain     = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	keptTextRel      = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	keptTextPackage  = "http://schemas.openxmlformats.org/package/2006/relationships"
	keptTextExcel    = "urn:schemas-microsoft-com:office:spreadsheet"
	keptTextTypes    = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>`
	keptTextSheet    = `<worksheet xmlns="` + keptTextMain + `"><sheetData>`
	keptTextSheetEnd = `</sheetData></worksheet>`
	keptTextRow      = `<Worksheet ss:Name="a"><Table><Row>`
	keptTextRowEnd   = `</Row></Table></Worksheet>`
	keptTextRels     = `<Relationships xmlns="` + keptTextPackage + `"><Relationship Id="rId1" Type="` + keptTextRel + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + keptTextRel + `/sharedStrings" Target="sharedStrings.xml"/><Relationship Id="rId3" Type="` + keptTextRel + `/styles" Target="styles.xml"/>`
)

type keptTextPieces func(io.Writer)

func keptTextOf(index int) string {
	return fmt.Sprintf("A long text value number %d", index)
}

func keptTextInline(value, reference string) string {
	return `<c` + reference + ` t="inlineStr"><is><t>` + value + `</t></is></c>`
}

func keptTextSpread(before string, item func(int) string, after, padding string) keptTextPieces {
	return func(output io.Writer) {
		io.WriteString(output, before)
		for index := range keptTextItems {
			io.WriteString(output, item(index))
			io.WriteString(output, padding)
		}
		io.WriteString(output, after)
	}
}

func keptTextWorkbook(t *testing.T, part string, pieces keptTextPieces) []byte {
	t.Helper()
	plain := map[string]string{
		"[Content_Types].xml":        keptTextTypes + `</Types>`,
		"_rels/.rels":                `<Relationships xmlns="` + keptTextPackage + `"><Relationship Id="rId1" Type="` + keptTextRel + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":            `<workbook xmlns="` + keptTextMain + `" xmlns:r="` + keptTextRel + `"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": keptTextRels + `</Relationships>`,
		"xl/worksheets/sheet1.xml":   keptTextSheet + `<row r="1">` + keptTextInline("{{key}}", "") + `</row>` + keptTextSheetEnd,
		"xl/sharedStrings.xml":       `<sst xmlns="` + keptTextMain + `"><si><t>one shared text value</t></si></sst>`,
		"xl/styles.xml":              `<styleSheet xmlns="` + keptTextMain + `"><cellXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellXfs></styleSheet>`,
	}
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	archive.RegisterCompressor(zip.Deflate, func(target io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(target, flate.BestSpeed)
	})
	for name, content := range plain {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if name == part {
			pieces(entry)
		} else {
			io.WriteString(entry, content)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func keptTextODS(t *testing.T, before string, item func(int) string, after string) []byte {
	t.Helper()
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	archive.RegisterCompressor(zip.Deflate, func(target io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(target, flate.BestSpeed)
	})
	entry, err := archive.Create(odsContentPart)
	if err != nil {
		t.Fatal(err)
	}
	keptTextSpread(`<office:document-content `+testODSDeclarations+`>`+before, item, after+`</office:spreadsheet></office:body></office:document-content>`, strings.Repeat(" ", keptTextPadding))(entry)
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func keptTextLive() int64 {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return int64(stats.HeapAlloc)
}

func keptTextRead(kind string, file []byte) (any, error) {
	source := bytes.NewReader(file)
	if kind == "template" {
		return OpenTemplateReader(source, source.Size(), TemplateOptions{})
	}
	if kind == "fill" {
		template, err := OpenTemplateReader(source, source.Size(), TemplateOptions{})
		if err != nil {
			return nil, err
		}
		writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
		if err != nil {
			return nil, err
		}
		if err := writer.WriteObjects([]map[string]any{{"key": "a"}, {"key": "b"}}); err != nil {
			return nil, err
		}
		_, err = writer.Close()
		return template, err
	}
	workbook, err := OpenWorkbookReader(source, source.Size())
	if err != nil || kind == "open" {
		return workbook, err
	}
	if kind == "objects" {
		for object, err := range workbook.Objects(ReadOptions{}) {
			return []any{workbook, object}, err
		}
	}
	for row, err := range workbook.Rows(ReadOptions{Formulas: kind == "formulas"}) {
		return []any{workbook, row}, err
	}
	return nil, fmt.Errorf("the file has no row")
}

func TestKeptTextDoesNotHoldItsBlock(t *testing.T) {
	padding := strings.Repeat(" ", keptTextPadding)
	sheet := func(before string, item func(int) string, after string) func(*testing.T) []byte {
		return func(t *testing.T) []byte {
			return keptTextWorkbook(t, "xl/worksheets/sheet1.xml", keptTextSpread(keptTextSheet+`<row r="1">`+before, item, after+`</row>`+keptTextSheetEnd, padding))
		}
	}
	part := func(name, before string, item func(int) string, after string) func(*testing.T) []byte {
		return func(t *testing.T) []byte {
			return keptTextWorkbook(t, name, keptTextSpread(before, item, after, padding))
		}
	}
	plain := func(before string, item func(int) string, after, space string) func(*testing.T) []byte {
		return func(*testing.T) []byte {
			var output bytes.Buffer
			keptTextSpread(before, item, after, space)(&output)
			return output.Bytes()
		}
	}
	excel := func(before string, item func(int) string, after, space string) func(*testing.T) []byte {
		return plain(`<?xml version="1.0"?><Workbook xmlns="`+keptTextExcel+`" xmlns:ss="`+keptTextExcel+`">`+before, item, after+`</Workbook>`, space)
	}
	fallingAttributes := func(output io.Writer) {
		wide := strings.Repeat(" ", 900000)
		io.WriteString(output, `<worksheet xmlns="`+keptTextMain+`">`)
		for count := 120; count > 0; count-- {
			io.WriteString(output, `<ext`)
			for index := range count {
				fmt.Fprintf(output, ` a%d="attribute value %d"`, index, 1000+index)
			}
			io.WriteString(output, wide+`></ext>`)
		}
		io.WriteString(output, `<sheetData><row r="1">`+keptTextInline("value", "")+`</row></sheetData></worksheet>`)
	}
	piece := func(index int) string { return `<r><t>` + keptTextOf(index) + `</t></r>` }
	inline := func(index int) string { return keptTextInline(keptTextOf(index), "") }
	marker := keptTextInline("{{key}}", "")
	replaced := strings.Repeat(keptTextInline("a text that goes away", ` r="A1"`), 70)
	cases := []struct {
		name, kind string
		file       func(*testing.T) []byte
	}{
		{"xlsx sheet names", "open", part("xl/workbook.xml", `<workbook xmlns="`+keptTextMain+`" xmlns:r="`+keptTextRel+`"><sheets>`, func(index int) string {
			return fmt.Sprintf(`<sheet name="%s" sheetId="%d" r:id="rId1"/>`, keptTextOf(index), index+1)
		}, `</sheets></workbook>`)},
		{"xlsx relationships", "open", part("xl/_rels/workbook.xml.rels", keptTextRels, func(index int) string {
			return fmt.Sprintf(`<Relationship Id="relationship-id-%d" Type="%s/worksheet" Target="worksheets/sheet-%d.xml"/>`, index, keptTextRel, index)
		}, `</Relationships>`)},
		{"xlsx shared strings", "row", part("xl/sharedStrings.xml", `<sst xmlns="`+keptTextMain+`">`, func(index int) string {
			return `<si><t>` + keptTextOf(index) + `</t></si>`
		}, `</sst>`)},
		{"xlsx one shared string of many pieces", "row", part("xl/sharedStrings.xml", `<sst xmlns="`+keptTextMain+`"><si>`, piece, `</si></sst>`)},
		{"xlsx formula results", "row", sheet("", func(index int) string { return `<c t="str"><v>` + keptTextOf(index) + `</v></c>` }, "")},
		{"xlsx inline strings", "row", sheet("", inline, "")},
		{"xlsx one inline string of many pieces", "row", sheet(`<c t="inlineStr"><is>`, piece, `</is></c>`)},
		{"xlsx cells that later cells replace", "row", sheet("", func(index int) string {
			return replaced + keptTextInline(keptTextOf(index), ` r="`+string(appendColumnName(nil, index+1))+`1"`)
		}, "")},
		{"xlsx formulas", "formulas", sheet("", func(index int) string { return fmt.Sprintf(`<c><f>SUM(Z100000:Z%d)</f><v>1</v></c>`, 200000+index) }, "")},
		{"xlsx elements with fewer and fewer attributes", "row", func(t *testing.T) []byte {
			return keptTextWorkbook(t, "xl/worksheets/sheet1.xml", fallingAttributes)
		}},
		{"xlsx object keys", "objects", sheet("", inline, `</row><row r="2">`+keptTextInline("value", ""))},
		{"SpreadsheetML sheet names", "open", excel("", func(index int) string { return `<Worksheet ss:Name="` + keptTextOf(index) + `"><Table/></Worksheet>` }, "", padding)},
		{"SpreadsheetML styles", "open", excel(`<Styles>`, func(index int) string {
			return fmt.Sprintf(`<Style ss:ID="style-with-long-id-%d" ss:Parent="parent-with-long-id-%d"><NumberFormat ss:Format="Short Date"/></Style>`, index, index)
		}, `</Styles>`+keptTextRow+`<Cell><Data ss:Type="Number">1</Data></Cell>`+keptTextRowEnd, padding)},
		{"SpreadsheetML cells", "row", excel(keptTextRow, func(index int) string { return `<Cell><Data ss:Type="String">` + keptTextOf(index) + `</Data></Cell>` }, keptTextRowEnd, padding)},
		{"SpreadsheetML one cell of many pieces", "row", excel(keptTextRow+`<Cell><Data ss:Type="String">`, keptTextOf, `</Data></Cell>`+keptTextRowEnd, `<!--`+padding+`-->`)},
		{"HTML style classes", "row", plain(`<html><head>`, func(index int) string {
			return fmt.Sprintf(`<style>.a-long-class-name-%d{mso-number-format:"yyyy\\-mm\\-dd"}</style>`, index)
		}, `</head><body><table><tr><td>1</td></tr></table></body></html>`, padding)},
		{"HTML cells", "row", plain(`<html><body><table><tr>`, func(index int) string { return `<td>` + keptTextOf(index) + `</td>` }, `</tr></table></body></html>`, padding)},
		{"HTML one cell of many pieces", "row", plain(`<html><body><table><tr><td>`, func(index int) string { return `<b>` + fmt.Sprintf("a-long-word-without-spaces-%d", index) + `</b>` }, `</td></tr></table></body></html>`, padding)},
		{"template content types", "template", part("[Content_Types].xml", keptTextTypes, func(index int) string {
			return fmt.Sprintf(`<Override PartName="/xl/lowercase/part%d.xml" ContentType="application/x-lowercase-type-%d"/>`, index, index)
		}, `</Types>`)},
		{"template cell styles", "template", part("xl/styles.xml", `<styleSheet xmlns="`+keptTextMain+`"><cellXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0">`, func(index int) string {
			return fmt.Sprintf(`<alignment horizontal="a long value %d"/>`, index)
		}, `</xf></cellXfs></styleSheet>`)},
		{"template shared formulas", "template", sheet(marker, func(index int) string {
			return fmt.Sprintf(`<c><f t="shared" si="%d" ref="A1">SUM(1,2,3,4,%d)</f><v>1</v></c>`, index, 200000+index)
		}, "")},
		{"template fill that drops most of the text", "fill", func(t *testing.T) []byte {
			return keptTextWorkbook(t, "xl/worksheets/sheet1.xml", keptTextSpread(keptTextSheet+`<row r="1">`+marker+`</row><row r="2">`, func(index int) string {
				return fmt.Sprintf(`<c t="str"><f>SUM(1,2,3,4,%d)</f><v>%s</v></c>`, 200000+index, padding)
			}, `</row>`+keptTextSheetEnd, ""))
		}},
		{"template markers", "template", sheet("", func(index int) string { return keptTextInline(fmt.Sprintf("{{a_long_key_name_%d}}", index), "") }, "")},
		{"template cells", "template", sheet(marker, inline, "")},
		{"template formulas", "template", sheet(marker, func(index int) string { return fmt.Sprintf(`<c><f>SUM(1,2,3,4,%d)</f><v>1</v></c>`, 200000+index) }, "")},
		{"template one cell of many pieces", "template", sheet(marker+`<c t="inlineStr"><is>`, piece, `</is></c>`)},
	}
	ods := func(before string, item func(int) string, after string) func(*testing.T) []byte {
		return func(t *testing.T) []byte { return keptTextODS(t, before, item, after) }
	}
	const odsBody = `<office:body><office:spreadsheet>`
	const odsStart = odsBody + `<table:table table:name="A"><table:table-row>`
	const odsEnd = `</table:table-row></table:table>`
	cases = append(cases, []struct {
		name, kind string
		file       func(*testing.T) []byte
	}{
		{"ods cells", "row", ods(odsStart, func(index int) string {
			return `<table:table-cell><text:p>` + keptTextOf(index) + `</text:p></table:table-cell>`
		}, odsEnd)},
		{"ods string values and dates that stay text", "row", ods(odsStart, func(index int) string {
			if index%2 == 0 {
				return `<table:table-cell office:value-type="string" office:string-value="` + keptTextOf(index) + `"/>`
			}
			return `<table:table-cell office:value-type="date" office:date-value="` + keptTextOf(index) + `"/>`
		}, odsEnd)},
		{"ods one cell of many pieces", "row", ods(odsStart+`<table:table-cell><text:p>`, func(index int) string {
			return fmt.Sprintf("<text:span>a-long-word-without-spaces-%d</text:span>\n", index)
		}, `</text:p></table:table-cell>`+odsEnd)},
		{"ods sheet names", "open", ods(odsBody, func(index int) string { return `<table:table table:name="` + keptTextOf(index) + `"/>` }, "")},
		{"ods hidden styles", "open", ods(`<office:automatic-styles>`, func(index int) string {
			return `<style:style style:name="` + keptTextOf(index) + `" style:family="table"><style:table-properties table:display="false"/></style:style>`
		}, `</office:automatic-styles>`+odsBody)},
	}...)
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			file := item.file(t)
			before := keptTextLive()
			stop, stopped := make(chan struct{}), make(chan int64)
			go func() {
				peak := int64(0)
				for {
					select {
					case <-stop:
						stopped <- peak
						return
					case <-time.After(5 * time.Millisecond):
						peak = max(peak, keptTextLive()-before)
					}
				}
			}()
			kept, err := keptTextRead(item.kind, file)
			after := keptTextLive() - before
			close(stop)
			peak := <-stopped
			if err != nil {
				t.Fatal(err)
			}
			runtime.KeepAlive(kept)
			runtime.KeepAlive(file)
			t.Logf("kept %.1f MB, peak %.1f MB", float64(after)/(1<<20), float64(peak)/(1<<20))
			if after > keptTextMaxBytes || peak > keptTextMaxBytes {
				t.Errorf("the reader keeps %d bytes, and %d bytes at the peak", after, peak)
			}
		})
	}
}
