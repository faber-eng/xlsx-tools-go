package xlsx

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
)

const (
	damageSheetPart   = "xl/worksheets/sheet1.xml"
	damageSmallRows   = 0
	damageLargeRows   = 40000
	damageBadRowXML   = `<row r="99999999"><c r="A2"><v>1</v></c></row>`
	damageStopMessage = "the handler stops at the first element"
)

func damageSheetXML(badRow bool, fillerRows int) string {
	var rows strings.Builder
	rows.WriteString(`<row r="1">` + tplInline("A1", "{{m}}") + `</row>`)
	if badRow {
		rows.WriteString(damageBadRowXML)
	}
	random := rand.New(rand.NewPCG(7, 11))
	for index := 0; index < fillerRows; index++ {
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d" t="inlineStr"><is><t>%016x%016x%016x%016x</t></is></c></row>`, index+3, index+3, random.Uint64(), random.Uint64(), random.Uint64(), random.Uint64())
	}
	return `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData>` + rows.String() + `</sheetData></worksheet>`
}

func damagePackage(t testing.TB, sheet string) []byte {
	t.Helper()
	return tplPackage{
		deflate:   true,
		overrides: map[string]string{damageSheetPart: tplWorksheet},
		parts: map[string]string{
			"xl/workbook.xml":            `<?xml version="1.0"?><workbook xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`,
			"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/>`),
			damageSheetPart:              sheet,
		},
	}.build(t)
}

type damageChange struct {
	crc  bool
	size uint32
}

func damageEntry(t testing.TB, archive []byte, name string, change damageChange) []byte {
	t.Helper()
	result := bytes.Clone(archive)
	for offset := 0; offset+46 <= len(result); offset++ {
		if binary.LittleEndian.Uint32(result[offset:]) != centralSignature {
			continue
		}
		nameLength := int(binary.LittleEndian.Uint16(result[offset+28:]))
		if offset+46+nameLength > len(result) || string(result[offset+46:offset+46+nameLength]) != name {
			continue
		}
		if change.crc {
			binary.LittleEndian.PutUint32(result[offset+16:], binary.LittleEndian.Uint32(result[offset+16:])^0x5a5a5a5a)
		}
		if change.size != 0 {
			binary.LittleEndian.PutUint32(result[offset+24:], change.size)
		}
		return result
	}
	t.Fatalf("no entry %s", name)
	return nil
}

type countingSource struct {
	data  []byte
	read  atomic.Int64
	after int64
	hook  func()
}

func (s *countingSource) ReadAt(buffer []byte, offset int64) (int, error) {
	count := copy(buffer, s.data[min(offset, int64(len(s.data))):])
	total := s.read.Add(int64(count))
	if s.hook != nil && total > s.after {
		hook := s.hook
		s.hook = nil
		hook()
	}
	if count < len(buffer) {
		return count, io.EOF
	}
	return count, nil
}

func damageReadCode(data []byte, stopAfter int) (string, int64) {
	source := &countingSource{data: data}
	return damageReadSource(source, stopAfter)
}

func damageReadSource(source *countingSource, stopAfter int) (string, int64) {
	workbook, err := OpenWorkbookReader(source, int64(len(source.data)))
	if err != nil {
		return damageCode(err), source.read.Load()
	}
	defer workbook.Close()
	count := 0
	for row, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			return damageCode(err), source.read.Load()
		}
		_ = row
		count++
		if stopAfter > 0 && count >= stopAfter {
			break
		}
	}
	return "ok", source.read.Load()
}

func damageCode(err error) string {
	var readFailure *ReadError
	if errors.As(err, &readFailure) {
		return string(readFailure.Code)
	}
	var templateFailure *TemplateError
	if errors.As(err, &templateFailure) {
		return string(templateFailure.Code)
	}
	return "other: " + err.Error()
}

func damageOpenCode(t testing.TB, data []byte) string {
	t.Helper()
	template, err := tplOpen(t, data, TemplateOptions{})
	if err != nil {
		return damageCode(err)
	}
	template.Close()
	return "ok"
}

func TestTheLargeSheetOfTheDamageTestsIsMoreThanFourInflateBlocks(t *testing.T) {
	if len(damageSheetXML(true, damageLargeRows)) < 4*65536 {
		t.Fatal("the sheet is too small")
	}
}

