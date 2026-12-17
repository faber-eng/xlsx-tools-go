package xlsx

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type damagedXls struct {
	name string
	file []byte
	code ReadErrorCode
}

func xlsNumberRows(count int) [][]byte {
	records := make([][]byte, count)
	for row := range records {
		records[row] = xNumber(row, 0, float64(row), 0)
	}
	return records
}

func xlsFailure(t testing.TB, file []byte, options ReadOptions) *ReadError {
	t.Helper()
	return readFailure(t, file, options)
}

func patchFAT(file []byte, sector int, value uint32) []byte {
	layout := cfbLayout(file)
	return patchUint32(file, (int(layout.fatSectors[0])+1)*layout.sectorSize+sector*4, value)
}

func directoryEntryOffset(file []byte, entry int) int {
	layout := cfbLayout(file)
	return (int(layout.directoryStart)+1)*layout.sectorSize + entry*128
}

func offsetOfRecord(t testing.TB, stream []byte, id uint16, occurrence int) int {
	t.Helper()
	seen := 0
	for position := 0; position+4 <= len(stream); position += 4 + int(le.Uint16(stream[position+2:])) {
		if le.Uint16(stream[position:]) == id {
			if seen == occurrence {
				return position
			}
			seen++
		}
	}
	t.Fatal("record not found")
	return 0
}

func counts(total uint32) []byte {
	buffer := make([]byte, 8)
	le.PutUint32(buffer, total)
	le.PutUint32(buffer[4:], total)
	return buffer
}

func withWorkbookStream(stream []byte) []byte {
	return buildCfb([]cfbStreamSpec{{name: "Workbook", data: stream}}, cfbOptions{hasMinimum: true})
}

