package xlsx

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

var (
	odsTestDates   = textTyping{types: true, dates: true, location: time.UTC}
	odsTestSerials = textTyping{types: true, location: time.UTC}
)

func wantODSText(t *testing.T, label string, value Value, want string) {
	t.Helper()
	if text, isText := value.AsText(); !isText || text != want {
		t.Errorf("%q: got %+v, want the text %q", label, value, want)
	}
}

func wantODSNumber(t *testing.T, label string, value Value, want float64) {
	t.Helper()
	if number, isNumber := value.AsNumber(); !isNumber || number != want || math.Signbit(number) != math.Signbit(want) {
		t.Errorf("%q: got %+v, want the number %v", label, value, want)
	}
}

func wantODSMoment(t *testing.T, label string, value Value, want string) {
	t.Helper()
	moment, isDate := value.AsTime()
	if !isDate {
		t.Errorf("%q: got %+v, want a date", label, value)
		return
	}
	if got := moment.Format("2006-01-02T15:04:05.000Z"); got != want {
		t.Errorf("%q: got %s, want %s", label, got, want)
	}
}

func buildCellText(t *testing.T, steps ...func(*odsCellText) error) *odsCellText {
	t.Helper()
	cell := &odsCellText{}
	for _, step := range steps {
		if err := step(cell); err != nil {
			t.Fatal(err)
		}
	}
	return cell
}

func paragraphStart(cell *odsCellText) error { return cell.beginParagraph() }
func paragraphEnd(cell *odsCellText) error   { return cell.endParagraph() }

func words(text string) func(*odsCellText) error {
	return func(cell *odsCellText) error { return cell.text([]byte(text)) }
}

func spacesOf(count int) func(*odsCellText) error {
	return func(cell *odsCellText) error { return cell.spaces(count) }
}

func paragraphOf(t *testing.T, pieces ...string) string {
	t.Helper()
	steps := []func(*odsCellText) error{paragraphStart}
	for _, piece := range pieces {
		steps = append(steps, words(piece))
	}
	return buildCellText(t, append(steps, paragraphEnd)...).value()
}

func TestODSNumbersThatMatchThePattern(t *testing.T) {
	cases := map[string]float64{"0": 0, "50": 50, "0.5": 0.5, ".5": 0.5, "5.": 5, "+3": 3, "-2.5e-3": -0.0025, "1E+2": 100, " \t\r\n7 ": 7}
	for text, expected := range cases {
		if number, err := odsNumber(text, 0, 1); err != nil || number != expected {
			t.Errorf("%q: got %v, %v", text, number, err)
		}
	}
}

func TestAnODSNumberIsNeverNegativeZero(t *testing.T) {
	for _, text := range []string{"-0", "-0.0", "-1e-999", "0e5"} {
		if number, err := odsNumber(text, 0, 1); err != nil || number != 0 || math.Signbit(number) {
			t.Errorf("%q: got %v, %v", text, number, err)
		}
	}
}

func TestABadODSNumberIsABadValue(t *testing.T) {
	for _, text := range []string{" ", "abc", "0x10", "1,5", "Infinity", "NaN", "1e999", ".", "1e", "1 2", "\u00a01", "--1"} {
		_, err := odsNumber(text, 1, 3)
		wantReadFailure(t, text, err, CodeBadValue, `(?s)^Cell B3 is not valid: ".*" is not a number$`)
	}
	_, err := odsNumber(strings.Repeat("x", 100), 0, 1)
	wantReadFailure(t, "long", err, CodeBadValue, `"x{40}\.\.\."`)
	_, err = odsNumber(strings.Repeat("x", 39)+"😀", 0, 1)
	wantReadFailure(t, "pair", err, CodeBadValue, "\"x{39}\ufffd\\.\\.\\.\"")
}

