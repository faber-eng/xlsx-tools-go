package xlsx

import (
	"archive/zip"
	"bytes"
	"io"
	"iter"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	memoryRowCount      = 200000
	memorySampleEvery   = 20000
	memorySteadyBand    = 6 << 20
	memoryLiveGrowth    = 16 << 20
	rawCopyPartBytes    = 128 << 20
	rawCopyHeapGrowth   = 48 << 20
	rawCopyRowCount     = 1000
	rawCopyPartName     = "xl/media/big.bin"
	rawCopyReadBlock    = 1 << 20
	rawCopySampleEvery  = 5 * time.Millisecond
	rawCopyRandomSource = 7
)

type memoryCounter struct{ bytes int64 }

func (c *memoryCounter) Write(p []byte) (int, error) {
	c.bytes += int64(len(p))
	return len(p), nil
}

func liveHeapInUse() uint64 {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapInuse
}

func memoryRows(first, count int, onRow func(index int)) iter.Seq[map[string]any] {
	return func(yield func(map[string]any) bool) {
		for index := first; index < first+count; index++ {
			if onRow != nil {
				onRow(index)
			}
			row := map[string]any{"date": 45000 + index, "item": "item", "qty": index}
			if !yield(row) {
				return
			}
		}
	}
}

func assertFlatHeap(t *testing.T, label string, baseline uint64, samples []uint64) {
	t.Helper()
	if len(samples) < 4 {
		t.Fatalf("%s: only %d samples", label, len(samples))
	}
	steady := samples[1:]
	low, high := steady[0], steady[0]
	for _, sample := range steady {
		low = min(low, sample)
		high = max(high, sample)
	}
	t.Logf("%s: baseline %.1f MB, samples after GC %v MB", label, float64(baseline)/1048576, megabytes(samples))
	if high-low >= memorySteadyBand {
		t.Fatalf("%s: the heap changed from %d to %d bytes between samples", label, low, high)
	}
	if high > baseline+memoryLiveGrowth {
		t.Fatalf("%s: the live heap is %d bytes, %d bytes above the baseline", label, high, high-baseline)
	}
}

func megabytes(samples []uint64) []string {
	text := make([]string, 0, len(samples))
	for _, sample := range samples {
		text = append(text, string(appendMegabytes(nil, sample)))
	}
	return text
}

func appendMegabytes(buffer []byte, value uint64) []byte {
	whole := value / 1048576
	tenth := (value % 1048576) * 10 / 1048576
	buffer = appendDecimal(buffer, whole)
	buffer = append(buffer, '.')
	return appendDecimal(buffer, tenth)
}

func appendDecimal(buffer []byte, value uint64) []byte {
	if value >= 10 {
		buffer = appendDecimal(buffer, value/10)
	}
	return append(buffer, byte('0'+value%10))
}

func TestTemplateMemoryFillOf200000RowsKeepsTheHeapFlat(t *testing.T) {
	skipUnderRace(t)
	if testing.Short() {
		t.Skip("fills 200,000 rows")
	}
	source := tplFullTemplate(tplFullOptions{}).build(t)
	template := tplMustOpen(t, source, TemplateOptions{})
	baseline := liveHeapInUse()
	var samples []uint64
	var output memoryCounter
	writer, err := template.NewWriter(&output, TemplateWriterOptions{Values: map[string]any{"customer": "Acme"}})
	if err != nil {
		t.Fatal(err)
	}
	rows := memoryRows(0, memoryRowCount, func(index int) {
		if index > 0 && index%memorySampleEvery == 0 {
			samples = append(samples, liveHeapInUse())
		}
	})
	if err := writer.WriteObjectSeq(rows); err != nil {
		t.Fatal(err)
	}
	result, err := writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != memoryRowCount || output.bytes == 0 {
		t.Fatalf("%d rows, %d bytes", result.Rows, output.bytes)
	}
	assertFlatHeap(t, "one area", baseline, samples)
}

