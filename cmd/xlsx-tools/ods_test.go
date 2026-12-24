package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSampleODS(t *testing.T, path string) []byte {
	t.Helper()
	const space = "urn:oasis:names:tc:opendocument:xmlns:"
	cell := func(attributes, text string) string {
		return "<table:table-cell" + attributes + "><text:p>" + text + "</text:p></table:table-cell>"
	}
	content := `<office:document-content xmlns:office="` + space + `office:1.0" xmlns:style="` + space + `style:1.0" xmlns:table="` + space + `table:1.0" xmlns:text="` + space + `text:1.0">` +
		`<office:automatic-styles><style:style style:name="h" style:family="table"><style:table-properties table:display="false"/></style:style></office:automatic-styles>` +
		`<office:body><office:spreadsheet><table:table table:name="Secret" table:style-name="h"><table:table-row>` + cell("", "s") + `</table:table-row></table:table>` +
		`<table:table table:name="People"><table:table-row>` + cell("", "name") + cell("", "born") + `</table:table-row><table:table-row>` + cell("", "Ann") +
		cell(` office:value-type="date" office:date-value="2020-03-04T05:06:07"`, "shown") + `</table:table-row></table:table></office:spreadsheet></office:body></office:document-content>`
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	for _, part := range [][2]string{{"mimetype", "application/vnd.oasis.opendocument.spreadsheet"}, {"content.xml", content}} {
		entry, err := archive.Create(part[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, part[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestTheCommandReadsODSAndOTSFiles(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "book.ods")
	data := writeSampleODS(t, path)
	if got := invoke(t, "", "sheets", path); got.stdout != "0\tSecret\thidden\tworksheet\n1\tPeople\tvisible\tworksheet\n" {
		t.Errorf("%+v", got)
	}
	template := filepath.Join(directory, "book.ots")
	writeSampleODS(t, template)
	if got := invoke(t, "", "convert", template, "-", "--to", "csv", "--sheet", "People", "--utc", "--eol", "lf"); got.code != 0 || got.stdout != "name,born\nAnn,2020-03-04 05:06:07\n" {
		t.Errorf("%+v", got)
	}
	if got := invoke(t, string(data), "convert", "-", "-", "--from", "ods", "--to", "ndjson", "--sheet", "1"); got.code != 0 || strings.Count(got.stdout, "\n") != 1 {
		t.Errorf("%+v", got)
	}
	output := filepath.Join(directory, "out.xlsx")
	if got := invoke(t, "", "convert", path, output, "--sheet", "People"); got.code != 0 {
		t.Errorf("%+v", got)
	}
	if info, err := os.Stat(output); err != nil || info.Size() == 0 {
		t.Error(info, err)
	}
}

func TestTheCommandDoesNotWriteODSAndRefusesFODS(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "book.ods")
	writeSampleODS(t, path)
	for _, arguments := range [][]string{{"convert", path, "out.ods"}, {"convert", path, "out.ots"}, {"convert", path, "-", "--to", "ods"}, {"convert", path, "out.fods"}} {
		got := invoke(t, "", arguments...)
		if got.code != 2 || !strings.Contains(got.stderr, "does not write .ods files. Use .xlsx, CSV or JSON") {
			t.Errorf("%v: %+v", arguments, got)
		}
	}
	flat := filepath.Join(directory, "book.fods")
	if err := os.WriteFile(flat, []byte(`<office:document xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0"/>`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := invoke(t, "", "convert", flat, "-", "--to", "csv")
	if got.code != 1 || !strings.Contains(got.stderr, "flat OpenDocument file (.fods)") || !strings.Contains(got.stderr, "[UNSUPPORTED]") {
		t.Errorf("%+v", got)
	}
}
