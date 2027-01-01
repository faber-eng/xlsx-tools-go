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
	lastExcelDate        = time.Date(9999, time.December, 31, 23, 59, 59, 999000000, time.UTC).UnixMilli()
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
	flag   bool
	text   string
	number float64
	style  Style

	formula     string
	array       *arrayFormula
	listFormula string
	listLastRow int
	extra       *cellExtra
	spanned     bool
	image       *placedImage
}

type cellExtra struct {
	runs    []textRun
	comment *resolvedNote
}

var omittedCellExtra = &cellExtra{}

type arrayFormula struct {
	rangeText   string
	errorResult bool
}

func (c *gridCell) isBlank() bool {
	return c.kind == kindEmpty && c.style == (Style{}) && c.formula == "" && c.image == nil && c.extra == nil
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

func serialFromParts(parts dateParts, offsetSeconds int) (float64, bool) {
	if parts.hours > 23 || parts.minutes > 59 || parts.seconds > 59 {
		return 0, false
	}
	moment := time.Date(parts.year, time.Month(parts.month), parts.day,
		parts.hours, parts.minutes, parts.seconds, parts.milliseconds*int(time.Millisecond), time.UTC)
	partsAreValid := moment.Year() == parts.year && int(moment.Month()) == parts.month && moment.Day() == parts.day
	milliseconds := moment.UnixMilli() - int64(offsetSeconds)*1000
	if !partsAreValid || milliseconds < firstSafeExcelDate || milliseconds > lastExcelDate {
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
	}, 0)
}

func parseDateText(text string) (float64, bool) {
	parts, offset, _, valid := scanISODate(jsTrim(text))
	if !valid {
		return 0, false
	}
	return serialFromParts(parts, offset)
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

func (c *gridCell) setStyle(style *Style, numberFormat string) {
	c.style = *style
	if numberFormat != "" && style.NumberFormat == "" {
		c.style.NumberFormat = numberFormat
	}
}

func (c *gridCell) setText(text string, style *Style) {
	c.style = *style
	if text != "" {
		c.kind = kindText
		c.text = text
	}
}

func (c *gridCell) setNumber(number float64, style *Style, numberFormat string) {
	c.kind = kindNumber
	c.number = number
	c.setStyle(style, numberFormat)
}

func (c *gridCell) setBoolean(flag bool, style *Style, numberFormat string) {
	c.kind = kindBoolean
	c.flag = flag
	c.setStyle(style, numberFormat)
}

func (c *gridCell) setDate(serial float64, style *Style, cellType CellType, columnNumberFormat string) {
	showsTime := cellType == TypeDateTime || (cellType != TypeDate && math.Mod(serial, 1) != 0)
	format := columnNumberFormat
	if format == "" && showsTime {
		format = defaultDateTimeFormat
	}
	if format == "" {
		format = defaultDateFormat
	}
	c.setNumber(serial, style, format)
}

func unstorableDateText(moment time.Time, location *time.Location) string {
	if moment.IsZero() {
		return ""
	}
	return string(appendDateText(nil, moment, location))
}

func fillGridCell(dst *gridCell, value *Value, style *Style, cellType CellType, column columnFormat, options typingOptions) {
	effectiveType := cellType
	if effectiveType == "" {
		effectiveType = column.cellType
	}

	switch value.kind {
	case ValueDate:
		serial, valid := dateToSerial(value.moment, options.location)
		if !valid {
			dst.setText(unstorableDateText(value.moment, options.location), style)
			return
		}
		dst.setDate(serial, style, effectiveType, column.numberFormat)
	case ValueBoolean:
		if effectiveType == TypeText {
			dst.setText(strconv.FormatBool(value.flag), style)
			return
		}
		dst.setBoolean(value.flag, style, column.numberFormat)
	case ValueNumber:
		if effectiveType == TypeText {
			dst.setText(jsNumberText(value.number), style)
			return
		}
		dst.setNumber(value.number, style, column.numberFormat)
	case ValueText:
		fillTextCell(dst, value.text, style, effectiveType, column, options)
	default:
		dst.setStyle(style, column.numberFormat)
	}
}

func fillTextCell(dst *gridCell, text string, style *Style, effectiveType CellType, column columnFormat, options typingOptions) {
	if text == "" {
		dst.setStyle(style, column.numberFormat)
		return
	}
	switch effectiveType {
	case TypeNumber:
		number, valid := parseNumberText(text)
		if !valid {
			dst.setText(text, style)
			return
		}
		dst.setNumber(number, style, column.numberFormat)
		return
	case TypeDate, TypeDateTime:
		serial, valid := parseDateText(text)
		if !valid {
			dst.setText(text, style)
			return
		}
		dst.setDate(serial, style, effectiveType, column.numberFormat)
		return
	case TypeBoolean:
		flag, valid := parseBooleanText(text)
		if !valid {
			dst.setText(text, style)
			return
		}
		dst.setBoolean(flag, style, "")
		return
	case TypeText:
		dst.setText(text, style)
		return
	}

	if options.detectNumbers && digitCount(text) <= maxDetectedDigits {
		if number, valid := parsePlainNumber(text); valid {
			dst.setNumber(number, style, column.numberFormat)
			return
		}
	}
	dst.setText(text, style)
}
