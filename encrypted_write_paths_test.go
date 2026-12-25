package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
)

const passwordTable = "<table><tr><th>A</th></tr><tr><td>1</td></tr></table>"

var passwordTableRows = [][]string{{"A"}, {"1"}}

func writtenFileBytes(t testing.TB, write func(path string) error) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out.xlsx")
	mustWrite(t, write(path))
	return fileBytes(t, path)
}

func writtenStreamBytes(t testing.TB, write func(output io.Writer) error) []byte {
	t.Helper()
	var output bytes.Buffer
	mustWrite(t, write(&output))
	return output.Bytes()
}

func closeWriter(writer *Writer, err error, fill func(*Writer) error) error {
	if err != nil {
		return err
	}
	if err := fill(writer); err != nil {
		return err
	}
	_, err = writer.Close()
	return err
}

func fillTemplate(writer *TemplateWriter, err error) error {
	if err != nil {
		return err
	}
	if err := writer.WriteObjects([]map[string]any{{"date": "today", "item": "one", "qty": 2}}); err != nil {
		return err
	}
	_, err = writer.Close()
	return err
}

func openedTemplate(t testing.TB, data []byte, options ...OpenOption) *Template {
	t.Helper()
	template, err := OpenTemplateReader(bytes.NewReader(data), int64(len(data)), TemplateOptions{}, options...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { template.Close() })
	return template
}

func TestEachWayToWriteAWorkbookTakesThePassword(t *testing.T) {
	temporary := temporaryFolder(t)
	options := Options{Password: writtenPassword}
	table := func(writer *Writer) error { return writer.WriteChunk(passwordTable) }
	csv := CSVToXlsxOptions{Writer: options}
	json := JSONToXlsxOptions{Writer: options}
	plain := writtenStreamBytes(t, func(output io.Writer) error { return Convert(output, passwordTable, Options{}) })
	toXlsx := XlsToXlsxOptions{Writer: options}
	source := t.TempDir()
	inputs := map[string]string{"in.csv": "A\n1\n", "in.json": `[{"A":1}]`, "in.xlsx": string(plain)}
	for name, content := range inputs {
		mustWrite(t, os.WriteFile(filepath.Join(source, name), []byte(content), 0o600))
	}
	files := map[string][]byte{
		"NewWriter": writtenStreamBytes(t, func(output io.Writer) error {
			writer, err := NewWriter(output, options)
			return closeWriter(writer, err, table)
		}),
		"async": writtenStreamBytes(t, func(output io.Writer) error {
			writer, err := NewWriter(output, Options{Password: writtenPassword, Async: true})
			return closeWriter(writer, err, table)
		}),
		"CreateFile": writtenFileBytes(t, func(path string) error {
			writer, err := CreateFile(path, options)
			return closeWriter(writer, err, table)
		}),
		"WriteHTML": writtenStreamBytes(t, func(output io.Writer) error {
			writer, err := NewWriter(output, options)
			return closeWriter(writer, err, func(writer *Writer) error { return writer.WriteHTML(strings.NewReader(passwordTable)) })
		}),
		"Convert": writtenStreamBytes(t, func(output io.Writer) error { return Convert(output, passwordTable, options) }),
		"CSVToXlsx": writtenStreamBytes(t, func(output io.Writer) error {
			_, err := CSVToXlsx(strings.NewReader(inputs["in.csv"]), output, csv)
			return err
		}),
		"CSVFileToXlsxFile": writtenFileBytes(t, func(path string) error {
			_, err := CSVFileToXlsxFile(filepath.Join(source, "in.csv"), path, csv)
			return err
		}),
		"JSONToXlsx": writtenStreamBytes(t, func(output io.Writer) error {
			_, err := JSONToXlsx(strings.NewReader(inputs["in.json"]), output, json)
			return err
		}),
		"JSONFileToXlsxFile": writtenFileBytes(t, func(path string) error {
			_, err := JSONFileToXlsxFile(filepath.Join(source, "in.json"), path, json)
			return err
		}),
		"XlsToXlsx": writtenStreamBytes(t, func(output io.Writer) error {
			_, err := XlsToXlsx(bytes.NewReader(plain), output, toXlsx)
			return err
		}),
		"XlsFileToXlsxFile": writtenFileBytes(t, func(path string) error {
			_, err := XlsFileToXlsxFile(filepath.Join(source, "in.xlsx"), path, toXlsx)
			return err
		}),
		"ToXlsx": writtenStreamBytes(t, func(output io.Writer) error {
			workbook, err := readerOf(plain)
			if err != nil {
				return err
			}
			defer workbook.Close()
			_, err = workbook.ToXlsx(output, toXlsx)
			return err
		}),
	}
	for name, file := range files {
		decryptWritten(t, file, writtenPassword)
		got := textRowsOf(t, file, writtenPassword, 0)
		if !reflect.DeepEqual(got, passwordTableRows) {
			t.Errorf("%s: %v", name, got)
		}
	}
	expectEmptyFolder(t, temporary)
}

