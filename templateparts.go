package xlsx

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const templateMainContentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"

var errTemplateStyleLimit = readError(CodeLimit, fmt.Sprintf("The workbook has more than %d different cell styles. Excel cannot open it. Use fewer different date columns in the template.", maxTemplateCellXfs))

func isCalcPrFollower(name []byte) bool {
	switch string(name) {
	case "oleSize", "customWorkbookViews", "pivotCaches", "smartTagPr", "smartTagTypes", "webPublishing", "fileRecoveryPr", "webPublishObjects", "extLst":
		return true
	}
	return false
}

func isChartCache(name []byte) bool {
	switch string(name) {
	case "numCache", "strCache", "multiLvlStrCache":
		return true
	}
	return false
}

func isSeriesData(name []byte) bool {
	switch string(name) {
	case "val", "cat", "xVal", "yVal", "bubbleSize":
		return true
	}
	return false
}

func isChartReference(name []byte) bool {
	switch string(name) {
	case "numRef", "strRef", "multiLvlStrRef":
		return true
	}
	return false
}

func partFormulaMover(set *planSet, owner int, where string, maxChars int) func(text string) (string, error) {
	return func(text string) (string, error) {
		if len(text) == 0 {
			return text, nil
		}
		if len(text) > maxChars && utf16Length(text) > maxChars {
			return "", readError(CodeLimit, fmt.Sprintf("A formula in %s is longer than %d characters", where, maxChars))
		}
		return set.move(text, moveOptions{owner: owner, where: "part " + where, inside: -1})
	}
}

func contentTypesFix(plan *templatePlan) *xmlRewriteHandler {
	calcChain := ""
	if plan.calcChainPart != "" {
		calcChain = jsToLower("/" + plan.calcChainPart)
	}
	workbook := jsToLower("/" + plan.workbookPart)
	return &xmlRewriteHandler{
		open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
			if string(name) != "Override" {
				return nil
			}
			value, _ := attributes.get("PartName")
			part := jsToLower(string(value))
			if calcChain != "" && part == calcChain {
				edit.drop()
			} else if plan.templateMainType && part == workbook {
				edit.setAttribute("ContentType", templateMainContentType, false)
			}
			return nil
		},
	}
}

func workbookRelationshipsFix() *xmlRewriteHandler {
	return &xmlRewriteHandler{
		open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
			if string(name) != "Relationship" {
				return nil
			}
			value, _ := attributes.get("Type")
			if strings.HasSuffix(string(value), "/calcChain") {
				edit.drop()
			}
			return nil
		},
	}
}

func workbookFix(set *planSet, where string) *xmlRewriteHandler {
	calcSeen := false
	namesWritten := len(set.names.definitions) == 0
	move := partFormulaMover(set, -1, where, maxNameFormulaChars)
	hiddenXML := func() (string, error) {
		var xml strings.Builder
		for _, definition := range set.names.definitions {
			moved, err := set.move(definition.reference, moveOptions{owner: -1, where: "a hidden name", inside: -1})
			if err != nil {
				return "", err
			}
			xml.WriteString(`<definedName name="`)
			xml.WriteString(definition.name)
			xml.WriteString(`" hidden="1">`)
			xml.WriteString(escapeXML(moved))
			xml.WriteString(`</definedName>`)
		}
		return xml.String(), nil
	}
	writeNamesBefore := func(edit *xmlTagEdit) error {
		if namesWritten {
			return nil
		}
		namesWritten = true
		xml, err := hiddenXML()
		if err != nil {
			return err
		}
		edit.insertBefore("<definedNames>" + xml + "</definedNames>")
		return nil
	}
	return &xmlRewriteHandler{
		open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
			switch {
			case string(name) == "definedName":
				edit.transformContent(move, maxNameFormulaChars+1)
			case string(name) == "calcPr":
				if err := writeNamesBefore(edit); err != nil {
					return err
				}
				calcSeen = true
				edit.setAttribute("fullCalcOnLoad", "1", false)
			case !calcSeen && isCalcPrFollower(name):
				if err := writeNamesBefore(edit); err != nil {
					return err
				}
				calcSeen = true
				edit.insertBefore(`<calcPr fullCalcOnLoad="1"/>`)
			}
			return nil
		},
		close: func(name []byte, edit *xmlTagEdit) error {
			switch string(name) {
			case "definedNames":
				if !namesWritten {
					namesWritten = true
					xml, err := hiddenXML()
					if err != nil {
						return err
					}
					edit.insertBefore(xml)
				}
			case "workbook":
				if err := writeNamesBefore(edit); err != nil {
					return err
				}
				if !calcSeen {
					calcSeen = true
					edit.insertBefore(`<calcPr fullCalcOnLoad="1"/>`)
				}
			}
			return nil
		},
	}
}

