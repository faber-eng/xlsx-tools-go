package xlsx

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type passwordCell struct {
	Cell  string `json:"cell"`
	Value any    `json:"value"`
}

type passwordFixture struct {
	File     string         `json:"file"`
	Password string         `json:"password"`
	Cells    []passwordCell `json:"cells"`
	Pictures int            `json:"pictures"`
	Charts   int            `json:"charts"`
}

const excelPassword = "open sesame 123"

const excelUnicodePassword = "p\u00e4ssw\u00f6rd \u20ac \u00df"

func TestWriteExcelPasswordFixtures(t *testing.T) {
	folder := os.Getenv("XLSX_PASSWORD_FIXTURES")
	if folder == "" {
		t.Skip("set XLSX_PASSWORD_FIXTURES to a folder to write the files for the check in Excel")
	}
	folder, err := filepath.Abs(folder)
	mustWrite(t, err)
	mustWrite(t, os.MkdirAll(folder, 0o755))
	var fixtures []passwordFixture
	var passwords strings.Builder
	add := func(name, password string, pictures, charts int, cells ...passwordCell) string {
		file := filepath.Join(folder, name)
		fixtures = append(fixtures, passwordFixture{File: file, Password: password, Cells: cells, Pictures: pictures, Charts: charts})
		fmt.Fprintf(&passwords, "%s\t%s\n", name, password)
		return file
	}
	write := func(path string, options Options, fill func(*Writer) error) {
		writer, err := CreateFile(path, options)
		mustWrite(t, closeWriter(writer, err, fill))
	}
	texts := func(values ...string) []Row {
		var rows []Row
		for _, value := range values {
			rows = append(rows, Row{Cells: []Cell{{Value: Text(value)}}})
		}
		return rows
	}

	plain := add("plain.xlsx", excelPassword, 0, 0, passwordCell{"A1", "plain"}, passwordCell{"A2", "second row"})
	write(plain, Options{Password: excelPassword}, func(writer *Writer) error { return writer.WriteRows(texts("plain", "second row")) })

	small := Options{AutoWidth: AutoWidthOff}
	small.Password = excelPassword
	smallFile := add("small-under-4096.xlsx", excelPassword, 0, 0, passwordCell{"A1", "s"})
	write(smallFile, small, func(writer *Writer) error { return writer.WriteRows(texts("s")) })
	if size := len(decryptWritten(t, fileBytes(t, smallFile), excelPassword).plain); size >= 4096 {
		t.Errorf("the small package has %d bytes", size)
	} else {
		t.Logf("the small package has %d bytes", size)
	}

	const rows = 200000
	large := add("large.xlsx", excelPassword, 0, 0, passwordCell{"A1", 0}, passwordCell{fmt.Sprintf("A%d", rows), rows - 1})
	write(large, Options{Password: excelPassword}, func(writer *Writer) error { return writeNumberedRows(writer, rows, "row") })

	image := add("image.xlsx", excelUnicodePassword, 1, 0, passwordCell{"A1", "picture"})
	write(image, Options{Password: excelUnicodePassword}, func(writer *Writer) error {
		if err := writer.WriteRows(texts("picture")); err != nil {
			return err
		}
		return writer.AddImage(ImageBytes(colorPNG(120, 80, 10, 120, 200)), "C2")
	})

	chart := add("chart.xlsx", excelUnicodePassword, 0, 1, passwordCell{"A2", "Jan"}, passwordCell{"B3", 7})
	write(chart, Options{Password: excelUnicodePassword}, func(writer *Writer) error {
		if err := writer.WriteObjects([]map[string]any{{"month": "Jan", "total": 5}, {"month": "Feb", "total": 7}},
			ObjectColumn{Key: "month"}, ObjectColumn{Key: "total"}); err != nil {
			return err
		}
		return writer.AddChart("D2", Chart{Type: ChartColumn, Categories: "A", Series: []ChartSeries{{Values: "B"}}, Title: "Totals"})
	})

	filled := add("from-template.xlsx", excelPassword, 0, 0, passwordCell{"B5", "apple"}, passwordCell{"C5", 3})
	writer, err := openedTemplate(t, tplSimpleTemplate(t)).CreateFile(filled, TemplateWriterOptions{Password: excelPassword})
	mustWrite(t, err)
	mustWrite(t, writer.WriteObjects([]map[string]any{{"date": 1, "item": "apple", "qty": 3}}))
	_, err = writer.Close()
	mustWrite(t, err)

	words := []string{"Selamat pagi", "Gr\u00fc\u00dfe", "\u65e5\u672c\u8a9e", "\u4e2d\u6587", "\ud55c\uad6d\uc5b4", "\u05e9\u05dc\u05d5\u05dd", "\u0645\u0631\u062d\u0628\u0627", "\u0928\u092e\u0938\u094d\u0924\u0947", "\U0001F600\U0001F511"}
	var cells []passwordCell
	for index, word := range words {
		cells = append(cells, passwordCell{fmt.Sprintf("A%d", index+1), word})
	}
	languages := add("languages.xlsx", words[2]+" "+words[8], 0, 0, cells...)
	write(languages, Options{Password: words[2] + " " + words[8]}, func(writer *Writer) error { return writer.WriteRows(texts(words...)) })

	manifest, err := json.MarshalIndent(fixtures, "", "  ")
	mustWrite(t, err)
	mustWrite(t, os.WriteFile(filepath.Join(folder, "manifest.json"), manifest, 0o644))
	mustWrite(t, os.WriteFile(filepath.Join(folder, "passwords.txt"), []byte(passwords.String()), 0o644))
	for _, fixture := range fixtures {
		rows := textRowsOf(t, fileBytes(t, fixture.File), fixture.Password, 0)
		for _, cell := range fixture.Cells {
			var row int
			_, err := fmt.Sscanf(cell.Cell[1:], "%d", &row)
			mustWrite(t, err)
			column := int(cell.Cell[0] - 'A')
			if row > len(rows) || column >= len(rows[row-1]) || rows[row-1][column] != fmt.Sprint(cell.Value) {
				t.Errorf("%s: %s is not %v", filepath.Base(fixture.File), cell.Cell, cell.Value)
			}
		}
	}
}
