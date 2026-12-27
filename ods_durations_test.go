package xlsx

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	odsNumberDeclaration = `xmlns:number="` + testODF + `:datastyle:1.0"`
	odsDurationFormat    = `<number:time-style style:name="D" number:truncate-on-overflow="false"><number:hours/></number:time-style>`
	odsTimeFormat        = `<number:time-style style:name="T"><number:hours/></number:time-style>`
)

func odsStyleElement(name, format, parent string) string {
	element := `<style:style style:name="` + name + `" style:family="table-cell"`
	if format != "" {
		element += ` style:data-style-name="` + format + `"`
	}
	if parent != "" {
		element += ` style:parent-style-name="` + parent + `"`
	}
	return element + "/>"
}

func odsDefaultStyles() string {
	return odsDurationFormat + odsTimeFormat + odsStyleElement("d", "D", "") + odsStyleElement("t", "T", "")
}

func odsTimeCell(attributes string) string {
	return `<table:table-cell ` + attributes + ` office:value-type="time" office:time-value="PT36H"/>`
}

func odsTimeCells(styles ...string) string {
	var cells strings.Builder
	for _, style := range styles {
		cells.WriteString(odsTimeCell(`table:style-name="` + style + `"`))
	}
	return `<table:table-row>` + cells.String() + `</table:table-row>`
}

func odsStylesFile(t *testing.T, content, table, common string) []byte {
	t.Helper()
	part := strings.Replace(odsTestContent(odsTestTable("A", table, ""), content), "<office:document-content ", "<office:document-content "+odsNumberDeclaration+" ", 1)
	options := odsFile{content: part, setContent: true}
	if common != "" {
		options.extra = map[string]string{odsStylesPart: `<?xml version="1.0" encoding="UTF-8"?><office:document-styles ` + testODSDeclarations + ` ` + odsNumberDeclaration + `><office:font-face-decls/>` +
			`<office:styles>` + common + `</office:styles><office:automatic-styles>` + strings.Replace(odsDurationFormat, `"D"`, `"P"`, 1) + `</office:automatic-styles><office:master-styles/></office:document-styles>`}
	}
	return buildTestODS(t, "", options)
}

