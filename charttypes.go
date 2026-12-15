package xlsx

import (
	"fmt"
	"strconv"
	"strings"
)

type ChartErrorCode string

const (
	CodeBadRange      ChartErrorCode = "BAD_RANGE"
	CodeBadSheet      ChartErrorCode = "BAD_SHEET"
	CodeBadOption     ChartErrorCode = "BAD_OPTION"
	CodeTooManySeries ChartErrorCode = "TOO_MANY_SERIES"
	CodeTooManyCharts ChartErrorCode = "TOO_MANY_CHARTS"
)

type ChartError struct {
	Code    ChartErrorCode
	Message string
}

func (e *ChartError) Error() string {
	return "xlsx: " + e.Message
}

func newChartError(code ChartErrorCode, message string) *ChartError {
	return &ChartError{Code: code, Message: message}
}

func badOption(message string) *ChartError {
	return newChartError(CodeBadOption, message)
}

type ChartType string

const (
	ChartColumn ChartType = "column"
	ChartBar    ChartType = "bar"
	ChartLine   ChartType = "line"
	ChartPie    ChartType = "pie"
)

type ChartGrouping string

const (
	ChartClustered ChartGrouping = "clustered"
	ChartStacked   ChartGrouping = "stacked"
)

type ChartLegend string

const (
	LegendRight  ChartLegend = "right"
	LegendBottom ChartLegend = "bottom"
	LegendTop    ChartLegend = "top"
	LegendLeft   ChartLegend = "left"
	LegendNone   ChartLegend = "none"
)

type ChartLabels string

const (
	LabelsNone    ChartLabels = ""
	LabelsValue   ChartLabels = "value"
	LabelsPercent ChartLabels = "percent"
)

type ChartSeries struct {
	Values string
	Key    string
	Name   string
	Color  string
}

type Chart struct {
	Type          ChartType
	Grouping      ChartGrouping
	Width         int
	Height        int
	OffsetX       int
	OffsetY       int
	DataSheet     string
	Categories    string
	CategoriesKey string
	Series        []ChartSeries
	Title         string
	XAxisTitle    string
	YAxisTitle    string
	Legend        ChartLegend
	DataLabels    ChartLabels
	NumberFormat  string
	NoGridlines   bool
	NoMarkers     bool
}

const (
	maxChartSeries     = 255
	maxChartsPerSheet  = 64
	maxCharts          = 4096
	defaultChartWidth  = 480
	defaultChartHeight = 288
	maxChartSide       = 65535
	maxChartText       = 255
	maxReferenceLength = 40
	maxStoredKeyUnits  = 1048576
	storedKeyOverhead  = 32
	maxKeyMessageUnits = 64
	excelColumnCount   = 16384
	chartColorLength   = 6
)

var seriesPalette = [...]string{"4472C4", "ED7D31", "A5A5A5", "FFC000", "5B9BD5", "70AD47"}

type chartReference struct {
	wholeColumn bool
	firstColumn int
	firstRow    int
	lastColumn  int
	lastRow     int
}

type resolvedSeries struct {
	values chartReference
	name   string
	color  string
}

type resolvedChart struct {
	chartType    ChartType
	grouping     ChartGrouping
	column       int
	row          int
	width        int
	height       int
	offsetX      int
	offsetY      int
	hasCategory  bool
	categories   chartReference
	series       []resolvedSeries
	title        string
	xAxisTitle   string
	yAxisTitle   string
	legend       ChartLegend
	dataLabels   ChartLabels
	numberFormat string
	gridlines    bool
	markers      bool
}

func columnNumber(letters string) int {
	column := 0
	for index := 0; index < len(letters); index++ {
		column = column*26 + int(letters[index]) - 64
	}
	return column - 1
}

func isCapitalLetter(character byte) bool {
	return character >= 'A' && character <= 'Z'
}

func scanColumnLetters(text string, at int) (letters string, next int) {
	end := at
	for end < len(text) && isCapitalLetter(text[end]) {
		end++
	}
	return text[at:end], end
}

func scanDigits(text string, at int) (digits string, next int) {
	end := at
	for end < len(text) && isDigit(text[end]) {
		end++
	}
	return text[at:end], end
}

func skipDollar(text string, at int) int {
	if at < len(text) && text[at] == '$' {
		return at + 1
	}
	return at
}

type referencePart struct {
	column int
	row    int
	end    int
}

func scanReferencePart(text string, at int) (referencePart, bool) {
	at = skipDollar(text, at)
	letters, at := scanColumnLetters(text, at)
	if len(letters) < 1 || len(letters) > 3 {
		return referencePart{}, false
	}
	at = skipDollar(text, at)
	digits, at := scanDigits(text, at)
	if len(digits) < 1 || len(digits) > 7 {
		return referencePart{}, false
	}
	row, _ := strconv.Atoi(digits)
	return referencePart{column: columnNumber(letters), row: row, end: at}, true
}

