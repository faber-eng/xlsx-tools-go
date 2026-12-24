package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf16"
)

const (
	testODSType         = "application/vnd.oasis.opendocument.spreadsheet"
	testODF             = "urn:oasis:names:tc:opendocument:xmlns"
	testODSDeclarations = `xmlns:office="` + testODF + `:office:1.0" xmlns:style="` + testODF + `:style:1.0" xmlns:table="` + testODF + `:table:1.0" xmlns:text="` + testODF + `:text:1.0" ` +
		`xmlns:draw="` + testODF + `:drawing:1.0" xmlns:calcext="urn:org:documentfoundation:names:experimental:calc:xmlns:calcext:1.0"`
)

type odsFile struct {
	mimetype   string
	noMimetype bool
	manifest   string
	noManifest bool
	content    string
	setContent bool
	noContent  bool
	stored     bool
	extra      map[string]string
}

func odsTestContent(tables, styles string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><office:document-content ` + testODSDeclarations + ` office:version="1.3">` +
		`<office:automatic-styles>` + styles + `</office:automatic-styles><office:body><office:spreadsheet>` + tables + `</office:spreadsheet></office:body></office:document-content>`
}

func odsTestTable(name, rows, attributes string) string {
	return `<table:table table:name="` + name + `"` + attributes + `>` + rows + `</table:table>`
}

func buildTestODS(t *testing.T, tables string, options odsFile) []byte {
	t.Helper()
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	add := func(name, content string, method uint16) {
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if !options.noMimetype {
		mimetype := options.mimetype
		if mimetype == "" {
			mimetype = testODSType
		}
		add("mimetype", mimetype, zip.Store)
	}
	if !options.noContent {
		content := options.content
		if content == "" && !options.setContent {
			content = odsTestContent(tables, "")
		}
		method := zip.Deflate
		if options.stored {
			method = zip.Store
		}
		add("content.xml", content, method)
	}
	if !options.noManifest {
		manifest := options.manifest
		if manifest == "" {
			manifest = `<?xml version="1.0"?><manifest:manifest xmlns:manifest="` + testODF + `:manifest:1.0"><manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/></manifest:manifest>`
		}
		add("META-INF/manifest.xml", manifest, zip.Deflate)
	}
	for name, content := range options.extra {
		add(name, content, zip.Deflate)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func testODSIndex(t *testing.T, file []byte, budget int64) (*odsContent, error) {
	t.Helper()
	archive, err := openZipArchive(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	if budget >= 0 {
		archive.budget = &inflateBudget{limit: budget}
		archive.budget.remaining.Store(budget)
	}
	closed := &atomic.Bool{}
	entry, found, err := findODSContent(archive, closed)
	if err != nil || !found {
		return nil, err
	}
	content, err := readODSIndex(archive, entry, closed)
	if err != nil {
		return nil, err
	}
	return &content, nil
}

func odsSheetsOf(t *testing.T, file []byte) []string {
	t.Helper()
	content, err := testODSIndex(t, file, -1)
	if err != nil || content == nil {
		t.Fatalf("got %v, %v", content, err)
	}
	names := []string{}
	for _, sheet := range content.sheets {
		if sheet.state == SheetVisible {
			names = append(names, sheet.name)
		} else {
			names = append(names, fmt.Sprintf("%s (%s)", sheet.name, sheet.state))
		}
	}
	return names
}

func wantODSSheets(t *testing.T, file []byte, want ...string) {
	t.Helper()
	if got := odsSheetsOf(t, file); !reflect.DeepEqual(got, append([]string{}, want...)) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func refusedODS(t *testing.T, file []byte, code ReadErrorCode, pattern string) {
	t.Helper()
	_, err := testODSIndex(t, file, -1)
	wantReadFailure(t, pattern, err, code, pattern)
}

func notODS(t *testing.T, file []byte) {
	t.Helper()
	if content, err := testODSIndex(t, file, -1); content != nil || err != nil {
		t.Errorf("got %v, %v, want no .ods", content, err)
	}
}

func TestTheMediaTypeAndThePartsDecideTheFormat(t *testing.T) {
	tables := odsTestTable("A", "", "")
	files := []odsFile{
		{},
		{mimetype: "\ufeff " + strings.ToUpper(testODSType) + "\r\n"},
		{mimetype: testODSType + "-template"},
		{mimetype: "application/x-vnd.oasis.opendocument.spreadsheet"},
		{noMimetype: true, noManifest: true},
		{mimetype: strings.Repeat("x", 1025)},
		{stored: true},
	}
	for _, file := range files {
		wantODSSheets(t, buildTestODS(t, tables, file), "A")
	}
}

func TestAnXlsxFileIsNotOpenDocument(t *testing.T) {
	parts := map[string]string{"_rels/.rels": "<Relationships/>", "xl/workbook.xml": "<workbook/>"}
	notODS(t, buildTestODS(t, "", odsFile{noMimetype: true, noContent: true, noManifest: true, extra: parts}))
	extra := buildTestODS(t, "", odsFile{mimetype: "some text", content: "<a/>", noManifest: true, extra: parts})
	notODS(t, extra)
	notODS(t, patchCentralEntry(t, extra, "mimetype", 16, 4, 12345))
	notODS(t, patchCentralEntry(t, extra, "mimetype", 10, 2, 99))
	notODS(t, patchCentralEntry(t, extra, "mimetype", 8, 2, 1))
	notODS(t, buildTestODS(t, "", odsFile{noMimetype: true, noContent: true}))
}

func TestOtherOpenDocumentTypesAndOldFilesHaveAMessage(t *testing.T) {
	refusedODS(t, buildTestODS(t, "", odsFile{mimetype: "application/vnd.oasis.opendocument.text"}), CodeUnsupported,
		`of the type "application/vnd\.oasis\.opendocument\.text", not a spreadsheet`)
	refusedODS(t, buildTestODS(t, "", odsFile{mimetype: "application/vnd.sun.xml.calc"}), CodeUnsupported, `OpenOffice\.org 1\.x file`)
	text := strings.ReplaceAll(odsTestContent("", ""), "office:spreadsheet", "office:text")
	refusedODS(t, buildTestODS(t, "", odsFile{noMimetype: true, content: text}), CodeUnsupported, `of the type "text", not a spreadsheet`)
	refusedODS(t, buildTestODS(t, "", odsFile{noContent: true}), CodeMissingPart, `has no content\.xml part`)
}

func TestEncryptedODSFilesFail(t *testing.T) {
	manifest := func(path string) string {
		return `<m:manifest xmlns:m="urn:m"><m:file-entry m:full-path="styles.xml"><m:encryption-data/></m:file-entry>` +
			`<m:file-entry m:full-path="` + path + `"><m:encryption-data/></m:file-entry></m:manifest>`
	}
	noise := string([]byte{1, 2, 3, 60, 0, 255})
	for _, noMimetype := range []bool{false, true} {
		refusedODS(t, buildTestODS(t, "", odsFile{noMimetype: noMimetype, content: noise, stored: true, manifest: manifest("content.xml")}), CodeEncrypted, `The \.ods file is encrypted`)
	}
	refusedODS(t, buildTestODS(t, "", odsFile{content: noise, stored: true, manifest: manifest("other.xml")}), CodeBadXML, "NUL character")
	refusedODS(t, buildTestODS(t, "", odsFile{noContent: true, extra: map[string]string{"encrypted-package": "x"}}), CodeEncrypted, `The \.ods file is encrypted`)
	refusedODS(t, patchCentralEntry(t, buildTestODS(t, odsTestTable("A", "", ""), odsFile{}), "content.xml", 8, 2, 1), CodeEncrypted, `The \.ods file is encrypted`)
}

func TestABadManifestGivesNoInformation(t *testing.T) {
	for _, manifest := range []string{"<!DOCTYPE manifest><a/>", "<a", " "} {
		wantODSSheets(t, buildTestODS(t, odsTestTable("A", "", ""), odsFile{stored: true, manifest: manifest}), "A")
	}
}

func utf16LittleEndian(text string) string {
	var output []byte
	for _, unit := range utf16.Encode([]rune(text)) {
		output = binary.LittleEndian.AppendUint16(output, unit)
	}
	return string(output)
}

func TestTheODSEncodingMustBeUTF8(t *testing.T) {
	content := odsTestContent(odsTestTable("Größe 日本", "", ""), "")
	without := content[strings.Index(content, "?>")+2:]
	files := []string{
		content, "\ufeff" + content, "\ufeff" + without, without,
		strings.Replace(content, `"UTF-8"`, "'utf-8'", 1), strings.Replace(content, "UTF-8", "US-ASCII", 1), strings.Replace(content, "encoding=", "encoding = ", 1),
	}
	for _, file := range files {
		wantODSSheets(t, buildTestODS(t, "", odsFile{content: file}), "Größe 日本")
	}
	refusedODS(t, buildTestODS(t, "", odsFile{content: strings.Replace(content, "UTF-8", "ISO-8859-1", 1)}), CodeUnsupported, `uses the encoding "ISO-8859-1"`)
	refusedODS(t, buildTestODS(t, "", odsFile{content: utf16LittleEndian("\ufeff" + content)}), CodeUnsupported, `uses the encoding "UTF-16"`)
}

func TestTheOffsetsOfASheetAreByteOffsets(t *testing.T) {
	for _, mark := range []string{"", "\ufeff"} {
		second := odsTestTable("é", "<table:table-row/>", "")
		content := mark + odsTestContent(odsTestTable("日本", "", "")+second, "")
		index, err := testODSIndex(t, buildTestODS(t, "", odsFile{content: content}), -1)
		if err != nil {
			t.Fatal(err)
		}
		sheet := index.sheets[1]
		if got := content[sheet.start:sheet.end]; got != second {
			t.Errorf("got %q, want %q", got, second)
		}
		if index.scope.depth != 3 {
			t.Errorf("depth %d", index.scope.depth)
		}
	}
}

func TestOnlyTheDirectTablesOfTheSpreadsheetAreSheets(t *testing.T) {
	nested := `<table:table-row><table:table-cell><table:table table:name="inner"/></table:table-cell></table:table-row>`
	tables := `<table:tracked-changes><table:table table:name="old"/></table:tracked-changes><table:calculation-settings/>` +
		odsTestTable("A", nested, "") + odsTestTable("'file:///C:/data/book.ods'#Sheet1", "", "") + "<table:table/>" + odsTestTable("'not a link'#x", "", "") + odsTestTable("#", "", "") +
		`<draw:table table:name="shape"/><table:dde-links><table:dde-link><table:table table:name="dde"/></table:dde-link></table:dde-links>`
	wantODSSheets(t, buildTestODS(t, tables, odsFile{}), "A", "Sheet2", "'not a link'#x", "#")
	wantODSSheets(t, buildTestODS(t, "", odsFile{}))
}

func TestThePrefixesOfAnODSFileDoNotMatter(t *testing.T) {
	other := strings.ReplaceAll(odsTestContent(odsTestTable("A", "", ""), ""), "<table:", "<x:")
	other = strings.ReplaceAll(strings.ReplaceAll(other, "</table:", "</x:"), " table:", " x:")
	other = strings.Replace(other, "xmlns:table=", "xmlns:x=", 1)
	wantODSSheets(t, buildTestODS(t, "", odsFile{content: other}), "A")
	wrong := `<office:document-content ` + testODSDeclarations + `><office:body><office:spreadsheet><t:table xmlns:t="urn:other" table:name="A"/>` +
		`<table xmlns="urn:oasis:names:tc:opendocument:xmlns:table:1.0" table:name="B"/></office:spreadsheet></office:body></office:document-content>`
	wantODSSheets(t, buildTestODS(t, "", odsFile{content: wrong}), "B")
}

func TestATableStyleCanHideASheet(t *testing.T) {
	styles := `<style:style style:name="h" style:family="table"><style:background/><style:table-properties table:display="false"/></style:style>` +
		`<style:style style:name="v" style:family="table"><style:table-properties table:display="true"/></style:style>` +
		`<style:style style:name="c" style:family="table-cell"><style:table-properties table:display="false"/></style:style>`
	tables := odsTestTable("A", "", ` table:style-name="h"`) + odsTestTable("B", "", ` table:style-name="v"`) + odsTestTable("C", "", ` table:style-name="c"`) + odsTestTable("D", "", "")
	wantODSSheets(t, buildTestODS(t, "", odsFile{content: odsTestContent(tables, styles)}), "A (hidden)", "B", "C", "D")
}

func TestAnODSPartWithAWrongStructure(t *testing.T) {
	good := odsTestContent(odsTestTable("A", "", ""), "")
	body := good[strings.Index(good, "<office:body>"):strings.Index(good, "</office:document-content>")]
	cases := [][2]string{
		{"<a/>", `the root element is "a", not "office:document-content"`},
		{"", "has no office:spreadsheet element"},
		{strings.Replace(good, body, "", 1), "has no office:spreadsheet element"},
		{strings.Replace(good, body, "<office:body/>", 1), "has no office:spreadsheet element"},
		{strings.Replace(good, body, body+body, 1), "more than one office:body element"},
		{strings.Replace(good, "</office:body>", "<office:spreadsheet/></office:body>", 1), "more than one office:spreadsheet element"},
		{good + good[strings.Index(good, "?>")+2:], "more than one root element"},
		{strings.Replace(good, "</office:spreadsheet>", "</office:body>", 1), "does not name the open element"},
		{good[:len(good)-30], "ends (?:before all elements close|inside a token)"},
		{strings.Replace(good, "?>", "?><!DOCTYPE a>", 1), "DOCTYPE"},
	}
	for _, item := range cases {
		refusedODS(t, buildTestODS(t, "", odsFile{content: item[0], setContent: true}), CodeBadXML, item[1])
	}
}

func TestDamageWinsOverAContentErrorInODS(t *testing.T) {
	refusedODS(t, patchCentralEntry(t, buildTestODS(t, "", odsFile{content: "<a/>"}), "content.xml", 16, 4, 12345), CodeBadZip, "CRC-32")
	refusedODS(t, patchCentralEntry(t, buildTestODS(t, odsTestTable("A", "", ""), odsFile{}), "content.xml", 16, 4, 12345), CodeBadZip, "CRC-32")
}

func TestTheLimitsOfODSSheetsNamesAndHiddenStyles(t *testing.T) {
	count := func(tables string) int {
		return len(odsSheetsOf(t, buildTestODS(t, tables, odsFile{})))
	}
	if got := count(strings.Repeat(odsTestTable("A", "", ""), 4096)); got != 4096 {
		t.Errorf("got %d sheets", got)
	}
	refusedODS(t, buildTestODS(t, strings.Repeat(odsTestTable("A", "", ""), 4097), odsFile{}), CodeLimit, "more than 4096 sheets")
	if got := count(strings.Repeat(odsTestTable("'file:///a'#b", "", ""), 5000)); got != 0 {
		t.Errorf("got %d sheets", got)
	}
	if got := count(odsTestTable(strings.Repeat("é", 1024), "", "")); got != 1 {
		t.Errorf("got %d sheets", got)
	}
	refusedODS(t, buildTestODS(t, odsTestTable(strings.Repeat("é", 1025), "", ""), odsFile{}), CodeLimit, "sheet name is longer than 1024")
	styles := func(total, length int) odsFile {
		var builder strings.Builder
		for position := range total {
			name := fmt.Sprint(position)
			name = strings.Repeat("s", length-len(name)) + name
			builder.WriteString(`<style:style style:name="` + name + `" style:family="table"><style:table-properties table:display="false"/></style:style>`)
		}
		return odsFile{content: odsTestContent(odsTestTable("A", "", ""), builder.String())}
	}
	if got := len(odsSheetsOf(t, buildTestODS(t, "", styles(65536, 5)))); got != 1 {
		t.Errorf("got %d sheets", got)
	}
	refusedODS(t, buildTestODS(t, "", styles(65537, 5)), CodeLimit, "more than 65536 hidden table styles")
	refusedODS(t, buildTestODS(t, "", styles(4097, 1024)), CodeLimit, "more than 4194304 characters in the names of its hidden table styles")
}

func TestMaxUncompressedBytesCountsThePartsOfODS(t *testing.T) {
	tables := odsTestTable("A", "", "")
	file := buildTestODS(t, tables, odsFile{})
	size := int64(len(testODSType) + len(odsTestContent(tables, "")))
	if content, err := testODSIndex(t, file, size); err != nil || len(content.sheets) != 1 {
		t.Fatalf("got %v, %v", content, err)
	}
	_, err := testODSIndex(t, file, size-1)
	wantReadFailure(t, "budget", err, CodeLimit, "MaxUncompressedBytes limit")
}

func TestKeptODSNamesDoNotHoldTheirBlock(t *testing.T) {
	padding := strings.Repeat(" ", keptTextPadding)
	var tables, styles strings.Builder
	for index := range keptTextItems {
		tables.WriteString(odsTestTable(keptTextOf(index), "", "") + padding)
		styles.WriteString(`<style:style style:name="` + keptTextOf(index) + `" style:family="table"><style:table-properties table:display="false"/></style:style>` + padding)
	}
	file := buildTestODS(t, "", odsFile{content: odsTestContent(tables.String(), styles.String())})
	before := keptTextLive()
	content, err := testODSIndex(t, file, -1)
	if err != nil || len(content.sheets) != keptTextItems {
		t.Fatalf("got %v", err)
	}
	after := keptTextLive() - before
	runtime.KeepAlive(content)
	runtime.KeepAlive(file)
	if after > keptTextMaxBytes {
		t.Errorf("the index keeps %d bytes", after)
	}
}
