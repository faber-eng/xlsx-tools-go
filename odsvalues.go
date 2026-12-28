package xlsx

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	maxODSRepeat             = math.MaxInt32
	epochDayOf18991230       = -25569
	epochDayOf18991231       = -25568
	epochDayOf19000101       = -25567
	maxODSDurationDayDigits  = 7
	maxODSDurationPartDigits = 9
)

var odsDurationPattern = regexp.MustCompile(`^(-)?P(?:([0-9]+)D)?(?:T(?:([0-9]+)H)?(?:([0-9]+)M)?(?:([0-9]+)(?:[.,]([0-9]+))?S)?)?$`)

func trimXMLSpaces(text string) string {
	start, end := 0, len(text)
	for start < end && isXMLSpace(text[start]) {
		start++
	}
	for end > start && isXMLSpace(text[end-1]) {
		end--
	}
	return text[start:end]
}

func odsUnsigned(text string) (int, bool) {
	digits := strings.TrimPrefix(trimXMLSpaces(text), "+")
	if digits == "" {
		return 0, false
	}
	value := int64(0)
	for index := 0; index < len(digits); index++ {
		if !isDigit(digits[index]) {
			return 0, false
		}
		value = min(value*10+int64(digits[index]-'0'), maxODSRepeat)
	}
	return int(value), true
}

func odsRepeat(text string) int {
	if value, valid := odsUnsigned(text); valid && value > 0 {
		return value
	}
	return 1
}

func odsSpaceCount(text string) int {
	if value, valid := odsUnsigned(text); valid {
		return value
	}
	return 1
}

func parseODSNumber(text string) (float64, bool) {
	trimmed := trimXMLSpaces(text)
	if !isDecimalLiteral([]byte(trimmed)) {
		return 0, false
	}
	number, err := strconv.ParseFloat(trimmed, 64)
	if err != nil && !isRangeError(err) {
		return 0, false
	}
	return number, true
}

func previewOfUTF16(text string, limit int) string {
	units := 0
	for index, code := range text {
		size := utf16.RuneLen(code)
		if units+size > limit {
			if units < limit {
				return text[:index] + string(utf8.RuneError) + "..."
			}
			return text[:index] + "..."
		}
		units += size
	}
	return text
}

func odsNumber(text string, column, row int) (float64, error) {
	number, valid := parseODSNumber(text)
	if !valid || math.IsInf(number, 0) {
		reference := string(appendCellReference(nil, row-1, column))
		return 0, readError(CodeBadValue, fmt.Sprintf("Cell %s is not valid: \"%s\" is not a number", reference, previewOfUTF16(text, maxNumberPreview)))
	}
	if number == 0 {
		return 0, nil
	}
	return number, nil
}

func odsBoolean(text string) bool {
	normalized := strings.ToLower(trimXMLSpaces(text))
	return normalized == "true" || normalized == "1"
}

func isODSOldError(officeValue, firstParagraph string) bool {
	if officeValue != "" {
		if number, valid := parseODSNumber(officeValue); !valid || number != 0 {
			return false
		}
	}
	switch firstParagraph {
	case "#NULL!", "#DIV/0!", "#VALUE!", "#REF!", "#NAME?", "#NUM!", "#N/A":
		return true
	}
	return strings.HasPrefix(firstParagraph, "Err:")
}

func odsFractionMilliseconds(digits string) int64 {
	milliseconds := int64(0)
	for index := range 3 {
		milliseconds *= 10
		if index < len(digits) {
			milliseconds += int64(digits[index] - '0')
		}
	}
	if len(digits) > 3 && digits[3] >= '5' {
		milliseconds++
	}
	return milliseconds
}

type odsDateParts struct {
	dateParts
	fraction      string
	offsetMinutes int
}

func scanODSClock(scanner *textScanner, parts *odsDateParts) bool {
	var valid [3]bool
	parts.hours, valid[0] = scanner.fixedNumber(2)
	valid[1] = scanner.accept(":")
	parts.minutes, valid[2] = scanner.fixedNumber(2)
	if valid != [3]bool{true, true, true} {
		return false
	}
	if !scanner.accept(":") {
		return true
	}
	var secondsValid bool
	if parts.seconds, secondsValid = scanner.fixedNumber(2); !secondsValid {
		return false
	}
	if !scanner.accept(".") {
		return true
	}
	start := scanner.position
	for isDigit(scanner.peek()) {
		scanner.position++
	}
	parts.fraction = scanner.text[start:scanner.position]
	return parts.fraction != ""
}

