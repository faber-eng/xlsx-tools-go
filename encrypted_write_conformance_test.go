package xlsx

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

const writePasswordFolder = "testdata/write-password"

type fixedRandom struct{ position int }

func (r *fixedRandom) Read(target []byte) (int, error) {
	for index := range target {
		target[index] = byte(r.position*131 + 17)
		r.position++
	}
	return len(target), nil
}

func readPasswordJSON(t *testing.T, name string, target any) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(writePasswordFolder, name))
	mustWrite(t, err)
	mustWrite(t, json.Unmarshal(raw, target))
}

func TestAnEncryptedFileHasTheBytesOfTheNpmPackage(t *testing.T) {
	var cases []struct {
		Size     int    `json:"size"`
		Password string `json:"password"`
		Length   int    `json:"length"`
		SHA256   string `json:"sha256"`
	}
	readPasswordJSON(t, "sealed.json", &cases)
	if len(cases) < 21 {
		t.Fatalf("%d cases", len(cases))
	}
	for _, expected := range cases {
		file := sealedBytes(t, gradient(expected.Size), 70000, Options{Password: expected.Password, random: &fixedRandom{}})
		sum := sha256.Sum256(file)
		if len(file) != expected.Length || hex.EncodeToString(sum[:]) != expected.SHA256 {
			t.Errorf("size %d: %d bytes, npm writes %d, or the bytes differ", expected.Size, len(file), expected.Length)
		}
	}
}

type passwordSheet struct {
	Name string  `json:"name"`
	Rows [][]any `json:"rows"`
}

func sheetsWithPassword(t *testing.T, path, password string) []passwordSheet {
	t.Helper()
	workbook, err := OpenWorkbook(path, WithPassword(password))
	mustWrite(t, err)
	defer workbook.Close()
	var sheets []passwordSheet
	for _, sheet := range workbook.Sheets() {
		result := passwordSheet{Name: sheet.Name, Rows: [][]any{}}
		for row, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(sheet.Index)}) {
			mustWrite(t, err)
			values := []any{}
			for _, value := range row.Values {
				values = append(values, encodeConformanceValue(value))
			}
			result.Rows = append(result.Rows, values)
		}
		sheets = append(sheets, result)
	}
	return sheets
}

func TestTheReaderOpensTheEncryptedFilesOfTheNpmPackage(t *testing.T) {
	var files []struct {
		File     string          `json:"file"`
		Password string          `json:"password"`
		Sheets   []passwordSheet `json:"sheets"`
	}
	readPasswordJSON(t, "npm.json", &files)
	if len(files) < 2 {
		t.Fatalf("%d files", len(files))
	}
	for _, expected := range files {
		path := filepath.Join(writePasswordFolder, expected.File)
		got := normalizeJSON(t, sheetsWithPassword(t, path, expected.Password))
		if want := normalizeJSON(t, expected.Sheets); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the rows differ", expected.File)
		}
		decryptWritten(t, fileBytes(t, path), expected.Password)
	}
}

func TestTheNpmPackageOpensTheEncryptedFilesOfTheWriter(t *testing.T) {
	if os.Getenv("XLSX_TOOLS_PACKAGE") == "" {
		t.Skip("set XLSX_TOOLS_PACKAGE to dist/index.js of the npm checkout")
	}
	folder := t.TempDir()
	type entry struct {
		File     string `json:"file"`
		Password string `json:"password"`
	}
	var manifest []entry
	write := func(name string, options Options, fill func(*Writer) error) {
		writer, err := CreateFile(filepath.Join(folder, name), options)
		mustWrite(t, closeWriter(writer, err, fill))
		manifest = append(manifest, entry{File: name, Password: options.Password})
	}
	write("small.xlsx", Options{Password: writtenPassword}, func(writer *Writer) error {
		return writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("Ann")}, {Value: Int(5000)}}}})
	})
	write("large.xlsx", Options{Password: "k", Async: true}, func(writer *Writer) error { return writeNumberedRows(writer, 200000, "row") })
	write("images.xlsx", Options{Password: writtenPassword}, func(writer *Writer) error {
		if err := writer.WriteObjects([]map[string]any{{"name": "\u65e5\u672c \U0001F600", "total": 3}}, ObjectColumn{Key: "name"}, ObjectColumn{Key: "total"}); err != nil {
			return err
		}
		if err := writer.AddImage(ImageBytes(buildPNG(40, 30)), "D2"); err != nil {
			return err
		}
		return writer.AddChart("F2", Chart{Type: ChartColumn, Categories: "A", Series: []ChartSeries{{Values: "B"}}})
	})
	raw, err := json.Marshal(manifest)
	mustWrite(t, err)
	mustWrite(t, os.WriteFile(filepath.Join(folder, "manifest.json"), raw, 0o600))
	command := exec.Command("node", "write-password.mjs", "open", folder)
	command.Dir = "conformance"
	output, err := command.Output()
	mustWrite(t, err)
	var opened [][]passwordSheet
	mustWrite(t, json.Unmarshal(output, &opened))
	if len(opened) != len(manifest) {
		t.Fatalf("npm opened %d files", len(opened))
	}
	for index, file := range manifest {
		want := normalizeJSON(t, sheetsWithPassword(t, filepath.Join(folder, file.File), file.Password))
		if got := normalizeJSON(t, opened[index]); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: npm gives other rows", file.File)
		}
	}
}
