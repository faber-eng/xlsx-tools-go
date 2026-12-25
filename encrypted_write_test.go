package xlsx

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestAPackageOfEachBorderSizeComesBack(t *testing.T) {
	spools := temporaryFolder(t)
	for _, size := range []int{1, 15, 16, 17, 4079, 4080, 4081, 4087, 4088, 4089, 4095, 4096, 4097, 8192, 65535, 65536, 65537, 200000} {
		plain := gradient(size)
		chunk := 1000
		if size < 100 {
			chunk = 1
		}
		file := sealedBytes(t, plain, chunk, Options{})
		written := decryptWritten(t, file, writtenPassword)
		if !bytes.Equal(written.plain, plain) || written.directoryEntries != 11 || !strings.Contains(written.info, `spinCount="100000"`) {
			t.Fatalf("size %d: %d bytes back, %d entries", size, len(written.plain), written.directoryEntries)
		}
		if size >= 22 && !bytes.Equal(decryptedByTheReader(t, file, writtenPassword), plain) {
			t.Fatalf("size %d: the reader gives other bytes", size)
		}
		if got := len(written.streams["EncryptedPackage"]); got != 8+(size+15)/16*16 {
			t.Fatalf("size %d: the stream has %d bytes", size, got)
		}
	}
	expectEmptyFolder(t, spools)
}

func decryptedByTheReader(t testing.TB, file []byte, password string) []byte {
	t.Helper()
	compound, err := openCompoundFile(bytes.NewReader(file), int64(len(file)), nil)
	if err != nil {
		t.Fatal(err)
	}
	source, err := openEncryptedSource(compound, password)
	if err != nil {
		t.Fatal(err)
	}
	defer source.close()
	plain := make([]byte, source.size)
	if _, err := source.ReadAt(plain, 0); err != nil && err != io.EOF {
		t.Fatal(err)
	}
	return plain
}

func TestTheStreamsOfAWrittenFileAreTheStreamsOfTheDesign(t *testing.T) {
	written := decryptWritten(t, sealedBytes(t, gradient(100), 100, Options{}), writtenPassword)
	utf16Hex := func(text string) string {
		var data []byte
		for _, unit := range utf16.Encode([]rune(text)) {
			data = binary.LittleEndian.AppendUint16(data, unit)
		}
		return hex.EncodeToString(data)
	}
	want := map[string]string{
		"\x06DataSpaces/Version": "3c000000" + utf16Hex("Microsoft.Container.DataSpaces") + "010000000100000001000000",
		"\x06DataSpaces/DataSpaceMap": "08000000" + "01000000" + "68000000" + "01000000" + "00000000" +
			"20000000" + utf16Hex("EncryptedPackage") + "32000000" + utf16Hex("StrongEncryptionDataSpace") + "0000",
		"\x06DataSpaces/DataSpaceInfo/StrongEncryptionDataSpace": "08000000" + "01000000" + "32000000" + utf16Hex("StrongEncryptionTransform") + "0000",
		"\x06DataSpaces/TransformInfo/StrongEncryptionTransform/\x06Primary": "58000000" + "01000000" +
			"4c000000" + utf16Hex("{FF9A3F03-56EF-4613-BDD5-5A41C1D07246}") + "4e000000" + utf16Hex("Microsoft.Container.EncryptionTransform") + "0000" +
			"010000000100000001000000" + "00000000" + "10000000" + "00000000" + "04000000",
	}
	for name, expected := range want {
		if got := hex.EncodeToString(written.streams[name]); got != expected {
			t.Errorf("%q: %s", name, got)
		}
	}
	if len(written.streams) != 6 || len(written.packageKey) != 32 {
		t.Errorf("%d streams, a key of %d bytes", len(written.streams), len(written.packageKey))
	}
	start := "<?xml version=\"1.0\" encoding=\"UTF-8\" standalone=\"yes\"?>\r\n<encryption xmlns=\"http://schemas.microsoft.com/office/2006/encryption\""
	if !strings.HasPrefix(written.info, start) || strings.Contains(written.info[60:], "\n") {
		t.Errorf("the XML is %q", written.info)
	}
}

func TestEachWrittenFileHasNewRandomValues(t *testing.T) {
	plain := gradient(5000)
	first := decryptWritten(t, sealedBytes(t, plain, 5000, Options{}), writtenPassword)
	second := decryptWritten(t, sealedBytes(t, plain, 5000, Options{}), writtenPassword)
	if bytes.Equal(first.packageKey, second.packageKey) || bytes.Equal(first.keySalt, second.keySalt) ||
		bytes.Equal(first.passwordSalt, second.passwordSalt) || bytes.Equal(first.streams["EncryptedPackage"], second.streams["EncryptedPackage"]) {
		t.Error("two files share a random value")
	}
}

