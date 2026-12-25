package xlsx

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func encryptedSpec(rows int) xlsSpec {
	spec := xlsSpec{}
	for sheet := range 3 {
		var records [][]byte
		for _, id := range []uint16{0x0194, 0x0195, 0x00e1, 0x0196, 0x0138} {
			records = append(records, biffRecord(id, []byte{1, 2, 3, 4, 5, 6}))
		}
		for row := range rows {
			records = append(records, xNumber(row, 0, float64(sheet*1000+row), 0), xLabel(row, 1, strings.Repeat("x", row%40), 0))
		}
		spec.sheets = append(spec.sheets, xlsSheetSpec{name: fmt.Sprintf("S%d", sheet), records: records})
	}
	return spec
}

func sheetRows(t testing.TB, workbook *Workbook, sheet int) [][]Value {
	t.Helper()
	var rows [][]Value
	for row, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(sheet)}) {
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row.Values)
	}
	return rows
}

func TestEachKindOfRC4GivesTheRowsOfThePlainFile(t *testing.T) {
	for _, rows := range []int{3, 500} {
		spec := encryptedSpec(rows)
		plain := buildXls(spec, cfbOptions{})
		for name, kind := range xlsKinds {
			for _, options := range []cfbOptions{{}, {version: 4}, {reverseSectors: true}, {interleaveSectors: true}, {hasMinimum: true}} {
				built := buildEncryptedXls(t, spec, testPassword, kind, options)
				workbook, err := readerOf(built.file, WithPassword(testPassword))
				if err != nil {
					t.Fatalf("%s %+v: %v", name, options, err)
				}
				for _, sheet := range []int{2, 1, 0, 2} {
					if got := sheetRows(t, workbook, sheet); !reflect.DeepEqual(got, valuesOf(t, plain, sheet)) {
						t.Fatalf("%s %+v sheet %d: the rows differ", name, options, sheet)
					}
				}
				workbook.Close()
				openFailure(t, built.file, CodeWrongPassword, "wrong", WithPassword("pass"))
				openFailure(t, built.file, CodeEncrypted, "WithPassword")
			}
		}
	}
}

func TestTheFixedPasswordOpensBothRC4Kinds(t *testing.T) {
	for _, kind := range xlsKinds {
		built := buildEncryptedXls(t, oneCellSpec(), "VelvetSweatshop", kind, cfbOptions{})
		valuesOf(t, built.file, 0)
		valuesOf(t, built.file, 0, WithPassword("another"))
	}
}

func TestDecryptionInBlocksOfAnySize(t *testing.T) {
	for name, kind := range xlsKinds {
		built := buildEncryptedXls(t, encryptedSpec(300), "a", kind, cfbOptions{})
		pass, err := parseFilePass(built.filePass)
		if err != nil {
			t.Fatal(err)
		}
		keys, err := unlockXls(pass, "a")
		if err != nil {
			t.Fatal(err)
		}
		var starts []int
		for at := 0; at+4 <= len(built.plain); at += 4 + int(binary.LittleEndian.Uint16(built.plain[at+2:])) {
			starts = append(starts, at)
		}
		for _, from := range []int{0, starts[len(starts)/2], starts[len(starts)-3]} {
			for _, size := range []int{1, 7, 1023, 1024, 1025, 65536} {
				decryptor := newXlsDecryptor(xlsEncryption{keys: keys, from: int64(built.from)}, int64(from))
				got := slices.Clone(built.stream[from:])
				for at := 0; at < len(got); at += size {
					if err := decryptor.decrypt(got[at:min(len(got), at+size)]); err != nil {
						t.Fatal(err)
					}
				}
				if !bytes.Equal(got, built.plain[from:]) {
					t.Fatalf("%s: blocks of %d from %d differ", name, size, from)
				}
			}
		}
		keys.clear()
		_, err = keys.blockCipher(0)
		expectCode(t, err, CodeClosed, "closed")
	}
}

func TestEncryptedXlsLoopsAndClose(t *testing.T) {
	built := buildEncryptedXls(t, encryptedSpec(2000), "a", xlsKinds["CryptoAPI 128"], cfbOptions{hasMinimum: true})
	before := bytes.Clone(built.file)
	workbook, err := readerOf(built.file, WithPassword("a"))
	if err != nil {
		t.Fatal(err)
	}
	want := sheetRows(t, workbook, 1)
	done := make(chan bool)
	for range 4 {
		go func() {
			var rows [][]Value
			for row, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(1)}) {
				if err != nil {
					break
				}
				rows = append(rows, row.Values)
			}
			done <- reflect.DeepEqual(rows, want)
		}()
	}
	for range 4 {
		if !<-done {
			t.Error("two loops at the same time gave other rows")
		}
	}
	if !bytes.Equal(built.file, before) {
		t.Error("the buffer of the caller changed")
	}
	for range 4 {
		go func() {
			right := true
			index := 0
			for row, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(1)}) {
				if err != nil {
					var failure *ReadError
					right = errors.As(err, &failure) && failure.Code == CodeClosed
					break
				}
				right = right && reflect.DeepEqual(row.Values, want[index])
				index++
			}
			done <- right
		}()
	}
	workbook.Close()
	for range 4 {
		if !<-done {
			t.Error("Close gave wrong rows or another error")
		}
	}
}