func parseChartReference(text, where string) (chartReference, error) {
	if utf16Length(text) > maxReferenceLength {
		return chartReference{}, newChartError(CodeBadRange, where+": the range is too long")
	}
	if letters, ok := wholeColumnLetters(text); ok {
		column := columnNumber(letters)
		if column >= excelColumnCount {
			return chartReference{}, newChartError(CodeBadRange, fmt.Sprintf("%s: the column \"%s\" is past XFD", where, text))
		}
		return chartReference{wholeColumn: true, firstColumn: column, lastColumn: column}, nil
	}
	first, last, ok := scanRange(text)
	if !ok {
		return chartReference{}, newChartError(CodeBadRange, fmt.Sprintf("%s: \"%s\" is not a column such as B or a range such as B2:B13 (capital letters, no sheet name)", where, text))
	}
	if max(first.column, last.column) >= excelColumnCount || min(first.row, last.row) < 1 || max(first.row, last.row) > MaxRows {
		return chartReference{}, newChartError(CodeBadRange, fmt.Sprintf("%s: \"%s\" is outside the sheet. The last cell is XFD%d.", where, text, MaxRows))
	}
	if first.column != last.column && first.row != last.row {
		return chartReference{}, newChartError(CodeBadRange, fmt.Sprintf("%s: \"%s\" has more than one column and more than one row. A series is one column or one row.", where, text))
	}
	return chartReference{
		firstColumn: min(first.column, last.column),
		firstRow:    min(first.row, last.row) - 1,
		lastColumn:  max(first.column, last.column),
		lastRow:     max(first.row, last.row) - 1,
	}, nil
}

func wholeColumnLetters(text string) (string, bool) {
	at := skipDollar(text, 0)
	letters, end := scanColumnLetters(text, at)
	if end != len(text) || len(letters) < 1 || len(letters) > 3 {
		return "", false
	}
	return letters, true
}

func scanRange(text string) (first, last referencePart, ok bool) {
	first, ok = scanReferencePart(text, 0)
	if !ok {
		return first, last, false
	}
	if first.end == len(text) {
		return first, first, true
	}
	if text[first.end] != ':' {
		return first, last, false
	}
	last, ok = scanReferencePart(text, first.end+1)
	if !ok || last.end != len(text) {
		return first, last, false
	}
	return first, last, true
}

func shortKey(key string) string {
	if utf16Length(key) > maxKeyMessageUnits {
		return truncateUTF16(key, maxKeyMessageUnits) + "..."
	}
	return key
}

func chartText(value, name string) (string, error) {
	if utf16Length(value) > maxChartText {
		return "", badOption(fmt.Sprintf("%s has more than %d characters", name, maxChartText))
	}
	return strings.Clone(value), nil
}

func wholeNumber(value int, name string, minimum, fallback int) (int, error) {
	if value == 0 {
		return fallback, nil
	}
	if value < minimum || value > maxChartSide {
		return 0, badOption(fmt.Sprintf("%s must be a whole number from %d to %d", name, minimum, maxChartSide))
	}
	return value, nil
}

func chartChoice[T ~string](value T, name string, allowed []string, fallback T) (T, error) {
	if value == "" {
		return fallback, nil
	}
	if !containsString(allowed, string(value)) {
		return "", badOption(fmt.Sprintf("%s must be one of: %s", name, strings.Join(allowed, ", ")))
	}
	return value, nil
}

func containsString(list []string, value string) bool {
	for index := range list {
		if list[index] == value {
			return true
		}
	}
	return false
}

func resolveChartColor(value string, index int, pie bool) (string, error) {
	if value != "" {
		if pie {
			return "", badOption("A pie chart has no series color")
		}
		digits := strings.TrimPrefix(value, "#")
		if len(digits) != chartColorLength || !isHexText(digits) {
			return "", badOption("color must look like #4472C4")
		}
		return strings.ToUpper(digits), nil
	}
	if pie {
		return "", nil
	}
	return seriesPalette[index%len(seriesPalette)], nil
}

func isHexText(text string) bool {
	for index := 0; index < len(text); index++ {
		character := text[index]
		if !isDigit(character) && !(character >= 'a' && character <= 'f') && !(character >= 'A' && character <= 'F') {
			return false
		}
	}
	return true
}

func resolveChartLabels(value ChartLabels, chartType ChartType) (ChartLabels, error) {
	switch value {
	case LabelsNone, LabelsValue:
		return value, nil
	case LabelsPercent:
		if chartType != ChartPie {
			return "", badOption("dataLabels \"percent\" is only for a pie chart")
		}
		return value, nil
	}
	return "", badOption("dataLabels must be true, false, \"value\" or \"percent\"")
}

func parseChartCell(reference string) (cellPosition, error) {
	position, valid, inside := scanCellReference(reference)
	if !valid {
		return cellPosition{}, badOption(fmt.Sprintf("The chart cell \"%s\" is not a cell reference such as A1", reference))
	}
	if !inside {
		return cellPosition{}, badOption(fmt.Sprintf("The chart cell \"%s\" is outside the sheet. The last cell is XFD%d.", reference, MaxRows))
	}
	return position, nil
}

