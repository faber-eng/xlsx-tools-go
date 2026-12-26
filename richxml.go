package xlsx

import "strconv"

type runFont struct {
	bold                bool
	italic              bool
	strike              bool
	underline           bool
	underlineAttributes string
	verticalAlign       string
	size                string
	color               string
	name                string
	rest                [][2]string
}

func cellRunFont(style *Style) runFont {
	font := runFont{
		bold: style.FontWeight == "bold", underline: style.Underline == UnderlineOn,
		size: jsNumberText(fontSizeOf(style)), name: defaultFontName,
	}
	if color := toARGB(style.Color); color != "" {
		font.color = ` rgb="` + color + `"`
	}
	return font
}

func isRunSettingOn(bits, set, cleared uint16, inherited bool) bool {
	return bits&set != 0 || (inherited && bits&cleared == 0)
}

func appendElementStart(xml []byte, prefix, name string) []byte {
	xml = append(xml, '<')
	xml = append(xml, prefix...)
	return append(xml, name...)
}

func appendElementEnd(xml []byte, prefix, name string) []byte {
	xml = append(xml, '<', '/')
	xml = append(xml, prefix...)
	xml = append(xml, name...)
	return append(xml, '>')
}

func appendValueElement(xml []byte, prefix, name, value string) []byte {
	xml = appendElementStart(xml, prefix, name)
	xml = append(xml, ` val="`...)
	xml = appendEscapedXML(xml, value)
	return append(xml, `"/>`...)
}

func appendRunProperties(xml []byte, prefix string, font *runFont, format runFormat) []byte {
	xml = appendElementStart(xml, prefix, "rPr>")
	if isRunSettingOn(format.bits, runBold, runNotBold, font.bold) {
		xml = appendElementStart(xml, prefix, "b/>")
	}
	if isRunSettingOn(format.bits, runItalic, runNotItalic, font.italic) {
		xml = appendElementStart(xml, prefix, "i/>")
	}
	if isRunSettingOn(format.bits, runStrike, runNotStrike, font.strike) {
		xml = appendElementStart(xml, prefix, "strike/>")
	}
	if isRunSettingOn(format.bits, runUnderline, runNotUnderline, font.underline) {
		xml = appendElementStart(xml, prefix, "u")
		xml = append(xml, font.underlineAttributes...)
		xml = append(xml, "/>"...)
	}
	verticalAlign := font.verticalAlign
	switch {
	case format.bits&runSuperscript != 0:
		verticalAlign = "superscript"
	case format.bits&runSubscript != 0:
		verticalAlign = "subscript"
	}
	if verticalAlign != "" {
		xml = appendValueElement(xml, prefix, "vertAlign", verticalAlign)
	}
	if format.size == 0 {
		xml = appendValueElement(xml, prefix, "sz", font.size)
	} else {
		xml = appendValueElement(xml, prefix, "sz", jsNumberText(float64(format.size)/runSizeHundredth))
	}
	xml = appendRunColor(xml, prefix, font, format)
	xml = appendValueElement(xml, prefix, "rFont", font.name)
	for _, element := range font.rest {
		xml = appendValueElement(xml, prefix, element[0], element[1])
	}
	return appendElementEnd(xml, prefix, "rPr")
}

func appendRunColor(xml []byte, prefix string, font *runFont, format runFormat) []byte {
	if format.bits&runColored == 0 {
		if font.color == "" {
			return xml
		}
		xml = appendElementStart(xml, prefix, "color")
		xml = append(xml, font.color...)
		return append(xml, "/>"...)
	}
	const hexDigits = "0123456789ABCDEF"
	xml = appendElementStart(xml, prefix, `color rgb="`)
	for shift := 28; shift >= 0; shift -= 4 {
		xml = append(xml, hexDigits[format.color>>shift&0xF])
	}
	return append(xml, `"/>`...)
}

func appendRichCell(xml []byte, prefix string, column, row []byte, styleIndex int, text string, runs []textRun, font *runFont) []byte {
	xml = appendElementStart(xml, prefix, `c r="`)
	xml = append(xml, column...)
	xml = append(xml, row...)
	xml = append(xml, `" s="`...)
	xml = strconv.AppendInt(xml, int64(styleIndex), 10)
	xml = append(xml, `" t="inlineStr">`...)
	xml = appendElementStart(xml, prefix, "is>")
	xml = appendRunsContent(xml, prefix, text, runs, font, false)
	xml = appendElementEnd(xml, prefix, "is")
	return appendElementEnd(xml, prefix, "c")
}

func appendRunsContent(xml []byte, prefix, text string, runs []textRun, font *runFont, plainRuns bool) []byte {
	emitted := false
	for index, run := range runs {
		end := len(text)
		if index+1 < len(runs) {
			end = int(runs[index+1].start)
		}
		mark := len(xml)
		xml = appendElementStart(xml, prefix, "r>")
		if (emitted && !plainRuns) || run.bits != 0 || run.size != 0 {
			xml = appendRunProperties(xml, prefix, font, run.runFormat)
		}
		xml = appendElementStart(xml, prefix, `t xml:space="preserve">`)
		before := len(xml)
		xml = appendExcelText(xml, text[run.start:end])
		if len(xml) == before {
			xml = xml[:mark]
			continue
		}
		xml = appendElementEnd(xml, prefix, "t")
		xml = appendElementEnd(xml, prefix, "r")
		emitted = true
	}
	if !emitted {
		xml = appendElementStart(xml, prefix, `t xml:space="preserve">`)
		xml = appendElementEnd(xml, prefix, "t")
	}
	return xml
}

func largestRunSize(runs []textRun) float64 {
	largest := uint16(0)
	for _, run := range runs {
		largest = max(largest, run.size)
	}
	return float64(largest) / runSizeHundredth
}

func largeRunRowHeight(sheet *openSheet, cells []gridCell) float64 {
	height := 0.0
	for columnIndex := range cells {
		extra := cells[columnIndex].extra
		if extra == nil || extra.runs == nil {
			continue
		}
		size := largestRunSize(extra.runs)
		if size <= fontSizeOf(&cells[columnIndex].style) {
			continue
		}
		sized := []gridCell{cells[columnIndex]}
		sized[0].style.FontSize = size
		if !sheet.widthAware {
			height = max(height, rowHeight(sized, sheet.maxRowHeight, nil))
			continue
		}
		widths := sheet.rowWidths[min(columnIndex, len(sheet.rowWidths)):]
		columns := sheet.columnOverrides[min(columnIndex, len(sheet.columnOverrides)):]
		height = max(height, rowHeightForWidths(sized, widths, columns, sheet.maxRowHeight, nil))
	}
	return height
}
