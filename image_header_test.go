package xlsx

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func headerVerdict(parse func() (imageInfo, *imageHeaderError)) string {
	info, failure := parse()
	if failure != nil {
		return string(failure.code) + ":" + failure.message
	}
	return fmt.Sprintf("%s:%dx%d", info.kind.extension(), info.width, info.height)
}

func oneShotVerdict(data []byte) string {
	return headerVerdict(func() (imageInfo, *imageHeaderError) { return readImageHeader(data) })
}

func chunkedVerdict(data []byte, random *rand.Rand) string {
	return headerVerdict(func() (imageInfo, *imageHeaderError) {
		var parser imageHeaderParser
		for offset := 0; offset < len(data); {
			size := 1 + random.Intn(40)
			if random.Intn(4) == 0 {
				size = 1
			}
			end := min(offset+size, len(data))
			if failure := parser.push(data[offset:end]); failure != nil {
				return imageInfo{}, failure
			}
			offset = end
		}
		return parser.finish()
	})
}

func expectHeaderError(t *testing.T, data []byte, code ImageErrorCode, pattern string) {
	t.Helper()
	_, failure := readImageHeader(data)
	if failure == nil {
		t.Fatalf("want %s %q, got no error for %x", code, pattern, data)
	}
	if failure.code != code || !regexp.MustCompile(pattern).MatchString(failure.message) {
		t.Fatalf("want %s %q, got %s %q", code, pattern, failure.code, failure.message)
	}
}

func expectHeader(t *testing.T, data []byte, want imageInfo) {
	t.Helper()
	info, failure := readImageHeader(data)
	if failure != nil {
		t.Fatalf("unexpected error %v", failure)
	}
	if info != want {
		t.Fatalf("got %+v, want %+v", info, want)
	}
}

var startOfImage = []byte{0xff, 0xd8}

func joined(parts ...[]byte) []byte {
	return bytes.Join(parts, nil)
}

func TestHeaderPNG(t *testing.T) {
	expectHeader(t, buildPNG(7, 5), imageInfo{imagePNG, 7, 5})
	expectHeader(t, buildPNGHeader(pngWithSize(65535, 1)), imageInfo{imagePNG, 65535, 1})
}

func TestHeaderPNGDepthAndColorType(t *testing.T) {
	valid := map[byte][]byte{0: {1, 2, 4, 8, 16}, 2: {8, 16}, 3: {1, 2, 4, 8}, 4: {8, 16}, 6: {8, 16}}
	for colorType := byte(0); colorType < 8; colorType++ {
		for _, depth := range []byte{0, 1, 2, 3, 4, 8, 12, 16, 32} {
			data := buildPNGHeader(pngOptions{colorType: colorType, depth: depth, hasColor: true, hasDepth: true})
			if bytes.IndexByte(valid[colorType], depth) >= 0 {
				if info, failure := readImageHeader(data); failure != nil || info.width != 3 {
					t.Fatalf("colorType %d depth %d refused", colorType, depth)
				}
				continue
			}
			expectHeaderError(t, data, CodeBadImage, "bit depth")
		}
	}
}

func TestHeaderPNGFields(t *testing.T) {
	expectHeader(t, buildPNGHeader(pngOptions{interlace: 1}), imageInfo{imagePNG, 3, 2})
	expectHeaderError(t, buildPNGHeader(pngOptions{interlace: 2}), CodeBadImage, "interlace")
	expectHeaderError(t, buildPNGHeader(pngOptions{compression: 1}), CodeBadImage, "compression")
	expectHeaderError(t, buildPNGHeader(pngOptions{filter: 1}), CodeBadImage, "filter")
	expectHeaderError(t, buildPNGHeader(pngOptions{corruptCRC: true}), CodeBadImage, "checksum")
	expectHeaderError(t, buildPNGHeader(pngOptions{ihdrLength: 12, hasLength: true}), CodeBadImage, "length is not 13")
	expectHeaderError(t, buildPNGHeader(pngOptions{ihdrLength: 14, hasLength: true}), CodeBadImage, "length is not 13")
	expectHeaderError(t, buildPNGHeader(pngWithSize(0, 2)), CodeBadImage, "width and height")
	expectHeaderError(t, buildPNGHeader(pngWithSize(3, 0)), CodeBadImage, "width and height")
	expectHeaderError(t, buildPNGHeader(pngWithSize(65536, 2)), CodeBadImage, "width and height")
	expectHeaderError(t, buildPNGHeader(pngWithSize(3, 0x80000000)), CodeBadImage, "width and height")
}