func TestAllSheetsOfAConversionAreInOneFileWithThePassword(t *testing.T) {
	options := Options{Password: writtenPassword, MaxRows: 3}
	file := writtenStreamBytes(t, func(output io.Writer) error {
		_, err := CSVToXlsx(strings.NewReader("n\n1\n2\n3\n4\n5\n"), output, CSVToXlsxOptions{Writer: options, SheetOverflow: OverflowNewSheet})
		return err
	})
	workbook, err := readerOf(file, WithPassword(writtenPassword))
	mustWrite(t, err)
	defer workbook.Close()
	if len(workbook.Sheets()) != 3 {
		t.Fatalf("%d sheets", len(workbook.Sheets()))
	}
	if got := textRowsOf(t, file, writtenPassword, 2); !reflect.DeepEqual(got, [][]string{{"n"}, {"5"}}) {
		t.Errorf("%v", got)
	}
}

func TestXlsToXlsxGivesAPasswordToTheOutputOnlyWithTheWriterPassword(t *testing.T) {
	plain := simpleXls([][]byte{xLabel(0, 0, "cell", 0)}, xlsSpec{})
	locked := buildEncryptedXls(t, oneCellSpec(), "source secret", xlsKinds["CryptoAPI 128"], cfbOptions{}).file
	for _, source := range []struct {
		data     []byte
		password []OpenOption
	}{{plain, nil}, {locked, []OpenOption{WithPassword("source secret")}}} {
		for _, output := range []string{"", writtenPassword} {
			file := writtenStreamBytes(t, func(target io.Writer) error {
				_, err := XlsToXlsx(bytes.NewReader(source.data), target, XlsToXlsxOptions{Open: source.password, Writer: Options{Password: output}, NoHeader: true})
				return err
			})
			if encrypted := bytes.HasPrefix(file, []byte("\xd0\xcf")); encrypted != (output != "") {
				t.Fatalf("output password %q: encrypted %v", output, encrypted)
			}
			if got := textRowsOf(t, file, output, 0); !reflect.DeepEqual(got, [][]string{{"cell"}}) {
				t.Errorf("%v", got)
			}
		}
	}
}

func TestAFilledTemplateHasTheWriterPasswordOnly(t *testing.T) {
	spools := temporaryFolder(t)
	plain := tplSimpleTemplate(t)
	source := sealedBytes(t, plain, len(plain), Options{Password: "template password"})
	want := textRowsOf(t, writtenStreamBytes(t, func(output io.Writer) error {
		return fillTemplate(openedTemplate(t, plain).NewWriter(output, TemplateWriterOptions{}))
	}), "", 0)
	for _, template := range []*Template{openedTemplate(t, plain), openedTemplate(t, source, WithPassword("template password"))} {
		for _, password := range []string{"", writtenPassword} {
			for _, async := range []bool{false, true} {
				options := TemplateWriterOptions{Password: password, Async: async}
				streamed := writtenStreamBytes(t, func(output io.Writer) error { return fillTemplate(template.NewWriter(output, options)) })
				stored := writtenFileBytes(t, func(path string) error { return fillTemplate(template.CreateFile(path, options)) })
				for _, file := range [][]byte{streamed, stored} {
					if encrypted := bytes.HasPrefix(file, []byte("\xd0\xcf")); encrypted != (password != "") {
						t.Fatalf("password %q: encrypted %v", password, encrypted)
					}
					if got := textRowsOf(t, file, password, 0); !reflect.DeepEqual(got, want) {
						t.Fatalf("got %v, want %v", got, want)
					}
					if password != "" {
						decryptWritten(t, file, password)
					}
				}
			}
		}
	}
	if entries := filesUnder(t, spools); len(entries) != 0 {
		t.Errorf("%d temporary files stay", len(entries))
	}
}

