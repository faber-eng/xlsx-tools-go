package xlsx

import (
	"fmt"
	"strconv"
)

func (w *workbook) countFormats(plan *formatPlan) error {
	if plan == nil || plan.counted {
		return nil
	}
	count := w.formatCount + len(plan.formats)
	if count > maxFormatsPerWorkbook {
		return newWorkbookLimitError(fmt.Sprintf("A workbook can have %d conditional formats at most.", maxFormatsPerWorkbook))
	}
	w.formatCount = count
	plan.counted = true
	return nil
}

func (w *workbook) appendConditionalFormats(sheet *openSheet) {
	if sheet.formats == nil {
		return
	}
	for index := range sheet.formats.formats {
		sheet.pending = w.appendConditionalFormat(sheet.pending, &sheet.formats.formats[index], index+1, sheet.record.rows)
		w.flushWhenFull(sheet)
	}
}

func (w *workbook) appendConditionalFormat(xml []byte, format *plannedFormat, priority, lastRow int) []byte {
	start := len(xml)
	xml = append(xml, `<conditionalFormatting sqref="`...)
	empty := len(xml)
	for _, area := range format.ranges {
		end := area.lastRow
		if end == 0 {
			end = lastRow
		}
		if area.firstRow > end {
			continue
		}
		if len(xml) > empty {
			xml = append(xml, ' ')
		}
		xml = append(xml, area.start...)
		xml = append(xml, ':')
		xml = append(xml, area.endColumn...)
		xml = strconv.AppendInt(xml, int64(end), 10)
	}
	if len(xml) == empty {
		return xml[:start]
	}
	xml = append(xml, `"><cfRule type="`...)
	if format.kind == formatCellValue {
		xml = w.appendCellValueRule(xml, format, priority)
	} else {
		xml = appendPointRule(xml, format, priority)
	}
	return append(xml, "</cfRule></conditionalFormatting>"...)
}

func (w *workbook) appendCellValueRule(xml []byte, format *plannedFormat, priority int) []byte {
	xml = append(xml, `cellIs" dxfId="`...)
	xml = strconv.AppendInt(xml, int64(w.styles.differentialIndexOf(format.dxf)), 10)
	xml = append(xml, `" priority="`...)
	xml = strconv.AppendInt(xml, int64(priority), 10)
	if format.stopIfTrue {
		xml = append(xml, `" stopIfTrue="1`...)
	}
	xml = append(xml, `" operator="`...)
	xml = append(xml, format.operator...)
	xml = append(xml, `">`...)
	for _, formula := range format.formulas {
		xml = append(xml, "<formula>"...)
		xml = appendExcelText(xml, formula)
		xml = append(xml, "</formula>"...)
	}
	return xml
}

func appendPointRule(xml []byte, format *plannedFormat, priority int) []byte {
	xml = append(xml, format.kind...)
	xml = append(xml, `" priority="`...)
	xml = strconv.AppendInt(xml, int64(priority), 10)
	xml = append(xml, `"><`...)
	xml = append(xml, format.kind...)
	xml = append(xml, '>')
	for _, point := range format.points {
		xml = append(xml, `<cfvo type="`...)
		xml = append(xml, point.kind...)
		if point.value != "" {
			xml = append(xml, `" val="`...)
			xml = appendExcelText(xml, point.value)
		}
		xml = append(xml, `"/>`...)
	}
	for _, point := range format.points {
		if point.color != "" {
			xml = append(xml, `<color rgb="`...)
			xml = append(xml, point.color...)
			xml = append(xml, `"/>`...)
		}
	}
	xml = append(xml, "</"...)
	xml = append(xml, format.kind...)
	return append(xml, '>')
}
