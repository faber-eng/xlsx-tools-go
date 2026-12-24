package xlsx

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const odsMemoryLimit = 16 << 20

func writeStreamODS(t *testing.T, tables func(io.Writer)) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "large.ods")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	add := func(name string, method uint16) io.Writer {
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		return entry
	}
	io.WriteString(add("mimetype", zip.Store), testODSType)
	content := add(odsContentPart, zip.Deflate)
	head, tail, _ := strings.Cut(odsTestContent("<marker/>", ""), "<marker/>")
	io.WriteString(content, head)
	tables(content)
	io.WriteString(content, tail)
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func odsTableOf(rows int, row func(int) string) func(io.Writer) {
	return func(output io.Writer) {
		io.WriteString(output, `<table:table table:name="A">`)
		for index := range rows {
			io.WriteString(output, row(index))
		}
		io.WriteString(output, "</table:table>")
	}
}

func odsMixedRow(index int) string {
	var cells strings.Builder
	for column := range 5 {
		fmt.Fprintf(&cells, `<table:table-cell office:value-type="float" office:value="%d"><text:p>%d</text:p></table:table-cell>`, index*10+column, index)
		fmt.Fprintf(&cells, `<table:table-cell office:value-type="string"><text:p>a shared text of row %d and column %d</text:p></table:table-cell>`, index, column)
	}
	return odsRow(cells.String())
}

func odsTextRow(index int) string {
	return odsRow(odsCell(fmt.Sprintf("<text:p>a text of the row number %d</text:p>", index)))
}

func TestTheODSReaderKeepsTheHeapFlat(t *testing.T) {
	skipUnderRace(t)
	repeatedWide := odsRow(odsCell("", ` table:number-columns-repeated="16384" office:value-type="float" office:value="1"`), ` table:number-rows-repeated="30000"`)
	cases := []struct {
		name                       string
		tables                     func(io.Writer)
		rows, cells, sheets, every int
		pause                      time.Duration
	}{
		{"262,144 rows of 10 cells", odsTableOf(262144, odsMixedRow), 262144, 2621440, 1, 20000, 0},
		{"one row of 16,384 cells, repeated 30,000 times", odsTableOf(1, func(int) string { return repeatedWide }), 30000, 491520000, 1, 3000, 0},
		{"1,000,000 empty row elements", odsTableOf(1000001, func(index int) string {
			if index == 1000000 {
				return odsTextRow(index)
			}
			return odsRow("<table:table-cell/>")
		}), 1, 1, 1, 1, 0},
		{"4,096 sheets read in a loop", func(output io.Writer) {
			for index := range 4096 {
				fmt.Fprintf(output, `<table:table table:name="a long name of the sheet %d">%s</table:table>`, index, strings.Repeat(odsTextRow(index), 20))
			}
		}, 81920, 81920, 4096, 8000, 0},
		{"a caller that waits", odsTableOf(100000, odsMixedRow), 100000, 1000000, 1, 20000, 100 * time.Millisecond},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			path := writeStreamODS(t, item.tables)
			directory := isolateTemporaryDirectory(t)
			before := int64(heapAfterGC())
			workbook, err := OpenWorkbook(path)
			if err != nil {
				t.Fatal(err)
			}
			rows, cells, highest := 0, 0, int64(0)
			for index := range workbook.Sheets() {
				for row, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(index)}) {
					if err != nil {
						t.Fatal(err)
					}
					cells += len(row.Values)
					if rows%item.every == 0 {
						time.Sleep(item.pause)
						highest = max(highest, int64(heapAfterGC())-before)
					}
					rows++
				}
			}
			sheets := len(workbook.Sheets())
			if err := workbook.Close(); err != nil {
				t.Fatal(err)
			}
			wantNoTemporaryFiles(t, directory)
			t.Logf("live heap %.2f MB at most", float64(highest)/(1<<20))
			if rows != item.rows || cells != item.cells || sheets != item.sheets {
				t.Errorf("%d rows, %d cells, %d sheets", rows, cells, sheets)
			}
			if highest > odsMemoryLimit {
				t.Errorf("the live heap is %d bytes", highest)
			}
		})
	}
}