func TestLargeCompoundFilesWithDIFATSectors(t *testing.T) {
	skipUnderRace(t)
	for _, check := range []struct{ packageSectors, fat, difat int }{{13835, 109, 0}, {13836, 110, 1}, {30300, 239, 2}} {
		plain := gradient(check.packageSectors*512 - 16)
		file := sealedBytes(t, plain, 100000, Options{})
		written := decryptWritten(t, file, writtenPassword)
		if written.fatSectors != check.fat || written.difatSectors != check.difat || !bytes.Equal(written.plain, plain) {
			t.Fatalf("%d sectors: %d FAT, %d DIFAT", check.packageSectors, written.fatSectors, written.difatSectors)
		}
		if !bytes.Equal(decryptedByTheReader(t, file, writtenPassword), plain) {
			t.Fatalf("%d sectors: the reader gives other bytes", check.packageSectors)
		}
	}
}

func TestACompoundStreamOfAWrongSizeFails(t *testing.T) {
	for _, size := range []int{0, 1, 4095, 4096, 4097} {
		for _, difference := range []int{-1, 1} {
			given := size + difference
			if given < 0 {
				continue
			}
			node := compoundNode{name: "Stream", size: size, content: func(write compoundWrite) error { return write(make([]byte, given)) }}
			err := writeCompoundFile([]compoundNode{node}, func([]byte) error { return nil })
			if err == nil || !strings.Contains(err.Error(), "of the compound file has") {
				t.Errorf("%d bytes for %d: %v", given, size, err)
			}
		}
		var file bytes.Buffer
		err := writeCompoundFile([]compoundNode{compoundBytes("Stream", gradient(size))}, func(chunk []byte) error {
			_, err := file.Write(chunk)
			return err
		})
		mustWrite(t, err)
		if got := parseWrittenCompound(t, file.Bytes()).streams["Stream"]; !bytes.Equal(got, gradient(size)) {
			t.Errorf("size %d: %d bytes back", size, len(got))
		}
	}
}

func imageAndChartExport(t testing.TB, options Options) []byte {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	mustWrite(t, err)
	mustWrite(t, writer.WriteObjects([]map[string]any{{"month": "Jan", "total": 5}, {"month": "Feb", "total": 7}},
		ObjectColumn{Key: "month"}, ObjectColumn{Key: "total"}))
	small := ImageBytes(buildPNG(8, 8))
	for index := range 400 {
		mustWrite(t, writer.WriteRows([]Row{{Cells: []Cell{{Value: Int(int64(index))}, {Image: Image(small).WithAlt(fmt.Sprintf("picture number %d", index))}}}}))
	}
	mustWrite(t, writer.AddImage(ImageBytes(buildPNG(40, 30)), "D2"))
	mustWrite(t, writer.AddChart("F2", Chart{Type: ChartColumn, Categories: "A", Series: []ChartSeries{{Values: "B"}}, Title: "Totals"}))
	result, err := writer.Close()
	mustWrite(t, err)
	if result.Images != 401 {
		t.Fatalf("%d images", result.Images)
	}
	return output.Bytes()
}

func TestAPasswordExportOfPicturesAndAChartHasTheBytesOfThePlainExport(t *testing.T) {
	spools := temporaryFolder(t)
	plain := imageAndChartExport(t, Options{})
	for _, async := range []bool{false, true} {
		protected := imageAndChartExport(t, Options{Password: writtenPassword, Async: async})
		if got := decryptWritten(t, protected, writtenPassword).plain; !bytes.Equal(got, plain) {
			t.Errorf("async %v: the package differs from the plain export", async)
		}
	}
	expectEmptyFolder(t, spools)
}

