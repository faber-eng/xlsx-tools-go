package xlsx

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

var simpleSheetXML = testSheet(`<row r="1"><c r="A1"><v>1</v></c></row>`)

func expectFailure(t *testing.T, file []byte, options ReadOptions, code ReadErrorCode, message string) {
	t.Helper()
	failure := readFailure(t, file, options)
	if failure.Code != code {
		t.Errorf("code: got %s, want %s (%s)", failure.Code, code, failure.Message)
	}
	if message != "" && !strings.Contains(failure.Message, message) {
		t.Errorf("message %q must contain %q", failure.Message, message)
	}
}

func TestFileThatIsNotAZip(t *testing.T) {
	expectFailure(t, []byte("this is plain text with no separator at all"), ReadOptions{}, CodeNotZip, "not a workbook")
	expectFailure(t, nil, ReadOptions{}, CodeNotZip, "")
	expectFailure(t, append([]byte("PK"), make([]byte, 100)...), ReadOptions{}, CodeNotZip, "")
}

func TestDamagedCompoundFileHeader(t *testing.T) {
	header := append([]byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}, make([]byte, 600)...)
	expectFailure(t, header, ReadOptions{}, CodeBadXLS, "The compound file header is not valid")
}

func TestMissingFile(t *testing.T) {
	_, err := OpenWorkbook(filepath.Join(t.TempDir(), "missing.xlsx"))
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeIO {
		t.Fatalf("got %v", err)
	}
	if _, err := OpenWorkbook(t.TempDir()); !errors.As(err, &failure) || failure.Code != CodeIO {
		t.Fatalf("a directory: got %v", err)
	}
}

func TestZipWithoutWorkbookRelationship(t *testing.T) {
	file := zipTestParts(t, [][2]string{{"a.txt", "hello"}}, false)
	expectFailure(t, file, ReadOptions{}, CodeMissingPart, "")
}

func TestDoctypeAndCustomEntitiesFail(t *testing.T) {
	doctype := buildTestXLSX(t, `<?xml version="1.0"?><!DOCTYPE foo [<!ENTITY x "boom">]><worksheet><sheetData/></worksheet>`, buildOptions{})
	expectFailure(t, doctype, ReadOptions{}, CodeBadXML, "DOCTYPE")
	entity := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1" t="inlineStr"><is><t>&boom;</t></is></c></row>`), buildOptions{})
	expectFailure(t, entity, ReadOptions{}, CodeBadXML, "reference &boom;")
	for _, reference := range []string{"&#0;", "&#x110000;", "&#xZZ;", "&amp", "&#X41;"} {
		file := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1" t="inlineStr"><is><t>`+reference+`</t></is></c></row>`), buildOptions{})
		expectFailure(t, file, ReadOptions{}, CodeBadXML, "")
	}
}

func TestTokenOverOneMebibyteFails(t *testing.T) {
	huge := strings.Repeat("x", 2*1048576)
	text := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1" t="inlineStr"><is><t>`+huge+`</t></is></c></row>`), buildOptions{})
	expectFailure(t, text, ReadOptions{}, CodeLimit, "longer than 1048576")
	attribute := buildTestXLSX(t, testSheet(`<row r="1" x="`+huge+`"><c r="A1"><v>1</v></c></row>`), buildOptions{})
	expectFailure(t, attribute, ReadOptions{}, CodeLimit, "longer than 1048576")
}

func TestTokenBufferStaysSmallForALargeValidFile(t *testing.T) {
	big := strings.Repeat("y", 900000)
	file := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1" t="inlineStr"><is><t>`+big+`</t></is></c></row>`), buildOptions{})
	rows := collectRows(t, file, ReadOptions{})
	text, _ := rows[0].Values[0].AsText()
	if len(text) != len(big) {
		t.Fatalf("got %d bytes", len(text))
	}
}

func TestRowWithTooManyCellsFails(t *testing.T) {
	counted := buildTestXLSX(t, testSheet(`<row r="1">`+strings.Repeat("<c><v>1</v></c>", 16385)+`</row>`), buildOptions{})
	expectFailure(t, counted, ReadOptions{}, CodeLimit, "more than 16384 cells")
	expectFailure(t, buildTestXLSX(t, testSheet(`<row r="1"><c r="XFE1"><v>1</v></c></row>`), buildOptions{}), ReadOptions{}, CodeLimit, "")
	widest := collectRows(t, buildTestXLSX(t, testSheet(`<row r="1"><c r="XFD1"><v>1</v></c></row>`), buildOptions{}), ReadOptions{})
	if len(widest[0].Values) != 16384 {
		t.Errorf("got %d values", len(widest[0].Values))
	}
}

