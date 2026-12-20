package xlsx

import (
	"bytes"
	"compress/flate"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
)

const (
	hostileInflateLimit = 256 << 20
	hostileSourceLimit  = 64 << 20
	hostileAreaRow      = 5
)

type zeroReaderAt struct{}

func (zeroReaderAt) ReadAt(p []byte, offset int64) (int, error) {
	clear(p)
	return len(p), nil
}

type hostileBody struct {
	compressed []byte
	size       uint32
	checksum   uint32
}

var (
	bombOnce sync.Once
	bombBody hostileBody
)

func hostileBombBody(t testing.TB) hostileBody {
	t.Helper()
	bombOnce.Do(func() {
		var packed bytes.Buffer
		writer, err := flate.NewWriter(&packed, flate.BestCompression)
		if err != nil {
			panic(err)
		}
		var checksum uint32
		var size int64
		write := func(chunk []byte) {
			writer.Write(chunk)
			checksum = crc32.Update(checksum, crc32.IEEETable, chunk)
			size += int64(len(chunk))
		}
		write([]byte(`<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData>`))
		block := bytes.Repeat([]byte(" "), 1<<20)
		for size < hostileInflateLimit+(1<<20) {
			write(block)
		}
		write([]byte(`<row r="5">` + tplInline("A5", "{{x}}") + `</row></sheetData></worksheet>`))
		writer.Close()
		bombBody = hostileBody{compressed: packed.Bytes(), size: uint32(size), checksum: checksum}
	})
	return bombBody
}

func hostileBombZip(t testing.TB, declaredSize *uint32) []byte {
	t.Helper()
	body := hostileBombBody(t)
	base := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{}).build(t)
	seed := seedFromPackage(t, "bomb", base, TemplateOptions{}, nil)
	var specs []rawSpec
	for _, entry := range seed.entries {
		if entry.name == "xl/worksheets/sheet1.xml" {
			continue
		}
		specs = append(specs, rawSpec{name: entry.name, data: entry.data})
	}
	specs = append(specs, rawSpec{
		name:   "xl/worksheets/sheet1.xml",
		data:   body.compressed,
		method: 8,
		crc:    uint32Pointer(body.checksum),
		size:   declaredSize,
	})
	if declaredSize == nil {
		specs[len(specs)-1].size = uint32Pointer(body.size)
	}
	return buildRawZip(specs, false)
}

func hostileOpenError(t testing.TB, data []byte, options TemplateOptions, open ...OpenOption) error {
	t.Helper()
	template, err := OpenTemplateReader(bytes.NewReader(data), int64(len(data)), options, open...)
	if err == nil {
		template.Close()
		t.Fatal("the template opened")
	}
	return err
}

func hostileFill(t testing.TB, data []byte, rows int) error {
	t.Helper()
	template, err := OpenTemplateReader(bytes.NewReader(data), int64(len(data)), TemplateOptions{})
	if err != nil {
		return err
	}
	defer template.Close()
	writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err != nil {
		return err
	}
	if err := writer.WriteObjects(tplItemsFor("x", rows)); err != nil {
		writer.Abort(err)
		return err
	}
	_, err = writer.Close()
	return err
}

func tplItemsFor(key string, count int) []map[string]any {
	rows := make([]map[string]any, 0, count)
	for index := 0; index < count; index++ {
		rows = append(rows, map[string]any{key: index})
	}
	return rows
}

func hostileInlineRow(row int, keys ...string) string {
	var text strings.Builder
	fmt.Fprintf(&text, `<row r="%d">`, row)
	for index, key := range keys {
		text.WriteString(tplInline(string(appendColumnName(nil, index))+fmt.Sprint(row), key))
	}
	text.WriteString(`</row>`)
	return text.String()
}

func TestHostileZipBombWithTrueSizesIsALimitErrorAtTheInflateLimit(t *testing.T) {
	skipUnderRace(t)
	data := hostileBombZip(t, nil)
	if len(data) > 1<<20 {
		t.Fatalf("the bomb is %d bytes", len(data))
	}
	err := hostileOpenError(t, data, TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "The zip entries inflate to more than 268435456 bytes. This is the MaxUncompressedBytes limit.")
}

