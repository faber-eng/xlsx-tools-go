package xlsx

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

type readmeBlock struct {
	line int
	code string
}

const readmeFencePrefix = "```go"

const readmePrelude = `
var (
	writer   *xlsx.Writer
	sales    []map[string]any
	output   io.Writer
	file     io.Reader
	response http.ResponseWriter
	request  *http.Request
)

type Order struct {
	Number string
	Total  float64
	Date   string
}
`

var readmeStdImports = []string{"errors", "fmt", "io", "net/http", "os", "strconv", "strings", "time"}

func readmeGoBlocks(t *testing.T) []readmeBlock {
	t.Helper()
	data, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	var blocks []readmeBlock
	var current []string
	start := 0
	inside := false
	for index, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		switch {
		case !inside && strings.HasPrefix(line, readmeFencePrefix):
			inside = true
			start = index + 1
			current = current[:0]
		case inside && strings.HasPrefix(line, "```"):
			inside = false
			blocks = append(blocks, readmeBlock{line: start, code: strings.Join(current, "\n") + "\n"})
		case inside:
			current = append(current, line)
		}
	}
	return blocks
}

func readmeSignaturesOnly(lines []string) bool {
	seen := false
	for _, line := range lines {
		if strings.HasPrefix(line, "func ") {
			seen = true
			if strings.HasSuffix(strings.TrimSpace(line), "{") {
				return false
			}
		}
	}
	return seen
}

func readmeHasFunctionBody(lines []string) bool {
	for _, line := range lines {
		if strings.HasPrefix(line, "func ") && strings.HasSuffix(strings.TrimSpace(line), "{") {
			return true
		}
	}
	return false
}

func readmeImports(code string) string {
	var out strings.Builder
	out.WriteString("import (\n")
	for _, path := range readmeStdImports {
		name := path[strings.LastIndex(path, "/")+1:]
		if regexp.MustCompile(`\b`+name+`\.`).MatchString(code) || path == "io" || path == "net/http" {
			out.WriteString("\t\"" + path + "\"\n")
		}
	}
	out.WriteString("\n\txlsx \"github.com/faber-eng/xlsx-tools-go\"\n)\n")
	return out.String()
}

func readmeSource(block readmeBlock) (string, bool) {
	lines := strings.Split(strings.TrimRight(block.code, "\n"), "\n")
	switch {
	case strings.HasPrefix(lines[0], "package "):
		return block.code, true
	case readmeSignaturesOnly(lines):
		return "", false
	case readmeHasFunctionBody(lines):
		return "package samples\n\n" + readmeImports(block.code) + readmePrelude + "\n" + block.code, true
	case strings.HasPrefix(lines[0], "{"):
		var list strings.Builder
		for _, line := range lines {
			list.WriteString(line + ",\n")
		}
		return "package samples\n\n" + readmeImports(block.code) + readmePrelude + "\nvar cells = []xlsx.Cell{\n" + list.String() + "}\n", true
	}
	return "package samples\n\n" + readmeImports(block.code) + readmePrelude + "\nfunc sample() error {\n" + block.code + "\treturn nil\n}\n", true
}

func TestReadmeGoSamplesCompile(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go tool not found")
	}
	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	goMod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	goSum, err := os.ReadFile("go.sum")
	if err != nil {
		t.Fatal(err)
	}
	module := string(goMod)
	module = strings.Replace(module, "module github.com/faber-eng/xlsx-tools-go", "module readmesamples", 1)
	module += "\nrequire github.com/faber-eng/xlsx-tools-go v0.0.0\n\nreplace github.com/faber-eng/xlsx-tools-go => " + strconv.Quote(filepath.ToSlash(root)) + "\n"

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(module), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.sum"), goSum, 0o600); err != nil {
		t.Fatal(err)
	}
	written := 0
	for _, block := range readmeGoBlocks(t) {
		source, ok := readmeSource(block)
		if !ok {
			continue
		}
		sub := filepath.Join(dir, "line"+strconv.Itoa(block.line))
		if err := os.MkdirAll(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sub, "main.go"), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		written++
	}
	if written == 0 {
		t.Fatal("README.md has no Go samples")
	}
	command := exec.Command(goTool, "vet", "./...")
	command.Dir = dir
	command.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("README samples do not compile (directory names are README line numbers):\n%s", output)
	}
}
