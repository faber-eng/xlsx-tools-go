package xlsx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestTemplateConformanceFolderParses(t *testing.T) {
	root := filepath.Join("testdata", "conformance", "template")
	folders, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(folders) < 20 {
		t.Fatalf("only %d cases", len(folders))
	}
	for _, folder := range folders {
		if !folder.IsDir() {
			continue
		}
		base := filepath.Join(root, folder.Name())
		var info struct {
			Name   string `json:"name"`
			Writes []struct {
				Area  *string          `json:"area"`
				Count int              `json:"count"`
				Rows  []map[string]any `json:"objects"`
			} `json:"writes"`
		}
		readTemplateJSON(t, filepath.Join(base, "case.json"), &info)
		if info.Name != folder.Name() {
			t.Fatalf("%s: case name %q", folder.Name(), info.Name)
		}
		if _, err := os.Stat(filepath.Join(base, "input.xlsx")); err != nil {
			t.Fatal(err)
		}
		_, errorMissing := os.Stat(filepath.Join(base, "error.json"))
		_, resultMissing := os.Stat(filepath.Join(base, "result.json"))
		if (errorMissing == nil) == (resultMissing == nil) {
			t.Fatalf("%s: needs exactly one of error.json and result.json", folder.Name())
		}
		if errorMissing == nil {
			var failure struct {
				Stage   string `json:"stage"`
				Class   string `json:"class"`
				Code    string `json:"code"`
				Message string `json:"message"`
			}
			readTemplateJSON(t, filepath.Join(base, "error.json"), &failure)
			if failure.Stage == "" || failure.Class == "" || failure.Code == "" || failure.Message == "" {
				t.Fatalf("%s: incomplete error.json", folder.Name())
			}
			continue
		}
		var entries []struct {
			Name   string `json:"name"`
			Method int    `json:"method"`
			Sha    string `json:"compressedSha256"`
		}
		readTemplateJSON(t, filepath.Join(base, "entries.json"), &entries)
		var open struct {
			Areas   []map[string]any `json:"areas"`
			Markers []map[string]any `json:"markers"`
		}
		readTemplateJSON(t, filepath.Join(base, "open.json"), &open)
		var result map[string]any
		readTemplateJSON(t, filepath.Join(base, "result.json"), &result)
		for _, entry := range entries {
			if _, err := os.Stat(filepath.Join(base, "parts", filepath.FromSlash(entry.Name))); err != nil {
				t.Fatalf("%s: %v", folder.Name(), err)
			}
			if len(entry.Sha) != 64 {
				t.Fatalf("%s: %s has no SHA-256", folder.Name(), entry.Name)
			}
		}
	}
}

func readTemplateJSON(t *testing.T, path string, target any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}
