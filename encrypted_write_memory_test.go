package xlsx

import "testing"

type sampledOutput struct {
	writes  int
	bytes   int
	samples []uint64
}

func (o *sampledOutput) Write(chunk []byte) (int, error) {
	o.writes++
	o.bytes += len(chunk)
	if o.writes%8 == 0 {
		o.samples = append(o.samples, heapAfterGC())
	}
	return len(chunk), nil
}

func spreadOf(t *testing.T, samples []uint64) (lowest, highest uint64) {
	t.Helper()
	if len(samples) < 6 {
		t.Fatalf("%d samples", len(samples))
	}
	lowest, highest = samples[0], samples[0]
	for _, sample := range samples {
		lowest = min(lowest, sample)
		highest = max(highest, sample)
	}
	return lowest, highest
}

func TestWritingALargeEncryptedFileKeepsTheHeapFlat(t *testing.T) {
	skipUnderRace(t)
	before := heapAfterGC()
	output := &sampledOutput{}
	writer, err := NewWriter(output, Options{Password: "a", TempDir: t.TempDir()})
	mustWrite(t, err)
	var samples []uint64
	for start := 0; start < 2*memoryTestRows; start += 25000 {
		mustWrite(t, writeNumberedRows(writer, 25000, "Customer"))
		samples = append(samples, heapAfterGC())
	}
	_, err = writer.Close()
	mustWrite(t, err)
	rowsLowest, rowsHighest := spreadOf(t, samples)
	copyLowest, copyHighest := spreadOf(t, output.samples)
	t.Logf("%d bytes, rows: %d over the start, spread %d; copy: %d over the start, spread %d", output.bytes,
		int64(rowsHighest)-int64(before), rowsHighest-rowsLowest, int64(copyHighest)-int64(before), copyHighest-copyLowest)
	if output.bytes < 6<<20 {
		t.Fatalf("the file has %d bytes, too few to prove anything", output.bytes)
	}
	if rowsHighest-rowsLowest > 1<<20 || copyHighest-copyLowest > 1<<20 {
		t.Error("the heap grew during the export")
	}
	if held := int64(max(rowsHighest, copyHighest)) - int64(before); held > 3<<20 {
		t.Errorf("the export holds %d bytes of heap", held)
	}
}
