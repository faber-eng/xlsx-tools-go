package xlsx

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	odsAttackTimeLimit = 2 * time.Second
	odsAttackHeapLimit = 64 << 20
	odsKeptRows        = 16
	odsOverCellLimit   = 1048700
	odsOverTokenLimit  = 1060000
)

type odsOutcome struct {
	code    ReadErrorCode
	message string
	rows    int
	first   []odsGiven
}

func odsAttack(t *testing.T, file []byte, options ...OpenOption) odsOutcome {
	t.Helper()
	skipUnderRace(t)
	base := int64(heapAfterGC())
	stop, peaked := make(chan struct{}), make(chan int64)
	go func() {
		peak := int64(0)
		var stats runtime.MemStats
		for {
			runtime.ReadMemStats(&stats)
			used := int64(stats.HeapAlloc) - base
			if used >= odsAttackHeapLimit {
				runtime.GC()
				runtime.ReadMemStats(&stats)
				used = int64(stats.HeapAlloc) - base
			}
			peak = max(peak, used)
			select {
			case <-stop:
				peaked <- peak
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	outcome := odsOutcome{}
	started := time.Now()
	err := func() error {
		workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), options...)
		if err != nil {
			return err
		}
		defer workbook.Close()
		for index := range workbook.Sheets() {
			for row, err := range workbook.Rows(ReadOptions{Sheet: SheetByIndex(index), Location: time.UTC}) {
				if err != nil {
					return err
				}
				if len(outcome.first) < odsKeptRows {
					outcome.first = append(outcome.first, odsGiven{row.Number, odsPlain(row.Values)})
				}
				outcome.rows++
			}
		}
		return nil
	}()
	elapsed := time.Since(started)
	close(stop)
	if peak := <-peaked; peak >= odsAttackHeapLimit {
		t.Errorf("%d bytes of heap growth", peak)
	}
	if elapsed >= odsAttackTimeLimit {
		t.Errorf("the read took %v", elapsed)
	}
	if err != nil {
		var failure *ReadError
		if !errors.As(err, &failure) {
			t.Fatal(err)
		}
		outcome.code, outcome.message = failure.Code, failure.Message
	}
	return outcome
}

func odsExpectCode(t *testing.T, file []byte, code ReadErrorCode, options ...OpenOption) odsOutcome {
	t.Helper()
	outcome := odsAttack(t, file, options...)
	if outcome.code != code {
		t.Errorf("got %q %s, want %q", outcome.code, outcome.message, code)
	}
	return outcome
}

func odsExpectRows(t *testing.T, file []byte, want ...odsGiven) {
	t.Helper()
	outcome := odsExpectCode(t, file, "")
	if !reflect.DeepEqual(append([]odsGiven{}, outcome.first...), append([]odsGiven{}, want...)) {
		t.Errorf("got %v, want %v", outcome.first, want)
	}
}

func odsOneSheet(t *testing.T, rows string) []byte {
	t.Helper()
	return buildTestODS(t, odsTestTable("A", rows, ""), odsFile{})
}

func odsRepeatText(text string) string {
	return ` table:number-rows-repeated="` + text + `"`
}

func odsColumnText(text string) string {
	return ` table:number-columns-repeated="` + text + `"`
}

func odsStringValue(length int) string {
	return odsCell("", ` office:value-type="string" office:string-value="`+strings.Repeat("a", length)+`"`)
}

func odsNest(start, end string, count int, middle string) string {
	return strings.Repeat(start, count) + middle + strings.Repeat(end, count)
}

func TestBadODSRepeatNumbersCountAsOne(t *testing.T) {
	for _, bad := range []string{"-1", "1e9", "0x10", "1.5", "", " ", "0", "-" + strings.Repeat("9", 400)} {
		odsExpectRows(t, odsOneSheet(t, odsRow(odsWord("a", odsColumnText(bad))+odsWord("b"), odsRepeatText(bad))), odsGiven{1, []any{"a", "b"}})
	}
}

func TestHugeODSRepeatNumbersAreCapped(t *testing.T) {
	huge := strings.Repeat("9", 400)
	odsExpectCode(t, odsOneSheet(t, odsRow(odsWord("a", odsColumnText(huge)))), CodeLimit)
	odsExpectCode(t, odsOneSheet(t, odsRow(odsWord("a"), odsRepeatText(huge))), CodeBadValue)
	odsExpectCode(t, odsOneSheet(t, odsRow(strings.Repeat(odsCell("", odsColumnText(huge)), 3)+odsWord("a"))), CodeLimit)
	odsExpectCode(t, odsOneSheet(t, strings.Repeat(odsRow("", odsRepeatText(huge)), 3)+odsRow(odsWord("a"))), CodeBadValue)
	odsExpectCode(t, odsOneSheet(t, odsRow(odsCell(`<text:p><text:s text:c="`+huge+`"/></text:p>`))), CodeLimit)
	odsExpectRows(t, odsOneSheet(t, odsRow("", odsRepeatText(huge))+odsRow(odsCell("", odsColumnText(huge)))))
	if got := odsAdvance(math.MaxInt32, math.MaxInt32); got != math.MaxInt32 {
		t.Errorf("got %d", got)
	}
}

func TestManySmallEmptyODSRepeatsCostNothing(t *testing.T) {
	empty := odsRow(strings.Repeat(odsCell("", odsColumns(16384)), 100), odsRepeated(1000000))
	odsExpectRows(t, odsOneSheet(t, strings.Repeat(empty, 1500)+strings.Repeat(odsRow("<table:table-cell/>"), 100000)))
}

func TestManyLongODSSpaceElementsStopAtALimit(t *testing.T) {
	odsExpectCode(t, odsOneSheet(t, odsRow(strings.Repeat(odsCell(`<text:p><text:s text:c="1048576"/></text:p>`), 2000))), CodeLimit)
	odsExpectCode(t, odsOneSheet(t, odsRow(odsCell("<text:p>"+strings.Repeat(`<text:s text:c="100000"/>`, 20000)+"</text:p>"))), CodeLimit)
}

func TestAnODSCellOfManySmallPieces(t *testing.T) {
	pieces := strings.Repeat(`a<!--x--><text:span>b</text:span><![CDATA[c]]><text:s text:c="0"/>`, 60000)
	outcome := odsExpectCode(t, odsOneSheet(t, odsRow(odsCell("<text:p>"+pieces+"</text:p>"))), "")
	if len(outcome.first) != 1 || outcome.first[0].values[0] != strings.Repeat("abc", 60000) {
		t.Error("the text differs")
	}
	odsExpectCode(t, odsOneSheet(t, odsRow(odsCell(strings.Repeat("<text:p/>", 200000)+"<text:p>a</text:p>"))), "")
}

func TestManyODSSheetsWithPaddingReadInALoop(t *testing.T) {
	var tables strings.Builder
	for index := range 256 {
		tables.WriteString(odsTestTable(fmt.Sprintf("S%d", index), odsRow(odsWord("a"))+"<!--"+strings.Repeat(" ", 65536)+"-->", ""))
	}
	file := buildTestODS(t, tables.String(), odsFile{})
	directory := isolateTemporaryDirectory(t)
	if outcome := odsExpectCode(t, file, ""); outcome.rows != 256 {
		t.Errorf("%d rows", outcome.rows)
	}
	wantNoTemporaryFiles(t, directory)
}

func TestManyODSRowsCallsAtTheSameTime(t *testing.T) {
	var tables strings.Builder
	for index := range 4096 {
		tables.WriteString(odsTestTable(fmt.Sprintf("S%d", index), odsRow(odsWord(fmt.Sprintf("v%d", index))), ""))
	}
	file := buildTestODS(t, tables.String(), odsFile{})
	directory := isolateTemporaryDirectory(t)
	workbook := openODS(t, file)
	var group sync.WaitGroup
	for index := range 4096 {
		group.Add(1)
		go func() {
			defer group.Done()
			given, err := odsSheetRows(workbook, index)
			if err != nil || !reflect.DeepEqual(given, []odsGiven{{1, []any{fmt.Sprintf("v%d", index)}}}) {
				t.Errorf("sheet %d: %v %v", index, given, err)
			}
		}()
	}
	group.Wait()
	workbook.Close()
	wantNoTemporaryFiles(t, directory)
}

func TestAnODSSheetThatInflatesToMuchMoreThanTheFile(t *testing.T) {
	file := odsOneSheet(t, odsRow(strings.Repeat("<table:table-cell/>", 800000)+odsWord("a")))
	if len(file) >= 200000 {
		t.Fatalf("%d bytes", len(file))
	}
	odsExpectCode(t, file, CodeLimit, WithMaxUncompressedBytes(1000000))
	odsExpectCode(t, file, CodeLimit, WithMaxUncompressedBytes(20000000))
	odsExpectCode(t, file, CodeLimit)
}

func TestTheODSPrePassStopsAtMaxUncompressedBytes(t *testing.T) {
	var tables strings.Builder
	for index := range 100 {
		tables.WriteString(odsTestTable(fmt.Sprintf("S%d", index), "<!--"+strings.Repeat(" ", 100000)+"-->", ""))
	}
	file := buildTestODS(t, tables.String(), odsFile{})
	directory := isolateTemporaryDirectory(t)
	odsExpectCode(t, file, CodeLimit, WithMaxUncompressedBytes(5000000))
	wantNoTemporaryFiles(t, directory)
}

func TestAFalseDeclaredSizeOfTheODSContent(t *testing.T) {
	rows := strings.Repeat(odsRow(odsWord("a")), 10000)
	file := odsOneSheet(t, rows)
	size := len(odsTestContent(odsTestTable("A", rows, ""), ""))
	odsExpectCode(t, patchCentralEntry(t, file, "content.xml", 24, 4, uint32(size-1000)), CodeLimit)
	odsExpectCode(t, patchCentralEntry(t, file, "content.xml", 24, 4, uint32(size+1000)), CodeBadZip)
}

func TestTextThatLooksLikeAnEndTagDoesNotMoveTheEndOfAnODSSheet(t *testing.T) {
	traps := "<!-- </table:table><table:table> --><![CDATA[</table:table>]]><?x </table:table> ?>" +
		`<office:annotation office:name="</table:table>" x='>'><table:table><table:table/></table:table></office:annotation>`
	first := traps + odsRow(odsWord("a", ` table:formula="</table:table>"`)+odsCell(traps+"<text:p>b</text:p>")+odsCell(traps, ` office:value-type="float" office:value="1"`)) + traps
	outcome := odsExpectCode(t, buildTestODS(t, odsTestTable("A", first, "")+odsTestTable("B", odsRow(odsWord("c")), ""), odsFile{}), "")
	want := []odsGiven{{1, []any{"a", "b", 1.0}}, {1, []any{"c"}}}
	if !reflect.DeepEqual(outcome.first, want) {
		t.Errorf("got %v", outcome.first)
	}
}

func TestDeepODSGroupsTablesAndListsStopAtTheDepthLimit(t *testing.T) {
	list := func(count int) string {
		return odsRow(odsCell(odsNest("<text:list><text:list-item>", "</text:list-item></text:list>", count, "<text:p>a</text:p>")))
	}
	group := func(count int) string {
		return odsNest("<table:table-row-group>", "</table:table-row-group>", count, odsRow(odsWord("a")))
	}
	nested := func(count int) string {
		return odsRow(odsCell(odsNest("<table:table><table:table-row><table:table-cell>", "</table:table-cell></table:table-row></table:table>", count, "")) + odsWord("a"))
	}
	odsExpectRows(t, odsOneSheet(t, group(240)), odsGiven{1, []any{"a"}})
	odsExpectRows(t, odsOneSheet(t, list(120)), odsGiven{1, []any{"a"}})
	odsExpectRows(t, odsOneSheet(t, nested(80)), odsGiven{1, []any{nil, "a"}})
	odsExpectCode(t, odsOneSheet(t, group(100000)), CodeLimit)
	odsExpectCode(t, odsOneSheet(t, list(100000)), CodeLimit)
	odsExpectCode(t, odsOneSheet(t, nested(100000)), CodeLimit)
}

func TestLongODSElementNamesAtManyLevels(t *testing.T) {
	nested := func(length int) string {
		name := "text:" + strings.Repeat("n", length-5)
		return odsRow(odsCell("<text:p>" + odsNest("<"+name+">", "</"+name+">", 240, "a") + "</text:p>"))
	}
	odsExpectRows(t, odsOneSheet(t, nested(1024)), odsGiven{1, []any{"a"}})
	odsExpectCode(t, odsOneSheet(t, nested(1025)), CodeLimit)
}

func TestOtherAddressesBehindTheUsualPrefixesGiveNothing(t *testing.T) {
	const other = "urn:other"
	inCell := odsWord("a") + odsCell("<text:p>b</text:p>", ` xmlns:office="`+other+`" office:value-type="float" office:value="7"`) +
		`<table:table-cell xmlns:table="` + other + `"><text:p>no</text:p></table:table-cell>` + odsCell(`<text:p xmlns:text="`+other+`">no</text:p><text:p>c</text:p>`)
	rows := `<table:table-row xmlns:table="` + other + `">` + odsWord("no") + "</table:table-row>" + odsRow(inCell)
	tables := `<table:table xmlns:table="` + other + `" table:name="No"/>` + odsTestTable("A", rows, "")
	odsExpectRows(t, buildTestODS(t, tables, odsFile{}), odsGiven{1, []any{"a", "b", "c"}})
}

func TestAMillionODSNamespaceDeclarations(t *testing.T) {
	var declarations strings.Builder
	for index := range 1000 {
		fmt.Fprintf(&declarations, ` xmlns:p%d="u"`, index)
	}
	siblings := strings.Repeat("<table:table-column"+declarations.String()+"/>", 1000)
	odsExpectRows(t, odsOneSheet(t, siblings+odsRow(odsWord("a"))), odsGiven{1, []any{"a"}})
	odsExpectCode(t, odsOneSheet(t, odsNest("<table:table-row-group"+declarations.String()+">", "</table:table-row-group>", 2, "")), CodeLimit)
}

func TestODSDoctypeAndEntitiesAreRefused(t *testing.T) {
	doctype := `<!DOCTYPE office:document-content [<!ENTITY a "aaaaaaaaaa"><!ENTITY b "&a;&a;&a;&a;&a;&a;&a;&a;&a;&a;"><!ENTITY x SYSTEM "file:///etc/passwd">]>`
	content := odsTestContent(odsTestTable("A", odsRow(odsWord("&b;")), ""), "")
	odsExpectCode(t, buildTestODS(t, "", odsFile{content: strings.Replace(content, "?>", "?>"+doctype, 1)}), CodeBadXML)
	odsExpectCode(t, odsOneSheet(t, odsRow(odsWord("&b;"))), CodeBadXML)
	odsExpectCode(t, odsOneSheet(t, odsRow(odsCell("", ` office:value-type="string" office:string-value="&x;"`))), CodeBadXML)
	odsExpectCode(t, odsOneSheet(t, `<!ENTITY a "b">`), CodeBadXML)
	for _, reference := range []string{"&#0;", "&#xD800;", "&#1114112;", "&#99999999999;", "&", "&amp"} {
		odsExpectCode(t, odsOneSheet(t, odsRow(odsWord(reference))), CodeBadXML)
	}
}

func TestODSLinksGiveNoAccessAndNoSheet(t *testing.T) {
	link := `<draw:frame><draw:image xlink:href="http://192.0.2.1/x.png" xmlns:xlink="http://www.w3.org/1999/xlink"/></draw:frame>`
	external := `<table:table table:name="'file:///C:/no/such.ods'#S">` + odsRow(odsWord("cached")) + "</table:table>"
	odsExpectRows(t, buildTestODS(t, odsTestTable("A", odsRow(odsCell(link+"<text:p>a</text:p>")), "")+external, odsFile{}), odsGiven{1, []any{"a"}})
}

func TestODSFormulaTextIsNotGivenOut(t *testing.T) {
	formula := ` table:formula="of:=DDE(&quot;cmd&quot;;&quot;/c calc&quot;;&quot;A1&quot;)"`
	workbook := openODS(t, odsOneSheet(t, odsRow(odsCell("<text:p>link</text:p>", ` office:value-type="float" office:value="1"`+formula))))
	given, err := odsCollect(workbook, ReadOptions{Formulas: true})
	if err != nil {
		t.Fatal(err)
	}
	wantODSRows(t, given, odsGiven{1, []any{1.0}})
}

func TestLargeODSPicturesInTheStylesAndTheCells(t *testing.T) {
	picture := "<office:binary-data>" + strings.Repeat("QUJD", 2000000) + "</office:binary-data>"
	styles := `<style:style style:name="t" style:family="table"><style:table-properties><style:background-image>` + picture + "</style:background-image></style:table-properties></style:style>"
	rows := "<table:shapes><draw:frame><draw:image>" + picture + "</draw:image></draw:frame></table:shapes>" + odsRow(odsCell("<draw:frame><draw:image>"+picture+"</draw:image></draw:frame><text:p>a</text:p>"))
	odsExpectRows(t, buildTestODS(t, "", odsFile{content: odsTestContent(odsTestTable("A", rows, ""), styles)}), odsGiven{1, []any{"a"}})
}

func TestManyODSTableStyles(t *testing.T) {
	var styles strings.Builder
	for index := range 200000 {
		fmt.Fprintf(&styles, `<style:style style:name="s%d" style:family="table"><style:table-properties table:display="true"/></style:style>`, index)
	}
	odsExpectRows(t, buildTestODS(t, "", odsFile{content: odsTestContent(odsTestTable("A", odsRow(odsWord("a")), ""), styles.String())}), odsGiven{1, []any{"a"}})
}

func TestAnODSElementWithManyAttributesLeavesNothing(t *testing.T) {
	var many, other strings.Builder
	for index := range 1000 {
		fmt.Fprintf(&many, ` table:x%d="1"`, index)
		fmt.Fprintf(&other, ` table:y%d="1"`, index)
	}
	cells := odsCell("", many.String()+` office:value-type="float" office:value="5"`) + odsCell("<text:p>t</text:p>") + odsCell("<text:p>u</text:p>", ` office:value="9"`) +
		odsCell("", many.String()+` office:value-type="float" office:value="6"`)
	odsExpectRows(t, odsOneSheet(t, odsRow(cells)), odsGiven{1, []any{5.0, "t", "u", 6.0}})
	odsExpectCode(t, odsOneSheet(t, odsRow(odsCell("", many.String()+other.String()))), CodeBadXML)
}

func TestAnEncryptedODSFileWithADamagedManifest(t *testing.T) {
	noise := make([]byte, 100000)
	if _, err := rand.Read(noise); err != nil {
		t.Fatal(err)
	}
	outcome := odsAttack(t, buildTestODS(t, "", odsFile{content: string(noise), stored: true, manifest: "<manifest:manifest><broken"}))
	if outcome.code != CodeBadXML && outcome.code != CodeBadZip && outcome.code != CodeUnsupported {
		t.Errorf("got %q", outcome.code)
	}
}

func TestAMissingTemporaryFolderGivesIOForODS(t *testing.T) {
	row := odsRow(odsWord("a text of a cell"))
	large := strings.Repeat(row, 2000)
	file := buildTestODS(t, odsTestTable("A", row, "")+odsTestTable("B", row, "")+odsTestTable("C", large, "")+odsTestTable("D", large, ""), odsFile{})
	directory := isolateTemporaryDirectory(t)
	missing := filepath.Join(directory, "no-such-folder", "inner")
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, missing)
	}
	workbook := openODS(t, file)
	workbook.ods.ranges.minimumDropped = 0
	count := func(sheet string) (int, error) {
		given, err := odsCollect(workbook, ReadOptions{Sheet: SheetByName(sheet)})
		return len(given), err
	}
	if rows, err := count("A"); err != nil || rows != 1 {
		t.Fatal(rows, err)
	}
	failed := 0
	for pass := 0; pass < 8 && failed < 2; pass++ {
		if _, err := count("D"); err != nil {
			wantReadFailure(t, "no folder", err, CodeIO, "Cannot write content.xml to a temporary file")
			failed++
		}
	}
	if rows, err := count("B"); failed != 2 || err != nil || rows != 1 {
		t.Fatal(failed, rows, err)
	}
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, directory)
	}
	if rows, err := count("D"); err != nil || rows != 2000 {
		t.Fatal(rows, err)
	}
	workbook.Close()
	wantNoTemporaryFiles(t, directory)
}

