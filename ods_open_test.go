package xlsx

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const odsHiddenStyle = `<style:style style:name="h" style:family="table"><style:table-properties table:display="false"/></style:style>`

func odsDay(value string) string {
	return odsTyped("date", "date-value", value, "shown")
}

func odsPeopleContent() string {
	number := func(value string, attributes ...string) string {
		return odsTyped("float", "value", value, value, attributes...)
	}
	people := odsRow(odsWord("name")+odsWord("born")+odsWord("score")) +
		odsRow(odsWord("Ann")+odsDay("2020-03-04T05:06:07")+number("1.5", ` table:formula="of:=1+0.5"`)) +
		odsRow("<table:table-cell/>") +
		odsRow(odsWord("Bo")+odsDay("2021-01-02")+number("2"))
	return odsTestContent(odsTestTable("Secret", odsRow(odsWord("s")), ` table:style-name="h"`)+odsTestTable("People", people, ""), odsHiddenStyle)
}

func odsPeopleFile(t *testing.T) []byte {
	t.Helper()
	return buildTestODS(t, "", odsFile{content: odsPeopleContent()})
}

func odsPeopleRows() []odsGiven {
	return []odsGiven{
		{1, []any{"name", "born", "score"}},
		{2, []any{"Ann", utc(2020, 3, 4, 5, 6, 7), 1.5}},
		{4, []any{"Bo", utc(2021, 1, 2, 0, 0, 0), 2.0}},
	}
}

func odsSources(t *testing.T, file []byte, options ...OpenOption) map[string]func() (*Workbook, error) {
	t.Helper()
	folder := t.TempDir()
	named := func(name string) string {
		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, file, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	path, wrong := named("book.ods"), named("wrong-name.xlsx")
	return map[string]func() (*Workbook, error){
		"reader at": func() (*Workbook, error) {
			return OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), options...)
		},
		"path":       func() (*Workbook, error) { return OpenWorkbook(path, options...) },
		"wrong name": func() (*Workbook, error) { return OpenWorkbook(wrong, options...) },
		"stream": func() (*Workbook, error) {
			return OpenWorkbookStream(io.MultiReader(bytes.NewReader(file[:min(1, len(file))]), bytes.NewReader(file[min(1, len(file)):])), options...)
		},
	}
}

func odsPeople(workbook *Workbook, options ReadOptions) ([]odsGiven, error) {
	options.Sheet = SheetByName("People")
	if options.Location == nil {
		options.Location = time.UTC
	}
	return odsCollect(workbook, options)
}

func wantNoTemporaryFiles(t *testing.T, directory string) {
	t.Helper()
	if left := temporaryFiles(t, directory); len(left) != 0 {
		t.Errorf("left %q", left)
	}
}

func TestEachKindOfODSSourceGivesTheSameRows(t *testing.T) {
	sources := odsSources(t, odsPeopleFile(t))
	directory := isolateTemporaryDirectory(t)
	for name, open := range sources {
		workbook, err := open()
		if err != nil {
			t.Fatal(name, err)
		}
		given, err := odsPeople(workbook, ReadOptions{})
		if err != nil || !reflect.DeepEqual(given, odsPeopleRows()) {
			t.Errorf("%s: %v, %v", name, given, err)
		}
		if err := workbook.Close(); err != nil {
			t.Error(err)
		}
	}
	wantNoTemporaryFiles(t, directory)
}