func TestHeaderPNGChunkAndTruncation(t *testing.T) {
	data := buildPNGHeader(pngOptions{})
	wrong := bytes.Clone(data)
	wrong[12] = 0x58
	expectHeaderError(t, wrong, CodeBadImage, "IHDR")
	expectHeaderError(t, data[:32], CodeBadImage, "PNG data ends")
	expectHeaderError(t, data[:5], CodeBadImage, "PNG data ends")
}

func TestHeaderJPEGFrameTypes(t *testing.T) {
	for _, marker := range []byte{0xc0, 0xc1, 0xc2} {
		expectHeader(t, buildJPEG(300, 200, marker), imageInfo{imageJPEG, 300, 200})
	}
	for _, marker := range []byte{0xc3, 0xc5, 0xc6, 0xc7, 0xc9, 0xca, 0xcb, 0xcd, 0xce, 0xcf} {
		expectHeaderError(t, joined(startOfImage, jpegFrame(marker, 4, 4, 3, 8)), CodeUnsupportedImage, "JPEG")
	}
	expectHeaderError(t, joined(startOfImage, jpegFrame(0xc3, 4, 4, 3, 8)), CodeUnsupportedImage, "Lossless")
	expectHeaderError(t, joined(startOfImage, jpegFrame(0xc9, 4, 4, 3, 8)), CodeUnsupportedImage, "Arithmetic")
	expectHeaderError(t, joined(startOfImage, jpegFrame(0xc5, 4, 4, 3, 8)), CodeUnsupportedImage, "Hierarchical")
}

func TestHeaderJPEGSkippedSegments(t *testing.T) {
	skipped := joined(jpegSegment(0xc4, []byte{0, 1, 2}), jpegSegment(0xcc, []byte{1, 2}), jpegSegment(0xc8, nil))
	expectHeader(t, joined(startOfImage, skipped, jpegFrame(0xc0, 9, 8, 3, 8)), imageInfo{imageJPEG, 9, 8})
	filled := joined(startOfImage, []byte{0xff, 0xff, 0xff}, jpegSegment(0xe1, bytes.Repeat([]byte{0xff}, 1000)), []byte{0xff, 0xff}, jpegSegment(0xed, nil), jpegFrame(0xc0, 12, 34, 1, 8))
	expectHeader(t, filled, imageInfo{imageJPEG, 12, 34})
}

func TestHeaderJPEGInvalidMarkers(t *testing.T) {
	for _, marker := range []byte{0x00, 0xd0, 0xd7, 0x01, 0xd8} {
		expectHeaderError(t, joined(startOfImage, []byte{0xff, marker}), CodeBadImage, "not valid")
	}
	expectHeaderError(t, joined(startOfImage, []byte{0xff, 0xd9}), CodeBadImage, "before the frame")
	expectHeaderError(t, joined(startOfImage, []byte{0x12}), CodeBadImage, "marker is missing")
	expectHeaderError(t, joined(startOfImage, []byte{0xff, 0xe0, 0x00, 0x01}), CodeBadImage, "segment length")
	expectHeaderError(t, joined(startOfImage, []byte{0xff, 0xe0, 0x00, 0x00}), CodeBadImage, "segment length")
	expectHeaderError(t, joined(startOfImage, jpegSegment(0xda, []byte{1, 2, 3})), CodeBadImage, "before the frame")
}

func TestHeaderJPEGTruncated(t *testing.T) {
	full := joined(startOfImage, jpegSegment(0xe0, []byte{1, 2, 3, 4}), jpegFrame(0xc0, 5, 6, 3, 8))
	for length := 2; length < 20; length++ {
		expectHeaderError(t, full[:length], CodeBadImage, "JPEG data ends")
	}
	expectHeader(t, full, imageInfo{imageJPEG, 5, 6})
}