func TestABreakInTheMiddleOfARepeatedODSRow(t *testing.T) {
	workbook := openODS(t, odsOneSheet(t, odsRow(odsWord("a"), odsRepeated(1000000))))
	for range 2 {
		last := 0
		for row, err := range workbook.Rows(ReadOptions{}) {
			if err != nil {
				t.Fatal(err)
			}
			last = row.Number
			if row.Number == 500 {
				break
			}
		}
		if last != 500 {
			t.Errorf("last %d", last)
		}
	}
}

func twoLargeODSSheets(t *testing.T) []byte {
	t.Helper()
	var tables strings.Builder
	for _, name := range []string{"A", "B"} {
		var rows strings.Builder
		for index := range 5000 {
			rows.WriteString(odsRow(odsWord(fmt.Sprintf("%s text number %d", name, index))))
		}
		tables.WriteString(odsTestTable(name, rows.String(), ""))
	}
	return buildTestODS(t, tables.String(), odsFile{})
}

func TestTwoODSLoopsAtTheSameTime(t *testing.T) {
	workbook := openODS(t, twoLargeODSSheets(t))
	for _, minimum := range []int64{odsMinimumDroppedBytes, 0} {
		workbook.ods.ranges.minimumDropped = minimum
		names := []string{"A", "B", "A"}
		var nexts []func() (ReadRow, error, bool)
		for _, name := range names {
			next, stop := iter.Pull2(workbook.Rows(ReadOptions{Sheet: SheetByName(name)}))
			defer stop()
			nexts = append(nexts, next)
		}
		for index := range 5000 {
			for loop, next := range nexts {
				row, err, more := next()
				if !more || err != nil {
					t.Fatal(more, err)
				}
				if got := odsPlain(row.Values)[0]; got != fmt.Sprintf("%s text number %d", names[loop], index) {
					t.Fatalf("got %v", got)
				}
			}
		}
		for _, next := range nexts {
			if _, _, more := next(); more {
				t.Error("more rows")
			}
		}
	}
}