func scanODSOffset(scanner *textScanner, parts *odsDateParts) bool {
	if scanner.done() {
		return true
	}
	if scanner.accept("Z") {
		return scanner.done()
	}
	sign := scanner.peek()
	if !scanner.accept("+-") {
		return false
	}
	hours, hoursValid := scanner.fixedNumber(2)
	scanner.accept(":")
	minutes, minutesValid := scanner.fixedNumber(2)
	if !hoursValid || !minutesValid || hours > 23 || minutes > 59 {
		return false
	}
	parts.offsetMinutes = hours*60 + minutes
	if sign == '-' {
		parts.offsetMinutes = -parts.offsetMinutes
	}
	return scanner.done()
}

func scanODSDate(text string) (odsDateParts, bool) {
	var parts odsDateParts
	scanner := textScanner{text: text}
	if !scanner.date(&parts.dateParts) {
		return parts, false
	}
	if scanner.accept("T") && !scanODSClock(&scanner, &parts) {
		return parts, false
	}
	return parts, scanODSOffset(&scanner, &parts)
}

func odsDateMilliseconds(text string) (int64, bool) {
	parts, valid := scanODSDate(trimXMLSpaces(text))
	if !valid || parts.year < 1 || parts.minutes > 59 || parts.seconds > 59 {
		return 0, false
	}
	endOfDay := parts.hours == 24 && parts.minutes == 0 && parts.seconds == 0 && strings.Trim(parts.fraction, "0") == ""
	if parts.hours > 23 && !endOfDay {
		return 0, false
	}
	day := time.Date(parts.year, time.Month(parts.month), parts.day, 0, 0, 0, 0, time.UTC)
	if int(day.Month()) != parts.month || day.Day() != parts.day {
		return 0, false
	}
	clock := int64(parts.hours)*3600000 + int64(parts.minutes)*60000 + int64(parts.seconds)*1000 + odsFractionMilliseconds(parts.fraction)
	return day.UnixMilli() + clock - int64(parts.offsetMinutes)*60000, true
}

func odsDate(text string, typing textTyping) Value {
	milliseconds, valid := odsDateMilliseconds(text)
	if !valid {
		return Text(text)
	}
	if typing.dates && milliseconds >= firstMillisecondAfterExcel {
		return Text(text)
	}
	if typing.dates {
		return Date(fromUTCParts(time.UnixMilli(milliseconds).UTC(), typing.location))
	}
	epochDay := milliseconds / millisecondsPerDay
	if milliseconds%millisecondsPerDay < 0 {
		epochDay--
	}
	partOfDay := float64(milliseconds-epochDay*millisecondsPerDay) / millisecondsPerDay
	if epochDay == epochDayOf18991230 || epochDay == epochDayOf18991231 {
		return Number(partOfDay)
	}
	if epochDay < epochDayOf19000101 {
		return Text(text)
	}
	days := epochDay - epochDayOf18991231
	if days >= 60 {
		days++
	}
	return Number(float64(days) + partOfDay)
}

func odsDurationMilliseconds(text string) (int64, bool) {
	match := odsDurationPattern.FindStringSubmatch(trimXMLSpaces(text))
	if match == nil {
		return 0, false
	}
	scales := [4]int64{millisecondsPerDay, 3600000, 60000, 1000}
	total := int64(0)
	found := false
	for index, digits := range match[2:6] {
		if digits == "" {
			continue
		}
		limit := maxODSDurationPartDigits
		if index == 0 {
			limit = maxODSDurationDayDigits
		}
		if len(digits) > limit {
			return 0, false
		}
		number, err := strconv.ParseInt(digits, 10, 64)
		if err != nil {
			return 0, false
		}
		total += number * scales[index]
		found = true
	}
	if !found {
		return 0, false
	}
	total += odsFractionMilliseconds(match[6])
	if match[1] != "" {
		total = -total
	}
	return total, true
}

func odsDuration(text string, typing textTyping) Value {
	milliseconds, valid := odsDurationMilliseconds(text)
	if !valid {
		return Text(text)
	}
	serial := float64(milliseconds) / millisecondsPerDay
	if typing.dates {
		if moment, inRange := serialToDate(serial, false, typing.location); inRange {
			return Date(moment)
		}
	}
	return Number(serial)
}