func TestHeaderJPEGFrameFields(t *testing.T) {
	for _, components := range []int{1, 3, 4} {
		if _, failure := readImageHeader(joined(startOfImage, jpegFrame(0xc0, 2, 2, components, 8))); failure != nil {
			t.Fatalf("%d components refused", components)
		}
	}
	for _, components := range []int{2, 0, 5} {
		expectHeaderError(t, joined(startOfImage, jpegFrame(0xc0, 2, 2, components, 8)), CodeBadImage, "component count")
	}
	mismatch := joined(startOfImage, jpegFrame(0xc0, 2, 2, 3, 8))
	mismatch[5] = 18
	expectHeaderError(t, mismatch, CodeBadImage, "frame header length")
	for _, precision := range []byte{8, 12} {
		if _, failure := readImageHeader(joined(startOfImage, jpegFrame(0xc1, 2, 2, 3, precision))); failure != nil {
			t.Fatalf("precision %d refused", precision)
		}
	}
	for _, precision := range []byte{0, 1, 7, 9, 16} {
		expectHeaderError(t, joined(startOfImage, jpegFrame(0xc0, 2, 2, 3, precision)), CodeBadImage, "precision")
	}
	expectHeaderError(t, joined(startOfImage, jpegFrame(0xc0, 0, 2, 3, 8)), CodeBadImage, "at least 1")
	expectHeaderError(t, joined(startOfImage, jpegFrame(0xc0, 2, 0, 3, 8)), CodeBadImage, "at least 1")
}

func TestHeaderGIF(t *testing.T) {
	expectHeader(t, buildGIF(300, 258, "87a"), imageInfo{imageGIF, 300, 258})
	expectHeader(t, buildGIF(1, 1, "89a"), imageInfo{imageGIF, 1, 1})
	expectHeaderError(t, buildGIF(0, 5, "89a"), CodeBadImage, "GIF width")
	expectHeaderError(t, buildGIF(5, 0, "89a"), CodeBadImage, "GIF width")
	expectHeaderError(t, buildGIF(5, 5, "89a")[:9], CodeBadImage, "GIF data ends")
	expectHeaderError(t, []byte("GIF88a...."), CodeBadImage, "not recognized")
}

func TestHeaderRefusedAndUnknownFormats(t *testing.T) {
	riff := func(tag string) []byte { return joined([]byte("RIFF"), []byte{1, 2, 3, 4}, []byte(tag)) }
	expectHeaderError(t, riff("WEBP"), CodeUnsupportedImage, "WebP.*PNG")
	expectHeaderError(t, riff("WAVE"), CodeBadImage, "not recognized")
	expectHeaderError(t, []byte{'B', 'M', 0, 0}, CodeUnsupportedImage, "BMP")
	expectHeaderError(t, []byte{0x49, 0x49, 0x2a, 0x00, 8}, CodeUnsupportedImage, "TIFF")
	expectHeaderError(t, []byte{0x4d, 0x4d, 0x00, 0x2a, 8}, CodeUnsupportedImage, "TIFF")
	expectHeaderError(t, []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), CodeUnsupportedImage, "SVG")
	expectHeaderError(t, []byte(`<?xml version="1.0"?><svg/>`), CodeUnsupportedImage, "SVG")
	expectHeaderError(t, []byte("<html>"), CodeBadImage, "not recognized")
	expectHeaderError(t, nil, CodeBadImage, "empty")
	expectHeaderError(t, []byte{0x00, 0x01, 0x02}, CodeBadImage, "not recognized")
	expectHeaderError(t, []byte{0x89, 0x50}, CodeBadImage, "PNG data ends")
	expectHeaderError(t, []byte{0xff}, CodeBadImage, "JPEG data ends")
	expectHeaderError(t, []byte{0x47, 0x49}, CodeBadImage, "GIF data ends")
	expectHeaderError(t, []byte{0x49, 0x49}, CodeBadImage, "not recognized")
}

func TestHeaderOneBytePushesMatchOnePush(t *testing.T) {
	for _, data := range [][]byte{buildPNG(9, 4), buildJPEG(640, 480, 0xc2), buildGIF(20, 10, "89a")} {
		var parser imageHeaderParser
		for index := range data {
			if failure := parser.push(data[index : index+1]); failure != nil {
				t.Fatal(failure)
			}
		}
		info, failure := parser.finish()
		want, _ := readImageHeader(data)
		if failure != nil || info != want {
			t.Fatalf("got %+v %v, want %+v", info, failure, want)
		}
	}
}

func TestHeaderPushAfterDoneAndAfterFailure(t *testing.T) {
	var parser imageHeaderParser
	if failure := parser.push(buildGIF(2, 3, "89a")); failure != nil {
		t.Fatal(failure)
	}
	if failure := parser.push(make([]byte, 1000)); failure != nil {
		t.Fatal(failure)
	}
	if info, _ := parser.finish(); info != (imageInfo{imageGIF, 2, 3}) {
		t.Fatalf("got %+v", info)
	}
	var broken imageHeaderParser
	if broken.push([]byte{0, 0}) == nil || broken.push([]byte{1}) == nil {
		t.Fatal("a failed parser must fail again")
	}
	if _, failure := broken.finish(); failure == nil {
		t.Fatal("finish must fail after a failure")
	}
}

