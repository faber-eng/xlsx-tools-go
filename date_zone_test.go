package xlsx

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

type zoneDateCase struct {
	text string
	want string
}

func zoneDateCases() []zoneDateCase {
	return []zoneDateCase{
		{"2026-12-05T14:30:00Z", "2026-12-05T14:30:00.000Z"},
		{"2026-12-05T14:30Z", "2026-12-05T14:30:00.000Z"},
		{"2026-12-05T14:30:00.123Z", "2026-12-05T14:30:00.123Z"},
		{"2026-12-05T14:30:00+02:00", "2026-12-05T12:30:00.000Z"},
		{"2026-12-05 14:30:00+0200", "2026-12-05T12:30:00.000Z"},
		{"2026-12-05T14:30:00-08:00", "2026-12-05T22:30:00.000Z"},
		{"2026-12-05T14:30:00+05:30", "2026-12-05T09:00:00.000Z"},
		{"2026-12-05T00:30:00+01:00", "2026-12-04T23:30:00.000Z"},
		{"2026-12-31T23:30:00-02:00", "2027-01-01T01:30:00.000Z"},
		{"2026-03-08T02:30:00Z", "2026-03-08T02:30:00.000Z"},
		{"2026-03-29T01:30:00+00:00", "2026-03-29T01:30:00.000Z"},
		{"2026-11-01T01:30:00-05:00", "2026-11-01T06:30:00.000Z"},
		{"2026-10-25T01:30:00+01:00", "2026-10-25T00:30:00.000Z"},
		{"2026-12-05T14:30:00+23:59", "2026-12-04T14:31:00.000Z"},
		{"1900-03-01T01:00:00+01:00", "1900-03-01T00:00:00.000Z"},
		{"9999-12-31T23:59:59.000Z", "9999-12-31T23:59:59.000Z"},
		{"9999-12-31T23:59:59.999+00:01", "9999-12-31T23:58:59.999Z"},
		{"2026-12-05T14:30:00+24:00", ""},
		{"2026-12-05T14:30:00+0160", ""},
		{"2026-12-05T14:30:00+5:30", ""},
		{"2026-12-05Z", ""},
		{"2026-12-05+05:00", ""},
		{"2026-12-05-0800", ""},
		{"2024-01-15-1234", ""},
		{"2026-02-30T10:00:00Z", ""},
		{"1900-03-01T00:00:00+01:00", ""},
		{"1900-02-28T23:59:59Z", ""},
		{"9999-12-31T23:59:59.999-00:01", ""},
		{"9999-12-31T22:59:59-01:00", "9999-12-31T23:59:59.000Z"},
	}
}

func readerWant(c zoneDateCase) string {
	switch c.text {
	case "1900-03-01T00:00:00+01:00":
		return "1900-02-28T23:00:00.000Z"
	case "1900-02-28T23:59:59Z":
		return "1900-02-28T23:59:59.000Z"
	case "9999-12-31T23:59:59.999-00:01":
		return "10000-01-01T00:00:59.999Z"
	}
	return c.want
}

func zoneNames() []string {
	return []string{"UTC", "America/New_York", "America/Los_Angeles", "Europe/London", "Asia/Kolkata", "Pacific/Auckland", "Australia/Lord_Howe", "Pacific/Kiritimati"}
}

func useZone(t *testing.T, name string) *time.Location {
	t.Helper()
	zone, err := time.LoadLocation(name)
	if err != nil {
		t.Skipf("the time zone %s is not available: %v", name, err)
	}
	saved := time.Local
	time.Local = zone
	t.Cleanup(func() { time.Local = saved })
	return zone
}

func clockText(moment time.Time) string {
	clock := time.Date(moment.Year(), moment.Month(), moment.Day(), moment.Hour(), moment.Minute(), moment.Second(), moment.Nanosecond(), time.UTC)
	return clock.Format("2006-01-02T15:04:05.000Z")
}

func expectZoneValue(t *testing.T, label string, value Value, want, text string) {
	t.Helper()
	if want == "" {
		got, isText := value.AsText()
		if !isText || got != text {
			t.Errorf("%s %q: want text, got %+v", label, text, value)
		}
		return
	}
	moment, isDate := value.AsTime()
	if !isDate {
		t.Errorf("%s %q: want a date, got %+v", label, text, value)
		return
	}
	if got := moment.UTC().Format("2006-01-02T15:04:05.000Z"); got != want {
		t.Errorf("%s %q: want %s, got %s", label, text, want, got)
	}
}