type keyResolver func(key string) (column int, found bool, err error)

func resolveChartData(values, key, where string, resolve keyResolver) (chartReference, error) {
	switch {
	case values != "" && key != "":
		return chartReference{}, newChartError(CodeBadRange, where+": use Values or Key, not both")
	case values != "":
		return parseChartReference(values, where)
	case key != "":
		column, found, err := resolve(key)
		if err != nil {
			return chartReference{}, err
		}
		if !found {
			return chartReference{}, newChartError(CodeBadRange, fmt.Sprintf("%s: the key \"%s\" is not a column of WriteObjects on the data sheet. Call WriteObjects before AddChart.", where, shortKey(key)))
		}
		return chartReference{wholeColumn: true, firstColumn: column, lastColumn: column}, nil
	}
	return chartReference{}, newChartError(CodeBadRange, where+": use a column letter, a range or a key")
}

var (
	chartTypes     = []string{"column", "bar", "line", "pie"}
	chartGroupings = []string{"clustered", "stacked"}
	chartLegends   = []string{"right", "bottom", "top", "left", "none"}
)

func resolveChart(cell string, options Chart, resolve keyResolver) (*resolvedChart, error) {
	chartType, err := chartChoice(options.Type, "type", chartTypes, "")
	if err != nil {
		return nil, err
	}
	if options.Type == "" {
		return nil, badOption("type must be one of: " + strings.Join(chartTypes, ", "))
	}
	grouping, err := chartChoice(options.Grouping, "grouping", chartGroupings, ChartClustered)
	if err != nil {
		return nil, err
	}
	if grouping == ChartStacked && chartType != ChartColumn && chartType != ChartBar {
		return nil, badOption("grouping \"stacked\" is only for column and bar charts")
	}
	position, err := parseChartCell(cell)
	if err != nil {
		return nil, err
	}
	count := len(options.Series)
	if count == 0 {
		return nil, badOption("series needs at least one series")
	}
	if count > maxChartSeries {
		return nil, newChartError(CodeTooManySeries, fmt.Sprintf("A chart has %d series at most. This chart has %d.", maxChartSeries, count))
	}
	if chartType == ChartPie && count != 1 {
		return nil, newChartError(CodeTooManySeries, fmt.Sprintf("A pie chart has exactly one series. This chart has %d.", count))
	}
	resolved := &resolvedChart{chartType: chartType, grouping: grouping, column: position.column, row: position.row}
	resolved.series = make([]resolvedSeries, count)
	for index := range options.Series {
		item := &options.Series[index]
		where := "series " + strconv.Itoa(index+1)
		values, err := resolveChartData(item.Values, item.Key, where, resolve)
		if err != nil {
			return nil, err
		}
		name, err := chartText(item.Name, where+" name")
		if err != nil {
			return nil, err
		}
		color, err := resolveChartColor(item.Color, index, chartType == ChartPie)
		if err != nil {
			return nil, err
		}
		resolved.series[index] = resolvedSeries{values: values, name: name, color: color}
	}
	if resolved.numberFormat, err = chartText(options.NumberFormat, "numberFormat"); err != nil {
		return nil, err
	}
	if resolved.width, err = wholeNumber(options.Width, "width", 1, defaultChartWidth); err != nil {
		return nil, err
	}
	if resolved.height, err = wholeNumber(options.Height, "height", 1, defaultChartHeight); err != nil {
		return nil, err
	}
	if resolved.offsetX, err = wholeNumber(options.OffsetX, "offsetX", 0, 0); err != nil {
		return nil, err
	}
	if resolved.offsetY, err = wholeNumber(options.OffsetY, "offsetY", 0, 0); err != nil {
		return nil, err
	}
	if options.Categories != "" || options.CategoriesKey != "" {
		resolved.hasCategory = true
		if resolved.categories, err = resolveChartData(options.Categories, options.CategoriesKey, "categories", resolve); err != nil {
			return nil, err
		}
	}
	if resolved.title, err = chartText(options.Title, "title"); err != nil {
		return nil, err
	}
	if resolved.xAxisTitle, err = chartText(options.XAxisTitle, "xAxisTitle"); err != nil {
		return nil, err
	}
	if resolved.yAxisTitle, err = chartText(options.YAxisTitle, "yAxisTitle"); err != nil {
		return nil, err
	}
	if resolved.legend, err = chartChoice(options.Legend, "legend", chartLegends, LegendRight); err != nil {
		return nil, err
	}
	if resolved.dataLabels, err = resolveChartLabels(options.DataLabels, chartType); err != nil {
		return nil, err
	}
	resolved.gridlines = !options.NoGridlines
	resolved.markers = !options.NoMarkers
	return resolved, nil
}
