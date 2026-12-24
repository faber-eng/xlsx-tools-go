package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"runtime"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type odsGiven struct {
	number int
	values []any
}

func odsRow(cells string, attributes ...string) string {
	return "<table:table-row" + strings.Join(attributes, "") + ">" + cells + "</table:table-row>"
}

func odsCell(content string, attributes ...string) string {
	return "<table:table-cell" + strings.Join(attributes, "") + ">" + content + "</table:table-cell>"
}

func odsTyped(kind, name, value, shown string, attributes ...string) string {
	return odsCell("<text:p>"+shown+"</text:p>", ` office:value-type="`+kind+`" office:`+name+`="`+value+`"`+strings.Join(attributes, ""))
}

func odsWord(text string, attributes ...string) string {
	return odsCell("<text:p>"+text+"</text:p>", ` office:value-type="string"`+strings.Join(attributes, ""))
}

func odsColumns(count int) string {
	return ` table:number-columns-repeated="` + strconv.Itoa(count) + `"`
}

func odsRepeated(count int) string {
	return ` table:number-rows-repeated="` + strconv.Itoa(count) + `"`
}

func odsPlain(values []Value) []any {
	result := make([]any, len(values))
	for index := range values {
		switch values[index].Kind() {
		case ValueText:
			result[index], _ = values[index].AsText()
		case ValueNumber:
			result[index], _ = values[index].AsNumber()
		case ValueBoolean:
			result[index], _ = values[index].AsBool()
		case ValueDate:
			result[index], _ = values[index].AsTime()
		}
	}
	return result
}

func openODS(t testing.TB, file []byte, options ...OpenOption) *Workbook {
	t.Helper()
	workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), options...)
	if err != nil {
		t.Fatal(err)
	}
	if workbook.Format() != formatODS {
		t.Fatalf("format %q", workbook.Format())
	}
	t.Cleanup(func() { workbook.Close() })
	return workbook
}

func odsCollect(workbook *Workbook, options ReadOptions) ([]odsGiven, error) {
	given := []odsGiven{}
	for row, err := range workbook.Rows(options) {
		if err != nil {
			return given, err
		}
		given = append(given, odsGiven{row.Number, odsPlain(row.Values)})
	}
	return given, nil
}

func odsRead(t *testing.T, rows string, options ReadOptions) []odsGiven {
	t.Helper()
	if options.Location == nil {
		options.Location = time.UTC
	}
	given, err := odsCollect(openODS(t, buildTestODS(t, odsTestTable("A", rows, ""), odsFile{})), options)
	if err != nil {
		t.Fatal(err)
	}
	return given
}

func odsValues(t *testing.T, cells string, options ...ReadOptions) []any {
	t.Helper()
	var chosen ReadOptions
	if len(options) > 0 {
		chosen = options[0]
	}
	rows := odsRead(t, odsRow(cells), chosen)
	if len(rows) == 0 {
		return []any{}
	}
	return rows[0].values
}

func odsRefused(t *testing.T, rows string, code ReadErrorCode, pattern string, options ...OpenOption) {
	t.Helper()
	_, err := odsCollect(openODS(t, buildTestODS(t, odsTestTable("A", rows, ""), odsFile{}), options...), ReadOptions{})
	wantReadFailure(t, pattern, err, code, pattern)
}

