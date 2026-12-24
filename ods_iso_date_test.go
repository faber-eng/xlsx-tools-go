package xlsx

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func serialOfUTC(t *testing.T, iso string) float64 {
	t.Helper()
	moment, err := time.Parse(time.RFC3339Nano, iso)
	if err != nil {
		t.Fatal(err)
	}
	return float64(moment.UnixMilli())/86400000 + 25569
}

func TestParseDateTextGivesTheUTCClockForZAndAnOffset(t *testing.T) {
	cases := [][2]string{
		{"2024-03-10T12:00:00Z", "2024-03-10T12:00:00Z"},
		{"2024-03-10T12:00:00z", "2024-03-10T12:00:00Z"},
		{"2024-03-10 12:00:00+05:30", "2024-03-10T06:30:00Z"},
		{"2024-03-10T12:00-0800", "2024-03-10T20:00:00Z"},
		{"2024-03-10T12:00:00.5Z", "2024-03-10T12:00:00.500Z"},
		{"2024-03-10T12:00:00", "2024-03-10T12:00:00Z"},
	}
	for _, item := range cases {
		if serial, valid := parseDateText(item[0]); !valid || serial != serialOfUTC(t, item[1]) {
			t.Errorf("%q: got %v, %v", item[0], serial, valid)
		}
	}
}

func TestParseDateTextRefusesBadText(t *testing.T) {
	for _, text := range []string{"2024-03-10T25:00:00Z", "2024-02-30T10:00:00Z", "2024-03-10T10:00:00+24:00", "2024-03-10T10:00:00+05:60", "1900-03-01T00:00:00+01:00"} {
		if serial, valid := parseDateText(text); valid {
			t.Errorf("%q: got %v", text, serial)
		}
	}
	if serial, valid := parseDateText("1900-03-01T01:00:00+01:00"); !valid || serial != serialOfUTC(t, "1900-03-01T00:00:00Z") {
		t.Errorf("got %v, %v", serial, valid)
	}
}

func TestParseISODateGivesTheWallClockOfTheWriter(t *testing.T) {
	moment, valid := parseISODate("2024-03-10T12:00:00+05:30", time.UTC)
	if !valid || !moment.Equal(time.Date(2024, 3, 10, 6, 30, 0, 0, time.UTC)) {
		t.Errorf("got %v, %v", moment, valid)
	}
	zone := useZone(t, "America/New_York")
	local, valid := parseISODate("2024-03-10T12:00:00Z", zone)
	if !valid || local.Format("2006-01-02T15:04") != "2024-03-10T12:00" {
		t.Errorf("got %v, %v", local, valid)
	}
	if _, valid := parseISODate("2024-03-10T12:00:00+25:00", time.UTC); valid {
		t.Error("an offset of 25 hours is not valid")
	}
}

func TestTheReadersAndTheWriterRefuseATimeThatDoesNotExist(t *testing.T) {
	for _, clock := range []string{"24:00:01", "24:00:00.001", "24:01", "25:00", "99:00:00", "10:60:00", "10:00:60", "10:00:99.5"} {
		text := "2024-03-10T" + clock
		if _, valid := parseISODate(text, time.UTC); valid {
			t.Errorf("%s: the reader accepts it", clock)
		}
		if _, valid := parseDateText(text); valid {
			t.Errorf("%s: the writer accepts it", clock)
		}
		if _, valid := excelSerialFromISOText(text, false); valid {
			t.Errorf("%s: SpreadsheetML accepts it", clock)
		}
	}
	for text, want := range map[string]string{"2024-03-10T23:59:59.999": "2024-03-10T23:59:59.999Z", "2024-12-31T24:00:00": "2025-01-01T00:00:00.000Z"} {
		moment, _ := parseISODate(text, time.UTC)
		if got := moment.Format("2006-01-02T15:04:05.000Z"); got != want {
			t.Errorf("%s: got %s", text, got)
		}
	}
	midnight, valid := excelSerialFromISOText("2024-12-31T24:00:00", false)
	if next, _ := excelSerialFromISOText("2025-01-01", false); !valid || midnight != next {
		t.Errorf("got %v, %v", midnight, valid)
	}
}

