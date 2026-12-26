package xlsx

import (
	"os"
	"testing"
)

func TestReadingALargeEncryptedFileKeepsTheHeapFlat(t *testing.T) {
	skipUnderRace(t)
	path := writeManyRows(t, memoryTestRows)
	encrypted := temporaryXLSX(t, encryptedBytes(t, fileBytes(t, path), "a"))
	before := heapAfterGC()
	workbook, err := OpenWorkbook(encrypted, WithPassword("a"))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	var samples []uint64
	count := 0
	for _, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		if count++; count%25000 == 0 {
			samples = append(samples, heapAfterGC())
		}
	}
	if count != memoryTestRows || len(samples) < 6 {
		t.Fatalf("read %d rows, %d samples", count, len(samples))
	}
	lowest, highest := samples[0], samples[0]
	for _, sample := range samples {
		lowest = min(lowest, sample)
		highest = max(highest, sample)
	}
	held := int64(highest) - int64(before)
	t.Logf("source %d bytes, heap over the start %d, spread %d", len(fileBytes(t, encrypted)), held, highest-lowest)
	if highest-lowest > 1<<20 {
		t.Errorf("the heap changed by %d bytes while the read went on", highest-lowest)
	}
	if held > 4<<20 {
		t.Errorf("the open workbook holds %d bytes of heap", held)
	}
}

func fileBytes(t testing.TB, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return content
}
