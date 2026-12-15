package xlsx

import (
	"fmt"
	"strconv"
	"strings"
)

type pendingChart struct {
	number int
	chart  *resolvedChart
	data   *sheetRecord
}

func (w *workbook) openSheetName() string {
	if w.sheet == nil {
		return ""
	}
	return w.sheet.record.name
}

func (w *workbook) dataSheetName(name string) (string, error) {
	sheet, err := w.openSheetForWrite()
	if err != nil {
		return "", err
	}
	if name == "" {
		return sheet.record.name, nil
	}
	lowerCaseName := strings.ToLower(name)
	for _, tab := range w.tabs {
		if strings.ToLower(tab.name) == lowerCaseName {
			return tab.name, nil
		}
	}
	return "", newChartError(CodeBadSheet, fmt.Sprintf("The data sheet \"%s\" does not exist. Use the open sheet or a sheet that is already complete.", shortKey(name)))
}

func (w *workbook) placeChart(chart *resolvedChart, dataSheet string) error {
	sheet, err := w.openSheetForWrite()
	if err != nil {
		return err
	}
	var data *sheetRecord
	for _, tab := range w.tabs {
		if tab.name == dataSheet {
			data = tab
		}
	}
	if data == nil {
		return newChartError(CodeBadSheet, "The data sheet does not exist")
	}
	if len(sheet.charts) >= maxChartsPerSheet {
		return newChartError(CodeTooManyCharts, fmt.Sprintf("A sheet holds %d charts at most.", maxChartsPerSheet))
	}
	if w.chartCount >= maxCharts {
		return newChartError(CodeTooManyCharts, fmt.Sprintf("A workbook holds %d charts at most.", maxCharts))
	}
	if entries := w.entryCount(w.mediaCount(), 1); entries > maxZipEntries {
		return newChartError(CodeTooManyCharts, fmt.Sprintf("The workbook would have %d zip entries. The limit is %d, so that the reader can open the file. Use fewer charts, images or sheets.", entries, maxZipEntries))
	}
	drawing, err := w.drawingOf(sheet)
	if err != nil {
		return err
	}
	w.chartCount++
	number := w.chartCount
	x, y := anchorOffsets(sheet, chart.column, chart.offsetX, chart.offsetY)
	drawing.pending = appendChartAnchor(drawing.pending, drawing.nextShapeID(), drawing.chartRelationshipID(number), chart.column, chart.row, x, y, pixelSize{chart.width, chart.height})
	sheet.charts = append(sheet.charts, pendingChart{number: number, chart: chart, data: data})
	return drawing.flushWhenFull()
}

func (w *workbook) writeCharts(charts []pendingChart) error {
	for index := range charts {
		pending := &charts[index]
		data := chartDataSheet{name: pending.data.name, rows: pending.data.rows, headerRows: pending.data.headerRows}
		if err := w.addPart("xl/charts/chart"+strconv.Itoa(pending.number)+".xml", chartPartXML(pending.chart, data)); err != nil {
			return err
		}
	}
	return nil
}