func TestCloseWhileAnODSLoopRunsStopsItWithClosed(t *testing.T) {
	for _, minimum := range []int64{odsMinimumDroppedBytes, 0} {
		directory := isolateTemporaryDirectory(t)
		workbook := openODS(t, twoLargeODSSheets(t))
		workbook.ods.ranges.minimumDropped = minimum
		count := 0
		var failure error
		for _, err := range workbook.Rows(ReadOptions{Sheet: SheetByName("B")}) {
			if err != nil {
				failure = err
				break
			}
			if count++; count == 10 {
				if err := workbook.Close(); err != nil {
					t.Fatal(err)
				}
			}
		}
		wantReadFailure(t, "close", failure, CodeClosed, "closed")
		if count >= 5000 {
			t.Errorf("%d rows", count)
		}
		_, err := odsSheetRows(workbook, 0)
		wantReadFailure(t, "after", err, CodeClosed, "closed")
		wantNoTemporaryFiles(t, directory)
	}
}

type odsChunkReader struct {
	inner io.Reader
	size  int
}

func (r odsChunkReader) Read(buffer []byte) (int, error) {
	return r.inner.Read(buffer[:min(r.size, len(buffer))])
}

func odsReadInBlocks(content string, archive *odsContent, sheet, size int, cells *cellBudget, durations map[string]struct{}) ([]odsGiven, ReadErrorCode, string) {
	start, end := archive.sheets[sheet].start, archive.sheets[sheet].end
	given := []odsGiven{}
	handler := newODSRowsHandler(ReadOptions{BlankRows: true, Location: time.UTC}, cells, nil, func(row ReadRow, _ error) bool {
		given = append(given, odsGiven{row.Number, odsPlain(row.Values)})
		return true
	})
	handler.durationStyles = durations
	scanner, err := newNamespaceScanner(handler, odsContentPart, odsNamespaces, start, archive.scope)
	if err == nil {
		handler.scanner = scanner
		scanner.core.minFill = 1
		scanner.hintSize(1)
		err = scanner.scan(odsNULReader{inner: odsChunkReader{strings.NewReader(content[start:end]), size}, part: odsContentPart})
	}
	if err == nil && handler.tableEnd != end {
		err = readError(CodeBadXML, "the table does not end at the end of the sheet")
	}
	var failure *ReadError
	switch {
	case errors.As(err, &failure):
		return given, failure.Code, failure.Message
	case err != nil:
		return given, "OTHER", err.Error()
	}
	return given, "", ""
}

