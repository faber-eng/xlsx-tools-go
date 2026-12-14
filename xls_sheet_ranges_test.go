package xlsx

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"
)

func boundSheetPositions(stream []byte) []int {
	var positions []int
	for position := 0; position+4 <= len(stream); position += 4 + int(le.Uint16(stream[position+2:])) {
		id := le.Uint16(stream[position:])
		if id == 0x0085 {
			positions = append(positions, position+4)
		}
		if id == 0x000a {
			break
		}
	}
	return positions
}

func globalsLengthOf(t testing.TB, stream []byte) int {
	t.Helper()
	for position := 0; position+4 <= len(stream); position += 4 + int(le.Uint16(stream[position+2:])) {
		if le.Uint16(stream[position:]) == 0x000a {
			return position + 4
		}
	}
	t.Fatal("no EOF record")
	return 0
}

func withSheetOffsets(stream []byte, offsets []int) []byte {
	copied := append([]byte(nil), stream...)
	positions := boundSheetPositions(copied)
	for index, offset := range offsets {
		le.PutUint32(copied[positions[index]:], uint32(offset))
	}
	return buildCfb([]cfbStreamSpec{{name: "Workbook", data: copied}}, cfbOptions{minimumStreamSize: 0, hasMinimum: true})
}

func numberedSheets(count int) []xlsSheetSpec {
	sheets := make([]xlsSheetSpec, count)
	for index := range sheets {
		sheets[index] = xlsSheetSpec{name: fmt.Sprintf("S%d", index), records: [][]byte{xNumber(0, 0, float64(index), 0)}}
	}
	return sheets
}

func sheetOffsetsOf(stream []byte) []int {
	var offsets []int
	for _, position := range boundSheetPositions(stream) {
		offsets = append(offsets, int(le.Uint32(stream[position:])))
	}
	return offsets
}

func rangeFailure(t *testing.T, image []byte, sheet int) *ReadError {
	t.Helper()
	workbook, err := OpenWorkbookReader(bytes.NewReader(image), int64(len(image)))
	if err != nil {
		return asReadError(t, err)
	}
	defer workbook.Close()
	for _, rowErr := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(sheet)}) {
		if rowErr != nil {
			return asReadError(t, rowErr)
		}
	}
	t.Fatal("the read did not fail")
	return nil
}

func asReadError(t *testing.T, err error) *ReadError {
	t.Helper()
	readErr, ok := err.(*ReadError)
	if !ok {
		t.Fatalf("expected *ReadError, got %T %v", err, err)
	}
	return readErr
}

func TestSheetRangesFailAtOpenForSameOffsetOutsideAndGlobals(t *testing.T) {
	stream := buildWorkbookStream(xlsSpec{sheets: numberedSheets(3)})
	offsets := sheetOffsetsOf(stream)
	cases := []struct {
		name    string
		offsets []int
		message string
	}{
		{"same", []int{offsets[0], offsets[1], offsets[1]}, fmt.Sprintf(`The sheets "S1" and "S2" start at the same byte %d of the Workbook stream.`, offsets[1])},
		{"outside", []int{offsets[0], len(stream), offsets[2]}, fmt.Sprintf(`The sheet "S1" starts at byte %d, outside the Workbook stream.`, len(stream))},
		{"globals", []int{offsets[0], 8, offsets[2]}, fmt.Sprintf(`The sheet "S1" starts at byte 8, inside the workbook globals (they end at byte %d).`, globalsLengthOf(t, stream))},
	}
	for _, item := range cases {
		image := withSheetOffsets(stream, item.offsets)
		_, err := OpenWorkbookReader(bytes.NewReader(image), int64(len(image)))
		if err == nil {
			t.Fatalf("%s: open succeeded", item.name)
		}
		readErr := asReadError(t, err)
		if readErr.Code != CodeBadXLS || readErr.Message != item.message {
			t.Errorf("%s: %s %q", item.name, readErr.Code, readErr.Message)
		}
	}
}

func TestSheetThatRunsIntoTheNextSheetFailsAtRead(t *testing.T) {
	stream := buildWorkbookStream(xlsSpec{sheets: numberedSheets(2)})
	first := sheetOffsetsOf(stream)[0]
	readErr := rangeFailure(t, withSheetOffsets(stream, []int{first, first + 4}), 0)
	want := fmt.Sprintf(`The sheet "S0" runs past byte %d, where the next sheet starts.`, first+4)
	if readErr.Code != CodeBadXLS || readErr.Message != want {
		t.Errorf("%s %q", readErr.Code, readErr.Message)
	}
}

func TestSheetsInAnotherOrderThanTheTabsReadTheSameRows(t *testing.T) {
	stream := buildWorkbookStream(xlsSpec{sheets: numberedSheets(3)})
	offsets := sheetOffsetsOf(stream)
	image := withSheetOffsets(stream, []int{offsets[2], offsets[0], offsets[1]})
	workbook := openTestWorkbook(t, image)
	var got []float64
	for index := range 3 {
		for row, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(index)}) {
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, row.Values[0].number)
		}
	}
	if fmt.Sprint(got) != "[2 0 1]" {
		t.Errorf("%v", got)
	}
}

func TestReadingAllSheetsOfAHostileFileReadsAtMostTheStreamSize(t *testing.T) {
	const sheetCount = 4096
	stream := buildWorkbookStream(xlsSpec{sheets: numberedSheets(sheetCount)})
	start := globalsLengthOf(t, stream)
	var unit []byte
	unit = append(unit, bofRecord(0x0010, 0x0600)...)
	for range 500 {
		unit = append(unit, biffRecord(0x00ab, nil)...)
	}
	hostile := append([]byte(nil), stream[:start]...)
	offsets := make([]int, sheetCount)
	for index := range offsets {
		offsets[index] = start + index*len(unit)
		hostile = append(hostile, unit...)
	}
	hostile = append(hostile, eofRecord...)
	image := withSheetOffsets(hostile, offsets)
	workbook, err := OpenWorkbookReader(bytes.NewReader(image), int64(len(image)), WithMaxUncompressedBytes(1<<40))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	if _, err := workbook.xls.loadData(1 << 30); err != nil {
		t.Fatal(err)
	}
	budget := workbook.xls.budget
	before := budget.remaining.Load()
	failures := 0
	began := time.Now()
	for index := range sheetCount {
		for _, rowErr := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(index)}) {
			if rowErr != nil {
				if asReadError(t, rowErr).Code != CodeBadXLS {
					t.Fatal(rowErr)
				}
				failures++
			}
		}
	}
	read := before - budget.remaining.Load()
	if failures < sheetCount-1 {
		t.Errorf("%d failures", failures)
	}
	if read > int64(len(hostile)) {
		t.Errorf("%d bytes read for a stream of %d bytes", read, len(hostile))
	}
	if time.Since(began) > 30*time.Second {
		t.Errorf("too slow: %v", time.Since(began))
	}
}

func TestSheetRangeSortIsStableForTheMessage(t *testing.T) {
	stream := buildWorkbookStream(xlsSpec{sheets: numberedSheets(3)})
	offsets := sheetOffsetsOf(stream)
	image := withSheetOffsets(stream, []int{offsets[1], offsets[0], offsets[1]})
	_, err := OpenWorkbookReader(bytes.NewReader(image), int64(len(image)))
	if err == nil || !strings.Contains(err.Error(), `"S0" and "S2" start at the same byte`) {
		t.Errorf("%v", err)
	}
}
