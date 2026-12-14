package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

type countingReaderAt struct {
	inner interface {
		ReadAt([]byte, int64) (int, error)
	}
	reads     atomic.Int64
	bytesRead atomic.Int64
}

func (c *countingReaderAt) ReadAt(buffer []byte, offset int64) (int, error) {
	c.reads.Add(1)
	c.bytesRead.Add(int64(len(buffer)))
	return c.inner.ReadAt(buffer, offset)
}

func patternOf(length int) []byte {
	data := make([]byte, length)
	for index := range data {
		data[index] = byte(index*31 + index>>8)
	}
	return data
}

func readWorkbookStream(t testing.TB, file *compoundFile, offset int64) []byte {
	t.Helper()
	var result []byte
	err := file.readStream(offset, int64(file.workbook.size), nil, func(chunk []byte) error {
		result = append(result, chunk...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func openCompound(t testing.TB, image []byte) *compoundFile {
	t.Helper()
	file, err := openCompoundFile(bytes.NewReader(image), int64(len(image)), nil)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func TestCompoundFileVersions(t *testing.T) {
	data := patternOf(20000)
	file := openCompound(t, buildCfb([]cfbStreamSpec{{name: "Workbook", data: data}}, cfbOptions{version: 3}))
	if file.workbook.size != 20000 || file.workbook.mini || !bytes.Equal(readWorkbookStream(t, file, 0), data) {
		t.Error("version 3")
	}
	large := patternOf(300000)
	file = openCompound(t, buildCfb([]cfbStreamSpec{{name: "Workbook", data: large}}, cfbOptions{version: 4}))
	if !bytes.Equal(readWorkbookStream(t, file, 0), large) {
		t.Error("version 4")
	}
}

func TestMiniStreamAndOffsets(t *testing.T) {
	data := patternOf(700)
	image := buildCfb([]cfbStreamSpec{{name: "Other", data: patternOf(130)}, {name: "Workbook", data: data}}, cfbOptions{hasMinimum: true})
	file := openCompound(t, image)
	if !file.workbook.mini || !bytes.Equal(readWorkbookStream(t, file, 0), data) || !bytes.Equal(readWorkbookStream(t, file, 300), data[300:]) {
		t.Error("mini stream")
	}
}

func TestFragmentedChainGivesTheSameBytes(t *testing.T) {
	data := patternOf(50000)
	contiguous := openCompound(t, buildCfb([]cfbStreamSpec{{name: "Workbook", data: data}}, cfbOptions{}))
	fragmented := openCompound(t, buildCfb([]cfbStreamSpec{{name: "Workbook", data: data}}, cfbOptions{reverseSectors: true}))
	if !bytes.Equal(readWorkbookStream(t, fragmented, 0), readWorkbookStream(t, contiguous, 0)) || !bytes.Equal(readWorkbookStream(t, fragmented, 12345), data[12345:]) {
		t.Error("fragmented chain")
	}
}

func TestFATOfMoreThan109SectorsUsesTheDIFATChain(t *testing.T) {
	data := patternOf(7300000)
	image := buildCfb([]cfbStreamSpec{{name: "Workbook", data: data}}, cfbOptions{})
	if le.Uint32(image[44:]) <= 109 || le.Uint32(image[72:]) == 0 {
		t.Fatal("the image has no DIFAT sectors")
	}
	if !bytes.Equal(readWorkbookStream(t, openCompound(t, image), 0), data) {
		t.Error("DIFAT")
	}
}

func TestShortLastSectorAndStorages(t *testing.T) {
	data := patternOf(5000)
	full := buildCfb([]cfbStreamSpec{{name: "Workbook", data: data}}, cfbOptions{})
	cut := buildCfb([]cfbStreamSpec{{name: "Workbook", data: data}}, cfbOptions{truncateLastSect: true})
	if len(cut) >= len(full) || !bytes.Equal(readWorkbookStream(t, openCompound(t, cut), 0), data) {
		t.Error("short last sector")
	}
	nested := buildCfb([]cfbStreamSpec{{name: "Workbook", data: data, storage: "Embedded"}}, cfbOptions{})
	_, err := openCompoundFile(bytes.NewReader(nested), int64(len(nested)), nil)
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeMissingPart {
		t.Errorf("sub-storage: %v", err)
	}
	workbook := patternOf(6000)
	file := openCompound(t, buildCfb([]cfbStreamSpec{{name: "Book", data: patternOf(5000)}, {name: "Workbook", data: workbook}}, cfbOptions{}))
	if !bytes.Equal(readWorkbookStream(t, file, 0), workbook) {
		t.Error("Workbook and Book")
	}
}

func TestChunkReadStartsAtTheOffsetWithoutReadingTheSectorsBefore(t *testing.T) {
	data := patternOf(1000000)
	image := buildCfb([]cfbStreamSpec{{name: "Workbook", data: data}}, cfbOptions{})
	counter := &countingReaderAt{inner: bytes.NewReader(image)}
	file, err := openCompoundFile(counter, int64(len(image)), nil)
	if err != nil {
		t.Fatal(err)
	}
	opened := counter.bytesRead.Load()
	if !bytes.Equal(readWorkbookStream(t, file, 900000), data[900000:]) {
		t.Error("bytes differ")
	}
	if read := counter.bytesRead.Load() - opened; read > 130000 {
		t.Errorf("read %d bytes", read)
	}
}

func TestFileSourceKeepsOneHandleAndStopsAfterClose(t *testing.T) {
	spec := xlsSpec{sheets: []xlsSheetSpec{{name: "Data", records: xlsNumberRows(30000)}}}
	data := buildWorkbookStream(spec)
	path := filepath.Join(t.TempDir(), "one.xls")
	if err := os.WriteFile(path, buildCfb([]cfbStreamSpec{{name: "Workbook", data: data}}, cfbOptions{}), 0o600); err != nil {
		t.Fatal(err)
	}
	workbook, err := OpenWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readWorkbookStream(t, workbook.xls.file, 100000), data[100000:]) {
		t.Error("bytes differ")
	}
	workbook.Close()
	err = workbook.xls.file.readStream(0, int64(workbook.xls.file.workbook.size), nil, func([]byte) error { return nil })
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeClosed {
		t.Errorf("read after close: %v", err)
	}
}

const chainTimeLimit = time.Second

func streamName(prefix string, index int) string {
	return fmt.Sprintf("%s%d", prefix, index)
}

func miniAttack(paddingStreams int) []byte {
	streams := make([]cfbStreamSpec, 0, paddingStreams+1)
	for index := 0; index < paddingStreams; index++ {
		streams = append(streams, cfbStreamSpec{name: streamName("Pad", index), data: patternOf(4000)})
	}
	streams = append(streams, cfbStreamSpec{name: "Workbook", data: patternOf(4000)})
	return buildCfb(streams, cfbOptions{interleaveSectors: true, hasMinimum: true})
}

func sectorsOf(image []byte) int64 {
	return int64(len(image)/512 - 1)
}

func TestJumpingMiniChainAndLongJumpingStreamReadInLinearTime(t *testing.T) {
	for _, resident := range []int{cfbResidentFATBytes, 0} {
		attack := miniAttack(1000)
		counter := &countingReaderAt{inner: bytes.NewReader(attack)}
		started := time.Now()
		file, err := openCompoundFileWithFAT(counter, int64(len(attack)), nil, resident)
		if err != nil {
			t.Fatal(err)
		}
		if !file.workbook.mini {
			t.Fatal("not a mini stream")
		}
		for pass := 0; pass < 5; pass++ {
			if got := len(readWorkbookStream(t, file, 0)); got != 4000 {
				t.Fatalf("read %d bytes", got)
			}
		}
		if elapsed := time.Since(started); elapsed >= chainTimeLimit {
			t.Errorf("resident %d: mini stream took %v", resident, elapsed)
		}
		if limit := sectorsOf(attack) * 3; counter.reads.Load() >= limit {
			t.Errorf("resident %d: %d reads for %d sectors (limit %d)", resident, counter.reads.Load(), sectorsOf(attack), limit)
		}

		data := patternOf(2 * 1024 * 1024)
		image := buildCfb([]cfbStreamSpec{{name: "Workbook", data: data}}, cfbOptions{interleaveSectors: true})
		counter = &countingReaderAt{inner: bytes.NewReader(image)}
		started = time.Now()
		file, err = openCompoundFileWithFAT(counter, int64(len(image)), nil, resident)
		if err != nil {
			t.Fatal(err)
		}
		const calls = 3000
		for call := 0; call < calls; call++ {
			offset := int64(len(data) - (1+call%16)*512)
			if got := len(readWorkbookStream(t, file, offset)); int64(got) != int64(len(data))-offset {
				t.Fatalf("read %d bytes", got)
			}
		}
		if elapsed := time.Since(started); elapsed >= 3*chainTimeLimit {
			t.Errorf("resident %d: seeks took %v", resident, elapsed)
		}
		if limit := sectorsOf(image)*4 + calls*16; counter.reads.Load() >= limit {
			t.Errorf("resident %d: %d reads for %d sectors (limit %d)", resident, counter.reads.Load(), sectorsOf(image), limit)
		}
	}
}

func TestSheetsAtTheEndOfAJumpingWorkbookStreamOpenAndReadInLinearTime(t *testing.T) {
	sheets := make([]xlsSheetSpec, 4096)
	for index := range sheets {
		sheets[index] = xlsSheetSpec{name: streamName("S", index), records: [][]byte{xNumber(0, 0, float64(index), 0)}}
	}
	image := buildXls(xlsSpec{sheets: sheets}, cfbOptions{interleaveSectors: true})
	counter := &countingReaderAt{inner: bytes.NewReader(image)}
	started := time.Now()
	workbook, err := OpenWorkbookReader(counter, int64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	if len(workbook.Sheets()) != 4096 {
		t.Fatalf("%d sheets", len(workbook.Sheets()))
	}
	for index := 0; index < 4096; index++ {
		var value float64
		for row, rowErr := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(index)}) {
			if rowErr != nil {
				t.Fatal(rowErr)
			}
			value, _ = row.Values[0].AsNumber()
		}
		if value != float64(index) {
			t.Fatalf("sheet %d gave %v", index, value)
		}
	}
	if elapsed := time.Since(started); elapsed >= 3*chainTimeLimit {
		t.Errorf("took %v", elapsed)
	}
	if limit := sectorsOf(image)*2 + 4096*2; counter.reads.Load() >= limit {
		t.Errorf("%d reads for %d sectors and 4096 sheets", counter.reads.Load(), sectorsOf(image))
	}
}

func TestFileSourceReadsEachChainOfAHostileFileInLinearTime(t *testing.T) {
	attack := miniAttack(1000)
	path := filepath.Join(t.TempDir(), "attack.xls")
	if err := os.WriteFile(path, attack, 0o600); err != nil {
		t.Fatal(err)
	}
	source, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	counter := &countingReaderAt{inner: source}
	started := time.Now()
	file, err := openCompoundFile(counter, int64(len(attack)), nil)
	if err != nil {
		t.Fatal(err)
	}
	readWorkbookStream(t, file, 0)
	if elapsed := time.Since(started); elapsed >= chainTimeLimit {
		t.Errorf("took %v", elapsed)
	}
	if limit := sectorsOf(attack) * 3; counter.reads.Load() >= limit {
		t.Errorf("%d reads", counter.reads.Load())
	}
}