func TestRowTextOverTheRowLimitFails(t *testing.T) {
	cell := `<c t="inlineStr"><is><t>` + strings.Repeat("z", 1000000) + `</t></is></c>`
	file := buildTestXLSX(t, testSheet(`<row r="1">`+strings.Repeat(cell, 70)+`</row>`), buildOptions{})
	expectFailure(t, file, ReadOptions{}, CodeLimit, "bytes of text")
}

func TestRowPastTheExcelLimitFails(t *testing.T) {
	expectFailure(t, buildTestXLSX(t, testSheet(`<row r="1048577"><c><v>1</v></c></row>`), buildOptions{}), ReadOptions{}, CodeBadValue, "")
	expectFailure(t, buildTestXLSX(t, testSheet(`<row r="1e30"><c><v>1</v></c></row>`), buildOptions{}), ReadOptions{}, CodeBadValue, "")
}

func TestSharedStringsOverTheLimit(t *testing.T) {
	var texts []string
	for index := 0; index < 1000; index++ {
		texts = append(texts, fmt.Sprintf("string number %d", index))
	}
	file := buildTestXLSX(t, simpleSheetXML, buildOptions{sharedStrings: testSharedStrings(texts)})
	expectFailure(t, file, ReadOptions{MaxSharedStringBytes: 4096}, CodeLimit, "MaxSharedStringBytes")
	collectRows(t, file, ReadOptions{MaxSharedStringBytes: 1 << 20})
	workbook := openTestWorkbook(t, file)
	for range workbook.Rows(ReadOptions{}) {
	}
	var failure *ReadError
	for _, err := range workbook.Rows(ReadOptions{MaxSharedStringBytes: 4096}) {
		if !errors.As(err, &failure) || failure.Code != CodeLimit {
			t.Fatalf("a cached table must still obey a smaller limit: %v", err)
		}
	}
}

func TestSharedStringTableCountsBytes(t *testing.T) {
	table := newSharedStringTable(100)
	if err := table.add([]byte(strings.Repeat("a", 50))); err != nil {
		t.Fatal(err)
	}
	if table.bytes() != 56 {
		t.Errorf("bytes: %d", table.bytes())
	}
	err := table.add([]byte(strings.Repeat("a", 50)))
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeLimit {
		t.Errorf("got %v", err)
	}
}

func TestMissingSharedStringFails(t *testing.T) {
	file := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1" t="s"><v>5</v></c></row>`), buildOptions{sharedStrings: testSharedStrings([]string{"a"})})
	expectFailure(t, file, ReadOptions{}, CodeBadValue, "A1")
	noTable := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1" t="s"><v>0</v></c></row>`), buildOptions{})
	expectFailure(t, noTable, ReadOptions{}, CodeBadValue, "")
}

func TestMoreStylesThanTheLimitFail(t *testing.T) {
	flags := dateStyleFlags{}
	var err error
	for index := 0; index <= maxStyleEntries && err == nil; index++ {
		err = flags.add(index%2 == 0)
	}
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeLimit || len(flags.flags) != maxStyleEntries {
		t.Fatalf("got %v with %d styles", err, len(flags.flags))
	}
	styles := `<styleSheet><cellXfs>` + strings.Repeat(`<xf numFmtId="0"/>`, 1000) + `</cellXfs></styleSheet>`
	collectRows(t, buildTestXLSX(t, simpleSheetXML, buildOptions{styles: styles}), ReadOptions{})
}

func TestMoreNumberFormatsThanTheLimitFail(t *testing.T) {
	var formats strings.Builder
	for index := 0; index <= maxCustomNumberFormats; index++ {
		fmt.Fprintf(&formats, `<numFmt numFmtId="%d" formatCode="0"/>`, 164+index)
	}
	styles := `<styleSheet><numFmts>` + formats.String() + `</numFmts><cellXfs><xf numFmtId="0"/></cellXfs></styleSheet>`
	expectFailure(t, buildTestXLSX(t, simpleSheetXML, buildOptions{styles: styles}), ReadOptions{}, CodeLimit, "number formats")
}