func TestDamagedXlsFilesFailWithTheirCodes(t *testing.T) {
	base := simpleXls(xlsNumberRows(600), xlsSpec{})
	baseStream := buildWorkbookStream(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: xlsNumberRows(600)}}})
	layout := cfbLayout(base)
	var damaged []damagedXls
	add := func(name string, file []byte, code ReadErrorCode, message string, options ReadOptions) {
		damaged = append(damaged, damagedXls{name, file, code})
		t.Run(name, func(t *testing.T) {
			failure := xlsFailure(t, file, options)
			if failure.Code != code || !strings.Contains(failure.Message, message) {
				t.Errorf("got %s %q, want %s containing %q", failure.Code, failure.Message, code, message)
			}
		})
	}
	nested := make([][]byte, 17)
	for level := range nested {
		nested[level] = bofRecord(0x0020, 0x0600)
	}
	sstEnds := biffRecord(0x00fc, append(append(counts(1), 10, 0, 0), []byte("abc")...))
	hugeExt := append([]byte{1, 0, 0x04, 0xf0, 0xff, 0xff, 0xff}, 'a')
	hugeExtFile := simpleXls([][]byte{xNumber(0, 0, 1, 0)}, xlsSpec{sst: [][]byte{biffRecord(0x00fc, append(counts(1), hugeExt...))}})
	sheetStart := offsetOfRecord(t, buildWorkbookStream(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: [][]byte{xNumber(0, 0, 1, 0)}}}}), 0x0809, 1)
	notBOF := buildWorkbookStream(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: [][]byte{xNumber(0, 0, 1, 0)}}}})
	le.PutUint16(notBOF[sheetStart:], 0x0203)
	afterWindow := xlsNumberRows(1100)
	afterWindow = append(afterWindow, xNumber(0, 1, 1, 0))
	bad := ReadOptions{}

	add("filepass", simpleXls([][]byte{xNumber(0, 0, 1, 0)}, xlsSpec{filepass: true}), CodeEncrypted, "The .xls file is encrypted", bad)
	add("no workbook stream", buildCfb([]cfbStreamSpec{{name: "SummaryInformation", data: make([]byte, 5000)}}, cfbOptions{}), CodeMissingPart, "no Workbook stream", bad)
	add("encrypted package", buildCfb([]cfbStreamSpec{{name: "EncryptionInfo", data: make([]byte, 100)}, {name: "EncryptedPackage", data: make([]byte, 5000)}}, cfbOptions{}), CodeEncrypted, "encrypted .xlsx file", bad)
	add("biff5 book", buildCfb([]cfbStreamSpec{{name: "Book", data: make([]byte, 5000)}}, cfbOptions{}), CodeUnsupported, "BIFF5", bad)
	add("biff5 bof", simpleXls([][]byte{xNumber(0, 0, 1, 0)}, xlsSpec{biffVersion: 0x0500}), CodeUnsupported, "BIFF5", bad)
	for _, id := range []uint16{0x0009, 0x0209, 0x0409} {
		file := append([]byte{byte(id), byte(id >> 8), 6, 0, 0, 0, 0x10, 0, 0, 0}, make([]byte, 100)...)
		add("raw biff", file, CodeUnsupported, "Excel 2.x, 3.x or 4.x", bad)
	}
	add("generic xml", []byte(`<?xml version="1.0"?><data><item/></data>`), CodeUnsupported, "not a SpreadsheetML 2003 workbook", bad)
	add("below 512 bytes", append(append([]byte{}, compoundFileMagic...), make([]byte, 100)...), CodeBadXLS, "too small", bad)
	add("byte order", patchUint16(base, 28, 0xfeff), CodeBadXLS, "byte order mark", bad)
	add("sector size", patchUint16(base, 30, 10), CodeBadXLS, "sector size", bad)
	add("mini sector size", patchUint16(base, 32, 7), CodeBadXLS, "mini sector size", bad)
	add("mini cutoff", patchUint32(base, 56, 1000), CodeBadXLS, "mini stream cutoff", bad)
	add("fat chain loop", patchFAT(base, 4, 3), CodeBadXLS, "loop in the Workbook chain", bad)
	add("directory chain loop", patchFAT(base, int(layout.directoryStart), layout.directoryStart), CodeBadXLS, "loop in the directory chain", bad)
	add("directory tree loop", patchUint32(base, directoryEntryOffset(base, 1)+72, 1), CodeBadXLS, "loop in the directory chain", bad)
	add("sector past the end", patchFAT(base, 6, 0x00abcdef), CodeBadXLS, "sector 11259375, which is outside the file", bad)
	add("special sector value", patchFAT(base, 6, 0xfffffffd), CodeBadXLS, "sector 0xFFFFFFFD", bad)
	add("fat count above the file", patchUint32(base, 44, 5000), CodeBadXLS, "declares 5000 FAT sectors", bad)
	add("more than 65536 fat sectors", patchUint32(base, 44, 70000), CodeLimit, "more than 65536 FAT sectors", bad)
	add("stream size above the file", patchUint32(base, directoryEntryOffset(base, 1)+120, 0x7fffffff), CodeBadXLS, "more than the file can hold", bad)
	add("chain shorter than the size", patchFAT(base, 8, 0xfffffffe), CodeBadXLS, "ends before its declared size", bad)
	add("truncated file", base[:512+512*8+100], CodeBadXLS, "", bad)
	add("record over 8224 bytes", simpleXls([][]byte{xNumber(0, 0, 1, 0), biffRecord(0x00ab, make([]byte, biffMaxRecordBytes+1))}, xlsSpec{}), CodeBadXLS, "longer than 8224 bytes", bad)
	add("truncated record", withWorkbookStream(baseStream[:len(baseStream)-2]), CodeBadXLS, "ends inside a record", bad)
	add("short MULRK", simpleXls([][]byte{biffRecord(0x00bd, make([]byte, 11))}, xlsSpec{}), CodeBadXLS, "record 0x00BD at byte", bad)
	add("SST ends inside a string", simpleXls([][]byte{xNumber(0, 0, 1, 0)}, xlsSpec{sst: [][]byte{sstEnds}}), CodeBadXLS, "shared string table ends inside a string", bad)
	add("huge cbExtRst", hugeExtFile, CodeBadXLS, "shared string table ends inside a string", bad)
	add("sheet offset outside the stream", withWorkbookStream(patchUint32(baseStream, offsetOfRecord(t, baseStream, 0x0085, 0)+4, 0x00ffffff)), CodeBadXLS, "starts at byte 16777215, outside the Workbook stream", bad)
	add("sheet without EOF", withWorkbookStream(baseStream[:len(baseStream)-4]), CodeBadXLS, "ends before its EOF record", bad)
	add("first record not BOF", withWorkbookStream(notBOF), CodeBadXLS, "does not start with a BOF record", bad)
	add("nested substreams", simpleXls(nested, xlsSpec{}), CodeBadXLS, "nested more than 16 levels deep", bad)
	add("cell past column 256", simpleXls([][]byte{xNumber(0, 256, 1, 0)}, xlsSpec{}), CodeBadXLS, "Row 1 has a cell in column 257, past the .xls limit of 256 columns", bad)
	add("cell after the sort window", simpleXls(afterWindow, xlsSpec{}), CodeUnsupported, "reader sorts 1024 rows at most", bad)
	add("non-finite number", simpleXls([][]byte{xNumber(0, 0, 1, 0), xNumber(0, 1, math.Inf(1), 0)}, xlsSpec{}), CodeBadValue, "Cell B1 is not valid: the number is not finite", bad)
	add("missing shared string", simpleXls([][]byte{xLabelSST(0, 0, 5, 0)}, xlsSpec{}), CodeBadValue, "Cell A1 is not valid: it points to the shared string 5, which does not exist", bad)

	t.Run("each damaged file fails the same for every source", func(t *testing.T) {
		directory := t.TempDir()
		for _, item := range damaged {
			path := filepath.Join(directory, "damaged.xls")
			if err := os.WriteFile(path, item.file, 0o600); err != nil {
				t.Fatal(err)
			}
			if code := openOrReadCode(OpenWorkbook(path)); code != item.code {
				t.Errorf("%s path: %s", item.name, code)
			}
			streamed, err := OpenWorkbookStream(&chunkReader{data: item.file, size: 5000})
			if code := openOrReadCode(streamed, err); code != item.code {
				t.Errorf("%s stream: %s", item.name, code)
			}
		}
	})
}

