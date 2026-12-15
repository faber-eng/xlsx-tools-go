package xlsx

import "strconv"

const (
	chartTitleSize     = 1400
	chartAxisTitleSize = 1000
	chartGridlines     = `<c:majorGridlines><c:spPr><a:ln w="9525"><a:solidFill><a:srgbClr val="D9D9D9"/></a:solidFill></a:ln></c:spPr></c:majorGridlines>`
	categoryAxisID     = "111111111"
	valueAxisID        = "222222222"
	chartHeader        = xmlDeclaration +
		`<c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart"` +
		` xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"` +
		` xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`
)

type chartDataSheet struct {
	name       string
	rows       int
	headerRows int
}

func quotedSheet(name string) string {
	quoted := make([]byte, 0, len(name)+2)
	quoted = append(quoted, '\'')
	for index := 0; index < len(name); index++ {
		if name[index] == '\'' {
			quoted = append(quoted, '\'')
		}
		quoted = append(quoted, name[index])
	}
	return string(append(quoted, '\''))
}

func appendAbsoluteCell(dst []byte, column, row int) []byte {
	dst = append(dst, '$')
	dst = appendColumnName(dst, column)
	dst = append(dst, '$')
	return strconv.AppendInt(dst, int64(row), 10)
}

func appendReferenceFormula(dst []byte, reference chartReference, data chartDataSheet) []byte {
	dst = append(dst, quotedSheet(data.name)...)
	dst = append(dst, '!')
	if reference.wholeColumn {
		firstRow := min(data.headerRows+1, MaxRows)
		lastRow := max(data.rows, firstRow)
		dst = appendAbsoluteCell(dst, reference.firstColumn, firstRow)
		dst = append(dst, ':')
		return appendAbsoluteCell(dst, reference.firstColumn, lastRow)
	}
	dst = appendAbsoluteCell(dst, reference.firstColumn, reference.firstRow+1)
	if reference.firstColumn == reference.lastColumn && reference.firstRow == reference.lastRow {
		return dst
	}
	dst = append(dst, ':')
	return appendAbsoluteCell(dst, reference.lastColumn, reference.lastRow+1)
}

func appendFormulaElement(dst []byte, reference chartReference, data chartDataSheet) []byte {
	formula := appendReferenceFormula(nil, reference, data)
	dst = append(dst, "<c:f>"...)
	dst = appendEscapedXML(dst, string(formula))
	return append(dst, "</c:f>"...)
}

func appendChartTitle(dst []byte, text string, size int) []byte {
	font := ` sz="` + strconv.Itoa(size) + `" b="0"`
	dst = append(dst, `<c:title><c:tx><c:rich><a:bodyPr/><a:lstStyle/><a:p><a:pPr><a:defRPr`...)
	dst = append(dst, font...)
	dst = append(dst, `/></a:pPr><a:r><a:rPr lang="en-US"`...)
	dst = append(dst, font...)
	dst = append(dst, `/><a:t>`...)
	dst = appendEscapedXML(dst, text)
	return append(dst, `</a:t></a:r></a:p></c:rich></c:tx><c:overlay val="0"/></c:title>`...)
}

func appendSeriesName(dst []byte, series *resolvedSeries, data chartDataSheet) []byte {
	if series.name != "" {
		dst = append(dst, "<c:tx><c:v>"...)
		dst = appendEscapedXML(dst, series.name)
		return append(dst, "</c:v></c:tx>"...)
	}
	if series.values.wholeColumn && data.headerRows > 0 {
		cell := appendAbsoluteCell([]byte(quotedSheet(data.name)+"!"), series.values.firstColumn, data.headerRows)
		dst = append(dst, "<c:tx><c:strRef><c:f>"...)
		dst = appendEscapedXML(dst, string(cell))
		return append(dst, "</c:f></c:strRef></c:tx>"...)
	}
	return dst
}

func appendFill(dst []byte, color string) []byte {
	dst = append(dst, `<a:solidFill><a:srgbClr val="`...)
	dst = append(dst, color...)
	return append(dst, `"/></a:solidFill>`...)
}

func appendNumberFormat(dst []byte, format string) []byte {
	dst = append(dst, `<c:numFmt formatCode="`...)
	dst = appendEscapedXML(dst, format)
	return append(dst, `" sourceLinked="0"/>`...)
}

