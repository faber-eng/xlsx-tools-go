package xlsx

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxFormatsPerSheet    = 1000
	maxFormatsPerWorkbook = 10000
	maxFormatRanges       = 64
	maxFormatFormula      = 8192
	maxFormatText         = 255
	maxFormatSheetText    = 1048576
	formatNumberLimit     = 1e308
	smallestNormalNumber  = 2.2250738585072014e-308
	maxRangeInMessage     = 64
	quotedOperators       = `"lessThan", "lessThanOrEqual", "equal", "notEqual", "greaterThanOrEqual", "greaterThan", "between", "notBetween"`
	quotedStyleSettings   = `"color", "backgroundColor", "fontWeight", "italic", "underline", "strike"`
)

var (
	formatRangePattern = regexp.MustCompile(`^([A-Za-z]{1,3})([1-9][0-9]{0,6}):([A-Za-z]{1,3})([1-9][0-9]{0,6})?$`)
	formatColorPattern = regexp.MustCompile(`(?i)^#?([0-9a-f]{3}|[0-9a-f]{6}|[0-9a-f]{8})$`)
)

type plannedRange struct {
	firstRow  int
	lastRow   int
	start     string
	endColumn string
}

type plannedPoint struct {
	kind  string
	value string
	color string
}

type plannedFormat struct {
	kind       string
	ranges     []plannedRange
	dxf        string
	operator   ConditionalOperator
	stopIfTrue bool
	formulas   []string
	points     []plannedPoint
}

type formatPlan struct {
	formats []plannedFormat
	counted bool
}

type formatContext struct {
	number     int
	location   *time.Location
	sheet      string
	textLength int
}

func (c *formatContext) fail(message string, values ...any) error {
	return fmt.Errorf("xlsx: Conditional format %d"+message, append([]any{c.number}, values...)...)
}

func (c *formatContext) addText(length int) error {
	c.textLength += length
	if c.textLength > maxFormatSheetText {
		return c.fail(": %s has more than %d characters in the formulas and texts of its conditional formats", c.sheet, maxFormatSheetText)
	}
	return nil
}

func planConditionalFormats(formats []ConditionalFormat, location *time.Location, sheet string) (*formatPlan, error) {
	if len(formats) == 0 {
		return nil, nil
	}
	if len(formats) > maxFormatsPerSheet {
		return nil, fmt.Errorf("xlsx: A sheet can have %d conditional formats at most.", maxFormatsPerSheet)
	}
	context := formatContext{location: location, sheet: sheet}
	plan := &formatPlan{formats: make([]plannedFormat, len(formats))}
	for index := range formats {
		context.number = index + 1
		planned, err := context.plan(&formats[index])
		if err != nil {
			return nil, err
		}
		plan.formats[index] = planned
	}
	return plan, nil
}

func (c *formatContext) plan(format *ConditionalFormat) (plannedFormat, error) {
	switch format.kind {
	case formatCellValue:
		return c.planCellValue(format)
	case formatColorScale:
		return c.planColorScale(format)
	case formatDataBar:
		return c.planDataBar(format)
	}
	return plannedFormat{}, c.fail(`: type must be one of "cellValue", "colorScale", "dataBar"`)
}

func (c *formatContext) refuseCellSettings(format *ConditionalFormat, settings string) error {
	given := ""
	switch {
	case format.style != nil:
		given = "style"
	case format.stopIfTrue:
		given = "stopIfTrue"
	default:
		return nil
	}
	return c.fail(`: a "%s" rule has no setting "%s". It has %s.`, format.kind, given, settings)
}

func (c *formatContext) planCellValue(format *ConditionalFormat) (plannedFormat, error) {
	planned := plannedFormat{kind: formatCellValue, stopIfTrue: format.stopIfTrue}
	operators := [...]ConditionalOperator{OperatorLessThan, OperatorLessThanOrEqual, OperatorEqual, OperatorNotEqual,
		OperatorGreaterThanOrEqual, OperatorGreaterThan, OperatorBetween, OperatorNotBetween}
	found := slices.Index(operators[:], format.operator)
	if found < 0 {
		return planned, c.fail(": operator must be one of %s", quotedOperators)
	}
	planned.operator = operators[found]
	var err error
	if planned.ranges, err = c.planRanges(format.ranges); err != nil {
		return planned, err
	}
	wanted := 1
	if planned.operator == OperatorBetween || planned.operator == OperatorNotBetween {
		wanted = 2
	}
	for index := range wanted {
		subject := "value"
		if index > 0 {
			subject = "value2"
		}
		var value Value
		if index < len(format.values) {
			value = format.values[index]
		}
		formula, err := c.operand(value, subject)
		if err != nil {
			return planned, err
		}
		planned.formulas = append(planned.formulas, formula)
	}
	if len(format.values) > wanted {
		if wanted == 2 {
			return planned, c.fail(`: "between" and "notBetween" have 2 values`)
		}
		return planned, c.fail(`: only "between" and "notBetween" have value2`)
	}
	planned.dxf, err = c.dxf(format.style)
	return planned, err
}

