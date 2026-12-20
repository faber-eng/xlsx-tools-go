package xlsx

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

type templateWriteFile struct {
	Area    *string              `json:"area"`
	Count   int                  `json:"count"`
	Kind    string               `json:"kind"`
	Objects []map[string]any     `json:"objects"`
	Rows    [][]templateCellFile `json:"rows"`
}

type templateCellFile struct {
	Value   any    `json:"value"`
	Formula string `json:"formula"`
	Link    string `json:"link"`
	Colspan int    `json:"colspan"`
}

func templateRowsOf(source [][]templateCellFile) []Row {
	rows := make([]Row, len(source))
	for index, cells := range source {
		row := Row{Cells: make([]Cell, len(cells))}
		for position, given := range cells {
			cell := Cell{Formula: given.Formula, Link: given.Link, Colspan: given.Colspan}
			switch typed := given.Value.(type) {
			case string:
				cell.Value = Text(typed)
			case float64:
				cell.Value = Number(typed)
			}
			row.Cells[position] = cell
		}
		rows[index] = row
	}
	return rows
}

type templateWriterCaseFile struct {
	templateCaseFile
	Values        map[string]any `json:"values"`
	WriterOptions struct {
		DateTimeZone string `json:"dateTimeZone"`
	} `json:"writerOptions"`
	Writes []templateWriteFile `json:"writes"`
}

type templateEntryInfo struct {
	Name             string `json:"name"`
	Method           int    `json:"method"`
	CRC32            uint32 `json:"crc32"`
	CompressedSize   uint32 `json:"compressedSize"`
	Size             uint32 `json:"size"`
	CompressedSha256 string `json:"compressedSha256"`
}

type templateResultFile struct {
	Rows      int    `json:"rows"`
	Sheet     string `json:"sheet"`
	FirstRow  int    `json:"firstRow"`
	LastRow   int    `json:"lastRow"`
	MovedRows int    `json:"movedRows"`
	Areas     []struct {
		Name     string `json:"name"`
		Sheet    string `json:"sheet"`
		Rows     int    `json:"rows"`
		FirstRow int    `json:"firstRow"`
		LastRow  int    `json:"lastRow"`
	} `json:"areas"`
}

func listTemplateEntries(t *testing.T, data []byte) []templateEntryInfo {
	t.Helper()
	end := len(data) - 22
	for end >= 0 && binary.LittleEndian.Uint32(data[end:]) != 0x06054b50 {
		end--
	}
	if end < 0 {
		t.Fatal("no end of central directory")
	}
	count := int(binary.LittleEndian.Uint16(data[end+10:]))
	offset := int(binary.LittleEndian.Uint32(data[end+16:]))
	entries := make([]templateEntryInfo, 0, count)
	for index := 0; index < count; index++ {
		method := int(binary.LittleEndian.Uint16(data[offset+10:]))
		crc := binary.LittleEndian.Uint32(data[offset+16:])
		compressed := binary.LittleEndian.Uint32(data[offset+20:])
		size := binary.LittleEndian.Uint32(data[offset+24:])
		nameLength := int(binary.LittleEndian.Uint16(data[offset+28:]))
		extraLength := int(binary.LittleEndian.Uint16(data[offset+30:]))
		commentLength := int(binary.LittleEndian.Uint16(data[offset+32:]))
		header := int(binary.LittleEndian.Uint32(data[offset+42:]))
		name := string(data[offset+46 : offset+46+nameLength])
		start := header + 30 + int(binary.LittleEndian.Uint16(data[header+26:])) + int(binary.LittleEndian.Uint16(data[header+28:]))
		digest := sha256.Sum256(data[start : start+int(compressed)])
		entries = append(entries, templateEntryInfo{
			Name: name, Method: method, CRC32: crc, CompressedSize: compressed, Size: size, CompressedSha256: hex.EncodeToString(digest[:]),
		})
		offset += 46 + nameLength + extraLength + commentLength
	}
	return entries
}

func readZipParts(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string][]byte{}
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
		parts[file.Name] = content
	}
	return parts
}

func reviveTemplateValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		if text, isDate := typed["$date"].(string); isDate {
			moment, err := time.Parse(time.RFC3339Nano, text)
			if err != nil {
				panic(err)
			}
			return moment
		}
		copied := make(map[string]any, len(typed))
		for key, item := range typed {
			copied[key] = reviveTemplateValue(item)
		}
		return copied
	case []any:
		copied := make([]any, len(typed))
		for index, item := range typed {
			copied[index] = reviveTemplateValue(item)
		}
		return copied
	}
	return value
}

