package examples_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

var update = flag.Bool("update", false, "rewrite the expected files")

type invocation struct {
	args     []string
	wantExit int
}

type example struct {
	slug       string
	runs       []invocation
	outputs    []string
	transcript bool
}

var examples = []example{
	{slug: "10-merged-header-and-groups", outputs: []string{"10-merged-header-and-groups.xlsx"}},
	{slug: "11-sales-charts", outputs: []string{"11-sales-charts.xlsx"}},
	{slug: "12-product-catalog-pictures", outputs: []string{"12-product-catalog-pictures.xlsx"}},
	{slug: "13-order-form-with-lists", outputs: []string{"13-order-form-with-lists.xlsx"}},
	{slug: "14-split-across-sheets", outputs: []string{"14-split-across-sheets.xlsx"}},
	{slug: "15-xlsx-to-buffer", outputs: []string{"15-xlsx-to-buffer.xlsx"}},
	{slug: "16-import-objects"},
	{slug: "17-read-bank-export"},
	{slug: "18-convert-old-xls", outputs: []string{"18-convert-old-xls.xlsx"}},
	{slug: "19-list-sheets"},
	{slug: "20-formulas-round-trip", outputs: []string{"20-quote.xlsx", "20-untrusted-copy.xlsx"}},
	{slug: "21-workbook-to-json", outputs: []string{"21-orders.json", "21-orders.ndjson"}},
	{slug: "22-json-to-xlsx", outputs: []string{"22-orders.xlsx", "22-events.xlsx"}},
	{slug: "23-stop-export-on-timeout", outputs: []string{"23-stop-export-on-timeout.xlsx"}},
	{slug: "24-web-frameworks", runs: []invocation{{args: []string{"-check"}}}, outputs: []string{"24-web-frameworks.xlsx"}},
	{slug: "26-fill-template", outputs: []string{"26-invoice.xlsx"}},
	{
		slug: "25-command-line-job",
		runs: []invocation{
			{args: []string{"-in", "examples/25-command-line-job/orders.csv", "-out", outputToken + "/25-orders.xlsx", "-sheet", "Orders"}},
			{args: []string{"-in", "examples/25-command-line-job/bad.csv", "-out", outputToken + "/25-bad.xlsx"}, wantExit: 1},
			{args: []string{"-in", "examples/25-command-line-job/bad.csv", "-out", outputToken + "/25-orders.xlsx"}, wantExit: 1},
			{args: []string{"-in", "examples/25-command-line-job/orders.csv", "-out", "examples/25-command-line-job/orders.csv"}, wantExit: 2},
			{args: []string{}, wantExit: 2},
			{args: []string{"-h"}},
		},
		outputs:    []string{"25-orders.xlsx"},
		transcript: true,
	},
}

const outputToken = "{output}"

func TestExamples(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	checkExampleList(t, root)
	binaries := t.TempDir()
	for _, e := range examples {
		t.Run(e.slug, func(t *testing.T) {
			t.Parallel()
			runExample(t, root, binaries, e)
		})
	}
}

