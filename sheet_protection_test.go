package xlsx

import (
	"bytes"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
	"unicode/utf16"
)

var (
	protectionElementPattern = regexp.MustCompile(`<sheetProtection [^>]*/>`)
	cellStylePattern         = regexp.MustCompile(`<c r="([A-Z]+[0-9]+)" s="([0-9]+)"`)
)

func writtenWorkbook(t testing.TB, options Options, fill func(*Writer) error) []byte {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	mustWrite(t, closeWriter(writer, err, fill))
	return output.Bytes()
}

func oneNumber(writer *Writer) error {
	return writer.WriteRows([]Row{{Cells: []Cell{{Value: Number(1)}}}})
}

func protectionElementOf(t testing.TB, data []byte, part string) string {
	t.Helper()
	return protectionElementPattern.FindString(tplFileTexts(t, data)[part])
}

func unlockedCells(t testing.TB, data []byte, part string) []string {
	t.Helper()
	files := tplFileTexts(t, data)
	_, formats, _ := strings.Cut(files["xl/styles.xml"], "<cellXfs ")
	formats, _, _ = strings.Cut(formats, "</cellXfs>")
	list := regexp.MustCompile(`<xf [^>]*?(?:/>|>.*?</xf>)`).FindAllString(formats, -1)
	var found []string
	for _, match := range cellStylePattern.FindAllStringSubmatch(files[part], -1) {
		index := 0
		for _, digit := range match[2] {
			index = index*10 + int(digit-'0')
		}
		if strings.Contains(list[index], `<protection locked="0"/>`) {
			found = append(found, match[1])
		}
	}
	return found
}

func sheetHashAfterEcma376(password string, salt []byte) string {
	data := slices.Clone(salt)
	for _, unit := range utf16.Encode([]rune(password)) {
		data = binary.LittleEndian.AppendUint16(data, unit)
	}
	sum := sha512.Sum512(data)
	for round := range 100000 {
		sum = sha512.Sum512(binary.LittleEndian.AppendUint32(slices.Clone(sum[:]), uint32(round)))
	}
	return base64.StdEncoding.EncodeToString(sum[:])
}

func TestTheSheetPasswordGivesTheHashOfEcma376AndANewSalt(t *testing.T) {
	password := "p\u00e4ss \u20ac \U0001F511"
	options := Options{Protection: &SheetProtection{Password: password}}
	pattern := regexp.MustCompile(`algorithmName="SHA-512" hashValue="([^"]+)" saltValue="([^"]+)" spinCount="100000" sheet="1"`)
	salts := map[string]bool{}
	for range 2 {
		element := protectionElementOf(t, writtenWorkbook(t, options, oneNumber), "xl/worksheets/sheet1.xml")
		found := pattern.FindStringSubmatch(element)
		if found == nil {
			t.Fatalf("got %s", element)
		}
		salt, err := base64.StdEncoding.DecodeString(found[2])
		mustWrite(t, err)
		if len(salt) != 16 || found[1] != sheetHashAfterEcma376(password, salt) {
			t.Fatalf("got %s", element)
		}
		salts[found[2]] = true
	}
	if len(salts) != 2 {
		t.Fatal("the salt is not new")
	}
}

