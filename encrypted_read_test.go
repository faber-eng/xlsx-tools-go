package xlsx

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const testPassword = "p\u00e4ss \u20ac"

func readerOf(data []byte, options ...OpenOption) (*Workbook, error) {
	return OpenWorkbookReader(bytes.NewReader(data), int64(len(data)), options...)
}

func valuesOf(t testing.TB, data []byte, sheet int, options ...OpenOption) [][]Value {
	t.Helper()
	workbook, err := readerOf(data, options...)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	var rows [][]Value
	for row, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(sheet)}) {
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row.Values)
	}
	return rows
}

func expectCode(t testing.TB, err error, code ReadErrorCode, message string) {
	t.Helper()
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != code || !strings.Contains(failure.Message, message) {
		t.Fatalf("got %v, want %s containing %q", err, code, message)
	}
}

func openFailure(t testing.TB, data []byte, code ReadErrorCode, message string, options ...OpenOption) {
	t.Helper()
	workbook, err := readerOf(data, options...)
	if err == nil {
		workbook.Close()
		t.Fatalf("the file opened, want %s", code)
	}
	expectCode(t, err, code, message)
}

func manyValues(count int) [][]Value {
	rows := make([][]Value, count)
	for index := range rows {
		rows[index] = []Value{Int(int64(index)), Text(strings.Repeat("cell text ", 6) + hex.EncodeToString(testRandom(12)))}
	}
	return rows
}

type passwordCase struct {
	File     string          `json:"file"`
	Password string          `json:"password"`
	Result   json.RawMessage `json:"result"`
}

func TestPasswordConformance(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "read", "password", "expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []passwordCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, expected := range cases {
		var options []OpenOption
		if expected.Password != "" {
			options = append(options, WithPassword(expected.Password))
		}
		var want any
		if err := json.Unmarshal(expected.Result, &want); err != nil {
			t.Fatal(err)
		}
		actual := normalizeJSON(t, passwordResult(t, filepath.Join("testdata", "read", filepath.FromSlash(expected.File)), options))
		if message, found := want.(map[string]any)["message"].(string); found {
			want.(map[string]any)["message"] = strings.Replace(message, `the option "password"`, "the option WithPassword", 1)
		}
		if !reflect.DeepEqual(actual, want) {
			t.Errorf("%s with %q: got %v, want %v", expected.File, expected.Password, actual, want)
		}
	}
}

func passwordResult(t *testing.T, path string, options []OpenOption) map[string]any {
	t.Helper()
	workbook, err := OpenWorkbook(path, options...)
	if err != nil {
		var failure *ReadError
		if !errors.As(err, &failure) {
			t.Fatal(err)
		}
		return map[string]any{"code": failure.Code, "message": failure.Message}
	}
	defer workbook.Close()
	sheets := []any{}
	for _, sheet := range workbook.Sheets() {
		rows := []any{}
		for row, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(sheet.Index), Location: time.UTC}) {
			if err != nil {
				t.Fatal(err)
			}
			values := []any{}
			for _, value := range row.Values {
				values = append(values, encodeConformanceValue(value))
			}
			rows = append(rows, map[string]any{"number": row.Number, "values": values})
		}
		sheets = append(sheets, map[string]any{"name": sheet.Name, "state": sheet.State, "rows": rows})
	}
	return map[string]any{"format": workbook.Format(), "sheets": sheets}
}

func TestAgileFilesOpenWithEachHashAndKeySize(t *testing.T) {
	plain := buildXlsxBytes(t, Options{}, manyValues(3000))
	want := valuesOf(t, plain, 0)
	for _, options := range []agileBuild{{hash: "SHA1", keyBits: 128}, {hash: "SHA-256", keyBits: 192}, {hash: "SHA384", keyBits: 256}, {hash: "SHA512", keyBits: 256, saltSize: 64}, {saltSize: 1}} {
		for _, version := range []int{3, 4} {
			file := encryptedFile(buildAgile(t, testPassword, plain, options), cfbOptions{version: version})
			if !reflect.DeepEqual(valuesOf(t, file, 0, WithPassword(testPassword)), want) {
				t.Fatalf("%+v version %d: the rows differ", options, version)
			}
		}
	}
}

func TestStandardFilesOpenWithEachKeySize(t *testing.T) {
	plain := buildXlsxBytes(t, Options{}, manyValues(3000))
	want := valuesOf(t, plain, 0)
	for _, keyBits := range []int{128, 192, 256} {
		file := encryptedFile(buildStandard(t, testPassword, plain, keyBits), cfbOptions{})
		if !reflect.DeepEqual(valuesOf(t, file, 0, WithPassword(testPassword)), want) {
			t.Fatalf("%d bits: the rows differ", keyBits)
		}
		openFailure(t, file, CodeWrongPassword, "The password is wrong.", WithPassword("other"))
		openFailure(t, file, CodeEncrypted, "WithPassword")
	}
}