func wantODSDurations(t *testing.T, name string, file []byte, want ...bool) {
	t.Helper()
	given, err := odsCollect(openODS(t, file), ReadOptions{Location: time.UTC})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var got []bool
	for _, row := range given {
		for _, value := range row.values {
			if value != 1.5 && !reflect.DeepEqual(value, utc(1900, 1, 1, 12, 0, 0)) {
				t.Errorf("%s: a value is %v", name, value)
			}
			got = append(got, value == 1.5)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: %v, want %v", name, got, want)
	}
}

func TestDurationsOfAFileOfLibreOffice(t *testing.T) {
	workbook := openLibreOfficeFile(t, "libreoffice-durations.ods")
	rows := libreOfficeValues(t, workbook, SheetByIndex(0))
	for index, days := range []float64{0, 0.5, 1, 1.5, 60.5} {
		for column, value := range rows[index+1] {
			_, isDate := value.(time.Time)
			if wantDate := column >= 6 && column <= 8; isDate != wantDate || (!isDate && value != days) {
				t.Errorf("%v with the format %v gives %v", days, rows[0][column], value)
			}
		}
	}
	repeated := libreOfficeValues(t, workbook, SheetByName("Repeat"))
	if len(repeated) != 20 {
		t.Fatalf("%d rows", len(repeated))
	}
	for _, values := range repeated {
		wantODSValues(t, values, 1.5, 1.5, 1.5, 1.5)
	}
}

func TestODSStyleOfTheCellTheRowAndTheColumn(t *testing.T) {
	columns := `<table:table-column/><table:table-column table:default-cell-style-name="d" table:number-columns-repeated="2"/><table:table-column table:default-cell-style-name="t"/>`
	cells := odsTimeCell("") + odsTimeCell("") + odsTimeCell(`table:style-name="t"`) + odsTimeCell("") + odsTimeCell(`table:style-name="d"`)
	row := func(attributes string) string {
		return columns + `<table:table-row ` + attributes + `>` + cells + `</table:table-row>`
	}
	wantODSDurations(t, "column", odsStylesFile(t, odsDefaultStyles(), row(""), ""), false, true, false, false, true)
	wantODSDurations(t, "row with a duration", odsStylesFile(t, odsDefaultStyles(), row(`table:default-cell-style-name="d"`), ""), true, true, false, true, true)
	wantODSDurations(t, "row with a time", odsStylesFile(t, odsDefaultStyles(), row(`table:default-cell-style-name="t"`), ""), false, false, false, false, true)
	wantODSDurations(t, "unknown style", odsStylesFile(t, odsDefaultStyles(), columns+odsTimeCells("unknown", "unknown"), ""), false, false)
}

func TestODSColumnGroupsAndRepeats(t *testing.T) {
	columns := `<table:table-header-columns><table:table-column/></table:table-header-columns><table:table-column-group><table:table-column-group>` +
		`<table:table-column table:default-cell-style-name="d"/></table:table-column-group><table:table-column/></table:table-column-group>` +
		`<table:table-columns><table:table-column table:default-cell-style-name="d" table:number-columns-repeated="1000000"/></table:table-columns>`
	cells := odsTimeCell("") + odsTimeCell("") + odsTimeCell("") + odsTimeCell(`table:number-columns-repeated="3"`)
	wantODSDurations(t, "groups", odsStylesFile(t, odsDefaultStyles(), columns+`<table:table-row table:number-rows-repeated="2">`+cells+`</table:table-row>`, ""),
		false, true, false, true, true, true, false, true, false, true, true, true)
}

func TestODSFormatFromBothParts(t *testing.T) {
	content := odsDurationFormat + odsTimeFormat + odsStyleElement("auto", "D", "") + odsStyleElement("viaParent", "", "child") + odsStyleElement("viaCommonFormat", "C", "") +
		odsStyleElement("ownFormatWins", "T", "named") + odsStyleElement("none", "", "Default")
	common := strings.Replace(odsDurationFormat, `"D"`, `"C"`, 1) + odsStyleElement("Default", "", "") + odsStyleElement("named", "C", "") + odsStyleElement("child", "", "named")
	row := odsTimeCells("auto", "viaParent", "viaCommonFormat", "named", "ownFormatWins", "none")
	wantODSDurations(t, "both", odsStylesFile(t, content, row, common), true, true, true, true, false, false)
	wantODSDurations(t, "content only", odsStylesFile(t, content, row, ""), true, false, false, false, false, false)
	content = strings.Replace(odsTimeFormat, `"T"`, `"N"`, 1) + odsStyleElement("own", "N", "") + odsStyleElement("both", "N", "")
	common = strings.Replace(odsDurationFormat, `"D"`, `"N"`, 1) + odsStyleElement("both", "N", "") + odsStyleElement("named", "N", "")
	wantODSDurations(t, "same names", odsStylesFile(t, content, odsTimeCells("own", "both", "named"), common), false, false, true)
}

func TestODSFormatsWithSections(t *testing.T) {
	section := func(name, target string) string {
		return `<number:time-style style:name="` + name + `"><number:hours/><style:map style:condition="value()&lt;1" style:apply-style-name="` + target + `"/></number:time-style>`
	}
	content := section("S4", "D") + odsDefaultStyles() + section("S", "D") + section("S2", "T") + section("S3", "missing") +
		`<number:date-style style:name="Y" number:truncate-on-overflow="false"><number:year/></number:date-style><number:time-style style:name="W" number:truncate-on-overflow="true"/>`
	for _, name := range []string{"S", "S2", "S3", "S4", "Y", "W"} {
		content += odsStyleElement(strings.ToLower(name), name, "")
	}
	wantODSDurations(t, "sections", odsStylesFile(t, content, odsTimeCells("s", "s2", "s3", "s4", "y", "w"), ""), true, false, false, true, false, false)
}

func TestODSStyleParentsEnd(t *testing.T) {
	common := odsStyleElement("a", "", "b") + odsStyleElement("b", "", "a") + odsStyleElement("self", "", "self") + odsDurationFormat + odsStyleElement("p0", "D", "")
	for step := 1; step <= maxODSStyleParents+1; step++ {
		common += odsStyleElement(fmt.Sprintf("p%d", step), "", fmt.Sprintf("p%d", step-1))
	}
	row := odsTimeCells("a", "self", fmt.Sprintf("p%d", maxODSStyleParents), fmt.Sprintf("p%d", maxODSStyleParents+1))
	wantODSDurations(t, "parents", odsStylesFile(t, "", row, common), false, false, true, false)
}

func TestODSStyleLimits(t *testing.T) {
	many := func(count int) string {
		var styles strings.Builder
		for index := range count {
			styles.WriteString(odsStyleElement(fmt.Sprintf("s%d", index), "", ""))
		}
		return styles.String()
	}
	manyFormats := func(count int) string {
		var formats strings.Builder
		for index := range count {
			fmt.Fprintf(&formats, `<number:number-style style:name="N%d"/>`, index)
		}
		return formats.String()
	}
	read := func(content, common string) error {
		workbook, err := OpenWorkbookStream(bytes.NewReader(odsStylesFile(t, content, odsTimeCells("d"), common)))
		if err != nil {
			return err
		}
		defer workbook.Close()
		given, err := odsCollect(workbook, ReadOptions{SerialDates: true})
		if err != nil || given[0].values[0] != 1.5 {
			t.Errorf("with SerialDates: %v %v", given, err)
		}
		_, err = odsCollect(workbook, ReadOptions{})
		return err
	}
	wantODSDurations(t, "the Excel limit", odsStylesFile(t, many(65490)+manyFormats(65490)+odsDefaultStyles(), odsTimeCells("d"), ""), true)
	for _, content := range []string{many(maxODSCellStyles - 2), manyFormats(maxODSFormats - 2)} {
		if err := read(content+odsDefaultStyles(), ""); err != nil {
			t.Error(err)
		}
	}
	wantReadFailure(t, "one style more", read(many(maxODSCellStyles-1)+odsDefaultStyles(), ""), CodeLimit, "131072 cell styles")
	wantReadFailure(t, "one format more", read(manyFormats(maxODSFormats-1)+odsDefaultStyles(), ""), CodeLimit, "65536 number formats")
	wantReadFailure(t, "styles.xml", read("", many(maxODSCellStyles+1)), CodeLimit, "131072 cell styles")
	maps := `<number:time-style style:name="M">` + strings.Repeat(`<style:map style:apply-style-name="D"/>`, maxODSFormats) + `</number:time-style>`
	wantReadFailure(t, "sections", read(maps, ""), CodeLimit, "65536 number formats")
	long := strings.Repeat("n", maxODSStyleNameUnits-5)
	var names strings.Builder
	for index := 0; index <= maxODSStyleTextUnits/len(long); index++ {
		names.WriteString(odsStyleElement(fmt.Sprintf("%s%d", long, 10000+index), "", ""))
	}
	wantReadFailure(t, "characters", read(names.String(), ""), CodeLimit, "characters")
	fits, tooLong := strings.Repeat("n", maxODSStyleNameUnits), strings.Repeat("n", maxODSStyleNameUnits+1)
	wantODSDurations(t, "name", odsStylesFile(t, odsDurationFormat+odsStyleElement(fits, "D", "")+odsStyleElement(tooLong, "D", ""), odsTimeCells(fits, tooLong), ""), true, false)
}

func TestADamagedStylesPart(t *testing.T) {
	file := odsStylesFile(t, odsDefaultStyles(), odsTimeCells("d"), "<broken")
	workbook := openODS(t, file)
	_, err := odsCollect(workbook, ReadOptions{})
	wantReadFailure(t, "styles.xml", err, CodeBadXML, odsStylesPart)
	given, err := odsCollect(workbook, ReadOptions{SerialDates: true})
	if err != nil {
		t.Fatal(err)
	}
	wantODSValues(t, given[0].values, 1.5)
}

func TestODSStyleNamesLeaveTheMemory(t *testing.T) {
	for _, common := range []string{odsStyleElement("Default", "", ""), "<broken"} {
		workbook := openODS(t, odsStylesFile(t, odsDefaultStyles(), odsTimeCells("d"), common))
		styles := workbook.ods.content.styles
		if _, err := odsCollect(workbook, ReadOptions{SerialDates: true}); err != nil {
			t.Fatal(err)
		}
		if len(styles.cells) != 2 || len(styles.formats) != 2 {
			t.Errorf("before: %d styles, %d formats", len(styles.cells), len(styles.formats))
		}
		for range 2 {
			given, err := odsCollect(workbook, ReadOptions{})
			if common == "<broken" {
				wantReadFailure(t, "damaged", err, CodeBadXML, odsStylesPart)
			} else if err != nil || given[0].values[0] != 1.5 {
				t.Errorf("%v %v", given, err)
			}
		}
		if len(styles.cells) != 0 || len(styles.formats) != 0 {
			t.Errorf("after: %d styles, %d formats", len(styles.cells), len(styles.formats))
		}
	}
}

func TestTwoODSReadsAtTheSameTimeUseTheSameStyles(t *testing.T) {
	workbook := openODS(t, odsStylesFile(t, "", odsTimeCells("named"), odsDurationFormat+odsStyleElement("named", "D", "")))
	var group sync.WaitGroup
	for range 4 {
		group.Add(1)
		go func() {
			defer group.Done()
			given, err := odsCollect(workbook, ReadOptions{})
			if err != nil || len(given) != 1 || given[0].values[0] != 1.5 {
				t.Errorf("%v %v", given, err)
			}
		}()
	}
	group.Wait()
}