func TestHostileZipBombWithAFalseSizeIsAnError(t *testing.T) {
	size := uint32(1000)
	err := hostileOpenError(t, hostileBombZip(t, &size), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "The zip entry xl/worksheets/sheet1.xml is larger than its declared size of 1000 bytes")
}

func TestHostileSourceLargerThan64MiBIsALimitError(t *testing.T) {
	_, err := OpenTemplateReader(zeroReaderAt{}, hostileSourceLimit+1, TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "The source is larger than 67108864 bytes. This is the MaxSourceBytes limit.")
	_, err = OpenTemplateReader(zeroReaderAt{}, hostileSourceLimit, TemplateOptions{})
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code == CodeLimit {
		t.Fatalf("a source of exactly 64 MiB must pass the size check: %v", err)
	}
}

func TestHostileStreamLargerThan64MiBIsALimitErrorAndLeavesNoTemporaryFile(t *testing.T) {
	if testing.Short() {
		t.Skip("copies 64 MiB to a temporary file")
	}
	folder := t.TempDir()
	t.Setenv("TMP", folder)
	t.Setenv("TEMP", folder)
	t.Setenv("TMPDIR", folder)
	_, err := OpenTemplateStream(io.LimitReader(readerOfZeros{}, hostileSourceLimit+1+1024), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "The source is larger than 67108864 bytes. This is the MaxSourceBytes limit.")
	left, err := os.ReadDir(folder)
	if err != nil || len(left) != 0 {
		t.Fatalf("temporary files left: %v %v", left, err)
	}
}

type readerOfZeros struct{}