func odsSameForAllBlockSizes(t *testing.T, content string, code ReadErrorCode) {
	t.Helper()
	index, err := testODSIndex(t, buildTestODS(t, "", odsFile{content: content}), -1)
	if err != nil {
		t.Fatal(err)
	}
	whole, wholeCode, message := odsReadInBlocks(content, index, 0, 65536, nil, nil)
	if wholeCode != code {
		t.Fatalf("got %q %s, want %q", wholeCode, message, code)
	}
	for _, size := range []int{1, 7, 100} {
		given, other, _ := odsReadInBlocks(content, index, 0, size, nil, nil)
		if other != wholeCode || !reflect.DeepEqual(given, whole) {
			t.Errorf("blocks of %d bytes: %q %v", size, other, given)
		}
	}
}

func TestODSBlockSizesGiveTheSameRows(t *testing.T) {
	rows := `<!-- é --><table:table-column/>` + odsRow(odsWord(`é日&amp;&#x1F600;  <text:s text:c="3"/>x<![CDATA[<]]>`)+odsCell("", odsColumns(3))+
		odsCell("<text:p>d</text:p>", ` office:value-type="date" office:date-value="2026-12-25"`), odsRepeated(3)) + odsRow("", odsRepeated(2)) +
		odsRow(odsCell("<office:annotation><text:p>n</text:p></office:annotation><text:p>a</text:p><text:p>b</text:p>")+"<table:covered-table-cell/>"+odsWord("z"))
	odsSameForAllBlockSizes(t, odsTestContent(odsTestTable("é", rows, ""), ""), "")
	odsSameForAllBlockSizes(t, odsTestContent(odsTestTable("A", rows+odsRow(odsWord("&no;")), ""), ""), CodeBadXML)
	odsSameForAllBlockSizes(t, odsTestContent(odsTestTable("A", rows+odsRow(odsWord("a", odsColumns(20000))), ""), ""), CodeLimit)
}

