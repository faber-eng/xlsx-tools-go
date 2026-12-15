package xlsx

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type pngOptions struct {
	width       uint32
	height      uint32
	depth       byte
	colorType   byte
	compression byte
	filter      byte
	interlace   byte
	ihdrLength  int
	corruptCRC  bool
	hasSize     bool
	hasDepth    bool
	hasColor    bool
	hasLength   bool
}

func u32(value uint32) []byte {
	bytes := make([]byte, 4)
	binary.BigEndian.PutUint32(bytes, value)
	return bytes
}

func pngChunk(kind string, data []byte, length int) []byte {
	body := append([]byte(kind), data...)
	var chunk []byte
	chunk = append(chunk, u32(uint32(length))...)
	chunk = append(chunk, body...)
	return append(chunk, u32(crc32.ChecksumIEEE(body))...)
}

func buildPNGHeader(options pngOptions) []byte {
	width, height, depth, colorType := uint32(3), uint32(2), byte(8), byte(2)
	if options.hasSize {
		width, height = options.width, options.height
	}
	if options.hasDepth {
		depth = options.depth
	}
	if options.hasColor {
		colorType = options.colorType
	}
	var data []byte
	data = append(data, u32(width)...)
	data = append(data, u32(height)...)
	data = append(data, depth, colorType, options.compression, options.filter, options.interlace)
	length := len(data)
	if options.hasLength {
		length = options.ihdrLength
	}
	chunk := pngChunk("IHDR", data, length)
	if options.corruptCRC {
		chunk[len(chunk)-1] ^= 0xff
	}
	return append([]byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}, chunk...)
}

func pngWithSize(width, height uint32) pngOptions {
	return pngOptions{width: width, height: height, hasSize: true}
}

func deflate(data []byte) []byte {
	var out bytes.Buffer
	writer := zlib.NewWriter(&out)
	writer.Write(data)
	writer.Close()
	return out.Bytes()
}

func colorPNG(width, height int, red, green, blue byte) []byte {
	rowLength := 1 + width*3
	raw := make([]byte, rowLength*height)
	for row := 0; row < height; row++ {
		for column := 0; column < width; column++ {
			offset := row*rowLength + 1 + column*3
			raw[offset], raw[offset+1], raw[offset+2] = red, green, blue
		}
	}
	var out []byte
	out = append(out, buildPNGHeader(pngWithSize(uint32(width), uint32(height)))...)
	out = append(out, pngChunk("IDAT", deflate(raw), len(deflate(raw)))...)
	return append(out, pngChunk("IEND", nil, 0)...)
}

func buildPNG(width, height int) []byte {
	return colorPNG(width, height, 0x7f, 0x7f, 0x7f)
}

func jpegSegment(marker byte, payload []byte) []byte {
	length := len(payload) + 2
	return append([]byte{0xff, marker, byte(length >> 8), byte(length)}, payload...)
}

func jpegFrame(marker byte, width, height, components int, precision byte) []byte {
	payload := []byte{precision, byte(height >> 8), byte(height), byte(width >> 8), byte(width), byte(components)}
	for component := 0; component < components; component++ {
		payload = append(payload, byte(component+1), 0x11, 0)
	}
	return jpegSegment(marker, payload)
}

func buildJPEG(width, height int, marker byte) []byte {
	app0 := jpegSegment(0xe0, []byte{0x4a, 0x46, 0x49, 0x46, 0, 1, 1, 0, 0, 1, 0, 1, 0, 0})
	quantization := jpegSegment(0xdb, append([]byte{0}, bytes.Repeat([]byte{16}, 64)...))
	scan := jpegSegment(0xda, []byte{3, 1, 0, 2, 0x11, 3, 0x11, 0, 63, 0})
	out := []byte{0xff, 0xd8}
	out = append(out, app0...)
	out = append(out, quantization...)
	out = append(out, jpegFrame(marker, width, height, 3, 8)...)
	out = append(out, scan...)
	return append(out, 0x12, 0x34, 0xff, 0xd9)
}

func buildGIF(width, height int, version string) []byte {
	out := []byte("GIF" + version)
	out = append(out, byte(width), byte(width>>8), byte(height), byte(height>>8), 0x80, 0, 0, 0, 0, 0, 255, 255, 255, 0x3b)
	return out
}

func noisePNG(width, height int, seed uint32) []byte {
	state := seed*2654435761 + 1
	rowLength := 1 + width*3
	raw := make([]byte, rowLength*height)
	for index := range raw {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		if index%rowLength != 0 {
			raw[index] = byte(state)
		}
	}
	var out []byte
	out = append(out, buildPNGHeader(pngWithSize(uint32(width), uint32(height)))...)
	compressed := deflate(raw)
	out = append(out, pngChunk("IDAT", compressed, len(compressed))...)
	return append(out, pngChunk("IEND", nil, 0)...)
}

func unzipAll(t testing.TB, content []byte) map[string][]byte {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	parts := make(map[string][]byte)
	for _, file := range archive.File {
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		parts[file.Name], err = io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	return parts
}

func partNames(parts map[string][]byte) []string {
	names := make([]string, 0, len(parts))
	for name := range parts {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func mediaNames(parts map[string][]byte) []string {
	var names []string
	for _, name := range partNames(parts) {
		if strings.HasPrefix(name, "xl/media/") {
			names = append(names, name)
		}
	}
	return names
}

func leftovers(t testing.TB, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

type imageBuild struct {
	parts  map[string][]byte
	result Result
	bytes  []byte
}

func buildImages(t testing.TB, options Options, write func(writer *Writer)) imageBuild {
	t.Helper()
	var out bytes.Buffer
	writer, err := NewWriter(&out, options)
	if err != nil {
		t.Fatal(err)
	}
	write(writer)
	result, err := writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	return imageBuild{parts: unzipAll(t, out.Bytes()), result: result, bytes: out.Bytes()}
}

func imageRow(source ImageSource, size [2]int, alt string, value string) Row {
	image := Image(source)
	if size != [2]int{} {
		image = image.WithSize(size[0], size[1])
	}
	if alt != "" {
		image = image.WithAlt(alt)
	}
	return Row{Cells: []Cell{{Value: Text(value)}, {Value: Text(""), Image: image}}}
}

func plainImageRow(source ImageSource) Row {
	return imageRow(source, [2]int{}, "", "")
}

func writeFile(t testing.TB, folder, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(folder, name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func mustWriteRows(t testing.TB, writer *Writer, rows ...Row) {
	t.Helper()
	if err := writer.WriteRows(rows); err != nil {
		t.Fatal(err)
	}
}
