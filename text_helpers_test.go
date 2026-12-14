package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
)

const (
	spreadsheetMLHead = `<?xml version="1.0"?><Workbook xmlns="urn:schemas-microsoft-com:office:spreadsheet" xmlns:ss="urn:schemas-microsoft-com:office:spreadsheet">`
	spreadsheetMLTail = `</Workbook>`
)

func htmlTable(rows string) []byte {
	return []byte("<html><body><table>" + rows + "</table></body></html>")
}

func spreadsheetML(sheets, head string) []byte {
	return []byte(spreadsheetMLHead + head + sheets + spreadsheetMLTail)
}

func smlWorksheet(rows string) string {
	return `<Worksheet ss:Name="Sheet1"><Table>` + rows + `</Table></Worksheet>`
}

func smlCell(kind, text string) string {
	return `<Cell><Data ss:Type="` + kind + `">` + text + `</Data></Cell>`
}

func openText(t testing.TB, data []byte, open ...OpenOption) (*Workbook, error) {
	t.Helper()
	return OpenWorkbookReader(bytes.NewReader(data), int64(len(data)), open...)
}

func textRows(t testing.TB, data []byte, options ReadOptions, open ...OpenOption) []ReadRow {
	t.Helper()
	workbook, err := openText(t, data, open...)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	var rows []ReadRow
	for row, err := range workbook.Rows(options) {
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	return rows
}

func textValues(t testing.TB, data []byte, options ReadOptions, open ...OpenOption) [][]any {
	t.Helper()
	rows := textRows(t, data, options, open...)
	result := make([][]any, len(rows))
	for index, row := range rows {
		result[index] = textsOf(row.Values)
	}
	return result
}

func readAllSheets(data []byte, options ReadOptions, open ...OpenOption) error {
	workbook, err := OpenWorkbookReader(bytes.NewReader(data), int64(len(data)), open...)
	if err != nil {
		return err
	}
	defer workbook.Close()
	return readEverySheet(workbook, options)
}

func readEverySheet(workbook *Workbook, options ReadOptions) error {
	for _, sheet := range workbook.Sheets() {
		options.Sheet = SheetByIndex(sheet.Index)
		for _, err := range workbook.Rows(options) {
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func textFailure(t testing.TB, data []byte, options ReadOptions, open ...OpenOption) *ReadError {
	t.Helper()
	err := readAllSheets(data, options, open...)
	var failure *ReadError
	if !errors.As(err, &failure) {
		t.Fatalf("expected a ReadError, got %v", err)
	}
	return failure
}

func expectFailureCode(t testing.TB, data []byte, code ReadErrorCode, message string, options ReadOptions, open ...OpenOption) {
	t.Helper()
	failure := textFailure(t, data, options, open...)
	if failure.Code != code {
		t.Errorf("got %s %q, want %s", failure.Code, failure.Message, code)
	}
	if message != "" && !strings.Contains(failure.Message, message) {
		t.Errorf("message %q must contain %q", failure.Message, message)
	}
}

type patternSource struct {
	head         []byte
	tail         []byte
	record       func(index int, destination []byte) []byte
	recordLength int
	count        int
}

func (s *patternSource) size() int64 {
	return int64(len(s.head)) + int64(s.recordLength)*int64(s.count) + int64(len(s.tail))
}

func (s *patternSource) ReadAt(destination []byte, offset int64) (int, error) {
	if offset >= s.size() {
		return 0, io.EOF
	}
	filled := 0
	scratch := make([]byte, 0, s.recordLength)
	for filled < len(destination) && offset < s.size() {
		var segment []byte
		position := offset
		switch {
		case position < int64(len(s.head)):
			segment = s.head[position:]
		case position < int64(len(s.head))+int64(s.recordLength)*int64(s.count):
			relative := position - int64(len(s.head))
			index := int(relative / int64(s.recordLength))
			record := s.record(index, scratch[:0])
			segment = record[relative%int64(s.recordLength):]
		default:
			segment = s.tail[position-int64(len(s.head))-int64(s.recordLength)*int64(s.count):]
		}
		copied := copy(destination[filled:], segment)
		filled += copied
		offset += int64(copied)
	}
	if filled < len(destination) {
		return filled, io.EOF
	}
	return filled, nil
}

func repeatedSource(head string, repeated []byte, count int, tail string) *patternSource {
	return &patternSource{
		head:         []byte(head),
		tail:         []byte(tail),
		record:       func(_ int, _ []byte) []byte { return repeated },
		recordLength: len(repeated),
		count:        count,
	}
}

func fixedRows(head, tail string, count int, build func(index int) string) *patternSource {
	sample := build(0)
	return &patternSource{
		head: []byte(head),
		tail: []byte(tail),
		record: func(index int, destination []byte) []byte {
			return append(destination, build(index)...)
		},
		recordLength: len(sample),
		count:        count,
	}
}

type readHeapSampler struct {
	peak    uint64
	samples []uint64
}

func (s *readHeapSampler) sample() {
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	s.peak = max(s.peak, stats.HeapInuse)
}

func (s *readHeapSampler) settled() {
	s.samples = append(s.samples, heapAfterGC())
}

func (s *readHeapSampler) spread() uint64 {
	if len(s.samples) == 0 {
		return 0
	}
	lowest, highest := s.samples[0], s.samples[0]
	for _, sample := range s.samples {
		lowest = min(lowest, sample)
		highest = max(highest, sample)
	}
	return highest - lowest
}

func countRows(source io.ReaderAt, size int64, options ReadOptions, sampler *readHeapSampler, open ...OpenOption) (rows int, cells int, err error) {
	workbook, err := OpenWorkbookReader(source, size, open...)
	if err != nil {
		return 0, 0, err
	}
	defer workbook.Close()
	for row, rowErr := range workbook.Rows(options) {
		if rowErr != nil {
			return rows, cells, rowErr
		}
		rows++
		cells += len(row.Values)
		if sampler != nil && rows%20000 == 0 {
			sampler.sample()
			sampler.settled()
		}
	}
	return rows, cells, nil
}

func describeSource(name string, size int64) string {
	return fmt.Sprintf("%s (%.1f MB)", name, float64(size)/1e6)
}