func wantODSRows(t *testing.T, got []odsGiven, want ...odsGiven) {
	t.Helper()
	if !reflect.DeepEqual(got, append([]odsGiven{}, want...)) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func wantODSValues(t *testing.T, got []any, want ...any) {
	t.Helper()
	if !reflect.DeepEqual(got, append([]any{}, want...)) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

func utc(year int, month time.Month, day, hour, minute, second int) time.Time {
	return time.Date(year, month, day, hour, minute, second, 0, time.UTC)
}

func TestEachODSValueTypeGivesItsAttribute(t *testing.T) {
	cells := odsTyped("float", "value", "1.5", "shown") + odsTyped("currency", "value", "-2", "shown") + odsTyped("percentage", "value", "0.5", "shown") +
		odsTyped("date", "date-value", "2026-12-25T10:30:00", "shown") + odsTyped("time", "time-value", "PT36H", "shown") + odsTyped("boolean", "boolean-value", "true", "shown") +
		odsTyped("string", "string-value", "real", "shown") + odsWord("plain")
	wantODSValues(t, odsValues(t, cells), 1.5, -2.0, 0.5, utc(2026, 12, 25, 10, 30, 0), utc(1900, 1, 1, 12, 0, 0), true, "real", "plain")
	serials := odsValues(t, cells, ReadOptions{SerialDates: true})
	if serials[4] != 1.5 || serials[3] != 46381.4375 {
		t.Errorf("got %v", serials)
	}
	if got := odsValues(t, cells, ReadOptions{Formulas: true}); !reflect.DeepEqual(got, odsValues(t, cells)) {
		t.Errorf("got %v", got)
	}
}

func TestAMissingODSAttributeGivesTheTextOfTheCell(t *testing.T) {
	cells := odsCell("<text:p>1</text:p>", ` office:value-type="float"`) + odsTyped("date", "date-value", "", "d") + odsTyped("time", "time-value", "", "t") +
		odsTyped("boolean", "boolean-value", "", "b") + odsTyped("string", "string-value", "", "s") + odsCell("<text:p>x</text:p>") + odsTyped("other", "value", "5", "o")
	wantODSValues(t, odsValues(t, cells), "1", "d", "t", "b", "s", "x", "o")
	odsRefused(t, odsRow(odsWord("a")+odsTyped("float", "value", "1x", "shown")), CodeBadValue, `Cell B1 is not valid: "1x" is not a number`)
}

func TestTheNamespaceOfValueTypeDecides(t *testing.T) {
	attributes := []string{`office:value-type="string"`, `calcext:value-type="float"`, `office:string-value="s"`}
	for _, order := range [][3]int{{0, 1, 2}, {1, 0, 2}, {2, 1, 0}} {
		text := ""
		for _, index := range order {
			text += " " + attributes[index]
		}
		wantODSValues(t, odsValues(t, odsCell("<text:p>p</text:p>", text)), "s")
	}
}

func TestAnODSErrorCellGivesItsShownText(t *testing.T) {
	formula := ` table:formula="of:=1/0"`
	cases := []struct {
		cell string
		want any
	}{
		{odsTyped("string", "string-value", "hidden", "#DIV/0!", ` calcext:value-type="error"`), "#DIV/0!"},
		{odsTyped("float", "value", "0", "Err:502", formula), "Err:502"},
		{odsCell("<text:p>#REF!</text:p>", ` office:value-type="float"`+formula), "#REF!"},
		{odsTyped("float", "value", "0", "0.00", formula), 0.0},
		{odsTyped("float", "value", "0", "Err:502"), 0.0},
		{odsTyped("float", "value", "0", "Err:502", formula+` calcext:value-type="float"`), 0.0},
		{odsTyped("float", "value", "7", "Err:502", formula), 7.0},
	}
	for _, item := range cases {
		wantODSValues(t, odsValues(t, item.cell), item.want)
	}
}

func TestTheTextOfAnODSCell(t *testing.T) {
	cases := [][2]string{
		{"<text:p>a</text:p><text:p/><text:p>b</text:p>", "a\n\nb"},
		{"<text:p>\n  a \n\t b  \n</text:p>", "a b"},
		{"<text:p> a   <text:span> b</text:span></text:p><text:p> c </text:p>", " a    b\n c "},
		{`<text:p>a<text:s/>b<text:s text:c="3"/>c<text:tab/>d<text:line-break/>e</text:p>`, "a b   c\td\ne"},
		{"<text:p>a <text:span>b</text:span> <text:a>c</text:a></text:p>", "a b c"},
		{"<text:p>a<text:note><text:p>no</text:p></text:note>b<draw:frame><text:p>no</text:p></draw:frame>c</text:p>", "abc"},
		{"<office:annotation><text:p>note</text:p></office:annotation><text:p>a</text:p><draw:frame><text:p>no</text:p></draw:frame>", "a"},
		{"<text:list><text:list-item><text:p>a</text:p></text:list-item><text:list-item><text:p>b</text:p></text:list-item></text:list><text:h>c</text:h>", "a\nb\nc"},
		{"<text:p><text:ruby><text:ruby-base>a</text:ruby-base><text:ruby-text>no</text:ruby-text></text:ruby></text:p>", "a"},
		{"<text:p>&lt;&amp;é日<![CDATA[<b>]]></text:p>", "<&é日<b>"},
		{"<text:p>out</text:p><table:table><table:table-row><table:table-cell><text:p>in</text:p></table:table-cell></table:table-row></table:table>", "out"},
	}
	for _, item := range cases {
		wantODSValues(t, odsValues(t, odsCell(item[0])), item[1])
	}
	odsRefused(t, odsRow(odsCell(`<text:p>a<text:s text:c="2000000000"/></text:p>`)), CodeLimit, "cell text is longer than 1048576")
}

func TestEmptyODSCellsMoveTheColumn(t *testing.T) {
	cells := odsCell("", odsColumns(2)) + odsWord("a") + odsCell("") + odsWord("") + odsWord("b") + odsCell("", odsColumns(16000)) + odsCell("", odsColumns(2147483647)) + odsCell("", odsColumns(5))
	wantODSValues(t, odsValues(t, cells), nil, nil, "a", nil, nil, "b")
	wantODSRows(t, odsRead(t, odsRow(odsCell("", odsColumns(16384)))+odsRow(""), ReadOptions{}))
}

func TestACoveredODSCellKeepsItsPlaceAndValue(t *testing.T) {
	cells := odsWord("a", ` table:number-columns-spanned="3"`) + "<table:covered-table-cell/><table:covered-table-cell><text:p>c</text:p></table:covered-table-cell>" + odsWord("d")
	wantODSValues(t, odsValues(t, cells), "a", nil, "c", "d")
}

func TestRepeatedODSCellsAndRows(t *testing.T) {
	cells := odsWord("a", odsColumns(3)) + odsTyped("float", "value", "1", "1", odsColumns(0)) + odsTyped("float", "value", "2", "2", odsColumns(-4))
	wantODSValues(t, odsValues(t, cells), "a", "a", "a", 1.0, 2.0)
	rows := odsRow(odsWord("a"), odsRepeated(2)) + odsRow(odsCell(""), odsRepeated(3)) + odsRow(odsWord("b")) + odsRow(odsCell(""), odsRepeated(1048570))
	a, b, empty := []any{"a"}, []any{"b"}, []any{}
	wantODSRows(t, odsRead(t, rows, ReadOptions{}), odsGiven{1, a}, odsGiven{2, a}, odsGiven{6, b})
	wantODSRows(t, odsRead(t, odsRow("")+rows, ReadOptions{BlankRows: true}),
		odsGiven{1, empty}, odsGiven{2, a}, odsGiven{3, a}, odsGiven{4, empty}, odsGiven{5, empty}, odsGiven{6, empty}, odsGiven{7, b})
}

func TestNoTwoODSRowsShareASlice(t *testing.T) {
	file := buildTestODS(t, odsTestTable("A", odsRow(odsTyped("date", "date-value", "2026-12-25", "d", odsColumns(2)), odsRepeated(3)), ""), odsFile{})
	var rows []ReadRow
	for row, err := range openODS(t, file).Rows(ReadOptions{Location: time.UTC}) {
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	if len(rows) != 3 {
		t.Fatalf("%d rows", len(rows))
	}
	rows[0].Values[0] = Text("changed")
	rows[1].Values[1] = Text("changed")
	day := utc(2026, 12, 25, 0, 0, 0)
	wantODSValues(t, odsPlain(rows[2].Values), day, day)
	wantODSValues(t, odsPlain(rows[1].Values), day, "changed")
}

func TestManyRepeatedODSDatesKeepOneRowInMemory(t *testing.T) {
	file := buildTestODS(t, odsTestTable("A", strings.Repeat(odsRow(odsTyped("date", "date-value", "2026-12-25", "d", odsColumns(16384))), 60), ""), odsFile{})
	workbook := openODS(t, file)
	before := heapAfterGC()
	count := 0
	for row, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		if count++; count%20 == 1 {
			if held := int64(heapAfterGC()) - int64(before); held > 32<<20 {
				t.Errorf("the reader holds %d bytes", held)
			}
		}
		if len(row.Values) != 16384 {
			t.Fatalf("%d values", len(row.Values))
		}
	}
	if count != 60 {
		t.Errorf("%d rows", count)
	}
}

func TestODSGroupsAreTransparent(t *testing.T) {
	rows := `<table:title>t</table:title><table:table-column table:number-columns-repeated="16384"/><table:table-header-rows>` + odsRow(odsWord("h")) + "</table:table-header-rows>" +
		"<table:table-row-group><table:table-row-group><table:table-rows>" + odsRow(odsWord("a")) + "</table:table-rows></table:table-row-group>" + odsRow(odsWord("b")) + "</table:table-row-group>" +
		"<table:shapes>" + odsRow(odsWord("no")) + "</table:shapes>" + odsRow("<office:forms>"+odsWord("no")+"</office:forms>"+odsWord("c"))
	wantODSRows(t, odsRead(t, rows, ReadOptions{}), odsGiven{1, []any{"h"}}, odsGiven{2, []any{"a"}}, odsGiven{3, []any{"b"}}, odsGiven{4, []any{"c"}})
}

func TestTheODSSheetLimits(t *testing.T) {
	for _, cells := range []string{odsCell("", odsColumns(16383)) + odsWord("z"), odsWord("z", odsColumns(16384))} {
		if got := len(odsValues(t, cells)); got != 16384 {
			t.Errorf("%d values", got)
		}
	}
	odsRefused(t, odsRow(odsCell("", odsColumns(16384))+odsWord("z")), CodeLimit, "Row 1 has more than 16384 cells")
	odsRefused(t, odsRow(odsWord("z", odsColumns(16385))), CodeLimit, "Row 1 has more than 16384 cells")
	wantODSRows(t, odsRead(t, odsRow("", odsRepeated(1048575))+odsRow(odsWord("z")), ReadOptions{}), odsGiven{1048576, []any{"z"}})
	odsRefused(t, odsRow("", odsRepeated(1048576))+odsRow(odsWord("z")), CodeBadValue, "past the Excel limit of 1048576 rows")
	odsRefused(t, odsRow(odsWord("z"), odsRepeated(1048577)), CodeBadValue, "past the Excel limit of 1048576 rows")
	odsRefused(t, odsRow(odsWord(strings.Repeat("x", 2100), odsColumns(16000))), CodeLimit, "Row 1 has more than 33554432 characters of text")
	if got := len(odsValues(t, odsWord(strings.Repeat("é", 2097), odsColumns(16000)))); got != 16000 {
		t.Errorf("%d values", got)
	}
}

func TestEachODSCopyCountsAgainstTheBudgets(t *testing.T) {
	file := buildTestODS(t, odsTestTable("A", odsRow(odsWord("abc", odsColumns(2)), odsRepeated(10)), ""), odsFile{})
	cases := []struct {
		options []OpenOption
		rows    int
		message string
	}{
		{[]OpenOption{WithMaxCells(7)}, 3, "more than 7 cell slots"},
		{[]OpenOption{WithMaxTextChars(20)}, 3, "more than 20 characters of cell text"},
		{[]OpenOption{WithMaxTextBytes(20)}, 3, "more than 20 bytes of cell text"},
		{[]OpenOption{WithMaxCells(5), WithMaxTextChars(17)}, 2, "cell slots"},
	}
	for _, item := range cases {
		given, err := odsCollect(openODS(t, file, item.options...), ReadOptions{})
		wantReadFailure(t, item.message, err, CodeLimit, item.message)
		if len(given) != item.rows {
			t.Errorf("%s: %d rows", item.message, len(given))
		}
	}
	odsRefused(t, odsRow(odsCell(""), odsRepeated(100))+odsRow(odsWord("a")), CodeLimit, "cell slots", WithMaxCells(0))
	blank := buildTestODS(t, odsTestTable("A", odsRow("", odsRepeated(100))+odsRow(odsWord("a")), ""), odsFile{})
	given, err := odsCollect(openODS(t, blank, WithMaxCells(40)), ReadOptions{BlankRows: true})
	wantReadFailure(t, "blank", err, CodeLimit, "cell slots")
	if len(given) != 40 {
		t.Errorf("%d blank rows", len(given))
	}
}

func TestABillionODSCellsStopAtMaxCells(t *testing.T) {
	file := buildTestODS(t, odsTestTable("A", odsRow(odsTyped("float", "value", "1", "1", odsColumns(16384)), odsRepeated(1048576)), ""), odsFile{})
	count := 0
	var failure error
	for _, err := range openODS(t, file, WithMaxCells(20000000)).Rows(ReadOptions{}) {
		if err != nil {
			failure = err
			break
		}
		count++
	}
	wantReadFailure(t, "cells", failure, CodeLimit, "cell slots")
	if count != 1220 {
		t.Errorf("%d rows", count)
	}
}

func manyODSTables(count int) string {
	var tables strings.Builder
	for index := range count {
		tables.WriteString(odsTestTable(fmt.Sprintf("S%d", index), odsRow(odsWord(fmt.Sprintf("é%d", index)))+odsRow(odsTyped("float", "value", strconv.Itoa(index), "shown")), ""))
	}
	return tables.String()
}

func odsSheetRows(workbook *Workbook, index int) ([]odsGiven, error) {
	return odsCollect(workbook, ReadOptions{Sheet: SheetByIndex(index)})
}

func wantODSSheetOfMany(t *testing.T, workbook *Workbook, index int) {
	t.Helper()
	given, err := odsSheetRows(workbook, index)
	if err != nil {
		t.Errorf("sheet %d: %v", index, err)
		return
	}
	wantODSRows(t, given, odsGiven{1, []any{fmt.Sprintf("é%d", index)}}, odsGiven{2, []any{float64(index)}})
}

func TestTheODSSheetsFromTheZipAndFromTheTemporaryFile(t *testing.T) {
	file := buildTestODS(t, manyODSTables(20), odsFile{})
	directory := isolateTemporaryDirectory(t)
	for _, minimum := range []int64{0, odsMinimumDroppedBytes} {
		workbook := openODS(t, file)
		workbook.ods.ranges.minimumDropped = minimum
		for index := range 20 {
			wantODSSheetOfMany(t, workbook, index)
		}
		for index := 19; index >= 0; index-- {
			wantODSSheetOfMany(t, workbook, index)
		}
		var group sync.WaitGroup
		for index := range 20 {
			group.Add(1)
			go func() {
				defer group.Done()
				wantODSSheetOfMany(t, workbook, index)
			}()
		}
		group.Wait()
		folders := temporaryFiles(t, directory)
		if minimum == 0 {
			if len(folders) != 1 || !strings.HasPrefix(folders[0], "xlsx-tools-ods-") {
				t.Fatalf("got %q", folders)
			}
			info, err := os.Stat(directory + "/" + folders[0] + "/content.xml")
			if err != nil || info.Size() != int64(workbook.ods.content.entry.size) {
				t.Fatalf("got %v, %v", info, err)
			}
			folder, err := os.Stat(directory + "/" + folders[0])
			if err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS != "windows" && (info.Mode().Perm()&0o077 != 0 || folder.Mode().Perm()&0o077 != 0) {
				t.Errorf("other users can open the temporary file: %v in %v", info.Mode(), folder.Mode())
			}
		} else if len(folders) != 0 {
			t.Fatalf("got %q", folders)
		}
		for range 2 {
			if err := workbook.Close(); err != nil {
				t.Fatal(err)
			}
		}
		if left := temporaryFiles(t, directory); len(left) != 0 {
			t.Fatalf("left %q", left)
		}
		_, err := odsSheetRows(workbook, 0)
		wantReadFailure(t, "closed", err, CodeClosed, "The workbook is closed")
	}
}

func TestAFailedODSTemporaryFileLeavesNothing(t *testing.T) {
	file := buildTestODS(t, manyODSTables(20), odsFile{})
	directory := isolateTemporaryDirectory(t)
	workbook := openODS(t, file)
	ranges := workbook.ods.ranges
	ranges.minimumDropped, ranges.maximumBytes = 0, 100
	message := regexp.MustCompile("only from a part of 100 bytes at most")
	for range 2 {
		for index := range 20 {
			if _, err := odsSheetRows(workbook, index); err != nil && !message.MatchString(err.Error()) {
				t.Fatal(err)
			}
		}
	}
	_, err := odsSheetRows(workbook, 19)
	wantReadFailure(t, "maximum", err, CodeLimit, message.String())
	ranges.maximumBytes = odsMaximumSpoolBytes
	wantODSSheetOfMany(t, workbook, 19)
	if got := temporaryFiles(t, directory); len(got) != 1 {
		t.Errorf("got %q", got)
	}
	workbook.Close()
	if got := temporaryFiles(t, directory); len(got) != 0 {
		t.Errorf("left %q", got)
	}
}

func TestADamagedODSTemporaryFileLeavesNothing(t *testing.T) {
	file := buildTestODS(t, manyODSTables(20), odsFile{})
	directory := isolateTemporaryDirectory(t)
	workbook := openODS(t, file)
	workbook.ods.ranges.minimumDropped = 0
	workbook.ods.ranges.entry.crc++
	workbook.ods.ranges.dropped = int64(^uint64(0) >> 1)
	for range 2 {
		_, err := odsSheetRows(workbook, 19)
		wantReadFailure(t, "crc", err, CodeBadZip, "CRC-32")
		if got := temporaryFiles(t, directory); len(got) != 0 {
			t.Fatalf("left %q", got)
		}
	}
}

func TestCloseDuringTheODSTemporaryFileRemovesIt(t *testing.T) {
	var rows strings.Builder
	for index := range 20000 {
		rows.WriteString(odsRow(odsWord(fmt.Sprintf("text %d", index))))
	}
	file := buildTestODS(t, odsTestTable("A", rows.String(), "")+odsTestTable("B", odsRow(odsWord("b")), ""), odsFile{})
	directory := isolateTemporaryDirectory(t)
	outcomes := map[string]int{}
	for attempt := range 30 {
		workbook := openODS(t, file)
		workbook.ods.ranges.minimumDropped = 0
		workbook.ods.ranges.dropped = int64(^uint64(0) >> 1)
		finished := make(chan error, 3)
		for range 3 {
			go func() {
				_, err := odsSheetRows(workbook, 1)
				finished <- err
			}()
		}
		time.Sleep(time.Duration(attempt%10) * time.Millisecond)
		if err := workbook.Close(); err != nil {
			t.Fatal(err)
		}
		if got := temporaryFiles(t, directory); len(got) != 0 {
			t.Fatalf("left after Close: %q", got)
		}
		for range 3 {
			err := <-finished
			var failure *ReadError
			switch {
			case err == nil:
				outcomes["read"]++
			case errors.As(err, &failure) && failure.Code == CodeClosed:
				outcomes["closed"]++
			default:
				t.Fatal(err)
			}
		}
		if got := temporaryFiles(t, directory); len(got) != 0 {
			t.Fatalf("left: %q", got)
		}
	}
	t.Log(outcomes)
	if outcomes["closed"] == 0 {
		t.Error("no read met the close")
	}
}

func TestMaxUncompressedBytesCountsTheODSRanges(t *testing.T) {
	tables := manyODSTables(20)
	file := buildTestODS(t, tables, odsFile{})
	sheets := openODS(t, file).ods.content.sheets
	enough := int64(len(testODSType)+len(odsTestContent(tables, ""))) + sheets[19].end - sheets[19].start
	workbook := openODS(t, file, WithMaxUncompressedBytes(enough))
	wantODSSheetOfMany(t, workbook, 19)
	_, err := odsSheetRows(workbook, 0)
	wantReadFailure(t, "budget", err, CodeLimit, "MaxUncompressedBytes limit")
}

func TestAnODSBreakAndTheHeaderRow(t *testing.T) {
	rows := odsRow(odsWord("k")+odsWord("n")) + odsRow(odsWord("x")+odsTyped("float", "value", "1", "1")) + odsRow(odsWord("y"))
	workbook := openODS(t, buildTestODS(t, odsTestTable("A", rows, ""), odsFile{}))
	for range workbook.Rows(ReadOptions{}) {
		break
	}
	var objects []map[string]any
	for object, err := range workbook.Objects(ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		values := odsPlain(object.Values)
		objects = append(objects, map[string]any{object.Keys[0]: values[0], object.Keys[1]: values[1]})
	}
	want := []map[string]any{{"k": "x", "n": 1.0}, {"k": "y", "n": nil}}
	if !reflect.DeepEqual(objects, want) {
		t.Errorf("got %v", objects)
	}
}
