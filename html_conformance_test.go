package xlsx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func loadConformanceHTMLCases(t *testing.T) []conformanceCase {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", "conformance", "html-cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []conformanceCase
	if err := json.Unmarshal(content, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func TestHTMLConformanceCasesExist(t *testing.T) {
	if cases := loadConformanceHTMLCases(t); len(cases) < 70 {
		t.Fatalf("only %d HTML cases", len(cases))
	}
}