func TestTemplateMemoryFillOf200000RowsIntoTwoAreasKeepsTheHeapFlat(t *testing.T) {
	skipUnderRace(t)
	if testing.Short() {
		t.Skip("fills 200,000 rows")
	}
	template := tplMustOpen(t, tplTwoAreaTemplate(t), TemplateOptions{})
	baseline := liveHeapInUse()
	var samples []uint64
	var output memoryCounter
	writer, err := template.NewWriter(&output, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	half := memoryRowCount / 2
	sample := func(index int) {
		if index%(memorySampleEvery/2) == 0 && index%half != 0 {
			samples = append(samples, liveHeapInUse())
		}
	}
	for _, name := range writer.AreaNames() {
		area, err := writer.Area(name)
		if err != nil {
			t.Fatal(err)
		}
		rows := memoryAreaRows(name, half, sample)
		if err := area.WriteObjectSeq(rows); err != nil {
			t.Fatal(err)
		}
	}
	result, err := writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, area := range result.Areas {
		total += area.Rows
	}
	if total != memoryRowCount || output.bytes == 0 {
		t.Fatalf("%d rows, %d bytes", total, output.bytes)
	}
	assertFlatHeap(t, "two areas", baseline, samples)
}

func memoryAreaRows(area string, count int, onRow func(index int)) iter.Seq[map[string]any] {
	return func(yield func(map[string]any) bool) {
		for index := 0; index < count; index++ {
			onRow(index)
			if !yield(map[string]any{"item": "item", "amount": float64(index)}) {
				return
			}
		}
	}
}

func writeLargeRawCopySource(t *testing.T, path string) {
	t.Helper()
	base := tplOneSheet(`<row r="5">`+tplInline("A5", "{{x}}")+`</row>`, tplSheetOptions{
		parts:     map[string]string{},
		overrides: map[string]string{rawCopyPartName: "application/octet-stream"},
	}).build(t)
	reader, err := zip.NewReader(bytes.NewReader(base), int64(len(base)))
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer := zip.NewWriter(file)
	for _, entry := range reader.File {
		handle, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(handle)
		handle.Close()
		if err != nil {
			t.Fatal(err)
		}
		target, err := writer.Create(entry.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := target.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	target, err := writer.CreateHeader(&zip.FileHeader{Name: rawCopyPartName, Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	random := rand.New(rand.NewSource(rawCopyRandomSource))
	block := make([]byte, rawCopyReadBlock)
	for written := 0; written < rawCopyPartBytes; written += len(block) {
		random.Read(block)
		if _, err := target.Write(block); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

type memoryHeapSampler struct {
	stop    chan struct{}
	done    sync.WaitGroup
	highest atomic.Uint64
}

func startMemoryHeapSampler() *memoryHeapSampler {
	sampler := &memoryHeapSampler{stop: make(chan struct{})}
	sampler.done.Add(1)
	go func() {
		defer sampler.done.Done()
		ticker := time.NewTicker(rawCopySampleEvery)
		defer ticker.Stop()
		var stats runtime.MemStats
		for {
			select {
			case <-sampler.stop:
				return
			case <-ticker.C:
				runtime.ReadMemStats(&stats)
				if stats.HeapInuse > sampler.highest.Load() {
					sampler.highest.Store(stats.HeapInuse)
				}
			}
		}
	}()
	return sampler
}

func (s *memoryHeapSampler) finish() uint64 {
	close(s.stop)
	s.done.Wait()
	return s.highest.Load()
}

func TestTemplateMemoryLargeSourceIsCopiedRawWithoutReadingItIntoMemory(t *testing.T) {
	skipUnderRace(t)
	if testing.Short() {
		t.Skip("writes a source of 128 MiB")
	}
	folder := t.TempDir()
	sourcePath := filepath.Join(folder, "large.xlsx")
	outputPath := filepath.Join(folder, "filled.xlsx")
	writeLargeRawCopySource(t, sourcePath)
	baseline := liveHeapInUse()
	sampler := startMemoryHeapSampler()
	template, err := OpenTemplate(sourcePath, TemplateOptions{}, WithMaxSourceBytes(1<<30), WithMaxUncompressedBytes(1<<30))
	if err != nil {
		sampler.finish()
		t.Fatal(err)
	}
	writer, err := template.CreateFile(outputPath, TemplateWriterOptions{})
	if err != nil {
		sampler.finish()
		t.Fatal(err)
	}
	if err := writer.WriteObjects(tplItemsFor("x", rawCopyRowCount)); err != nil {
		sampler.finish()
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		sampler.finish()
		t.Fatal(err)
	}
	template.Close()
	highest := sampler.finish()
	t.Logf("baseline %.1f MB, highest heap in use %.1f MB for a source of %d MB", float64(baseline)/1048576, float64(highest)/1048576, rawCopyPartBytes>>20)
	if highest > baseline+rawCopyHeapGrowth {
		t.Fatalf("the heap grew by %d bytes while a part of %d bytes was copied", highest-baseline, rawCopyPartBytes)
	}
	verifyLargePart(t, outputPath)
}

func verifyLargePart(t *testing.T, path string) {
	t.Helper()
	reader, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	for _, entry := range reader.File {
		if entry.Name != rawCopyPartName {
			continue
		}
		handle, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		size, err := io.Copy(io.Discard, handle)
		handle.Close()
		if err != nil || size != rawCopyPartBytes {
			t.Fatalf("the large part has %d bytes: %v", size, err)
		}
		return
	}
	t.Fatal("the large part is missing in the output")
}