func openOrReadCode(workbook *Workbook, err error) ReadErrorCode {
	if err == nil {
		defer workbook.Close()
		for _, rowErr := range workbook.Rows(ReadOptions{}) {
			if rowErr != nil {
				err = rowErr
				break
			}
		}
	}
	var failure *ReadError
	if errors.As(err, &failure) {
		return failure.Code
	}
	return "NONE"
}

func TestDIFATChainLoopFails(t *testing.T) {
	big := buildCfb([]cfbStreamSpec{{name: "Workbook", data: make([]byte, 200000)}}, cfbOptions{})
	lastSector := (len(big)-512)/512 - 1
	file := patchUint32(big, 44, 300)
	file = patchUint32(file, 68, uint32(lastSector))
	file = patchUint32(file, 72, 5)
	for index := 0; index < 109; index++ {
		file = patchUint32(file, 76+index*4, 0)
	}
	file = patchUint32(file, (lastSector+1)*512+508, uint32(lastSector))
	failure := xlsFailure(t, file, ReadOptions{})
	if failure.Code != CodeBadXLS || !strings.Contains(failure.Message, "loop in the DIFAT chain") {
		t.Errorf("got %v", failure)
	}
}

func TestMoreThan65536DirectoryEntriesFails(t *testing.T) {
	big := buildCfb([]cfbStreamSpec{{name: "Workbook", data: make([]byte, 9000000)}}, cfbOptions{version: 4})
	failure := xlsFailure(t, patchUint32(big, 48, 4), ReadOptions{})
	if failure.Code != CodeLimit || !strings.Contains(failure.Message, "more than 65536 directory entries") {
		t.Errorf("got %v", failure)
	}
}

