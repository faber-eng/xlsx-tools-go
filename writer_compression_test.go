package xlsx

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"
)

type compressionWorkload struct {
	name    string
	options Options
	write   func(t *testing.T, writer *Writer)
	sha256  string
}

func compressionWorkloads() []compressionWorkload {
	return []compressionWorkload{
		{name: "plain", write: func(t *testing.T, writer *Writer) {
			mustWriteRows(t, writer, syncTestRows(4000, 0)...)
		}, sha256: "f572e7e13df23782dca94fede2e8a86d8d53ca09c8f632db5c89a47c682573d7"},
		{name: "several sheets", write: func(t *testing.T, writer *Writer) {
			mustWriteRows(t, writer, syncTestRows(1500, 0)...)
			if err := writer.AddSheet("Second"); err != nil {
				t.Fatal(err)
			}
			mustWriteRows(t, writer, syncTestRows(1500, 9)...)
		}, sha256: "7c53460bfb367525c1072670587e7d8f2f68b20fb336e3bbe03a4cb80848d23e"},
		{name: "images", write: func(t *testing.T, writer *Writer) {
			for index := range 60 {
				picture := colorPNG(4, 4, byte(index), byte(index>>8), 5)
				mustWriteRows(t, writer, Row{Cells: []Cell{{Value: Int(int64(index))}, {Image: Image(ImageBytes(picture))}}})
			}
			mustWriteRows(t, writer, syncTestRows(1500, 0)...)
		}, sha256: "d6b4b69f4b20ed0fc7e9019d0e71f5d87ef1c8fa024387e06b1e1fe1c87ba49a"},
	}
}