func derivedXfXML(raw *rawXf, numberFormatID int) string {
	var xml strings.Builder
	xml.WriteString("<xf")
	hasFormat := false
	hasApply := false
	for _, attribute := range raw.attributes {
		switch attribute.name {
		case "numFmtId":
			xml.WriteString(` numFmtId="` + strconv.Itoa(numberFormatID) + `"`)
			hasFormat = true
		case "applyNumberFormat":
			xml.WriteString(` applyNumberFormat="1"`)
			hasApply = true
		default:
			xml.WriteString(" " + attribute.name + `="` + escapeXML(attribute.value) + `"`)
		}
	}
	if !hasFormat {
		xml.WriteString(` numFmtId="` + strconv.Itoa(numberFormatID) + `"`)
	}
	if !hasApply {
		xml.WriteString(` applyNumberFormat="1"`)
	}
	if len(raw.children) == 0 {
		xml.WriteString("/>")
		return xml.String()
	}
	xml.WriteString(">")
	xml.Write(raw.children)
	xml.WriteString("</xf>")
	return xml.String()
}

type derivedNumberFormat struct {
	id   int
	code string
}

func countAttributePlus(attributes *xmlAttributes, added int) string {
	count := 0.0
	if value, found := attributes.get("count"); found {
		if number, ok := jsToNumber(value); ok && !math.IsNaN(number) {
			count = number
		}
	}
	return jsNumberText(count + float64(added))
}

func stylesFix(formats []derivedNumberFormat, derivedXfs []string, hasNumberFormats bool) *xmlRewriteHandler {
	var formatsXML strings.Builder
	for _, format := range formats {
		formatsXML.WriteString(`<numFmt numFmtId="` + strconv.Itoa(format.id) + `" formatCode="` + escapeXML(format.code) + `"/>`)
	}
	var xfsXML strings.Builder
	for _, xf := range derivedXfs {
		xfsXML.WriteString(xf)
	}
	formatsWritten := !hasNumberFormats && len(formats) == 0
	return &xmlRewriteHandler{
		open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
			switch {
			case string(name) == "numFmts" && len(formats) > 0:
				edit.setAttribute("count", countAttributePlus(attributes, len(formats)), false)
				formatsWritten = true
			case string(name) == "cellXfs" && len(derivedXfs) > 0:
				edit.setAttribute("count", countAttributePlus(attributes, len(derivedXfs)), false)
			case string(name) == "fonts" && !formatsWritten && !hasNumberFormats:
				formatsWritten = true
				edit.insertBefore(`<numFmts count="` + strconv.Itoa(len(formats)) + `">` + formatsXML.String() + `</numFmts>`)
			}
			return nil
		},
		close: func(name []byte, edit *xmlTagEdit) error {
			switch {
			case string(name) == "numFmts" && len(formats) > 0:
				edit.insertBefore(formatsXML.String())
			case string(name) == "cellXfs" && len(derivedXfs) > 0:
				edit.insertBefore(xfsXML.String())
			}
			return nil
		},
	}
}

func tableFix(set *planSet, ownerSheet int, where string) (*xmlRewriteHandler, error) {
	move := partFormulaMover(set, ownerSheet, where, maxFormulaChars)
	var plan *rowInsertPlan
	if ownerSheet >= 0 {
		found, err := set.planOf(ownerSheet)
		if err != nil {
			return nil, err
		}
		plan = found
	}
	return &xmlRewriteHandler{
		open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
			if plan == nil {
				if string(name) == "calculatedColumnFormula" || string(name) == "totalsRowFormula" {
					edit.transformContent(move, maxFormulaChars+1)
				}
				return nil
			}
			switch string(name) {
			case "table", "autoFilter", "sortState", "sortCondition":
				value, found := attributes.get("ref")
				if !found {
					return nil
				}
				ref := string(value)
				moved := moveRangeList(ref, plan)
				switch {
				case moved != "":
					if moved != ref {
						edit.setAttribute("ref", moved, false)
					}
				case string(name) == "table":
					return readError(CodeLimit, fmt.Sprintf("The table in %s lies below the last row after the rows move. Fix: move the table up in the template.", where))
				default:
					edit.drop()
				}
			case "calculatedColumnFormula", "totalsRowFormula":
				edit.transformContent(move, maxFormulaChars+1)
			}
			return nil
		},
	}, nil
}

