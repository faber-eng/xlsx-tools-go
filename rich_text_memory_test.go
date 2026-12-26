package xlsx

import (
	"io"
	"strings"
	"testing"
)

func TestRowsOfManyRunsStayWithinTheWidthSample(t *testing.T) {
	const cells, rows, sampledRows = 16384, 40, 7
	row := "<tr>" + strings.Repeat("<td>a<b>b</b></td>", cells) + "</tr>"
	writer, err := NewWriter(io.Discard, Options{RichText: true})
	mustWrite(t, err)
	before := liveHeapBytes()
	for range sampledRows {
		mustWrite(t, writer.WriteChunk(row))
	}
	held := heapGrowthMB(before)
	for range rows - sampledRows {
		mustWrite(t, writer.WriteChunk(row))
	}
	kept := heapGrowthMB(before)
	result, err := writer.Close()
	mustWrite(t, err)
	t.Logf("live heap growth in MB: %.1f in the sample, %.1f after all rows", held, kept)
	if result.Rows != rows || held > 24 || kept > 20 {
		t.Errorf("%d rows, %.1f MB in the sample, %.1f MB after all rows", result.Rows, held, kept)
	}
}
