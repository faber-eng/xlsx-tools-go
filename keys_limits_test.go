package xlsx

import (
	"bytes"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"
)

func recordWithKeys(distinct int, repeats int) string {
	var record strings.Builder
	record.WriteString("{")
	for index := 0; index < distinct; index++ {
		if index > 0 {
			record.WriteString(",")
		}
		record.WriteString(`"k` + strconv.Itoa(index) + `":"2024-01-15"`)
	}
	for count := 0; count < repeats; count++ {
		record.WriteString(`,"last":1`)
	}
	record.WriteString("}\n")
	return record.String()
}

func TestManyRepeatedKeysAfterManyDistinctKeysConvertFast(t *testing.T) {
	input := recordWithKeys(16383, 150000)
	start := time.Now()
	var output bytes.Buffer
	result, err := JSONToXlsx(strings.NewReader(input), &output, JSONToXlsxOptions{Format: "ndjson", Types: true})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != 2 {
		t.Fatalf("wrote %d rows", result.Rows)
	}
	t.Logf("converted in %v", elapsed)
	if elapsed > 5*time.Second {
		t.Fatalf("the conversion took %v", elapsed)
	}
}

func TestRepeatedKeysGiveTheLastValueAndTheDateType(t *testing.T) {
	input := `{"a":"2024-01-15","b":1,"a":"text","c":"2024-02-01","b":"2024-03-01"}` + "\n"
	columns, within := columnsFromRecord(mustParseFirstRecord(t, input), true)
	if !within || len(columns) != 3 {
		t.Fatalf("got %v %v", columns, within)
	}
	want := []string{"a", "b", "c"}
	for index := range columns {
		if columns[index].Key != want[index] {
			t.Fatalf("column %d is %q", index, columns[index].Key)
		}
	}
	if columns[0].Type != "" || columns[1].Type != TypeDate || columns[2].Type != TypeDate {
		t.Fatalf("types %v %v %v", columns[0].Type, columns[1].Type, columns[2].Type)
	}
}

func TestMoreThanTheColumnLimitOfKeysFailsWithTheSameError(t *testing.T) {
	for _, count := range []int{maxColumns + 1, maxColumns + 5000} {
		_, err := JSONToXlsx(strings.NewReader(recordWithKeys(count, 0)), io.Discard, JSONToXlsxOptions{Format: "ndjson"})
		var failure *ConvertError
		if !errors.As(err, &failure) || failure.Code != ConvertTooManyFields || failure.Record != 1 ||
			failure.Message != "The objects have more than 16384 keys. Excel cannot show more columns." {
			t.Fatalf("%d keys: %v", count, err)
		}
	}
	if _, err := JSONToXlsx(strings.NewReader(recordWithKeys(maxColumns, 0)), io.Discard, JSONToXlsxOptions{Format: "ndjson"}); err != nil {
		t.Fatalf("exactly the limit: %v", err)
	}
}

func TestAHugeFirstRecordOfKeysFailsWithASmallHeap(t *testing.T) {
	var record strings.Builder
	record.WriteString("{")
	for index := 0; index < jsonMaxRecordValues-1; index++ {
		if index > 0 {
			record.WriteString(",")
		}
		record.WriteString(`"` + strconv.Itoa(index) + `":0`)
	}
	record.WriteString("}\n")
	input := record.String()
	record.Reset()
	expectHeapBelow(t, 250<<20, func() error {
		_, err := JSONToXlsx(strings.NewReader(input), io.Discard, JSONToXlsxOptions{Format: "ndjson"})
		var failure *ConvertError
		if !errors.As(err, &failure) || failure.Code != ConvertTooManyFields {
			return errors.New("expected the too many keys error")
		}
		return nil
	})
}

func expectHeapBelow(t *testing.T, limit uint64, run func() error) {
	t.Helper()
	sampler := startLiveHeap()
	err := run()
	peak := sampler.end()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("peak heap %d MB", peak>>20)
	if peak > limit {
		t.Fatalf("the heap reached %d MB", peak>>20)
	}
}

func mustParseFirstRecord(t *testing.T, line string) *jsonRecord {
	t.Helper()
	var parser jsonParser
	var record jsonRecord
	if err := parser.parseRecord([]byte(strings.TrimSpace(line)), 1, &record); err != nil {
		t.Fatal(err)
	}
	return &record
}
