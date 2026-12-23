package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type outputCase struct {
	name string
	good func(folder, path string) error
	bad  func(folder, path string) error
}

func keepOutputInput(folder, name string, data []byte) string {
	path := filepath.Join(folder, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		panic(err)
	}
	return path
}

func keepOutputConversion(good, bad []byte, run func(source, path string) error) (func(folder, path string) error, func(folder, path string) error) {
	convert := func(name string, data []byte) func(folder, path string) error {
		return func(folder, path string) error {
			return run(keepOutputInput(folder, name, data), path)
		}
	}
	return convert("good", good), convert("bad", bad)
}

func keepOutputCases(t *testing.T) []outputCase {
	t.Helper()
	stop := errors.New("stop")
	rows := make([]Row, 3000)
	for index := range rows {
		rows[index] = Row{Cells: []Cell{{Value: Number(float64(index))}, {Value: Text(fmt.Sprintf("name %d", index*7919))}}}
	}
	workbook := func(path string, end func(*Writer) error) error {
		writer, err := CreateFile(path, Options{})
		if err != nil {
			return err
		}
		if err := writer.WriteRows(rows); err != nil {
			return err
		}
		return end(writer)
	}
	csv := func(path string, end func(*CSVWriter) error) error {
		writer, err := CreateCSVFile(path, CSVWriterOptions{})
		if err != nil {
			return err
		}
		for range 5000 {
			if err := writer.WriteRow([]Value{Text("some text for the buffer"), Number(1)}); err != nil {
				return err
			}
		}
		return end(writer)
	}
	lazy := func(path string, end func(*LazyFile) error) error {
		file := NewLazyFile(path)
		if _, err := file.Write([]byte("bytes")); err != nil {
			return err
		}
		return end(file)
	}
	cases := []outputCase{
		{"CreateFile", func(_, path string) error {
			return workbook(path, func(writer *Writer) error { _, err := writer.Close(); return err })
		}, func(_, path string) error {
			return workbook(path, func(writer *Writer) error { return errors.Join(stop, writer.Abort(stop)) })
		}},
		{"CreateCSVFile", func(_, path string) error {
			return csv(path, func(writer *CSVWriter) error { _, err := writer.Close(); return err })
		}, func(_, path string) error {
			return csv(path, func(writer *CSVWriter) error { return errors.Join(stop, writer.Abort(stop)) })
		}},
		{"LazyFile", func(_, path string) error {
			return lazy(path, (*LazyFile).Close)
		}, func(_, path string) error {
			return lazy(path, func(file *LazyFile) error { return errors.Join(stop, file.CloseWithError(stop)) })
		}},
	}
	add := func(name string, good, bad []byte, run func(source, path string) error) {
		goodRun, badRun := keepOutputConversion(good, bad, run)
		cases = append(cases, outputCase{name, goodRun, badRun})
	}
	long := strings.Repeat("1,some text to fill the output buffer\n", 20000)
	add("CSVFileToXlsxFile", []byte("a,b\n"+long), []byte("a,b\n"+long+"1,\"never closed\n"), func(source, path string) error {
		_, err := CSVFileToXlsxFile(source, path, CSVToXlsxOptions{})
		return err
	})
	json := sameFileJSON()
	add("JSONFileToXlsxFile", json, json[:len(json)-20], func(source, path string) error {
		_, err := JSONFileToXlsxFile(source, path, JSONToXlsxOptions{})
		return err
	})
	var book bytes.Buffer
	if _, err := CSVToXlsx(strings.NewReader("a,b\n"+long), &book, CSVToXlsxOptions{}); err != nil {
		t.Fatal(err)
	}
	limited := func(run func(source, path string, limit int64) error) (func(folder, path string) error, func(folder, path string) error) {
		call := func(limit int64) func(folder, path string) error {
			return func(folder, path string) error {
				return run(keepOutputInput(folder, "book", book.Bytes()), path, limit)
			}
		}
		return call(0), call(200000)
	}
	good, bad := limited(func(source, path string, limit int64) error {
		_, err := XlsxFileToCSVFile(source, path, XlsxToCSVOptions{MaxOutputBytes: limit})
		return err
	})
	cases = append(cases, outputCase{"XlsxFileToCSVFile", good, bad})
	good, bad = limited(func(source, path string, limit int64) error {
		_, err := XlsxFileToJSONFile(source, path, XlsxToJSONOptions{MaxOutputBytes: limit})
		return err
	})
	cases = append(cases, outputCase{"XlsxFileToJSONFile", good, bad})
	add("XlsFileToXlsxFile", simpleXls([][]byte{xNumber(0, 0, 1, 0)}, xlsSpec{}), []byte("no workbook"), func(source, path string) error {
		_, err := XlsFileToXlsxFile(source, path, XlsToXlsxOptions{})
		return err
	})
	return cases
}

func TestEachExportKeepsTheOldFileUntilItsEnd(t *testing.T) {
	for _, item := range keepOutputCases(t) {
		t.Run(item.name, func(t *testing.T) {
			for _, old := range []bool{true, false} {
				folder, output := t.TempDir(), t.TempDir()
				path := filepath.Join(output, "out")
				if old {
					keepOutputInput(output, "out", []byte("old report"))
				}
				if err := item.bad(folder, path); err == nil {
					t.Fatal("the bad export gave no error")
				}
				if old {
					tplExpectOldReport(t, path)
				} else if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("a file is at the path: %v", err)
				}
				keepOutputNoTemporaryFile(t, output)
				if err := item.good(folder, path); err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(path)
				if err != nil || len(data) == 0 || string(data) == "old report" {
					t.Fatalf("%d bytes, %v", len(data), err)
				}
				keepOutputNoTemporaryFile(t, output)
			}
		})
	}
}

func TestOldFileIsAtThePathDuringAnExport(t *testing.T) {
	path := tplOldReport(t)
	writer, err := CreateFile(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("a")}}}}); err != nil {
		t.Fatal(err)
	}
	tplExpectOldReport(t, path)
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writer.Abort(errors.New("late")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(data, []byte("PK")) {
		t.Fatalf("%d bytes, %v", len(data), err)
	}
}

func TestLazyFileWithoutAWrite(t *testing.T) {
	path := tplOldReport(t)
	stopped := NewLazyFile(path)
	if err := stopped.CloseWithError(errors.New("stop")); err != nil {
		t.Fatal(err)
	}
	tplExpectOldReport(t, path)
	empty := NewLazyFile(path)
	for range 2 {
		if err := empty.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if info, err := os.Stat(path); err != nil || info.Size() != 0 {
		t.Fatalf("%v %v", info, err)
	}
	if _, err := empty.Write([]byte("x")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("%v", err)
	}
}

func TestAdvisedDirectWriteOverALongerFileOpens(t *testing.T) {
	path := keepOutputInput(t.TempDir(), "report.xlsx", bytes.Repeat([]byte("x"), 200000))
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := NewWriter(file, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteValues([][]Value{{Text("a")}}); err != nil {
		t.Fatal(err)
	}
	_, closeErr := writer.Close()
	if err := errors.Join(closeErr, file.Close()); err != nil {
		t.Fatal(err)
	}
	workbook, err := OpenWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	workbook.Close()
}