func writeNumberedRows(writer *Writer, count int, name string) error {
	for start := 0; start < count; start += 1000 {
		var rows []Row
		for index := start; index < start+1000; index++ {
			rows = append(rows, Row{Cells: []Cell{{Value: Int(int64(index))}, {Value: Text(fmt.Sprintf("%s %d", name, uint32(index)*2654435761))}}})
		}
		if err := writer.WriteRows(rows); err != nil {
			return err
		}
	}
	return nil
}

func TestTwoWritersAtTheSameTimeDoNotMixTheirFiles(t *testing.T) {
	passwords := []string{"first password", "second password"}
	outputs := [2]bytes.Buffer{}
	var group sync.WaitGroup
	for index := range passwords {
		group.Add(1)
		go func() {
			defer group.Done()
			writer, err := NewWriter(&outputs[index], Options{Password: passwords[index]})
			if err := closeWriter(writer, err, func(writer *Writer) error { return writeNumberedRows(writer, 3000, passwords[index]) }); err != nil {
				t.Error(err)
			}
		}()
	}
	group.Wait()
	for index := range passwords {
		rows := textRowsOf(t, outputs[index].Bytes(), passwords[index], 0)
		if len(rows) != 3000 || !strings.HasPrefix(rows[2999][1], passwords[index]) {
			t.Fatalf("writer %d: %d rows", index, len(rows))
		}
		openFailure(t, outputs[index].Bytes(), CodeWrongPassword, "", WithPassword(passwords[1-index]))
	}
}

type observedOutput struct {
	bytes.Buffer
	writes  int
	onWrite func(writes int) error
}

func (o *observedOutput) Write(chunk []byte) (int, error) {
	o.writes++
	if o.onWrite != nil {
		if err := o.onWrite(o.writes); err != nil {
			return 0, err
		}
	}
	return o.Buffer.Write(chunk)
}

func TestAStreamGetsItsFirstByteOnlyAtTheEnd(t *testing.T) {
	output := &observedOutput{}
	writer, err := NewWriter(output, Options{Password: writtenPassword})
	mustWrite(t, err)
	mustWrite(t, writeNumberedRows(writer, 20000, "row"))
	if output.writes != 0 {
		t.Fatalf("%d writes before Close", output.writes)
	}
	_, err = writer.Close()
	mustWrite(t, err)
	if rows := textRowsOf(t, output.Bytes(), writtenPassword, 0); len(rows) != 20000 {
		t.Fatalf("%d rows", len(rows))
	}
}

type shortOutput struct{}

func (shortOutput) Write(chunk []byte) (int, error) { return len(chunk) - 1, nil }

func TestADestinationThatFailsDuringCloseStopsTheExport(t *testing.T) {
	broken := errors.New("the destination broke")
	folder := t.TempDir()
	output := &observedOutput{onWrite: func(writes int) error {
		if writes == 4 {
			return broken
		}
		return nil
	}}
	writer, err := NewWriter(output, Options{Password: writtenPassword, TempDir: folder})
	mustWrite(t, err)
	mustWrite(t, writeNumberedRows(writer, 20000, "row"))
	if _, err := writer.Close(); !errors.Is(err, broken) {
		t.Fatalf("got %v", err)
	}
	expectEmptyFolder(t, folder)

	writer, err = NewWriter(shortOutput{}, Options{Password: writtenPassword, TempDir: folder})
	mustWrite(t, err)
	if _, err := writer.Close(); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("got %v", err)
	}
	expectEmptyFolder(t, folder)

	err = Convert(shortOutput{}, passwordTable, Options{Password: writtenPassword, TempDir: folder})
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("got %v", err)
	}
	expectEmptyFolder(t, folder)

	reader, pipe := io.Pipe()
	read := readAllFromPipe(reader)
	writer, err = NewWriter(pipe, Options{Password: writtenPassword, TempDir: folder})
	mustWrite(t, err)
	mustWrite(t, writeNumberedRows(writer, 1000, "row"))
	cause := errors.New("the caller stopped")
	mustWrite(t, writer.Abort(cause))
	if got := <-read; !errors.Is(got, cause) {
		t.Fatalf("the reader of the pipe got %v", got)
	}
	expectEmptyFolder(t, folder)
}