func TestAnODSCellOverTheLimitForEachBlockSize(t *testing.T) {
	for _, content := range []string{
		odsTestContent(odsTestTable("A", odsRow(odsCell("<text:p>"+strings.Repeat("a", odsOverTokenLimit)+"</text:p>")), ""), ""),
		odsTestContent(odsTestTable("A", odsRow(odsStringValue(odsOverTokenLimit)), ""), ""),
	} {
		var codes []ReadErrorCode
		for _, size := range []int{1000, 65536} {
			file := buildTestODS(t, "", odsFile{content: content})
			index, err := testODSIndex(t, file, -1)
			if err != nil {
				var failure *ReadError
				errors.As(err, &failure)
				codes = append(codes, failure.Code)
				continue
			}
			_, code, _ := odsReadInBlocks(content, index, 0, size, nil, nil)
			codes = append(codes, code)
		}
		if codes[0] != CodeLimit || codes[1] != CodeLimit {
			t.Errorf("got %q", codes)
		}
	}
	odsExpectCode(t, odsOneSheet(t, odsRow(odsStringValue(odsOverCellLimit))), CodeLimit)
}

func TestAnODSTagOverTheTokenLimitStopsTheOpen(t *testing.T) {
	for _, padding := range []int{0, 30000, 59000} {
		file := odsOneSheet(t, "<!--"+strings.Repeat(" ", padding)+"-->"+odsRow(odsStringValue(odsOverTokenLimit)))
		_, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)))
		wantReadFailure(t, fmt.Sprint(padding), err, CodeLimit, "longer than")
	}
}

