package xlsx

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type CellType string

const (
	TypeText     CellType = "text"
	TypeNumber   CellType = "number"
	TypeDate     CellType = "date"
	TypeDateTime CellType = "datetime"
	TypeBoolean  CellType = "boolean"
)

const (
	defaultDateFormat     = "yyyy-mm-dd"
	defaultDateTimeFormat = "yyyy-mm-dd hh:mm:ss"
	millisecondsPerDay    = 86400000
	excelEpochOffsetDays  = 25569
	maxExactDigits        = 15
	maxDetectedDigits     = 11
)

var (
	firstSafeExcelDate   = time.Date(1900, time.March, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	groupedNumberPattern = regexp.MustCompile(`^-?[1-9]\d{0,2}(,\d{3})+(\.\d+)?$`)
)

func parseCellType(text string) (CellType, bool) {
	switch CellType(strings.ToLower(jsTrim(text))) {
	case TypeText:
		return TypeText, true
	case TypeNumber:
		return TypeNumber, true
	case TypeDate:
		return TypeDate, true
	case TypeDateTime:
		return TypeDateTime, true
	case TypeBoolean:
		return TypeBoolean, true
	}
	return "", false
}

type typingOptions struct {
	detectNumbers bool
	location      *time.Location
}

type columnFormat struct {
	cellType     CellType
	numberFormat string
}

type cellKind uint8

const (
	kindEmpty cellKind = iota
	kindText
	kindNumber
	kindBoolean
)

type gridCell struct {
	kind   cellKind
	text   string
	number float64
	flag   bool
	style  Style

	formula     string
	array       *arrayFormula
	listFormula string
	listLastRow int
	omitted     bool
	image       *placedImage
}

type arrayFormula struct {
	rangeText   string
	errorResult bool
}

func emptyCell(style Style) gridCell {
	return gridCell{kind: kindEmpty, style: style}
}

func textCell(text string, style Style) gridCell {
	if text == "" {
		return emptyCell(style)
	}
	return gridCell{kind: kindText, text: text, style: style}
}

func numberCell(number float64, style Style) gridCell {
	return gridCell{kind: kindNumber, number: number, style: style}
}

func booleanCell(flag bool, style Style) gridCell {
	return gridCell{kind: kindBoolean, flag: flag, style: style}
}

func digitCount(text string) int {
	digits := 0
	for index := 0; index < len(text); index++ {
		if text[index] >= '0' && text[index] <= '9' {
			digits++
		}
	}
	return digits
}

func parsePlainNumber(text string) (float64, bool) {
	if !isPlainNumber(text) || digitCount(text) > maxExactDigits {
		return 0, false
	}
	value, err := strconv.ParseFloat(text, 64)
	return value, err == nil
}

func parseNumberText(text string) (float64, bool) {
	trimmed := jsTrim(text)
	if strings.IndexByte(trimmed, ',') >= 0 && groupedNumberPattern.MatchString(trimmed) {
		return parsePlainNumber(strings.ReplaceAll(trimmed, ",", ""))
	}
	return parsePlainNumber(trimmed)
}

type dateParts struct {
	year, month, day                      int
	hours, minutes, seconds, milliseconds int
}

func serialFromParts(parts dateParts) (float64, bool) {
	if parts.hours > 23 || parts.minutes > 59 || parts.seconds > 59 {
		return 0, false
	}
	moment := time.Date(parts.year, time.Month(parts.month), parts.day,
		parts.hours, parts.minutes, parts.seconds, parts.milliseconds*int(time.Millisecond), time.UTC)
	partsAreValid := moment.Year() == parts.year && int(moment.Month()) == parts.month && moment.Day() == parts.day
	milliseconds := moment.UnixMilli()
	if !partsAreValid || milliseconds < firstSafeExcelDate {
		return 0, false
	}
	return float64(milliseconds)/millisecondsPerDay + excelEpochOffsetDays, true
}

func dateToSerial(moment time.Time, location *time.Location) (float64, bool) {
	local := moment.In(location)
	return serialFromParts(dateParts{
		year: local.Year(), month: int(local.Month()), day: local.Day(),
		hours: local.Hour(), minutes: local.Minute(), seconds: local.Second(),
		milliseconds: local.Nanosecond() / int(time.Millisecond),
	})
}

func parseDateText(text string, location *time.Location) (float64, bool) {
	parts, offset, hasOffset, valid := scanISODate(jsTrim(text))
	if !valid {
		return 0, false
	}
	if !hasOffset {
		return serialFromParts(parts)
	}
	if _, valid := serialFromParts(parts); !valid {
		return 0, false
	}
	zone := time.FixedZone("", offset)
	moment := time.Date(parts.year, time.Month(parts.month), parts.day,
		parts.hours, parts.minutes, parts.seconds, parts.milliseconds*int(time.Millisecond), zone)
	return dateToSerial(moment, location)
}

func parseBooleanText(text string) (value bool, ok bool) {
	switch strings.ToLower(jsTrim(text)) {
	case "true", "yes", "1":
		return true, true
	case "false", "no", "0":
		return false, true
	}
	return false, false
}

func withNumberFormat(style Style, numberFormat string) Style {
	if numberFormat == "" || style.NumberFormat != "" {
		return style
	}
	style.NumberFormat = numberFormat
	return style
}

func dateCell(serial float64, style Style, cellType CellType, columnNumberFormat string) gridCell {
	showsTime := cellType == TypeDateTime || (cellType != TypeDate && math.Mod(serial, 1) != 0)
	format := columnNumberFormat
	if format == "" && showsTime {
		format = defaultDateTimeFormat
	}
	if format == "" {
		format = defaultDateFormat
	}
	return numberCell(serial, withNumberFormat(style, format))
}

func toGridCell(value Value, style Style, cellType CellType, column columnFormat, options typingOptions) gridCell {
	effectiveType := cellType
	if effectiveType == "" {
		effectiveType = column.cellType
	}

	switch value.kind {
	case ValueDate:
		serial, valid := dateToSerial(value.moment, options.location)
		if !valid {
			return emptyCell(style)
		}
		return dateCell(serial, style, effectiveType, column.numberFormat)
	case ValueBoolean:
		if effectiveType == TypeText {
			return textCell(strconv.FormatBool(value.flag), style)
		}
		return booleanCell(value.flag, withNumberFormat(style, column.numberFormat))
	case ValueNumber:
		if effectiveType == TypeText {
			return textCell(jsNumberText(value.number), style)
		}
		return numberCell(value.number, withNumberFormat(style, column.numberFormat))
	case ValueText:
		return textToGridCell(value.text, style, effectiveType, column, options)
	}
	return emptyCell(withNumberFormat(style, column.numberFormat))
}

func textToGridCell(text string, style Style, effectiveType CellType, column columnFormat, options typingOptions) gridCell {
	if text == "" {
		return emptyCell(withNumberFormat(style, column.numberFormat))
	}
	switch effectiveType {
	case TypeNumber:
		number, valid := parseNumberText(text)
		if !valid {
			return textCell(text, style)
		}
		return numberCell(number, withNumberFormat(style, column.numberFormat))
	case TypeDate, TypeDateTime:
		serial, valid := parseDateText(text, options.location)
		if !valid {
			return textCell(text, style)
		}
		return dateCell(serial, style, effectiveType, column.numberFormat)
	case TypeBoolean:
		flag, valid := parseBooleanText(text)
		if !valid {
			return textCell(text, style)
		}
		return booleanCell(flag, style)
	case TypeText:
		return textCell(text, style)
	}

	if options.detectNumbers && digitCount(text) <= maxDetectedDigits {
		if number, valid := parsePlainNumber(text); valid {
			return numberCell(number, withNumberFormat(style, column.numberFormat))
		}
	}
	return textCell(text, style)
}
