package xlsx

import (
	"archive/zip"
	"bytes"
	"io"
	"runtime"
	"testing"
)

func heapAfterCollection() uint64 {
	runtime.GC()
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}

func TestImageMemoryStaysFlat(t *testing.T) {
	const batchRows = 1000
	const batches = 200
	const imageEvery = 10
	const distinct = 5000
	folder := t.TempDir()
	writer, err := NewWriter(io.Discard, Options{TempDir: folder})
	if err != nil {
		t.Fatal(err)
	}
	pictures := make([][]byte, distinct)
	for number := range pictures {
		pictures[number] = colorPNG(4, 4, byte(number), byte(number>>8), 5)
	}
	var samples []uint64
	placed := 0
	rows := make([]Row, batchRows)
	for batch := 0; batch < batches; batch++ {
		for index := range rows {
			cells := []Cell{{Value: Int(int64(batch*batchRows + index))}, {Value: Text("name")}}
			if index%imageEvery == 0 {
				cells = append(cells, Cell{Image: Image(ImageBytes(pictures[placed%distinct]))})
				placed++
			}
			rows[index] = Row{Cells: cells}
		}
		if err := writer.WriteRows(rows); err != nil {
			t.Fatal(err)
		}
		if batch%20 == 19 {
			samples = append(samples, heapAfterCollection())
		}
	}
	result, err := writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != batchRows*batches || result.Images != 20000 || result.SkippedImages != 0 {
		t.Fatalf("result %+v", result)
	}
	steady := samples[3:]
	low, high := steady[0], steady[0]
	for _, sample := range steady {
		low, high = min(low, sample), max(high, sample)
	}
	if high-low > 4<<20 {
		t.Fatalf("the heap changed from %d to %d bytes: %v", low, high, samples)
	}
	if names := leftovers(t, folder); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
}

func TestWorkbookWithoutImagesUsesTheStockZipCompression(t *testing.T) {
	var out bytes.Buffer
	writer, err := NewWriter(&out, Options{WidthSampleRows: 50})
	if err != nil {
		t.Fatal(err)
	}
	for sheet := 0; sheet < 2; sheet++ {
		if sheet > 0 {
			if err := writer.AddSheet("Second"); err != nil {
				t.Fatal(err)
			}
		}
		rows := make([]Row, 3000)
		for index := range rows {
			rows[index] = Row{Cells: []Cell{{Value: Int(int64(index))}, {Value: Text("some text that repeats and repeats and repeats")}, {Value: Number(float64(index) / 7)}}}
		}
		mustWriteRows(t, writer, rows...)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var rebuilt bytes.Buffer
	stock := zip.NewWriter(&rebuilt)
	for _, file := range archive.File {
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		entry, err := stock.CreateHeader(&zip.FileHeader{Name: file.Name, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := stock.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rebuilt.Bytes(), out.Bytes()) {
		t.Fatalf("the output differs from a stock zip of the same parts: %d and %d bytes", out.Len(), rebuilt.Len())
	}
}