func TestTheODSWorkbookGivesTheSheetsAndTheirState(t *testing.T) {
	directory := isolateTemporaryDirectory(t)
	workbook, err := OpenWorkbookStream(bytes.NewReader(odsPeopleFile(t)))
	if err != nil {
		t.Fatal(err)
	}
	want := []SheetInfo{{Name: "Secret", Index: 0, State: SheetHidden, Type: SheetWorksheet}, {Name: "People", Index: 1, State: SheetVisible, Type: SheetWorksheet}}
	if workbook.Format() != "ods" || !reflect.DeepEqual(workbook.Sheets(), want) {
		t.Errorf("%s %v", workbook.Format(), workbook.Sheets())
	}
	if got := temporaryFiles(t, directory); len(got) != 1 {
		t.Errorf("got %q", got)
	}
	given, err := odsCollect(workbook, ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wantODSRows(t, given, odsGiven{1, []any{"s"}})
	for _, ref := range []SheetRef{SheetByIndex(1), SheetByName("People")} {
		if given, err := odsCollect(workbook, ReadOptions{Sheet: ref}); err != nil || len(given) != 3 {
			t.Errorf("%v %v", given, err)
		}
	}
	for _, ref := range []SheetRef{SheetByName("nobody"), SheetByIndex(2)} {
		_, err := odsCollect(workbook, ReadOptions{Sheet: ref})
		wantReadFailure(t, "unknown", err, CodeUnknownSheet, "does not exist")
	}
	workbook.Close()
	workbook.Close()
	wantNoTemporaryFiles(t, directory)
	_, err = odsSheetRows(workbook, 0)
	wantReadFailure(t, "closed", err, CodeClosed, "closed")
}

func TestTheODSReadOptionsApply(t *testing.T) {
	workbook := openODS(t, odsPeopleFile(t))
	zone := time.FixedZone("test", 7*3600)
	local, err := odsPeople(workbook, ReadOptions{Location: zone})
	if err != nil || local[1].values[1] != time.Date(2020, 3, 4, 5, 6, 7, 0, zone) {
		t.Errorf("%v %v", local, err)
	}
	serial, err := odsPeople(workbook, ReadOptions{SerialDates: true})
	if _, number := serial[1].values[1].(float64); err != nil || !number {
		t.Errorf("%v %v", serial, err)
	}
	blank, err := odsPeople(workbook, ReadOptions{BlankRows: true, NoTypes: true})
	if err != nil || !reflect.DeepEqual(blank[2], odsGiven{3, []any{}}) || blank[1].values[2] != 1.5 {
		t.Errorf("%v %v", blank, err)
	}
	formulas, err := odsPeople(workbook, ReadOptions{Formulas: true})
	if err != nil || formulas[1].values[2] != 1.5 {
		t.Errorf("%v %v", formulas, err)
	}
}

func TestODSObjectsUseTheHeaderRow(t *testing.T) {
	file := odsPeopleFile(t)
	path := filepath.Join(t.TempDir(), "book.ods")
	if err := os.WriteFile(path, file, 0o600); err != nil {
		t.Fatal(err)
	}
	var objects []map[string]Value
	for object, err := range ReadObjects(path, ReadOptions{Sheet: SheetByName("People"), Location: time.UTC}) {
		if err != nil {
			t.Fatal(err)
		}
		objects = append(objects, object.Map())
	}
	want := []map[string]Value{
		{"name": Text("Ann"), "born": Date(utc(2020, 3, 4, 5, 6, 7)), "score": Number(1.5)},
		{"name": Text("Bo"), "born": Date(utc(2021, 1, 2, 0, 0, 0)), "score": Number(2)},
	}
	if !reflect.DeepEqual(objects, want) {
		t.Errorf("got %v", objects)
	}
	count := 0
	for _, err := range openODS(t, file).Objects(ReadOptions{Sheet: SheetByIndex(1), HeaderRow: 2, SerialDates: true}) {
		if err != nil {
			t.Fatal(err)
		}
		count++
	}
	if count != 1 {
		t.Errorf("%d objects", count)
	}
}

func odsPeopleFailure(t *testing.T, file []byte, options ...OpenOption) error {
	t.Helper()
	workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), options...)
	if err != nil {
		return err
	}
	defer workbook.Close()
	_, err = odsPeople(workbook, ReadOptions{})
	return err
}

func wantODSLimit(t *testing.T, err error, message string) {
	t.Helper()
	wantReadFailure(t, message, err, CodeLimit, message)
}

func wantODSRefusalByEachSource(t *testing.T, file []byte, code ReadErrorCode, message string, options ...OpenOption) {
	t.Helper()
	sources := odsSources(t, file, options...)
	directory := isolateTemporaryDirectory(t)
	for name, open := range sources {
		workbook, err := open()
		if err == nil {
			workbook.Close()
			t.Errorf("%s opened", name)
			continue
		}
		wantReadFailure(t, name, err, code, message)
		wantNoTemporaryFiles(t, directory)
	}
}

