package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func sameFileCSV() []byte {
	var text strings.Builder
	text.WriteString("id,name\n")
	for row := range 20000 {
		fmt.Fprintf(&text, "%d,name %d\n", row, row)
	}
	return []byte(text.String())
}

func sameFileJSON() []byte {
	var text strings.Builder
	text.WriteString("[")
	for row := range 20000 {
		if row > 0 {
			text.WriteString(",")
		}
		fmt.Fprintf(&text, `{"id":%d,"name":"name %d"}`, row, row)
	}
	text.WriteString("]")
	return []byte(text.String())
}

func sameFileXlsx(t *testing.T) []byte {
	t.Helper()
	var output bytes.Buffer
	if _, err := CSVToXlsx(strings.NewReader("id\n1\n"), &output, CSVToXlsxOptions{}); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func sameFileSpellings(t *testing.T, file string) []string {
	t.Helper()
	list := []string{file, filepath.Dir(file) + string(filepath.Separator) + "." + string(filepath.Separator) + filepath.Base(file)}
	folder, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if relative, err := filepath.Rel(folder, file); err == nil {
		list = append(list, relative)
	}
	if runtime.GOOS == "windows" {
		list = append(list, strings.ToUpper(file))
	}
	if os.Link(file, file+".hard") == nil {
		list = append(list, file+".hard")
	}
	if os.Symlink(file, file+".soft") == nil {
		list = append(list, file+".soft")
	}
	return list
}

func sameFileUnchanged(t *testing.T, file string, original []byte) {
	t.Helper()
	now, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(now, original) {
		t.Fatalf("%s changed: %d bytes, want %d", file, len(now), len(original))
	}
}

func TestConversionRefusesItsInputAsTheOutput(t *testing.T) {
	workbook := sameFileXlsx(t)
	conversions := []struct {
		name  string
		bytes []byte
		run   func(source, destination string) error
	}{
		{"csv", sameFileCSV(), func(source, destination string) error {
			_, err := CSVFileToXlsxFile(source, destination, CSVToXlsxOptions{})
			return err
		}},
		{"json", sameFileJSON(), func(source, destination string) error {
			_, err := JSONFileToXlsxFile(source, destination, JSONToXlsxOptions{})
			return err
		}},
		{"xls", simpleXls([][]byte{xNumber(0, 0, 1, 0)}, xlsSpec{}), func(source, destination string) error {
			_, err := XlsFileToXlsxFile(source, destination, XlsToXlsxOptions{})
			return err
		}},
		{"tocsv", workbook, func(source, destination string) error {
			_, err := XlsxFileToCSVFile(source, destination, XlsxToCSVOptions{})
			return err
		}},
		{"tojson", workbook, func(source, destination string) error {
			_, err := XlsxFileToJSONFile(source, destination, XlsxToJSONOptions{})
			return err
		}},
	}
	for _, conversion := range conversions {
		t.Run(conversion.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "input")
			if err := os.WriteFile(file, conversion.bytes, 0o600); err != nil {
				t.Fatal(err)
			}
			for _, output := range sameFileSpellings(t, file) {
				err := conversion.run(file, output)
				var failure *ConvertError
				if !errors.As(err, &failure) || failure.Code != ConvertBadOption || !strings.Contains(failure.Message, "are the same file") {
					t.Fatalf("%s: %v", output, err)
				}
				sameFileUnchanged(t, file, conversion.bytes)
			}
			output := filepath.Join(t.TempDir(), "output")
			for range 2 {
				if err := conversion.run(file, output); err != nil {
					t.Fatal(err)
				}
			}
			sameFileUnchanged(t, file, conversion.bytes)
		})
	}
}