func TestODSBooleans(t *testing.T) {
	for _, text := range []string{"true", "TRUE", " True\n", "1"} {
		if !odsBoolean(text) {
			t.Errorf("%q: got false", text)
		}
	}
	for _, text := range []string{"false", "0", "yes", "", "01", "\u00a0true"} {
		if odsBoolean(text) {
			t.Errorf("%q: got true", text)
		}
	}
}

func TestODSRepeatValues(t *testing.T) {
	cases := map[string]int{
		"": 1, "0": 1, "-1": 1, "1e9": 1, "2.5": 1, "x": 1, "\u00a05": 1,
		"1": 1, "+5": 5, " \t\r\n12 ": 12, "2147483647": 2147483647, "2147483648": 2147483647, strings.Repeat("9", 400): 2147483647,
	}
	for text, expected := range cases {
		if got := odsRepeat(text); got != expected {
			t.Errorf("%q: got %d, want %d", text, got, expected)
		}
	}
}

func TestODSSpaceCounts(t *testing.T) {
	cases := map[string]int{"": 1, "bad": 1, "-2": 1, "0": 0, "3": 3, strings.Repeat("9", 30): 2147483647}
	for text, expected := range cases {
		if got := odsSpaceCount(text); got != expected {
			t.Errorf("%q: got %d, want %d", text, got, expected)
		}
	}
}

func TestODSOldErrors(t *testing.T) {
	for _, value := range []string{"", "0", "0.0", "-0"} {
		if !isODSOldError(value, "Err:502") {
			t.Errorf("%q: got false", value)
		}
	}
	for _, shown := range []string{"#NULL!", "#DIV/0!", "#VALUE!", "#REF!", "#NAME?", "#NUM!", "#N/A"} {
		if !isODSOldError("0", shown) {
			t.Errorf("%q: got false", shown)
		}
	}
	for _, pair := range [][2]string{{"1", "Err:502"}, {"x", "#N/A"}, {"0", "#N/A "}, {"0", "0"}} {
		if isODSOldError(pair[0], pair[1]) {
			t.Errorf("%q: got true", pair)
		}
	}
}

func TestODSDatesWithATimeAndAZone(t *testing.T) {
	cases := [][2]string{
		{"2024-03-05", "2024-03-05T00:00:00.000Z"},
		{"2024-03-05T10:20", "2024-03-05T10:20:00.000Z"},
		{"2024-03-05T10:20:30.5", "2024-03-05T10:20:30.500Z"},
		{"2024-03-05T10:20:30Z", "2024-03-05T10:20:30.000Z"},
		{"2024-03-05T10:20:30+07:00", "2024-03-05T03:20:30.000Z"},
		{"2024-03-05T23:00:00-0130", "2024-03-06T00:30:00.000Z"},
		{"2024-02-29", "2024-02-29T00:00:00.000Z"},
	}
	for _, item := range cases {
		wantODSMoment(t, item[0], odsDate(item[0], odsTestDates), item[1])
	}
}

func TestODSMillisecondsAreRoundedWithCarry(t *testing.T) {
	cases := [][2]string{
		{"2024-03-05T09:59:59.999999999", "2024-03-05T10:00:00.000Z"},
		{"2024-12-31T23:59:59.9995", "2025-01-01T00:00:00.000Z"},
		{"2024-12-31T23:59:59.9994999", "2024-12-31T23:59:59.999Z"},
		{"2024-01-01T00:00:00.0005", "2024-01-01T00:00:00.001Z"},
	}
	for _, item := range cases {
		wantODSMoment(t, item[0], odsDate(item[0], odsTestDates), item[1])
	}
}

func TestODSTwentyFourHoursIsTheNextDay(t *testing.T) {
	for _, text := range []string{"2024-02-28T24:00:00", "2024-02-28T24:00", "2024-02-28T24:00:00.000"} {
		wantODSMoment(t, text, odsDate(text, odsTestDates), "2024-02-29T00:00:00.000Z")
	}
	wantODSNumber(t, "year 10000", odsDate("9999-12-31T24:00:00", odsTestSerials), 2958466)
}

