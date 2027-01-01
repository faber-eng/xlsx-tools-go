package xlsx

import (
	"strings"
	"testing"
	"time"
)

func oldDateLocations() []*time.Location {
	return []*time.Location{time.UTC, time.FixedZone("east", 7*3600), time.FixedZone("west", -5*3600)}
}

func oldDateFile(t *testing.T, location *time.Location, use func(writer *Writer) error) []byte {
	t.Helper()
	return writtenWorkbook(t, Options{Location: location}, use)
}

func oldDateRows(t *testing.T, file []byte, location *time.Location) [][]Value {
	t.Helper()
	var result [][]Value
	for row, err := range ReadRowsFromBytes(t, file, ReadOptions{Location: location}) {
		if err != nil {
			t.Fatal(err)
		}
		result = append(result, append([]Value(nil), row.Values...))
	}
	return result
}

func wantOldDateText(t *testing.T, name string, got Value, want string) {
	t.Helper()
	if text, isText := got.AsText(); !isText || text != want {
		t.Errorf("%s: got %v %q, want the text %q", name, got.Kind(), text, want)
	}
}

func TestADateThatExcelCannotStoreBecomesText(t *testing.T) {
	for _, location := range oldDateLocations() {
		first := time.Date(1900, 3, 1, 0, 0, 0, 0, location)
		last := time.Date(9999, 12, 31, 23, 59, 59, 999000000, location)
		cases := []struct {
			moment time.Time
			text   string
		}{
			{time.Date(1899, 6, 1, 0, 0, 0, 0, location), "1899-06-01"},
			{time.Date(1850, 5, 5, 10, 30, 0, 250000000, location), "1850-05-05 10:30:00.250"},
			{time.Date(1900, 2, 28, 0, 0, 0, 0, location), "1900-02-28"},
			{first.Add(-time.Millisecond), "1900-02-28 23:59:59.999"},
			{last.Add(time.Millisecond), "10000-01-01"},
			{time.Date(50, 6, 1, 0, 0, 0, 0, location), "0050-06-01"},
			{first, ""},
			{last, ""},
		}
		rows := oldDateRows(t, oldDateFile(t, location, func(writer *Writer) error {
			for _, one := range cases {
				if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Date(one.moment)}}}}); err != nil {
					return err
				}
			}
			return nil
		}), location)
		for index, one := range cases {
			got := rows[index][0]
			if one.text != "" {
				wantOldDateText(t, one.text, got, one.text)
				continue
			}
			if moment, isDate := got.AsTime(); !isDate || !moment.Equal(one.moment) {
				t.Errorf("%v: got %v %v", one.moment, got.Kind(), moment)
			}
		}
	}
}

func TestTheZeroTimeStaysAnEmptyCell(t *testing.T) {
	for _, location := range oldDateLocations() {
		rows := oldDateRows(t, oldDateFile(t, location, func(writer *Writer) error {
			return writer.WriteRows([]Row{{Cells: []Cell{{Value: Date(time.Time{})}, {Value: Date(time.Time{}), Type: TypeDate}, {Value: Text("x")}}}})
		}), location)
		if len(rows) != 1 || !rows[0][0].IsEmpty() || !rows[0][1].IsEmpty() {
			t.Errorf("%v: got %v", location, rows)
		}
	}
}

func TestEachPathKeepsAnOldDate(t *testing.T) {
	const day, clock = "1899-06-01", "1850-05-05 10:30:00"
	for _, location := range oldDateLocations() {
		birthday := time.Date(1899, 6, 1, 0, 0, 0, 0, location)
		withTime := time.Date(1850, 5, 5, 10, 30, 0, 0, location)
		types := []CellType{"", TypeText, TypeNumber, TypeDate, TypeDateTime, TypeBoolean}
		rows := oldDateRows(t, oldDateFile(t, location, func(writer *Writer) error {
			var header, column, typed []Cell
			for _, cellType := range types {
				header = append(header, Cell{Value: Date(birthday), Type: cellType})
				column = append(column, Cell{Value: Date(birthday)})
				typed = append(typed, Cell{Value: Date(birthday), Type: cellType})
			}
			if err := writer.WriteHeaderRows([]Row{{Cells: header}}); err != nil {
				return err
			}
			return writer.WriteRows([]Row{{Cells: column}, {Cells: typed}, {Cells: []Cell{
				{Value: Comment("note").On(Date(birthday))}, {Value: Formula("A1").WithResult(Date(birthday)).Value()}, {Value: Date(birthday), Link: "https://example.com"},
			}}})
		}), location)
		for _, row := range rows {
			for index := range row {
				wantOldDateText(t, "cell", row[index], day)
			}
		}
		objects := oldDateRows(t, oldDateFile(t, location, func(writer *Writer) error {
			return writer.WriteObjects([]map[string]any{{"a": birthday, "b": withTime}}, ObjectColumn{Key: "a", Type: TypeDate}, ObjectColumn{Key: "b", Format: "yyyy"})
		}), location)
		wantOldDateText(t, "object", objects[1][0], day)
		wantOldDateText(t, "object with a time", objects[1][1], clock)
	}
}

func TestATemplateFillKeepsAnOldDate(t *testing.T) {
	file, err := optionTextFill(t, time.Date(1899, 6, 1, 0, 0, 0, 0, time.UTC), map[string]any{"title": time.Date(1850, 5, 5, 10, 30, 0, 0, time.UTC)})()
	if err != nil {
		t.Fatal(err)
	}
	rows := oldDateRows(t, file, time.UTC)
	wantOldDateText(t, "single value", rows[0][0], "1850-05-05 10:30:00")
	wantOldDateText(t, "area", rows[1][0], "1899-06-01")
}

func TestAnOldDateGetsNoDateFormat(t *testing.T) {
	file := oldDateFile(t, time.UTC, func(writer *Writer) error {
		return writer.WriteRows([]Row{{Cells: []Cell{{Value: Date(time.Date(1899, 6, 1, 0, 0, 0, 0, time.UTC)), Type: TypeDate}}}})
	})
	if strings.Contains(string(unzipParts(t, file)["xl/styles.xml"]), "yyyy") {
		t.Error("the text has a date format")
	}
}
