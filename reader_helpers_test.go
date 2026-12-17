package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	mainNamespace    = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	relNamespace     = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	packageNamespace = "http://schemas.openxmlformats.org/package/2006/relationships"
)

type buildOptions struct {
	sharedStrings string
	styles        string
	date1904      bool
	stored        bool
	workbook      string
	omitParts     []string
	relationships string
	extraParts    [][2]string
}

func testSheet(rows string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="` + mainNamespace + `"><sheetData>` + rows + `</sheetData></worksheet>`
}

func testSharedStrings(texts []string) string {
	var items strings.Builder
	for _, text := range texts {
		items.WriteString("<si><t>" + text + "</t></si>")
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><sst xmlns="%s" count="%d" uniqueCount="%d">%s</sst>`, mainNamespace, len(texts), len(texts), items.String())
}

func buildTestXLSX(t testing.TB, sheet string, options buildOptions) []byte {
	t.Helper()
	relationships := `<Relationship Id="rId1" Type="` + relNamespace + `/worksheet" Target="worksheets/sheet1.xml"/>`
	date1904 := ""
	if options.date1904 {
		date1904 = `<workbookPr date1904="1"/>`
	}
	workbookXML := `<?xml version="1.0"?><workbook xmlns="` + mainNamespace + `" xmlns:r="` + relNamespace + `">` + date1904 + `<sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`
	if options.workbook != "" {
		workbookXML = options.workbook
	}
	parts := [][2]string{
		{"[Content_Types].xml", `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0"?><Relationships xmlns="` + packageNamespace + `"><Relationship Id="rId1" Type="` + relNamespace + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", workbookXML},
		{"xl/worksheets/sheet1.xml", sheet},
	}
	if options.sharedStrings != "" {
		relationships += `<Relationship Id="rId2" Type="` + relNamespace + `/sharedStrings" Target="sharedStrings.xml"/>`
		parts = append(parts, [2]string{"xl/sharedStrings.xml", options.sharedStrings})
	}
	if options.styles != "" {
		relationships += `<Relationship Id="rId3" Type="` + relNamespace + `/styles" Target="styles.xml"/>`
		parts = append(parts, [2]string{"xl/styles.xml", options.styles})
	}
	relationships += options.relationships
	parts = append(parts, options.extraParts...)
	parts = append(parts, [2]string{"xl/_rels/workbook.xml.rels", `<?xml version="1.0"?><Relationships xmlns="` + packageNamespace + `">` + relationships + `</Relationships>`})
	for _, omitted := range options.omitParts {
		for index, part := range parts {
			if part[0] == omitted {
				parts = append(parts[:index], parts[index+1:]...)
				break
			}
		}
	}
	return zipTestParts(t, parts, options.stored)
}

func zipTestParts(t testing.TB, parts [][2]string, stored bool) []byte {
	t.Helper()
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	method := zip.Deflate
	if stored {
		method = zip.Store
	}
	for _, part := range parts {
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: part[0], Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(part[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func patchCentralEntry(t testing.TB, file []byte, part string, offset, width int, value uint32) []byte {
	t.Helper()
	copied := append([]byte(nil), file...)
	for index := 0; index+46 < len(copied); index++ {
		if binary.LittleEndian.Uint32(copied[index:]) != centralSignature {
			continue
		}
		nameLength := int(binary.LittleEndian.Uint16(copied[index+28:]))
		if string(copied[index+46:index+46+nameLength]) != part {
			continue
		}
		if width == 2 {
			binary.LittleEndian.PutUint16(copied[index+offset:], uint16(value))
		} else {
			binary.LittleEndian.PutUint32(copied[index+offset:], value)
		}
		return copied
	}
	t.Fatalf("%s is not in the central directory", part)
	return nil
}

func openTestWorkbook(t testing.TB, file []byte) *Workbook {
	t.Helper()
	workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { workbook.Close() })
	return workbook
}

func collectRows(t testing.TB, file []byte, options ReadOptions) []ReadRow {
	t.Helper()
	workbook := openTestWorkbook(t, file)
	var rows []ReadRow
	for row, err := range workbook.Rows(options) {
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	return rows
}

func readFailure(t testing.TB, file []byte, options ReadOptions) *ReadError {
	t.Helper()
	workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)))
	if err == nil {
		defer workbook.Close()
		for _, rowErr := range workbook.Rows(options) {
			if rowErr != nil {
				err = rowErr
				break
			}
		}
	}
	var failure *ReadError
	if !errors.As(err, &failure) {
		t.Fatalf("expected a ReadError, got %v", err)
	}
	return failure
}

func temporaryXLSX(t testing.TB, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file.xlsx")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func expectValues(t testing.TB, got []Value, want ...any) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d values %v, want %d values %v", len(got), textsOf(got), len(want), want)
	}
	for index, actual := range textsOf(got) {
		expected := want[index]
		if moment, isTime := expected.(time.Time); isTime {
			gotMoment, ok := actual.(time.Time)
			if !ok || !gotMoment.Equal(moment) {
				t.Errorf("value %d: got %v, want %v", index, actual, expected)
			}
			continue
		}
		if actual != expected {
			t.Errorf("value %d: got %#v, want %#v", index, actual, expected)
		}
	}
}

func textsOf(values []Value) []any {
	result := make([]any, len(values))
	for index, value := range values {
		switch value.Kind() {
		case ValueEmpty:
			result[index] = nil
		case ValueText:
			result[index], _ = value.AsText()
		case ValueNumber:
			result[index], _ = value.AsNumber()
		case ValueBoolean:
			result[index], _ = value.AsBool()
		case ValueDate:
			moment, _ := value.AsTime()
			result[index] = moment
		}
	}
	return result
}
