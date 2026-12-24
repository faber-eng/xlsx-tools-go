package xlsx

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	referenceDatePattern   = regexp.MustCompile(`(?i)^(\d{4})-(\d{2})-(\d{2})(?:[T ](\d{2}):(\d{2})(?::(\d{2})(?:\.(\d{1,3})\d*)?)?(Z|[+-]\d{2}:?\d{2})?)?$`)
	referenceNumberPattern = regexp.MustCompile(`^-?(0|[1-9]\d*)(\.\d+)?$`)
)

func dateCandidates() []string {
	dates := []string{"2026-12-05", "2026-1-05", "202-12-05", "2026/12/05", "2026-12-5", ""}
	clocks := []string{"", "T14:30", "t14:30", " 14:30", "T14:30:15", "T14:30:15.1", "T14:30:15.123456", "T14:30:15.", "T14:3", "T14:30:", "T1430", "X14:30"}
	zones := []string{"", "Z", "z", "+07:00", "-0130", "+07:", "+7:00", "+07:0", "Zx", " ", "+24:00", "-2359", "+0160", "+23:59"}
	var candidates []string
	for _, date := range dates {
		for _, clock := range clocks {
			for _, zone := range zones {
				candidates = append(candidates, date+clock+zone)
			}
		}
	}
	return candidates
}

func referenceOffsetIsValid(offset string) bool {
	digits := strings.ReplaceAll(strings.TrimLeft(offset, "+-"), ":", "")
	if len(digits) != 4 {
		return true
	}
	hours, _ := strconv.Atoi(digits[:2])
	minutes, _ := strconv.Atoi(digits[2:])
	return hours <= 23 && minutes <= 59
}

func referenceDate(text string) (dateParts, bool) {
	match := referenceDatePattern.FindStringSubmatch(text)
	if match == nil || !referenceOffsetIsValid(match[8]) {
		return dateParts{}, false
	}
	number := func(value string) int {
		parsed, _ := strconv.Atoi(value)
		return parsed
	}
	milliseconds := match[7]
	for len(milliseconds) < 3 {
		milliseconds += "0"
	}
	return dateParts{
		year: number(match[1]), month: number(match[2]), day: number(match[3]),
		hours: number(match[4]), minutes: number(match[5]), seconds: number(match[6]),
		milliseconds: number(milliseconds),
	}, true
}

func TestScanISODateMatchesTheReferencePattern(t *testing.T) {
	for _, candidate := range dateCandidates() {
		wantParts, wantValid := referenceDate(candidate)
		gotParts, _, _, gotValid := scanISODate(candidate)
		if gotValid != wantValid {
			t.Errorf("%q: want valid %v, got %v", candidate, wantValid, gotValid)
			continue
		}
		if wantValid && gotParts != wantParts {
			t.Errorf("%q: want %+v, got %+v", candidate, wantParts, gotParts)
		}
	}
}

func TestScanISODateOffsets(t *testing.T) {
	cases := map[string]int{"2026-12-05T10:00Z": 0, "2026-12-05T10:00:00.5z": 0, "2026-12-05T10:00+07:00": 25200, "2026-12-05T10:00-0130": -5400}
	for text, want := range cases {
		_, got, hasOffset, valid := scanISODate(text)
		if !valid || !hasOffset || got != want {
			t.Errorf("%q: want offset %d, got %d (offset %v, valid %v)", text, want, got, hasOffset, valid)
		}
	}
}

func TestIsPlainNumberMatchesTheReferencePattern(t *testing.T) {
	candidates := []string{"0", "-0", "00", "01", "10", "-12", "1.5", "1.", ".5", "-", "", "0.0", "1e5", "+1", "12a", "1.2.3", "-0.25", "9876543210"}
	for _, candidate := range candidates {
		if got, want := isPlainNumber(candidate), referenceNumberPattern.MatchString(candidate); got != want {
			t.Errorf("%q: want %v, got %v", candidate, want, got)
		}
	}
}

var referenceTypedPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::\d{2}(?:\.\d{1,3})?)?(?:Z|[+-]\d{2}:?\d{2})?)?$`)

func FuzzISODate(f *testing.F) {
	for _, candidate := range dateCandidates() {
		f.Add(candidate)
	}
	for _, c := range zoneDateCases() {
		f.Add(c.text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		wantParts, wantValid := referenceDate(text)
		gotParts, _, _, gotValid := scanISODate(text)
		if gotValid != wantValid || (wantValid && gotParts != wantParts) {
			t.Fatalf("%q: scan %+v %v, reference %+v %v", text, gotParts, gotValid, wantParts, wantValid)
		}
		kind := isoDateKind([]byte(text))
		if (kind != "") != referenceTypedPattern.MatchString(text) {
			t.Fatalf("%q: kind %q, pattern %v", text, kind, referenceTypedPattern.MatchString(text))
		}
		if kind == TypeDate && len(text) != 10 {
			t.Fatalf("%q: a date without a time must have 10 bytes", text)
		}
		_, trimmedValid := referenceDate(jsTrim(text))
		serial, valid := parseDateText(text)
		if valid {
			milliseconds := (serial - excelEpochOffsetDays) * millisecondsPerDay
			if milliseconds < float64(firstSafeExcelDate)-1 || milliseconds > float64(lastExcelDate)+1 {
				t.Fatalf("%q: serial %v is outside the range of Excel", text, serial)
			}
			if !trimmedValid {
				t.Fatalf("%q: parsed, but the reference pattern does not match", text)
			}
		}
		if moment, readValid := parseISODate(text, time.UTC); readValid && !trimmedValid {
			t.Fatalf("%q: the reader gave %v, but the reference pattern does not match", text, moment)
		}
	})
}

func TestReaderRefusesATimeThatDoesNotExist(t *testing.T) {
	for _, clock := range []string{"24:00:01", "24:00:00.001", "24:01", "25:00", "99:00:00", "10:60:00", "10:00:60", "10:00:99.5"} {
		if moment, valid := parseISODate("2024-03-10T"+clock, time.UTC); valid {
			t.Errorf("%s: got %v", clock, moment)
		}
		if serial, valid := excelSerialFromISOText("2024-03-10T"+clock, false); valid {
			t.Errorf("%s: got the serial number %v", clock, serial)
		}
	}
	midnight, valid := excelSerialFromISOText("2024-12-31T24:00:00", false)
	if nextDay, _ := excelSerialFromISOText("2025-01-01", false); !valid || midnight != nextDay {
		t.Errorf("24:00:00: got %v, %v", midnight, valid)
	}
	accepted := map[string]time.Time{
		"2024-03-10T23:59:59.999": time.Date(2024, 3, 10, 23, 59, 59, 999000000, time.UTC),
		"2024-12-31T24:00:00":     time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	for text, expected := range accepted {
		if moment, valid := parseISODate(text, time.UTC); !valid || !moment.Equal(expected) {
			t.Errorf("%s: got %v, %v", text, moment, valid)
		}
	}
}
