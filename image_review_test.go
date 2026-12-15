package xlsx

import (
	"bytes"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type endlessReader struct {
	head []byte
	read int64
}

func (r *endlessReader) Read(p []byte) (int, error) {
	count := 0
	if r.read < int64(len(r.head)) {
		count = copy(p, r.head[r.read:])
	}
	for index := count; index < len(p); index++ {
		p[index] = 0
	}
	r.read += int64(len(p))
	return len(p), nil
}

func TestImageFileReadStopsAtTheLimit(t *testing.T) {
	store := newImageStore(resolvedImageOptions{maxImageBytes: 1 << 20, maxImageFiles: 10, maxImageTotalBytes: 1 << 30, maxImages: 10, tempDir: t.TempDir()}, func(int) error { return nil })
	defer store.dispose()
	ingestion, err := store.newIngest("test")
	if err != nil {
		t.Fatal(err)
	}
	reader := &endlessReader{head: buildPNG(4, 4)}
	err = store.readBounded(reader, ingestion, "endless", "test")
	if imageErrorOf(t, err).Code != CodeImageTooLarge {
		t.Fatalf("error %v", err)
	}
	if reader.read > 1<<20+2*imageBlockSize {
		t.Fatalf("read %d bytes for a limit of %d", reader.read, 1<<20)
	}
}

func TestImageFileBiggerThanTheLimitFails(t *testing.T) {
	folder := t.TempDir()
	data := append(buildPNG(4, 4), make([]byte, 3<<20)...)
	path := writeFile(t, folder, "big.png", data)
	writer, err := NewWriter(io.Discard, Options{TempDir: folder, MaxImageBytes: 1 << 20, OnImageError: ImageErrorStop})
	if err != nil {
		t.Fatal(err)
	}
	if imageErrorOf(t, writer.WriteRows([]Row{plainImageRow(ImageFile(path))})).Code != CodeImageTooLarge {
		t.Fatal("code")
	}
	writer.Abort(nil)
}

func TestSharedImageBytesAcrossWriters(t *testing.T) {
	logo := ImageBytes(buildPNG(5, 5))
	var wg sync.WaitGroup
	failures := make(chan string, 12)
	for goroutine := 0; goroutine < 12; goroutine++ {
		wg.Add(1)
		go func(others int) {
			defer wg.Done()
			for round := 0; round < 4; round++ {
				var out bytes.Buffer
				writer, err := NewWriter(&out, Options{TempDir: t.TempDir()})
				if err != nil {
					failures <- err.Error()
					return
				}
				for other := 0; other < others; other++ {
					if err := writer.WriteRows([]Row{plainImageRow(ImageBytes(buildPNG(6+other, 6)))}); err != nil {
						failures <- err.Error()
						return
					}
				}
				for row := 0; row < 50; row++ {
					if err := writer.WriteRows([]Row{plainImageRow(logo)}); err != nil {
						failures <- err.Error()
						return
					}
				}
				result, err := writer.Close()
				if err != nil {
					failures <- err.Error()
					return
				}
				if result.Images != 50+others {
					failures <- "wrong picture count"
					return
				}
				media := 0
				for name := range unzipAll(t, out.Bytes()) {
					if strings.HasPrefix(name, "xl/media/") {
						media++
					}
				}
				if media != 1+others {
					failures <- "wrong media count"
					return
				}
			}
		}(goroutine % 2 * 5)
	}
	wg.Wait()
	close(failures)
	for failure := range failures {
		t.Fatal(failure)
	}
}

func TestBytesSourceIsNeverWritten(t *testing.T) {
	source := ImageBytes(buildPNG(5, 5))
	before := *source.(*bytesSource)
	writer, _ := NewWriter(io.Discard, Options{TempDir: t.TempDir()})
	mustWriteRows(t, writer, plainImageRow(source))
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	after := *source.(*bytesSource)
	if len(before.data) != len(after.data) || &before.data[0] != &after.data[0] {
		t.Fatal("the source changed")
	}
}

func TestBytesCacheHasAnUpperBound(t *testing.T) {
	writer, _ := NewWriter(io.Discard, Options{TempDir: t.TempDir(), MaxImageFiles: 3})
	for range 10 {
		mustWriteRows(t, writer, plainImageRow(ImageBytes(buildPNG(5, 5))))
	}
	if size := len(writer.workbook.images.bytesCache); size > 3 {
		t.Fatalf("cache has %d entries", size)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPictureExtentStaysInsideTheDrawingMaximum(t *testing.T) {
	const maximum = 27273042316900
	build := buildImages(t, Options{}, func(writer *Writer) {
		if err := writer.AddImage(ImageBytes(buildPNG(1, 65535)), "A1", WithImageSize(65535, 0)); err != nil {
			t.Fatal(err)
		}
	})
	match := regexp.MustCompile(`<xdr:ext cx="(\d+)" cy="(\d+)"`).FindSubmatch(build.parts["xl/drawings/drawing1.xml"])
	if match == nil {
		t.Fatal("no extent")
	}
	cx, _ := strconv.ParseInt(string(match[1]), 10, 64)
	cy, _ := strconv.ParseInt(string(match[2]), 10, 64)
	if cx != 65535*emuPerPixel || cy != 65535*emuPerPixel || cx > maximum || cy > maximum {
		t.Fatalf("extent %d by %d", cx, cy)
	}
}

func TestRequestedSizeClampsEachSide(t *testing.T) {
	cases := []struct {
		naturalWidth, naturalHeight, width, height int
		want                                       pixelSize
	}{
		{1, 65535, 65535, 0, pixelSize{65535, 65535}},
		{65535, 1, 0, 65535, pixelSize{65535, 65535}},
		{2, 65535, 65535, 0, pixelSize{65535, 65535}},
		{65535, 65535, 0, 0, pixelSize{65535, 65535}},
		{1, 3, 70000, 5, pixelSize{65535, 5}},
		{1, 3, 5, 70000, pixelSize{5, 65535}},
		{3, 2, 0, 0, pixelSize{3, 2}},
		{10, 20, 5, 0, pixelSize{5, 10}},
	}
	for _, c := range cases {
		if got := requestedSize(c.naturalWidth, c.naturalHeight, c.width, c.height); got != c.want {
			t.Fatalf("%+v: got %+v", c, got)
		}
	}
}

func TestPixelMathDoesNotOverflow(t *testing.T) {
	if got := fitBox(65535, 65535, 65534, 65534); got != (pixelSize{65534, 65534}) {
		t.Fatalf("fitBox %+v", got)
	}
	if got := fitBox(65535, 1, 40000, 65535); got != (pixelSize{40000, 1}) {
		t.Fatalf("fitBox wide %+v", got)
	}
	if got := fitWidth(65535, 65535, 40000); got != (pixelSize{40000, 40000}) {
		t.Fatalf("fitWidth %+v", got)
	}
	if got := scaledSide(65535, 65535, 1); got != 65535 {
		t.Fatalf("scaledSide %d", got)
	}
	if got := requestedSize(1, 65535, 65535, 0); got != (pixelSize{65535, 65535}) {
		t.Fatalf("requestedSize %+v", got)
	}
}
