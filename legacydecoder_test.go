package xlsx

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"unicode/utf8"
)

var multiByteNames = []string{"shift_jis", "euc-jp", "gb18030", "big5", "euc-kr"}

func decodersFixture(name string) string {
	return filepath.Join("testdata", "conformance", "_decoders", name)
}

func readDecodersJSON(t testing.TB, name string, target any) {
	t.Helper()
	raw, err := os.ReadFile(decodersFixture(name))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(name) == ".gz" {
		reader, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if raw, err = io.ReadAll(reader); err != nil {
			t.Fatal(err)
		}
	}
	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatal(err)
	}
}

func decodeSplitLegacy(t testing.TB, encoding string, data []byte, cuts []int) []byte {
	t.Helper()
	decoder, err := newLegacyDecoder(encoding)
	if err != nil {
		t.Fatal(err)
	}
	var output []byte
	start := 0
	for _, cut := range cuts {
		if output, err = decoder.decode(output, data[start:cut]); err != nil {
			t.Fatal(err)
		}
		start = cut
	}
	if output, err = decoder.decode(output, data[start:]); err != nil {
		t.Fatal(err)
	}
	if output, err = decoder.finish(output); err != nil {
		t.Fatal(err)
	}
	return output
}

func everyByteCuts(length int) []int {
	cuts := make([]int, 0, length)
	for at := 1; at < length; at++ {
		cuts = append(cuts, at)
	}
	return cuts
}

type multiByteFixture struct {
	Exhaustive struct {
		Count  int    `json:"count"`
		SHA256 string `json:"sha256"`
	} `json:"exhaustive"`
	Cases []struct {
		Input  string `json:"input"`
		Cuts   []int  `json:"cuts"`
		Output string `json:"output"`
	} `json:"cases"`
}

func exhaustiveLegacyInputs(encoding string, visit func([]byte)) {
	buffer := make([]byte, 4)
	for first := 0; first < 256; first++ {
		buffer[0] = byte(first)
		visit(buffer[:1])
	}
	for first := 0x80; first < 256; first++ {
		for second := 0; second < 256; second++ {
			buffer[0], buffer[1] = byte(first), byte(second)
			visit(buffer[:2])
		}
	}
	if encoding == "euc-jp" {
		for second := 0xa0; second < 256; second++ {
			for third := 0xa0; third < 256; third++ {
				buffer[0], buffer[1], buffer[2] = 0x8f, byte(second), byte(third)
				visit(buffer[:3])
			}
		}
	}
	if encoding != "gb18030" {
		return
	}
	for first := 0x81; first <= 0xfe; first++ {
		for second := 0x30; second <= 0x39; second++ {
			for third := 0x81; third <= 0xfe; third++ {
				for fourth := 0x30; fourth <= 0x39; fourth++ {
					buffer[0], buffer[1], buffer[2], buffer[3] = byte(first), byte(second), byte(third), byte(fourth)
					visit(buffer[:4])
				}
			}
		}
	}
	for _, first := range []int{0x81, 0x82, 0x84, 0x8f, 0x90, 0xe3, 0xfe} {
		for second := 0x30; second < 0x3a; second++ {
			for third := 0x80; third < 256; third++ {
				for fourth := 0x2f; fourth < 0x3b; fourth++ {
					buffer[0], buffer[1], buffer[2], buffer[3] = byte(first), byte(second), byte(third), byte(fourth)
					visit(buffer[:4])
				}
			}
		}
	}
	for first := 0x81; first <= 0xfe; first += 7 {
		for second := 0x30; second <= 0x39; second++ {
			for third := 0x30; third <= 0x39; third++ {
				for fourth := 0; fourth < 256; fourth += 3 {
					buffer[0], buffer[1], buffer[2], buffer[3] = byte(first), byte(second), byte(third), byte(fourth)
					visit(buffer[:4])
				}
			}
		}
	}
}