func TestTheOpenLimitsApplyToODS(t *testing.T) {
	file := odsPeopleFile(t)
	wantODSLimit(t, odsPeopleFailure(t, file, WithMaxCells(5)), "cell slots")
	wantODSLimit(t, odsPeopleFailure(t, file, WithMaxTextChars(17)), "characters of cell text")
	for _, option := range []OpenOption{WithMaxCells(9), WithMaxTextChars(18)} {
		if err := odsPeopleFailure(t, file, option); err != nil {
			t.Error(err)
		}
	}
	openBytes := int64(len(testODSType) + len(odsPeopleContent()))
	wantODSRefusalByEachSource(t, file, CodeLimit, "MaxUncompressedBytes", WithMaxUncompressedBytes(openBytes-1))
	wantODSLimit(t, odsPeopleFailure(t, file, WithMaxUncompressedBytes(openBytes)), "MaxUncompressedBytes")
	if err := odsPeopleFailure(t, file, WithMaxUncompressedBytes(openBytes*2)); err != nil {
		t.Error(err)
	}
	wantODSRefusalByEachSource(t, file, CodeLimit, "MaxSourceBytes", WithMaxSourceBytes(int64(len(file)-1)))
	if err := odsPeopleFailure(t, file, WithMaxSourceBytes(int64(len(file)))); err != nil {
		t.Error(err)
	}
}

func TestNamedODSErrorsLeaveNoTemporaryFile(t *testing.T) {
	manifest := `<m:manifest xmlns:m="urn:m"><m:file-entry m:full-path="content.xml"><m:encryption-data/></m:file-entry></m:manifest>`
	wantODSRefusalByEachSource(t, buildTestODS(t, "", odsFile{content: "\x01\x02\x03", stored: true, manifest: manifest}), CodeEncrypted, `The \.ods file is encrypted`)
	wantODSRefusalByEachSource(t, buildTestODS(t, "", odsFile{mimetype: "application/vnd.oasis.opendocument.text"}), CodeUnsupported, "not a spreadsheet")
	wantODSRefusalByEachSource(t, buildTestODS(t, "", odsFile{mimetype: "application/vnd.sun.xml.calc"}), CodeUnsupported, `OpenOffice\.org 1\.x`)
	wantODSRefusalByEachSource(t, buildTestODS(t, "", odsFile{noContent: true}), CodeMissingPart, `content\.xml`)
	wantODSRefusalByEachSource(t, buildTestODS(t, "", odsFile{content: "<a/>"}), CodeBadXML, "root element")
	wantODSRefusalByEachSource(t, patchCentralEntry(t, odsPeopleFile(t), "content.xml", 16, 4, 12345), CodeBadZip, "CRC-32")
}