func TestAnODSDateAfter9999StaysText(t *testing.T) {
	for _, text := range []string{"9999-12-31T24:00:00", "9999-12-31T23:30:00-05:00", "9999-12-31T23:59:59.9996"} {
		wantODSText(t, text, odsDate(text, odsTestDates), text)
	}
	wantODSMoment(t, "the last millisecond", odsDate("9999-12-31T23:59:59.9994", odsTestDates), "9999-12-31T23:59:59.999Z")
}

func TestAnODSDateThatDoesNotExistStaysText(t *testing.T) {
	texts := []string{
		"2024-03-05T25:00", "2024-03-05T24:00:01", "2024-03-05T24:01", "2024-03-05T24:00:00.0000001", "2024-03-05T10:60", "2024-03-05T10:00:60",
		"2023-02-29", "1900-02-29", "2024-13-01", "2024-00-10", "2024-01-00", "2024-04-31", "0000-01-01", "2024-01-01+24:00", "2024-01-01+01:60",
		"2024-1-1", "2024-01-01 10:00", "2024-01-01z", "\u00a02024-01-01", "2024-01-01T10", "",
	}
	for _, text := range texts {
		wantODSText(t, text, odsDate(text, odsTestDates), text)
		wantODSText(t, text, odsDate(text, odsTestSerials), text)
	}
}

func TestALocalODSDateHasTheClockTimeOfTheCell(t *testing.T) {
	zone := useZone(t, "Asia/Kolkata")
	for _, text := range []string{"2024-03-05T10:20:30", "0050-06-01T10:20:30"} {
		moment, isDate := odsDate(text, textTyping{dates: true, location: zone}).AsTime()
		if !isDate || moment.Format("2006-01-02T15:04:05") != text {
			t.Errorf("%q: got %v", text, moment)
		}
	}
}

func TestODSYearsBefore1900AreDates(t *testing.T) {
	for _, text := range []string{"0050-06-01", "1899-06-01", "0001-01-01"} {
		wantODSMoment(t, text, odsDate(text, odsTestDates), text+"T00:00:00.000Z")
	}
}

func TestODSDateSerials(t *testing.T) {
	cases := map[string]float64{
		"1899-12-30T08:30:00": 8.5 / 24, "1899-12-31T08:30:00": 8.5 / 24, "1899-12-30": 0, "1899-12-31": 0,
		"1900-01-01": 1, "1900-02-28": 59, "1900-03-01": 61, "2024-01-01T12:00:00": 45292.5, "9999-12-31": 2958465,
		"1899-12-31T23:59:59.9995": 1, "1900-01-01T00:00:00+01:00": 23.0 / 24, "2024-01-01T01:00:00+02:00": odsSum(45291, 23.0/24),
	}
	for text, expected := range cases {
		wantODSNumber(t, text, odsDate(text, odsTestSerials), expected)
	}
	for _, text := range []string{"1899-12-29T08:30:00", "0050-06-01", "1899-06-01"} {
		wantODSText(t, text, odsDate(text, odsTestSerials), text)
	}
}

func odsSum(first, second float64) float64 {
	return first + second
}

func TestODSDurationMilliseconds(t *testing.T) {
	cases := map[string]int64{
		"PT08H30M00S": 30600000, "PT36H15M": 130500000, "P1D": 86400000, "P1DT1S": 86401000, "-PT1H": -3600000,
		"PT0.9995S": 1000, "PT0,5S": 500, "PT1.0004S": 1000, "P9999999D": 9999999 * 86400000, "PT999999999H": 999999999 * 3600000, "-PT0S": 0,
	}
	for text, expected := range cases {
		if got, valid := odsDurationMilliseconds(text); !valid || got != expected {
			t.Errorf("%q: got %d, %v", text, got, valid)
		}
	}
	wantODSNumber(t, "-PT0.0001S", odsDuration("-PT0.0001S", odsTestSerials), 0)
}