func TestABadRowInAnEntryWithAGoodCRCGivesTheErrorOfTheRow(t *testing.T) {
	for _, filler := range []int{damageSmallRows, damageLargeRows} {
		source := damagePackage(t, damageSheetXML(true, filler))
		if got, _ := damageReadCode(source, 0); got != "BAD_VALUE" {
			t.Errorf("read %d: got %s", filler, got)
		}
		if got := damageOpenCode(t, source); got != "BAD_VALUE" {
			t.Errorf("open %d: got %s", filler, got)
		}
	}
}

func TestABadRowInAnEntryWithABadCRCGivesBadZipAlsoInTheFirstOfManyBlocks(t *testing.T) {
	for _, filler := range []int{damageSmallRows, damageLargeRows} {
		source := damageEntry(t, damagePackage(t, damageSheetXML(true, filler)), damageSheetPart, damageChange{crc: true})
		if got, _ := damageReadCode(source, 0); got != "BAD_ZIP" {
			t.Errorf("read %d: got %s", filler, got)
		}
		if got := damageOpenCode(t, source); got != "BAD_ZIP" {
			t.Errorf("open %d: got %s", filler, got)
		}
	}
}

func TestAnEntryWithABadCRCAndNoOtherProblemGivesBadZip(t *testing.T) {
	source := damageEntry(t, damagePackage(t, damageSheetXML(false, damageLargeRows)), damageSheetPart, damageChange{crc: true})
	if got, _ := damageReadCode(source, 0); got != "BAD_ZIP" {
		t.Errorf("read: got %s", got)
	}
	if got := damageOpenCode(t, source); got != "BAD_ZIP" {
		t.Errorf("open: got %s", got)
	}
}

func TestACallerThatStopsEarlyDoesNotReadTheRestOfADamagedEntry(t *testing.T) {
	good := damagePackage(t, damageSheetXML(true, damageLargeRows))
	source := damageEntry(t, good, damageSheetPart, damageChange{crc: true})
	got, bytesRead := damageReadCode(source, 1)
	if got != "ok" {
		t.Fatalf("got %s", got)
	}
	if bytesRead > int64(len(source))/4 {
		t.Fatalf("the stop read %d of %d bytes", bytesRead, len(source))
	}
}

func TestASizeLimitDuringTheReadOfTheRestKeepsTheErrorOfTheData(t *testing.T) {
	source := damageEntry(t, damagePackage(t, damageSheetXML(true, damageLargeRows)), damageSheetPart, damageChange{crc: true, size: 3 * 65536})
	if got, _ := damageReadCode(source, 0); got != "BAD_VALUE" {
		t.Errorf("read: got %s", got)
	}
	if got := damageOpenCode(t, source); got != "BAD_VALUE" {
		t.Errorf("open: got %s", got)
	}
}

func TestClosingTheWorkbookStopsTheReadOfTheRestAndKeepsTheErrorOfTheData(t *testing.T) {
	data := damagePackage(t, damageSheetXML(true, damageLargeRows))
	source := &countingSource{data: data}
	workbook, err := OpenWorkbookReader(source, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	source.after = source.read.Load() + 150*1024
	source.hook = func() { workbook.closed.Store(true) }
	for _, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			if got := damageCode(err); got != "BAD_VALUE" {
				t.Fatalf("got %s", got)
			}
			break
		}
	}
	if source.hook != nil {
		t.Fatal("the read never reached the hook")
	}
	if bytesRead := source.read.Load(); bytesRead > int64(len(data))/4 {
		t.Fatalf("the read took %d of %d bytes after the close", bytesRead, len(data))
	}
}

type stopHandler struct {
	err error
}

func (stopHandler) wantsText() bool                     { return false }
func (h stopHandler) open([]byte, *xmlAttributes) error { return h.err }
func (stopHandler) text([]byte) error                   { return nil }
func (stopHandler) close([]byte) error                  { return nil }

