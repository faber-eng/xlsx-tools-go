package xlsx

import (
	"bytes"
	"crypto/sha256"
	"strconv"
	"testing"
	"time"
)

func fillReuseRow(cells []Cell, index int) {
	number := strconv.Itoa(index)
	cells[0] = Cell{Value: Int(int64(index))}
	cells[1] = Cell{Value: Text("Customer " + number), Style: Style{FontWeight: "bold"}}
	cells[2] = Cell{Value: Date(time.Date(2026, 12, 1+index%28, index%24, 0, 0, 0, time.UTC))}
	cells[3] = Cell{Value: Number(float64(index) * 1.5), Style: Style{NumberFormat: "#,##0.00"}}
	cells[4] = Cell{Value: Text("see"), Link: "https://example.com/" + number}
	cells[5] = Cell{Value: Bool(index%2 == 0)}
	cells[6] = Cell{Formula: "A" + number + "*2"}
	cells[7] = Cell{Value: Text("wide cell"), Colspan: 2}
}

func clobberReuseRow(cells []Cell) {
	for index := range cells {
		cells[index] = Cell{Value: Text("CLOBBERED"), Style: Style{Color: "#FF0000"}, Link: "https://clobbered.example", Colspan: 3, Formula: "1+1", List: []string{"x"}}
	}
}

func writeReuseWorkbook(t *testing.T, reuse bool) [32]byte {
	t.Helper()
	const rows = 3000
	const batchRows = 100
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	header := []Cell{{Value: Text("id")}, {Value: Text("name")}, {Value: Text("when")}, {Value: Text("amount")}, {Value: Text("link")}, {Value: Text("flag")}, {Value: Text("formula")}, {Value: Text("note")}, {Value: Text("")}}
	if err := writer.WriteHeaderRows([]Row{{Cells: header}}); err != nil {
		t.Fatal(err)
	}
	clobberReuseRow(header)
	shared := make([]Row, batchRows)
	sharedCells := make([][]Cell, batchRows)
	for index := range sharedCells {
		sharedCells[index] = make([]Cell, 8)
	}
	for start := 0; start < rows; start += batchRows {
		batch := shared
		if !reuse {
			batch = make([]Row, batchRows)
		}
		for offset := range batch {
			cells := sharedCells[offset]
			if !reuse {
				cells = make([]Cell, 8)
			}
			fillReuseRow(cells, start+offset)
			batch[offset] = Row{Cells: cells}
		}
		if err := writer.WriteRows(batch); err != nil {
			t.Fatal(err)
		}
		if reuse {
			for offset := range batch {
				clobberReuseRow(sharedCells[offset])
			}
		}
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(output.Bytes())
}

func TestReusedRowSlicesGiveTheSameFileAsNewRowSlices(t *testing.T) {
	fresh := writeReuseWorkbook(t, false)
	reused := writeReuseWorkbook(t, true)
	if fresh != reused {
		t.Fatal("the file changes when the caller overwrites its rows after WriteRows")
	}
}
