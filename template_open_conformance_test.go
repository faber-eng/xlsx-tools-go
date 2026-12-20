package xlsx

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type templateCaseFile struct {
	Open struct {
		Sheet string `json:"sheet"`
		Area  *struct {
			Table string `json:"table"`
			Sheet string `json:"sheet"`
			Cell  string `json:"cell"`
		} `json:"area"`
		AllowActiveContent   bool  `json:"allowActiveContent"`
		MaxUncompressedBytes int64 `json:"maxUncompressedBytes"`
	} `json:"open"`
}

type templateOpenFile struct {
	Areas []struct {
		Name        string   `json:"name"`
		Sheet       string   `json:"sheet"`
		Row         int      `json:"row"`
		FirstColumn int      `json:"firstColumn"`
		LastColumn  int      `json:"lastColumn"`
		Keys        []string `json:"keys"`
	} `json:"areas"`
	Markers []struct {
		Key   string  `json:"key"`
		Area  *string `json:"area"`
		Sheet string  `json:"sheet"`
		Cell  string  `json:"cell"`
	} `json:"markers"`
}

type templateErrorFile struct {
	Stage   string `json:"stage"`
	Class   string `json:"class"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func templateOpenOptionsOfCase(info templateCaseFile) []OpenOption {
	if info.Open.MaxUncompressedBytes > 0 {
		return []OpenOption{WithMaxUncompressedBytes(info.Open.MaxUncompressedBytes)}
	}
	return nil
}

func templateOptionsOfCase(info templateCaseFile) TemplateOptions {
	options := TemplateOptions{Sheet: info.Open.Sheet, AllowActiveContent: info.Open.AllowActiveContent}
	if info.Open.Area != nil {
		if info.Open.Area.Table != "" {
			options.Area = TableArea(info.Open.Area.Table)
		} else {
			options.Area = CellArea(info.Open.Area.Sheet, info.Open.Area.Cell)
		}
	}
	return options
}

func TestTemplateOpenConformance(t *testing.T) {
	root := filepath.Join("testdata", "conformance", "template")
	folders, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	matched := 0
	seen := map[string]bool{}
	for _, folder := range folders {
		if !folder.IsDir() {
			continue
		}
		name := folder.Name()
		seen[name] = true
		t.Run(name, func(t *testing.T) {
			base := filepath.Join(root, name)
			var info templateCaseFile
			readTemplateJSON(t, filepath.Join(base, "case.json"), &info)
			input, err := os.ReadFile(filepath.Join(base, "input.xlsx"))
			if err != nil {
				t.Fatal(err)
			}
			template, openErr := OpenTemplateReader(bytes.NewReader(input), int64(len(input)), templateOptionsOfCase(info), templateOpenOptionsOfCase(info)...)
			var failure templateErrorFile
			hasFailure := false
			if _, statErr := os.Stat(filepath.Join(base, "error.json")); statErr == nil {
				readTemplateJSON(t, filepath.Join(base, "error.json"), &failure)
				hasFailure = true
			}
			if hasFailure && failure.Stage == "open" {
				if openErr == nil {
					template.Close()
					t.Fatalf("open succeeded, npm failed with %s", failure.Code)
				}
				var readFailure *ReadError
				var templateFailure *TemplateError
				switch {
				case errors.As(openErr, &templateFailure):
					if failure.Class != "TemplateError" || failure.Code != string(templateFailure.Code) || goAPIWording(failure.Message) != templateFailure.Message {
						t.Fatalf("got TemplateError %s %q, want %s %s %q", templateFailure.Code, templateFailure.Message, failure.Class, failure.Code, failure.Message)
					}
				case errors.As(openErr, &readFailure):
					if failure.Class != "XlsxReadError" || failure.Code != string(readFailure.Code) || goAPIWording(failure.Message) != readFailure.Message {
						t.Fatalf("got ReadError %s %q, want %s %s %q", readFailure.Code, readFailure.Message, failure.Class, failure.Code, failure.Message)
					}
				default:
					t.Fatalf("unexpected error %v", openErr)
				}
				matched++
				return
			}
			if openErr != nil {
				t.Fatalf("open failed: %v", openErr)
			}
			defer template.Close()
			var want templateOpenFile
			readTemplateJSON(t, filepath.Join(base, "open.json"), &want)
			areas := template.Areas()
			if len(areas) != len(want.Areas) {
				t.Fatalf("%d areas, want %d", len(areas), len(want.Areas))
			}
			for index, area := range want.Areas {
				got := areas[index]
				if got.Name != area.Name || got.Sheet != area.Sheet || got.Row != area.Row || got.FirstColumn != area.FirstColumn || got.LastColumn != area.LastColumn || !reflect.DeepEqual(got.Keys, area.Keys) {
					t.Fatalf("area %d: got %+v, want %+v", index, got, area)
				}
			}
			markers := template.Markers()
			if len(markers) != len(want.Markers) {
				t.Fatalf("%d markers, want %d", len(markers), len(want.Markers))
			}
			for index, marker := range want.Markers {
				got := markers[index]
				wantArea := ""
				if marker.Area != nil {
					wantArea = *marker.Area
				}
				if got.Key != marker.Key || got.Area != wantArea || got.Sheet != marker.Sheet || got.Cell != marker.Cell {
					t.Fatalf("marker %d: got %+v, want %+v", index, got, marker)
				}
			}
			matched++
		})
	}
	for _, name := range []string{"error-three-d-reference", "error-relative-rule-later-sheet", "error-relative-below-area", "error-formula-too-long-after-move"} {
		if !seen[name] {
			t.Errorf("the case %s is missing", name)
		}
	}
	if matched < 34 {
		t.Fatalf("only %d cases matched", matched)
	}
}
