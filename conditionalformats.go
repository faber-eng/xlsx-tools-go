package xlsx

import (
	"slices"
	"time"
)

type ConditionalOperator string

const (
	OperatorLessThan           ConditionalOperator = "lessThan"
	OperatorLessThanOrEqual    ConditionalOperator = "lessThanOrEqual"
	OperatorEqual              ConditionalOperator = "equal"
	OperatorNotEqual           ConditionalOperator = "notEqual"
	OperatorGreaterThanOrEqual ConditionalOperator = "greaterThanOrEqual"
	OperatorGreaterThan        ConditionalOperator = "greaterThan"
	OperatorBetween            ConditionalOperator = "between"
	OperatorNotBetween         ConditionalOperator = "notBetween"
)

type Italic uint8

const (
	ItalicDefault Italic = iota
	ItalicOn
	ItalicOff
)

type Strike uint8

const (
	StrikeDefault Strike = iota
	StrikeOn
	StrikeOff
)

type ConditionalStyle struct {
	Color           string
	BackgroundColor string
	FontWeight      string
	Italic          Italic
	Underline       Underline
	Strike          Strike
}

const (
	formatCellValue  = "cellValue"
	formatColorScale = "colorScale"
	formatDataBar    = "dataBar"
)

type ConditionalFormat struct {
	kind       string
	ranges     []string
	operator   ConditionalOperator
	values     []Value
	style      *ConditionalStyle
	stopIfTrue bool
	points     []ScalePoint
	color      string
}

func CellValueFormat(rangeText string, operator ConditionalOperator, values ...Value) ConditionalFormat {
	return ConditionalFormat{kind: formatCellValue, ranges: []string{rangeText}, operator: operator, values: slices.Clone(values)}
}

func ColorScaleFormat(rangeText string, points ...ScalePoint) ConditionalFormat {
	return ConditionalFormat{kind: formatColorScale, ranges: []string{rangeText}, points: slices.Clone(points)}
}

func DataBarFormat(rangeText, color string) ConditionalFormat {
	return ConditionalFormat{kind: formatDataBar, ranges: []string{rangeText}, color: color}
}

func (f ConditionalFormat) WithMoreRanges(ranges ...string) ConditionalFormat {
	f.ranges = append(slices.Clip(f.ranges), ranges...)
	return f
}

func (f ConditionalFormat) WithStyle(style ConditionalStyle) ConditionalFormat {
	f.style = &style
	return f
}

func (f ConditionalFormat) WithStopIfTrue() ConditionalFormat {
	f.stopIfTrue = true
	return f
}

const (
	pointNumber     = "num"
	pointPercent    = "percent"
	pointPercentile = "percentile"
	pointFormula    = "formula"
	pointMinimum    = "min"
	pointMiddle     = "mid"
	pointMaximum    = "max"
)

type ScalePoint struct {
	kind  string
	value Value
	color string
}

func ScaleMin(color string) ScalePoint {
	return ScalePoint{kind: pointMinimum, color: color}
}

func ScaleMax(color string) ScalePoint {
	return ScalePoint{kind: pointMaximum, color: color}
}

func ScaleNumber(number float64, color string) ScalePoint {
	return ScalePoint{kind: pointNumber, value: Number(number), color: color}
}

func ScaleDate(moment time.Time, color string) ScalePoint {
	return ScalePoint{kind: pointNumber, value: Date(moment), color: color}
}

func ScalePercent(percent float64, color string) ScalePoint {
	return ScalePoint{kind: pointPercent, value: Number(percent), color: color}
}

func ScalePercentile(percentile float64, color string) ScalePoint {
	return ScalePoint{kind: pointPercentile, value: Number(percentile), color: color}
}

func ScaleFormula(formula, color string) ScalePoint {
	return ScalePoint{kind: pointFormula, value: Formula(formula).Value(), color: color}
}