type exportFolders struct{ output, path, temporary string }

func oldOutput(t *testing.T) exportFolders {
	t.Helper()
	folders := exportFolders{output: t.TempDir(), temporary: t.TempDir()}
	folders.path = filepath.Join(folders.output, "report.xlsx")
	mustWrite(t, os.WriteFile(folders.path, []byte("old"), 0o600))
	return folders
}

func (f exportFolders) create(t *testing.T) *Writer {
	t.Helper()
	writer, err := CreateFile(f.path, Options{Password: writtenPassword, TempDir: f.temporary})
	mustWrite(t, err)
	return writer
}

func (f exportFolders) expectOldFileAlone(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(f.output)
	mustWrite(t, err)
	if len(entries) != 1 || string(fileBytes(t, f.path)) != "old" {
		t.Errorf("the output folder has %d entries, or the old file changed", len(entries))
	}
	expectEmptyFolder(t, f.temporary)
}

func TestAbortAtEachStepKeepsTheOldFile(t *testing.T) {
	for _, rows := range []int{0, 20000} {
		folders := oldOutput(t)
		writer := folders.create(t)
		mustWrite(t, writeNumberedRows(writer, rows, "row"))
		mustWrite(t, writer.Abort(errors.New("stop")))
		if _, err := writer.Close(); err == nil {
			t.Error("Close after Abort gives no error")
		}
		folders.expectOldFileAlone(t)
	}
	for _, at := range []int{1, 3, 5} {
		folder := t.TempDir()
		var writer *Writer
		output := &observedOutput{}
		writer, err := NewWriter(output, Options{Password: writtenPassword, TempDir: folder})
		mustWrite(t, err)
		output.onWrite = func(writes int) error {
			if writes == at {
				mustWrite(t, writer.Abort(errors.New("stop in the copy")))
			}
			return nil
		}
		mustWrite(t, writeNumberedRows(writer, 20000, "row"))
		if _, err := writer.Close(); err == nil {
			t.Errorf("abort at write %d: Close gives no error", at)
		}
		if output.writes > at {
			t.Errorf("abort at write %d: %d writes", at, output.writes)
		}
		expectEmptyFolder(t, folder)
	}
}

func TestAbortFromAnotherGoroutineStopsAPasswordExport(t *testing.T) {
	for range 4 {
		folder := t.TempDir()
		reader, pipe := io.Pipe()
		writer, err := NewWriter(pipe, Options{Password: writtenPassword, TempDir: folder, Async: true})
		mustWrite(t, err)
		mustWrite(t, writeNumberedRows(writer, 2000, "row"))
		first := make([]byte, 1)
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			_, _ = io.ReadFull(reader, first)
			_ = writer.workbook.sealed.CloseWithError(errors.New("stop"))
		}()
		if _, err := writer.Close(); err == nil {
			t.Error("Close gives no error")
		}
		<-stopped
		expectEmptyFolder(t, folder)
	}
}

func TestATemplateAbortDuringThePasswordCopyKeepsTheOldFile(t *testing.T) {
	spools := temporaryFolder(t)
	template := openedTemplate(t, tplSimpleTemplate(t))
	output := &observedOutput{}
	writer, err := template.NewWriter(output, TemplateWriterOptions{Password: writtenPassword})
	mustWrite(t, err)
	output.onWrite = func(writes int) error {
		if writes == 2 {
			mustWrite(t, writer.Abort(errors.New("stop in the copy")))
		}
		return nil
	}
	err = fillTemplate(writer, nil)
	expectCode(t, err, CodeClosed, "stop in the copy")
	if output.writes != 2 {
		t.Errorf("%d writes", output.writes)
	}

	folders := oldOutput(t)
	writer, err = template.CreateFile(folders.path, TemplateWriterOptions{Password: writtenPassword})
	mustWrite(t, err)
	mustWrite(t, writer.WriteObjects([]map[string]any{{"item": "one"}}))
	mustWrite(t, writer.Abort(errors.New("stop")))
	folders.expectOldFileAlone(t)
	if entries := filesUnder(t, spools); len(entries) != 0 {
		t.Errorf("%d temporary files stay", len(entries))
	}
}

