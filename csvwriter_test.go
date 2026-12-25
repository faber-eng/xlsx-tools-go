package xlsx

import (
	"bytes"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func csvWritten(t *testing.T, rows [][]Value, options CSVWriterOptions) string {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewCSVWriter(&output, options)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if err := writer.WriteRow(row); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.String()
}

var csvPlain = CSVWriterOptions{NoBOM: true}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(data []byte) (int, error) { return f(data) }

func TestCSVWriterDefaults(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewCSVWriter(&output, CSVWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRow([]Value{Text("a"), Text("b")}); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRow([]Value{Int(1), Int(2)}); err != nil {
		t.Fatal(err)
	}
	if writer.RowCount() != 2 {
		t.Fatalf("row count %d", writer.RowCount())
	}
	summary, err := writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	if output.String() != "\xef\xbb\xbfa,b\r\n1,2\r\n" {
		t.Fatalf("%q", output.String())
	}
	if summary.Rows != 2 || summary.Bytes != int64(output.Len()) {
		t.Fatalf("%+v", summary)
	}
}

func TestCSVWriterEmptyFile(t *testing.T) {
	var first, second bytes.Buffer
	writer, _ := NewCSVWriter(&first, CSVWriterOptions{})
	summary, err := writer.Close()
	if err != nil || summary.Rows != 0 || summary.Bytes != 3 || first.String() != "\xef\xbb\xbf" {
		t.Fatalf("%+v %v %q", summary, err, first.String())
	}
	writer, _ = NewCSVWriter(&second, csvPlain)
	summary, err = writer.Close()
	if err != nil || summary.Rows != 0 || summary.Bytes != 0 || second.Len() != 0 {
		t.Fatalf("%+v %v %q", summary, err, second.String())
	}
}

func TestCSVWriterOptions(t *testing.T) {
	row := []Value{Text("a"), Text("b")}
	numbers := []Value{Int(1), Int(2)}
	got := csvWritten(t, [][]Value{row, numbers}, CSVWriterOptions{NoBOM: true, Delimiter: ";", EOL: "\n"})
	if got != "a;b\n1;2\n" {
		t.Errorf("%q", got)
	}
	got = csvWritten(t, [][]Value{{Text("a;b"), Text("c,d")}}, CSVWriterOptions{NoBOM: true, Delimiter: ";"})
	if got != "\"a;b\";c,d\r\n" {
		t.Errorf("%q", got)
	}
	got = csvWritten(t, [][]Value{row}, CSVWriterOptions{NoBOM: true, Delimiter: "\t"})
	if got != "a\tb\r\n" {
		t.Errorf("%q", got)
	}
	got = csvWritten(t, [][]Value{{Text("a|b"), Text("c")}}, CSVWriterOptions{NoBOM: true, Delimiter: "|"})
	if got != "\"a|b\"|c\r\n" {
		t.Errorf("%q", got)
	}
	got = csvWritten(t, [][]Value{{Text("a§b"), Text("c")}}, CSVWriterOptions{NoBOM: true, Delimiter: "§"})
	if got != "\"a§b\"§c\r\n" {
		t.Errorf("%q", got)
	}
}

func TestCSVWriterWriteRowsKeepsTheOrder(t *testing.T) {
	var output bytes.Buffer
	writer, _ := NewCSVWriter(&output, csvPlain)
	if err := writer.WriteRows([][]Value{{Text("a")}, {Text("b")}, {Text("c")}}); err != nil {
		t.Fatal(err)
	}
	if writer.RowCount() != 3 {
		t.Fatalf("row count %d", writer.RowCount())
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if output.String() != "a\r\nb\r\nc\r\n" {
		t.Fatalf("%q", output.String())
	}
}

func TestCSVWriterQuotingFollowsRFC4180(t *testing.T) {
	got := csvWritten(t, [][]Value{
		{Text("plain"), Text("with,comma"), Text(`with "quote"`), Text("line\nbreak"), Text("carriage\rreturn"), Text(" lead"), Text("trail "), Text(""), Text("a b")},
		{Text("")},
		{},
	}, csvPlain)
	want := "plain,\"with,comma\",\"with \"\"quote\"\"\",\"line\nbreak\",\"carriage\rreturn\",\" lead\",\"trail \",,a b\r\n\"\"\r\n\r\n"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestCSVWriterEscapesFormulasByDefault(t *testing.T) {
	row := []Value{Text("=1+1"), Text("+1"), Text("-1"), Text("@sum"), Text("\tx"), Text("\rx"), Text("ok"), Text("a=b"), Text(""), Number(-5), Int(5), Int(-5), Bool(true), Empty()}
	got := csvWritten(t, [][]Value{row}, csvPlain)
	want := "'=1+1,'+1,'-1,'@sum,'\tx,\"'\rx\",ok,a=b,,-5,5,-5,TRUE,\r\n"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	got = csvWritten(t, [][]Value{{Text("=1+1"), Text("-1")}}, CSVWriterOptions{NoBOM: true, NoEscapeFormulas: true})
	if got != "=1+1,-1\r\n" {
		t.Fatalf("%q", got)
	}
}

func TestCSVWriterTextMatchesXlsxToCSV(t *testing.T) {
	moment := time.Date(2024, 1, 5, 13, 4, 5, 120*int(time.Millisecond), time.UTC)
	rows := [][]Value{
		{Text("text"), Text(`a "quoted", text`), Text("line\nbreak"), Text(" padded ")},
		{Number(0), Number(-0.5), Number(12), Number(99999999999), Number(1.5e-7), Number(1e21), Number(123456789.123456)},
		{Bool(true), Bool(false)},
		{Date(time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC)), Date(time.Date(2024, 1, 5, 13, 4, 5, 0, time.UTC)), Date(moment)},
		{Text(""), Empty(), Text("end")},
	}
	source := buildXlsxBytes(t, Options{Location: time.UTC}, rows)
	var expected bytes.Buffer
	if _, err := XlsxToCSV(bytes.NewReader(source), &expected, XlsxToCSVOptions{ReadOptions: ReadOptions{Location: time.UTC}}); err != nil {
		t.Fatal(err)
	}
	got := csvWritten(t, rows, CSVWriterOptions{NoBOM: true, NoEscapeFormulas: true, Location: time.UTC})
	if got != expected.String() {
		t.Fatalf("got %q want %q", got, expected.String())
	}
}

func TestCSVWriterSpecialNumbers(t *testing.T) {
	got := csvWritten(t, [][]Value{{Number(math.NaN()), Number(math.Inf(1)), Number(math.Inf(-1))}}, csvPlain)
	if got != "NaN,Infinity,-Infinity\r\n" {
		t.Fatalf("%q", got)
	}
}

func TestCSVWriterDatesUseTheLocationOption(t *testing.T) {
	zone := time.FixedZone("test", 2*3600)
	moment := Date(time.Date(2024, 6, 7, 8, 9, 10, 0, time.UTC))
	if got := csvWritten(t, [][]Value{{moment}}, CSVWriterOptions{NoBOM: true, Location: time.UTC}); got != "2024-06-07 08:09:10\r\n" {
		t.Errorf("utc %q", got)
	}
	if got := csvWritten(t, [][]Value{{moment}}, CSVWriterOptions{NoBOM: true, Location: zone}); got != "2024-06-07 10:09:10\r\n" {
		t.Errorf("zone %q", got)
	}
	saved := time.Local
	time.Local = zone
	defer func() { time.Local = saved }()
	if got := csvWritten(t, [][]Value{{moment}}, csvPlain); got != "2024-06-07 10:09:10\r\n" {
		t.Errorf("default %q", got)
	}
}

func TestCSVWriterBadOptions(t *testing.T) {
	bad := []CSVWriterOptions{
		{Delimiter: `"`}, {Delimiter: "\r"}, {Delimiter: "\n"}, {Delimiter: ";;"}, {Delimiter: "\xff"},
		{EOL: "\r"}, {EOL: "crlf"},
	}
	for _, options := range bad {
		_, err := NewCSVWriter(io.Discard, options)
		var failure *ConvertError
		if !errors.As(err, &failure) || failure.Code != ConvertBadOption {
			t.Errorf("%+v: %v", options, err)
		}
		path := filepath.Join(t.TempDir(), "bad.csv")
		if _, err := CreateCSVFile(path, options); !errors.As(err, &failure) || failure.Code != ConvertBadOption {
			t.Errorf("file %+v: %v", options, err)
		}
		if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("a bad option made a file: %v", statErr)
		}
	}
}

func TestCSVWriterCallsAfterCloseFail(t *testing.T) {
	var output bytes.Buffer
	writer, _ := NewCSVWriter(&output, csvPlain)
	if err := writer.WriteRow([]Value{Text("a")}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRow([]Value{Text("b")}); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Errorf("WriteRow: %v", err)
	}
	if err := writer.WriteRows([][]Value{{Text("b")}}); err == nil {
		t.Error("WriteRows must fail")
	}
	if _, err := writer.Close(); err == nil {
		t.Error("Close must fail")
	}
	if output.String() != "a\r\n" {
		t.Errorf("%q", output.String())
	}
}

func TestCSVWriterAbortClosesAPipeWithTheCause(t *testing.T) {
	reader, pipe := io.Pipe()
	reading := readAllFromPipe(reader)
	writer, err := NewCSVWriter(pipe, csvPlain)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRow([]Value{Text("a")}); err != nil {
		t.Fatal(err)
	}
	reason := errors.New("stop")
	if err := writer.Abort(reason); err != nil {
		t.Fatal(err)
	}
	if got := <-reading; !errors.Is(got, reason) {
		t.Fatalf("want the cause, got %v", got)
	}
	if err := writer.WriteRow([]Value{Text("b")}); err == nil {
		t.Error("WriteRow after Abort must fail")
	}
	if _, err := writer.Close(); err == nil {
		t.Error("Close after Abort must fail")
	}
}

func TestCSVWriterAbortWithoutACauseGivesErrExportStopped(t *testing.T) {
	reader, pipe := io.Pipe()
	reading := readAllFromPipe(reader)
	writer, _ := NewCSVWriter(pipe, csvPlain)
	if err := writer.Abort(nil); err != nil {
		t.Fatal(err)
	}
	if got := <-reading; !errors.Is(got, ErrExportStopped) {
		t.Fatalf("got %v", got)
	}
}

func TestCSVWriterFileAbortAndFailureRemoveTheFile(t *testing.T) {
	aborted := filepath.Join(t.TempDir(), "aborted.csv")
	writer, err := CreateCSVFile(aborted, csvPlain)
	if err != nil {
		t.Fatal(err)
	}
	for index := range 5000 {
		if err := writer.WriteRow([]Value{Int(int64(index)), Text(strings.Repeat("x", 40))}); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Abort(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(aborted); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the partial file stays: %v", err)
	}

	failed := filepath.Join(t.TempDir(), "failed.csv")
	writer, err = CreateCSVFile(failed, csvPlain)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRow([]Value{Text("a")}); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRow(make([]Value, maxCSVWriterFields+1)); err == nil {
		t.Fatal("a wide row must fail")
	}
	if _, err := os.Stat(failed); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the failed file stays: %v", err)
	}
}

func TestCSVWriterAbortAfterCloseKeepsTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "done.csv")
	writer, err := CreateCSVFile(path, csvPlain)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRow([]Value{Text("a"), Int(1)}); err != nil {
		t.Fatal(err)
	}
	summary, err := writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Abort(errors.New("late")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Abort(nil); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil || string(content) != "a,1\r\n" || summary.Bytes != int64(len(content)) {
		t.Fatalf("%q %v %+v", content, err, summary)
	}
}

func TestCSVWriterFileGetsTheFullFileAtClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.csv")
	writer, err := CreateCSVFile(path, CSVWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([][]Value{{Text("id"), Text("name")}, {Int(1), Text("Ann")}}); err != nil {
		t.Fatal(err)
	}
	summary, err := writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(path)
	if string(content) != "\xef\xbb\xbfid,name\r\n1,Ann\r\n" || summary.Bytes != int64(len(content)) {
		t.Fatalf("%q %+v", content, summary)
	}
}

func TestCSVWriterOutputErrorFailsTheWriter(t *testing.T) {
	writes := 0
	sink := writerFunc(func(data []byte) (int, error) {
		writes++
		if writes > 1 {
			return 0, errors.New("disk full")
		}
		return len(data), nil
	})
	writer, _ := NewCSVWriter(sink, csvPlain)
	line := strings.Repeat("x", 100)
	var failure error
	for index := 0; index < 10000 && failure == nil; index++ {
		failure = writer.WriteRow([]Value{Int(int64(index)), Text(line)})
	}
	if failure == nil || !strings.Contains(failure.Error(), "disk full") {
		t.Fatalf("got %v", failure)
	}
	if _, err := writer.Close(); err == nil {
		t.Error("Close after a failure must fail")
	}
}

func TestCSVWriterFlushesInBoundedChunks(t *testing.T) {
	var largest, writes int
	sink := writerFunc(func(data []byte) (int, error) {
		writes++
		largest = max(largest, len(data))
		return len(data), nil
	})
	writer, _ := NewCSVWriter(sink, csvPlain)
	line := strings.Repeat("x", 100)
	for index := range 3000 {
		if err := writer.WriteRow([]Value{Int(int64(index)), Text(line)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if writes < 2 || largest > textFlushBytes+4096 {
		t.Fatalf("%d writes, largest %d", writes, largest)
	}
}

func TestCSVWriterRowLimit(t *testing.T) {
	var output bytes.Buffer
	writer, _ := NewCSVWriter(&output, csvPlain)
	full := make([]Value, maxCSVWriterFields)
	for index := range full {
		full[index] = Int(int64(index))
	}
	if err := writer.WriteRow(full); err != nil {
		t.Fatal(err)
	}
	err := writer.WriteRow(append(full, Int(0)))
	var failure *ConvertError
	if !errors.As(err, &failure) || failure.Code != ConvertTooManyFields || failure.Record != 2 || !strings.Contains(failure.Message, "16384") {
		t.Fatalf("got %v", err)
	}
	if err := writer.WriteRow([]Value{Text("a")}); err == nil {
		t.Error("the writer must be closed")
	}
}

func TestCSVWriterChecksTheRowLengthBeforeItWorks(t *testing.T) {
	var output bytes.Buffer
	writer, _ := NewCSVWriter(&output, csvPlain)
	wide := make([]Value, 4*maxCSVWriterFields)
	for index := range wide {
		wide[index] = Text(strings.Repeat("x", 64))
	}
	err := writer.WriteRow(wide)
	var failure *ConvertError
	if !errors.As(err, &failure) || failure.Code != ConvertTooManyFields {
		t.Fatalf("got %v", err)
	}
	if output.Len() != 0 {
		t.Fatalf("the writer wrote %d bytes of a row it refused", output.Len())
	}
}

func TestCSVWriterLongFieldHasNoLimit(t *testing.T) {
	long := strings.Repeat("a", 100000)
	if got := csvWritten(t, [][]Value{{Text(long)}}, csvPlain); got != long+"\r\n" {
		t.Fatal("the long field changed")
	}
}

func TestCSVWriterRoundTripWithCSVToXlsx(t *testing.T) {
	rows := [][]Value{
		{Text("id"), Text("name"), Text("amount"), Text("paid"), Text("note")},
		{Int(1), Text(`Ann, "A."`), Number(12.5), Bool(true), Text("line\nbreak")},
		{Int(2), Text("Bob"), Number(-3), Bool(false), Text("")},
	}
	text := csvWritten(t, rows, CSVWriterOptions{Location: time.UTC})
	var book bytes.Buffer
	if _, err := CSVToXlsx(strings.NewReader(text), &book, CSVToXlsxOptions{NoHeader: true}); err != nil {
		t.Fatal(err)
	}
	read := readAllRows(t, book.Bytes())
	if len(read) != 3 {
		t.Fatalf("%d rows", len(read))
	}
	expectValues(t, read[0], "id", "name", "amount", "paid", "note")
	expectValues(t, read[1], 1.0, `Ann, "A."`, 12.5, true, "line\nbreak")
	expectValues(t, read[2][:4], 2.0, "Bob", -3.0, false)
}

func TestTheCSVWriterRefusesAFormulaValue(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewCSVWriter(&output, CSVWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	err = writer.WriteRows([][]Value{{Text("a")}, {Text("b"), Formula("A1").Value()}})
	var failure *ConvertError
	if !errors.As(err, &failure) || failure.Code != ConvertBadValue || failure.Record != 2 {
		t.Fatalf("got %v", err)
	}
	if _, err := writer.Close(); err == nil {
		t.Error("Close gave no error after the refused value")
	}
}