func TestMoreThanOneMillionXFRecordsFails(t *testing.T) {
	records := make([]byte, 8*1000001)
	for index := 0; index < 1000001; index++ {
		le.PutUint16(records[index*8:], 0x00e0)
		le.PutUint16(records[index*8+2:], 4)
	}
	file := simpleXls([][]byte{xNumber(0, 0, 1, 0)}, xlsSpec{xfFormats: []int{}, extraGlobals: [][]byte{records}})
	failure := xlsFailure(t, file, ReadOptions{})
	if failure.Code != CodeLimit || !strings.Contains(failure.Message, "more than 1000000 cell styles") {
		t.Errorf("got %v", failure)
	}
}

func TestMoreThan4096SheetsFails(t *testing.T) {
	sheets := make([]xlsSheetSpec, 4097)
	for index := range sheets {
		sheets[index] = xlsSheetSpec{name: "S" + strings.Repeat("x", index%5)}
	}
	failure := xlsFailure(t, buildXls(xlsSpec{sheets: sheets}, cfbOptions{}), ReadOptions{})
	if failure.Code != CodeLimit || !strings.Contains(failure.Message, "more than 4096 sheets") {
		t.Errorf("got %v", failure)
	}
}

func TestHugeSSTCountAllocatesNothing(t *testing.T) {
	strs := append(append([]byte{2, 0, 0}, 'a', 'b'), 2, 0, 0, 'c', 'd')
	file := simpleXls([][]byte{xLabelSST(0, 0, 1, 0)}, xlsSpec{sst: [][]byte{biffRecord(0x00fc, append(counts(0xffffffff), strs...))}})
	before := heapAfterGC()
	expectXlsRows(t, file, ReadOptions{}, valuesRow("cd"))
	if grown := int64(heapAfterGC()) - int64(before); grown > 2000000 {
		t.Errorf("the heap grew by %d bytes", grown)
	}
}

func TestSortWindowOverTheTextLimitFlushesAndStaysBounded(t *testing.T) {
	var rows []int
	conversion := rowConversion{location: time.UTC, yield: func(row ReadRow, _ error) bool {
		rows = append(rows, row.Number)
		return true
	}}
	handler := newXlsSheetRows(conversion, "Data")
	offset := int64(0)
	feed := func(record []byte) {
		if err := handler.record(le.Uint16(record), record[4:], offset); err != nil {
			t.Fatal(err)
		}
		offset += int64(len(record))
	}
	feed(bofRecord(0x0010, 0x0600))
	text := strings.Repeat("x", 60000)
	firstFlush := -1
	for row := 0; row < 200; row++ {
		for column := 0; column < 8; column++ {
			feed(xLabel(row, column, text, 0))
		}
		if firstFlush == -1 && len(rows) > 0 {
			firstFlush = row
		}
	}
	if firstFlush < 100 || firstFlush > 160 {
		t.Errorf("the first flush came at row %d", firstFlush)
	}
	for index, number := range rows {
		if number != index+1 {
			t.Fatalf("row %d has number %d", index, number)
		}
	}
	feed(eofRecord)
	if len(rows) != 200 {
		t.Errorf("%d rows", len(rows))
	}
}

func TestSortWindowHolds1024Rows(t *testing.T) {
	inside := xlsNumberRows(1024)
	inside = append(inside, xNumber(0, 1, 1, 0))
	rows := collectRows(t, simpleXls(inside, xlsSpec{}), ReadOptions{})
	if len(rows) != 1024 || len(rows[0].Values) != 2 {
		t.Errorf("%d rows, first %v", len(rows), textsOf(rows[0].Values))
	}
}

func TestRowOfLongestTextsStaysUnderTheLimit(t *testing.T) {
	strs := make([]sstString, 256)
	cells := make([][]byte, 256)
	for column := range strs {
		strs[column] = sstString{text: strings.Repeat(string(rune('a'+column%26)), 65535)}
		cells[column] = xLabelSST(0, column, column, 0)
	}
	file := simpleXls(cells, xlsSpec{sst: sstRecords(strs, sstOptions{})})
	rows := collectRows(t, file, ReadOptions{})
	total := 0
	for _, value := range rows[0].Values {
		text, _ := value.AsText()
		total += len(text)
	}
	if len(rows) != 1 || total != 256*65535 || total >= maxRowTextBytes {
		t.Errorf("%d rows, %d bytes", len(rows), total)
	}
}