func TestZipEntryLargerThanDeclared(t *testing.T) {
	file := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1"><v>1</v></c></row>`+strings.Repeat(" ", 5000)), buildOptions{})
	expectFailure(t, patchCentralEntry(t, file, "xl/worksheets/sheet1.xml", 24, 4, 100), ReadOptions{}, CodeLimit, "larger than its declared size")
	expectFailure(t, patchCentralEntry(t, file, "xl/workbook.xml", 24, 4, 1000000), ReadOptions{}, CodeBadZip, "")
}

func TestUnsupportedAndEncryptedEntries(t *testing.T) {
	file := buildTestXLSX(t, simpleSheetXML, buildOptions{})
	expectFailure(t, patchCentralEntry(t, file, "xl/worksheets/sheet1.xml", 10, 2, 12), ReadOptions{}, CodeUnsupported, "method 12")
	expectFailure(t, patchCentralEntry(t, file, "xl/worksheets/sheet1.xml", 8, 2, 1), ReadOptions{}, CodeEncrypted, "")
}

func TestTruncatedAndDamagedFiles(t *testing.T) {
	truncatedSheet := buildTestXLSX(t, `<?xml version="1.0"?><worksheet><sheetData><row r="1"><c r="A1"><v>1</v>`, buildOptions{})
	expectFailure(t, truncatedSheet, ReadOptions{}, CodeBadXML, "")
	good := buildTestXLSX(t, simpleSheetXML, buildOptions{})
	expectFailure(t, good[:len(good)-40], ReadOptions{}, CodeNotZip, "")
	damaged := append([]byte(nil), good...)
	nameAt := bytes.Index(damaged, []byte("xl/worksheets/sheet1.xml"))
	copy(damaged[nameAt-30:], []byte{0, 0, 0, 0})
	expectFailure(t, damaged, ReadOptions{}, CodeBadZip, "")
}

func TestCRCFailsAlsoAfterTheEndOfTheSheetData(t *testing.T) {
	file := buildTestXLSX(t, simpleSheetXML, buildOptions{sharedStrings: testSharedStrings([]string{"a"})})
	for _, part := range []string{"xl/worksheets/sheet1.xml", "xl/sharedStrings.xml", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "_rels/.rels"} {
		expectFailure(t, patchCentralEntry(t, file, part, 16, 4, 0x12345678), ReadOptions{}, CodeBadZip, "CRC-32 check failed")
	}
	trailing := strings.Replace(simpleSheetXML, "</worksheet>", "<!-- "+strings.Repeat("y", 300000)+" --></worksheet>", 1)
	big := buildTestXLSX(t, trailing, buildOptions{})
	expectFailure(t, patchCentralEntry(t, big, "xl/worksheets/sheet1.xml", 16, 4, 0x12345678), ReadOptions{}, CodeBadZip, "CRC-32 check failed")
}

func TestEarlyBreakDoesNotCheckTheRest(t *testing.T) {
	trailing := strings.Replace(simpleSheetXML, "</worksheet>", "<!-- "+strings.Repeat("y", 300000)+" --></worksheet>", 1)
	big := buildTestXLSX(t, trailing, buildOptions{})
	damaged := patchCentralEntry(t, big, "xl/worksheets/sheet1.xml", 16, 4, 0x12345678)
	workbook := openTestWorkbook(t, damaged)
	for _, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			t.Fatalf("a read that stops early must not fail: %v", err)
		}
		break
	}
}

func TestZipWithTooManyEntries(t *testing.T) {
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	for index := 0; index <= maxZipEntries; index++ {
		if _, err := archive.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("e%d", index), Method: zip.Store}); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	expectFailure(t, output.Bytes(), ReadOptions{}, CodeLimit, "more than 20000 entries")
}

func TestZipEntryNameTooLong(t *testing.T) {
	file := zipTestParts(t, [][2]string{{strings.Repeat("n", maxZipNameBytes+1), "x"}}, false)
	expectFailure(t, file, ReadOptions{}, CodeLimit, "name is longer")
}