var goAPIWordingRules = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`and createWriter got no value for it\. Fix: pass \{ values: \{ (.+?): \.\.\. \} \} to createWriter, or remove`),
		`and NewWriter got no value for it. Fix: pass TemplateWriterOptions{Values: map[string]any{"$1": ...}} to NewWriter or CreateFile, or remove`},
	{regexp.MustCompile(`Fix: use writer\.area\(name\)\.writeRows\(\.\.\.\), writeObjects or writeChunk\.`),
		`Fix: use writer.Area(name) and its WriteRows, WriteObjects or WriteChunk.`},
	{regexp.MustCompile(`so writeObjects cannot find the columns\. Fix: put \{\{key\}\} in the cells of the area row, name a table, or use writeRows\.`),
		`so WriteObjects cannot find the columns. Fix: put {{key}} in the cells of the area row, name a table with TemplateOptions{Area: xlsx.TableArea("Sales")}, or use WriteRows.`},
	{regexp.MustCompile(regexp.QuoteMeta(`Or name the area: { area: { table: 'Sales' } } or { area: { sheet: 'Data', cell: 'A5' } }. A {{key}} cell whose key is in the option values of createWriter is a single value, not part of an area.`)),
		`Or name the area: TemplateOptions{Area: xlsx.TableArea("Sales")} or TemplateOptions{Area: xlsx.CellArea("Data", "A5")}. A {{key}} cell whose key is in TemplateWriterOptions.Values is a single value, not part of an area.`},
	{regexp.MustCompile(regexp.QuoteMeta(`Fix: give the single values in the option values of createWriter, or write the keys of an area as {{area.key}} (for example {{items.price}}), or name the area: { area: { table: 'Sales' } } or { area: { sheet: 'Data', cell: 'A5' } }.`)),
		`Fix: give the single values in TemplateWriterOptions.Values, or write the keys of an area as {{area.key}} (for example {{items.price}}), or name the area: TemplateOptions{Area: xlsx.TableArea("Sales")} or TemplateOptions{Area: xlsx.CellArea("Data", "A5")}.`},
	{regexp.MustCompile(regexp.QuoteMeta(`pass { allowActiveContent: true } to openTemplate.`)),
		`set TemplateOptions.AllowActiveContent to true in OpenTemplate, OpenTemplateReader or OpenTemplateStream.`},
}

func goAPIWording(message string) string {
	for _, rule := range goAPIWordingRules {
		message = rule.pattern.ReplaceAllString(message, rule.replacement)
	}
	return message
}

func checkTemplateFailure(t *testing.T, err error, want templateErrorFile) {
	t.Helper()
	var templateFailure *TemplateError
	var readFailure *ReadError
	wantMessage := goAPIWording(want.Message)
	switch {
	case errors.As(err, &templateFailure):
		if want.Class != "TemplateError" || want.Code != string(templateFailure.Code) || wantMessage != templateFailure.Message {
			t.Fatalf("got TemplateError %s %q, want %s %s %q", templateFailure.Code, templateFailure.Message, want.Class, want.Code, wantMessage)
		}
	case errors.As(err, &readFailure):
		if want.Class != "XlsxReadError" || want.Code != string(readFailure.Code) || wantMessage != readFailure.Message {
			t.Fatalf("got ReadError %s %q, want %s %s %q", readFailure.Code, readFailure.Message, want.Class, want.Code, wantMessage)
		}
	default:
		t.Fatalf("unexpected error %v, want %s %s", err, want.Class, want.Code)
	}
}