func TestMaxUncompressedBytesCountsXlsStreamReads(t *testing.T) {
	base := simpleXls(xlsNumberRows(600), xlsSpec{})
	stream := buildWorkbookStream(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: xlsNumberRows(600)}}})
	_, err := OpenWorkbookReader(bytes.NewReader(base), int64(len(base)), WithMaxUncompressedBytes(100))
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeLimit || !strings.Contains(failure.Message, "MaxUncompressedBytes") {
		t.Fatalf("open: %v", err)
	}
	workbook, err := OpenWorkbookReader(bytes.NewReader(base), int64(len(base)), WithMaxUncompressedBytes(int64(float64(len(stream))*3.5)))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	rows := 0
	for _, rowErr := range workbook.Rows(ReadOptions{}) {
		if rowErr != nil {
			t.Fatal(rowErr)
		}
		rows++
	}
	if rows != 600 {
		t.Fatalf("%d rows", rows)
	}
	var second error
	for _, rowErr := range workbook.Rows(ReadOptions{}) {
		if rowErr != nil {
			second = rowErr
			break
		}
	}
	if !errors.As(second, &failure) || failure.Code != CodeLimit {
		t.Errorf("second read: %v", second)
	}
}

func TestClosedXlsWorkbookFailsAndCloseStopsAnOpenRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "long.xls")
	if err := os.WriteFile(path, simpleXls(xlsNumberRows(20000), xlsSpec{}), 0o600); err != nil {
		t.Fatal(err)
	}
	closedFirst, err := OpenWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := closedFirst.Close(); err != nil {
		t.Fatal(err)
	}
	if err := closedFirst.Close(); err != nil {
		t.Fatal(err)
	}
	for _, rowErr := range closedFirst.Rows(ReadOptions{}) {
		var failure *ReadError
		if !errors.As(rowErr, &failure) || failure.Code != CodeClosed {
			t.Errorf("closed read: %v", rowErr)
		}
		break
	}
	workbook, err := OpenWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	var stopped error
	for _, rowErr := range workbook.Rows(ReadOptions{}) {
		if rowErr != nil {
			stopped = rowErr
			break
		}
		rows++
		if rows == 1 {
			workbook.Close()
		}
	}
	var failure *ReadError
	if !errors.As(stopped, &failure) || failure.Code != CodeClosed || rows >= 20000 {
		t.Errorf("%d rows, %v", rows, stopped)
	}
}

func TestXlsStreamSourceLeavesNoTemporaryFile(t *testing.T) {
	directory := isolateTemporaryDirectory(t)
	file := simpleXls(xlsNumberRows(3000), xlsSpec{})
	read := func(source *chunkReader, stopAt int) {
		workbook, err := OpenWorkbookStream(source)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, rowErr := range workbook.Rows(ReadOptions{}) {
			if rowErr != nil {
				t.Fatal(rowErr)
			}
			count++
			if count == stopAt {
				break
			}
		}
		if err := workbook.Close(); err != nil {
			t.Fatal(err)
		}
	}
	read(&chunkReader{data: file, size: 1000}, 0)
	read(&chunkReader{data: file, size: 1000}, 5)
	if names := temporaryFiles(t, directory); len(names) != 0 {
		t.Errorf("temporary files %v", names)
	}
	if _, err := OpenWorkbookStream(&failingReader{content: file[:1000]}); err == nil {
		t.Error("the failing source did not fail")
	}
	if _, err := OpenWorkbookStream(&chunkReader{data: file[:700], size: 700}); err == nil {
		t.Error("the truncated source did not fail")
	}
	if _, err := OpenWorkbookStream(strings.NewReader("plain text, not a workbook")); err == nil {
		t.Error("the text source did not fail")
	}
	if names := temporaryFiles(t, directory); len(names) != 0 {
		t.Errorf("temporary files %v", names)
	}
}