func TestEncryptedSourceReadsAnyRange(t *testing.T) {
	plain := testRandom(5*encryptedBlockBytes + 1234)
	builds := map[string]encryptedStreams{"agile": buildAgile(t, "a", plain, agileBuild{}), "standard": buildStandard(t, "a", plain, 128)}
	for name, build := range builds {
		for _, options := range []cfbOptions{{}, {reverseSectors: true}, {interleaveSectors: true}, {version: 4, reverseSectors: true}} {
			data := encryptedFile(build, options)
			file, err := openCompoundFile(bytes.NewReader(data), int64(len(data)), nil)
			if err != nil {
				t.Fatal(err)
			}
			source, err := openEncryptedSource(file, "a")
			if err != nil {
				t.Fatalf("%s %+v: %v", name, options, err)
			}
			for _, offset := range []int{0, 1, 15, 16, 4095, 4096, 65535, 65536, 65537, 131000, 262143, len(plain) - 1, len(plain), len(plain) + 5} {
				for _, length := range []int{0, 1, 17, 4096, 4097, 70000, len(plain)} {
					target := make([]byte, length)
					count, err := source.ReadAt(target, int64(offset))
					want := max(min(length, len(plain)-offset), 0)
					if count != want || (count < length) != (err == io.EOF) || count > 0 && !bytes.Equal(target[:count], plain[offset:offset+count]) {
						t.Fatalf("%s %+v: ReadAt(%d, %d) = %d, %v", name, options, length, offset, count, err)
					}
				}
			}
			source.close()
			_, err = source.ReadAt(make([]byte, 1), 0)
			expectCode(t, err, CodeClosed, "closed")
		}
	}
}

func TestEncryptedPackageSizesNearTheMiniStreamCutoff(t *testing.T) {
	for _, size := range []int{4095, 4096, 4097} {
		plain := testRandom(3000)
		build := buildAgile(t, "a", plain, agileBuild{streamBytes: size})
		data := encryptedFile(build, cfbOptions{})
		file, err := openCompoundFile(bytes.NewReader(data), int64(len(data)), nil)
		if err != nil {
			t.Fatal(err)
		}
		source, err := openEncryptedSource(file, "a")
		if err != nil {
			t.Fatalf("%d: %v", size, err)
		}
		got := make([]byte, len(plain))
		if _, err := source.ReadAt(got, 0); err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("%d: %v", size, err)
		}
		build.pkg[len(build.pkg)-1] ^= 1
		openFailure(t, encryptedFile(build, cfbOptions{}), CodeBadZip, "damaged", WithPassword("a"))
	}
}

func TestOneChangedByteGivesNoRows(t *testing.T) {
	build := buildAgile(t, "a", buildXlsxBytes(t, Options{}, manyValues(4000)), agileBuild{})
	length := len(build.pkg)
	for _, offset := range []int{0, 7, 8, 9, 4103, 4104, 65543, 65544, length / 2, length - 17, length - 1} {
		build.pkg[offset] ^= 1
		openFailure(t, encryptedFile(build, cfbOptions{}), CodeBadZip, "damaged", WithPassword("a"))
		build.pkg[offset] ^= 1
	}
	short := encryptedStreams{info: build.info, pkg: build.pkg[:length-16]}
	openFailure(t, encryptedFile(short, cfbOptions{}), CodeBadZip, "damaged", WithPassword("a"))
	for _, name := range []string{`encryptedHmacKey="`, `encryptedHmacValue="`, `encryptedKeyValue="`} {
		info := bytes.Clone(build.info)
		at := bytes.Index(info, []byte(name)) + len(name)
		info[at] = map[bool]byte{true: 'B', false: 'A'}[info[at] == 'A']
		openFailure(t, encryptedFile(encryptedStreams{info: info, pkg: build.pkg}, cfbOptions{}), CodeBadZip, "damaged", WithPassword("a"))
	}
}

