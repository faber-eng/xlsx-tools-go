package xlsx

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type rawSpec struct {
	name           string
	data           []byte
	method         uint16
	flags          uint16
	crc            *uint32
	size           *uint32
	compressedSize *uint32
	headerOffset   *uint32
	zip64Offset    bool
	localExtra     int
	descriptor     bool
}

func uint32Pointer(value uint32) *uint32 { return &value }

func (s rawSpec) payload() []byte {
	if s.data == nil {
		return []byte("hello")
	}
	return s.data
}

func (s rawSpec) crcValue() uint32 {
	if s.crc != nil {
		return *s.crc
	}
	return crc32.ChecksumIEEE(s.payload())
}

func (s rawSpec) compressedValue() uint32 {
	if s.compressedSize != nil {
		return *s.compressedSize
	}
	return uint32(len(s.payload()))
}

func (s rawSpec) sizeValue() uint32 {
	if s.size != nil {
		return *s.size
	}
	return uint32(len(s.payload()))
}

func rawLocalBytes(spec rawSpec) []byte {
	data := spec.payload()
	name := []byte(spec.name)
	local := make([]byte, 30)
	binary.LittleEndian.PutUint32(local[0:], localSignature)
	binary.LittleEndian.PutUint16(local[4:], 20)
	binary.LittleEndian.PutUint16(local[6:], spec.flags)
	binary.LittleEndian.PutUint16(local[8:], spec.method)
	if !spec.descriptor {
		binary.LittleEndian.PutUint32(local[14:], spec.crcValue())
		binary.LittleEndian.PutUint32(local[18:], spec.compressedValue())
		binary.LittleEndian.PutUint32(local[22:], spec.sizeValue())
	}
	binary.LittleEndian.PutUint16(local[26:], uint16(len(name)))
	binary.LittleEndian.PutUint16(local[28:], uint16(spec.localExtra))
	local = append(local, name...)
	local = append(local, bytes.Repeat([]byte{7}, spec.localExtra)...)
	return append(local, data...)
}

func buildRawZip(specs []rawSpec, reverseDirectory bool) []byte {
	var parts []byte
	var central [][]byte
	offset := 0
	for _, spec := range specs {
		name := []byte(spec.name)
		start := offset
		local := rawLocalBytes(spec)
		parts = append(parts, local...)
		offset += len(local)
		record := make([]byte, 46)
		binary.LittleEndian.PutUint32(record[0:], centralSignature)
		binary.LittleEndian.PutUint16(record[4:], 20)
		binary.LittleEndian.PutUint16(record[6:], 20)
		binary.LittleEndian.PutUint16(record[8:], spec.flags)
		binary.LittleEndian.PutUint16(record[10:], spec.method)
		binary.LittleEndian.PutUint32(record[16:], spec.crcValue())
		binary.LittleEndian.PutUint32(record[20:], spec.compressedValue())
		binary.LittleEndian.PutUint32(record[24:], spec.sizeValue())
		binary.LittleEndian.PutUint16(record[28:], uint16(len(name)))
		headerOffset := uint32(start)
		if spec.headerOffset != nil {
			headerOffset = *spec.headerOffset
		}
		if spec.zip64Offset {
			headerOffset = 0xffffffff
		}
		binary.LittleEndian.PutUint32(record[42:], headerOffset)
		central = append(central, append(record, name...))
	}
	if reverseDirectory {
		for left, right := 0, len(central)-1; left < right; left, right = left+1, right-1 {
			central[left], central[right] = central[right], central[left]
		}
	}
	directory := bytes.Join(central, nil)
	end := make([]byte, 22)
	binary.LittleEndian.PutUint32(end[0:], eocdSignature)
	binary.LittleEndian.PutUint16(end[8:], uint16(len(specs)))
	binary.LittleEndian.PutUint16(end[10:], uint16(len(specs)))
	binary.LittleEndian.PutUint32(end[12:], uint32(len(directory)))
	binary.LittleEndian.PutUint32(end[16:], uint32(offset))
	return append(append(parts, directory...), end...)
}