func TestClosingTheTemplateStopsTheReadOfTheRestOfAPart(t *testing.T) {
	data := damagePackage(t, damageSheetXML(false, damageLargeRows))
	source := &countingSource{data: data}
	closed := new(atomic.Bool)
	archive, err := openZipArchive(source, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	source.after = source.read.Load() + 150*1024
	source.hook = func() { closed.Store(true) }
	failure := templateError(TemplateNoArea, damageStopMessage)
	_, err = scanArchivePart(archive, closed, damageSheetPart, stopHandler{err: failure}, true)
	if !errors.Is(err, failure) {
		t.Fatalf("got %v", err)
	}
	if source.hook != nil {
		t.Fatal("the read never reached the hook")
	}
	if bytesRead := source.read.Load(); bytesRead > int64(len(data))/4 {
		t.Fatalf("the read took %d of %d bytes after the close", bytesRead, len(data))
	}
}

func TestEveryContentErrorOfAPartReadsTheRestOfTheEntry(t *testing.T) {
	good := damagePackage(t, damageSheetXML(false, damageLargeRows))
	bad := damageEntry(t, good, damageSheetPart, damageChange{crc: true})
	cases := []struct {
		label   string
		failure error
		want    string
	}{
		{"BAD_XML", readError(CodeBadXML, "x"), "BAD_ZIP"},
		{"BAD_VALUE", readError(CodeBadValue, "x"), "BAD_ZIP"},
		{"LIMIT", readError(CodeLimit, "x"), "BAD_ZIP"},
		{"UNSUPPORTED", readError(CodeUnsupported, "x"), "BAD_ZIP"},
		{"MISSING_PART", readError(CodeMissingPart, "x"), "BAD_ZIP"},
		{"NO_AREA", templateError(TemplateNoArea, "x"), "BAD_ZIP"},
		{"BAD_AREA", templateError(TemplateBadArea, "x"), "BAD_ZIP"},
		{"NO_KEYS", templateError(TemplateNoKeys, "x"), "BAD_ZIP"},
		{"UNSUPPORTED_FEATURE", templateError(TemplateUnsupportedFeature, "x"), "BAD_ZIP"},
		{"MACROS", templateError(TemplateMacros, "x"), "BAD_ZIP"},
		{"ACTIVE_CONTENT", templateError(TemplateActiveContent, "x"), "BAD_ZIP"},
		{"MISSING_VALUE", templateError(TemplateMissingValue, "x"), "MISSING_VALUE"},
		{"AREA_ORDER", templateError(TemplateAreaOrder, "x"), "AREA_ORDER"},
		{"UNKNOWN_KEYS", templateError(TemplateUnknownKeys, "x"), "UNKNOWN_KEYS"},
		{"CLOSED", readError(CodeClosed, "x"), "CLOSED"},
		{"IO", readError(CodeIO, "x"), "IO"},
		{"ENCRYPTED", readError(CodeEncrypted, "x"), "ENCRYPTED"},
		{"NOT_ZIP", readError(CodeNotZip, "x"), "NOT_ZIP"},
		{"a plain error", errors.New("x"), "other: x"},
	}
	for _, item := range cases {
		archive, err := openZipArchive(bytes.NewReader(bad), int64(len(bad)))
		if err != nil {
			t.Fatal(err)
		}
		_, err = scanArchivePart(archive, new(atomic.Bool), damageSheetPart, stopHandler{err: item.failure}, true)
		if got := damageCode(err); got != item.want {
			t.Errorf("%s: got %s, want %s", item.label, got, item.want)
		}
	}
}

func TestADataErrorWithAGoodCRCKeepsTheDataErrorForEveryContentCode(t *testing.T) {
	good := damagePackage(t, damageSheetXML(false, damageSmallRows))
	archive, err := openZipArchive(bytes.NewReader(good), int64(len(good)))
	if err != nil {
		t.Fatal(err)
	}
	failure := readError(CodeBadValue, "x")
	_, err = scanArchivePart(archive, new(atomic.Bool), damageSheetPart, stopHandler{err: failure}, true)
	if !errors.Is(err, failure) {
		t.Fatalf("got %v", err)
	}
}

func TestTheReadOfTheRestWorksWithReadsOfOneByte(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		data := damagePackage(t, damageSheetXML(true, damageSmallRows))
		want := "BAD_VALUE"
		if damaged {
			data = damageEntry(t, data, damageSheetPart, damageChange{crc: true})
			want = "BAD_ZIP"
		}
		archive, err := openZipArchive(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		entry, _ := archive.find(damageSheetPart)
		reader, err := archive.open(entry, new(atomic.Bool))
		if err != nil {
			t.Fatal(err)
		}
		reader.source = iotest.OneByteReader(reader.source)
		failure := readError(CodeBadValue, "x")
		got := preferDamage(reader, failure)
		if damageCode(got) != want {
			t.Errorf("damaged %v: got %v", damaged, got)
		}
		reader.Close()
	}
}

func TestEveryConsumerOfAnEntryReaderGetsTheLastBytesWithTheEndOfTheEntry(t *testing.T) {
	data := damagePackage(t, damageSheetXML(false, damageSmallRows))
	archive, err := openZipArchive(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := archive.find(damageSheetPart)
	reader, err := archive.open(entry, new(atomic.Bool))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	reader.source = &finalDataReader{source: reader.source}
	handler := &textCollector{}
	if err := newStrictXMLScanner(handler, damageSheetPart).scan(reader); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(handler.collected.String(), "{{m}}") {
		t.Fatalf("the scan lost text: %q", handler.collected.String())
	}
}

type textCollector struct {
	collected strings.Builder
}

func (*textCollector) wantsText() bool                   { return true }
func (*textCollector) open([]byte, *xmlAttributes) error { return nil }
func (c *textCollector) text(text []byte) error {
	c.collected.Write(text)
	return nil
}
func (*textCollector) close([]byte) error { return nil }

type finalDataReader struct {
	source io.Reader
	data   []byte
	loaded bool
}

func (r *finalDataReader) Read(buffer []byte) (int, error) {
	if !r.loaded {
		r.loaded = true
		data, err := io.ReadAll(r.source)
		if err != nil {
			return 0, err
		}
		r.data = data
	}
	count := copy(buffer, r.data)
	r.data = r.data[count:]
	if len(r.data) == 0 {
		return count, io.EOF
	}
	return count, nil
}

func TestTheRewriterKeepsTheLastBytesThatComeWithTheEndOfTheEntry(t *testing.T) {
	text := damageSheetXML(false, 200)
	handler := &xmlRewriteHandler{
		open:  func([]byte, *xmlAttributes, *xmlTagEdit) error { return nil },
		close: func([]byte, *xmlTagEdit) error { return nil },
	}
	var output bytes.Buffer
	source := &finalDataReader{source: strings.NewReader(text)}
	if err := rewriteXMLStrict(source, handler, damageSheetPart, &output); err != nil {
		t.Fatal(err)
	}
	if output.String() != text {
		t.Fatalf("the output has %d bytes, want %d", output.Len(), len(text))
	}
}

func damageSharedStringsPackage(t testing.TB) []byte {
	t.Helper()
	var items strings.Builder
	items.WriteString(`<si><t>&boom;</t></si>`)
	random := rand.New(rand.NewPCG(3, 5))
	for index := 0; index < 3000; index++ {
		fmt.Fprintf(&items, `<si><t>%016x%016x</t></si>`, random.Uint64(), random.Uint64())
	}
	sharedStrings := `<?xml version="1.0"?><sst xmlns="` + tplMainNS + `" count="3001" uniqueCount="3001">` + items.String() + `</sst>`
	sheet := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData><row r="1"><c r="A1" t="s"><v>1</v></c></row></sheetData></worksheet>`
	return tplPackage{
		deflate: true,
		overrides: map[string]string{
			damageSheetPart:        tplWorksheet,
			"xl/sharedStrings.xml": tplCT + ".spreadsheetml.sharedStrings+xml",
		},
		parts: map[string]string{
			"xl/workbook.xml":            `<?xml version="1.0"?><workbook xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`,
			"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/sharedStrings" Target="sharedStrings.xml"/>`),
			damageSheetPart:              sheet,
			"xl/sharedStrings.xml":       sharedStrings,
		},
	}.build(t)
}

