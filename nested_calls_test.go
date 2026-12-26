package xlsx

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"testing"
)

const (
	nestedPartsHash  = "3ce55f1cc18b9925ecf8f579978741dc1d96e11cc459ac275c277a092ac1e0a9"
	nestedOutputHash = "4115713e578124d20dcaf7823f0df6367bf2135a442fe6d62c2a0a51272cf0b3"
)

func nestedRow(number int64) Row {
	return Row{Cells: []Cell{{Value: Int(number)}, {Value: Text("row")}}}
}

func writeNestedCalls(t testing.TB, writer *Writer) {
	t.Helper()
	mustWrite(t, writer.WriteSeq(func(yield func(Row) bool) {
		yield(nestedRow(1))
		mustWrite(t, writer.AddImage(ImageBytes(buildPNG(3, 3)), "D1"))
		mustWrite(t, writer.WriteRows([]Row{nestedRow(2)}))
		yield(nestedRow(3))
		mustWrite(t, writer.WriteValues([][]Value{{Int(4)}}))
		mustWrite(t, writer.WriteChunk("<tr><td>5</td></tr>"))
		mustWrite(t, writer.AddSheet("Two"))
		yield(nestedRow(6))
		mustWrite(t, writer.WriteObjects([]map[string]any{{"a": 7}}))
		mustWrite(t, writer.AddChart("E2", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "A"}}}))
		mustWrite(t, writer.WriteSeq(func(inner func(Row) bool) {
			inner(nestedRow(8))
			mustWrite(t, writer.WriteRows([]Row{nestedRow(9)}))
		}))
		yield(nestedRow(10))
	}))
}

func hashOf(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func hashOfParts(t testing.TB, content, picture []byte) string {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	var parts bytes.Buffer
	for _, file := range archive.File {
		part, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(part)
		if err := errors.Join(err, part.Close()); err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(data, picture) {
			data = []byte("the picture")
		}
		fmt.Fprintf(&parts, "%q %d %d\n", file.Name, file.Method, len(data))
		parts.Write(data)
	}
	return hashOf(parts.Bytes())
}

func TestNestedCallsGiveTheSamePartsAsBefore(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	writeNestedCalls(t, writer)
	result, err := writer.Close()
	if err != nil || result.Rows != 11 {
		t.Fatalf("rows %d, %v", result.Rows, err)
	}
	if got := hashOfParts(t, output.Bytes(), buildPNG(3, 3)); got != nestedPartsHash {
		t.Fatalf("the parts changed: %s", got)
	}
}

type reentrantOutput struct {
	bytes.Buffer
	call func()
}

func (o *reentrantOutput) Write(chunk []byte) (int, error) {
	if call := o.call; call != nil {
		o.call = nil
		call()
	}
	return o.Buffer.Write(chunk)
}

func TestACSVCallFromTheWriteOfTheOutputWorksAsBefore(t *testing.T) {
	output := &reentrantOutput{}
	writer, err := NewCSVWriter(output, CSVWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	long := []Value{Text(abortNoise(textFlushBytes, 1))}
	output.call = func() { mustWrite(t, writer.WriteRows([][]Value{{Int(2)}})) }
	mustWrite(t, writer.WriteRow(long))
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if got := hashOf(output.Bytes()); got != nestedOutputHash {
		t.Fatalf("the bytes changed: %s", got)
	}
}

func TestAFailedNestedCallStopsTheWriterAsBefore(t *testing.T) {
	folders := newAbortFolders(t)
	writer, err := CreateFile(folders.path, Options{TempDir: folders.temp})
	if err != nil {
		t.Fatal(err)
	}
	err = writer.WriteSeq(func(yield func(Row) bool) {
		yield(nestedRow(1))
		if writer.AddImage(ImageBytes(buildPNG(2, 2)), "nowhere") == nil {
			t.Error("AddImage must fail")
		}
		folders.expectOldFile(t)
		yield(nestedRow(2))
	})
	if err == nil || err.Error() != errWriterClosed.Error() {
		t.Fatalf("got %v", err)
	}
	folders.expectOldFile(t)
}

func TestNestedCallsAfterAStopLeaveTheCleanupToTheOutermostCall(t *testing.T) {
	folders := newAbortFolders(t)
	writer, err := CreateFile(folders.path, Options{TempDir: folders.temp, Async: true})
	if err != nil {
		t.Fatal(err)
	}
	expectStopped(t, "outer", writer.WriteSeq(func(yield func(Row) bool) {
		mustWrite(t, writer.AddImage(ImageBytes(buildPNG(3, 3)), "D1"))
		expectStopped(t, "nested WriteSeq", writer.WriteSeq(func(inner func(Row) bool) {
			inner(nestedRow(1))
			if err := writer.Abort(errAbortTest); err != nil {
				t.Error(err)
			}
		}), errAbortTest)
		_, closeErr := writer.Close()
		expectStopped(t, "nested Close", closeErr, errAbortTest)
		expectStopped(t, "nested AddSheet", writer.AddSheet("Two"), errAbortTest)
		if names := leftovers(t, folders.temp); len(names) == 0 {
			t.Error("a nested call removed the temporary files")
		}
		if writer.done.Load() {
			t.Error("a nested call did the cleanup")
		}
	}), errAbortTest)
	folders.expectOldFile(t)
}

func TestARecoveredPanicOfANestedCallKeepsTheWriter(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{})
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, writer.WriteSeq(func(yield func(Row) bool) {
		func() {
			defer func() { recover() }()
			writer.WriteSeq(func(func(Row) bool) { panic("boom") })
		}()
		yield(nestedRow(1))
	}))
	if result, err := writer.Close(); err != nil || result.Rows != 1 {
		t.Fatalf("rows %d, %v", result.Rows, err)
	}
}