func TestHeaderSixteenMiBOfSegmentsRunsInLinearTime(t *testing.T) {
	segment := jpegSegment(0xe1, bytes.Repeat([]byte{0x41}, 65533))
	frame := buildJPEG(20, 10, 0xc0)[2:]
	total := 16 * 1024 * 1024
	data := append([]byte{0xff, 0xd8}, bytes.Repeat(segment, total/len(segment))...)
	data = append(data, frame...)
	started := time.Now()
	expectHeader(t, data, imageInfo{imageJPEG, 20, 10})
	var parser imageHeaderParser
	for position := 0; position < len(data); position += 4096 {
		if failure := parser.push(data[position:min(position+4096, len(data))]); failure != nil {
			t.Fatal(failure)
		}
	}
	if info, _ := parser.finish(); info.width != 20 {
		t.Fatalf("got %+v", info)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("took %v", elapsed)
	}
}

type headerCorpusEntry struct {
	Hex     string `json:"hex"`
	Verdict string `json:"verdict"`
}

func loadHeaderCorpus(t testing.TB) []headerCorpusEntry {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", "conformance", "image-header-corpus.json"))
	if err != nil {
		t.Fatal(err)
	}
	var corpus []headerCorpusEntry
	if err := json.Unmarshal(content, &corpus); err != nil {
		t.Fatal(err)
	}
	return corpus
}

func TestHeaderVerdictsMatchNpm(t *testing.T) {
	corpus := loadHeaderCorpus(t)
	random := rand.New(rand.NewSource(7))
	counts := map[string]int{}
	for index, entry := range corpus {
		data, err := hex.DecodeString(entry.Hex)
		if err != nil {
			t.Fatal(err)
		}
		if got := oneShotVerdict(data); got != entry.Verdict {
			t.Fatalf("input %d %s: got %q, want %q", index, entry.Hex, got, entry.Verdict)
		}
		if got := chunkedVerdict(data, random); got != entry.Verdict {
			t.Fatalf("input %d %s chunked: got %q, want %q", index, entry.Hex, got, entry.Verdict)
		}
		counts[strings.SplitN(entry.Verdict, ":", 2)[0]]++
	}
	if len(corpus) < 5000 || counts["png"] == 0 || counts["jpeg"] == 0 || counts["gif"] == 0 || counts["BAD_IMAGE"] == 0 || counts["UNSUPPORTED_IMAGE"] == 0 {
		t.Fatalf("the corpus is too small or lacks a verdict: %d %v", len(corpus), counts)
	}
}

func headerSeeds() [][]byte {
	return [][]byte{
		buildPNG(5, 4), buildPNG(300, 200), buildJPEG(640, 480, 0xc0), buildJPEG(8, 8, 0xc2), buildGIF(10, 20, "89a"), buildGIF(3, 3, "87a"),
		buildPNGHeader(pngOptions{corruptCRC: true}), buildPNGHeader(pngOptions{interlace: 2}),
		joined(startOfImage, jpegFrame(0xc3, 4, 4, 3, 8)), joined(startOfImage, []byte{0xff, 0xff, 0xff, 0xff, 0xe0, 0, 2}),
		[]byte("RIFF\x01\x02\x03\x04WEBP"), []byte("<svg"), []byte("BM"), nil,
	}
}

func FuzzImageHeader(f *testing.F) {
	for _, seed := range headerSeeds() {
		f.Add(seed, int64(1))
	}
	for index, entry := range loadHeaderCorpus(f) {
		if index%40 != 0 {
			continue
		}
		data, err := hex.DecodeString(entry.Hex)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data, int64(index))
	}
	f.Fuzz(func(t *testing.T, data []byte, seed int64) {
		want := oneShotVerdict(data)
		random := rand.New(rand.NewSource(seed))
		for range 2 {
			if got := chunkedVerdict(data, random); got != want {
				t.Fatalf("one shot %q, chunked %q, input %x", want, got, data)
			}
		}
		var parser imageHeaderParser
		for index := range data {
			if failure := parser.push(data[index : index+1]); failure != nil {
				break
			}
		}
		if got := headerVerdict(parser.finish); got != want {
			t.Fatalf("one shot %q, byte by byte %q, input %x", want, got, data)
		}
	})
}