func TestAnODSDurationThatTheReaderDoesNotReadStaysText(t *testing.T) {
	texts := []string{"P1Y", "P1M", "P1Y2M3D", "P", "PT", "-P", "P00000001D", "PT0000000001H", "PT0000000001M", "PT0000000001S", "PT1.S", "1H", "\u00a0PT1H", "PT1H\u00a0", ""}
	for _, text := range texts {
		wantODSText(t, text, odsDuration(text, odsTestDates), text)
		wantODSText(t, text, odsDuration(text, odsTestSerials), text)
	}
}

func TestODSDurationsAsDateAndSerial(t *testing.T) {
	dates := [][2]string{
		{"PT8H30M", "1899-12-30T08:30:00.000Z"},
		{"PT23H", "1899-12-30T23:00:00.000Z"},
		{"PT24H", "1900-01-01T00:00:00.000Z"},
		{"PT36H", "1900-01-01T12:00:00.000Z"},
		{"-PT0S", "1899-12-30T00:00:00.000Z"},
	}
	for _, item := range dates {
		wantODSMoment(t, item[0], odsDuration(item[0], odsTestDates), item[1])
	}
	wantODSNumber(t, "PT36H", odsDuration("PT36H", odsTestSerials), 1.5)
	wantODSNumber(t, "-PT1H", odsDuration("-PT1H", odsTestDates), -1.0/24)
	wantODSNumber(t, "P2958466D", odsDuration("P2958466D", odsTestDates), 2958466)
	wantODSNumber(t, "P9999999D", odsDuration("P9999999D", odsTestDates), 9999999)
	if _, isDate := odsDuration("P2958465D", odsTestDates).AsTime(); !isDate {
		t.Error("P2958465D: want a date")
	}
}

func TestODSWhiteSpaceWithATabOrALineBreakCollapsesInOneParagraph(t *testing.T) {
	cases := []struct {
		pieces []string
		want   string
	}{
		{[]string{"\n  a \t\r\n  b\nc  \n"}, "a b c"},
		{[]string{"a  ", "\n", "  b"}, "a b"},
		{[]string{" \n "}, ""},
		{[]string{"a\tb\nc"}, "a b c"},
		{[]string{"a\u00a0\u00a0b "}, "a\u00a0\u00a0b "},
	}
	for _, item := range cases {
		if got := paragraphOf(t, item.pieces...); got != item.want {
			t.Errorf("%q: got %q", item.pieces, got)
		}
	}
}

func TestPlainODSSpacesStayAsTheyAre(t *testing.T) {
	cases := []struct {
		pieces []string
		want   string
	}{
		{[]string{"  a   b  "}, "  a   b  "},
		{[]string{"a ", " ", " b"}, "a   b"},
		{[]string{"   "}, "   "},
	}
	for _, item := range cases {
		if got := paragraphOf(t, item.pieces...); got != item.want {
			t.Errorf("%q: got %q", item.pieces, got)
		}
	}
}

func TestEachSplitOfODSTextGivesTheSameResult(t *testing.T) {
	source := " \ta  b c\r\n\r\nlonger words of text  d  "
	expected := "a  b c longer words of text  d  "
	for first := 0; first <= len(source); first++ {
		for second := first; second <= len(source); second++ {
			if got := paragraphOf(t, source[:first], source[first:second], source[second:]); got != expected {
				t.Errorf("%d %d: got %q", first, second, got)
			}
		}
	}
	if got := paragraphOf(t, strings.Split(source, "")...); got != expected {
		t.Errorf("each character: got %q", got)
	}
}