func chartFix(set *planSet, where string, areaSheetKeys []string) *xmlRewriteHandler {
	dropCache := false
	inSeriesData := 0
	return &xmlRewriteHandler{
		open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
			switch {
			case string(name) == "f":
				grows := inSeriesData > 0
				edit.transformContent(func(text string) (string, error) {
					if len(text) == 0 {
						return text, nil
					}
					if len(text) > maxNameFormulaChars && utf16Length(text) > maxNameFormulaChars {
						return "", readError(CodeLimit, fmt.Sprintf("A formula in %s is longer than %d characters", where, maxNameFormulaChars))
					}
					escaped := escapeForms(text)
					moved, err := set.move(escaped, moveOptions{owner: -1, where: "part " + where, inside: -1, singleCellGrows: grows})
					if err != nil {
						return "", err
					}
					if moved != escaped || mentionsSheet(escaped, areaSheetKeys) {
						dropCache = true
					}
					if moved == escaped {
						return text, nil
					}
					return decodeEscapes(moved), nil
				}, maxNameFormulaChars+1)
			case dropCache && isChartCache(name):
				edit.drop()
			case isSeriesData(name):
				inSeriesData++
			}
			return nil
		},
		close: func(name []byte, edit *xmlTagEdit) error {
			if isChartReference(name) {
				dropCache = false
			} else if isSeriesData(name) {
				inSeriesData--
			}
			return nil
		},
	}
}

func drawingFix(set *planSet, sheetIndex int) (*xmlRewriteHandler, error) {
	plan, err := set.planOf(sheetIndex)
	if err != nil {
		return nil, err
	}
	inFrom := false
	inTo := false
	shift := int64(0)
	return &xmlRewriteHandler{
		open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
			switch string(name) {
			case "twoCellAnchor", "oneCellAnchor", "absoluteAnchor":
				shift = 0
			case "from":
				inFrom = true
			case "to":
				inTo = true
			case "row":
				if (!inFrom && !inTo) || plan == nil {
					return nil
				}
				edit.transformContent(func(text string) (string, error) {
					zeroBased, ok := jsToNumber([]byte(text))
					if !ok || math.IsInf(zeroBased, 0) || zeroBased != math.Trunc(zeroBased) || zeroBased < 0 {
						return text, nil
					}
					if inFrom {
						row := int(min(zeroBased+1, float64(math.MaxInt32)))
						shift = movedRow(row, plan) - int64(row)
					}
					return jsNumberText(zeroBased + float64(shift)), nil
				}, 16)
			}
			return nil
		},
		close: func(name []byte, edit *xmlTagEdit) error {
			switch string(name) {
			case "from":
				inFrom = false
			case "to":
				inTo = false
			}
			return nil
		},
	}, nil
}

type styleKey struct {
	base   int
	format string
}

type styleDeriver struct {
	plan      *templateStylesPlan
	indexes   map[styleKey]int
	formatIDs map[string]int
	xfs       []string
	formats   []derivedNumberFormat
	runFonts  map[int]*runFont
}

func newStyleDeriver(plan *templateStylesPlan) *styleDeriver {
	return &styleDeriver{plan: plan, indexes: map[styleKey]int{}, formatIDs: map[string]int{}}
}

func (d *styleDeriver) derive(base int, formatCode string) (int, error) {
	styles := d.plan
	if styles == nil {
		return base, nil
	}
	key := styleKey{base, formatCode}
	if known, found := d.indexes[key]; found {
		return known, nil
	}
	raw, found := styles.rawXf[base]
	if !found {
		return base, nil
	}
	if styles.cellXfCount+len(d.xfs) >= maxTemplateCellXfs {
		return 0, errTemplateStyleLimit
	}
	formatID, known := d.formatIDs[formatCode]
	if !known {
		formatID = styles.maxNumberFormat + 1 + len(d.formats)
		d.formatIDs[formatCode] = formatID
		d.formats = append(d.formats, derivedNumberFormat{id: formatID, code: formatCode})
	}
	d.xfs = append(d.xfs, derivedXfXML(raw, formatID))
	index := styles.cellXfCount + len(d.xfs) - 1
	d.indexes[key] = index
	return index, nil
}

func (d *styleDeriver) styleFor(base int, format string, isNumber bool) (int, error) {
	if (format != defaultDateFormat && format != defaultDateTimeFormat) || !isNumber {
		return base, nil
	}
	if d.plan == nil || d.plan.dates.isDate(base) {
		return base, nil
	}
	return d.derive(base, format)
}