func readColumnTexts(t *testing.T, content []byte, skip int) []string {
	t.Helper()
	texts := []string{}
	for _, value := range readFirstColumn(t, content, skip) {
		if moment, isDate := value.AsTime(); isDate {
			texts = append(texts, moment.UTC().Format("2006-01-02T15:04:05.000Z"))
			continue
		}
		text, _ := value.AsText()
		texts = append(texts, text)
	}
	return texts
}

func convertCSVText(t *testing.T, input string, location *time.Location) []byte {
	t.Helper()
	var output bytes.Buffer
	if _, err := CSVToXlsx(strings.NewReader(input), &output, CSVToXlsxOptions{Writer: Options{Location: location}}); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func TestCSVDateWithZOrAnOffsetBecomesADateCell(t *testing.T) {
	content := convertCSVText(t, "v\n2024-01-05T10:00:00Z\n2024-01-05T10:00:00+02:00\n2024-01-05\n", nil)
	want := []string{"2024-01-05T10:00:00.000Z", "2024-01-05T08:00:00.000Z", "2024-01-05T00:00:00.000Z"}
	if got := readColumnTexts(t, content, 1); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestISOTextGivesTheUTCDateAndTimeAcrossDSTChanges(t *testing.T) {
	values := []string{
		"2024-03-10T06:59:59Z", "2024-03-10T07:00:00Z", "2024-03-10T12:00:00.250Z", "2024-11-03T05:30:00Z", "2024-11-03T06:30:00Z",
		"2024-03-10 12:00:00+05:30", "2024-03-10T12:00-0800", "2024-03-10T12:00:00",
	}
	want := []string{
		"2024-03-10T06:59:59.000Z", "2024-03-10T07:00:00.000Z", "2024-03-10T12:00:00.250Z", "2024-11-03T05:30:00.000Z", "2024-11-03T06:30:00.000Z",
		"2024-03-10T06:30:00.000Z", "2024-03-10T20:00:00.000Z", "2024-03-10T12:00:00.000Z",
	}
	csv := "when\n"
	table := "<table><tr><td>When</td></tr>"
	body := ""
	objects := []map[string]string{}
	for _, value := range values {
		csv += value + "\n"
		table += "<tr><td>" + value + "</td></tr>"
		body += "<tr><td>" + value + "</td></tr>"
		objects = append(objects, map[string]string{"when": value})
	}
	table += "</table>"
	encoded, err := json.Marshal(objects)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"UTC", "America/New_York", "Asia/Tokyo", "Pacific/Auckland"} {
		useZone(t, name)
		var fromJSON, fromHTML bytes.Buffer
		if _, err := JSONToXlsx(bytes.NewReader(encoded), &fromJSON, JSONToXlsxOptions{Types: true}); err != nil {
			t.Fatal(err)
		}
		writer, err := NewWriter(&fromHTML, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.WriteHeader(`<tr><th data-type="datetime">When</th></tr>`); err != nil {
			t.Fatal(err)
		}
		if err := writer.WriteChunk(body); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		for label, content := range map[string][]byte{"csv": convertCSVText(t, csv, nil), "json": fromJSON.Bytes(), "html": fromHTML.Bytes()} {
			if got := readColumnTexts(t, content, 1); !reflect.DeepEqual(got, want) {
				t.Errorf("%s %s: got %q", name, label, got)
			}
		}
		workbook, err := OpenWorkbookStream(strings.NewReader(table))
		if err != nil {
			t.Fatal(err)
		}
		rows, err := Collect(workbook.Rows(ReadOptions{Location: time.UTC}), 0)
		if err != nil {
			t.Fatal(err)
		}
		for index, expected := range want {
			expectZoneValue(t, name+" html read", rows[index+1].Values[0], expected, values[index])
		}
		if err := workbook.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAnOffsetWithoutATimeIsNotADate(t *testing.T) {
	for _, text := range []string{"2026-12-05+05:00", "2024-01-15-1234"} {
		if _, valid := parseDateText(text); valid {
			t.Errorf("%q: the writer accepts it", text)
		}
	}
	if _, valid := parseISODate("2026-12-05+05:00", time.UTC); valid {
		t.Error("the reader accepts it")
	}
}

func TestADatePastTheLastExcelDateAfterTheOffset(t *testing.T) {
	if _, valid := parseDateText("9999-12-31T23:00:00-05:00"); valid {
		t.Error("past the last date")
	}
	if _, valid := parseDateText("9999-12-31T23:00:00+05:00"); !valid {
		t.Error("before the last date")
	}
}

func TestAConversionRefusesASheetState(t *testing.T) {
	var output bytes.Buffer
	_, err := CSVToXlsx(strings.NewReader("a\n1\n"), &output, CSVToXlsxOptions{Writer: Options{SheetState: SheetHidden}})
	failure, isConvert := err.(*ConvertError)
	if !isConvert || failure.Code != ConvertBadOption {
		t.Errorf("got %v", err)
	}
}

func TestTheReaderKeepsYearsBefore1900AndTheWriterKeepsText(t *testing.T) {
	cases := [][2]string{
		{"0050-06-01", "0050-06-01T00:00:00Z"},
		{"0050-06-01T00:00:00Z", "0050-06-01T00:00:00Z"},
		{"0099-12-31T10:00:00Z", "0099-12-31T10:00:00Z"},
		{"1899-12-31T23:59:59Z", "1899-12-31T23:59:59Z"},
		{"1899-12-31T23:00:00-01:00", "1900-01-01T00:00:00Z"},
		{"0004-02-29", "0004-02-29T00:00:00Z"},
	}
	for _, item := range cases {
		moment, valid := parseISODate(item[0], time.UTC)
		if !valid || moment.Format(time.RFC3339) != item[1] {
			t.Errorf("%q: got %v, %v", item[0], moment, valid)
		}
	}
	if _, valid := parseISODate("0003-02-29", time.UTC); valid {
		t.Error("0003-02-29 does not exist")
	}
	zone := useZone(t, "Asia/Kolkata")
	local, valid := parseISODate("0050-06-01T10:30:00", zone)
	if !valid || local.Format("2006-01-02T15:04") != "0050-06-01T10:30" {
		t.Errorf("got %v", local)
	}
	for _, text := range []string{"0050-06-01", "0099-12-31T10:00:00Z", "1899-12-31", "1900-01-01"} {
		if _, valid := parseDateText(text); valid {
			t.Errorf("%q: the writer accepts it", text)
		}
	}
	if _, valid := parseDateText("1900-03-01"); !valid {
		t.Error("1900-03-01 is a date")
	}
}

func TestCSVKeepsADateTextBefore1900(t *testing.T) {
	content := convertCSVText(t, "v\n0050-06-01\n0099-12-31T10:00:00Z\n1899-12-31\n", nil)
	want := []string{"v", "0050-06-01", "0099-12-31T10:00:00Z", "1899-12-31"}
	if got := readColumnTexts(t, content, 0); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestASpreadsheetMLDateBefore1900HasNoSerial(t *testing.T) {
	for _, date1904 := range []bool{false, true} {
		for _, text := range []string{"0000-01-01", "0050-06-01", "0099-12-31T10:00:00", "1850-01-01", "1899-12-29T23:59:59"} {
			if serial, valid := excelSerialFromISOText(text, date1904); valid {
				t.Errorf("%q: got %v", text, serial)
			}
		}
		for _, text := range []string{"1899-12-30T12:00:00", "1899-12-31T12:00:00"} {
			if serial, valid := excelSerialFromISOText(text, date1904); !valid || serial != 0.5 {
				t.Errorf("%q: got %v, %v", text, serial, valid)
			}
		}
	}
	cases := []struct {
		text     string
		date1904 bool
		want     float64
	}{{"1900-01-01", false, 1}, {"1900-03-01", false, 61}, {"1904-01-01", true, 0}, {"1903-12-31", true, -1}}
	for _, item := range cases {
		if serial, valid := excelSerialFromISOText(item.text, item.date1904); !valid || serial != item.want {
			t.Errorf("%q: got %v, %v", item.text, serial, valid)
		}
	}
}