func (readerOfZeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func hostileStoredZip(t testing.TB, names []string) []byte {
	t.Helper()
	specs := make([]rawSpec, 0, len(names))
	for _, name := range names {
		specs = append(specs, rawSpec{name: name, data: []byte("x")})
	}
	return buildRawZip(specs, false)
}

func TestHostileMoreThan20000EntriesIsALimitError(t *testing.T) {
	names := make([]string, 0, 20001)
	for index := 0; index <= 20000; index++ {
		names = append(names, fmt.Sprintf("xl/p%d.xml", index))
	}
	err := hostileOpenError(t, hostileStoredZip(t, names), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "The zip file has more than 20000 entries")
}

func TestHostileTemplateWith19990PartsFillsAndKeepsEveryPart(t *testing.T) {
	skipUnderRace(t)
	base := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{})
	for index := 0; index < 19990; index++ {
		base.parts[fmt.Sprintf("xl/extra/part%d.dat", index)] = fmt.Sprintf("p%d", index)
		base.overrides[fmt.Sprintf("xl/extra/part%d.dat", index)] = "application/octet-stream"
	}
	data := base.build(t)
	template := tplMustOpen(t, data, TemplateOptions{})
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteObjects(tplItemsFor("x", 3)); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	files, err := fuzzReadZipFully(output.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if string(files["xl/extra/part19989.dat"]) != "p19989" || len(files) < 19990 {
		t.Fatalf("%d parts", len(files))
	}
}

func TestHostileXMLNestedPast256LevelsIsALimitError(t *testing.T) {
	depth := 200000
	rows := `<row r="5">` + tplInline("A5", "{{x}}") + `</row><x>` + strings.Repeat("<a>", depth) + strings.Repeat("</a>", depth) + `</x>`
	data := tplOneSheet(rows, tplSheetOptions{}).build(t)
	err := hostileFill(t, data, 2)
	tplExpectReadError(t, err, CodeLimit, "xl/worksheets/sheet1.xml has elements nested more than 256 levels deep.")
	unclosed := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row><x>`+strings.Repeat("<a>", depth), tplSheetOptions{}).build(t)
	err = hostileFill(t, unclosed, 2)
	tplExpectReadError(t, err, CodeLimit, "elements nested more than 256 levels deep.")
}

func TestHostileHeldTagOf4194304CharactersIsALimitError(t *testing.T) {
	comment := "<!--" + strings.Repeat("x", 1000) + "-->"
	comments := strings.Repeat(comment, (4194304/len(comment))+10)
	rows := `<row r="1"><c r="B1" t="str">` + comments + `<f>A5</f><v>old</v></c></row><row r="5">` + tplInline("A5", "{{x}}") + `</row>`
	err := hostileFill(t, tplOneSheet(rows, tplSheetOptions{}).build(t), 2)
	tplExpectReadError(t, err, CodeLimit, "more than 4194304 characters after a held tag")

	small := `<row r="1"><c r="B1" t="str">` + strings.Repeat("<!--c-->", 1000) + `<f>A5</f><v>old</v></c></row><row r="5">` + tplInline("A5", "{{x}}") + `</row>`
	if err := hostileFill(t, tplOneSheet(small, tplSheetOptions{}).build(t), 2); err != nil {
		t.Fatal(err)
	}
}

func TestHostile16384MarkersOpenAndMoreIsALimitError(t *testing.T) {
	keys := make([]string, 0, 16384)
	for index := 0; index < 16384; index++ {
		keys = append(keys, fmt.Sprintf("{{k%d}}", index))
	}
	template := tplMustOpen(t, tplOneSheet(hostileInlineRow(hostileAreaRow, keys...), tplSheetOptions{}).build(t), TemplateOptions{})
	if len(template.Areas()) != 1 || len(template.Areas()[0].Keys) != 16384 {
		t.Fatalf("%d areas", len(template.Areas()))
	}
	more := hostileInlineRow(hostileAreaRow, keys...) + hostileInlineRow(hostileAreaRow+1, "{{extra}}")
	err := hostileOpenError(t, tplOneSheet(more, tplSheetOptions{}).build(t), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "The workbook has more than 16384 cells with a {{key}} text")
}

func TestHostile16385SharedStringMarkersIsALimitError(t *testing.T) {
	var strings16k strings.Builder
	strings16k.WriteString(`<?xml version="1.0"?><sst xmlns="` + tplMainNS + `">`)
	for index := 0; index <= 16384; index++ {
		fmt.Fprintf(&strings16k, `<si><t>{{k%d}}</t></si>`, index)
	}
	strings16k.WriteString(`</sst>`)
	source := tplOneSheet(`<row r="1"><c r="A1" t="s"><v>0</v></c></row>`, tplSheetOptions{
		overrides: map[string]string{"xl/sharedStrings.xml": tplCT + ".spreadsheetml.sharedStrings+xml"},
		parts: map[string]string{
			"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/sharedStrings" Target="sharedStrings.xml"/>`),
			"xl/sharedStrings.xml":       strings16k.String(),
		},
	})
	err := hostileOpenError(t, source.build(t), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "The shared strings have more than 16384 {{key}} texts")
}

func TestHostile64AreasOpenAnd65AreALimitError(t *testing.T) {
	build := func(count int) []byte {
		var rows strings.Builder
		for index := 1; index <= count; index++ {
			rows.WriteString(hostileInlineRow(index, fmt.Sprintf("{{a%d.x}}", index)))
		}
		return tplOneSheet(rows.String(), tplSheetOptions{}).build(t)
	}
	if got := len(tplMustOpen(t, build(64), TemplateOptions{}).Areas()); got != 64 {
		t.Fatalf("%d areas", got)
	}
	err := hostileOpenError(t, build(65), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "The template has more than 64 areas")
}

func TestHostile65537HiddenNamesIsALimitError(t *testing.T) {
	const areaRow = 200
	build := func(references int) []byte {
		var rows strings.Builder
		next := areaRow + 2
		for row := 1; row < areaRow && next-areaRow-2 < references; row++ {
			var formula strings.Builder
			for count := 0; count < 500 && next-areaRow-2 < references; count++ {
				fmt.Fprintf(&formula, "+$Z$%d", next)
				next++
			}
			fmt.Fprintf(&rows, `<row r="%d"><c r="A%d"><f>%s</f></c></row>`, row, row, formula.String()[1:])
		}
		rows.WriteString(hostileInlineRow(areaRow, "{{x}}"))
		return tplOneSheet(rows.String(), tplSheetOptions{}).build(t)
	}
	if err := hostileFill(t, build(2000), 2); err != nil {
		t.Fatal(err)
	}
	err := hostileFill(t, build(65537), 2)
	tplExpectReadError(t, err, CodeLimit, "The template needs more than 65536 hidden names for formulas that refer to the rows of the areas")
}