func checkExampleList(t *testing.T, root string) {
	t.Helper()
	listed := make(map[string]bool, len(examples))
	for _, e := range examples {
		if listed[e.slug] {
			t.Errorf("example %s is in the list twice", e.slug)
		}
		listed[e.slug] = true
	}
	folders, err := filepath.Glob(filepath.Join(root, "examples", "[0-9][0-9]-*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		slug := filepath.Base(folder)
		info, err := os.Stat(filepath.Join(folder, "expected"))
		if err != nil || !info.IsDir() {
			if listed[slug] {
				t.Errorf("example %s is in the list but has no expected folder", slug)
			}
			continue
		}
		if !listed[slug] {
			t.Errorf("example %s has an expected folder but is not in the test list", slug)
		}
		delete(listed, slug)
	}
	for slug := range listed {
		t.Errorf("example %s is in the list but its folder does not exist", slug)
	}
}

func listFiles(t *testing.T, directory string) []string {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return names
}

func runExample(t *testing.T, root, binaries string, e example) {
	binary := filepath.Join(binaries, e.slug)
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command(goTool(), "build", "-o", binary, "./examples/"+e.slug)
	build.Dir = root
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, output)
	}

	outputDirectory := t.TempDir()

	runs := e.runs
	if len(runs) == 0 {
		runs = []invocation{{}}
	}
	var transcript bytes.Buffer
	for _, r := range runs {
		args := make([]string, len(r.args))
		shown := make([]string, len(r.args))
		for index, arg := range r.args {
			args[index] = strings.ReplaceAll(arg, outputToken, outputDirectory)
			shown[index] = strings.ReplaceAll(arg, outputToken, "examples/output")
		}
		stdout, stderr, exit := runBinary(t, root, binary, args, outputDirectory)
		if exit != r.wantExit {
			t.Fatalf("%s: exit code %d, want %d\nstdout:\n%s\nstderr:\n%s", e.slug, exit, r.wantExit, stdout, stderr)
		}
		if e.transcript {
			transcript.WriteString("$ csv2xlsx " + strings.Join(shown, " ") + "\n")
			transcript.Write(stdout)
			for _, line := range strings.SplitAfter(string(stderr), "\n") {
				if line != "" {
					transcript.WriteString("stderr: " + line)
				}
			}
			transcript.WriteString("exit code: " + strconv.Itoa(exit) + "\n")
			continue
		}
		if len(stderr) > 0 {
			t.Fatalf("%s: unexpected stderr:\n%s", e.slug, stderr)
		}
		transcript.Write(stdout)
	}

	expectedDirectory := filepath.Join(root, "examples", e.slug, "expected")
	compare(t, e.slug, expectedDirectory, "stdout.txt", transcript.Bytes())
	wantFiles := append([]string{}, e.outputs...)
	sort.Strings(wantFiles)
	if gotFiles := listFiles(t, outputDirectory); !slices.Equal(gotFiles, wantFiles) {
		t.Errorf("%s: the program wrote the files %q, want %q", e.slug, gotFiles, wantFiles)
	}
	compared := map[string]bool{"stdout.txt": true}
	for _, name := range e.outputs {
		path := filepath.Join(outputDirectory, name)
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: output file %s is missing: %v", e.slug, name, err)
		}
		expectedName := strings.TrimLeft(strings.TrimLeft(name, "0123456789"), "-")
		if strings.HasSuffix(name, ".xlsx") {
			dump, err := dumpWorkbook(path, got)
			if err != nil {
				t.Fatalf("%s: read %s back: %v", e.slug, name, err)
			}
			got = dump
			expectedName += ".json"
		}
		compare(t, e.slug, expectedDirectory, expectedName, got)
		compared[expectedName] = true
	}
	if *update {
		return
	}
	for _, name := range listFiles(t, expectedDirectory) {
		if !compared[name] {
			t.Errorf("%s: expected file %s is not compared with any output", e.slug, name)
		}
	}
}

func goTool() string {
	if path, err := exec.LookPath("go"); err == nil {
		return path
	}
	name := "go"
	if runtime.GOOS == "windows" {
		name = "go.exe"
	}
	return filepath.Join(runtime.GOROOT(), "bin", name)
}

func runBinary(t *testing.T, root, binary string, args []string, outputDirectory string) ([]byte, []byte, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, binary, args...)
	command.Dir = root
	command.Env = append(os.Environ(), exampledb.OutputDirectoryVariable+"="+outputDirectory)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	var exitError *exec.ExitError
	switch {
	case err == nil:
		return stdout.Bytes(), stderr.Bytes(), 0
	case errors.As(err, &exitError):
		return stdout.Bytes(), stderr.Bytes(), exitError.ExitCode()
	default:
		t.Fatalf("run %s: %v", filepath.Base(binary), err)
		return nil, nil, 0
	}
}

func compare(t *testing.T, slug, directory, name string, got []byte) {
	t.Helper()
	path := filepath.Join(directory, name)
	if *update {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("example %s: expected file %s is missing: %v (run with -update to create it)", slug, name, err)
		return
	}
	if difference := firstDifference(want, got); difference != "" {
		t.Errorf("example %s: file %s: %s", slug, name, difference)
	}
}

func firstDifference(want, got []byte) string {
	if bytes.Equal(want, got) {
		return ""
	}
	wantLines := strings.SplitAfter(string(want), "\n")
	gotLines := strings.SplitAfter(string(got), "\n")
	for index := 0; index < max(len(wantLines), len(gotLines)); index++ {
		var wantLine, gotLine string
		if index < len(wantLines) {
			wantLine = wantLines[index]
		}
		if index < len(gotLines) {
			gotLine = gotLines[index]
		}
		if wantLine != gotLine {
			return fmt.Sprintf("first difference at line %d\n  want: %q\n  got:  %q", index+1, wantLine, gotLine)
		}
	}
	return "files differ"
}

func dumpWorkbook(path string, content []byte) ([]byte, error) {
	workbook, err := xlsx.OpenWorkbook(path)
	if err != nil {
		return nil, err
	}
	defer workbook.Close()

	var out strings.Builder
	out.WriteString("{\n  \"sheets\": [\n")
	sheets := workbook.Sheets()
	for index, sheet := range sheets {
		fmt.Fprintf(&out, "    {\"name\": %s, \"state\": %s, \"rows\": [\n", quote(sheet.Name), quote(fmt.Sprint(sheet.State)))
		options := xlsx.ReadOptions{Sheet: xlsx.SheetByIndex(sheet.Index), Formulas: true, Location: time.UTC}
		first := true
		for row, err := range workbook.Rows(options) {
			if err != nil {
				return nil, err
			}
			if !first {
				out.WriteString(",\n")
			}
			first = false
			values := make([]any, 0, len(row.Values))
			for _, value := range row.Values {
				values = append(values, jsonValue(value))
			}
			encoded, err := marshal(values)
			if err != nil {
				return nil, err
			}
			fmt.Fprintf(&out, "      [%d, %s]", row.Number, encoded)
		}
		out.WriteString("\n    ]}")
		if index < len(sheets)-1 {
			out.WriteString(",")
		}
		out.WriteString("\n")
	}
	out.WriteString("  ]")
	details, err := packageDetails(content)
	if err != nil {
		return nil, err
	}
	for _, detail := range details {
		fmt.Fprintf(&out, ",\n  %s: %s", quote(detail.name), detail.value)
	}
	out.WriteString("\n}\n")
	return []byte(out.String()), nil
}