func TestMultiByteConformanceWithNpm(t *testing.T) {
	var fixture map[string]multiByteFixture
	readDecodersJSON(t, "multi-byte.json.gz", &fixture)
	for _, encoding := range multiByteNames {
		expected, found := fixture[encoding]
		if !found {
			t.Fatalf("no fixture for %s", encoding)
		}
		t.Run(encoding+"/cases", func(t *testing.T) {
			if len(expected.Cases) < 500 {
				t.Fatalf("only %d cases", len(expected.Cases))
			}
			for index, entry := range expected.Cases {
				input, err := hex.DecodeString(entry.Input)
				if err != nil {
					t.Fatal(err)
				}
				want := entry.Output
				if got := hex.EncodeToString(decodeSplitLegacy(t, encoding, input, entry.Cuts)); got != want {
					t.Fatalf("case %d with the cuts of npm: %s, want %s", index, got, want)
				}
				if got := hex.EncodeToString(decodeSplitLegacy(t, encoding, input, nil)); got != want {
					t.Fatalf("case %d whole: %s, want %s", index, got, want)
				}
				if got := hex.EncodeToString(decodeSplitLegacy(t, encoding, input, everyByteCuts(len(input)))); got != want {
					t.Fatalf("case %d one byte at a time: %s, want %s", index, got, want)
				}
			}
		})
		t.Run(encoding+"/exhaustive", func(t *testing.T) {
			hash := sha256.New()
			count := 0
			var output []byte
			exhaustiveLegacyInputs(encoding, func(input []byte) {
				decoder, err := newLegacyDecoder(encoding)
				if err != nil {
					t.Fatal(err)
				}
				if output, err = decoder.decode(output[:0], input); err != nil {
					t.Fatal(err)
				}
				if output, err = decoder.finish(output); err != nil {
					t.Fatal(err)
				}
				hash.Write(output)
				hash.Write([]byte{0xff})
				count++
			})
			if count != expected.Exhaustive.Count {
				t.Fatalf("%d inputs, want %d", count, expected.Exhaustive.Count)
			}
			if got := hex.EncodeToString(hash.Sum(nil)); got != expected.Exhaustive.SHA256 {
				t.Fatalf("digest %s, want %s", got, expected.Exhaustive.SHA256)
			}
		})
	}
}

func TestSingleByteEncodingsMatchNpmForEveryByte(t *testing.T) {
	var fixture map[string][]int
	readDecodersJSON(t, "single-byte.json", &fixture)
	if len(fixture) != 28 {
		t.Fatalf("%d single-byte encodings, want 28", len(fixture))
	}
	all := make([]byte, 256)
	for index := range all {
		all[index] = byte(index)
	}
	for name, high := range fixture {
		if len(high) != 128 {
			t.Fatalf("%s has %d entries", name, len(high))
		}
		var want []byte
		for value := 0; value < 128; value++ {
			want = append(want, byte(value))
		}
		for _, codePoint := range high {
			want = utf8.AppendRune(want, rune(codePoint))
		}
		if got := decodeSplitLegacy(t, name, all, nil); !bytes.Equal(got, want) {
			t.Fatalf("%s: all 256 bytes differ from npm", name)
		}
		for value := 0; value < 256; value++ {
			got := decodeSplitLegacy(t, name, []byte{byte(value)}, nil)
			var single []byte
			if value < 128 {
				single = []byte{byte(value)}
			} else {
				single = utf8.AppendRune(nil, rune(high[value-128]))
			}
			if !bytes.Equal(got, single) {
				t.Fatalf("%s byte 0x%02x: % x, want % x", name, value, got, single)
			}
		}
		table, err := singleByteTable(name)
		if err != nil {
			t.Fatal(err)
		}
		for index := 0; index < 128; index++ {
			if int(table[index]) != high[index] {
				t.Fatalf("%s table entry %d", name, index)
			}
		}
	}
}

func TestSingleByteTablesHaveNoSurrogates(t *testing.T) {
	for _, name := range textEncodingNames {
		if !isSingleByteEncoding(name) {
			continue
		}
		table, err := singleByteTable(name)
		if err != nil {
			t.Fatal(err)
		}
		for index, codePoint := range table {
			if codePoint == 0 || codePoint > 0xffff || (codePoint >= 0xd800 && codePoint <= 0xdfff) {
				t.Fatalf("%s entry %d is U+%04X", name, index, codePoint)
			}
		}
	}
}

type labelFixture struct {
	Names  []string          `json:"names"`
	Labels map[string]string `json:"labels"`
	Probes [][2]*string      `json:"probes"`
}

func TestEncodingLabelsMatchNpm(t *testing.T) {
	var fixture labelFixture
	readDecodersJSON(t, "labels.json", &fixture)
	if len(fixture.Labels) != 224 || len(whatwgEncodingLabels) != 224 {
		t.Fatalf("%d and %d labels, want 224", len(fixture.Labels), len(whatwgEncodingLabels))
	}
	for label, encoding := range fixture.Labels {
		if got := whatwgEncodingLabels[label]; got != encoding {
			t.Fatalf("label %q gives %q, want %q", label, got, encoding)
		}
	}
	if !slices.Equal(fixture.Names, textEncodingNames[:]) {
		t.Fatalf("names differ: %v", textEncodingNames)
	}
	for _, probe := range fixture.Probes {
		got, found := lookupTextEncoding(*probe[0])
		if probe[1] == nil {
			if found {
				t.Fatalf("probe %q gives %q, want none", *probe[0], got)
			}
			continue
		}
		if !found || got != *probe[1] {
			t.Fatalf("probe %q gives %q (%v), want %q", *probe[0], got, found, *probe[1])
		}
	}
}