func appendDataLabels(dst []byte, chart *resolvedChart) []byte {
	if chart.dataLabels == LabelsNone {
		return dst
	}
	dst = append(dst, "<c:dLbls>"...)
	if chart.chartType == ChartPie && chart.numberFormat != "" {
		dst = appendNumberFormat(dst, chart.numberFormat)
	}
	value, percent := byte('0'), byte('0')
	if chart.dataLabels == LabelsValue {
		value = '1'
	}
	if chart.dataLabels == LabelsPercent {
		percent = '1'
	}
	dst = append(dst, `<c:showLegendKey val="0"/><c:showVal val="`...)
	dst = append(dst, value)
	dst = append(dst, `"/><c:showCatName val="0"/><c:showSerName val="0"/><c:showPercent val="`...)
	dst = append(dst, percent)
	return append(dst, `"/><c:showBubbleSize val="0"/></c:dLbls>`...)
}

func appendSeriesShape(dst []byte, chart *resolvedChart, color string) []byte {
	if color == "" {
		return dst
	}
	if chart.chartType == ChartLine {
		dst = append(dst, `<c:spPr><a:ln w="28575" cap="rnd">`...)
		dst = appendFill(dst, color)
		return append(dst, `<a:round/></a:ln></c:spPr>`...)
	}
	dst = append(dst, "<c:spPr>"...)
	dst = appendFill(dst, color)
	return append(dst, "</c:spPr>"...)
}

func appendMarker(dst []byte, chart *resolvedChart, color string) []byte {
	if !chart.markers || color == "" {
		return append(dst, `<c:marker><c:symbol val="none"/></c:marker>`...)
	}
	dst = append(dst, `<c:marker><c:symbol val="circle"/><c:size val="5"/><c:spPr>`...)
	dst = appendFill(dst, color)
	dst = append(dst, `<a:ln w="9525">`...)
	dst = appendFill(dst, color)
	return append(dst, `</a:ln></c:spPr></c:marker>`...)
}

func appendSeries(dst []byte, chart *resolvedChart, index int, data chartDataSheet) []byte {
	series := &chart.series[index]
	position := strconv.Itoa(index)
	dst = append(dst, `<c:ser><c:idx val="`...)
	dst = append(dst, position...)
	dst = append(dst, `"/><c:order val="`...)
	dst = append(dst, position...)
	dst = append(dst, `"/>`...)
	dst = appendSeriesName(dst, series, data)
	dst = appendSeriesShape(dst, chart, series.color)
	switch chart.chartType {
	case ChartLine:
		dst = appendMarker(dst, chart, series.color)
	case ChartPie:
	default:
		dst = append(dst, `<c:invertIfNegative val="0"/>`...)
	}
	dst = appendDataLabels(dst, chart)
	if chart.hasCategory {
		dst = append(dst, "<c:cat><c:strRef>"...)
		dst = appendFormulaElement(dst, chart.categories, data)
		dst = append(dst, "</c:strRef></c:cat>"...)
	}
	dst = append(dst, "<c:val><c:numRef>"...)
	dst = appendFormulaElement(dst, series.values, data)
	dst = append(dst, "</c:numRef></c:val>"...)
	if chart.chartType == ChartLine {
		dst = append(dst, `<c:smooth val="0"/>`...)
	}
	return append(dst, "</c:ser>"...)
}

func appendAllSeries(dst []byte, chart *resolvedChart, data chartDataSheet) []byte {
	for index := range chart.series {
		dst = appendSeries(dst, chart, index, data)
	}
	return dst
}

func appendAxisIDs(dst []byte) []byte {
	return append(dst, `<c:axId val="`+categoryAxisID+`"/><c:axId val="`+valueAxisID+`"/>`...)
}

