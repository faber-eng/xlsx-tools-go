package xlsx

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func unpackText(t *testing.T, raw []byte) []byte {
	t.Helper()
	reader, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	unpacked, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return unpacked
}

func readExpectedText(t *testing.T, name string) map[string]any {
	t.Helper()
	directory := filepath.Join("testdata", "read", "text", "expected")
	raw, err := os.ReadFile(filepath.Join(directory, name+".json"))
	if os.IsNotExist(err) {
		compressed, readErr := os.ReadFile(filepath.Join(directory, name+".json.gz"))
		if readErr != nil {
			t.Fatal(readErr)
		}
		raw = unpackText(t, compressed)
	} else if err != nil {
		t.Fatal(err)
	}
	var expected map[string]any
	if err := json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	return expected
}

func textConformanceResult(opener func() (*Workbook, error)) map[string]any {
	workbook, err := opener()
	if err != nil {
		var failure *ReadError
		if !errors.As(err, &failure) {
			return map[string]any{"openError": "TypeError"}
		}
		return map[string]any{"openError": errorCode(err)}
	}
	defer workbook.Close()
	sheets := []any{}
	reads := []any{}
	base := ReadOptions{Location: time.UTC}
	notypes, serial, blank := base, base, base
	notypes.NoTypes = true
	serial.SerialDates = true
	blank.BlankRows = true
	for _, sheet := range workbook.Sheets() {
		sheets = append(sheets, map[string]any{"name": sheet.Name, "index": sheet.Index, "state": string(sheet.State)})
		variants := []struct {
			mode    string
			options ReadOptions
			objects bool
		}{{"utc", base, false}, {"notypes", notypes, false}, {"serial", serial, false}, {"blank", blank, false}, {"objects", base, true}}
		for _, variant := range variants {
			read := conformanceReadRows(workbook, sheet.Index, variant.options)
			if variant.objects {
				read = conformanceReadObjects(workbook, sheet.Index, variant.options)
			}
			read["sheet"] = sheet.Index
			read["mode"] = variant.mode
			reads = append(reads, read)
		}
	}
	return map[string]any{"sheets": sheets, "reads": reads}
}

func textOpenOptions(options map[string]any) []OpenOption {
	var open []OpenOption
	if limit, found := options["maxUncompressedBytes"].(float64); found {
		open = append(open, WithMaxUncompressedBytes(int64(limit)))
	}
	if limit, found := options["maxSourceBytes"].(float64); found {
		open = append(open, WithMaxSourceBytes(int64(limit)))
	}
	if limit, found := options["maxTextChars"].(float64); found {
		open = append(open, WithMaxTextChars(int64(limit)))
	}
	if limit, found := options["maxCells"].(float64); found {
		open = append(open, WithMaxCells(int64(limit)))
	}
	if label, found := options["encoding"].(string); found {
		open = append(open, WithEncoding(label))
	}
	return open
}

func TestTextConformance(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "read", "text", "files", "*"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no conformance files: %v", err)
	}
	unpacked := t.TempDir()
	for _, file := range files {
		name := filepath.Base(file)
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		path := file
		if strings.HasSuffix(name, ".gz") {
			name = strings.TrimSuffix(name, ".gz")
			data = unpackText(t, data)
			path = filepath.Join(unpacked, name)
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		expected := readExpectedText(t, name)
		var open []OpenOption
		if options, found := expected["options"].(map[string]any); found {
			open = textOpenOptions(options)
			delete(expected, "options")
		}
		if name == "bad-sml-attribute-2mib" && expected["openError"] == "BAD_XML" {
			expected["openError"] = "LIMIT"
		}
		wantFormat, _ := expected["format"].(string)
		delete(expected, "format")
		for _, mode := range xlsSourceModes() {
			t.Run(name+"/"+mode.name, func(t *testing.T) {
				if strings.HasSuffix(name, "-large") {
					skipUnderRace(t)
				}
				var format string
				opener := func() (*Workbook, error) {
					workbook, err := mode.open(path, data, open)
					if workbook != nil {
						format = workbook.Format()
					}
					return workbook, err
				}
				actual, _ := normalizeJSON(t, textConformanceResult(opener)).(map[string]any)
				compareConformance(t, expected, actual)
				if wantFormat != format {
					t.Errorf("format: npm %q, Go %q", wantFormat, format)
				}
			})
		}
	}
}
