package xlsx

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"math"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	odsFuzzMaxCells  = 5000
	odsFuzzMaxBytes  = 20000000
	odsFuzzMaxSheets = 6
	odsFuzzMaxInput  = 1 << 16
	odsFuzzPartBreak = "<?styles?>"
)

type odsFuzzSheet struct {
	code  ReadErrorCode
	rows  []odsGiven
	cause string
}

func odsFuzzDurationSeeds() []string {
	formats := odsDurationFormat + `<number:time-style style:name="T"><number:hours/><style:map style:condition="value()&lt;1" style:apply-style-name="D"/></number:time-style>` +
		`<number:time-style style:name="H"><number:hours/></number:time-style><number:date-style style:name="Y"><number:year/></number:date-style>` +
		odsStyleElement("d", "D", "") + odsStyleElement("t", "T", "") + odsStyleElement("n", "H", "") + odsStyleElement("p", "", "d") + odsStyleElement("c", "", "q") + odsStyleElement("q", "", "c")
	table := `<table:table-column table:default-cell-style-name="d" table:number-columns-repeated="2"/><table:table-column-group><table:table-column/><table:table-header-columns>` +
		`<table:table-column table:default-cell-style-name="p" table:number-columns-repeated="16380"/></table:table-header-columns></table:table-column-group>` +
		odsRow(odsTimeCell("")+odsTimeCell("")+odsTimeCell("")+odsTimeCell(`table:number-columns-repeated="3"`)) + odsTimeCells("d", "t", "n", "p", "c", "x")
	declare := func(part string) string {
		return strings.Replace(part, "<office:document-content ", "<office:document-content "+odsNumberDeclaration+" ", 1)
	}
	styles := `<office:document-styles ` + testODSDeclarations + ` ` + odsNumberDeclaration + `><office:styles>` + formats + `</office:styles><office:automatic-styles/></office:document-styles>`
	return []string{declare(odsTestContent(odsTestTable("A", table, ""), formats)), odsTestContent(odsTestTable("A", table, ""), "") + odsFuzzPartBreak + styles}
}

func odsFuzzSeeds() []string {
	values := odsRow(odsTyped("float", "value", "1.5", "s") + odsTyped("date", "date-value", "2026-12-25T10:30:00.5+01:00", "s") + odsTyped("time", "time-value", "PT36H15M1.25S", "s") +
		odsTyped("boolean", "boolean-value", "true", "s") + odsTyped("string", "string-value", "a &amp; &#x41; value", "s") + odsTyped("percentage", "value", "0.5", "s") +
		odsTyped("float", "value", "0", "s", ` table:formula="of:=1/0"`) + odsTyped("string", "string-value", "", "s", ` calcext:value-type="error"`))
	text := odsRow(odsCell(`<text:p> a <text:span>b</text:span><text:s text:c="3"/><text:tab/><text:line-break/><!-- c --><![CDATA[<d>]]> é日 </text:p><text:p>second</text:p>`) +
		odsCell("<office:annotation><text:p>note</text:p></office:annotation><text:list><text:list-item><text:p>x</text:p></text:list-item></text:list>") +
		"<table:covered-table-cell/>" + odsCell("<table:table><table:table-row><table:table-cell><text:p>in</text:p></table:table-cell></table:table-row></table:table><draw:frame><text:p>no</text:p></draw:frame>"))
	repeats := odsRow(odsTyped("float", "value", "2", "s", ` table:number-columns-repeated="3"`)+odsCell("", ` table:number-columns-repeated="16000"`), ` table:number-rows-repeated="4"`) +
		odsRow(odsCell(""), ` table:number-rows-repeated="1048000"`) + odsRow(odsCell("<text:p>end</text:p>"))
	groups := `<table:table-column table:number-columns-repeated="3"/><table:table-header-rows>` + values + "</table:table-header-rows><table:table-row-group><table:table-row-group>" +
		text + "</table:table-row-group></table:table-row-group>"
	other := `<t:table xmlns:t="` + testODF + `:table:1.0" t:name="P" xmlns="` + testODF + `:text:1.0"><t:table-row><t:table-cell><p>default<s c="2"/>space</p></t:table-cell></t:table-row></t:table>`
	hidden := odsTestContent(odsTestTable("A", values+text, "")+odsTestTable("B", repeats, ` table:style-name="h"`)+odsTestTable("é", "", ""), odsHiddenStyle)
	return append(odsFuzzDurationSeeds(),
		hidden,
		odsTestContent(odsTestTable("G", groups, "")+other+`<table:table table:name="S"/>`+odsTestTable("'file:///C:/x.ods'#S", values, "")+odsTestTable("R", repeats, ""), ""),
		odsTestContent(odsTestTable("A", values, "")+odsTestTable("B", text, "")+odsTestTable("C", repeats, ""), ""),
		odsTestContent(odsTestTable("A", odsRow(odsWord("a", ` table:number-columns-repeated="16385"`)), "")+odsTestTable("B", odsRow(odsWord("&#xD800;")), ""), ""),
	)
}

func odsFuzzCode(t *testing.T, err error) (ReadErrorCode, string) {
	t.Helper()
	if err == nil {
		return "", ""
	}
	var failure *ReadError
	if !errors.As(err, &failure) {
		t.Fatalf("not a ReadError: %v", err)
	}
	return failure.Code, failure.Message
}

