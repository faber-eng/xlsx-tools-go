package xlsx

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

const (
	mutantCPULimit   = 2 * time.Second
	mutantHeapLimit  = 32 << 20
	mutantGCInterval = 10
)

type fuzzPrng struct{ state uint32 }

func (p *fuzzPrng) next() float64 {
	p.state += 0x6d2b79f5
	t := p.state
	t = (t ^ (t >> 15)) * (t | 1)
	t ^= t + (t^(t>>7))*(t|61)
	return float64(t^(t>>14)) / 4294967296
}

func (p *fuzzPrng) below(limit int) int {
	if limit <= 0 {
		return 0
	}
	return int(p.next() * float64(limit))
}

func pickOf[T any](p *fuzzPrng, items []T) T {
	return items[p.below(len(items))]
}

type fuzzEntry struct {
	name   string
	data   []byte
	method uint16
	flags  uint16
	packed []byte
}

func (e fuzzEntry) copied() fuzzEntry {
	e.data = append([]byte(nil), e.data...)
	e.packed = nil
	return e
}

var (
	fuzzFlateLock   sync.Mutex
	fuzzFlateWriter *flate.Writer
)

func fuzzDeflate(data []byte) []byte {
	fuzzFlateLock.Lock()
	defer fuzzFlateLock.Unlock()
	var packed bytes.Buffer
	if fuzzFlateWriter == nil {
		fuzzFlateWriter, _ = flate.NewWriter(&packed, flate.DefaultCompression)
	} else {
		fuzzFlateWriter.Reset(&packed)
	}
	fuzzFlateWriter.Write(data)
	fuzzFlateWriter.Close()
	return packed.Bytes()
}

func buildFuzzZip(entries []fuzzEntry) []byte {
	var locals, centrals bytes.Buffer
	for _, entry := range entries {
		name := []byte(entry.name)
		body := entry.data
		if entry.method == 8 {
			body = entry.packed
			if body == nil {
				body = fuzzDeflate(entry.data)
			}
		}
		checksum := crc32.ChecksumIEEE(entry.data)
		offset := locals.Len()
		local := make([]byte, 30)
		binary.LittleEndian.PutUint32(local[0:], 0x04034b50)
		binary.LittleEndian.PutUint16(local[4:], 20)
		binary.LittleEndian.PutUint16(local[6:], 0x800|entry.flags)
		binary.LittleEndian.PutUint16(local[8:], entry.method)
		binary.LittleEndian.PutUint16(local[12:], 0x21)
		binary.LittleEndian.PutUint32(local[14:], checksum)
		binary.LittleEndian.PutUint32(local[18:], uint32(len(body)))
		binary.LittleEndian.PutUint32(local[22:], uint32(len(entry.data)))
		binary.LittleEndian.PutUint16(local[26:], uint16(len(name)))
		locals.Write(local)
		locals.Write(name)
		locals.Write(body)
		central := make([]byte, 46)
		binary.LittleEndian.PutUint32(central[0:], 0x02014b50)
		binary.LittleEndian.PutUint16(central[4:], 20)
		binary.LittleEndian.PutUint16(central[6:], 20)
		binary.LittleEndian.PutUint16(central[8:], 0x800|entry.flags)
		binary.LittleEndian.PutUint16(central[10:], entry.method)
		binary.LittleEndian.PutUint16(central[14:], 0x21)
		binary.LittleEndian.PutUint32(central[16:], checksum)
		binary.LittleEndian.PutUint32(central[20:], uint32(len(body)))
		binary.LittleEndian.PutUint32(central[24:], uint32(len(entry.data)))
		binary.LittleEndian.PutUint16(central[28:], uint16(len(name)))
		binary.LittleEndian.PutUint32(central[42:], uint32(offset))
		centrals.Write(central)
		centrals.Write(name)
	}
	end := make([]byte, 22)
	binary.LittleEndian.PutUint32(end[0:], 0x06054b50)
	binary.LittleEndian.PutUint16(end[8:], uint16(len(entries)))
	binary.LittleEndian.PutUint16(end[10:], uint16(len(entries)))
	binary.LittleEndian.PutUint32(end[12:], uint32(centrals.Len()))
	binary.LittleEndian.PutUint32(end[16:], uint32(locals.Len()))
	var result bytes.Buffer
	result.Write(locals.Bytes())
	result.Write(centrals.Bytes())
	result.Write(end)
	return result.Bytes()
}

type fuzzPosition struct{ central, local int }

