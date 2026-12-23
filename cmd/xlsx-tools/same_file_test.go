package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestConvertRefusesALinkAndADifferentSpellingOfTheInput(t *testing.T) {
	folder := t.TempDir()
	input := filepath.Join(folder, "links.csv")
	if err := os.WriteFile(input, []byte("a,b\n1,2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	outputs := []string{input}
	if runtime.GOOS == "windows" {
		outputs = append(outputs, strings.ToUpper(input))
	}
	hard, soft := filepath.Join(folder, "hard.xlsx"), filepath.Join(folder, "soft.xlsx")
	if os.Link(input, hard) == nil {
		outputs = append(outputs, hard)
	}
	if os.Symlink(input, soft) == nil {
		outputs = append(outputs, soft)
	}
	for _, output := range outputs {
		result := invoke(t, "", "convert", input, output, "--to", "xlsx")
		if result.code != 2 || !strings.Contains(result.stderr, "The input and the output are the same file") {
			t.Fatalf("%s: code %d, %s", output, result.code, result.stderr)
		}
		content, err := os.ReadFile(input)
		if err != nil || string(content) != "a,b\n1,2\n" {
			t.Fatalf("%s: the input changed: %q, %v", output, content, err)
		}
	}
}