func TestMaxUncompressedBytesCountsAnODSSheetTheSameFromTheZipAndTheTemporaryFile(t *testing.T) {
	var tables strings.Builder
	for index := range 4 {
		tables.WriteString(odsTestTable(fmt.Sprintf("S%d", index), odsRow(odsWord(strings.Repeat("a", 1000))), ""))
	}
	file := buildTestODS(t, tables.String(), odsFile{})
	for _, minimum := range []int64{odsMinimumDroppedBytes, 0} {
		directory := isolateTemporaryDirectory(t)
		workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), WithMaxUncompressedBytes(1<<20))
		if err != nil {
			t.Fatal(err)
		}
		workbook.ods.ranges.minimumDropped = minimum
		spent := func(sheet int) int64 {
			before := workbook.ods.inflate.remaining.Load()
			if _, err := odsSheetRows(workbook, sheet); err != nil {
				t.Fatal(err)
			}
			return before - workbook.ods.inflate.remaining.Load()
		}
		for range 3 {
			spent(3)
		}
		size := workbook.ods.content.sheets[3].end - workbook.ods.content.sheets[3].start
		if got := spent(3); got != size {
			t.Errorf("minimum %d: the late sheet has %d bytes, and the limit counted %d", minimum, size, got)
		}
		if spooled := len(temporaryFiles(t, directory)) > 0; spooled != (minimum == 0) {
			t.Errorf("minimum %d: temporary file %v", minimum, spooled)
		}
		workbook.Close()
	}
}