func (c *formatContext) planColorScale(format *ConditionalFormat) (plannedFormat, error) {
	planned := plannedFormat{kind: formatColorScale}
	if err := c.refuseCellSettings(format, `"type", "range", "min", "mid", "max"`); err != nil {
		return planned, err
	}
	var err error
	if planned.ranges, err = c.planRanges(format.ranges); err != nil {
		return planned, err
	}
	if len(format.points) < 2 || len(format.points) > 3 {
		return planned, c.fail(": a color scale has 2 or 3 points")
	}
	names := []string{pointMinimum, pointMiddle, pointMaximum}
	if len(format.points) == 2 {
		names = []string{pointMinimum, pointMaximum}
	}
	for index, name := range names {
		point, err := c.point(&format.points[index], name)
		if err != nil {
			return planned, err
		}
		planned.points = append(planned.points, point)
	}
	return planned, nil
}

func (c *formatContext) planDataBar(format *ConditionalFormat) (plannedFormat, error) {
	planned := plannedFormat{kind: formatDataBar}
	if err := c.refuseCellSettings(format, `"type", "range", "color"`); err != nil {
		return planned, err
	}
	var err error
	if planned.ranges, err = c.planRanges(format.ranges); err != nil {
		return planned, err
	}
	color, err := c.color(format.color, "color")
	planned.points = []plannedPoint{{kind: pointMinimum, color: color}, {kind: pointMaximum}}
	return planned, err
}

func (c *formatContext) planRanges(ranges []string) ([]plannedRange, error) {
	if len(ranges) == 0 || len(ranges) > maxFormatRanges {
		return nil, c.fail(": range must have 1 to %d ranges", maxFormatRanges)
	}
	planned := make([]plannedRange, len(ranges))
	for index, text := range ranges {
		parsed, ok := parseFormatRange(text)
		if !ok {
			return nil, c.fail(`: the range "%s" is not valid. Use a range such as "C2:E50", or "C2:C" for all rows from C2.`, truncateUTF16(text, maxRangeInMessage))
		}
		planned[index] = parsed
	}
	return planned, nil
}

func parseFormatRange(text string) (plannedRange, bool) {
	match := formatRangePattern.FindStringSubmatch(text)
	if match == nil {
		return plannedRange{}, false
	}
	firstColumn, endColumn := columnNumberOf(match[1]), columnNumberOf(match[3])
	firstRow, _ := strconv.Atoi(match[2])
	lastRow, _ := strconv.Atoi(match[4])
	bottom := lastRow
	if match[4] == "" {
		bottom = MaxRows
	}
	if firstColumn > endColumn || endColumn >= maxColumns || firstRow > bottom || bottom > MaxRows {
		return plannedRange{}, false
	}
	start := string(appendCellReference(nil, firstRow-1, firstColumn))
	return plannedRange{firstRow: firstRow, lastRow: lastRow, start: start, endColumn: string(appendColumnName(nil, endColumn))}, true
}

func columnNumberOf(letters string) int {
	column := 0
	for index := 0; index < len(letters); index++ {
		column = column*26 + int(letters[index]|0x20) - 'a' + 1
	}
	return column - 1
}

func (c *formatContext) formula(value Value, subject string) (string, error) {
	given := value.detail.formula
	if given.Result.kind != ValueEmpty {
		return "", c.fail(`: %s has no setting "result". It has "formula".`, subject)
	}
	if given.Array != "" {
		return "", c.fail(`: %s has no setting "array". It has "formula".`, subject)
	}
	formula := formulaText(given.Formula)
	length := utf16Length(formula)
	if length > maxFormatFormula {
		return "", c.fail(": %s.formula has more than %d characters", subject, maxFormatFormula)
	}
	if jsTrim(escapeXML(formula)) == "" {
		return "", c.fail(": %s.formula is empty", subject)
	}
	return strings.Clone(formula), c.addText(length)
}

func (c *formatContext) numberText(value Value, subject string) (string, float64, error) {
	number := value.number
	switch value.kind {
	case ValueDate:
		serial, valid := dateToSerial(value.moment, c.location)
		if !valid {
			return "", 0, c.fail(": %s must be a date from 1900-03-01 to 9999-12-31", subject)
		}
		number = serial
	case ValueNumber:
	default:
		return "", 0, c.fail(": %s must be a finite number", subject)
	}
	if math.IsNaN(number) || math.IsInf(number, 0) {
		return "", 0, c.fail(": %s must be a finite number", subject)
	}
	return jsNumberText(number), number, nil
}