func expectClockValue(t *testing.T, label string, value Value, want, text string, zone *time.Location) {
	t.Helper()
	if want == "" {
		expectZoneValue(t, label, value, "", text)
		return
	}
	moment, isDate := value.AsTime()
	if !isDate {
		t.Errorf("%s %q: want a date, got %+v", label, text, value)
		return
	}
	wanted, err := time.Parse("2006-01-02T15:04:05.000Z", want)
	if err == nil {
		local := time.Date(wanted.Year(), wanted.Month(), wanted.Day(), wanted.Hour(), wanted.Minute(), wanted.Second(), 0, zone)
		if local.Hour() != wanted.Hour() || local.Day() != wanted.Day() {
			return
		}
	}
	if got := clockText(moment); got != want {
		t.Errorf("%s %q: want the clock %s, got %s", label, text, want, got)
	}
}

func readFirstColumn(t *testing.T, content []byte, skip int) []Value {
	t.Helper()
	rows := readAllRows(t, content)
	values := make([]Value, 0, len(rows))
	for index := skip; index < len(rows); index++ {
		values = append(values, rows[index][0])
	}
	return values
}

func TestCSVTypesGiveTheUTCClockTimeInEveryZone(t *testing.T) {
	var lines strings.Builder
	lines.WriteString("when\n")
	for _, c := range zoneDateCases() {
		lines.WriteString(c.text + "\n")
	}
	var first []byte
	for _, name := range zoneNames() {
		zone := useZone(t, name)
		var output bytes.Buffer
		if _, err := CSVToXlsx(strings.NewReader(lines.String()), &output, CSVToXlsxOptions{Writer: Options{Location: zone}}); err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = output.Bytes()
			values := readFirstColumn(t, first, 1)
			for index, c := range zoneDateCases() {
				expectZoneValue(t, "csv", values[index], c.want, c.text)
			}
		} else if !bytes.Equal(first, output.Bytes()) {
			t.Errorf("%s: the output differs from the output in UTC", name)
		}
	}
}

func TestCSVTypesIgnoreLowerCaseZoneAndTypesOffKeepText(t *testing.T) {
	var output bytes.Buffer
	input := "when\n2026-12-05T14:30:00z\n2026-12-05t14:30:00Z\n2026-12-05T14:30:00Z\n"
	if _, err := CSVToXlsx(strings.NewReader(input), &output, CSVToXlsxOptions{}); err != nil {
		t.Fatal(err)
	}
	values := readFirstColumn(t, output.Bytes(), 1)
	expectZoneValue(t, "csv", values[0], "", "2026-12-05T14:30:00z")
	expectZoneValue(t, "csv", values[1], "", "2026-12-05t14:30:00Z")
	expectZoneValue(t, "csv", values[2], "2026-12-05T14:30:00.000Z", "")
	output.Reset()
	if _, err := CSVToXlsx(strings.NewReader(input), &output, CSVToXlsxOptions{NoTypes: true}); err != nil {
		t.Fatal(err)
	}
	values = readFirstColumn(t, output.Bytes(), 1)
	for index, text := range []string{"2026-12-05T14:30:00z", "2026-12-05t14:30:00Z", "2026-12-05T14:30:00Z"} {
		expectZoneValue(t, "csv types off", values[index], "", text)
	}
}

func TestJSONTypesGiveTheUTCClockTimeInEveryZone(t *testing.T) {
	objects := make([]map[string]string, 0, len(zoneDateCases()))
	for _, c := range zoneDateCases() {
		objects = append(objects, map[string]string{"when": c.text})
	}
	encoded, err := json.Marshal(objects)
	if err != nil {
		t.Fatal(err)
	}
	var first []byte
	for _, name := range zoneNames() {
		zone := useZone(t, name)
		var output bytes.Buffer
		if _, err := JSONToXlsx(bytes.NewReader(encoded), &output, JSONToXlsxOptions{Types: true, Writer: Options{Location: zone}}); err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = output.Bytes()
			values := readFirstColumn(t, first, 1)
			for index, c := range zoneDateCases() {
				expectZoneValue(t, "json", values[index], c.want, c.text)
			}
		} else if !bytes.Equal(first, output.Bytes()) {
			t.Errorf("%s: the output differs from the output in UTC", name)
		}
	}
}

func TestWriterDateColumnsGiveTheUTCClockTimeInEveryZone(t *testing.T) {
	var first []byte
	for _, name := range zoneNames() {
		zone := useZone(t, name)
		var output bytes.Buffer
		writer, err := NewWriter(&output, Options{Location: zone})
		if err != nil {
			t.Fatal(err)
		}
		rows := make([]Row, 0, len(zoneDateCases()))
		for _, c := range zoneDateCases() {
			rows = append(rows, Row{Cells: []Cell{{Value: Text(c.text), Type: TypeDateTime}}})
		}
		if err := writer.WriteRows(rows); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = output.Bytes()
			values := readFirstColumn(t, first, 0)
			for index, c := range zoneDateCases() {
				expectZoneValue(t, "writer", values[index], c.want, c.text)
			}
		} else if !bytes.Equal(first, output.Bytes()) {
			t.Errorf("%s: the output differs from the output in UTC", name)
		}
	}
}