func filePassFile(body []byte, extra ...[]byte) []byte {
	return buildXls(xlsSpec{filePass: body, extraGlobals: extra, sheets: []xlsSheetSpec{{name: "A"}}}, cfbOptions{})
}

func TestFilePassRecordsThatTheReaderRefuses(t *testing.T) {
	legacy, _ := filePassBody(t, "a", xlsKinds["RC4"])
	modern, _ := filePassBody(t, "a", xlsKinds["CryptoAPI 128"])
	password := WithPassword("a")
	refused := func(name string, body []byte, code ReadErrorCode) {
		t.Helper()
		workbook, err := readerOf(filePassFile(body), password)
		if err == nil {
			workbook.Close()
			t.Fatalf("%s: opened", name)
		}
		if got := readCode(t, err); got != code {
			t.Errorf("%s: got %s, want %s (%v)", name, got, code, err)
		}
	}
	for _, body := range [][]byte{legacy, modern} {
		for _, length := range []int{0, 1, 5, 6, 13, len(body) - 1} {
			refused(fmt.Sprintf("cut to %d", length), body[:length], CodeBadXLS)
		}
		refused("one byte more", append(slices.Clone(body), 0), CodeBadXLS)
	}
	changed := func(body []byte, at int, value uint32, size int) []byte {
		result := slices.Clone(body)
		copy(result[at:at+size], testLE32(value))
		return result
	}
	salt := 14 + int(binary.LittleEndian.Uint32(modern[10:]))
	refused("XOR", []byte{0, 0, 1, 1, 2, 2}, CodeUnsupported)
	refused("XOR with 7 bytes", make([]byte, 7), CodeBadXLS)
	refused("type 2", changed(legacy, 0, 2, 2), CodeBadXLS)
	refused("version 1.2", changed(legacy, 4, 2, 2), CodeUnsupported)
	refused("version 5.2", changed(modern, 2, 5, 2), CodeUnsupported)
	refused("header size 0", changed(modern, 10, 0, 4), CodeBadXLS)
	refused("header size huge", changed(modern, 10, 0xffffffff, 4), CodeBadXLS)
	refused("AES flag", changed(modern, 14, 0x24, 4), CodeUnsupported)
	refused("no CryptoAPI flag", changed(modern, 14, 0, 4), CodeUnsupported)
	refused("external flag", changed(modern, 14, 0x14, 4), CodeUnsupported)
	refused("AES algorithm", changed(modern, 22, 0x660e, 4), CodeUnsupported)
	refused("MD5 hash", changed(modern, 26, 0x8003, 4), CodeUnsupported)
	for _, bits := range []uint32{32, 41, 136, 0xffffffff} {
		refused(fmt.Sprintf("key of %d bits", bits), changed(modern, 30, bits, 4), CodeUnsupported)
	}
	refused("salt size 17", changed(modern, salt, 17, 4), CodeBadXLS)
	refused("hash size 19", changed(modern, salt+36, 19, 4), CodeBadXLS)
	refused("a key size of 0 means 40 bits", changed(modern, 30, 0, 4), CodeWrongPassword)
	openFailure(t, filePassFile(legacy, biffRecord(0x002f, legacy)), CodeBadXLS, "two FILEPASS", password)
}

func TestDamagedAndLimitedEncryptedXls(t *testing.T) {
	built := buildEncryptedXls(t, encryptedSpec(500), "a", xlsKinds["RC4"], cfbOptions{})
	damaged := slices.Clone(built.file)
	for index := len(damaged) - 3000; index < len(damaged); index++ {
		damaged[index] = 0x55
	}
	workbook, err := readerOf(damaged, WithPassword("a"))
	if err == nil {
		for _, sheet := range workbook.Sheets() {
			for _, failure := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(sheet.Index)}) {
				if failure != nil {
					err = failure
				}
			}
		}
		workbook.Close()
	}
	if err == nil {
		t.Fatal("a damaged stream gave no error")
	}
	readCode(t, err)
	_, err = readerOf(built.file, WithPassword("a"), WithMaxUncompressedBytes(int64(len(built.stream)-1)))
	if err == nil {
		workbook, _ = readerOf(built.file, WithPassword("a"), WithMaxUncompressedBytes(int64(len(built.stream)-1)))
		for _, sheet := range workbook.Sheets() {
			for _, failure := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(sheet.Index)}) {
				if failure != nil {
					err = failure
				}
			}
		}
		workbook.Close()
	}
	expectCode(t, err, CodeLimit, "")
}