func TestNoTemporaryFileOfAPasswordExportHoldsAText(t *testing.T) {
	picture := colorPNG(300, 200, 10, 20, 30)
	secrets := []string{"Confidential salary", "Confidential alt text", "xl/worksheets/sheet1.xml", string(picture[:48])}
	search := func(password string) (found []string, spooled int) {
		folder := t.TempDir()
		writer, err := CreateFile(t.TempDir()+"/out.xlsx", Options{Password: password, TempDir: folder})
		mustWrite(t, err)
		source := ImageBytes(picture)
		for range 300 {
			mustWrite(t, writer.WriteRows([]Row{{Cells: []Cell{{Value: Text("Confidential salary")}, {Image: Image(source).WithAlt("Confidential alt text")}}}}))
		}
		for index := range 20000 {
			mustWrite(t, writer.WriteRows([]Row{{Cells: []Cell{{Value: Int(int64(index))}, {Value: Text(fmt.Sprintf("Confidential salary %d", uint32(index)*2654435761))}}}}))
		}
		files := filesUnder(t, folder)
		if len(files) < 2 {
			t.Fatalf("%d temporary files", len(files))
		}
		for _, secret := range secrets {
			for name, content := range files {
				if bytes.Contains(content, []byte(secret)) {
					found = append(found, secret)
					break
				}
				if strings.HasSuffix(name, sealedSpoolName) {
					spooled = len(content)
				}
			}
		}
		_, err = writer.Close()
		mustWrite(t, err)
		expectEmptyFolder(t, folder)
		return found, spooled
	}
	if found, _ := search(""); len(found) < 2 {
		t.Fatalf("the search finds only %q in a plain export, so it proves nothing", found)
	}
	found, spooled := search(writtenPassword)
	if len(found) != 0 {
		t.Errorf("the temporary files hold %q", found)
	}
	if spooled < sealedBufferBytes {
		t.Errorf("the package spool has %d bytes", spooled)
	}
}

type recordingRandom struct{ sixteen [][]byte }

func (r *recordingRandom) Read(target []byte) (int, error) {
	count, err := rand.Read(target)
	if len(target) == 16 {
		r.sixteen = append(r.sixteen, bytes.Clone(target))
	}
	return count, err
}

func TestARefusedPictureAndTheNextOneGetTwoStartValues(t *testing.T) {
	random := &recordingRandom{}
	small := buildPNG(8, 8)
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{Password: writtenPassword, MaxImageBytes: int64(len(small)) + 10, random: random})
	mustWrite(t, err)
	if len(random.sixteen) != 3 {
		t.Fatalf("%d values of 16 bytes for the keys", len(random.sixteen))
	}
	tooLarge := io.MultiReader(bytes.NewReader(small), bytes.NewReader(small))
	if err := writer.AddImage(ImageReader(tooLarge), "A1"); err == nil {
		writer.Close()
	}
	writer.Abort(nil)

	random.sixteen = nil
	writer, err = NewWriter(&output, Options{Password: writtenPassword, MaxImageBytes: int64(len(small)) + 10, OnImageError: ImageErrorSkip, random: random})
	mustWrite(t, err)
	output.Reset()
	mustWrite(t, writer.WriteRows([]Row{{Cells: []Cell{{Image: Image(ImageReader(io.MultiReader(bytes.NewReader(small), bytes.NewReader(small))))}}}}))
	mustWrite(t, writer.WriteRows([]Row{{Cells: []Cell{{Image: Image(ImageBytes(small))}}}}))
	result, err := writer.Close()
	mustWrite(t, err)
	if result.Images != 1 || result.SkippedImages != 1 {
		t.Fatalf("%d images, %d skipped", result.Images, result.SkippedImages)
	}
	starts := random.sixteen[3:]
	if len(starts) != 2 || bytes.Equal(starts[0], starts[1]) {
		t.Fatalf("%d start values for two pictures at one place", len(starts))
	}
	archive := decryptWritten(t, output.Bytes(), writtenPassword).plain
	if got := tplFileTexts(t, archive)["xl/media/image1.png"]; got != string(small) {
		t.Errorf("the picture differs: %d bytes", len(got))
	}
}

func TestAReadAtAnOffsetStartsAtTheRightCounter(t *testing.T) {
	files, err := newSpoolCipher(rand.Reader)
	mustWrite(t, err)
	random, err := files.newStart()
	mustWrite(t, err)
	var full, carried spoolStart
	for index := range full {
		full[index] = 0xff
	}
	copy(carried[12:], []byte{0xff, 0xff, 0xff, 0xfe})
	for _, start := range []spoolStart{random, full, carried} {
		whole := make([]byte, 9000)
		files.streamAt(start, 0).XORKeyStream(whole, whole)
		for _, offset := range []int{1, 15, 16, 17, 31, 32, 4095, 4096, 4097, 8191} {
			part := make([]byte, 100)
			files.streamAt(start, int64(offset)).XORKeyStream(part, part)
			if !bytes.Equal(part, whole[offset:offset+100]) {
				t.Errorf("start %x, offset %d", start, offset)
			}
		}
	}
}