func buildCompressionWorkload(t *testing.T, workload compressionWorkload, options Options) []byte {
	t.Helper()
	options.TempDir = t.TempDir()
	options.Location = time.UTC
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	if err != nil {
		t.Fatal(err)
	}
	workload.write(t, writer)
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func entriesDigest(t *testing.T, file []byte) string {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.New()
	for _, entry := range archive.File {
		content, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(content)
		content.Close()
		if err != nil {
			t.Fatal(err)
		}
		body = withOldSpaceAttributes(body)
		if strings.HasPrefix(entry.Name, "xl/media/") {
			body = nil
		}
		fmt.Fprintf(digest, "%s\x00%d\x00%d\x00%s\x00%d\x00", entry.Name, entry.Method, entry.Flags, entry.Modified.UTC().Format(time.RFC3339), len(body))
		digest.Write(body)
	}
	return hex.EncodeToString(digest.Sum(nil))
}

func TestDefaultCompressionKeepsTheEntriesOfVersion0150(t *testing.T) {
	for _, workload := range compressionWorkloads() {
		for _, async := range []bool{false, true} {
			if got := entriesDigest(t, buildCompressionWorkload(t, workload, Options{Async: async, Compression: CompressionDefault})); got != workload.sha256 {
				t.Errorf("%s async=%v: sha256 %s, want %s", workload.name, async, got, workload.sha256)
			}
		}
	}
}

func TestFastCompressionGivesTheSameRowsInALargerFile(t *testing.T) {
	for _, workload := range compressionWorkloads() {
		for _, async := range []bool{false, true} {
			normal := buildCompressionWorkload(t, workload, Options{Async: async})
			fast := buildCompressionWorkload(t, workload, Options{Async: async, Compression: CompressionFast})
			if bytes.Equal(normal, fast) {
				t.Fatalf("%s async=%v: fast compression gave the bytes of default compression", workload.name, async)
			}
			if len(fast) <= len(normal) {
				t.Errorf("%s async=%v: fast file has %d bytes, default file has %d bytes", workload.name, async, len(fast), len(normal))
			}
			if !reflect.DeepEqual(readAllRows(t, normal), readAllRows(t, fast)) {
				t.Errorf("%s async=%v: the rows differ", workload.name, async)
			}
			checkEveryEntryOpens(t, fast)
		}
	}
}

func checkEveryEntryOpens(t *testing.T, content []byte) {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range archive.File {
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(io.Discard, reader); err != nil {
			t.Fatalf("%s: %v", entry.Name, err)
		}
		if err := reader.Close(); err != nil {
			t.Fatalf("%s: %v", entry.Name, err)
		}
	}
}

func TestFastCompressionAppliesToEverySheet(t *testing.T) {
	workload := compressionWorkloads()[1]
	options := Options{Compression: CompressionFast}
	sizes := map[string]uint64{}
	for _, mode := range []Compression{CompressionDefault, CompressionFast} {
		options.Compression = mode
		content := buildCompressionWorkload(t, workload, options)
		archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range archive.File {
			if strings.HasPrefix(entry.Name, "xl/worksheets/") {
				key := entry.Name
				if mode == CompressionFast {
					if sizes[key] >= entry.CompressedSize64 {
						t.Errorf("%s: fast size %d is not above default size %d", key, entry.CompressedSize64, sizes[key])
					}
				} else {
					sizes[key] = entry.CompressedSize64
				}
			}
		}
	}
	if len(sizes) != 2 {
		t.Fatalf("found %d sheet entries, want 2", len(sizes))
	}
}

func TestBadCompressionIsAnError(t *testing.T) {
	bad := Options{Compression: Compression(2)}
	if _, err := NewWriter(io.Discard, bad); err == nil || !strings.Contains(err.Error(), "xlsx: compression must be CompressionDefault or CompressionFast") {
		t.Errorf("NewWriter: %v", err)
	}
	if _, err := CreateFile(t.TempDir()+"/bad.xlsx", bad); err == nil {
		t.Error("CreateFile: no error")
	}
	if err := Convert(io.Discard, "<table><tr><td>a</td></tr></table>", bad); err == nil {
		t.Error("Convert: no error")
	}
	_, csvErr := CSVToXlsx(strings.NewReader("a,b\n1,2\n"), io.Discard, CSVToXlsxOptions{Writer: bad})
	_, jsonErr := JSONToXlsx(strings.NewReader(`[{"a":1}]`), io.Discard, JSONToXlsxOptions{Writer: bad})
	for name, err := range map[string]error{"CSVToXlsx": csvErr, "JSONToXlsx": jsonErr} {
		var convertErr *ConvertError
		if !errors.As(err, &convertErr) || convertErr.Code != ConvertBadOption {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestConversionsAcceptFastCompression(t *testing.T) {
	csvText := "name,amount\n"
	for range 3000 {
		csvText += "Customer,12.5\n"
	}
	var normal, fast bytes.Buffer
	if _, err := CSVToXlsx(strings.NewReader(csvText), &normal, CSVToXlsxOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := CSVToXlsx(strings.NewReader(csvText), &fast, CSVToXlsxOptions{Writer: Options{Compression: CompressionFast}}); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(normal.Bytes(), fast.Bytes()) {
		t.Fatal("CSVToXlsx ignores Compression")
	}
	if !reflect.DeepEqual(readAllRows(t, normal.Bytes()), readAllRows(t, fast.Bytes())) {
		t.Fatal("the rows differ")
	}
	jsonText := "["
	for index := range 3000 {
		if index > 0 {
			jsonText += ","
		}
		jsonText += `{"name":"Customer","amount":12.5}`
	}
	jsonText += "]"
	normal.Reset()
	fast.Reset()
	if _, err := JSONToXlsx(strings.NewReader(jsonText), &normal, JSONToXlsxOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := JSONToXlsx(strings.NewReader(jsonText), &fast, JSONToXlsxOptions{Writer: Options{Compression: CompressionFast}}); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(normal.Bytes(), fast.Bytes()) {
		t.Fatal("JSONToXlsx ignores Compression")
	}
	if !reflect.DeepEqual(readAllRows(t, normal.Bytes()), readAllRows(t, fast.Bytes())) {
		t.Fatal("the rows differ")
	}
}
