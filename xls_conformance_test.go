package xlsx

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readExpectedXls(t *testing.T, name string) map[string]any {
	t.Helper()
	directory := filepath.Join("testdata", "read", "xls", "expected")
	raw, err := os.ReadFile(filepath.Join(directory, name+".json"))
	if os.IsNotExist(err) {
		var compressed []byte
		compressed, err = os.ReadFile(filepath.Join(directory, name+".json.gz"))
		if err != nil {
			t.Fatal(err)
		}
		reader, gzipErr := gzip.NewReader(bytes.NewReader(compressed))
		if gzipErr != nil {
			t.Fatal(gzipErr)
		}
		raw, err = io.ReadAll(reader)
	}
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]any
	if err := json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	return expected
}

type xlsSourceMode struct {
	name string
	open func(path string, data []byte, options []OpenOption) (*Workbook, error)
}

func xlsSourceModes() []xlsSourceMode {
	return []xlsSourceMode{
		{"path", func(path string, _ []byte, options []OpenOption) (*Workbook, error) {
			return OpenWorkbook(path, options...)
		}},
		{"readerat", func(_ string, data []byte, options []OpenOption) (*Workbook, error) {
			return OpenWorkbookReader(bytes.NewReader(data), int64(len(data)), options...)
		}},
		{"stream", func(_ string, data []byte, options []OpenOption) (*Workbook, error) {
			return OpenWorkbookStream(&chunkReader{data: data, size: 5000}, options...)
		}},
	}
}

func TestXlsReaderConformance(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "read", "xls", "files", "*"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no conformance files: %v", err)
	}
	for _, file := range files {
		name := filepath.Base(file)
		expected := readExpectedXls(t, name)
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var shared int64
		var open []OpenOption
		if options, found := expected["options"].(map[string]any); found {
			if limit, found := options["maxSharedStringBytes"].(float64); found {
				shared = int64(limit)
			}
			if budget, found := options["maxUncompressedBytes"].(float64); found {
				open = append(open, WithMaxUncompressedBytes(int64(budget)))
			}
			if limit, found := options["maxSourceBytes"].(float64); found {
				open = append(open, WithMaxSourceBytes(int64(limit)))
			}
			if limit, found := options["maxTextChars"].(float64); found {
				open = append(open, WithMaxTextChars(int64(limit)))
			}
			delete(expected, "options")
		}
		wantFormat, _ := expected["format"].(string)
		delete(expected, "format")
		for _, mode := range xlsSourceModes() {
			t.Run(strings.TrimSuffix(name, filepath.Ext(name))+"/"+mode.name, func(t *testing.T) {
				var format string
				opener := func() (*Workbook, error) {
					workbook, err := mode.open(file, data, open)
					if workbook != nil {
						format = workbook.Format()
					}
					return workbook, err
				}
				actual, _ := normalizeJSON(t, conformanceResultOf(opener, shared)).(map[string]any)
				compareConformance(t, expected, actual)
				if wantFormat != "" && format != wantFormat {
					t.Errorf("format: npm %q, Go %q", wantFormat, format)
				}
			})
		}
	}
}