func TestDamagedEncryptedContainers(t *testing.T) {
	build := buildAgile(t, "a", buildXlsxBytes(t, Options{}, manyValues(2000)), agileBuild{})
	data := encryptedFile(build, cfbOptions{})
	workbook, err := readerOf(data[:len(data)-5000], WithPassword("a"))
	if err == nil {
		workbook.Close()
		t.Fatal("a cut file opened")
	}
	readCode(t, err)
	for _, name := range []string{"EncryptionInfo", "EncryptedPackage"} {
		openFailure(t, buildCfb([]cfbStreamSpec{{name: name, data: build.pkg}}, cfbOptions{}), CodeBadZip, "damaged", WithPassword("a"))
	}
	huge := encryptedStreams{info: make([]byte, maxEncryptionInfoBytes+1), pkg: build.pkg}
	openFailure(t, encryptedFile(huge, cfbOptions{}), CodeLimit, "65536", WithPassword("a"))
	empty := encryptedStreams{info: build.info, pkg: nil}
	openFailure(t, encryptedFile(empty, cfbOptions{}), CodeBadZip, "damaged", WithPassword("a"))
	for _, size := range []uint64{0, 21, uint64(len(build.pkg)), 1 << 63, ^uint64(0)} {
		changed := buildAgile(t, "a", testRandom(100), agileBuild{})
		binary.LittleEndian.PutUint64(changed.pkg, size)
		openFailure(t, encryptedFile(changed, cfbOptions{}), CodeBadZip, "damaged", WithPassword("a"))
		standard := buildStandard(t, "a", testRandom(100), 128)
		binary.LittleEndian.PutUint64(standard.pkg, size+200*uint64(min(size, 1)))
		openFailure(t, encryptedFile(standard, cfbOptions{}), CodeBadZip, "", WithPassword("a"))
	}
}

func TestChangedFileAfterOpenGivesNoChangedRows(t *testing.T) {
	plain := buildXlsxBytes(t, Options{}, manyValues(6000))
	data := encryptedBytes(t, plain, "a")
	want := valuesOf(t, plain, 0)
	for _, at := range []int{2000, len(data) / 4, len(data) / 2, len(data) - 3000} {
		source := bytes.Clone(data)
		workbook, err := OpenWorkbookReader(bytes.NewReader(source), int64(len(source)), WithPassword("a"))
		if err != nil {
			t.Fatal(err)
		}
		source[at] ^= 1
		index := 0
		for row, err := range workbook.Rows(ReadOptions{}) {
			if err != nil {
				readCode(t, err)
				break
			}
			if !reflect.DeepEqual(row.Values, want[index]) {
				t.Fatalf("offset %d: row %d changed", at, row.Number)
			}
			index++
		}
		workbook.Close()
	}
}

func TestEncryptedLoopsAtTheSameTimeAndClose(t *testing.T) {
	plain := buildXlsxBytes(t, Options{}, manyValues(5000))
	want := len(valuesOf(t, plain, 0))
	path := temporaryXLSX(t, encryptedBytes(t, plain, "a"))
	workbook, err := OpenWorkbook(path, WithPassword("a"))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan int)
	for range 4 {
		go func() {
			count := 0
			for _, err := range workbook.Rows(ReadOptions{}) {
				if err != nil {
					break
				}
				count++
			}
			done <- count
		}()
	}
	for range 4 {
		if count := <-done; count != want {
			t.Errorf("a loop read %d rows, want %d", count, want)
		}
	}
	for range 4 {
		go func() {
			var failure error
			for _, err := range workbook.Rows(ReadOptions{}) {
				if err != nil {
					failure = err
				}
			}
			var read *ReadError
			if failure != nil && (!errors.As(failure, &read) || read.Code != CodeClosed) {
				t.Errorf("after Close: %v", failure)
			}
			done <- 0
		}()
	}
	if err := workbook.Close(); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		<-done
	}
	for _, err := range workbook.Rows(ReadOptions{}) {
		expectCode(t, err, CodeClosed, "closed")
	}
}