func TestAFullDiskInTheSpoolKeepsTheOldFile(t *testing.T) {
	folders := oldOutput(t)
	writer := folders.create(t)
	mustWrite(t, writer.workbook.sealed.spool.Close())
	err := writeNumberedRows(writer, 40000, "row")
	if err == nil {
		_, err = writer.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "temporary file of the encrypted file") {
		t.Fatalf("got %v", err)
	}
	_ = writer.Abort(nil)
	folders.expectOldFileAlone(t)

	folder := t.TempDir()
	output := &observedOutput{}
	writer, err = NewWriter(output, Options{Password: writtenPassword, TempDir: folder})
	mustWrite(t, err)
	output.onWrite = func(writes int) error {
		if writes == 3 {
			mustWrite(t, writer.workbook.sealed.spool.Close())
		}
		return nil
	}
	mustWrite(t, writeNumberedRows(writer, 20000, "row"))
	if _, err := writer.Close(); err == nil || !strings.Contains(err.Error(), "cannot read the temporary file") {
		t.Fatalf("got %v", err)
	}
	expectEmptyFolder(t, folder)
}

func TestAMissingFolderFailsAndLeavesNothing(t *testing.T) {
	folders := oldOutput(t)
	missing := filepath.Join(folders.temporary, "missing")
	options := Options{Password: writtenPassword, TempDir: missing}
	if _, err := CreateFile(folders.path, options); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("CreateFile: %v", err)
	}
	if _, err := NewWriter(io.Discard, options); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("NewWriter: %v", err)
	}
	if _, err := CSVFileToXlsxFile(writtenFile(t, "a\n"), folders.path, CSVToXlsxOptions{Writer: options}); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("CSVFileToXlsxFile: %v", err)
	}
	folders.expectOldFileAlone(t)
	if _, err := CreateFile(filepath.Join(folders.output, "missing", "a.xlsx"), Options{Password: writtenPassword, TempDir: folders.temporary}); err == nil {
		t.Error("a missing output folder is no error")
	}
	folders.expectOldFileAlone(t)
}

