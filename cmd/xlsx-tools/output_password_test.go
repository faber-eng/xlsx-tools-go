package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	xlsx "github.com/faber-eng/xlsx-tools-go"
)

const commandPassword = "Zq9 pass"

func withoutOutputPasswordVariable(t *testing.T) {
	t.Helper()
	t.Setenv(outputPasswordVariable, "")
	if err := os.Unsetenv(outputPasswordVariable); err != nil {
		t.Fatal(err)
	}
}

func firstValue(t *testing.T, path, password string) string {
	t.Helper()
	var options []xlsx.OpenOption
	if password != "" {
		options = append(options, xlsx.WithPassword(password))
	}
	for row, err := range xlsx.ReadRows(path, xlsx.ReadOptions{}, options...) {
		if err != nil {
			t.Fatal(err)
		}
		text, _ := row.Values[0].AsText()
		return text
	}
	return ""
}

func expectNoPassword(t *testing.T, result outcome) {
	t.Helper()
	if strings.Contains(result.stdout+result.stderr, "Zq9") {
		t.Fatalf("the output shows the password: %q", result.stderr)
	}
}

func TestConvertWritesAnOutputWithAPassword(t *testing.T) {
	t.Setenv(passwordVariable, "")
	withoutOutputPasswordVariable(t)
	csv := writtenFile(t, "name\nAnn\n")
	json := writtenFile(t, `[{"name":"Ann"}]`)
	source := passwordFixture("excel-password.xls")
	file := writtenFile(t, commandPassword+"\r\nnot this\r\n")
	sourceFile := writtenFile(t, "secret")
	for _, input := range [][]string{{csv, "--from", "csv"}, {json, "--from", "json"}, {source, "--from", "xls", "--password-file", sourceFile}} {
		for _, way := range []string{"file", "variable", "both"} {
			output := filepath.Join(t.TempDir(), "out.xlsx")
			arguments := append([]string{"convert", input[0], output}, input[1:]...)
			if way != "variable" {
				arguments = append(arguments, "--output-password-file", file)
			}
			switch way {
			case "variable":
				t.Setenv(outputPasswordVariable, commandPassword)
			case "both":
				t.Setenv(outputPasswordVariable, "other")
			}
			result := invoke(t, "", arguments...)
			withoutOutputPasswordVariable(t)
			expectOutcome(t, result, 0, "")
			expectNoPassword(t, result)
			if firstValue(t, output, commandPassword) == "" {
				t.Fatalf("%s %s: no value", input[0], way)
			}
			expectOutcome(t, invoke(t, "", "sheets", output), 1, "[ENCRYPTED]")
		}
	}
	plain := filepath.Join(t.TempDir(), "plain.xlsx")
	t.Setenv(passwordVariable, "secret")
	expectOutcome(t, invoke(t, "", "convert", source, plain, "--from", "xls"), 0, "")
	t.Setenv(passwordVariable, "")
	expectOutcome(t, invoke(t, "", "sheets", plain), 0, "Sheet1")
}

func TestAnOutputPasswordIsRefusedWhereNoXlsxIsWritten(t *testing.T) {
	t.Setenv(passwordVariable, "secret")
	withoutOutputPasswordVariable(t)
	source := passwordFixture("excel-password.xls")
	file := writtenFile(t, commandPassword)
	for _, to := range []string{"csv", "json", "ndjson"} {
		output := filepath.Join(t.TempDir(), "refused."+to)
		refused := invoke(t, "", "convert", source, output, "--from", "xls", "--output-password-file", file)
		expectOutcome(t, refused, 2, "--output-password-file works for an .xlsx output only")
		for _, value := range []string{commandPassword, ""} {
			t.Setenv(outputPasswordVariable, value)
			result := invoke(t, "", "convert", source, output, "--from", "xls")
			expectOutcome(t, result, 2, "XLSX_TOOLS_OUTPUT_PASSWORD is set, but a CSV or JSON output cannot have a password")
			expectNoPassword(t, result)
			withoutOutputPasswordVariable(t)
		}
		if _, err := os.Stat(output); err == nil {
			t.Fatal("a refused conversion made a file")
		}
	}
	expectOutcome(t, invoke(t, "", "sheets", source, "--output-password-file", file), 2, "writes no file")
	t.Setenv(outputPasswordVariable, commandPassword)
	expectOutcome(t, invoke(t, "", "sheets", source), 0, "Sheet1")
}

func TestABadOutputPasswordKeepsTheOldFile(t *testing.T) {
	t.Setenv(passwordVariable, "")
	csv := writtenFile(t, "name\nAnn\n")
	output := writtenFile(t, "old")
	large := writtenFile(t, strings.Repeat("x", 4097))
	for _, check := range []struct {
		arguments []string
		variable  string
		set       bool
		message   string
	}{
		{nil, "", true, "variable XLSX_TOOLS_OUTPUT_PASSWORD is not valid"},
		{nil, "VelvetSweatshop", true, "fixed password of Excel"},
		{nil, strings.Repeat("Zq9", 90), true, "variable XLSX_TOOLS_OUTPUT_PASSWORD is not valid"},
		{[]string{"--output-password-file", writtenFile(t, "VelvetSweatshop\n")}, "", false, "first line of the output password file is not valid"},
		{[]string{"--output-password-file", writtenFile(t, "\n")}, commandPassword, true, "first line of the output password file is not valid"},
		{[]string{"--output-password-file", large}, commandPassword, true, "more than 4096 bytes"},
		{[]string{"--output-password-file", filepath.Join(t.TempDir(), "Zq9 pass")}, commandPassword, true, "Cannot read the password file (ENOENT)."},
		{[]string{"--output-password", commandPassword}, "", false, "There is no --output-password option"},
		{[]string{"--output-password=" + commandPassword}, "", false, "There is no --output-password option"},
		{[]string{"--password=" + commandPassword}, "", false, "There is no --password option"},
	} {
		withoutOutputPasswordVariable(t)
		if check.set {
			t.Setenv(outputPasswordVariable, check.variable)
		}
		result := invoke(t, "", append([]string{"convert", csv, output, "--from", "csv", "--to", "xlsx"}, check.arguments...)...)
		expectOutcome(t, result, 2, check.message)
		expectNoPassword(t, result)
		content, err := os.ReadFile(output)
		if err != nil || string(content) != "old" {
			t.Fatalf("%v: the old file changed: %v", check.arguments, err)
		}
	}
	withoutOutputPasswordVariable(t)
	help := invoke(t, "", "--help")
	for _, text := range []string{"--output-password-file <file>", "XLSX_TOOLS_OUTPUT_PASSWORD"} {
		expectOutcome(t, help, 0, text)
	}
}