func TestTemplateRefusesItsOwnFileAsTheOutput(t *testing.T) {
	file := filepath.Join(t.TempDir(), "template.xlsx")
	var made bytes.Buffer
	if _, err := CSVToXlsx(strings.NewReader("name\n{{name}}\n"), &made, CSVToXlsxOptions{}); err != nil {
		t.Fatal(err)
	}
	original := made.Bytes()
	if err := os.WriteFile(file, original, 0o600); err != nil {
		t.Fatal(err)
	}
	template, err := OpenTemplate(file, TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer template.Close()
	for _, output := range sameFileSpellings(t, file) {
		_, err := template.CreateFile(output, TemplateWriterOptions{})
		var failure *ReadError
		if !errors.As(err, &failure) || failure.Code != CodeIO || !strings.Contains(err.Error(), "The output is the template file") {
			t.Fatalf("%s: %v", output, err)
		}
		sameFileUnchanged(t, file, original)
	}
	late := filepath.Join(t.TempDir(), "late.xlsx")
	writer, err := template.CreateFile(late, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if os.Link(file, late) != nil {
		t.Skip("no hard links here")
	}
	if _, err := writer.Close(); err == nil || !strings.Contains(err.Error(), "The output is the template file") {
		t.Fatalf("late link: %v", err)
	}
	sameFileUnchanged(t, file, original)
}

func TestIsOpenFileComparesNormalFilesOnly(t *testing.T) {
	folder := t.TempDir()
	first := filepath.Join(folder, "first")
	second := filepath.Join(folder, "second")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("same"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file, err := os.Open(first)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if !isOpenFile(file, first) || isOpenFile(file, second) || isOpenFile(file, filepath.Join(folder, "missing")) || isOpenFile(nil, first) {
		t.Fatal("wrong comparison of normal files")
	}
	device, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer device.Close()
	if isOpenFile(device, os.DevNull) {
		t.Fatal("the null device is not a normal file")
	}
}

type inodeInfo struct {
	os.FileInfo
	system any
}

func (i inodeInfo) Sys() any { return i.system }

func TestHasInodeZeroReadsTheInodeOfTheSystem(t *testing.T) {
	type unixStat struct{ Ino uint64 }
	type otherStat struct{ Size int64 }
	cases := []struct {
		system any
		want   bool
	}{
		{&unixStat{}, true}, {&unixStat{Ino: 7}, false}, {&otherStat{}, false}, {nil, false},
	}
	for _, item := range cases {
		if got := hasInodeZero(inodeInfo{system: item.system}); got != item.want {
			t.Fatalf("%#v: %v, want %v", item.system, got, item.want)
		}
	}
}

func TestAbortAfterAChangeOfTheWorkingFolderDeletesOnlyTheFileOfTheWriter(t *testing.T) {
	mine, other := t.TempDir(), t.TempDir()
	cause := errors.New("stop")
	starts := []struct {
		name  string
		start func() (func() error, error)
	}{
		{"out.xlsx", func() (func() error, error) {
			writer, err := CreateFile("out.xlsx", Options{})
			if err != nil {
				return nil, err
			}
			return func() error { return writer.Abort(cause) }, nil
		}},
		{"out.csv", func() (func() error, error) {
			writer, err := CreateCSVFile("out.csv", CSVWriterOptions{})
			if err != nil {
				return nil, err
			}
			return func() error { return writer.Abort(cause) }, nil
		}},
		{"lazy.bin", func() (func() error, error) {
			file := NewLazyFile("lazy.bin")
			if _, err := file.Write([]byte("half")); err != nil {
				return nil, err
			}
			return func() error { return file.CloseWithError(cause) }, nil
		}},
	}
	for _, item := range starts {
		foreign := filepath.Join(other, item.name)
		if err := os.WriteFile(foreign, []byte("not ours"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Chdir(mine)
		abort, err := item.start()
		if err != nil {
			t.Fatal(err)
		}
		t.Chdir(other)
		if err := abort(); err != nil && !errors.Is(err, cause) {
			t.Fatal(err)
		}
		sameFileUnchanged(t, foreign, []byte("not ours"))
		if _, err := os.Stat(filepath.Join(mine, item.name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: the half file is still there: %v", item.name, err)
		}
	}
}