func fuzzPositionsOf(data []byte) []fuzzPosition {
	var positions []fuzzPosition
	end := len(data) - 22
	if end < 0 || binary.LittleEndian.Uint32(data[end:]) != 0x06054b50 {
		return positions
	}
	central := int(binary.LittleEndian.Uint32(data[end+16:]))
	count := int(binary.LittleEndian.Uint16(data[end+10:]))
	for index := 0; index < count && central >= 0 && central+46 <= len(data); index++ {
		positions = append(positions, fuzzPosition{central, int(binary.LittleEndian.Uint32(data[central+42:]))})
		central += 46 + int(binary.LittleEndian.Uint16(data[central+28:])) + int(binary.LittleEndian.Uint16(data[central+30:])) + int(binary.LittleEndian.Uint16(data[central+32:]))
	}
	return positions
}

type templateSeed struct {
	name    string
	entries []fuzzEntry
	options TemplateOptions
	values  map[string]any
}

func seedFromPackage(t testing.TB, name string, source []byte, options TemplateOptions, values map[string]any) templateSeed {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(source), int64(len(source)))
	if err != nil {
		t.Fatal(err)
	}
	seed := templateSeed{name: name, options: options, values: values}
	for _, file := range reader.File {
		handle, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(handle)
		handle.Close()
		if err != nil {
			t.Fatal(err)
		}
		seed.entries = append(seed.entries, fuzzEntry{name: file.Name, data: content, method: 8, packed: fuzzDeflate(content)})
	}
	return seed
}

func fuzzWideTemplate(t testing.TB) []byte {
	var rows strings.Builder
	for row := 1; row <= 12; row++ {
		first := fmt.Sprintf("text %d", row)
		second := fmt.Sprintf(`<c r="B%d"><v>%d</v></c>`, row, row)
		if row == 6 {
			first = "{{item}}"
			second = tplInline("B6", "{{qty}}")
		}
		fmt.Fprintf(&rows, `<row r="%d">%s%s<c r="C%d"><f>SUM(B$1:B%d)</f></c></row>`, row, tplInline(fmt.Sprintf("A%d", row), first), second, row, row)
	}
	names := `<definedNames><definedName name="Rows">Data!$A$1:$B$12</definedName><definedName name="Below">Data!$B$8:$B$12</definedName></definedNames>`
	return tplOneSheet(rows.String(), tplSheetOptions{
		workbookExtra: names,
		tail:          `<mergeCells count="1"><mergeCell ref="A10:B10"/></mergeCells><hyperlinks><hyperlink ref="A9" location="Data!A1"/></hyperlinks>`,
	}).build(t)
}