func TestADamagedPartThatTheReaderScansBesideTheSheetGivesBadZip(t *testing.T) {
	good := damageSharedStringsPackage(t)
	if got, _ := damageReadCode(good, 0); got != "BAD_XML" {
		t.Errorf("good CRC: got %s", got)
	}
	bad := damageEntry(t, good, "xl/sharedStrings.xml", damageChange{crc: true})
	if got, _ := damageReadCode(bad, 0); got != "BAD_ZIP" {
		t.Errorf("bad CRC: got %s", got)
	}
}

func TestTheUnboundPrefixCheckComesBeforeTheExpandedNameCheckAlsoInAnOpenTag(t *testing.T) {
	inside := `<a z:y="1" xmlns:p="u" xmlns:q="u" p:x="1" q:x="2"></a>`
	got := strictOpenMessage(t, strictPackageWith(t, strictWorkbookText(inside)))
	if got != "BAD_XML "+messageUnbound {
		t.Fatalf("got %q", got)
	}
}

type emptyReadSource struct{ reads int }

func (s *emptyReadSource) Read([]byte) (int, error) {
	s.reads++
	return 0, nil
}

func TestTheReadOfTheRestStopsWhenTheEntryGivesOnlyEmptyReads(t *testing.T) {
	source := &emptyReadSource{}
	reader := &entryReader{name: "x", source: source, closed: new(atomic.Bool), expected: 10}
	failure := readError(CodeBadValue, "x")
	if got := preferDamage(reader, failure); got != failure {
		t.Fatalf("got %v", got)
	}
	if source.reads != maxEmptyXMLReads+1 {
		t.Fatalf("reads %d", source.reads)
	}
}