func TestEveryLabelNamesADecoderOrAFastPath(t *testing.T) {
	singleByte := 0
	for label, encoding := range whatwgEncodingLabels {
		switch encoding {
		case "utf8", "utf16le", "utf16be":
			continue
		}
		legacy, found := legacyEncodingOf(encoding)
		if !found {
			t.Fatalf("label %q gives %q, which has no decoder", label, encoding)
		}
		if _, err := newLegacyDecoder(legacy); err != nil {
			t.Fatalf("%q: %v", legacy, err)
		}
		if isSingleByteEncoding(encoding) {
			singleByte++
		}
	}
	if singleByte != 168 {
		t.Fatalf("%d single-byte labels, want 168", singleByte)
	}
	if len(textEncodingNames) != 37 {
		t.Fatalf("%d names, want 37", len(textEncodingNames))
	}
}

func TestUnknownEncodingNamesGiveAnError(t *testing.T) {
	for _, name := range []string{"", "utf-8", "utf8", "iso-2022-jp", "x-user-defined", "windows-1252x", "GBK"} {
		if _, err := newLegacyDecoder(name); err == nil {
			t.Fatalf("%q must fail", name)
		}
	}
}

type decoderVector struct {
	Encoding   string `json:"encoding"`
	Hex        string `json:"hex"`
	CodePoints []int  `json:"codePoints"`
	Note       string `json:"note"`
}

func TestWhatwgVectors(t *testing.T) {
	var vectors []decoderVector
	readDecodersJSON(t, "vectors.json", &vectors)
	if len(vectors) < 2000 {
		t.Fatalf("%d vectors", len(vectors))
	}
	for _, vector := range vectors {
		input, err := hex.DecodeString(vector.Hex)
		if err != nil {
			t.Fatal(err)
		}
		output := decodeSplitLegacy(t, vector.Encoding, input, nil)
		var got []int
		for len(output) > 0 {
			character, size := utf8.DecodeRune(output)
			got = append(got, int(character))
			output = output[size:]
		}
		if !slices.Equal(got, vector.CodePoints) {
			t.Fatalf("%s %s (%s): %v, want %v", vector.Encoding, vector.Hex, vector.Note, got, vector.CodePoints)
		}
	}
}

func TestLoneLeadByteAtTheEndGivesOneReplacement(t *testing.T) {
	cases := []struct{ encoding, hex string }{
		{"shift_jis", "4181"}, {"euc-jp", "418f"}, {"euc-kr", "4181"}, {"big5", "4181"},
		{"gb18030", "4181"}, {"gb18030", "418130"}, {"gb18030", "41813081"},
	}
	for _, entry := range cases {
		input, _ := hex.DecodeString(entry.hex)
		if got := string(decodeSplitLegacy(t, entry.encoding, input, nil)); got != "A�" {
			t.Fatalf("%s %s: %q", entry.encoding, entry.hex, got)
		}
	}
}

func TestIndexReadsOutsideTheTableGiveReplacement(t *testing.T) {
	cases := []struct {
		encoding string
		input    []byte
		want     string
	}{
		{"shift_jis", []byte{0xfc, 0xfc}, "�"},
		{"euc-kr", []byte{0xfe, 0xfe}, "�"},
		{"euc-jp", []byte{0xfe, 0xfe}, "�"},
		{"gb18030", []byte{0x84, 0x31, 0xa5, 0x30}, "�"},
		{"gb18030", []byte{0xfe, 0x39, 0xfe, 0x39}, "�"},
		{"gb18030", []byte{0xe3, 0x32, 0x9a, 0x35}, "\U0010ffff"},
		{"gbk", []byte{0x80}, "€"},
	}
	for _, entry := range cases {
		if got := string(decodeSplitLegacy(t, entry.encoding, entry.input, nil)); got != entry.want {
			t.Fatalf("%s % x: %q, want %q", entry.encoding, entry.input, got, entry.want)
		}
	}
}

