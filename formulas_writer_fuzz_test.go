package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"
)

func writtenSheetXML(t *testing.T, file []byte) []byte {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	for _, entry := range archive.File {
		if !strings.HasPrefix(entry.Name, "xl/worksheets/sheet") {
			continue
		}
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	t.Fatal("no sheet")
	return nil
}

func checkWellFormedXML(t *testing.T, sheet []byte) {
	t.Helper()
	decoder := xml.NewDecoder(bytes.NewReader(sheet))
	for {
		_, err := decoder.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("written sheet is not XML: %v\n%s", err, sheet)
		}
	}
}

func FuzzWriterFormulaRoundTrip(f *testing.F) {
	f.Add("SUM(A1:B2)", byte(0), "1", "A1:B2", byte(0), byte(0), "A1+1", byte(1))
	f.Add("=\"_x0041_\"&\"a<b>&\"", byte(1), "#N/A", "", byte(2), byte(2), "B1", byte(0))
	f.Add("1", byte(2), "x", "A1:XFD1", byte(1), byte(0), "C1", byte(2))
	f.Fuzz(func(t *testing.T, formula string, kind byte, result string, array string, colspan, rowspan byte, second string, secondColumn byte) {
		if len(formula) > 20000 || len(result) > 5000 || len(second) > 20000 || len(array) > 64 {
			t.Skip()
		}
		value := FormulaValue{Formula: formula, Array: array}
		switch kind % 4 {
		case 0:
			value.Result = Number(float64(len(result)))
		case 1:
			value.Result = Text(result)
		case 2:
			value.Result = Bool(len(result)%2 == 0)
		}
		var output bytes.Buffer
		writer, err := NewWriter(&output, Options{})
		if err != nil {
			t.Fatal(err)
		}
		first := []Cell{{Value: value.Value(), Colspan: int(colspan % 4), Rowspan: int(rowspan % 4)}}
		next := make([]Cell, int(secondColumn%5)+1)
		next[len(next)-1] = Cell{Value: Formula(second).Value()}
		writeErr := writer.WriteRows([]Row{{Cells: first}, {Cells: next}})
		if _, err := writer.Close(); err != nil || writeErr != nil {
			return
		}
		file := output.Bytes()
		checkWellFormedXML(t, writtenSheetXML(t, file))
		workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)))
		if err != nil {
			t.Fatalf("open written file: %v", err)
		}
		defer workbook.Close()
		for _, err := range workbook.Rows(ReadOptions{Formulas: true, Location: time.UTC}) {
			if err != nil {
				t.Fatalf("read written file: %v", err)
			}
		}
	})
}