func (c *formatContext) operand(value Value, subject string) (string, error) {
	switch value.kind {
	case ValueNumber, ValueDate:
		text, number, err := c.numberText(value, subject)
		if err != nil {
			return "", err
		}
		size := math.Abs(number)
		if size >= formatNumberLimit || (size > 0 && size < smallestNormalNumber) {
			return "", c.fail(": %s is outside the number range of Excel. Use 0, or a size from %s to less than 1e308.", subject, jsNumberText(smallestNormalNumber))
		}
		return text, nil
	case ValueBoolean:
		return strings.ToUpper(strconv.FormatBool(value.flag)), nil
	case ValueText:
		if value.isExactInteger() {
			return "", c.fail(": %s is a whole number past 2^53, and Excel cannot compare all its digits. Use Number for the nearest number, or Text", subject)
		}
		length := utf16Length(value.text)
		if length > maxFormatText {
			return "", c.fail(": the text of %s has more than %d characters", subject, maxFormatText)
		}
		return string(appendQuoted(nil, value.text)), c.addText(length)
	case ValueFormula:
		return c.formula(value, subject)
	}
	return "", c.fail(": %s must be a number, a text, a boolean, a Date or { formula }", subject)
}

func (c *formatContext) color(color, subject string) (string, error) {
	if !formatColorPattern.MatchString(jsTrim(color)) {
		return "", c.fail(`: %s must be a hex color such as "#ff0000"`, subject)
	}
	return strings.Clone(toARGB(color)), nil
}

func (c *formatContext) flag(value uint8, setting, element, off string) (string, error) {
	switch value {
	case 0:
		return "", nil
	case 1:
		return "<" + element + "/>", nil
	case 2:
		return "<" + element + ` val="` + off + `"/>`, nil
	}
	return "", c.fail(": style.%s must be true or false", setting)
}

func (c *formatContext) dxf(style *ConditionalStyle) (string, error) {
	if style == nil {
		return "", c.fail(": style must be an object with one of %s", quotedStyleSettings)
	}
	font := ""
	switch style.FontWeight {
	case "":
	case "bold":
		font = "<b/>"
	case "normal":
		font = `<b val="0"/>`
	default:
		return "", c.fail(`: style.fontWeight must be "normal" or "bold"`)
	}
	italic, italicErr := c.flag(uint8(style.Italic), "italic", "i", "0")
	strike, strikeErr := c.flag(uint8(style.Strike), "strike", "strike", "0")
	underline, underlineErr := c.flag(uint8(style.Underline), "underline", "u", "none")
	if err := errors.Join(italicErr, strikeErr, underlineErr); err != nil {
		return "", err
	}
	font += italic + strike + underline
	if style.Color != "" {
		color, err := c.color(style.Color, "style.color")
		if err != nil {
			return "", err
		}
		font += `<color rgb="` + color + `"/>`
	}
	fill := ""
	if style.BackgroundColor != "" {
		color, err := c.color(style.BackgroundColor, "style.backgroundColor")
		if err != nil {
			return "", err
		}
		fill = `<fill><patternFill><bgColor rgb="` + color + `"/></patternFill></fill>`
	}
	if font == "" && fill == "" {
		return "", c.fail(": style needs one of %s", quotedStyleSettings)
	}
	if font != "" {
		font = "<font>" + font + "</font>"
	}
	return "<dxf>" + font + fill + "</dxf>", nil
}

func (c *formatContext) point(given *ScalePoint, name string) (plannedPoint, error) {
	allowed := []string{pointNumber, pointPercent, pointPercentile, pointFormula}
	kind := given.kind
	if name != pointMiddle {
		allowed = append(allowed, name)
		if kind == "" {
			kind = name
		}
	}
	found := slices.Index(allowed, kind)
	if found < 0 {
		return plannedPoint{}, c.fail(`: %s.type must be one of "%s"`, name, strings.Join(allowed, `", "`))
	}
	point := plannedPoint{kind: allowed[found]}
	var err error
	if point.color, err = c.color(given.color, name+".color"); err != nil {
		return point, err
	}
	subject := name + ".value"
	switch point.kind {
	case pointMinimum, pointMaximum:
		return point, nil
	case pointFormula:
		point.value, err = c.formula(given.value, subject)
		return point, err
	case pointPercentile:
		if number := given.value.number; !(number >= 0 && number <= 100) {
			return point, c.fail(": %s must be a number from 0 to 100", subject)
		}
	}
	point.value, _, err = c.numberText(given.value, subject)
	return point, err
}