func openRawZip(t testing.TB, content []byte) *zipArchive {
	t.Helper()
	archive, err := openZipArchive(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	return archive
}

func expectRawRefusal(t *testing.T, content []byte, code ReadErrorCode, fragment string) {
	t.Helper()
	err := openRawZip(t, content).validateForRawCopy()
	var failure *ReadError
	if !errors.As(err, &failure) {
		t.Fatalf("expected a ReadError, got %v", err)
	}
	if failure.Code != code || !strings.Contains(failure.Message, fragment) {
		t.Fatalf("got %s: %s, want %s containing %q", failure.Code, failure.Message, code, fragment)
	}
}

func collectRaw(t testing.TB, archive *zipArchive, name string, closed *atomic.Bool) ([]byte, int, error) {
	t.Helper()
	entry, found := archive.find(name)
	if !found {
		t.Fatalf("no entry %s", name)
	}
	var collected []byte
	largest := 0
	err := archive.rawChunks(entry, closed, func(chunk []byte) error {
		largest = max(largest, len(chunk))
		collected = append(collected, chunk...)
		return nil
	})
	return collected, largest, err
}

func deflateBytes(t testing.TB, plain []byte, level int) []byte {
	t.Helper()
	var output bytes.Buffer
	writer, err := flate.NewWriter(&output, level)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(plain); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func TestRawCopyAcceptsAGoodZip(t *testing.T) {
	archive := openRawZip(t, buildRawZip([]rawSpec{{name: "a.txt"}, {name: "b.txt", data: []byte("second")}}, false))
	if err := archive.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
}

func TestRawCopyRefusesNamesThatRepeatWithoutRegardToCase(t *testing.T) {
	expectRawRefusal(t, buildRawZip([]rawSpec{{name: "xl/a.xml"}, {name: "XL/A.xml"}}, false), CodeBadZip, "more than one entry named XL/A.xml")
}

func TestNormalReaderStillAcceptsARepeatedName(t *testing.T) {
	archive := openRawZip(t, buildRawZip([]rawSpec{{name: "a"}, {name: "A", data: []byte("other")}}, false))
	entry, found := archive.find("a")
	if !found || entry.compressedSize != 5 {
		t.Fatalf("entry %v %v", entry, found)
	}
}

func TestRawCopyRefusesEntriesThatShareBytes(t *testing.T) {
	expectRawRefusal(t, buildRawZip([]rawSpec{{name: "a"}, {name: "b", headerOffset: uint32Pointer(0)}}, false), CodeBadZip, "share bytes")
}

func TestRawCopyRefusesATotalOfCompressedBytesLargerThanTheFile(t *testing.T) {
	var specs []rawSpec
	for index := 0; index < 4; index++ {
		specs = append(specs, rawSpec{name: fmt.Sprintf("p%d", index), data: make([]byte, 8), headerOffset: uint32Pointer(0), compressedSize: uint32Pointer(100000)})
	}
	expectRawRefusal(t, buildRawZip(specs, false), CodeBadZip, "")
}

func TestRawCopyRefusesAMethodOtherThan0And8(t *testing.T) {
	expectRawRefusal(t, buildRawZip([]rawSpec{{name: "a", method: 12}}, false), CodeUnsupported, "method 12")
}

func TestRawCopyRefusesAnEncryptedEntry(t *testing.T) {
	expectRawRefusal(t, buildRawZip([]rawSpec{{name: "a", flags: 1}}, false), CodeEncrypted, "encrypted")
}

func TestRawCopyRefusesZip64Values(t *testing.T) {
	expectRawRefusal(t, buildRawZip([]rawSpec{{name: "a", zip64Offset: true}}, false), CodeUnsupported, "Zip64")
}

func TestRawCopyAcceptsEntriesNextToEachOther(t *testing.T) {
	var specs []rawSpec
	for index := 0; index < 50; index++ {
		specs = append(specs, rawSpec{name: fmt.Sprintf("p%d", index), data: make([]byte, index)})
	}
	if err := openRawZip(t, buildRawZip(specs, false)).validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
}

func TestRawChunksGiveTheCompressedBytesInBlocksOf64KiBAtMost(t *testing.T) {
	plain := make([]byte, 900000)
	for index := range plain {
		plain[index] = byte(uint32(index) * 2654435761 >> 24)
	}
	compressed := deflateBytes(t, plain, flate.NoCompression)
	size := uint32(len(plain))
	archive := openRawZip(t, buildRawZip([]rawSpec{{name: "big", data: compressed, method: 8, crc: uint32Pointer(crc32.ChecksumIEEE(plain)), size: &size}}, false))
	if err := archive.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
	collected, largest, err := collectRaw(t, archive, "big", &atomic.Bool{})
	if err != nil {
		t.Fatal(err)
	}
	if largest > 65536 || !bytes.Equal(collected, compressed) {
		t.Fatalf("largest %d, got %d bytes of %d", largest, len(collected), len(compressed))
	}
	if len(compressed)/65536 < 10 {
		t.Fatal("too few blocks")
	}
}

func TestRawChunksStopWhenTheWorkbookIsClosed(t *testing.T) {
	archive := openRawZip(t, buildRawZip([]rawSpec{{name: "a"}}, false))
	if err := archive.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
	closed := &atomic.Bool{}
	closed.Store(true)
	_, _, err := collectRaw(t, archive, "a", closed)
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeClosed {
		t.Fatalf("got %v", err)
	}
}

func unzipEveryEntry(t testing.TB, content []byte) map[string][]byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, file := range reader.File {
		handle, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(handle)
		handle.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[file.Name] = data
	}
	return files
}

func TestCopyRawZipEntryCopiesStoredAndDeflatedEntriesWithTheSameCRCAndSizes(t *testing.T) {
	text := []byte("<root>" + strings.Repeat("x", 100000) + "</root>")
	deflated := deflateBytes(t, text, flate.DefaultCompression)
	textSize := uint32(len(text))
	source := buildRawZip([]rawSpec{
		{name: "stored.txt", data: []byte("plain")},
		{name: "deflated.xml", data: deflated, method: 8, crc: uint32Pointer(crc32.ChecksumIEEE(text)), size: &textSize},
		{name: "empty.txt", data: []byte{}},
	}, false)
	archive := openRawZip(t, source)
	if err := archive.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	names := []string{"stored.txt", "deflated.xml", "empty.txt"}
	closed := &atomic.Bool{}
	for _, name := range names {
		entry, _ := archive.find(name)
		if err := copyRawZipEntry(writer, archive, entry, closed); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	files := unzipEveryEntry(t, output.Bytes())
	if string(files["stored.txt"]) != "plain" || !bytes.Equal(files["deflated.xml"], text) || len(files["empty.txt"]) != 0 {
		t.Fatal("the copied content differs")
	}
	copied := openRawZip(t, output.Bytes())
	for _, name := range names {
		original, _ := archive.find(name)
		duplicate, found := copied.find(name)
		if !found || duplicate.crc != original.crc || duplicate.size != original.size || duplicate.compressedSize != original.compressedSize || duplicate.method != original.method {
			t.Fatalf("%s: %+v against %+v", name, duplicate, original)
		}
	}
	if err := copied.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
}

func TestRawZipEntryRefusesAWrongCompressedSizeAndABadMethod(t *testing.T) {
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	entry, err := newRawZipEntry(writer, "a", 0, 0, 3, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(make([]byte, 2)); err != nil {
		t.Fatal(err)
	}
	var read *ReadError
	if failure := entry.finish(); !errors.As(failure, &read) || read.Code != CodeBadZip || !strings.Contains(read.Message, "must have 3") {
		t.Fatalf("finish: %v", failure)
	}
	if _, err := entry.Write(make([]byte, 5)); err == nil {
		t.Fatal("a write past the compressed size must fail")
	}
	_, err = newRawZipEntry(writer, "b", 12, 0, 0, 0)
	if !errors.As(err, &read) || read.Code != CodeUnsupported || !strings.Contains(read.Message, "method 0 or 8") {
		t.Fatalf("method: %v", err)
	}
}

func TestLocalNameAndExtraLengthsThatDifferFromTheCentralRecordGiveTheRightDataStart(t *testing.T) {
	archive := openRawZip(t, buildRawZip([]rawSpec{{name: "a", data: []byte("first"), localExtra: 11}, {name: "b", data: []byte("second"), localExtra: 3}}, false))
	if err := archive.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
	collected, _, err := collectRaw(t, archive, "b", &atomic.Bool{})
	if err != nil || string(collected) != "second" {
		t.Fatalf("%q %v", collected, err)
	}
}

func TestRawCopyRefusesAnEntryWhoseHeaderStartsInsideTheDataOfAnotherEntry(t *testing.T) {
	inner := rawLocalBytes(rawSpec{name: "b", data: []byte("hello")})
	outer := append(make([]byte, 10), inner...)
	expectRawRefusal(t, buildRawZip([]rawSpec{{name: "a", data: outer}, {name: "b", headerOffset: uint32Pointer(30 + 1 + 10)}}, false), CodeBadZip, "share bytes")
}

func TestRawCopyAcceptsADirectoryThatListsTheEntriesOutOfOrder(t *testing.T) {
	var specs []rawSpec
	for index := 0; index < 20; index++ {
		specs = append(specs, rawSpec{name: fmt.Sprintf("p%d", index), data: []byte(fmt.Sprintf("data %d", index))})
	}
	archive := openRawZip(t, buildRawZip(specs, true))
	if err := archive.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
	collected, _, err := collectRaw(t, archive, "p3", &atomic.Bool{})
	if err != nil || string(collected) != "data 3" {
		t.Fatalf("%q %v", collected, err)
	}
}

func TestAnEntryWithTheDataDescriptorFlagAndEmptyLocalSizesCopiesByTheCentralSizes(t *testing.T) {
	archive := openRawZip(t, buildRawZip([]rawSpec{{name: "a", flags: 8, descriptor: true, data: []byte("described")}}, false))
	if err := archive.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
	collected, _, err := collectRaw(t, archive, "a", &atomic.Bool{})
	if err != nil || string(collected) != "described" {
		t.Fatalf("%q %v", collected, err)
	}
}

func TestRawCopyRefusesAHeaderOffsetPastTheEndOfTheFile(t *testing.T) {
	expectRawRefusal(t, buildRawZip([]rawSpec{{name: "a", headerOffset: uint32Pointer(1000000)}}, false), CodeBadZip, "after the end of the file")
}

func TestRawCopyRefusesDataThatEndsPastTheEndOfTheFile(t *testing.T) {
	expectRawRefusal(t, buildRawZip([]rawSpec{{name: "a", compressedSize: uint32Pointer(90), size: uint32Pointer(90)}}, false), CodeBadZip, "larger than the file")
}

func TestRawCopyRefusesAStoredEntryWithTwoDifferentSizes(t *testing.T) {
	expectRawRefusal(t, buildRawZip([]rawSpec{{name: "a", size: uint32Pointer(9)}}, false), CodeBadZip, "stored")
}

func TestRawCopyRefusesALocalHeaderWithABadSignature(t *testing.T) {
	content := buildRawZip([]rawSpec{{name: "a"}}, false)
	content[2] = 0
	expectRawRefusal(t, content, CodeBadZip, "invalid header")
}

func TestCopyRawZipEntryWorksAfterAnEntryThatIsStillOpen(t *testing.T) {
	archive := openRawZip(t, buildRawZip([]rawSpec{{name: "a"}, {name: "b", data: []byte("second")}}, false))
	if err := archive.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	opened, err := newRawZipEntry(writer, "open", 0, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := opened.finish(); err != nil {
		t.Fatal(err)
	}
	entry, _ := archive.find("b")
	if err := copyRawZipEntry(writer, archive, entry, &atomic.Bool{}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	files := unzipEveryEntry(t, output.Bytes())
	if string(files["b"]) != "second" || len(files["open"]) != 0 {
		t.Fatalf("%v", files)
	}
}

func TestATemplateWith20000EntriesOpensAndValidatesFromAFileWithin2Seconds(t *testing.T) {
	var specs []rawSpec
	for index := 0; index < 20000; index++ {
		specs = append(specs, rawSpec{name: fmt.Sprintf("xl/p%d.xml", index), data: []byte(fmt.Sprintf("part %d", index))})
	}
	path := filepath.Join(t.TempDir(), "many.zip")
	if err := os.WriteFile(path, buildRawZip(specs, false), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	archive, err := openZipArchive(file, info.Size())
	if err != nil {
		t.Fatal(err)
	}
	if err := archive.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("took %s", elapsed)
	}
	entry, _ := archive.find("xl/p19999.xml")
	if entry.dataStart == 0 {
		t.Fatal("no data start")
	}
	collected, _, err := collectRaw(t, archive, "xl/p19999.xml", &atomic.Bool{})
	if err != nil || string(collected) != "part 19999" {
		t.Fatalf("%q %v", collected, err)
	}
	if len(archive.entryList()) != 20000 {
		t.Fatalf("%d entries", len(archive.entryList()))
	}
}

func TestRawChunksNeedValidateForRawCopyToFinishFirst(t *testing.T) {
	archive := openRawZip(t, buildRawZip([]rawSpec{{name: "a"}}, false))
	if _, _, err := collectRaw(t, archive, "a", &atomic.Bool{}); err == nil || !strings.Contains(err.Error(), "validateForRawCopy") {
		t.Fatalf("got %v", err)
	}
	if err := archive.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := collectRaw(t, archive, "a", &atomic.Bool{}); err != nil {
		t.Fatal(err)
	}
}

func TestRawChunksFailAfterAFailedValidateForRawCopy(t *testing.T) {
	archive := openRawZip(t, buildRawZip([]rawSpec{{name: "a"}, {name: "A"}}, false))
	if err := archive.validateForRawCopy(); err == nil {
		t.Fatal("expected a refusal")
	}
	if _, _, err := collectRaw(t, archive, "a", &atomic.Bool{}); err == nil || !strings.Contains(err.Error(), "validateForRawCopy") {
		t.Fatalf("got %v", err)
	}
}

func TestRawCopyRefusesUnsafeEntryNames(t *testing.T) {
	names := []string{"../x", "a/../x", "a/..", "/x", "C:\\x", "C:/x", "C:x", "z:file.xml", "C:xl/a.xml", "a\\b", "a\x00b", "a\x01b", "a\x7fb", "a//b", ""}
	for _, name := range names {
		archive := openRawZip(t, buildRawZip([]rawSpec{{name: name}, {name: "ok"}}, false))
		err := archive.validateForRawCopy()
		var failure *ReadError
		if !errors.As(err, &failure) || failure.Code != CodeBadZip {
			t.Fatalf("%q: %v", name, err)
		}
	}
}

func TestRawCopyAcceptsNormalNamesDotsInsideNamesAndDirectoryEntries(t *testing.T) {
	archive := openRawZip(t, buildRawZip([]rawSpec{{name: "xl/worksheets/sheet1.xml"}, {name: "xl/"}, {name: "a..b/c.d"}, {name: "[Content_Types].xml"}}, false))
	if err := archive.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
}

func TestUnsafeNameMessagesQuoteTheNameLikeJSONStringify(t *testing.T) {
	err := refuseUnsafeZipName("a\x01\"b\\")
	var failure *ReadError
	if !errors.As(err, &failure) {
		t.Fatal(err)
	}
	want := `The zip entry name "a\u0001\"b\\" has a backslash or a control character. A template cannot have this.`
	if failure.Message != want {
		t.Fatalf("got %s", failure.Message)
	}
}

func TestRawChunksReportAShortFileAsBadZip(t *testing.T) {
	content := buildRawZip([]rawSpec{{name: "a", data: []byte("0123456789")}}, false)
	archive := openRawZip(t, content)
	if err := archive.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
	archive.source = bytes.NewReader(content[:35])
	_, _, err := collectRaw(t, archive, "a", &atomic.Bool{})
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeBadZip || !strings.Contains(failure.Message, "ends before the end of a zip entry") {
		t.Fatalf("got %v", err)
	}
}

func TestCopyRawZipEntryWritesVersionsAndTheUTF8FlagLikeNpm(t *testing.T) {
	cases := []struct {
		name  string
		flags uint16
	}{
		{"xl/日本.xml", 0x808},
		{"xl/plain.xml", 0x8},
	}
	for _, c := range cases {
		source := buildRawZip([]rawSpec{{name: c.name}}, false)
		archive := openRawZip(t, source)
		if err := archive.validateForRawCopy(); err != nil {
			t.Fatal(err)
		}
		entry, _ := archive.find(c.name)
		var output bytes.Buffer
		writer := zip.NewWriter(&output)
		if err := copyRawZipEntry(writer, archive, entry, &atomic.Bool{}); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		bytesOut := output.Bytes()
		if binary.LittleEndian.Uint16(bytesOut[4:]) != 20 || binary.LittleEndian.Uint16(bytesOut[6:]) != c.flags {
			t.Fatalf("%s local: version %d flags %#x", c.name, binary.LittleEndian.Uint16(bytesOut[4:]), binary.LittleEndian.Uint16(bytesOut[6:]))
		}
		central := bytes.Index(bytesOut, []byte{0x50, 0x4b, 1, 2})
		if central < 0 {
			t.Fatal("no central header")
		}
		made := binary.LittleEndian.Uint16(bytesOut[central+4:])
		needed := binary.LittleEndian.Uint16(bytesOut[central+6:])
		flags := binary.LittleEndian.Uint16(bytesOut[central+8:])
		if made != 20 || needed != 20 || flags != c.flags {
			t.Fatalf("%s central: made %d needed %d flags %#x", c.name, made, needed, flags)
		}
		reader, err := zip.NewReader(bytes.NewReader(bytesOut), int64(len(bytesOut)))
		if err != nil {
			t.Fatal(err)
		}
		if reader.File[0].Name != c.name || reader.File[0].NonUTF8 {
			t.Fatalf("%s read back as %q NonUTF8=%v", c.name, reader.File[0].Name, reader.File[0].NonUTF8)
		}
	}
}

func TestRawCopyDuplicateKeyUsesTheJavaScriptLowerCase(t *testing.T) {
	accepted := openRawZip(t, buildRawZip([]rawSpec{{name: "İ.xml"}, {name: "i.xml"}}, false))
	if err := accepted.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
	if _, found := accepted.find("İ.xml"); !found {
		t.Fatal("İ.xml not found")
	}
	expectRawRefusal(t, buildRawZip([]rawSpec{{name: "xl/ΑΣ/a.xml"}, {name: "xl/ας/a.xml"}}, false), CodeBadZip, "more than one entry named")
}

func TestJSToLowerMatchesJavaScript(t *testing.T) {
	cases := map[string]string{
		"İ.xml":    "i̇.xml",
		"ΑΣ":       "ας",
		"AΣ.b":     "aσ.b",
		"Σ":        "σ",
		"A.Σ":      "a.ς",
		"AΣa":      "aσa",
		"Á\u0301Σ": "á\u0301ς",
		"XL/A":     "xl/a",
	}
	for input, want := range cases {
		if got := jsToLower(input); got != want {
			t.Errorf("%q: got %q want %q", input, got, want)
		}
	}
}

func TestRawCopyRefusesANameThatIsNotValidUTF8WhateverTheFlagSays(t *testing.T) {
	names := []string{"a\xe2\x82", "a\xff", "d\xff\xfe.xml", "\xc0\x80", "\xe0\x80\x80", "\xed\xa0\x80", "\xf4\x90\x80\x80"}
	for _, name := range names {
		for _, flags := range []uint16{0, 0x800} {
			archive := openRawZip(t, buildRawZip([]rawSpec{{name: name, flags: flags}, {name: "ok"}}, false))
			err := archive.validateForRawCopy()
			var failure *ReadError
			if !errors.As(err, &failure) || failure.Code != CodeBadZip || !strings.Contains(failure.Message, "is not valid UTF-8") {
				t.Fatalf("%q: %v", name, err)
			}
		}
	}
}

func TestTheNotValidUTF8MessageReplacesEachBadByteAndQuotesTheName(t *testing.T) {
	err := refuseUnsafeZipName("d\xff\xfe\"x")
	var failure *ReadError
	if !errors.As(err, &failure) {
		t.Fatal(err)
	}
	want := "The zip entry name \"d\uFFFD\uFFFD\\\"x\" is not valid UTF-8. Save the file again in Excel."
	if failure.Message != want {
		t.Fatalf("got %s", failure.Message)
	}
}

func TestTheNotValidUTF8MessageReplacesEachMaximalBadSequenceOnce(t *testing.T) {
	cases := map[string]string{
		"a\xe2\x82":        "a\uFFFD",
		"a\xff":            "a\uFFFD",
		"\xc0\x80":         "\uFFFD\uFFFD",
		"\xe0\x80\x80":     "\uFFFD\uFFFD\uFFFD",
		"\xed\xa0\x80":     "\uFFFD\uFFFD\uFFFD",
		"\xf4\x90\x80\x80": "\uFFFD\uFFFD\uFFFD\uFFFD",
		"\xe2\x82x":        "\uFFFDx",
		"d\uFFFD\xff":      "d\uFFFD\uFFFD",
	}
	for name, want := range cases {
		if got := replaceBadUTF8(name); got != want {
			t.Fatalf("%q: got %q want %q", name, got, want)
		}
	}
}

func TestRawCopyAcceptsAValidNonASCIIName(t *testing.T) {
	archive := openRawZip(t, buildRawZip([]rawSpec{{name: "xl/日本.xml"}, {name: "a\uFFFDb"}}, false))
	if err := archive.validateForRawCopy(); err != nil {
		t.Fatal(err)
	}
}

func TestTheZipEntryKeyOfABadNameEqualsTheKeyOfNpm(t *testing.T) {
	if got := zipEntryKey("a\xe2\x82"); got != "a\uFFFD" {
		t.Fatalf("got %q", got)
	}
	if got := zipEntryKey("A\xff\xfeB"); got != "a\uFFFD\uFFFDb" {
		t.Fatalf("got %q", got)
	}
}

func TestABadNameAndItsReplacementNameAreOneDuplicate(t *testing.T) {
	archive := openRawZip(t, buildRawZip([]rawSpec{{name: "a\xe2\x82"}, {name: "A\uFFFD"}}, false))
	if !archive.hasDuplicate {
		t.Fatal("no duplicate found")
	}
}

func TestTheNotValidUTF8MessageCutsTheNameToEightyUnits(t *testing.T) {
	var failure *ReadError
	check := func(name, shown string) {
		t.Helper()
		if !errors.As(refuseUnsafeZipName(name), &failure) {
			t.Fatal("no error")
		}
		want := "The zip entry name \"" + shown + "\" is not valid UTF-8. Save the file again in Excel."
		if failure.Message != want {
			t.Fatalf("got %s", failure.Message)
		}
	}
	check(strings.Repeat("a", 79)+"\U0001F600tail\xff", strings.Repeat("a", 79)+"\\ud83d")
	check(strings.Repeat("b", 100)+"\xff", strings.Repeat("b", 80))
	check(strings.Repeat("\U0001F600", 41)+"\xff", strings.Repeat("\U0001F600", 40))
	check("short\xff", "short\uFFFD")
}