func TestFailingFileCloseStillRemovesTheTemporaryFile(t *testing.T) {
	directory := isolateTemporaryDirectory(t)
	workbook, err := OpenWorkbookStream(&chunkReader{data: simpleXls(xlsNumberRows(100), xlsSpec{}), size: 5000})
	if err != nil {
		t.Fatal(err)
	}
	if names := temporaryFiles(t, directory); len(names) != 1 {
		t.Fatalf("temporary files %v", names)
	}
	workbook.file.Close()
	if err := workbook.Close(); err == nil {
		t.Error("the failing close did not report an error")
	}
	if names := temporaryFiles(t, directory); len(names) != 0 {
		t.Errorf("temporary files %v", names)
	}
}

func TestMaxSourceBytesOnEverySource(t *testing.T) {
	directory := isolateTemporaryDirectory(t)
	file := simpleXls(xlsNumberRows(100), xlsSpec{})
	limit := WithMaxSourceBytes(int64(len(file) - 1))
	exact := WithMaxSourceBytes(int64(len(file)))
	check := func(name string, err error) {
		t.Helper()
		var failure *ReadError
		if !errors.As(err, &failure) || failure.Code != CodeLimit || !strings.Contains(failure.Message, "MaxSourceBytes") {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), limit)
	check("reader", err)
	_, err = OpenWorkbookStream(&chunkReader{data: file, size: 1000}, limit)
	check("stream", err)
	path := filepath.Join(t.TempDir(), "source.xls")
	if err := os.WriteFile(path, file, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = OpenWorkbook(path, limit)
	check("path", err)
	for _, open := range []func() (*Workbook, error){
		func() (*Workbook, error) { return OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), exact) },
		func() (*Workbook, error) { return OpenWorkbookStream(&chunkReader{data: file, size: 1000}, exact) },
		func() (*Workbook, error) { return OpenWorkbook(path, exact) },
	} {
		workbook, err := open()
		if err != nil {
			t.Fatal(err)
		}
		workbook.Close()
	}
	if names := temporaryFiles(t, directory); len(names) != 0 {
		t.Errorf("temporary files %v", names)
	}
	if _, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), WithMaxSourceBytes(-1)); err == nil {
		t.Error("a negative limit must fail")
	}
}

func TestMaxSourceBytesStopsAnEndlessStream(t *testing.T) {
	directory := isolateTemporaryDirectory(t)
	produced := 0
	endless := readerFunc(func(buffer []byte) (int, error) {
		produced += len(buffer)
		for index := range buffer {
			buffer[index] = 1
		}
		return len(buffer), nil
	})
	_, err := OpenWorkbookStream(endless, WithMaxSourceBytes(100000))
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeLimit || !strings.Contains(failure.Message, "larger than 100000 bytes") {
		t.Fatalf("got %v", err)
	}
	if produced > 1000000 {
		t.Errorf("the source produced %d bytes", produced)
	}
	if names := temporaryFiles(t, directory); len(names) != 0 {
		t.Errorf("temporary files %v", names)
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(buffer []byte) (int, error) {
	return f(buffer)
}

func TestMiniFATCountAboveTheChainReadsTheMiniStream(t *testing.T) {
	small := withWorkbookStream(buildWorkbookStream(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: [][]byte{xNumber(0, 0, 7, 0)}}}}))
	if le.Uint32(small[64:]) == 0 {
		t.Fatal("the file has no MiniFAT")
	}
	for _, declared := range []uint32{17, 0xffffffff} {
		rows := collectRows(t, patchUint32(small, 64, declared), ReadOptions{})
		if len(rows) != 1 {
			t.Fatalf("declared %d: got %d rows", declared, len(rows))
		}
		if number, ok := rows[0].Values[0].AsNumber(); !ok || number != 7 {
			t.Errorf("declared %d: got %v", declared, rows[0].Values[0])
		}
	}
}

func TestBrokenMiniFATStillFailsWithBadXLS(t *testing.T) {
	small := withWorkbookStream(buildWorkbookStream(xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: [][]byte{xNumber(0, 0, 7, 0)}}}}))
	broken := patchUint32(small, 60, 0xfffffff0)
	failure := xlsFailure(t, broken, ReadOptions{})
	if failure.Code != CodeBadXLS {
		t.Errorf("got %s %q", failure.Code, failure.Message)
	}
}
