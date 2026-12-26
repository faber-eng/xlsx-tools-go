package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func passwordFixture(name string) string {
	return filepath.Join("..", "..", "testdata", "read", "xls", "files", name)
}

func writtenFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "content")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func expectOutcome(t *testing.T, result outcome, code int, text string) {
	t.Helper()
	if result.code != code || !strings.Contains(result.stdout+result.stderr, text) {
		t.Fatalf("got %d, %q, %q; want %d with %q", result.code, result.stdout, result.stderr, code, text)
	}
}

func TestPasswordFileAndVariable(t *testing.T) {
	t.Setenv(passwordVariable, "")
	for _, name := range []string{"excel-password.xls", "excel-password.xlsx"} {
		input := passwordFixture(name)
		for _, content := range []string{"secret", "secret\n", "secret\r\nother\r\n", "\ufeffsecret\r\n"} {
			file := writtenFile(t, content)
			expectOutcome(t, invoke(t, "", "convert", input, "-", "--to", "csv", "--password-file", file), 0, "secret")
			expectOutcome(t, invoke(t, "", "sheets", input, "--password-file", file), 0, "Sheet1")
		}
		expectOutcome(t, invoke(t, "", "sheets", input), 1, "[ENCRYPTED] Use --password-file <file> or the variable XLSX_TOOLS_PASSWORD.")
		expectOutcome(t, invoke(t, "", "sheets", input, "--password-file", writtenFile(t, "Secret")), 1, "The password is wrong. [WRONG_PASSWORD]")
	}
	t.Setenv(passwordVariable, "secret")
	input := passwordFixture("excel-password.xls")
	expectOutcome(t, invoke(t, "", "convert", input, "-", "--to", "ndjson", "--arrays", "--sheet", "Sheet1"), 0, "secret")
	output := filepath.Join(t.TempDir(), "out.xlsx")
	expectOutcome(t, invoke(t, "", "convert", input, output, "--from", "xls"), 0, "")
	t.Setenv(passwordVariable, "")
	expectOutcome(t, invoke(t, "", "sheets", output), 0, "Sheet1")
	t.Setenv(passwordVariable, "wrong")
	expectOutcome(t, invoke(t, "", "sheets", input, "--password-file", writtenFile(t, "secret")), 0, "Sheet1")
}

func TestThePasswordOptionIsRefused(t *testing.T) {
	input := passwordFixture("excel-password.xls")
	for _, option := range [][]string{{"--password", "Zq9hidden"}, {"--password=Zq9hidden"}, {"--password"}, {"-password=Zq9hidden"}} {
		for _, command := range [][]string{{"sheets", input}, {"convert", input, "-", "--to", "csv"}} {
			result := invoke(t, "", append(append([]string{}, command...), option...)...)
			expectOutcome(t, result, 2, "other users of the computer")
			expectOutcome(t, result, 2, "--password-file <file> or the variable XLSX_TOOLS_PASSWORD")
			if strings.Contains(result.stdout+result.stderr, "Zq9") {
				t.Fatalf("the output shows the value: %q", result.stderr)
			}
		}
	}
}

func TestBadPasswordFiles(t *testing.T) {
	t.Setenv(passwordVariable, "Zq9hidden")
	input := passwordFixture("excel-password.xls")
	for _, check := range []struct{ path, message string }{
		{filepath.Join(t.TempDir(), "Zq9hidden"), "Cannot read the password file (ENOENT)."},
		{t.TempDir(), "Cannot read the password file"},
		{writtenFile(t, "Zq9hidden\n"+strings.Repeat("x", 4096)), "more than 4096 bytes"},
		{writtenFile(t, ""), "first line of the password file is not valid"},
		{writtenFile(t, "\nZq9hidden\n"), "first line of the password file is not valid"},
		{writtenFile(t, strings.Repeat("Zq9hidden", 29)), "first line of the password file is not valid"},
		{writtenFile(t, "Zq9hidden\xe4"), "not UTF-8"},
	} {
		result := invoke(t, "", "sheets", input, "--password-file", check.path)
		expectOutcome(t, result, 2, check.message)
		if strings.Contains(result.stdout+result.stderr, "Zq9hidden") {
			t.Fatalf("the output shows the password or the path: %q", result.stderr)
		}
	}
	full := writtenFile(t, "secret\n"+strings.Repeat("x", 4096-7))
	expectOutcome(t, invoke(t, "", "sheets", input, "--password-file", full), 0, "Sheet1")
	t.Setenv(passwordVariable, strings.Repeat("Zq9", 90))
	expectOutcome(t, invoke(t, "", "sheets", input), 2, "variable XLSX_TOOLS_PASSWORD is not valid")
}

func TestPasswordsAndOtherInputs(t *testing.T) {
	t.Setenv(passwordVariable, "")
	csv := writtenFile(t, "a,b\n")
	output := filepath.Join(t.TempDir(), "out.xlsx")
	refused := invoke(t, "", "convert", csv, output, "--from", "csv", "--password-file", writtenFile(t, "secret"))
	expectOutcome(t, refused, 2, "use --output-password-file")
	if _, err := os.Stat(output); err == nil {
		t.Error("the refused conversion made a file")
	}
	t.Setenv(passwordVariable, "secret")
	expectOutcome(t, invoke(t, "", "convert", csv, output, "--from", "csv"), 0, "")
	help := invoke(t, "", "--help")
	for _, text := range []string{"--password-file <file>", "XLSX_TOOLS_PASSWORD", "There is no --password option, because"} {
		expectOutcome(t, help, 0, text)
	}
}

func TestNoErrorOfTheCommandShowsThePassword(t *testing.T) {
	t.Setenv(passwordVariable, "")
	data, err := os.ReadFile(passwordFixture("excel-password.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	damaged := writtenFile(t, string(data[:len(data)/2]))
	password := writtenFile(t, "Zq9hidden\n")
	for _, input := range []string{passwordFixture("excel-password.xlsx"), passwordFixture("excel-password.xls"), damaged} {
		result := invoke(t, "", "sheets", input, "--password-file", password)
		if result.code != 1 || strings.Contains(result.stdout+result.stderr, "Zq9") {
			t.Fatalf("exit %d: %q", result.code, result.stderr)
		}
	}
}