func fuzzSharedTemplate(t testing.TB) []byte {
	rows := `<row r="1"><c r="A1" t="s"><v>2</v></c></row><row r="5"><c r="A5" t="s"><v>0</v></c><c r="B5" t="s"><v>1</v></c></row><row r="6"><c r="A6"><f>SUM(A5:A5)</f></c></row>`
	return tplOneSheet(rows, tplSheetOptions{
		overrides: map[string]string{"xl/sharedStrings.xml": tplCT + ".spreadsheetml.sharedStrings+xml", "xl/styles.xml": tplCT + ".spreadsheetml.styles+xml"},
		parts: map[string]string{
			"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + tplRelNS + `/sharedStrings" Target="sharedStrings.xml"/><Relationship Id="rId3" Type="` + tplRelNS + `/styles" Target="styles.xml"/>`),
			"xl/sharedStrings.xml":       `<?xml version="1.0"?><sst xmlns="` + tplMainNS + `" count="3" uniqueCount="3"><si><t>{{item}}</t></si><si><t>{{qty}}</t></si><si><r><t>Title </t></r><r><t>text</t></r></si></sst>`,
			"xl/styles.xml":              tplStyles,
		},
	}).build(t)
}

var fuzzSingleValues = map[string]any{"customer": "Acme", "title": "T", "a": 1, "b": 2, "c": 3, "k": "k", "x": "x"}

func buildTemplateSeeds(t testing.TB) []templateSeed {
	t.Helper()
	full := tplFullTemplate(tplFullOptions{}).build(t)
	templateType := tplFullTemplate(tplFullOptions{mainType: tplCT + ".spreadsheetml.template.main+xml"}).build(t)
	return []templateSeed{
		seedFromPackage(t, "simple", tplSimpleTemplate(t), TemplateOptions{}, nil),
		seedFromPackage(t, "full", full, TemplateOptions{}, fuzzSingleValues),
		seedFromPackage(t, "full-template-type", templateType, TemplateOptions{}, fuzzSingleValues),
		seedFromPackage(t, "two-areas", tplTwoAreaTemplate(t), TemplateOptions{}, nil),
		seedFromPackage(t, "wide", fuzzWideTemplate(t), TemplateOptions{}, nil),
		seedFromPackage(t, "shared", fuzzSharedTemplate(t), TemplateOptions{}, nil),
		seedFromPackage(t, "table", full, TemplateOptions{Area: TableArea("Sales")}, fuzzSingleValues),
	}
}

func (s templateSeed) bytes() []byte {
	return buildFuzzZip(s.entries)
}

func (s templateSeed) withPart(name string, change func([]byte) []byte) []byte {
	entries := make([]fuzzEntry, 0, len(s.entries))
	for _, entry := range s.entries {
		if entry.name == name {
			entry = entry.copied()
			entry.data = change(entry.data)
		}
		entries = append(entries, entry)
	}
	return buildFuzzZip(entries)
}

func isTemplateLibraryError(err error) bool {
	var read *ReadError
	var template *TemplateError
	var limit *WorkbookLimitError
	var rows *SheetRowLimitError
	return errors.As(err, &read) || errors.As(err, &template) || errors.As(err, &limit) || errors.As(err, &rows)
}

func fuzzRow(index int, keys []string) map[string]any {
	row := map[string]any{"date": 45000 + index, "item": fmt.Sprintf("item %d", index), "qty": index + 1, "amount": float64(index) * 1.5, "name": fmt.Sprintf("n%d", index), "v": index, "k": "k", "a": 1, "b": 2}
	for _, key := range keys {
		if index%2 == 0 {
			row[key] = index
		} else {
			row[key] = "text " + key
		}
	}
	return row
}

func fuzzZipNameIsSafe(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\\x00") {
		return false
	}
	if len(name) >= 2 && name[1] == ':' && (name[0] >= 'A' && name[0] <= 'Z' || name[0] >= 'a' && name[0] <= 'z') {
		return false
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == ".." {
			return false
		}
	}
	return true
}

func fuzzReadZipFully(data []byte) (map[string][]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, file := range reader.File {
		if _, seen := files[file.Name]; seen {
			return nil, fmt.Errorf("duplicate entry name %q", file.Name)
		}
		handle, err := file.Open()
		if err != nil {
			return nil, err
		}
		content, err := io.ReadAll(handle)
		handle.Close()
		if err != nil {
			return nil, err
		}
		if crc32.ChecksumIEEE(content) != file.CRC32 {
			return nil, fmt.Errorf("the checksum of %q is not the checksum of its data", file.Name)
		}
		files[file.Name] = content
	}
	return files, nil
}

func fuzzSourceIsSound(data []byte) bool {
	files, err := fuzzReadZipFully(data)
	if err != nil {
		return false
	}
	for name := range files {
		if !fuzzZipNameIsSafe(name) || !utf8.ValidString(name) {
			return false
		}
	}
	return fuzzReadsEveryRow(data) == nil
}

func fuzzReadsEveryRow(data []byte) error {
	workbook, err := OpenWorkbookReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	defer workbook.Close()
	for _, sheet := range workbook.Sheets() {
		if sheet.Type != SheetWorksheet {
			continue
		}
		for _, readErr := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(sheet.Index), Formulas: true}) {
			if readErr != nil {
				return readErr
			}
		}
	}
	return nil
}

func fuzzVerifyOutput(source, output []byte, sourceIsSound bool) error {
	reader, err := zip.NewReader(bytes.NewReader(output), int64(len(output)))
	if err != nil {
		if sourceIsSound {
			return fmt.Errorf("the output is not a zip file: %w", err)
		}
		return nil
	}
	for _, file := range reader.File {
		if !fuzzZipNameIsSafe(file.Name) {
			return fmt.Errorf("unsafe entry name %q in the output", file.Name)
		}
	}
	if err := strictOutputProblem(source, output); err != nil {
		return fmt.Errorf("the output has a part that is not well formed: %w", err)
	}
	if !sourceIsSound {
		return nil
	}
	if _, err := fuzzReadZipFully(output); err != nil {
		return fmt.Errorf("the output zip is not sound: %w", err)
	}
	if err := fuzzReadsEveryRow(output); err != nil {
		return fmt.Errorf("the output does not read: %w", err)
	}
	return nil
}

func fuzzFillOnce(data []byte, sourceIsSound bool, seed templateSeed, rowCount int) (libraryError error, opened bool, problem error) {
	template, err := OpenTemplateReader(bytes.NewReader(data), int64(len(data)), seed.options)
	if err != nil {
		return err, false, nil
	}
	defer template.Close()
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{Values: seed.values})
	if err != nil {
		return err, true, nil
	}
	keysByName := map[string][]string{}
	for _, area := range template.Areas() {
		keysByName[area.Name] = area.Keys
	}
	names := writer.AreaNames()
	var writeErr error
	if len(names) == 1 {
		for index := 0; index < rowCount && writeErr == nil; index++ {
			writeErr = writer.WriteObjects([]map[string]any{fuzzRow(index, keysByName[names[0]])})
		}
	} else {
		for _, name := range names {
			area, err := writer.Area(name)
			if err != nil {
				writeErr = err
				break
			}
			objects := make([]map[string]any, 0, rowCount)
			for index := 0; index < rowCount; index++ {
				objects = append(objects, fuzzRow(index, keysByName[name]))
			}
			if writeErr = area.WriteObjects(objects); writeErr != nil {
				break
			}
		}
	}
	if writeErr == nil {
		_, writeErr = writer.Close()
	}
	if writeErr != nil {
		writer.Abort(writeErr)
		return writeErr, true, nil
	}
	return nil, true, fuzzVerifyOutput(data, output.Bytes(), sourceIsSound)
}

type mutantOutcome struct {
	filled  bool
	opened  bool
	failure string
	message string
}

func exerciseTemplate(data []byte, seed templateSeed) (outcome mutantOutcome, problem error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			buffer := make([]byte, 8192)
			buffer = buffer[:runtime.Stack(buffer, false)]
			problem = fmt.Errorf("panic: %v\n%s", recovered, buffer)
		}
	}()
	sound := fuzzSourceIsSound(data)
	for _, rows := range []int{1, 3} {
		libraryError, opened, verifyError := fuzzFillOnce(data, sound, seed, rows)
		outcome.opened = opened
		if verifyError != nil {
			return outcome, verifyError
		}
		if libraryError != nil {
			if !isTemplateLibraryError(libraryError) {
				return outcome, fmt.Errorf("unexpected error type %T: %w", libraryError, libraryError)
			}
			outcome.failure = fmt.Sprintf("%T", libraryError)
			outcome.message = libraryError.Error()
			var template *TemplateError
			var read *ReadError
			if errors.As(libraryError, &template) {
				outcome.failure += " " + string(template.Code)
			} else if errors.As(libraryError, &read) {
				outcome.failure += " " + string(read.Code)
			}
			return outcome, nil
		}
	}
	outcome.filled = true
	return outcome, nil
}

var fuzzDumpNamePattern = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func dumpMutant(label string, data []byte) string {
	folder := os.Getenv("TEMPLATE_FUZZ_DUMP")
	if folder == "" {
		folder = filepath.Join(os.TempDir(), "xlsx-tools-go-template-fuzz")
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err.Error()
	}
	path := filepath.Join(folder, fuzzDumpNamePattern.ReplaceAllString(label, "_")+".xlsx")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err.Error()
	}
	return path
}

func fuzzSortedKeys(counts map[string]int) []string {
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

var (
	fuzzSpecialValues = []uint32{0, 1, 0xffffffff, 0xfffffffe, 0x7fffffff, 0x80000000, 0x10000, 0xffff, 0x1fff}
	fuzzUnsafeNames   = []string{"../x", "xl/../../x", "/abs", "/xl/workbook.xml", "C:x", "C:\\x", "a\\b", "xl\\workbook.xml", "x\x00y", "xl/worksheets/\x00sheet1.xml", "..", "./x", "xl//x", ""}
	fuzzMarkerTexts   = []string{"{{", "}}", "{{}}", "{{ a }}", "{{a.b.c}}", "{{a.}}", "{{.b}}", "{{a}", "{{{a}}}", "{{a}}{{b}}", `{{"x"}}`, "{{__proto__}}", "{{constructor}}", "{{a.__proto__}}", "{{sales.item}}", "{{costs.item}}", "{{item}}", "{{qty}}", "{{date}}", "{{customer}}", "{{k}}", "{{a.k}}", "{{b.k}}", "{{ }}", "{{\u00e9}}", "{{a b}}", "{{a:b}}"}
	fuzzAttributes    = []string{"A1", "B2", "rId1", "rId2", "rId9", "1", "", "99999", "Data", "Summary", "../x"}
	fuzzEmptyElements = []string{"sheetData", "mergeCells", "definedNames", "conditionalFormatting", "dataValidations", "hyperlinks"}

	fuzzRowPattern       = regexp.MustCompile(`(?s)<row\b[^>]*>.*?</row>`)
	fuzzAttributePattern = regexp.MustCompile(` (?:([A-Za-z]+):)?([A-Za-z]+)="([^"]*)"`)
	fuzzTypedCellPattern = regexp.MustCompile(`<c\b[^>]*\bt="[A-Za-z]+"[^>]*[^/]>`)
	fuzzRowNumberPattern = regexp.MustCompile(`r="\d+"`)
)

func fuzzPartKind(name string) string {
	switch {
	case strings.HasPrefix(name, "xl/worksheets/") && strings.HasSuffix(name, ".xml"):
		return "sheet"
	case name == "xl/workbook.xml":
		return "workbook"
	case strings.HasSuffix(name, ".rels"):
		return "rels"
	case name == "[Content_Types].xml":
		return "content-types"
	case name == "xl/styles.xml":
		return "styles"
	case strings.HasPrefix(name, "xl/tables/"):
		return "table"
	case strings.HasPrefix(name, "xl/charts/"):
		return "chart"
	case strings.HasPrefix(name, "xl/drawings/"):
		return "drawing"
	case name == "xl/calcChain.xml":
		return "calc-chain"
	}
	return "other"
}

func pickEntry(entries []fuzzEntry, rng *fuzzPrng, kind string) *fuzzEntry {
	var candidates []int
	for index := range entries {
		if fuzzPartKind(entries[index].name) == kind {
			candidates = append(candidates, index)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	return &entries[pickOf(rng, candidates)]
}

func pickAnyEntry(entries []fuzzEntry, rng *fuzzPrng) *fuzzEntry {
	if rng.below(3) == 0 {
		if entry := pickEntry(entries, rng, "sheet"); entry != nil {
			return entry
		}
	}
	return &entries[rng.below(len(entries))]
}

func boundaryPosition(text string, rng *fuzzPrng) int {
	raw := rng.below(len(text) + 1)
	if rng.below(10) < 3 {
		return raw
	}
	next := strings.IndexByte(text[raw:], '>')
	if next == -1 {
		return len(text)
	}
	return raw + next + 1
}

func hostileFuzzText(rng *fuzzPrng) string {
	switch rng.below(8) {
	case 0:
		text := strings.Repeat("<a>", 200+rng.below(2000))
		if rng.below(2) == 0 {
			text += strings.Repeat("</a>", 100)
		}
		return text
	case 1:
		if rng.below(40) == 0 {
			return `<q x="` + strings.Repeat("a", 1100000) + `"/>`
		}
		return `<q x="` + strings.Repeat("a", 1+rng.below(70000)) + `"/>`
	case 2:
		return pickOf(rng, []string{`<!DOCTYPE x [<!ENTITY e "boom">]>`, `<!DOCTYPE x SYSTEM "file:///etc/passwd">`, "&e;", "&#0;", "&#xD800;", "&#x110000;", "&amp", "&lt;&lt;&lt;", "<![CDATA[{{k}}]]>", "<!-- {{k}} -->", "<?pi {{k}} ?>", "<![CDATA[", "<!--", "<"})
	case 3:
		return pickOf(rng, fuzzMarkerTexts)
	case 4:
		return fmt.Sprintf(`<c r="A%d" t="inlineStr"><is><t>%s</t></is></c>`, 1+rng.below(30), pickOf(rng, fuzzMarkerTexts))
	case 5:
		return fmt.Sprintf(`<row r="%d">%s%s</row>`, 1+rng.below(30), tplInline("A1", pickOf(rng, fuzzMarkerTexts)), tplInline("B1", pickOf(rng, fuzzMarkerTexts)))
	case 6:
		return "\x00\U000103ff\uffff\u0085"
	}
	return `<c r="A1" t="inlineStr"><is><t>` + strings.Repeat(pickOf(rng, fuzzMarkerTexts), 1+rng.below(50)) + `</t></is></c>`
}

func insertAt(text string, at int, extra string) string {
	return text[:at] + extra + text[at:]
}

func mutateEntryText(entry *fuzzEntry, change func(string) string) {
	entry.data = []byte(change(string(entry.data)))
}

func insertEntry(entries []fuzzEntry, at int, entry fuzzEntry) []fuzzEntry {
	grown := make([]fuzzEntry, 0, len(entries)+1)
	grown = append(grown, entries[:at]...)
	grown = append(grown, entry)
	return append(grown, entries[at:]...)
}

type entryMutator func(entries []fuzzEntry, rng *fuzzPrng) []fuzzEntry

func xmlMutators() map[string]entryMutator {
	return map[string]entryMutator{
		"xml-cut": func(entries []fuzzEntry, rng *fuzzPrng) []fuzzEntry {
			entry := pickAnyEntry(entries, rng)
			entry.data = entry.data[:rng.below(len(entry.data)+1)]
			return entries
		},
		"xml-flip": func(entries []fuzzEntry, rng *fuzzPrng) []fuzzEntry {
			entry := pickAnyEntry(entries, rng)
			data := append([]byte(nil), entry.data...)
			flips := 1 + rng.below(8)
			for count := 0; count < flips && len(data) > 0; count++ {
				data[rng.below(len(data))] = byte(rng.below(256))
			}
			entry.data = data
			return entries
		},
		"xml-hostile": func(entries []fuzzEntry, rng *fuzzPrng) []fuzzEntry {
			entry := pickAnyEntry(entries, rng)
			extra := hostileFuzzText(rng)
			mutateEntryText(entry, func(text string) string { return insertAt(text, boundaryPosition(text, rng), extra) })
			return entries
		},
		"xml-markers-many-rows": func(entries []fuzzEntry, rng *fuzzPrng) []fuzzEntry {
			entry := pickEntry(entries, rng, "sheet")
			if entry == nil {
				return entries
			}
			limit := 40
			if rng.below(10) == 0 {
				limit = 400
			}
			count := 1 + rng.below(limit)
			start := 1 + rng.below(20)
			key := pickOf(rng, fuzzMarkerTexts)
			mutateEntryText(entry, func(text string) string {
				var rows strings.Builder
				for row := 0; row < count; row++ {
					number := start + row
					first := key
					if rng.below(3) == 0 {
						first = pickOf(rng, fuzzMarkerTexts)
					}
					fmt.Fprintf(&rows, `<row r="%d">%s%s</row>`, number, tplInline(fmt.Sprintf("A%d", number), first), tplInline(fmt.Sprintf("B%d", number), key))
				}
				if close := strings.LastIndex(text, "</sheetData>"); close != -1 {
					return insertAt(text, close, rows.String())
				}
				return insertAt(text, boundaryPosition(text, rng), rows.String())
			})
			return entries
		},
		"xml-duplicate-marker": func(entries []fuzzEntry, rng *fuzzPrng) []fuzzEntry {
			entry := pickEntry(entries, rng, "sheet")
			if entry == nil {
				return entries
			}
			mutateEntryText(entry, func(text string) string {
				rows := fuzzRowPattern.FindAllString(text, -1)
				if len(rows) == 0 {
					return text
				}
				row := pickOf(rng, rows)
				at := strings.Index(text, row)
				if rng.below(2) == 0 {
					return insertAt(text, at, row)
				}
				changed := fuzzRowNumberPattern.ReplaceAllLiteralString(row, fmt.Sprintf(`r="%d"`, 1+rng.below(30)))
				return insertAt(text, at+len(row), changed)
			})
			return entries
		},
		"xml-attribute-pair": func(entries []fuzzEntry, rng *fuzzPrng) []fuzzEntry {
			entry := pickAnyEntry(entries, rng)
			mutateEntryText(entry, func(text string) string {
				matches := fuzzAttributePattern.FindAllStringSubmatchIndex(text, -1)
				if len(matches) == 0 {
					return text
				}
				match := pickOf(rng, matches)
				prefix := ""
				if match[2] == -1 {
					prefix = pickOf(rng, []string{"x", "r"}) + ":"
				}
				name := text[match[4]:match[5]]
				value := pickOf(rng, fuzzAttributes)
				if rng.below(3) == 0 {
					value = text[match[6]:match[7]]
				}
				variant := fmt.Sprintf(` %s%s="%s"`, prefix, name, value)
				if rng.below(2) == 0 {
					return insertAt(text, match[0], variant)
				}
				return insertAt(text, match[1], variant)
			})
			return entries
		},
		"xml-comments-after-typed-cell": func(entries []fuzzEntry, rng *fuzzPrng) []fuzzEntry {
			entry := pickEntry(entries, rng, "sheet")
			if entry == nil {
				entry = pickAnyEntry(entries, rng)
			}
			mutateEntryText(entry, func(text string) string {
				matches := fuzzTypedCellPattern.FindAllStringIndex(text, -1)
				if len(matches) == 0 {
					return text
				}
				match := pickOf(rng, matches)
				size := 1 + rng.below(40)
				if rng.below(4) == 0 {
					size = 5000 + rng.below(30000)
				}
				unit := pickOf(rng, []string{"<!--c-->", "<?p x?>", "<![CDATA[ ]]>", " ", "\n", "text"})
				return insertAt(text, match[1], strings.Repeat(unit, size))
			})
			return entries
		},
		"xml-empty-element": func(entries []fuzzEntry, rng *fuzzPrng) []fuzzEntry {
			name := pickOf(rng, fuzzEmptyElements)
			var entry *fuzzEntry
			if name == "definedNames" {
				entry = pickEntry(entries, rng, "workbook")
			} else {
				entry = pickEntry(entries, rng, "sheet")
			}
			if entry == nil {
				entry = pickAnyEntry(entries, rng)
			}
			mutateEntryText(entry, func(text string) string {
				pattern := regexp.MustCompile(`(?s)<` + regexp.QuoteMeta(name) + `(?:\s[^>]*)?>.*?</` + regexp.QuoteMeta(name) + `>`)
				if pattern.MatchString(text) {
					return pattern.ReplaceAllLiteralString(text, "<"+name+"/>")
				}
				switch rng.below(3) {
				case 0:
					return strings.Replace(text, "</sheetData>", "</sheetData><"+name+"/>", 1)
				case 1:
					for _, close := range []string{"</worksheet>", "</workbook>"} {
						if strings.Contains(text, close) {
							return strings.Replace(text, close, "<"+name+"/>"+close, 1)
						}
					}
					return text
				}
				return insertAt(text, boundaryPosition(text, rng), "<"+name+"/>")
			})
			return entries
		},
		"zip-duplicate-name": func(entries []fuzzEntry, rng *fuzzPrng) []fuzzEntry {
			copied := pickOf(rng, entries).copied()
			if len(copied.data) > 0 && rng.below(2) == 0 {
				copied.data[rng.below(len(copied.data))] = byte(rng.below(256))
			}
			return insertEntry(entries, rng.below(len(entries)+1), copied)
		},
		"zip-unsafe-name": func(entries []fuzzEntry, rng *fuzzPrng) []fuzzEntry {
			name := pickOf(rng, fuzzUnsafeNames)
			if rng.below(2) == 0 {
				entries[rng.below(len(entries))].name = name
				return entries
			}
			source := pickOf(rng, entries).copied()
			source.name = name
			return insertEntry(entries, rng.below(len(entries)+1), source)
		},
		"zip-stored-entry": func(entries []fuzzEntry, rng *fuzzPrng) []fuzzEntry {
			entries[rng.below(len(entries))].method = 0
			return entries
		},
	}
}

type zipMutator func(data []byte, rng *fuzzPrng) []byte

func zipMutators() map[string]zipMutator {
	put16 := func(data []byte, at int, value uint32) { binary.LittleEndian.PutUint16(data[at:], uint16(value)) }
	put32 := func(data []byte, at int, value uint32) { binary.LittleEndian.PutUint32(data[at:], value) }
	return map[string]zipMutator{
		"zip-truncate": func(data []byte, rng *fuzzPrng) []byte { return data[:rng.below(len(data))] },
		"zip-flip": func(data []byte, rng *fuzzPrng) []byte {
			copied := append([]byte(nil), data...)
			flips := 1 + rng.below(10)
			for count := 0; count < flips; count++ {
				copied[rng.below(len(copied))] ^= 1 << rng.below(8)
			}
			return copied
		},
		"zip-header-lie": func(data []byte, rng *fuzzPrng) []byte {
			copied := append([]byte(nil), data...)
			positions := fuzzPositionsOf(copied)
			if len(positions) == 0 {
				return copied
			}
			position := pickOf(rng, positions)
			value := pickOf(rng, fuzzSpecialValues)
			centralFields := [][2]int{{8, 2}, {10, 2}, {16, 4}, {20, 4}, {24, 4}, {28, 2}, {30, 2}, {32, 2}, {42, 4}}
			localFields := [][2]int{{6, 2}, {8, 2}, {14, 4}, {18, 4}, {22, 4}, {26, 2}, {28, 2}}
			central := rng.below(2) == 0
			var field [2]int
			base := position.local
			if central {
				field = pickOf(rng, centralFields)
				base = position.central
			} else {
				field = pickOf(rng, localFields)
			}
			if base < 0 || base+field[0]+field[1] > len(copied) {
				return copied
			}
			if field[1] == 2 {
				put16(copied, base+field[0], value)
			} else {
				put32(copied, base+field[0], value)
			}
			return copied
		},
		"zip-eocd-lie": func(data []byte, rng *fuzzPrng) []byte {
			copied := append([]byte(nil), data...)
			end := len(copied) - 22
			if end < 0 {
				return copied
			}
			field := pickOf(rng, [][2]int{{8, 2}, {10, 2}, {12, 4}, {16, 4}, {20, 2}})
			value := pickOf(rng, fuzzSpecialValues)
			if field[1] == 2 {
				put16(copied, end+field[0], value)
			} else {
				put32(copied, end+field[0], value)
			}
			return copied
		},
		"zip-overlap": func(data []byte, rng *fuzzPrng) []byte {
			copied := append([]byte(nil), data...)
			positions := fuzzPositionsOf(copied)
			if len(positions) < 2 {
				return copied
			}
			from := pickOf(rng, positions)
			to := pickOf(rng, positions)
			put32(copied, from.central+42, uint32(to.local))
			return copied
		},
		"zip-method-12": func(data []byte, rng *fuzzPrng) []byte {
			copied := append([]byte(nil), data...)
			positions := fuzzPositionsOf(copied)
			if len(positions) == 0 {
				return copied
			}
			position := pickOf(rng, positions)
			put16(copied, position.central+10, 12)
			if position.local >= 0 && position.local+10 <= len(copied) && rng.below(4) != 0 {
				put16(copied, position.local+8, 12)
			}
			return copied
		},
		"zip-encrypted-flag": func(data []byte, rng *fuzzPrng) []byte {
			copied := append([]byte(nil), data...)
			positions := fuzzPositionsOf(copied)
			if len(positions) == 0 {
				return copied
			}
			position := pickOf(rng, positions)
			put16(copied, position.central+8, uint32(binary.LittleEndian.Uint16(copied[position.central+8:]))|1)
			if position.local >= 0 && position.local+8 <= len(copied) && rng.below(4) != 0 {
				put16(copied, position.local+6, uint32(binary.LittleEndian.Uint16(copied[position.local+6:]))|1)
			}
			return copied
		},
		"zip-bad-name-bytes": func(data []byte, rng *fuzzPrng) []byte {
			copied := append([]byte(nil), data...)
			positions := fuzzPositionsOf(copied)
			if len(positions) == 0 {
				return copied
			}
			position := pickOf(rng, positions)
			nameLength := int(binary.LittleEndian.Uint16(copied[position.central+28:]))
			if nameLength == 0 {
				return copied
			}
			bad := pickOf(rng, [][]byte{{0xff}, {0xc0, 0x80}, {0xe2, 0x82}, {0xed, 0xa0, 0x80}, {0xf4, 0x90, 0x80, 0x80}, {0x80}})
			start := rng.below(nameLength)
			for index := 0; index < len(bad) && start+index < nameLength && position.central+46+start+index < len(copied); index++ {
				copied[position.central+46+start+index] = bad[index]
				if position.local >= 0 && position.local+30+start+index < len(copied) {
					copied[position.local+30+start+index] = bad[index]
				}
			}
			return copied
		},
		"zip-bad-local-offset": func(data []byte, rng *fuzzPrng) []byte {
			copied := append([]byte(nil), data...)
			positions := fuzzPositionsOf(copied)
			if len(positions) == 0 {
				return copied
			}
			position := pickOf(rng, positions)
			value := uint32(rng.below(len(copied) + 100))
			if rng.below(2) == 0 {
				value = pickOf(rng, fuzzSpecialValues)
			}
			put32(copied, position.central+42, value)
			return copied
		},
	}
}

type mutantKind struct {
	name    string
	weight  int
	zipStep bool
}

func mutantKinds() ([]mutantKind, int) {
	var kinds []mutantKind
	var names []string
	for name := range xmlMutators() {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		weight := 3
		if name == "xml-hostile" {
			weight = 4
		}
		if strings.HasPrefix(name, "zip-") {
			weight = 2
		}
		kinds = append(kinds, mutantKind{name: name, weight: weight})
	}
	names = names[:0]
	for name := range zipMutators() {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		kinds = append(kinds, mutantKind{name: name, weight: 2, zipStep: true})
	}
	total := 0
	for _, kind := range kinds {
		total += kind.weight
	}
	return kinds, total
}

type mutant struct {
	kinds []string
	data  []byte
}

func mutateSeed(seed templateSeed, kinds []mutantKind, totalWeight int, rng *fuzzPrng) mutant {
	entryChanges := xmlMutators()
	zipChanges := zipMutators()
	entries := make([]fuzzEntry, 0, len(seed.entries))
	for _, entry := range seed.entries {
		entries = append(entries, entry.copied())
	}
	count := 1
	if rng.below(5) == 0 {
		count += 1 + rng.below(2)
	}
	var chosen, zipSteps []string
	for step := 0; step < count; step++ {
		roll := rng.below(totalWeight)
		pick := kinds[0]
		for _, kind := range kinds {
			if roll < kind.weight {
				pick = kind
				break
			}
			roll -= kind.weight
		}
		chosen = append(chosen, pick.name)
		if pick.zipStep {
			zipSteps = append(zipSteps, pick.name)
			continue
		}
		entries = entryChanges[pick.name](entries, rng)
	}
	data := buildFuzzZip(entries)
	for _, name := range zipSteps {
		data = zipChanges[name](data, rng)
	}
	return mutant{kinds: chosen, data: data}
}

func fuzzLiveHeap() uint64 {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}