func TestAFlatODSFileHasItsOwnMessage(t *testing.T) {
	root := `<office:document xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" office:mimetype="application/vnd.oasis.opendocument.spreadsheet">`
	flat := `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + root + "<office:body/></office:document>"
	for _, text := range []string{flat, "\ufeff" + flat} {
		wantODSRefusalByEachSource(t, []byte(text), CodeUnsupported, `^The file is a flat OpenDocument file \(\.fods\)\. Open it in LibreOffice and save it as \.ods\.$`)
	}
	other := []byte("<document/>")
	wantODSRefusalByEachSource(t, other, CodeUnsupported, `^The file is an XML file, but not a SpreadsheetML 2003 workbook\. Open the file in a spreadsheet program and save it as \.xlsx or \.ods\.$`)
	wantODSRefusalByEachSource(t, []byte("plain"), CodeNotZip, `\.xls files \(Excel 97-2003\), \.ods files, HTML tables`)
}

func TestAnODSRowErrorClosesTheWorkbookOfReadRows(t *testing.T) {
	file := buildTestODS(t, odsTestTable("A", odsRow(odsWord("a"))+odsRow(odsCell("", ` office:value-type="float" office:value="x"`)), ""), odsFile{})
	path := filepath.Join(t.TempDir(), "bad.ods")
	if err := os.WriteFile(path, file, 0o600); err != nil {
		t.Fatal(err)
	}
	directory := isolateTemporaryDirectory(t)
	var failure error
	for _, err := range ReadRows(path, ReadOptions{}) {
		failure = err
	}
	wantReadFailure(t, "row", failure, CodeBadValue, "not a number")
	if err := os.Remove(path); err != nil {
		t.Error(err)
	}
	wantNoTemporaryFiles(t, directory)
}

func TestCloseAndBreakRemoveTheTemporaryFilesOfManyODSSheets(t *testing.T) {
	var tables strings.Builder
	for index := range 8 {
		tables.WriteString(odsTestTable("S"+string(rune('0'+index)), odsRow(odsTyped("float", "value", string(rune('0'+index)), "n")), ""))
	}
	file := buildTestODS(t, tables.String(), odsFile{})
	sources := odsSources(t, file)
	directory := isolateTemporaryDirectory(t)
	for name, open := range sources {
		workbook, err := open()
		if err != nil {
			t.Fatal(name, err)
		}
		workbook.ods.ranges.minimumDropped = 0
		for index := 7; index >= 0; index-- {
			given, err := odsSheetRows(workbook, index)
			if err != nil {
				t.Fatal(err)
			}
			wantODSRows(t, given, odsGiven{1, []any{float64(index)}})
		}
		found := 0
		for _, entry := range temporaryFiles(t, directory) {
			if strings.HasPrefix(entry, "xlsx-tools-ods-") {
				found++
			}
		}
		if found != 1 {
			t.Errorf("%s: %d folders", name, found)
		}
		for range workbook.Rows(ReadOptions{Sheet: SheetByIndex(7)}) {
			break
		}
		workbook.Close()
		wantNoTemporaryFiles(t, directory)
	}
}

type odsReadLog struct {
	source  *bytes.Reader
	offsets []int64
	lengths []int
}

func (r *odsReadLog) ReadAt(buffer []byte, offset int64) (int, error) {
	r.offsets = append(r.offsets, offset)
	r.lengths = append(r.lengths, len(buffer))
	return r.source.ReadAt(buffer, offset)
}

func odsEntriesRead(t *testing.T, file []byte) (names []string, opens int) {
	t.Helper()
	archive, err := openZipArchive(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	byOffset := map[int64]string{}
	for _, entry := range archive.entries {
		byOffset[int64(entry.headerOffset)] = entry.name
	}
	log := &odsReadLog{source: bytes.NewReader(file)}
	workbook, err := OpenWorkbookReader(log, int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	for index, offset := range log.offsets {
		if log.lengths[index] == 30 {
			names = append(names, byOffset[offset])
		}
		if log.lengths[index] == 8 && offset == 0 {
			opens++
		}
	}
	return names, opens
}

func TestTheZipIsOpenedOneTimeAndAnXlsxFileReadsNoNewEntry(t *testing.T) {
	names, opens := odsEntriesRead(t, odsPeopleFile(t))
	if opens != 1 || !reflect.DeepEqual(names, []string{"mimetype", "content.xml"}) {
		t.Errorf("%d %q", opens, names)
	}
	names, opens = odsEntriesRead(t, buildTestXLSX(t, testSheet(""), buildOptions{}))
	if opens != 1 || !reflect.DeepEqual(names, []string{"_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels"}) {
		t.Errorf("%d %q", opens, names)
	}
}

func TestXlsxToCSVAndJSONReadAnODSFile(t *testing.T) {
	file := odsPeopleFile(t)
	directory := isolateTemporaryDirectory(t)
	var csv bytes.Buffer
	summary, err := XlsxToCSV(bytes.NewReader(file), &csv, XlsxToCSVOptions{ReadOptions: ReadOptions{Sheet: SheetByName("People"), Location: time.UTC}, EOL: "\n"})
	if err != nil || summary.Rows != 3 || summary.Sheet != "People" {
		t.Errorf("%+v %v", summary, err)
	}
	if want := "name,born,score\nAnn,2020-03-04 05:06:07,1.5\nBo,2021-01-02,2\n"; csv.String() != want {
		t.Errorf("got %q", csv.String())
	}
	var json bytes.Buffer
	if _, err := XlsxToJSON(bytes.NewReader(file), &json, XlsxToJSONOptions{ReadOptions: ReadOptions{Sheet: SheetByIndex(1), Location: time.UTC}, Format: "ndjson"}); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(json.String(), "\n"); lines[1] != `{"name":"Bo","born":"2021-01-02","score":2}` {
		t.Errorf("got %q", lines)
	}
	wantNoTemporaryFiles(t, directory)
}

func TestXlsToXlsxCopiesAnODSSheet(t *testing.T) {
	output := filepath.Join(t.TempDir(), "out.xlsx")
	convert := func(file []byte, options XlsToXlsxOptions) error {
		workbook := openODS(t, file)
		destination := NewLazyFile(output)
		if _, err := workbook.ToXlsx(destination, options); err != nil {
			return err
		}
		return destination.Close()
	}
	if err := convert(odsPeopleFile(t), XlsToXlsxOptions{ReadOptions: ReadOptions{Sheet: SheetByName("People"), Location: time.UTC}}); err != nil {
		t.Fatal(err)
	}
	workbook, err := OpenWorkbook(output)
	if err != nil {
		t.Fatal(err)
	}
	given, err := odsCollect(workbook, ReadOptions{Location: time.UTC})
	if err != nil || workbook.Sheets()[0].Name != "People" || !reflect.DeepEqual(given, odsPeopleRows()) {
		t.Errorf("%v %v", given, err)
	}
	workbook.Close()

	timeCell := odsCell("", ` office:value-type="time" office:time-value="PT08H30M00S"`)
	if err := convert(buildTestODS(t, odsTestTable("T", odsRow(timeCell), ""), odsFile{}), XlsToXlsxOptions{ReadOptions: ReadOptions{Location: time.UTC}, NoHeader: true}); err != nil {
		t.Fatal(err)
	}
	workbook, err = OpenWorkbook(output)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	given, err = odsCollect(workbook, ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wantODSValues(t, given[0].values, "1899-12-30 08:30:00")

	long := buildTestODS(t, odsTestTable(strings.Repeat("n", 32), odsRow(odsTyped("float", "value", "1", "1")), ""), odsFile{})
	wantReadFailure(t, "name", convert(long, XlsToXlsxOptions{}), CodeBadXML, "SheetName")
}

func libreOfficeValues(t *testing.T, workbook *Workbook, sheet SheetRef) [][]any {
	t.Helper()
	given, err := odsCollect(workbook, ReadOptions{Sheet: sheet, Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	var values [][]any
	for _, row := range given {
		values = append(values, row.values)
	}
	return values
}

func openLibreOfficeFile(t *testing.T, name string) *Workbook {
	t.Helper()
	workbook, err := OpenWorkbook(filepath.Join(odsFixtureFolder, name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { workbook.Close() })
	return workbook
}

func TestAFileThatLibreOfficeWroteGivesEachTypeOfValue(t *testing.T) {
	workbook := openLibreOfficeFile(t, "libreoffice-types.ods")
	sheets := []SheetInfo{
		{Name: "Types", Index: 0, State: SheetVisible, Type: SheetWorksheet},
		{Name: "Hidden", Index: 1, State: SheetHidden, Type: SheetWorksheet},
		{Name: "Second", Index: 2, State: SheetVisible, Type: SheetWorksheet},
	}
	if !reflect.DeepEqual(workbook.Sheets(), sheets) {
		t.Errorf("got %v", workbook.Sheets())
	}
	want := [][]any{{0.0, 0.0, 0.0}, {1.5, 1.5, 1.5}, {-0.002, -0.002, -0.002}, {1234567890.12345, 1234567890.12345, 1234567890.12345}, {1e300, 1e300, 1e300}}
	for _, date := range []time.Time{
		utc(1900, 3, 1, 0, 0, 0), utc(1999, 12, 31, 0, 0, 0), utc(2026, 12, 25, 10, 30, 0), utc(2026, 12, 25, 23, 59, 59).Add(500 * time.Millisecond), utc(9999, 12, 31, 0, 0, 0),
		utc(1899, 12, 31, 0, 0, 0), utc(1850, 1, 1, 0, 0, 0), utc(1899, 12, 30, 0, 0, 0), utc(1899, 12, 30, 12, 30, 15), utc(1900, 1, 1, 12, 0, 0),
	} {
		want = append(want, []any{date})
	}
	want = append(want, []any{-1.0 / 24}, []any{utc(1899, 12, 30, 0, 0, 0).Add(500 * time.Millisecond)}, []any{utc(1900, 1, 1, 1, 0, 0)},
		[]any{true, false}, []any{"a   b\tc\nsecond"}, []any{7.0, 7.0, 7.0}, []any{7.0, 7.0, 7.0})
	if got := libreOfficeValues(t, workbook, SheetByIndex(0)); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	wantODSValues(t, libreOfficeValues(t, workbook, SheetByName("Hidden"))[0], 42.0)
	wantODSValues(t, libreOfficeValues(t, workbook, SheetByName("Second"))[0], "real")
}

func TestAFileThatLibreOfficeWroteKeepsItsSpaces(t *testing.T) {
	var got []any
	for _, values := range libreOfficeValues(t, openLibreOfficeFile(t, "libreoffice-spaces.ods"), SheetByIndex(0)) {
		got = append(got, values[0])
	}
	wantODSValues(t, got, "a   b", "  a  ", "a   b", "a   b", "a\tb", "a\nb", "a\n   b", "\n  a\n", "a\nb", "a\tb", "a  b c", "a  b", "   ", "a\u00a0\u00a0b", "a\nb", " a \n b ")
}