func legacyTestBytes(random *rand.Rand, length int) []byte {
	data := make([]byte, length)
	for index := range data {
		switch roll := random.Intn(10); {
		case roll < 3:
			data[index] = byte(0x30 + random.Intn(10))
		case roll < 6:
			data[index] = byte(0x80 + random.Intn(0x80))
		default:
			data[index] = byte(random.Intn(256))
		}
	}
	return data
}

func allLegacyNames() []string {
	names := append([]string{}, multiByteNames...)
	names = append(names, "gbk")
	for _, name := range textEncodingNames {
		if isSingleByteEncoding(name) {
			names = append(names, name)
		}
	}
	return names
}

func TestRandomSplitsGiveTheWholeDecodeAndStayInsideTheBound(t *testing.T) {
	random := rand.New(rand.NewSource(7))
	for _, encoding := range allLegacyNames() {
		for round := 0; round < 150; round++ {
			data := legacyTestBytes(random, 1+random.Intn(300))
			whole := decodeSplitLegacy(t, encoding, data, nil)
			if len(whole) > 3*len(data)+3 {
				t.Fatalf("%s: %d bytes for %d", encoding, len(whole), len(data))
			}
			if !utf8.Valid(whole) {
				t.Fatalf("%s: invalid UTF-8 for % x", encoding, data)
			}
			var cuts []int
			at := 0
			for at < len(data) {
				at += 1 + random.Intn(4)
				if at < len(data) {
					cuts = append(cuts, at)
				}
			}
			if got := decodeSplitLegacy(t, encoding, data, cuts); !bytes.Equal(got, whole) {
				t.Fatalf("%s round %d: split differs for % x", encoding, round, data)
			}
		}
		invalid := bytes.Repeat([]byte{0xff}, 1000)
		if got := decodeSplitLegacy(t, encoding, invalid, nil); len(got) > 3003 {
			t.Fatalf("%s: %d bytes for 1000 invalid bytes", encoding, len(got))
		}
	}
}

func TestDecoderBoundCheck(t *testing.T) {
	if err := checkDecoderBound(9, 9); err != nil {
		t.Fatal(err)
	}
	if err := checkDecoderBound(10, 9); err == nil {
		t.Fatal("an output past the bound must fail")
	}
	if maxDecodedBytes(10, 3) != 39 || maxDecodedBytes(0, 0) != 0 {
		t.Fatal("the bound is 3 bytes for each input byte and each held byte")
	}
}

func TestTablesInflateOneTime(t *testing.T) {
	first, err := loadBig5()
	if err != nil {
		t.Fatal(err)
	}
	second, err := loadBig5()
	if err != nil {
		t.Fatal(err)
	}
	if &first[0] != &second[0] {
		t.Fatal("the table must load one time")
	}
	one, _ := singleByteTable("iso-8859-8")
	other, _ := singleByteTable("iso-8859-8-i")
	if one != other {
		t.Fatal("iso-8859-8-i must use the table of iso-8859-8")
	}
}

func TestDecodersShareTablesAcrossGoroutines(t *testing.T) {
	data := legacyTestBytes(rand.New(rand.NewSource(3)), 4096)
	want := decodeSplitLegacy(t, "gb18030", data, nil)
	done := make(chan []byte, 8)
	for worker := 0; worker < 8; worker++ {
		go func() {
			decoder, err := newLegacyDecoder("gb18030")
			if err != nil {
				done <- nil
				return
			}
			output, _ := decoder.decode(nil, data)
			output, _ = decoder.finish(output)
			done <- output
		}()
	}
	for worker := 0; worker < 8; worker++ {
		if got := <-done; !bytes.Equal(got, want) {
			t.Fatal("a decoder gave a different output")
		}
	}
}