func TestEncryptedReadWritesNoTemporaryPlainBytes(t *testing.T) {
	plain := buildXlsxBytes(t, Options{}, manyValues(2000))
	data := encryptedBytes(t, plain, "a")
	directory := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, directory)
	}
	workbook, err := OpenWorkbookStream(bytes.NewReader(data), WithPassword("a"))
	if err != nil {
		t.Fatal(err)
	}
	for range workbook.Rows(ReadOptions{}) {
		break
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		content, err := os.ReadFile(filepath.Join(directory, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(content, data) {
			t.Errorf("the temporary file %s does not hold the encrypted source", entry.Name())
		}
	}
	workbook.Close()
	if entries, _ = os.ReadDir(directory); len(entries) != 0 {
		t.Errorf("%d temporary files stay after Close", len(entries))
	}
	t.Setenv("TMPDIR", filepath.Join(directory, "absent"))
	t.Setenv("TMP", filepath.Join(directory, "absent"))
	t.Setenv("TEMP", filepath.Join(directory, "absent"))
	valuesOf(t, data, 0, WithPassword("a"))
}

type untouchedSource struct{ reads int }

func (s *untouchedSource) ReadAt(_ []byte, _ int64) (int, error) {
	s.reads++
	return 0, io.EOF
}

func (s *untouchedSource) Read(_ []byte) (int, error) {
	s.reads++
	return 0, io.EOF
}

func TestInvalidPasswordsFailBeforeTheSourceIsRead(t *testing.T) {
	secret := strings.Repeat("s3cret", 43)
	for _, password := range []string{"", secret, "s3cret\xff", strings.Repeat("\U0001F600", 128)} {
		source := &untouchedSource{}
		_, fromReader := OpenWorkbookReader(source, 100, WithPassword(password))
		_, fromStream := OpenWorkbookStream(source, WithPassword(password))
		_, fromTemplate := OpenTemplateStream(source, TemplateOptions{}, WithPassword(password))
		_, fromPath := OpenWorkbook(filepath.Join(t.TempDir(), "absent"), WithPassword(password))
		for _, err := range []error{fromReader, fromStream, fromTemplate, fromPath} {
			if err == nil || !strings.Contains(err.Error(), "Password must be") || strings.Contains(err.Error(), "s3cret") {
				t.Fatalf("%q: %v", password, err)
			}
		}
		if source.reads != 0 {
			t.Fatalf("%q: the source was read", password)
		}
	}
	longest := strings.Repeat("\u00e4", 255)
	plain := buildXlsxBytes(t, Options{}, [][]Value{{Int(1)}})
	valuesOf(t, encryptedBytes(t, plain, longest), 0, WithPassword(longest))
	valuesOf(t, plain, 0, WithPassword("not needed"))
}

func TestTheFixedPasswordOpensOnlyBelowTheSpinLimit(t *testing.T) {
	plain := buildXlsxBytes(t, Options{}, [][]Value{{Int(1)}})
	low := encryptedBytes(t, plain, "VelvetSweatshop")
	valuesOf(t, low, 0)
	valuesOf(t, low, 0, WithPassword("another"))
	high := encryptedFile(buildAgile(t, "VelvetSweatshop", plain, agileBuild{hash: "SHA1", spinCount: maxFixedPasswordSpin + 1}), cfbOptions{})
	openFailure(t, high, CodeEncrypted, "WithPassword")
	openFailure(t, high, CodeWrongPassword, "wrong", WithPassword("another"))
	valuesOf(t, high, 0, WithPassword("VelvetSweatshop"))
}

func TestContentOfAnEncryptedFile(t *testing.T) {
	plain := buildXlsxBytes(t, Options{}, manyValues(100))
	password := WithPassword("a")
	openFailure(t, encryptedBytes(t, encryptedBytes(t, plain, "a"), "a"), CodeNotZip, "", password)
	openFailure(t, encryptedBytes(t, []byte(strings.Repeat("a,b\n", 100)), "a"), CodeNotZip, "", password)
	ods := buildTestODS(t, `<table:table table:name="A"/>`, odsFile{})
	openFailure(t, encryptedBytes(t, ods, "a"), CodeUnsupported, "holds an .ods file", password)
	data := encryptedBytes(t, plain, "a")
	openFailure(t, data, CodeLimit, "", password, WithMaxUncompressedBytes(100))
	openFailure(t, data, CodeLimit, "", password, WithMaxSourceBytes(100))
	workbook, err := readerOf(data, password)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	if workbook.Format() != "xlsx" {
		t.Errorf("the format is %s", workbook.Format())
	}
}

func filledBytes(t testing.TB, template *Template) []byte {
	t.Helper()
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteObjects([]map[string]any{{"date": "today", "item": "one", "qty": 2}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func TestTemplatesWithAPassword(t *testing.T) {
	plain := tplSimpleTemplate(t)
	open := func(data []byte, options ...OpenOption) (*Template, error) {
		return OpenTemplateReader(bytes.NewReader(data), int64(len(data)), TemplateOptions{}, options...)
	}
	template, err := open(plain)
	if err != nil {
		t.Fatal(err)
	}
	want := valuesOf(t, filledBytes(t, template), 0)
	template.Close()
	data := encryptedBytes(t, plain, "a")
	for _, file := range [][]byte{data, encryptedFile(buildStandard(t, "a", plain, 128), cfbOptions{})} {
		template, err = open(file, WithPassword("a"))
		if err != nil {
			t.Fatal(err)
		}
		if template.limits.password != "" {
			t.Error("the template keeps the password")
		}
		for range 2 {
			if got := valuesOf(t, filledBytes(t, template), 0); !reflect.DeepEqual(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
		template.Close()
		_, err = template.NewWriter(io.Discard, TemplateWriterOptions{})
		if err == nil {
			t.Error("a closed template filled")
		}
	}
	for _, check := range []struct {
		data    []byte
		code    ReadErrorCode
		options []OpenOption
	}{
		{data, CodeEncrypted, nil},
		{data, CodeWrongPassword, []OpenOption{WithPassword("b")}},
		{data, CodeLimit, []OpenOption{WithPassword("a"), WithMaxSourceBytes(100)}},
		{data, CodeLimit, []OpenOption{WithPassword("a"), WithMaxUncompressedBytes(100)}},
		{encryptedBytes(t, data, "a"), CodeNotZip, []OpenOption{WithPassword("a")}},
		{simpleXls([][]byte{xLabel(0, 0, "cell", 0)}, xlsSpec{}), CodeUnsupported, []OpenOption{WithPassword("a")}},
	} {
		template, err := open(check.data, check.options...)
		if err == nil {
			template.Close()
			t.Fatalf("opened, want %s", check.code)
		}
		expectCode(t, err, check.code, "")
	}
}

func TestEncryptedConversions(t *testing.T) {
	plain := buildXlsxBytes(t, Options{}, manyValues(50))
	data := encryptedBytes(t, plain, "s3cret")
	var want, got bytes.Buffer
	if _, err := XlsxToCSV(bytes.NewReader(plain), &want, XlsxToCSVOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := XlsxToCSV(bytes.NewReader(data), &got, XlsxToCSVOptions{Open: []OpenOption{WithPassword("s3cret")}}); err != nil {
		t.Fatal(err)
	}
	if want.String() != got.String() {
		t.Error("the CSV differs")
	}
	got.Reset()
	if _, err := XlsxToJSON(bytes.NewReader(data), &got, XlsxToJSONOptions{Open: []OpenOption{WithPassword("s3cret")}}); err != nil || got.Len() == 0 {
		t.Fatal(err)
	}
	_, err := XlsxToCSV(bytes.NewReader(data), io.Discard, XlsxToCSVOptions{Open: []OpenOption{WithPassword("s3cre7")}})
	expectCode(t, err, CodeWrongPassword, "wrong")
	if strings.Contains(err.Error(), "s3cre") {
		t.Errorf("the error shows the password: %v", err)
	}
	xls := buildEncryptedXls(t, oneCellSpec(), "s3cret", xlsKinds["RC4"], cfbOptions{})
	got.Reset()
	if _, err := XlsToXlsx(bytes.NewReader(xls.file), &got, XlsToXlsxOptions{Open: []OpenOption{WithPassword("s3cret")}}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(valuesOf(t, got.Bytes(), 0), valuesOf(t, simpleXls([][]byte{xLabel(0, 0, "cell", 0)}, xlsSpec{}), 0)) {
		t.Error("the converted rows differ")
	}
}

func TestEncryptedZipEntriesAndODSFilesSayThatNoPasswordOpensThem(t *testing.T) {
	workbook, err := OpenWorkbook(filepath.Join("testdata", "read", "files", "bad-encrypted-entry.xlsx"), WithPassword("a"))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	for _, err := range workbook.Rows(ReadOptions{}) {
		expectCode(t, err, CodeEncrypted, "with or without a password")
	}
	_, err = OpenWorkbook(filepath.Join("testdata", "read", "ods", "files", "error-encrypted.ods"), WithPassword("a"))
	expectCode(t, err, CodeEncrypted, "with or without a password")
}

func oneCellSpec() xlsSpec {
	return xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: [][]byte{xLabel(0, 0, "cell", 0)}}}}
}

func TestNoErrorOfAnEncryptedFileShowsThePassword(t *testing.T) {
	const password = "Zq9hidden"
	data := encryptedBytes(t, buildXlsxBytes(t, Options{}, manyValues(4000)), password)
	damaged := bytes.Clone(data)
	damaged[len(damaged)/2] ^= 1
	for _, check := range []struct {
		data     []byte
		password string
	}{{data, password + "x"}, {damaged, password}, {data[:len(data)/2], password}} {
		book, err := readerOf(check.data, WithPassword(check.password))
		if err == nil {
			book.Close()
			t.Fatal("the file opened")
		}
		for _, shown := range []string{err.Error(), fmt.Sprintf("%+v %#v", err, err)} {
			if strings.Contains(shown, "Zq9") {
				t.Fatalf("the error shows the password: %s", shown)
			}
		}
	}
}