func TestHostileFormulaOf8193CharactersIsALimitErrorInANameAChartAndATable(t *testing.T) {
	rows := `<row r="5">` + tplInline("A5", "{{a}}") + `</row>`
	name := func(length int) []byte {
		return tplOneSheet(rows, tplSheetOptions{
			workbookExtra: `<definedNames><definedName name="Long">"` + strings.Repeat("x", length-2) + `"</definedName></definedNames>`,
		}).build(t)
	}
	tplMustOpen(t, name(8192), TemplateOptions{})
	err := hostileOpenError(t, name(8193), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "A formula in xl/workbook.xml is longer than 8192 characters")

	chart := func(length int) []byte {
		return tplOneSheet(rows, tplSheetOptions{
			parts:     map[string]string{"xl/charts/chart1.xml": `<?xml version="1.0"?><c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart><c:f>` + strings.Repeat("x", length) + `</c:f></c:chart></c:chartSpace>`},
			overrides: map[string]string{"xl/charts/chart1.xml": tplCT + ".drawingml.chart+xml"},
		}).build(t)
	}
	tplMustOpen(t, chart(8192), TemplateOptions{})
	err = hostileOpenError(t, chart(8193), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "A formula in xl/charts/chart1.xml is longer than 8192 characters")

	table := func(length int) []byte {
		return tplOneSheet(rows, tplSheetOptions{
			tail:      `<tableParts count="1"><tablePart r:id="rId1"/></tableParts>`,
			sheetRels: `<Relationship Id="rId1" Type="` + tplRelNS + `/table" Target="../tables/table1.xml"/>`,
			parts:     map[string]string{"xl/tables/table1.xml": `<?xml version="1.0"?><table xmlns="` + tplMainNS + `" id="1" name="T" displayName="T" ref="A4:A5"><tableColumns count="1"><tableColumn id="1" name="a"><calculatedColumnFormula>` + strings.Repeat("x", length) + `</calculatedColumnFormula></tableColumn></tableColumns></table>`},
			overrides: map[string]string{"xl/tables/table1.xml": tplCT + ".spreadsheetml.table+xml"},
		}).build(t)
	}
	tplMustOpen(t, table(8192), TemplateOptions{})
	err = hostileOpenError(t, table(8193), TemplateOptions{})
	tplExpectReadError(t, err, CodeLimit, "A formula in xl/tables/table1.xml is longer than 8192 characters")
}

func hostileEntriesOf(t testing.TB, base tplPackage) []fuzzEntry {
	t.Helper()
	return seedFromPackage(t, "hostile", base.build(t), TemplateOptions{}, nil).entries
}

