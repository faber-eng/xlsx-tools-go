package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
)

type outcome struct {
	code   int
	stdout string
	stderr string
}

func invoke(t *testing.T, input string, arguments ...string) outcome {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(arguments, environment{stdin: strings.NewReader(input), stdout: &stdout, stderr: &stderr})
	return outcome{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func makeSample(t testing.TB, directory string, rows int) string {
	t.Helper()
	path := filepath.Join(directory, "sample.xlsx")
	writer, err := xlsx.CreateFile(path, xlsx.Options{SheetName: "People"})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]xlsx.Row{{Cells: []xlsx.Cell{{Value: xlsx.Text("id")}, {Value: xlsx.Text("name")}}}}); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < rows; index++ {
		row := xlsx.Row{Cells: []xlsx.Cell{{Value: xlsx.Int(int64(index))}, {Value: xlsx.Text("Customer with some more text to fill the line")}}}
		if err := writer.WriteRows([]xlsx.Row{row}); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.AddSheet("2023"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]xlsx.Row{{Cells: []xlsx.Cell{{Value: xlsx.Text("x")}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHelpAndVersion(t *testing.T) {
	help := invoke(t, "", "--help")
	if help.code != 0 || !strings.Contains(help.stdout, "xlsx-tools convert <input> <output>") {
		t.Errorf("help: %+v", help)
	}
	version := invoke(t, "", "--version")
	if version.code != 0 || strings.TrimSpace(version.stdout) != packageVersion() {
		t.Errorf("version: %+v", version)
	}
}

func TestUsageErrorsExitWithTwo(t *testing.T) {
	directory := t.TempDir()
	sample := makeSample(t, directory, 3)
	for _, arguments := range [][]string{
		{},
		{"bogus"},
		{"convert", sample, filepath.Join(directory, "o.json"), "--header-row", "0"},
		{"convert", sample, filepath.Join(directory, "o.csv"), "--max-uncompressed-bytes", "lots"},
		{"convert", sample, filepath.Join(directory, "o.csv"), "--delimiter", "ab"},
		{"convert", sample, filepath.Join(directory, "o.csv"), "--eol", "cr"},
		{"convert", sample, sample},
		{"convert", sample, filepath.Join(directory, "o.xlsx")},
		{"convert", "a.csv", "b.json"},
		{"convert", "-", "out.csv"},
		{"convert", sample, "-"},
		{"convert", sample, "out.csv", "--nope"},
		{"convert", sample, "out.csv", "--sheet"},
		{"convert", "only-one"},
		{"sheets"},
	} {
		result := invoke(t, "", arguments...)
		if result.code != 2 {
			t.Errorf("%v: exit code %d, stderr %q", arguments, result.code, result.stderr)
		}
		if result.stdout != "" {
			t.Errorf("%v: wrote to stdout", arguments)
		}
	}
	unknown := invoke(t, "", "bogus")
	if !strings.Contains(unknown.stderr, `Unknown command "bogus"`) {
		t.Errorf("stderr: %q", unknown.stderr)
	}
}

func TestSheetsListsIndexNameAndState(t *testing.T) {
	sample := makeSample(t, t.TempDir(), 1)
	result := invoke(t, "", "sheets", sample)
	if result.code != 0 || result.stdout != "0\tPeople\tvisible\n1\t2023\tvisible\n" {
		t.Errorf("%+v", result)
	}
}

func TestConvertXlsxToTextByExtension(t *testing.T) {
	directory := t.TempDir()
	sample := makeSample(t, directory, 2)
	cases := map[string]string{
		"o.csv":    "id,name\r\n0,Customer with some more text to fill the line\r\n1,Customer with some more text to fill the line\r\n",
		"o.tsv":    "id\tname\r\n0\tCustomer with some more text to fill the line\r\n1\tCustomer with some more text to fill the line\r\n",
		"o.ndjson": "{\"id\":0,\"name\":\"Customer with some more text to fill the line\"}\n{\"id\":1,\"name\":\"Customer with some more text to fill the line\"}\n",
	}
	for name, want := range cases {
		output := filepath.Join(directory, name)
		if result := invoke(t, "", "convert", sample, output); result.code != 0 {
			t.Fatalf("%s: %+v", name, result)
		}
		got, err := os.ReadFile(output)
		if err != nil || string(got) != want {
			t.Errorf("%s: got %q, error %v", name, got, err)
		}
	}
	json := invoke(t, "", "convert", sample, "-", "--to", "json", "--arrays")
	if json.code != 0 || json.stdout != "[\n[\"id\",\"name\"],\n[0,\"Customer with some more text to fill the line\"],\n[1,\"Customer with some more text to fill the line\"]\n]\n" {
		t.Errorf("%+v", json)
	}
}

func TestSheetOptionTakesANameAnIndexOrADigitName(t *testing.T) {
	sample := makeSample(t, t.TempDir(), 1)
	byName := invoke(t, "", "convert", sample, "-", "--to", "csv", "--sheet", "2023")
	if byName.stdout != "x\r\n" {
		t.Errorf("a digit name that exists must select by name: %+v", byName)
	}
	byIndex := invoke(t, "", "convert", sample, "-", "--to", "csv", "--sheet", "0")
	if !strings.HasPrefix(byIndex.stdout, "id,name") {
		t.Errorf("an index: %+v", byIndex)
	}
	missing := invoke(t, "", "convert", sample, "-", "--to", "csv", "--sheet", "Nope")
	if missing.code != 1 || !strings.Contains(missing.stderr, "[UNKNOWN_SHEET]") {
		t.Errorf("%+v", missing)
	}
}

func TestConvertTextToXlsxAndBack(t *testing.T) {
	directory := t.TempDir()
	csv := filepath.Join(directory, "in.csv")
	if err := os.WriteFile(csv, []byte("name;qty\nx;1\ny;2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	workbook := filepath.Join(directory, "out.xlsx")
	if result := invoke(t, "", "convert", csv, workbook, "--sheet", "Data"); result.code != 0 {
		t.Fatalf("%+v", result)
	}
	back := invoke(t, "", "convert", workbook, "-", "--to", "csv")
	if back.stdout != "name,qty\r\nx,1\r\ny,2\r\n" {
		t.Errorf("%q", back.stdout)
	}
	sheets := invoke(t, "", "sheets", workbook)
	if sheets.stdout != "0\tData\tvisible\n" {
		t.Errorf("%q", sheets.stdout)
	}
	json := filepath.Join(directory, "in.ndjson")
	if err := os.WriteFile(json, []byte("{\"a\":1}\n{\"a\":2}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result := invoke(t, "", "convert", json, filepath.Join(directory, "j.xlsx")); result.code != 0 {
		t.Fatalf("%+v", result)
	}
}

func TestStandardInputAndOutput(t *testing.T) {
	directory := t.TempDir()
	workbook := filepath.Join(directory, "out.xlsx")
	if result := invoke(t, "a,b\n1,2\n", "convert", "-", workbook, "--from", "csv"); result.code != 0 {
		t.Fatalf("%+v", result)
	}
	content, err := os.ReadFile(workbook)
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"convert", "-", "-", "--from", "xlsx", "--to", "ndjson"}, environment{stdin: bytes.NewReader(content), stdout: &stdout, stderr: &stderr})
	if code != 0 || stdout.String() != "{\"a\":1,\"b\":2}\n" {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	var xlsxOut bytes.Buffer
	code = run([]string{"convert", "-", "-", "--from", "ndjson", "--to", "xlsx"}, environment{stdin: strings.NewReader("{\"k\":\"v\"}\n"), stdout: &xlsxOut, stderr: &stderr})
	if code != 0 || xlsxOut.Len() < 100 || string(xlsxOut.Bytes()[:2]) != "PK" {
		t.Errorf("code %d, %d bytes, stderr %q", code, xlsxOut.Len(), stderr.String())
	}
}

func TestAConversionErrorExitsWithOneAndPrintsTheCode(t *testing.T) {
	directory := t.TempDir()
	csv := filepath.Join(directory, "bad.csv")
	if err := os.WriteFile(csv, []byte("a,b\n1,\"never closed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(directory, "bad.xlsx")
	result := invoke(t, "", "convert", csv, output)
	if result.code != 1 || !strings.Contains(result.stderr, "xlsx-tools: error: Record 2 has a quote that does not close") || !strings.Contains(result.stderr, "[BAD_CSV]") {
		t.Errorf("%+v", result)
	}
	if strings.Contains(result.stderr, "goroutine") || strings.Contains(result.stderr, "\n\t") {
		t.Errorf("a stack trace in stderr: %q", result.stderr)
	}
	if _, err := os.Stat(output); err == nil {
		t.Error("the output file must not exist")
	}
	notZip := filepath.Join(directory, "plain.xlsx")
	if err := os.WriteFile(notZip, []byte("this is text, not a zip file at all"), 0o600); err != nil {
		t.Fatal(err)
	}
	readError := invoke(t, "", "convert", notZip, filepath.Join(directory, "x.csv"))
	if readError.code != 1 || !strings.Contains(readError.stderr, "[NOT_ZIP]") {
		t.Errorf("%+v", readError)
	}
}

func TestMaxUncompressedBytesStopsALargeSheet(t *testing.T) {
	directory := t.TempDir()
	sample := makeSample(t, directory, 20000)
	limited := invoke(t, "", "convert", sample, filepath.Join(directory, "limit.csv"), "--max-uncompressed-bytes", "100000")
	if limited.code != 1 || !strings.Contains(limited.stderr, "[LIMIT]") {
		t.Errorf("%+v", limited)
	}
	if _, err := os.Stat(filepath.Join(directory, "limit.csv")); err == nil {
		t.Error("the output file must not exist")
	}
	if allowed := invoke(t, "", "convert", sample, filepath.Join(directory, "ok.csv"), "--max-uncompressed-bytes", "100000000"); allowed.code != 0 {
		t.Errorf("%+v", allowed)
	}
}

func TestSheetOverflowNewSheetIsAccepted(t *testing.T) {
	directory := t.TempDir()
	csv := filepath.Join(directory, "rows.csv")
	if err := os.WriteFile(csv, []byte("a\n1\n2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result := invoke(t, "", "convert", csv, filepath.Join(directory, "o.xlsx"), "--sheet-overflow", "new-sheet"); result.code != 0 {
		t.Errorf("%+v", result)
	}
}

func TestAClosedReaderEndsTheCommandCleanly(t *testing.T) {
	directory := t.TempDir()
	sample := makeSample(t, directory, 150000)
	binary := filepath.Join(directory, "xlsx-tools-test.exe")
	build := exec.Command("go", "build", "-o", binary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	for _, format := range []string{"csv", "ndjson"} {
		command := exec.Command(binary, "convert", sample, "-", "--to", format)
		stdout, err := command.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		var stderr bytes.Buffer
		command.Stderr = &stderr
		if err := command.Start(); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(stdout, make([]byte, 100)); err != nil {
			t.Fatal(err)
		}
		stdout.Close()
		finished := make(chan error, 1)
		go func() { finished <- command.Wait() }()
		select {
		case err := <-finished:
			if err != nil {
				t.Errorf("%s: %v, stderr %q", format, err, stderr.String())
			}
			if stderr.Len() != 0 {
				t.Errorf("%s: stderr %q", format, stderr.String())
			}
		case <-time.After(60 * time.Second):
			command.Process.Kill()
			t.Fatalf("%s: the command did not stop after the reader closed", format)
		}
	}
}