func TestZipDirectoryOutsideTheFile(t *testing.T) {
	good := buildTestXLSX(t, simpleSheetXML, buildOptions{})
	end := bytes.LastIndex(good, []byte{0x50, 0x4b, 0x05, 0x06})
	damaged := append([]byte(nil), good...)
	copy(damaged[end+16:], []byte{0xff, 0xff, 0xff, 0x7f})
	expectFailure(t, damaged, ReadOptions{}, CodeBadZip, "outside the file")
}

func relationshipsLimitFile(t *testing.T, count int) []byte {
	t.Helper()
	var relationships strings.Builder
	relationships.WriteString(`<Relationships xmlns="` + packageNamespace + `">`)
	for index := 0; index < count; index++ {
		fmt.Fprintf(&relationships, `<Relationship Id="r%d" Type="x" Target="y"/>`, index)
	}
	relationships.WriteString(`</Relationships>`)
	return zipTestParts(t, [][2]string{{"_rels/.rels", relationships.String()}}, false)
}

func TestTooManyRelationships(t *testing.T) {
	expectFailure(t, relationshipsLimitFile(t, maxRelationships+1), ReadOptions{}, CodeLimit, "relationships")
}

func TestTooManySheets(t *testing.T) {
	var sheets strings.Builder
	for index := 0; index <= maxSheets; index++ {
		fmt.Fprintf(&sheets, `<sheet name="S%d" sheetId="%d" r:id="rId1"/>`, index, index)
	}
	file := zipTestParts(t, [][2]string{
		{"_rels/.rels", `<Relationships xmlns="` + packageNamespace + `"><Relationship Id="rId1" Type="` + relNamespace + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<workbook xmlns:r="` + relNamespace + `"><sheets>` + sheets.String() + `</sheets></workbook>`},
	}, false)
	expectFailure(t, file, ReadOptions{}, CodeLimit, "more than 4096 sheets")
}

func TestOptionsAreChecked(t *testing.T) {
	file := buildTestXLSX(t, simpleSheetXML, buildOptions{})
	workbook := openTestWorkbook(t, file)
	for _, err := range workbook.Rows(ReadOptions{MaxSharedStringBytes: -1}) {
		if err == nil || !strings.Contains(err.Error(), "MaxSharedStringBytes") {
			t.Errorf("got %v", err)
		}
	}
	for _, err := range workbook.Objects(ReadOptions{HeaderRow: -1}) {
		if err == nil || !strings.Contains(err.Error(), "HeaderRow") {
			t.Errorf("got %v", err)
		}
	}
}

func TestClosedWorkbookFailsAndCloseStopsAnOpenRead(t *testing.T) {
	path := writeTestFile(t, func(writer *Writer) {
		rows := make([]Row, 0, 50000)
		for index := 0; index < 50000; index++ {
			rows = append(rows, Row{Cells: []Cell{{Value: Text(fmt.Sprintf("row %d", index))}, {Value: Int(int64(index))}}})
		}
		if err := writer.WriteRows(rows); err != nil {
			t.Fatal(err)
		}
	})
	workbook, err := OpenWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	var failure *ReadError
	for _, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			if !errors.As(err, &failure) || failure.Code != CodeClosed {
				t.Fatalf("got %v", err)
			}
			break
		}
		count++
		if count == 1 {
			if err := workbook.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if failure == nil {
		t.Fatalf("a closed workbook must stop an open read (rows read: %d)", count)
	}
	for _, err := range workbook.Rows(ReadOptions{}) {
		if !errors.As(err, &failure) || failure.Code != CodeClosed {
			t.Fatalf("got %v", err)
		}
	}
	if err := workbook.Close(); err != nil {
		t.Fatal(err)
	}
}

func openFileDescriptors() (int, bool) {
	entries, err := os.ReadDir("/proc/self/fd")
	return len(entries), err == nil
}

func TestEarlyBreakLeavesNoOpenFile(t *testing.T) {
	path := writeTestFile(t, func(writer *Writer) {
		rows := make([]Row, 0, 20000)
		for index := 0; index < 20000; index++ {
			rows = append(rows, Row{Cells: []Cell{{Value: Text(fmt.Sprintf("Customer %d", index))}, {Value: Int(int64(index))}}})
		}
		if err := writer.WriteRows(rows); err != nil {
			t.Fatal(err)
		}
	})
	before, canCount := openFileDescriptors()
	count := 0
	for _, err := range ReadRows(path, ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		if count++; count == 10 {
			break
		}
	}
	for range ReadObjects(path, ReadOptions{}) {
		break
	}
	if after, _ := openFileDescriptors(); canCount && after != before {
		t.Errorf("open files: %d before, %d after", before, after)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("the file is still open: %v", err)
	}
}

func isolateTemporaryDirectory(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, directory)
	}
	return directory
}

func temporaryFiles(t *testing.T, directory string) []string {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

type failingReader struct {
	content []byte
	read    bool
}

func (r *failingReader) Read(buffer []byte) (int, error) {
	if r.read {
		return 0, errors.New("the source failed")
	}
	r.read = true
	return copy(buffer, r.content), nil
}

func TestStreamSourceRemovesItsTemporaryFile(t *testing.T) {
	good := buildTestXLSX(t, simpleSheetXML, buildOptions{})
	directory := isolateTemporaryDirectory(t)

	workbook, err := OpenWorkbookStream(bytes.NewReader(good))
	if err != nil {
		t.Fatal(err)
	}
	if len(temporaryFiles(t, directory)) != 1 {
		t.Fatalf("expected one temporary file, got %v", temporaryFiles(t, directory))
	}
	for range workbook.Rows(ReadOptions{}) {
		break
	}
	if err := workbook.Close(); err != nil {
		t.Fatal(err)
	}
	if names := temporaryFiles(t, directory); len(names) != 0 {
		t.Errorf("after break and Close: %v", names)
	}

	if _, err := OpenWorkbookStream(bytes.NewReader([]byte("not a zip file at all, only text"))); err == nil {
		t.Fatal("a stream that is not a zip must fail")
	}
	if names := temporaryFiles(t, directory); len(names) != 0 {
		t.Errorf("after a bad file: %v", names)
	}

	_, err = OpenWorkbookStream(&failingReader{content: good[:100]})
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeIO || !strings.Contains(failure.Message, "temporary file") {
		t.Fatalf("got %v", err)
	}
	if names := temporaryFiles(t, directory); len(names) != 0 {
		t.Errorf("after a failing source: %v", names)
	}

	split, err := OpenWorkbookStream(io.MultiReader(bytes.NewReader(good[:10]), bytes.NewReader(good[10:])))
	if err != nil {
		t.Fatal(err)
	}
	split.Close()
}

func TestConcurrentReadersShareOneWorkbook(t *testing.T) {
	path := writeTestFile(t, func(writer *Writer) {
		rows := make([]Row, 0, 5000)
		for index := 0; index < 5000; index++ {
			rows = append(rows, Row{Cells: []Cell{{Value: Text(fmt.Sprintf("Customer %d", index))}, {Value: Int(int64(index))}}})
		}
		if err := writer.WriteRows(rows); err != nil {
			t.Fatal(err)
		}
	})
	workbook, err := OpenWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	results := make(chan int, 4)
	for range 4 {
		go func() {
			count := 0
			for _, err := range workbook.Rows(ReadOptions{Location: time.UTC}) {
				if err != nil {
					count = -1
					break
				}
				count++
			}
			results <- count
		}()
	}
	for range 4 {
		if count := <-results; count != 5000 {
			t.Errorf("got %d rows", count)
		}
	}
}

func TestNoGoroutinesRemainAfterReads(t *testing.T) {
	before := runtime.NumGoroutine()
	file := buildTestXLSX(t, simpleSheetXML, buildOptions{})
	for range 20 {
		collectRows(t, file, ReadOptions{})
	}
	if after := runtime.NumGoroutine(); after > before {
		t.Errorf("goroutines: %d before, %d after", before, after)
	}
}

func TestNegativeSourceSizeIsNotAWorkbook(t *testing.T) {
	_, err := OpenWorkbookReader(bytes.NewReader(nil), -1)
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeNotZip {
		t.Errorf("got %v", err)
	}
}

func TestMissingSharedStringsAndStylesPartsAreOptional(t *testing.T) {
	omitted := []string{"xl/sharedStrings.xml", "xl/styles.xml"}
	options := buildOptions{sharedStrings: testSharedStrings([]string{"a"}), styles: "<styleSheet/>", omitParts: omitted}
	numbers := collectRows(t, buildTestXLSX(t, testSheet(`<row r="1"><c r="A1"><v>1</v></c></row>`), options), ReadOptions{})
	if len(numbers) != 1 {
		t.Fatalf("got %d rows", len(numbers))
	}
	if number, ok := numbers[0].Values[0].AsNumber(); !ok || number != 1 {
		t.Errorf("got %v", numbers[0].Values[0])
	}
	sharedCell := buildTestXLSX(t, testSheet(`<row r="1"><c r="A1" t="s"><v>0</v></c></row>`), options)
	expectFailure(t, sharedCell, ReadOptions{}, CodeBadValue, "shared string 0, which does not exist")
}

func chartFirstWorkbook(t testing.TB) []byte {
	workbookXML := `<workbook xmlns="` + mainNamespace + `" xmlns:r="` + relNamespace + `"><sheets><sheet name="Chart1" sheetId="1" r:id="rId9"/>` +
		`<sheet name="Data" sheetId="2" r:id="rId1"/><sheet name=" " sheetId="3" state="veryHidden" r:id=""/></sheets></workbook>`
	return buildTestXLSX(t, testSheet(`<row r="1"><c r="A1"><v>5</v></c></row>`), buildOptions{
		workbook:      workbookXML,
		relationships: `<Relationship Id="rId9" Type="` + relNamespace + `/chartsheet" Target="chartsheets/sheet1.xml"/>`,
		extraParts:    [][2]string{{"xl/chartsheets/sheet1.xml", `<chartsheet xmlns="` + mainNamespace + `"/>`}},
	})
}

func TestSheetTypesAndTheFirstWorksheetDefault(t *testing.T) {
	file := chartFirstWorkbook(t)
	workbook := openTestWorkbook(t, file)
	want := []SheetInfo{
		{Name: "Chart1", Index: 0, State: SheetVisible, Type: SheetChartsheet},
		{Name: "Data", Index: 1, State: SheetVisible, Type: SheetWorksheet},
		{Name: " ", Index: 2, State: SheetVeryHidden, Type: SheetOther},
	}
	if !reflect.DeepEqual(workbook.Sheets(), want) {
		t.Fatalf("sheets %+v", workbook.Sheets())
	}
	chart := readFailure(t, file, ReadOptions{Sheet: SheetByName("Chart1")})
	if chart.Code != CodeUnsupported || chart.Message != `The sheet "Chart1" is a chart sheet. It has no rows.` {
		t.Errorf("chart sheet: %v", chart)
	}
	other := readFailure(t, file, ReadOptions{Sheet: SheetByIndex(2)})
	if other.Code != CodeUnsupported || !strings.Contains(other.Message, `The sheet " " is not a worksheet. It is a macro sheet, a dialog sheet or a sheet with no part`) {
		t.Errorf("other sheet: %v", other)
	}
	first := readFailure(t, file, ReadOptions{Sheet: SheetByIndex(0)})
	if first.Code != CodeUnsupported {
		t.Errorf("index 0: %v", first)
	}
	rows := collectRows(t, file, ReadOptions{})
	if len(rows) != 1 {
		t.Fatalf("got %d rows", len(rows))
	}
	if number, ok := rows[0].Values[0].AsNumber(); !ok || number != 5 {
		t.Errorf("got %v", rows[0].Values[0])
	}
}

func TestConversionOfAChartFirstWorkbookReadsTheFirstWorksheet(t *testing.T) {
	workbook := openTestWorkbook(t, chartFirstWorkbook(t))
	var output bytes.Buffer
	summary, err := workbook.ToCSV(&output, XlsxToCSVOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Sheet != "Data" || summary.Rows != 1 || output.String() != "5\r\n" {
		t.Errorf("summary %+v, output %q", summary, output.String())
	}
}

func TestElementsAfterTheSheetDataGiveNoRows(t *testing.T) {
	sheet := `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="` + mainNamespace + `" xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing">` +
		`<sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData>` +
		`<xdr:row>3</xdr:row><xdr:row>4</xdr:row><controls><xdr:from><xdr:row>7</xdr:row></xdr:from></controls></worksheet>`
	rows := collectRows(t, buildTestXLSX(t, sheet, buildOptions{}), ReadOptions{})
	if len(rows) != 1 || rows[0].Number != 1 {
		t.Fatalf("got %+v", rows)
	}
	blank := collectRows(t, buildTestXLSX(t, sheet, buildOptions{}), ReadOptions{BlankRows: true})
	if len(blank) != 1 {
		t.Fatalf("with BlankRows got %d rows", len(blank))
	}
}