func TestACallDuringTheCleanupDoesNotTouchTheWriter(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !writer.claimCleanup() {
		t.Fatal("no call runs")
	}
	if err := writer.WriteRows([]Row{nestedRow(1)}); !errors.Is(err, errWriterClosed) {
		t.Fatalf("got %v", err)
	}
	writer.requestStop(errAbortTest)
	expectStopped(t, "during the cleanup", writer.WriteRows(nil), errAbortTest)
	if err := writer.Abort(errAbortTest); err != nil || writer.done.Load() || writer.closed {
		t.Fatalf("a second cleanup ran: %v", err)
	}
	writer.endCleanup()
	expectStopped(t, "the next call cleans up", writer.WriteRows(nil), errAbortTest)
	if !writer.done.Load() || writer.running.Load() != 0 {
		t.Fatalf("done %v, running %d", writer.done.Load(), writer.running.Load())
	}
}

func TestCSVWriterAbortFromTheWriteOfTheOutput(t *testing.T) {
	for _, during := range []string{"WriteRow", "Close"} {
		output := &abortingOutput{}
		writer, err := NewCSVWriter(output, CSVWriterOptions{})
		if err != nil {
			t.Fatal(err)
		}
		output.abort = func() {
			if err := writer.Abort(errAbortTest); err != nil {
				t.Error(err)
			}
		}
		if during == "WriteRow" {
			err = writer.WriteRow([]Value{Text(abortNoise(textFlushBytes, 1))})
		} else {
			mustWrite(t, writer.WriteRow([]Value{Int(1)}))
			_, err = writer.Close()
		}
		expectStopped(t, during, err, errAbortTest)
		expectStopped(t, "the next call", writer.WriteRow(nil), errAbortTest)
	}
}

type endlessImage struct {
	head  []byte
	abort func()
	reads int
}

func (r *endlessImage) Read(target []byte) (int, error) {
	r.reads++
	if r.reads == 1 {
		return copy(target, r.head), nil
	}
	if r.reads == 3 {
		r.abort()
	}
	if r.reads > 1000 {
		return 0, errors.New("the read did not stop")
	}
	return copy(target, make([]byte, 16)), nil
}

func TestAbortStopsALongPictureReadAtTheNextBlock(t *testing.T) {
	folders := newAbortFolders(t)
	writer, err := CreateFile(folders.path, Options{TempDir: folders.temp})
	if err != nil {
		t.Fatal(err)
	}
	reader := &endlessImage{head: buildPNG(4, 4)[:40]}
	reader.abort = func() {
		done := make(chan struct{})
		go func() {
			writer.Abort(errAbortTest)
			close(done)
		}()
		<-done
	}
	expectStopped(t, "AddImage", writer.AddImage(ImageReader(reader), "A1"), errAbortTest)
	if reader.reads != 3 {
		t.Fatalf("%d reads", reader.reads)
	}
	folders.expectOldFile(t)
}

func TestAbortAtRandomMomentsWithNestedCalls(t *testing.T) {
	before := abortGoroutines()
	source := newAbortRandom(11)
	moments := newAbortMoments(source)
	for round := 0; moments.running(); round++ {
		folders := newAbortFolders(t)
		options := Options{TempDir: folders.temp, Async: round%2 == 0}
		if round%5 == 4 {
			options.Password = "secret"
		}
		writer, err := CreateFile(folders.path, options)
		if err != nil {
			t.Fatal(err)
		}
		call := func() error {
			var nested []error
			keep := func(err error) { nested = append(nested, err) }
			outer := writer.WriteSeq(func(yield func(Row) bool) {
				for index := range 8 {
					keep(writer.AddImage(ImageBytes(buildPNG(3, 3)), "D1"))
					keep(writer.WriteRows([]Row{nestedRow(int64(index))}))
					keep(writer.WriteSeq(func(inner func(Row) bool) { inner(nestedRow(2)) }))
					if !yield(nestedRow(1)) {
						return
					}
				}
			})
			for _, err := range nested {
				if err != nil && !errors.Is(err, errAbortTest) {
					t.Errorf("nested: %v", err)
				}
			}
			if outer != nil {
				return outer
			}
			_, err := writer.Close()
			return err
		}
		moments.run(t, folders, call, writer.Abort)
	}
	moments.expectBothResults(t)
	expectGoroutines(t, before)
}