func TestHostileZipNamesAreBadZipEncryptedOrActiveContent(t *testing.T) {
	base := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{})
	entries := hostileEntriesOf(t, base)
	withExtra := func(extra fuzzEntry) []byte {
		list := make([]fuzzEntry, 0, len(entries)+1)
		for _, entry := range entries {
			list = append(list, entry.copied())
		}
		return buildFuzzZip(append(list, extra))
	}
	cases := []struct {
		label   string
		data    []byte
		code    ReadErrorCode
		message string
	}{
		{"bad UTF-8", withExtra(fuzzEntry{name: "xl/a\xe2\x82.xml", data: []byte("x"), method: 0}), CodeBadZip, "The zip entry name \"xl/a\ufffd.xml\" is not valid UTF-8. Save the file again in Excel."},
		{"duplicate", withExtra(fuzzEntry{name: "XL/Workbook.xml", data: []byte("x"), method: 0}), CodeBadZip, "has more than one entry named"},
		{"parent part", withExtra(fuzzEntry{name: "../x", data: []byte("x"), method: 0}), CodeBadZip, `has a ".." part. A template cannot have this.`},
		{"inner parent part", withExtra(fuzzEntry{name: "xl/../../x", data: []byte("x"), method: 0}), CodeBadZip, `has a ".." part. A template cannot have this.`},
		{"absolute", withExtra(fuzzEntry{name: "/abs", data: []byte("x"), method: 0}), CodeBadZip, "is an absolute name or has an empty part. A template cannot have this."},
		{"backslash", withExtra(fuzzEntry{name: "xl\\a.xml", data: []byte("x"), method: 0}), CodeBadZip, "has a backslash or a control character. A template cannot have this."},
		{"control character", withExtra(fuzzEntry{name: "xl/a\x01.xml", data: []byte("x"), method: 0}), CodeBadZip, "has a backslash or a control character. A template cannot have this."},
		{"drive letter", withExtra(fuzzEntry{name: "C:x", data: []byte("x"), method: 0}), CodeBadZip, "is an absolute name. A template cannot have this."},
		{"encrypted", withExtra(fuzzEntry{name: "xl/secret.xml", data: []byte("x"), method: 0, flags: 1}), CodeEncrypted, "The zip entry xl/secret.xml is encrypted"},
	}
	for _, item := range cases {
		t.Run(item.label, func(t *testing.T) {
			err := hostileOpenError(t, item.data, TemplateOptions{})
			tplExpectReadError(t, err, item.code, item.message)
		})
	}
}

func TestHostileMacrosAndActiveContentHaveTheirOwnCodes(t *testing.T) {
	macro := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{
		parts:     map[string]string{"xl/vbaProject.bin": "binary"},
		overrides: map[string]string{"xl/vbaProject.bin": "application/vnd.ms-office.vbaProject"},
	})
	macro.mainType = "application/vnd.ms-excel.sheet.macroEnabled.main+xml"
	err := hostileOpenError(t, macro.build(t), TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateMacros)

	macroSheet := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{
		parts:     map[string]string{"xl/macrosheets/sheet1.xml": "<macrosheet/>"},
		overrides: map[string]string{"xl/macrosheets/sheet1.xml": "application/vnd.ms-excel.macrosheet+xml"},
	})
	err = hostileOpenError(t, macroSheet.build(t), TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateActiveContent)

	external := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{
		parts: map[string]string{
			"xl/externalLinks/externalLink1.xml": "<externalLink/>",
			"xl/_rels/workbook.xml.rels":         tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/externalLink" Target="externalLinks/externalLink1.xml"/>`),
		},
		overrides: map[string]string{"xl/externalLinks/externalLink1.xml": tplCT + ".spreadsheetml.externalLink+xml"},
	})
	err = hostileOpenError(t, external.build(t), TemplateOptions{})
	tplExpectTemplateError(t, err, TemplateActiveContent, "Fix: remove them")
	allowed := external.build(t)
	template, err := OpenTemplateReader(bytes.NewReader(allowed), int64(len(allowed)), TemplateOptions{AllowActiveContent: true})
	if err != nil {
		t.Fatal(err)
	}
	template.Close()
}

func TestHostileMarkerCellOutsideARowIsBadXML(t *testing.T) {
	sheet2 := func(cells string) []byte {
		xml := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `"><sheetData>` + cells + `</sheetData></worksheet>`
		return tplFullTemplate(tplFullOptions{sheet2: xml}).build(t)
	}
	before := sheet2(tplInline("A5", "{{b.k}}") + `<row r="1"><c r="A1"><v>1</v></c></row>`)
	after := sheet2(`<row r="1"><c r="A1"><v>1</v></c></row>` + tplInline("A5", "{{b.k}}"))
	for label, data := range map[string][]byte{"before the first row": before, "after a closed row": after} {
		t.Run(label, func(t *testing.T) {
			err := hostileOpenError(t, data, TemplateOptions{})
			tplExpectReadError(t, err, CodeBadXML, "xl/worksheets/sheet2.xml has a cell with a {{key}} text outside a row")
		})
	}
}