func marshal(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}

func quote(text string) string {
	encoded, _ := marshal(text)
	return string(encoded)
}

func jsonValue(value xlsx.Value) any {
	switch value.Kind() {
	case xlsx.ValueEmpty:
		return nil
	case xlsx.ValueText:
		text, _ := value.AsText()
		return text
	case xlsx.ValueNumber:
		number, _ := value.AsNumber()
		return number
	case xlsx.ValueBoolean:
		flag, _ := value.AsBool()
		return flag
	case xlsx.ValueDate:
		moment, _ := value.AsTime()
		return moment.UTC().Format("2006-01-02T15:04:05Z")
	case xlsx.ValueFormula:
		formula, _ := value.AsFormula()
		fields := map[string]any{"formula": formula.Formula, "result": jsonValue(formula.Result)}
		if formula.Array != "" {
			fields["array"] = formula.Array
		}
		return fields
	}
	return nil
}

type detail struct {
	name  string
	value string
}

var (
	mergePattern      = regexp.MustCompile(`<mergeCell ref="([^"]+)"`)
	validationPattern = regexp.MustCompile(`<dataValidation [^>]*?sqref="([^"]+)"[^>]*>\s*<formula1>([^<]*)</formula1>`)
	hyperlinkPattern  = regexp.MustCompile(`<hyperlink ref="([^"]+)"`)
	filterPattern     = regexp.MustCompile(`<autoFilter ref="([^"]+)"`)
	panePattern       = regexp.MustCompile(`<pane [^>]*?ySplit="([^"]+)"`)
	namePattern       = regexp.MustCompile(`<definedName name="(_fill_[0-9]+)"[^>]*>([^<]*)</definedName>`)
	sheetPartPattern  = regexp.MustCompile(`^xl/worksheets/sheet(\d+)\.xml$`)
)

func packageDetails(content []byte) ([]detail, error) {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, err
	}
	var merges, validations, hyperlinks, filters, panes, names []string
	charts, images := 0, 0
	files := append([]*zip.File{}, archive.File...)
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	for _, file := range files {
		switch {
		case strings.HasPrefix(file.Name, "xl/charts/chart"):
			charts++
		case strings.HasPrefix(file.Name, "xl/media/"):
			images++
		}
		if file.Name == "xl/workbook.xml" {
			body, err := readPart(file)
			if err != nil {
				return nil, err
			}
			for _, found := range namePattern.FindAllStringSubmatch(body, -1) {
				names = append(names, found[1]+" "+found[2])
			}
		}
		match := sheetPartPattern.FindStringSubmatch(file.Name)
		if match == nil {
			continue
		}
		body, err := readPart(file)
		if err != nil {
			return nil, err
		}
		label := "sheet" + match[1] + " "
		for _, found := range mergePattern.FindAllStringSubmatch(body, -1) {
			merges = append(merges, label+found[1])
		}
		for _, found := range validationPattern.FindAllStringSubmatch(body, -1) {
			validations = append(validations, label+found[1]+" list "+found[2])
		}
		for _, found := range hyperlinkPattern.FindAllStringSubmatch(body, -1) {
			hyperlinks = append(hyperlinks, label+found[1])
		}
		for _, found := range filterPattern.FindAllStringSubmatch(body, -1) {
			filters = append(filters, label+found[1])
		}
		for _, found := range panePattern.FindAllStringSubmatch(body, -1) {
			panes = append(panes, label+"frozen rows "+found[1])
		}
	}
	var details []detail
	add := func(name string, list []string) {
		if len(list) == 0 {
			return
		}
		sort.Strings(list)
		encoded, _ := marshal(list)
		details = append(details, detail{name, string(encoded)})
	}
	add("definedNames", names)
	add("mergedCells", merges)
	add("listValidations", validations)
	add("hyperlinks", hyperlinks)
	add("autoFilters", filters)
	add("frozenPanes", panes)
	if charts > 0 {
		details = append(details, detail{"charts", strconv.Itoa(charts)})
	}
	if images > 0 {
		details = append(details, detail{"images", strconv.Itoa(images)})
	}
	return details, nil
}

func readPart(file *zip.File) (string, error) {
	reader, err := file.Open()
	if err != nil {
		return "", err
	}
	defer reader.Close()
	body, err := io.ReadAll(reader)
	return string(body), err
}
