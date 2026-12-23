package main

import (
	"archive/zip"
	"bytes"
	"errors"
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
	if result.code != 0 || result.stdout != "0\tPeople\tvisible\tworksheet\n1\t2023\tvisible\tworksheet\n" {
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
	if sheets.stdout != "0\tData\tvisible\tworksheet\n" {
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
	if err := os.WriteFile(notZip, []byte("this is text with no separator at all"), 0o600); err != nil {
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

const xlsFixtures = "../../testdata/read/xls/files/"

func TestConvertXlsToCSVAndFromStandardInput(t *testing.T) {
	directory := t.TempDir()
	output := filepath.Join(directory, "from-xls.csv")
	if result := invoke(t, "", "convert", xlsFixtures+"sheetjs.xls", output, "--utc"); result.code != 0 {
		t.Fatalf("%+v", result)
	}
	content, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(content), "\r\n")
	if lines[0] != "ID,Name,Amount,Paid,Date" || lines[1] != "1,Customer 1,13.37,FALSE,2021-01-01" || len(lines) != 43 {
		t.Errorf("%q %d", lines[:2], len(lines))
	}
	renamed := filepath.Join(directory, "legacy.xlsx")
	raw, err := os.ReadFile(xlsFixtures + "sheetjs.xls")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(renamed, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if result := invoke(t, "", "convert", renamed, "-", "--to", "csv"); result.code != 0 || !strings.HasPrefix(result.stdout, "ID,Name,Amount,Paid,Date\r\n") {
		t.Errorf("%+v", result)
	}
	piped := invoke(t, string(raw), "convert", "-", "-", "--from", "xls", "--to", "ndjson", "--utc")
	first, _, _ := strings.Cut(piped.stdout, "\n")
	if piped.code != 0 || first != `{"ID":1,"Name":"Customer 1","Amount":13.37,"Paid":false,"Date":"2021-01-01"}` {
		t.Errorf("%+v", piped)
	}
}

func TestConvertRefusesXlsOutputAndXlsxToXlsx(t *testing.T) {
	directory := t.TempDir()
	sample := makeSample(t, directory, 1)
	refused := invoke(t, "", "convert", sample, filepath.Join(directory, "out.xls"))
	if refused.code != 2 || !strings.Contains(refused.stderr, "The tool does not write .xls files. Use .xlsx for the output.") {
		t.Errorf("%+v", refused)
	}
	if result := invoke(t, "", "convert", "in.csv", "-", "--to", "xls"); result.code != 2 {
		t.Errorf("%+v", result)
	}
	if result := invoke(t, "", "convert", sample, filepath.Join(directory, "again.xlsx")); result.code != 2 {
		t.Errorf("%+v", result)
	}
}

func TestConvertXlsToXlsxCopiesTheValuesOfOneSheet(t *testing.T) {
	directory := t.TempDir()
	output := filepath.Join(directory, "from-xls.xlsx")
	if result := invoke(t, "", "convert", xlsFixtures+"sheetjs.xls", output, "--utc"); result.code != 0 {
		t.Fatalf("%+v", result)
	}
	count := 0
	for row, err := range xlsx.ReadRows(output, xlsx.ReadOptions{Location: time.UTC}) {
		if err != nil {
			t.Fatal(err)
		}
		count++
		if count == 2 {
			moment, _ := row.Values[4].AsTime()
			text, _ := row.Values[1].AsText()
			if text != "Customer 1" || !moment.Equal(time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)) {
				t.Errorf("%v", textsOfValues(row.Values))
			}
		}
	}
	if count != 42 {
		t.Errorf("%d rows", count)
	}
	pipedOutput := invoke(t, "", "convert", xlsFixtures+"sheetjs.xls", "-", "--to", "xlsx")
	if pipedOutput.code != 0 || !strings.HasPrefix(pipedOutput.stdout, "PK") {
		t.Errorf("code %d", pipedOutput.code)
	}
}

func textsOfValues(values []xlsx.Value) []string {
	var texts []string
	for _, value := range values {
		text, _ := value.AsText()
		texts = append(texts, text)
	}
	return texts
}

func TestSheetsListsTheSheetsOfAnXlsFile(t *testing.T) {
	result := invoke(t, "", "sheets", xlsFixtures+"excel.xls")
	if result.code != 0 || result.stdout != "0\tData\tvisible\tworksheet\n1\tMany\tvisible\tworksheet\n2\tHidden\thidden\tworksheet\n3\tChartSheet\tvisible\tchartsheet\n4\tVeryHidden\tveryHidden\tworksheet\n" {
		t.Errorf("%+v", result)
	}
}

func TestMaxSourceBytesOption(t *testing.T) {
	directory := t.TempDir()
	limited := invoke(t, "", "convert", xlsFixtures+"sheetjs.xls", filepath.Join(directory, "o.csv"), "--max-source-bytes", "1000")
	if limited.code != 1 || !strings.Contains(limited.stderr, "[LIMIT]") {
		t.Errorf("%+v", limited)
	}
	if bad := invoke(t, "", "convert", xlsFixtures+"sheetjs.xls", filepath.Join(directory, "o.csv"), "--max-source-bytes", "lots"); bad.code != 2 {
		t.Errorf("%+v", bad)
	}
	raw, err := os.ReadFile(xlsFixtures + "sheetjs.xls")
	if err != nil {
		t.Fatal(err)
	}
	if piped := invoke(t, string(raw), "convert", "-", "-", "--from", "xls", "--to", "csv", "--max-source-bytes", "1000"); piped.code != 1 || !strings.Contains(piped.stderr, "[LIMIT]") {
		t.Errorf("%+v", piped)
	}
}

func TestMaxTextCharsOption(t *testing.T) {
	directory := t.TempDir()
	limited := invoke(t, "", "convert", xlsFixtures+"sheetjs.xls", filepath.Join(directory, "o.csv"), "--max-text-chars", "5")
	if limited.code != 1 || !strings.Contains(limited.stderr, "[LIMIT]") || !strings.Contains(limited.stderr, "MaxTextChars") {
		t.Errorf("%+v", limited)
	}
	if allowed := invoke(t, "", "convert", xlsFixtures+"sheetjs.xls", filepath.Join(directory, "ok.csv"), "--max-text-chars", "100000000"); allowed.code != 0 {
		t.Errorf("%+v", allowed)
	}
	if bad := invoke(t, "", "convert", xlsFixtures+"sheetjs.xls", filepath.Join(directory, "o.csv"), "--max-text-chars", "lots"); bad.code != 2 || !strings.Contains(bad.stderr, "number of characters") {
		t.Errorf("%+v", bad)
	}
}

func TestMaxOutputBytesOption(t *testing.T) {
	directory := t.TempDir()
	output := filepath.Join(directory, "o.csv")
	limited := invoke(t, "", "convert", xlsFixtures+"sheetjs.xls", output, "--max-output-bytes", "5")
	if limited.code != 1 || !strings.Contains(limited.stderr, "[LIMIT]") || !strings.Contains(limited.stderr, "MaxOutputBytes") {
		t.Errorf("%+v", limited)
	}
	if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the output file is still there: %v", err)
	}
	for _, value := range []string{"100000000", "none"} {
		if allowed := invoke(t, "", "convert", xlsFixtures+"sheetjs.xls", output, "--max-output-bytes", value); allowed.code != 0 {
			t.Errorf("%s: %+v", value, allowed)
		}
	}
	for _, value := range []string{"0", "lots", "-1"} {
		if bad := invoke(t, "", "convert", xlsFixtures+"sheetjs.xls", output, "--max-output-bytes="+value); bad.code != 2 {
			t.Errorf("%s: %+v", value, bad)
		}
	}
}

func TestEveryLimitOptionTakesNone(t *testing.T) {
	output := filepath.Join(t.TempDir(), "o.csv")
	allowed := invoke(t, "", "convert", xlsFixtures+"sheetjs.xls", output,
		"--max-uncompressed-bytes", "none", "--max-source-bytes", "none", "--max-text-chars", "none", "--max-cells", "none", "--max-output-bytes", "none")
	if allowed.code != 0 {
		t.Errorf("%+v", allowed)
	}
}

func TestMaxCellsOptionForCSVAndJSONInput(t *testing.T) {
	output := filepath.Join(t.TempDir(), "o.xlsx")
	for format, input := range map[string]string{"csv": "a,b,c\nx\n", "json": `[{"a":1,"b":2,"c":3},{}]`} {
		limited := invoke(t, input, "convert", "-", output, "--from", format, "--max-cells", "5")
		if limited.code != 1 || !strings.Contains(limited.stderr, "[LIMIT]") || !strings.Contains(limited.stderr, "MaxCells") {
			t.Errorf("%s: %+v", format, limited)
		}
		for _, value := range []string{"9", "none"} {
			if allowed := invoke(t, input, "convert", "-", output, "--from", format, "--max-cells", value); allowed.code != 0 {
				t.Errorf("%s %s: %+v", format, value, allowed)
			}
		}
		if bad := invoke(t, input, "convert", "-", output, "--from", format, "--max-cells", "0"); bad.code != 2 {
			t.Errorf("%s: %+v", format, bad)
		}
	}
}

func TestTextWorkbookFormatsConvertAndList(t *testing.T) {
	directory := t.TempDir()
	html := filepath.Join(directory, "bank.xls")
	if err := os.WriteFile(html, []byte("<table><tr><td>name</td><td>amount</td></tr><tr><td>a</td><td>12</td></tr></table><table><tr><td>b</td></tr></table>"), 0o600); err != nil {
		t.Fatal(err)
	}
	sheets := invoke(t, "", "sheets", html)
	if sheets.code != 0 || sheets.stdout != "0\tTable1\tvisible\tworksheet\n1\tTable2\tvisible\tworksheet\n" {
		t.Errorf("sheets: %+v", sheets)
	}
	csv := invoke(t, "", "convert", html, "-", "--to", "csv", "--eol", "lf")
	if csv.code != 0 || csv.stdout != "name,amount\na,12\n" {
		t.Errorf("csv: %+v", csv)
	}
	second := invoke(t, "", "convert", html, "-", "--to", "csv", "--eol", "lf", "--sheet", "Table2")
	if second.code != 0 || second.stdout != "b\n" {
		t.Errorf("second sheet: %+v", second)
	}
	text := invoke(t, "", "convert", html, "-", "--to", "json", "--no-types")
	if text.code != 0 || !strings.Contains(text.stdout, `"amount":"12"`) && !strings.Contains(text.stdout, `"amount": "12"`) {
		t.Errorf("no types: %+v", text)
	}
	typed := invoke(t, "", "convert", html, "-", "--to", "json")
	if typed.code != 0 || !strings.Contains(typed.stdout, `12`) || strings.Contains(typed.stdout, `"12"`) {
		t.Errorf("types: %+v", typed)
	}
	xml := filepath.Join(directory, "book.xml")
	if err := os.WriteFile(xml, []byte(`<Workbook xmlns="urn:schemas-microsoft-com:office:spreadsheet" xmlns:ss="urn:schemas-microsoft-com:office:spreadsheet"><Worksheet ss:Name="S"><Table><Row><Cell><Data ss:Type="String">x</Data></Cell></Row></Table></Worksheet></Workbook>`), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(directory, "out.xlsx")
	converted := invoke(t, "", "convert", xml, output)
	if converted.code != 0 {
		t.Errorf("xml to xlsx: %+v", converted)
	}
	if info, err := os.Stat(output); err != nil || info.Size() == 0 {
		t.Errorf("output: %v", err)
	}
	asHTML := invoke(t, "", "convert", xml, filepath.Join(directory, "out.html"))
	if asHTML.code != 2 || !strings.Contains(asHTML.stderr, "does not write HTML or XML files") {
		t.Errorf("to html: %+v", asHTML)
	}
	asXLS := invoke(t, "", "convert", xml, filepath.Join(directory, "out.xls"))
	if asXLS.code != 2 || !strings.Contains(asXLS.stderr, "does not write .xls files") {
		t.Errorf("to xls: %+v", asXLS)
	}
	viaFlag := invoke(t, "<table><tr><td>1</td></tr></table>", "convert", "-", "-", "--from", "html", "--to", "csv")
	if viaFlag.code != 0 || strings.TrimSpace(viaFlag.stdout) != "1" {
		t.Errorf("--from html: %+v", viaFlag)
	}
}

func TestMaxCellsOption(t *testing.T) {
	directory := t.TempDir()
	html := filepath.Join(directory, "wide.xls")
	if err := os.WriteFile(html, []byte("<table><tr><td>a<td>b<td>c<tr><td>d</table>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result := invoke(t, "", "convert", html, "-", "--to", "csv", "--max-cells", "4"); result.code != 0 {
		t.Errorf("limit 4: %+v", result)
	}
	failed := invoke(t, "", "convert", html, "-", "--to", "csv", "--max-cells", "3")
	if failed.code != 1 || !strings.Contains(failed.stderr, "[LIMIT]") || !strings.Contains(failed.stderr, "MaxCells") {
		t.Errorf("limit 3: %+v", failed)
	}
	bad := invoke(t, "", "convert", html, "-", "--to", "csv", "--max-cells", "-1")
	if bad.code != 2 {
		t.Errorf("bad value: %+v", bad)
	}
	xlsxOutput := filepath.Join(directory, "o.xlsx")
	if failed := invoke(t, "", "convert", html, xlsxOutput, "--max-cells", "3"); failed.code != 1 {
		t.Errorf("to xlsx: %+v", failed)
	}
}

func sheetXMLOf(t *testing.T, path string) string {
	t.Helper()
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	for _, file := range archive.File {
		if file.Name != "xl/worksheets/sheet1.xml" {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		content, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
	t.Fatal("no sheet1.xml")
	return ""
}

func TestWidthOptionsOfTheCommand(t *testing.T) {
	directory := t.TempDir()
	csv := filepath.Join(directory, "wide.csv")
	if err := os.WriteFile(csv, []byte("name,note\n"+strings.Repeat("a", 60)+",b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		arguments []string
		want      string
		absent    string
	}{
		{nil, `<col min="1" max="1" width="50.83203125"`, ""},
		{[]string{"--max-column-width", "20"}, `<col min="1" max="1" width="20.83203125"`, ""},
		{[]string{"--max-column-width", "12.5"}, `<col min="1" max="1" width="13.33203125"`, ""},
		{[]string{"--no-auto-width"}, `<sheetData>`, "<cols>"},
		{[]string{"--no-auto-width", "--max-column-width", "20"}, `<sheetData>`, "<cols>"},
	}
	for _, test := range cases {
		output := filepath.Join(directory, "out.xlsx")
		arguments := append([]string{"convert", csv, output}, test.arguments...)
		if result := invoke(t, "", arguments...); result.code != 0 {
			t.Fatalf("%v: %+v", test.arguments, result)
		}
		content := sheetXMLOf(t, output)
		if !strings.Contains(content, test.want) {
			t.Errorf("%v: want %s in %s", test.arguments, test.want, content)
		}
		if test.absent != "" && strings.Contains(content, test.absent) {
			t.Errorf("%v: found %s", test.arguments, test.absent)
		}
	}
	for _, value := range []string{"0", "0.5", "256", "abc", "1e2", ".5", "5."} {
		result := invoke(t, "", "convert", csv, filepath.Join(directory, "bad.xlsx"), "--max-column-width", value)
		if result.code != 2 || !strings.Contains(result.stderr, "--max-column-width must be a number from 1 to 255") {
			t.Errorf("%q: %+v", value, result)
		}
	}
}

func TestWidthOptionsApplyToWorkbookInput(t *testing.T) {
	directory := t.TempDir()
	plain := filepath.Join(directory, "plain.xlsx")
	limited := filepath.Join(directory, "limited.xlsx")
	if result := invoke(t, "", "convert", xlsFixtures+"sheetjs.xls", plain, "--utc"); result.code != 0 {
		t.Fatalf("%+v", result)
	}
	if result := invoke(t, "", "convert", xlsFixtures+"sheetjs.xls", limited, "--utc", "--no-auto-width"); result.code != 0 {
		t.Fatalf("%+v", result)
	}
	if !strings.Contains(sheetXMLOf(t, plain), "<cols>") || strings.Contains(sheetXMLOf(t, limited), "<cols>") {
		t.Error("--no-auto-width has no effect on a workbook input")
	}
}

func TestEncodingOptionOfTheCommand(t *testing.T) {
	directory := t.TempDir()
	shiftJISHTML := filepath.Join(directory, "japan.xls")
	if err := os.WriteFile(shiftJISHTML, []byte("<table><tr><td>\x93\xfa\x96\x7b</td></tr></table>"), 0o600); err != nil {
		t.Fatal(err)
	}
	converted := invoke(t, "", "convert", shiftJISHTML, "-", "--to", "csv", "--eol", "lf", "--encoding", "SJIS")
	if converted.code != 0 || converted.stdout != "日本\n" {
		t.Errorf("html: %+v", converted)
	}
	toXlsx := invoke(t, "", "convert", shiftJISHTML, filepath.Join(directory, "japan.xlsx"), "--encoding", "shift_jis")
	if toXlsx.code != 0 {
		t.Errorf("html to xlsx: %+v", toXlsx)
	}
	csv := invoke(t, "\xc7\xd1\xb1\xdb,1\n", "convert", "-", "-", "--from", "csv", "--to", "xlsx", "--encoding", "euc-kr")
	if csv.code != 0 || !strings.HasPrefix(csv.stdout, "PK") {
		t.Errorf("csv: code %d", csv.code)
	}
	for _, arguments := range [][]string{
		{"convert", shiftJISHTML, "-", "--to", "csv", "--encoding", "iso-2022-jp"},
		{"convert", shiftJISHTML, "-", "--to", "json", "--encoding", "nope"},
		{"convert", "-", "-", "--from", "csv", "--to", "xlsx", "--encoding", "utf-32"},
	} {
		result := invoke(t, "a\n", arguments...)
		if result.code != 2 || !strings.Contains(result.stderr, "--encoding must be one of: utf-8, utf-16le, utf-16be, windows-1252") {
			t.Errorf("%v: %+v", arguments, result)
		}
	}
}