func TestODSSpaceTabAndLineBreakEndARun(t *testing.T) {
	around := func(element func(*odsCellText) error) string {
		return buildCellText(t, paragraphStart, words("a  "), element, words("  b"), paragraphEnd).value()
	}
	cases := []struct {
		got, want string
	}{
		{around(spacesOf(2)), "a      b"},
		{around(spacesOf(0)), "a    b"},
		{around((*odsCellText).tab), "a  \t  b"},
		{around((*odsCellText).lineBreak), "a  \n  b"},
	}
	for _, item := range cases {
		if item.got != item.want {
			t.Errorf("got %q, want %q", item.got, item.want)
		}
	}
}

func TestSpacesFromTextSStayAtTheEnds(t *testing.T) {
	if got := buildCellText(t, paragraphStart, spacesOf(2), words("a"), spacesOf(1), paragraphEnd).value(); got != "  a " {
		t.Errorf("got %q", got)
	}
}

func TestODSParagraphsAndReset(t *testing.T) {
	cell := buildCellText(t, paragraphStart, words(" one "), paragraphEnd, paragraphStart, words(""), paragraphEnd, paragraphStart, words("three"), paragraphEnd)
	if cell.value() != " one \n\nthree" || cell.firstParagraph() != " one " {
		t.Errorf("got %q, %q", cell.value(), cell.firstParagraph())
	}
	cell.reset()
	if cell.value() != "" || cell.firstParagraph() != "" {
		t.Errorf("after reset: %q, %q", cell.value(), cell.firstParagraph())
	}
	for _, step := range []func(*odsCellText) error{paragraphStart, words(" next"), paragraphEnd} {
		if err := step(cell); err != nil {
			t.Fatal(err)
		}
	}
	if cell.value() != " next" {
		t.Errorf("got %q", cell.value())
	}
}

func TestManyODSTextPiecesKeepTheirOrder(t *testing.T) {
	steps := []func(*odsCellText) error{paragraphStart}
	var expected strings.Builder
	for index := range 5000 {
		piece := fmt.Sprintf("piece number %d", index)
		steps = append(steps, words(piece), (*odsCellText).tab)
		expected.WriteString(piece + "\t")
	}
	if got := buildCellText(t, append(steps, paragraphEnd)...).value(); got != expected.String() {
		t.Errorf("got %d bytes, want %d", len(got), expected.Len())
	}
}

func TestTheLimitOfOneODSCell(t *testing.T) {
	const message = "^A cell text is longer than 1048576 characters$"
	full := buildCellText(t, paragraphStart, spacesOf(1048576))
	if len(full.value()) != 1048576 {
		t.Errorf("got %d", len(full.value()))
	}
	wantReadFailure(t, "tab", full.tab(), CodeLimit, message)
	additions := []func(*odsCellText) error{spacesOf(2000000000), spacesOf(2147483647), words(strings.Repeat("x", 1048577)), words(strings.Repeat(" ", 1048577) + "x")}
	for _, add := range additions {
		wantReadFailure(t, "addition", add(buildCellText(t, paragraphStart)), CodeLimit, message)
	}
	joined := buildCellText(t, paragraphStart, words(strings.Repeat("x", 1048576)), paragraphEnd)
	var failure *ReadError
	if err := joined.beginParagraph(); !errors.As(err, &failure) || failure.Code != CodeLimit {
		t.Errorf("got %v", err)
	}
	buildCellText(t, paragraphStart, words(strings.Repeat("é", 1048576)))
	buildCellText(t, paragraphStart, words(strings.Repeat("😀", 524288)))
	wantReadFailure(t, "pairs", buildCellText(t, paragraphStart).text([]byte(strings.Repeat("😀", 524289))), CodeLimit, message)
}

func TestODSDatesAndDurationsLoseTheOuterWhiteSpace(t *testing.T) {
	wantODSNumber(t, "date", odsDate(" \t2024-01-01\r\n", odsTestSerials), 45292)
	wantODSNumber(t, "duration", odsDuration("\n PT12H ", odsTestSerials), 0.5)
}