func odsFuzzRead(t *testing.T, file []byte, options ReadOptions, spooled bool) (ReadErrorCode, []odsFuzzSheet, *odsBook) {
	t.Helper()
	workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)), WithMaxUncompressedBytes(odsFuzzMaxBytes))
	if err != nil {
		code, _ := odsFuzzCode(t, err)
		return code, nil, nil
	}
	defer workbook.Close()
	if workbook.ods == nil {
		return "NOT_ODS", nil, nil
	}
	if spooled {
		workbook.ods.ranges.minimumDropped = 0
		workbook.ods.ranges.dropped = math.MaxInt64
	}
	var sheets []odsFuzzSheet
	for index := range min(len(workbook.Sheets()), odsFuzzMaxSheets) {
		workbook.ods.cells = newCellBudget(odsFuzzMaxCells, false)
		options.Sheet = SheetByIndex(index)
		sheet := odsFuzzSheet{rows: []odsGiven{}}
		previous := 0
		for row, err := range workbook.Rows(options) {
			if err != nil {
				sheet.code, sheet.cause = odsFuzzCode(t, err)
				break
			}
			if row.Number <= previous || row.Number > maxSheetRows {
				t.Fatalf("row %d after %d", row.Number, previous)
			}
			previous = row.Number
			if len(row.Values) > maxRowCells {
				t.Fatalf("%d values", len(row.Values))
			}
			if len(row.Values) > 0 && row.Values[len(row.Values)-1].Kind() == ValueEmpty {
				t.Fatalf("row %d ends with an empty value", row.Number)
			}
			sheet.rows = append(sheet.rows, odsGiven{row.Number, odsPlain(row.Values)})
		}
		if strings.Contains(sheet.cause, "does not end where the sheet ends") {
			t.Errorf("the pre-pass and the row reader do not agree on the end of sheet %d", index)
		}
		sheets = append(sheets, sheet)
	}
	return "", sheets, workbook.ods
}

func odsFuzzContent(t *testing.T, file []byte) string {
	t.Helper()
	archive, err := openZipArchive(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := archive.find(odsContentPart)
	reader, err := archive.open(entry, new(atomic.Bool))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	content, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func writeODSZip(output io.Writer, content string) {
	archive := zip.NewWriter(output)
	if entry, err := archive.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store}); err == nil {
		io.WriteString(entry, testODSType)
	}
	content, styles, hasStyles := strings.Cut(content, odsFuzzPartBreak)
	if entry, err := archive.Create(odsContentPart); err == nil {
		io.WriteString(entry, content)
	}
	if entry, err := archive.Create(odsStylesPart); hasStyles && err == nil {
		io.WriteString(entry, styles)
	}
	archive.Close()
}

func FuzzODSRows(f *testing.F) {
	for index, seed := range odsFuzzSeeds() {
		f.Add([]byte(seed), uint16(index*7), uint8(index))
		var file bytes.Buffer
		writeODSZip(&file, seed)
		f.Add(file.Bytes(), uint16(100), uint8(index+4))
	}
	f.Fuzz(func(t *testing.T, data []byte, size uint16, flags uint8) {
		if len(data) > odsFuzzMaxInput {
			return
		}
		file := data
		if !bytes.HasPrefix(data, []byte("PK")) {
			var built bytes.Buffer
			writeODSZip(&built, string(data))
			file = built.Bytes()
		}
		options := ReadOptions{SerialDates: flags&1 != 0, BlankRows: flags&2 != 0, Location: time.UTC}
		openCode, fromZip, book := odsFuzzRead(t, file, options, false)
		spoolCode, fromSpool, _ := odsFuzzRead(t, file, options, true)
		if openCode != spoolCode || !reflect.DeepEqual(fromZip, fromSpool) {
			t.Fatalf("zip %q %+v, temporary file %q %+v", openCode, fromZip, spoolCode, fromSpool)
		}
		if book == nil || options.SerialDates || len(fromZip) == 0 {
			return
		}
		durations, err := book.readDurations()
		if err != nil {
			odsFuzzCode(t, err)
			return
		}
		text := odsFuzzContent(t, file)
		options.BlankRows = true
		_, blank, _ := odsFuzzRead(t, file, options, false)
		for index, whole := range blank {
			rows, code, message := odsReadInBlocks(text, &book.content, index, int(size%128)+1, newCellBudget(odsFuzzMaxCells, false), durations)
			if code != whole.code || !reflect.DeepEqual(rows, whole.rows) {
				t.Fatalf("sheet %d in blocks: %q %s %v, whole: %q %s %v", index, code, message, rows, whole.code, whole.cause, whole.rows)
			}
		}
	})
}

func TestTheODSFuzzSeedsReadCleanly(t *testing.T) {
	for index, seed := range odsFuzzSeeds()[:5] {
		var file bytes.Buffer
		writeODSZip(&file, seed)
		code, sheets, _ := odsFuzzRead(t, file.Bytes(), ReadOptions{Location: time.UTC}, false)
		if code != "" || len(sheets) == 0 {
			t.Fatalf("seed %d: %q", index, code)
		}
		for _, sheet := range sheets {
			if sheet.code != "" {
				t.Errorf("seed %d: %s", index, sheet.cause)
			}
		}
	}
}