func TestEachActionChangesItsOwnAttributeOnly(t *testing.T) {
	cases := []struct {
		protection SheetProtection
		attributes string
	}{
		{SheetProtection{}, ` objects="1" scenarios="1"`},
		{SheetProtection{AllowEditObjects: true}, ` scenarios="1"`},
		{SheetProtection{AllowEditScenarios: true}, ` objects="1"`},
		{SheetProtection{AllowFormatCells: true}, ` objects="1" scenarios="1" formatCells="0"`},
		{SheetProtection{AllowFormatColumns: true}, ` objects="1" scenarios="1" formatColumns="0"`},
		{SheetProtection{AllowFormatRows: true}, ` objects="1" scenarios="1" formatRows="0"`},
		{SheetProtection{AllowInsertColumns: true}, ` objects="1" scenarios="1" insertColumns="0"`},
		{SheetProtection{AllowInsertRows: true}, ` objects="1" scenarios="1" insertRows="0"`},
		{SheetProtection{AllowInsertHyperlinks: true}, ` objects="1" scenarios="1" insertHyperlinks="0"`},
		{SheetProtection{AllowDeleteColumns: true}, ` objects="1" scenarios="1" deleteColumns="0"`},
		{SheetProtection{AllowDeleteRows: true}, ` objects="1" scenarios="1" deleteRows="0"`},
		{SheetProtection{DenySelectLockedCells: true}, ` objects="1" scenarios="1" selectLockedCells="1"`},
		{SheetProtection{AllowSort: true}, ` objects="1" scenarios="1" sort="0"`},
		{SheetProtection{AllowAutoFilter: true}, ` objects="1" scenarios="1" autoFilter="0"`},
		{SheetProtection{AllowPivotTables: true}, ` objects="1" scenarios="1" pivotTables="0"`},
		{SheetProtection{DenySelectUnlockedCells: true}, ` objects="1" scenarios="1" selectUnlockedCells="1"`},
	}
	for _, testCase := range cases {
		data := writtenWorkbook(t, Options{Protection: &testCase.protection}, oneNumber)
		want := `<sheetProtection sheet="1"` + testCase.attributes + "/>"
		if got := protectionElementOf(t, data, "xl/worksheets/sheet1.xml"); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestABadSheetPasswordIsAnErrorBeforeTheOutput(t *testing.T) {
	bad := map[string]string{
		"\xff":                            "xlsx: Protection.Password must be valid UTF-8 text",
		strings.Repeat("x", 256):          "xlsx: Protection.Password must be a string of 1 to 255 UTF-16 units",
		strings.Repeat("\U0001F511", 128): "xlsx: Protection.Password must be a string of 1 to 255 UTF-16 units",
	}
	for password, message := range bad {
		options := Options{Protection: &SheetProtection{Password: password}}
		var output bytes.Buffer
		if _, err := NewWriter(&output, options); err == nil || err.Error() != message || output.Len() != 0 {
			t.Errorf("got %v and %d bytes, want %s", err, output.Len(), message)
		}
		old := filepath.Join(t.TempDir(), "old.xlsx")
		mustWrite(t, os.WriteFile(old, []byte("old"), 0o600))
		if _, err := CreateFile(old, options); err == nil {
			t.Error("CreateFile took a bad password")
		}
		_, csvErr := CSVFileToXlsxFile(os.DevNull, old, CSVToXlsxOptions{Writer: options})
		if csvErr == nil {
			t.Error("CSVToXlsxFile took a bad password")
		}
		if content, err := os.ReadFile(old); err != nil || string(content) != "old" {
			t.Errorf("the old file changed: %q %v", content, err)
		}
		writer, err := NewWriter(io.Discard, Options{})
		mustWrite(t, err)
		if err := writer.AddSheet("next", WithProtection(SheetProtection{Password: password})); err == nil || err.Error() != message {
			t.Errorf("AddSheet gave %v", err)
		}
	}
	for _, password := range []string{strings.Repeat("x", 255), strings.Repeat("\U0001F511", 127), "VelvetSweatshop"} {
		writtenWorkbook(t, Options{Protection: &SheetProtection{Password: password}}, oneNumber)
	}
}

func TestOneDerivationServesTheSheetsWithOnePassword(t *testing.T) {
	random := &fixedRandom{}
	writtenWorkbook(t, Options{random: random}, func(writer *Writer) error {
		for index, password := range []string{"one", "one", "", "one", "two", "two", "one"} {
			name := "s" + strings.Repeat("x", index+1)
			if err := writer.AddSheet(name, WithProtection(SheetProtection{Password: password})); err != nil {
				return err
			}
		}
		return nil
	})
	if random.position != 3*protectionSaltBytes {
		t.Fatalf("%d random bytes, want 3 salts", random.position)
	}
}

func TestAFailedRandomSourceFailsTheWriter(t *testing.T) {
	failure := errors.New("no random")
	writer, err := NewWriter(io.Discard, Options{Protection: &SheetProtection{Password: "x"}, random: iotest.ErrReader(failure)})
	mustWrite(t, err)
	if err := oneNumber(writer); !errors.Is(err, failure) {
		t.Fatalf("got %v", err)
	}
}

func TestALaterChangeOfTheOptionsHasNoEffect(t *testing.T) {
	protection := &SheetProtection{AllowSort: true}
	data := writtenWorkbook(t, Options{Protection: protection}, func(writer *Writer) error {
		protection.AllowSort = false
		given := SheetProtection{AllowSort: true}
		option := WithProtection(given)
		given.AllowSort = false
		return errors.Join(oneNumber(writer), writer.AddSheet("two", option))
	})
	for _, part := range []string{"xl/worksheets/sheet1.xml", "xl/worksheets/sheet2.xml"} {
		if got := protectionElementOf(t, data, part); !strings.Contains(got, `sort="0"`) {
			t.Errorf("%s: got %s", part, got)
		}
	}
}

func TestDataLockedIsReadInPiecesAndOnlyOnAProtectedSheet(t *testing.T) {
	table := `<table><tr data-locked="false"><td>a</td><td data-locked="true">b</td></tr><tr><td data-locked=" False ">c</td><td>d</td></tr></table>`
	protected := Options{Protection: &SheetProtection{}}
	want := []string{"A1", "A2"}
	fills := map[string]func(*Writer) error{
		"chunk":  func(writer *Writer) error { return writer.WriteChunk(table) },
		"header": func(writer *Writer) error { return writer.WriteHeader(table) },
		"reader": func(writer *Writer) error { return writer.WriteHTML(iotest.OneByteReader(strings.NewReader(table))) },
	}
	for name, fill := range fills {
		if got := unlockedCells(t, writtenWorkbook(t, protected, fill), "xl/worksheets/sheet1.xml"); !slices.Equal(got, want) {
			t.Errorf("%s: unlocked %v", name, got)
		}
		open := writtenWorkbook(t, Options{}, fill)
		if strings.Contains(tplFileTexts(t, open)["xl/styles.xml"], "protection") {
			t.Errorf("%s: a sheet without protection has an unlocked style", name)
		}
	}
	converted := writtenStreamBytes(t, func(output io.Writer) error { return Convert(output, table, protected) })
	if got := unlockedCells(t, converted, "xl/worksheets/sheet1.xml"); !slices.Equal(got, want) {
		t.Errorf("Convert: unlocked %v", got)
	}
}

func TestANumberFormatAndADateKeepTheUnlockedStyle(t *testing.T) {
	data := writtenWorkbook(t, Options{Protection: &SheetProtection{}, DetectNumbers: true, Location: time.UTC}, func(writer *Writer) error {
		open := Style{Locked: LockOff}
		return writer.WriteRows([]Row{{Cells: []Cell{
			{Value: Date(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Style: open},
			{Value: Text("12%"), Style: open},
			{Value: Number(2), Style: Style{Locked: LockOff, NumberFormat: "0.00"}},
			{Value: Number(3)},
		}}})
	})
	if got := unlockedCells(t, data, "xl/worksheets/sheet1.xml"); !slices.Equal(got, []string{"A1", "B1", "C1"}) {
		t.Fatalf("unlocked %v", got)
	}
}

func TestAColumnLockOutsideTheValuesIsAnError(t *testing.T) {
	_, err := NewWriter(io.Discard, Options{Columns: []Column{{Locked: 3}}})
	if err == nil || err.Error() != "xlsx: column 1: locked must be LockDefault, LockOn or LockOff" {
		t.Fatalf("got %v", err)
	}
}

func TestUnlockedStylesCountToTheStyleLimit(t *testing.T) {
	registry := newStyleRegistry()
	var last int
	for index := 0; registry.cellFormats.size() < maxCellStyles; index++ {
		var err error
		last, err = registry.indexOf(Style{BackgroundColor: fmt.Sprintf("%06X", index)})
		mustWrite(t, err)
	}
	if _, err := registry.unlockedIndexOf(last); err == nil || !strings.Contains(err.Error(), "different cell styles") {
		t.Fatalf("got %v", err)
	}
}

func TestAFileCanHaveAPasswordToOpenAndAPasswordOfTheSheet(t *testing.T) {
	data := writtenWorkbook(t, Options{Password: "open", Protection: &SheetProtection{Password: "edit"}, Columns: []Column{{Locked: LockOff}}}, oneNumber)
	plain := decryptWritten(t, data, "open").plain
	element := protectionElementOf(t, plain, "xl/worksheets/sheet1.xml")
	found := regexp.MustCompile(`hashValue="([^"]+)" saltValue="([^"]+)"`).FindStringSubmatch(element)
	salt, err := base64.StdEncoding.DecodeString(found[2])
	mustWrite(t, err)
	if found[1] != sheetHashAfterEcma376("edit", salt) {
		t.Fatalf("got %s", element)
	}
	if got := unlockedCells(t, plain, "xl/worksheets/sheet1.xml"); !slices.Equal(got, []string{"A1"}) {
		t.Fatalf("unlocked %v", got)
	}
}

func TestEachSheetOfTheOverflowHasTheProtection(t *testing.T) {
	random := &fixedRandom{}
	var output bytes.Buffer
	result, err := CSVToXlsx(strings.NewReader("a\n1\n2\n3\n4\n5\n"), &output, CSVToXlsxOptions{
		Writer:        Options{Protection: &SheetProtection{Password: "edit"}, MaxRows: 3, random: random},
		SheetOverflow: OverflowNewSheet,
	})
	mustWrite(t, err)
	if len(result.Sheets) != 3 || random.position != protectionSaltBytes {
		t.Fatalf("%d sheets and %d random bytes", len(result.Sheets), random.position)
	}
	first := protectionElementOf(t, output.Bytes(), "xl/worksheets/sheet1.xml")
	if first == "" || protectionElementOf(t, output.Bytes(), "xl/worksheets/sheet3.xml") != first {
		t.Fatal("a sheet has a different element")
	}
}

func TestAFilledTemplateKeepsItsProtectionAndTheUnlockedStyles(t *testing.T) {
	source := writtenWorkbook(t, Options{SheetName: "Data", Protection: &SheetProtection{Password: "edit", AllowSort: true}}, func(writer *Writer) error {
		open := Style{Locked: LockOff}
		return writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("{{item}}"), Style: open}, {Value: Text("{{date}}"), Style: open}, {Value: Text("x")}}}})
	})
	var output bytes.Buffer
	writer, err := openedTemplate(t, source).NewWriter(&output, TemplateWriterOptions{Location: time.UTC})
	mustWrite(t, err)
	moment := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mustWrite(t, writer.WriteObjects([]map[string]any{{"item": "a", "date": moment}, {"item": "b", "date": moment}}))
	_, err = writer.Close()
	mustWrite(t, err)
	part := "xl/worksheets/sheet1.xml"
	if got, want := protectionElementOf(t, output.Bytes(), part), protectionElementOf(t, source, part); got != want || want == "" {
		t.Fatalf("got %s, want %s", got, want)
	}
	if got := unlockedCells(t, output.Bytes(), part); !slices.Equal(got, []string{"A1", "B1", "A2", "B2"}) {
		t.Fatalf("unlocked %v", got)
	}
}

func TestProtectedRangesMoveWithTheInsertedRows(t *testing.T) {
	source := tplWorkbookOf(t, []tplSheetSpec{{
		name: "Data",
		rows: `<row r="2"><c r="A2" t="inlineStr"><is><t>{{a}}</t></is></c></row><row r="3">` + tplNum("A3", 1) + `</row>`,
		tail: `<protectedRanges><protectedRange sqref="A3" name="below"/><protectedRange sqref="A2" name="area"/></protectedRanges>`,
	}}, tplWorkbookOptions{})
	filled := tplAreaRun(t, source, nil, TemplateOptions{Area: CellArea("Data", "A2")}, func(writer *TemplateWriter) {
		mustWrite(t, writer.WriteObjects([]map[string]any{{"a": 1}, {"a": 2}, {"a": 3}, {"a": 4}}))
	})
	got := regexp.MustCompile(`<protectedRange [^>]*>`).FindAllString(filled.files["xl/worksheets/sheet1.xml"], -1)
	want := []string{`<protectedRange sqref="A6" name="below"/>`, `<protectedRange sqref="A2:A5" name="area"/>`}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}