func runTemplateCase(t *testing.T, base string, async bool) []byte {
	t.Helper()
	var info templateWriterCaseFile
	readTemplateJSON(t, filepath.Join(base, "case.json"), &info)
	input, err := os.ReadFile(filepath.Join(base, "input.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	var failure templateErrorFile
	hasFailure := false
	if _, statErr := os.Stat(filepath.Join(base, "error.json")); statErr == nil {
		readTemplateJSON(t, filepath.Join(base, "error.json"), &failure)
		hasFailure = true
	}
	if hasFailure && failure.Stage == "open" {
		return nil
	}
	template, err := OpenTemplateReader(bytes.NewReader(input), int64(len(input)), templateOptionsOfCase(info.templateCaseFile), templateOpenOptionsOfCase(info.templateCaseFile)...)
	if err != nil {
		t.Fatalf("open failed: %v", err)
	}
	defer template.Close()
	values := reviveTemplateValue(info.Values).(map[string]any)
	options := TemplateWriterOptions{Values: values, Async: async}
	if info.WriterOptions.DateTimeZone == "utc" {
		options.Location = time.UTC
	}
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, options)
	if err != nil {
		if !hasFailure {
			t.Fatalf("NewWriter failed: %v", err)
		}
		checkTemplateFailure(t, err, failure)
		return nil
	}
	for _, write := range info.Writes {
		if write.Kind == "rows" {
			rows := templateRowsOf(write.Rows)
			if write.Area == nil {
				err = writer.WriteRows(rows)
			} else {
				var area *TemplateAreaWriter
				if area, err = writer.Area(*write.Area); err == nil {
					err = area.WriteRows(rows)
				}
			}
			if err != nil {
				break
			}
			continue
		}
		list := make([]map[string]any, len(write.Objects))
		for index, object := range write.Objects {
			list[index] = reviveTemplateValue(object).(map[string]any)
		}
		if write.Area == nil {
			err = writer.WriteObjects(list)
		} else {
			var area *TemplateAreaWriter
			if area, err = writer.Area(*write.Area); err == nil {
				err = area.WriteObjects(list)
			}
		}
		if err != nil {
			break
		}
	}
	var result TemplateResult
	if err == nil {
		result, err = writer.Close()
	}
	if err != nil {
		if !hasFailure {
			t.Fatalf("write failed: %v", err)
		}
		checkTemplateFailure(t, err, failure)
		return nil
	}
	if hasFailure {
		t.Fatalf("the fill worked, npm failed with %s", failure.Code)
	}
	compareTemplateResult(t, base, result)
	compareTemplateOutput(t, base, input, output.Bytes())
	return output.Bytes()
}

func compareTemplateResult(t *testing.T, base string, got TemplateResult) {
	t.Helper()
	var want templateResultFile
	readTemplateJSON(t, filepath.Join(base, "result.json"), &want)
	if got.Rows != want.Rows || got.Sheet != want.Sheet || got.FirstRow != want.FirstRow || got.LastRow != want.LastRow || got.MovedRows != want.MovedRows || len(got.Areas) != len(want.Areas) {
		t.Fatalf("result %+v, want %+v", got, want)
	}
	for index, area := range want.Areas {
		have := got.Areas[index]
		if have.Name != area.Name || have.Sheet != area.Sheet || have.Rows != area.Rows || have.FirstRow != area.FirstRow || have.LastRow != area.LastRow {
			t.Fatalf("area result %d: %+v, want %+v", index, have, area)
		}
	}
}

func compareTemplateOutput(t *testing.T, base string, input, output []byte) {
	t.Helper()
	var want []templateEntryInfo
	readTemplateJSON(t, filepath.Join(base, "entries.json"), &want)
	have := listTemplateEntries(t, output)
	if len(have) != len(want) {
		t.Fatalf("%d entries, want %d", len(have), len(want))
	}
	inputByName := map[string]templateEntryInfo{}
	for _, entry := range listTemplateEntries(t, input) {
		inputByName[entry.Name] = entry
	}
	parts := readZipParts(t, output)
	for index, entry := range want {
		got := have[index]
		if got.Name != entry.Name {
			t.Fatalf("entry %d is %s, want %s", index, got.Name, entry.Name)
		}
		expected, err := os.ReadFile(filepath.Join(base, "parts", filepath.FromSlash(entry.Name)))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(parts[entry.Name], expected) {
			t.Fatalf("part %s differs\n got: %s\nwant: %s", entry.Name, abbreviate(parts[entry.Name]), abbreviate(expected))
		}
		if got.CRC32 != entry.CRC32 || got.Size != entry.Size || got.Method != entry.Method {
			t.Fatalf("entry %s: crc %08x size %d method %d, want crc %08x size %d method %d", entry.Name, got.CRC32, got.Size, got.Method, entry.CRC32, entry.Size, entry.Method)
		}
		if original, found := inputByName[entry.Name]; found && original.CompressedSha256 == entry.CompressedSha256 {
			if got.CompressedSha256 != entry.CompressedSha256 || got.CompressedSize != entry.CompressedSize {
				t.Fatalf("raw entry %s changed: %+v, want %+v", entry.Name, got, entry)
			}
		}
	}
}

func abbreviate(data []byte) string {
	text := string(data)
	if len(text) > 600 {
		return text[:600] + "..."
	}
	return text
}

func TestTemplateConformance(t *testing.T) {
	root := filepath.Join("testdata", "conformance", "template")
	folders, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	successes := 0
	failures := 0
	for _, folder := range folders {
		if !folder.IsDir() {
			continue
		}
		base := filepath.Join(root, folder.Name())
		t.Run(folder.Name(), func(t *testing.T) {
			synchronous := runTemplateCase(t, base, false)
			asynchronous := runTemplateCase(t, base, true)
			if synchronous == nil {
				if asynchronous != nil {
					t.Fatal("the async path made a file, the sync path failed")
				}
				failures++
				return
			}
			syncParts := readZipParts(t, synchronous)
			asyncParts := readZipParts(t, asynchronous)
			if len(syncParts) != len(asyncParts) {
				t.Fatalf("%d parts on the sync path, %d on the async path", len(syncParts), len(asyncParts))
			}
			for name, content := range syncParts {
				if sha256.Sum256(content) != sha256.Sum256(asyncParts[name]) {
					t.Fatalf("part %s differs between the sync and the async path", name)
				}
			}
			successes++
		})
	}
	if successes < 20 || failures < 10 {
		t.Fatalf("%d fills and %d failures compared", successes, failures)
	}
}

func TestTemplateMessageWordingTable(t *testing.T) {
	got := goAPIWording("The template has a {{customer}} cell outside the area, and createWriter got no value for it. Fix: pass { values: { customer: ... } } to createWriter, or remove the cell from the template.")
	want := "The template has a {{customer}} cell outside the area, and NewWriter got no value for it. " +
		"Fix: pass TemplateWriterOptions{Values: map[string]any{\"customer\": ...}} to NewWriter or CreateFile, or remove the cell from the template."
	if got != want {
		t.Fatalf("got %q", got)
	}
	if strings.Contains(goAPIWording("Fix: use writer.area(name).writeRows(...), writeObjects or writeChunk."), "writer.area") {
		t.Fatal("the area rule did not apply")
	}
}