func TestDecodingIsFlatInMemory(t *testing.T) {
	random := rand.New(rand.NewSource(5))
	chunk := legacyTestBytes(random, 64<<10)
	for _, encoding := range []string{"shift_jis", "gb18030", "big5", "euc-kr", "euc-jp", "windows-1250"} {
		decoder, err := newLegacyDecoder(encoding)
		if err != nil {
			t.Fatal(err)
		}
		var output []byte
		for warm := 0; warm < 3; warm++ {
			output, _ = decoder.decode(output[:0], chunk)
		}
		allocations := testing.AllocsPerRun(20, func() {
			output, _ = decoder.decode(output[:0], chunk)
		})
		if allocations != 0 {
			t.Fatalf("%s: %v allocations for each call after the warm-up", encoding, allocations)
		}
		if cap(output) > 3*len(chunk)+3*8 {
			t.Fatalf("%s: capacity %d for a chunk of %d", encoding, cap(output), len(chunk))
		}
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for round := 0; round < 512; round++ {
			output, _ = decoder.decode(output[:0], chunk)
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		if growth := int64(after.HeapAlloc) - int64(before.HeapAlloc); growth > 1<<20 {
			t.Fatalf("%s: the live heap grew by %d bytes after 32 MiB of input", encoding, growth)
		}
	}
}

func TestDecoderBinarySizeStaysSmall(t *testing.T) {
	total := len(deflatedJIS0208) + len(deflatedJIS0212) + len(deflatedGB18030) + len(deflatedGB18030Ranges) + len(deflatedBig5) + len(deflatedEUCKR)
	if total > 80<<10 {
		t.Fatalf("%d bytes of multi-byte tables", total)
	}
}

func FuzzLegacyDecoders(f *testing.F) {
	names := allLegacyNames()
	var vectors []decoderVector
	readDecodersJSON(f, "vectors.json", &vectors)
	for index, vector := range vectors {
		input, err := hex.DecodeString(vector.Hex)
		if err != nil {
			f.Fatal(err)
		}
		if index%3 == 0 {
			f.Add(uint8(index), input, uint8(len(input)/2))
		}
	}
	f.Add(uint8(2), []byte{0x81, 0x30, 0x81, 0x30, 0x81, 0x30, 0x41}, uint8(3))
	f.Add(uint8(2), []byte{0x84, 0x31, 0xa4, 0x39, 0x81, 0x30, 0x81}, uint8(5))
	f.Fuzz(func(t *testing.T, selector uint8, data []byte, split uint8) {
		encoding := names[int(selector)%len(names)]
		whole := decodeSplitLegacy(t, encoding, data, nil)
		if len(whole) > 3*len(data) {
			t.Fatalf("%s: %d bytes for %d", encoding, len(whole), len(data))
		}
		if !utf8.Valid(whole) {
			t.Fatalf("%s: invalid UTF-8", encoding)
		}
		var cuts []int
		if len(data) > 0 {
			cuts = append(cuts, int(split)%(len(data)+1))
		}
		if got := decodeSplitLegacy(t, encoding, data, cuts); !bytes.Equal(got, whole) {
			t.Fatalf("%s: a split at %v changes the output", encoding, cuts)
		}
		if got := decodeSplitLegacy(t, encoding, data, everyByteCuts(len(data))); !bytes.Equal(got, whole) {
			t.Fatalf("%s: one byte at a time changes the output", encoding)
		}
	})
}

func legacyBenchmarkInput(encoding string, size int) []byte {
	random := rand.New(rand.NewSource(1))
	data := make([]byte, 0, size+8)
	for len(data) < size {
		switch roll := random.Intn(20); {
		case roll < 3:
			data = append(data, byte(0x20+random.Intn(0x5f)))
		case encoding == "shift_jis":
			data = append(data, byte(0x88+random.Intn(0x10)), byte(0x40+random.Intn(0x3f)))
		case roll == 3:
			data = append(data, byte(0x81+random.Intn(0x7e)), byte(0x30+random.Intn(10)), byte(0x81+random.Intn(0x7e)), byte(0x30+random.Intn(10)))
		default:
			data = append(data, byte(0xb0+random.Intn(0x48)), byte(0xa1+random.Intn(0x5e)))
		}
	}
	return data
}

func benchmarkLegacyDecode(b *testing.B, encoding string) {
	data := legacyBenchmarkInput(encoding, 1<<20)
	decoder, err := newLegacyDecoder(encoding)
	if err != nil {
		b.Fatal(err)
	}
	var output []byte
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for round := 0; round < b.N; round++ {
		output, err = decoder.decode(output[:0], data)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLegacyDecodeShiftJIS(b *testing.B) { benchmarkLegacyDecode(b, "shift_jis") }
func BenchmarkLegacyDecodeGB18030(b *testing.B)  { benchmarkLegacyDecode(b, "gb18030") }
func BenchmarkLegacyDecodeBig5(b *testing.B)     { benchmarkLegacyDecode(b, "big5") }
func BenchmarkLegacyDecodeEUCJP(b *testing.B)    { benchmarkLegacyDecode(b, "euc-jp") }
func BenchmarkLegacyDecodeEUCKR(b *testing.B)    { benchmarkLegacyDecode(b, "euc-kr") }
func BenchmarkLegacyDecodeWindows1250(b *testing.B) {
	benchmarkLegacyDecode(b, "windows-1250")
}