func TestTextReadersGiveTheUTCClockTimeInEveryZone(t *testing.T) {
	var table, tabs strings.Builder
	table.WriteString("<table>")
	for _, c := range zoneDateCases() {
		table.WriteString("<tr><td>" + c.text + "</td></tr>")
		tabs.WriteString(c.text + "\tx\n")
	}
	table.WriteString("</table>")
	sources := []struct{ label, text string }{{"html", table.String()}, {"tsv", tabs.String()}}
	for _, name := range zoneNames() {
		zone := useZone(t, name)
		for _, source := range sources {
			workbook, err := OpenWorkbookStream(strings.NewReader(source.text))
			if err != nil {
				t.Fatal(err)
			}
			rows, err := Collect(workbook.Rows(ReadOptions{Location: zone}), 0)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != len(zoneDateCases()) {
				t.Fatalf("%s %s: read %d rows", name, source.label, len(rows))
			}
			for index, c := range zoneDateCases() {
				expectClockValue(t, name+" "+source.label, rows[index].Values[0], readerWant(c), c.text, zone)
			}
			if err := workbook.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestTextReaderTypesIgnoreLowerCaseZone(t *testing.T) {
	workbook, err := OpenWorkbookStream(strings.NewReader("2026-12-05T14:30:00z\tx\n2026-12-05T14:30:00Z\tx\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	rows, err := Collect(workbook.Rows(ReadOptions{Location: time.UTC}), 0)
	if err != nil {
		t.Fatal(err)
	}
	expectZoneValue(t, "tsv", rows[0].Values[0], "", "2026-12-05T14:30:00z")
	expectZoneValue(t, "tsv", rows[1].Values[0], "2026-12-05T14:30:00.000Z", "")
}

func TestXlsxDateCellsWithAZoneGiveTheUTCClockTime(t *testing.T) {
	var rows strings.Builder
	for index, c := range zoneDateCases() {
		number := strconv.Itoa(index + 1)
		rows.WriteString(`<row r="` + number + `"><c r="A` + number + `" t="d"><v>` + c.text + `</v></c></row>`)
	}
	content := buildTestXLSX(t, testSheet(rows.String()), buildOptions{})
	for _, name := range zoneNames() {
		zone := useZone(t, name)
		workbook, err := OpenWorkbookReader(bytes.NewReader(content), int64(len(content)))
		if err != nil {
			t.Fatal(err)
		}
		values, err := Collect(workbook.Rows(ReadOptions{Location: zone}), 0)
		if err != nil {
			t.Fatal(err)
		}
		for index, c := range zoneDateCases() {
			expectClockValue(t, name+" t=d", values[index].Values[0], readerWant(c), c.text, zone)
		}
		if err := workbook.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestADateWithoutATimeNeverTakesAnOffset(t *testing.T) {
	for _, text := range []string{"2026-12-05+05:00", "2026-12-05Z", "2024-01-15-1234", "2026-12-05-12:34"} {
		if _, _, _, valid := scanISODate(text); valid {
			t.Errorf("%q must not scan as a date", text)
		}
		if _, valid := parseDateText(text); valid {
			t.Errorf("%q must stay text", text)
		}
		if _, valid := parseISODate(text, time.UTC); valid {
			t.Errorf("%q must stay text when read", text)
		}
		if kind := isoDateKind([]byte(text)); kind != "" {
			t.Errorf("%q has the kind %q", text, kind)
		}
	}
}

func TestFractionDigitsPastThreeDependOnTheReader(t *testing.T) {
	text := "2026-12-05T14:30:00.1234Z"
	if kind := isoDateKind([]byte(text)); kind != "" {
		t.Errorf("a cell of CSV, JSON, HTML or tab-separated text with 4 fraction digits has the kind %q", kind)
	}
	if _, valid := parseDateText(text); !valid {
		t.Error("a date column keeps the first 3 fraction digits")
	}
	moment, valid := parseISODate(text, time.UTC)
	if !valid || moment.Nanosecond() != 123000000 {
		t.Errorf("a t=d cell keeps the first 3 fraction digits: %v %v", moment, valid)
	}
}

func TestTheLastExcelDateAndTheOffsetShift(t *testing.T) {
	cases := []struct {
		text  string
		valid bool
	}{
		{"9999-12-31T23:59:59.999Z", true},
		{"9999-12-31T23:59:59.999+00:01", true},
		{"9999-12-31T23:59:59.999-00:01", false},
		{"9999-12-31T22:59:59-01:00", true},
		{"9999-12-31T23:00:00-01:00", false},
		{"1900-03-01T00:00:00Z", true},
		{"1900-03-01T00:00:00+00:01", false},
		{"1900-03-01T00:00:00-00:01", true},
		{"1900-03-01T01:00:00+01:00", true},
	}
	for _, c := range cases {
		if _, valid := parseDateText(c.text); valid != c.valid {
			t.Errorf("%q: want valid %v", c.text, c.valid)
		}
	}
}