func writtenFile(t testing.TB, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "content")
	mustWrite(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestThePackageLimitStopsTheExportOneBytePastIt(t *testing.T) {
	folders := oldOutput(t)
	export := func(limit int64) error {
		writer, err := CreateFile(folders.path, Options{Password: writtenPassword, TempDir: folders.temporary, maxSealedBytes: limit})
		return closeWriter(writer, err, func(writer *Writer) error {
			if err := writeNumberedRows(writer, 3000, "row"); err != nil {
				_ = writer.Abort(err)
				return err
			}
			return nil
		})
	}
	mustWrite(t, export(0))
	size := int64(len(decryptWritten(t, fileBytes(t, folders.path), writtenPassword).plain))
	mustWrite(t, os.WriteFile(folders.path, []byte("old"), 0o600))
	for _, limit := range []int64{size - 1, 1000} {
		var failure *WorkbookLimitError
		if err := export(limit); !errors.As(err, &failure) || !strings.Contains(failure.Message, "with a password") {
			t.Fatalf("limit %d of %d: %v", limit, size, err)
		}
		folders.expectOldFileAlone(t)
	}
	mustWrite(t, export(size))
	mustWrite(t, export(size+1))
	if maxSealedPackageBytes != 2097152000 {
		t.Error("the limit changed")
	}
}

func TestEachWriterRefusesABadPasswordBeforeTheFirstByte(t *testing.T) {
	temporary := temporaryFolder(t)
	folders := oldOutput(t)
	plain := writtenStreamBytes(t, func(output io.Writer) error { return Convert(output, passwordTable, Options{}) })
	template := openedTemplate(t, tplSimpleTemplate(t))
	inputs := t.TempDir()
	mustWrite(t, os.WriteFile(filepath.Join(inputs, "in.csv"), []byte("a\n"), 0o600))
	mustWrite(t, os.WriteFile(filepath.Join(inputs, "in.json"), []byte(`[{"a":1}]`), 0o600))
	mustWrite(t, os.WriteFile(filepath.Join(inputs, "in.xlsx"), plain, 0o600))
	csvPath, jsonPath, xlsxPath := filepath.Join(inputs, "in.csv"), filepath.Join(inputs, "in.json"), filepath.Join(inputs, "in.xlsx")
	for _, password := range []string{fixedPassword, strings.Repeat("x", 256), "s3cret\xff", "\xed\xa0\x80", strings.Repeat("\U0001F600", 128)} {
		output := &observedOutput{}
		options := Options{Password: password}
		filled := TemplateWriterOptions{Password: password}
		calls := map[string]func() error{
			"NewWriter":  func() error { _, err := NewWriter(output, options); return err },
			"CreateFile": func() error { _, err := CreateFile(folders.path, options); return err },
			"Convert":    func() error { return Convert(output, passwordTable, options) },
			"CSVToXlsx": func() error {
				_, err := CSVToXlsx(strings.NewReader("a\n"), output, CSVToXlsxOptions{Writer: options})
				return err
			},
			"CSVFileToXlsxFile": func() error {
				_, err := CSVFileToXlsxFile(csvPath, folders.path, CSVToXlsxOptions{Writer: options})
				return err
			},
			"JSONToXlsx": func() error {
				_, err := JSONToXlsx(strings.NewReader("[]"), output, JSONToXlsxOptions{Writer: options})
				return err
			},
			"JSONFileToXlsxFile": func() error {
				_, err := JSONFileToXlsxFile(jsonPath, folders.path, JSONToXlsxOptions{Writer: options})
				return err
			},
			"XlsToXlsx": func() error {
				_, err := XlsToXlsx(bytes.NewReader(plain), output, XlsToXlsxOptions{Writer: options})
				return err
			},
			"XlsFileToXlsxFile": func() error {
				_, err := XlsFileToXlsxFile(xlsxPath, folders.path, XlsToXlsxOptions{Writer: options})
				return err
			},
			"template NewWriter":  func() error { _, err := template.NewWriter(output, filled); return err },
			"template CreateFile": func() error { _, err := template.CreateFile(folders.path, filled); return err },
		}
		for name, call := range calls {
			err := call()
			if err == nil || !strings.Contains(err.Error(), "Password") {
				t.Fatalf("%s with %q: %v", name, password, err)
			}
			if strings.Contains(err.Error(), "s3cre") || strings.Contains(err.Error(), "xxxxx") {
				t.Errorf("%s: the error shows the password: %v", name, err)
			}
		}
		if output.writes != 0 {
			t.Errorf("%d writes", output.writes)
		}
	}
	folders.expectOldFileAlone(t)
	expectEmptyFolder(t, temporary)
}

func TestAnEmptyPasswordIsNoPasswordAndTheLimitsOfTheLengthWork(t *testing.T) {
	plain := writtenStreamBytes(t, func(output io.Writer) error { return Convert(output, passwordTable, Options{Password: ""}) })
	if !bytes.HasPrefix(plain, []byte("PK")) {
		t.Error("an empty password made an encrypted file")
	}
	for _, password := range []string{"k", strings.Repeat("x", 255)} {
		file := writtenStreamBytes(t, func(output io.Writer) error { return Convert(output, passwordTable, Options{Password: password}) })
		if got := textRowsOf(t, file, password, 0); !reflect.DeepEqual(got, passwordTableRows) {
			t.Errorf("%v", got)
		}
	}
}

func TestThePasswordIsInNoErrorLogOutputOrTemporaryFile(t *testing.T) {
	folder := t.TempDir()
	var seen []string
	var output bytes.Buffer
	options := Options{Password: writtenPassword, TempDir: folder, MaxRows: 1500, Logger: func(message string) { seen = append(seen, message) }}
	writer, err := NewWriter(&output, options)
	mustWrite(t, err)
	mustWrite(t, writeNumberedRows(writer, 1000, "row"))
	for _, content := range filesUnder(t, folder) {
		seen = append(seen, string(content))
	}
	seen = append(seen, fmt.Sprintf("%+v %#v %+v", writer, writer, writer.workbook))
	err = writeNumberedRows(writer, 1000, "row")
	if err == nil {
		t.Fatal("the row limit did not stop the export")
	}
	seen = append(seen, fmt.Sprintf("%v %+v", err, err))
	writer, err = NewWriter(&output, options)
	mustWrite(t, err)
	_, err = writer.Close()
	mustWrite(t, err)
	seen = append(seen, output.String())
	filled, err := openedTemplate(t, tplSimpleTemplate(t)).NewWriter(io.Discard, TemplateWriterOptions{Password: writtenPassword})
	mustWrite(t, err)
	if filled.options.Password != "" {
		t.Error("the template writer keeps the password")
	}
	seen = append(seen, fmt.Sprintf("%+v %#v", filled, filled))
	mustWrite(t, filled.Abort(nil))
	for _, text := range seen {
		if strings.Contains(text, "Zq9") || strings.Contains(text, "Z\x00q\x009\x00") {
			t.Fatal("the password shows")
		}
	}
}

func TestTheTemporaryPackageIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no file mode")
	}
	folder := t.TempDir()
	writer, err := NewWriter(io.Discard, Options{Password: writtenPassword, TempDir: folder})
	mustWrite(t, err)
	entries, err := os.ReadDir(folder)
	mustWrite(t, err)
	if len(entries) != 1 {
		t.Fatalf("%d folders", len(entries))
	}
	directory := filepath.Join(folder, entries[0].Name())
	for path, mode := range map[string]os.FileMode{directory: 0o700, filepath.Join(directory, sealedSpoolName): 0o600} {
		info, err := os.Stat(path)
		mustWrite(t, err)
		if info.Mode().Perm() != mode {
			t.Errorf("%s has mode %o", path, info.Mode().Perm())
		}
	}
	_, err = writer.Close()
	mustWrite(t, err)
	expectEmptyFolder(t, folder)
}