func appendPlot(dst []byte, chart *resolvedChart, data chartDataSheet) []byte {
	switch chart.chartType {
	case ChartPie:
		dst = append(dst, `<c:pieChart><c:varyColors val="1"/>`...)
		dst = appendAllSeries(dst, chart, data)
		return append(dst, `<c:firstSliceAng val="0"/></c:pieChart>`...)
	case ChartLine:
		dst = append(dst, `<c:lineChart><c:grouping val="standard"/><c:varyColors val="0"/>`...)
		dst = appendAllSeries(dst, chart, data)
		dst = append(dst, `<c:marker val="`...)
		if chart.markers {
			dst = append(dst, '1')
		} else {
			dst = append(dst, '0')
		}
		dst = append(dst, `"/>`...)
		dst = appendAxisIDs(dst)
		return append(dst, `</c:lineChart>`...)
	}
	direction := "col"
	if chart.chartType == ChartBar {
		direction = "bar"
	}
	dst = append(dst, `<c:barChart><c:barDir val="`+direction+`"/><c:grouping val="`...)
	dst = append(dst, chart.grouping...)
	dst = append(dst, `"/><c:varyColors val="0"/>`...)
	dst = appendAllSeries(dst, chart, data)
	dst = append(dst, `<c:gapWidth val="150"/>`...)
	if chart.grouping == ChartStacked {
		dst = append(dst, `<c:overlap val="100"/>`...)
	}
	dst = appendAxisIDs(dst)
	return append(dst, `</c:barChart>`...)
}

func appendAxes(dst []byte, chart *resolvedChart) []byte {
	if chart.chartType == ChartPie {
		return dst
	}
	categoryPosition, valuePosition := "b", "l"
	if chart.chartType == ChartBar {
		categoryPosition, valuePosition = "l", "b"
	}
	dst = append(dst, `<c:catAx><c:axId val="`+categoryAxisID+`"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="0"/><c:axPos val="`+categoryPosition+`"/>`...)
	if chart.xAxisTitle != "" {
		dst = appendChartTitle(dst, chart.xAxisTitle, chartAxisTitleSize)
	}
	dst = append(dst, `<c:majorTickMark val="out"/><c:minorTickMark val="none"/><c:tickLblPos val="nextTo"/><c:crossAx val="`+valueAxisID+`"/><c:crosses val="autoZero"/><c:auto val="1"/><c:lblAlgn val="ctr"/><c:lblOffset val="100"/><c:noMultiLvlLbl val="0"/></c:catAx>`...)
	dst = append(dst, `<c:valAx><c:axId val="`+valueAxisID+`"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="0"/><c:axPos val="`+valuePosition+`"/>`...)
	if chart.gridlines {
		dst = append(dst, chartGridlines...)
	}
	if chart.yAxisTitle != "" {
		dst = appendChartTitle(dst, chart.yAxisTitle, chartAxisTitleSize)
	}
	if chart.numberFormat != "" {
		dst = appendNumberFormat(dst, chart.numberFormat)
	}
	return append(dst, `<c:majorTickMark val="out"/><c:minorTickMark val="none"/><c:tickLblPos val="nextTo"/><c:crossAx val="`+categoryAxisID+`"/><c:crosses val="autoZero"/><c:crossBetween val="between"/></c:valAx>`...)
}

func legendPosition(legend ChartLegend) string {
	switch legend {
	case LegendBottom:
		return "b"
	case LegendTop:
		return "t"
	case LegendLeft:
		return "l"
	}
	return "r"
}

func chartPartXML(chart *resolvedChart, data chartDataSheet) []byte {
	dst := make([]byte, 0, 4096)
	dst = append(dst, chartHeader...)
	dst = append(dst, `<c:roundedCorners val="0"/><c:chart>`...)
	if chart.title == "" {
		dst = append(dst, `<c:autoTitleDeleted val="1"/>`...)
	} else {
		dst = appendChartTitle(dst, chart.title, chartTitleSize)
		dst = append(dst, `<c:autoTitleDeleted val="0"/>`...)
	}
	dst = append(dst, `<c:plotArea><c:layout/>`...)
	dst = appendPlot(dst, chart, data)
	dst = appendAxes(dst, chart)
	dst = append(dst, `</c:plotArea>`...)
	if chart.legend != LegendNone {
		dst = append(dst, `<c:legend><c:legendPos val="`+legendPosition(chart.legend)+`"/><c:overlay val="0"/></c:legend>`...)
	}
	return append(dst, `<c:plotVisOnly val="1"/><c:dispBlanksAs val="gap"/></c:chart></c:chartSpace>`...)
}