type closingRows struct {
	template *Template
	rows     io.Reader
	reads    int
}

func (c *closingRows) Read(target []byte) (int, error) {
	c.reads++
	if c.reads == 3 {
		c.template.Close()
	}
	return c.rows.Read(target[:min(len(target), 512)])
}

func TestCloseOfAnEncryptedTemplateDuringAFill(t *testing.T) {
	spools := temporaryFolder(t)
	plain := tplSimpleTemplate(t)
	source := sealedBytes(t, plain, len(plain), Options{Password: "template password"})
	rows := strings.Repeat("<tr><td>today</td><td>one</td><td>2</td></tr>", 2000)
	for _, password := range []string{"", writtenPassword} {
		folders := oldOutput(t)
		template := openedTemplate(t, source, WithPassword("template password"))
		writer, err := template.CreateFile(folders.path, TemplateWriterOptions{Password: password})
		mustWrite(t, err)
		input := &closingRows{template: template, rows: strings.NewReader(rows)}
		err = writer.WriteHTML(input)
		if err == nil {
			_, err = writer.Close()
		}
		expectCode(t, err, CodeClosed, "closed")
		if input.reads < 3 {
			t.Fatalf("%d reads", input.reads)
		}
		folders.expectOldFileAlone(t)

		template = openedTemplate(t, source, WithPassword("template password"))
		writer, err = template.CreateFile(folders.path, TemplateWriterOptions{Password: password})
		mustWrite(t, err)
		started := make(chan struct{})
		closed := make(chan struct{})
		go func() {
			defer close(closed)
			<-started
			template.Close()
		}()
		mustWrite(t, writer.WriteObjects([]map[string]any{{"item": "one"}}))
		close(started)
		for range 200 {
			if err = writer.WriteObjects(tplItems(100)); err != nil {
				break
			}
		}
		<-closed
		if err == nil || errors.Is(err, errWriterBusy) {
			_, err = writer.Close()
		}
		expectCode(t, err, CodeClosed, "closed")
		folders.expectOldFileAlone(t)
	}
	if entries := filesUnder(t, spools); len(entries) != 0 {
		t.Errorf("%d temporary files stay", len(entries))
	}
}
