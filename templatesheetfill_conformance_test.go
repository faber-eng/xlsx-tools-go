package xlsx

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type sheetConformanceWrite struct {
	Area    *string          `json:"area"`
	Count   int              `json:"count"`
	Objects []map[string]any `json:"objects"`
}

type sheetConformanceCase struct {
	templateCaseFile
	Values map[string]any          `json:"values"`
	Writes []sheetConformanceWrite `json:"writes"`
}

type sheetConformanceDriver struct {
	blockBytes int
	t          *testing.T
	plan       *templatePlan
	set        *planSet
	values     map[string]any
	rows       [][]map[string]any
	input      map[string][]byte
}

func (d *sheetConformanceDriver) cellOf(value any) gridCell {
	switch typed := value.(type) {
	case float64:
		return gridCell{kind: kindNumber, number: typed}
	case bool:
		return gridCell{kind: kindBoolean, flag: typed}
	case string:
		return gridCell{kind: kindText, text: typed}
	}
	return gridCell{kind: kindEmpty}
}

func (d *sheetConformanceDriver) appendCell(dst []byte, column, rowNumber, style int, cell gridCell, numbers *rowNumbers) []byte {
	if cell.kind == kindNumber {
		numbers.format(column-1, cell.number)
	}
	return appendCellXML(dst, appendColumnName(nil, column-1), strconv.AppendInt(nil, int64(rowNumber), 10), style, &cell, numbers, column-1)
}

func (d *sheetConformanceDriver) areaRows(areaIndex int, tag rowTagParts, output io.Writer) {
	area := &d.plan.areas[areaIndex]
	rows := d.rows[areaIndex]
	columnKeys := make([]string, area.lastColumn-area.firstColumn+1)
	for key, slots := range area.keySlots {
		for _, slot := range slots {
			cell := area.cells[slot]
			if cell.column >= area.firstColumn && cell.column <= area.lastColumn {
				columnKeys[cell.column-area.firstColumn] = key
			}
		}
	}
	formulas := make([]compiledFormula, len(area.cells))
	for position, cell := range area.cells {
		if cell.kind != cellFormula {
			continue
		}
		moved, err := d.set.move(cell.formula.text, moveOptions{
			owner: area.sheetIndex, where: describeCell(area.sheetName, area.row, cell.column), inside: areaIndex, template: true,
		})
		if err != nil {
			d.t.Fatal(err)
		}
		formulas[position] = compileFormula(moved)
	}
	offset := d.set.offsetOf(areaIndex)
	count := max(len(rows), 1)
	var numbers rowNumbers
	width := 0
	for _, cell := range area.cells {
		width = max(width, cell.column)
	}
	for index := 0; index < count; index++ {
		rowNumber := area.row + offset + index
		var object map[string]any
		if index < len(rows) {
			object = rows[index]
		}
		xml := []byte{}
		numbers.reset(width)
		for position, cell := range area.cells {
			reference := string(appendColumnName(nil, cell.column-1)) + strconv.Itoa(rowNumber)
			var given any
			if cell.column >= area.firstColumn && cell.column <= area.lastColumn && columnKeys[cell.column-area.firstColumn] != "" {
				given = object[columnKeys[cell.column-area.firstColumn]]
			}
			if given == "" {
				given = nil
			}
			if given != nil {
				xml = d.appendCell(xml, cell.column, rowNumber, cell.style, d.cellOf(given), &numbers)
				continue
			}
			switch cell.kind {
			case cellFormula:
				text := appendShifted(nil, formulas[position], index, 0)
				grid := gridCell{kind: kindEmpty, formula: string(text)}
				if cell.arrayCell {
					grid.array = &arrayFormula{rangeText: reference}
				}
				xml = d.appendCell(xml, cell.column, rowNumber, cell.style, grid, &numbers)
			case cellConstant:
				xml = append(xml, `<c r="`+reference+`" s="`+strconv.Itoa(cell.style)+`"`+cell.attributes+`>`+cell.body+`</c>`...)
			default:
				xml = append(xml, `<c r="`+reference+`" s="`+strconv.Itoa(cell.style)+`"/>`...)
			}
		}
		head := tag.prefix + strconv.Itoa(rowNumber) + tag.suffix
		xml = append(appendPrefixedElements([]byte(head), string(xml), tag.childPrefix), "</"+tag.name+">"...)
		if _, err := output.Write(xml); err != nil {
			d.t.Fatal(err)
		}
	}
	d.set.setExtra(areaIndex, count-1)
}

func (d *sheetConformanceDriver) optionsOf(sheetIndex int) sheetFillOptions {
	blockBytes := d.blockBytes
	plan := d.plan
	options := sheetFillOptions{
		sheetName:      plan.sheets[sheetIndex].name,
		partName:       plan.sheets[sheetIndex].part,
		scanBlockBytes: blockBytes,
		getPlan:        func() (*rowInsertPlan, error) { return d.set.planOf(sheetIndex) },
		moveFormula: func(text string, where func() string, rule bool) (string, error) {
			return d.set.move(text, moveOptions{owner: sheetIndex, where: where(), inside: -1, rule: rule})
		},
		maxExpandedChars: plan.maxUncompressed,
		addedMergeCount:  func() int { return 0 },
		writeAddedMerges: func(io.Writer, string) error { return nil },
	}
	if markers := plan.markerSheets[sheetIndex]; len(markers) > 0 {
		options.markers = map[int64]markerCell{}
		for _, marker := range markers {
			options.markers[markerKey(marker.row, marker.column)] = marker
		}
		options.markerXML = func(marker markerCell, row int) (string, error) {
			var cell gridCell
			if value, has := d.values[marker.key]; has && value != nil {
				cell = d.cellOf(value)
			}
			var numbers rowNumbers
			numbers.reset(marker.column)
			return string(d.appendCell(nil, marker.column, row, marker.style, cell, &numbers)), nil
		}
	}
	for _, sheet := range plan.areaSheets {
		if sheet.sheetIndex != sheetIndex {
			continue
		}
		sheetPlan := sheet
		options.farMerges = sheetPlan.farMerges
		options.farValidations = sheetPlan.farValidations
		options.hyperlinkCount = sheetPlan.hyperlinkCount
		options.hyperlinkRanges = sheetPlan.hyperlinkRanges
		options.hyperlinksLost = sheetPlan.hyperlinkRangesLost
		options.mergeCount = sheetPlan.mergeCount
		for _, areaIndex := range sheetPlan.areas {
			area := plan.areas[areaIndex]
			options.areas = append(options.areas, sheetFillArea{row: area.row, exists: area.rowExists, previousRow: area.previousRow, sharedMasters: area.sharedMasters})
			options.templateMergeCount += len(area.merges)
		}
		options.addedMergeCount = func() int {
			total := 0
			for _, areaIndex := range sheetPlan.areas {
				total += max(len(d.rows[areaIndex]), 1) * len(plan.areas[areaIndex].merges)
			}
			return total
		}
		options.writeAddedMerges = func(output io.Writer, prefix string) error {
			var piece strings.Builder
			for _, areaIndex := range sheetPlan.areas {
				area := plan.areas[areaIndex]
				extra := max(len(d.rows[areaIndex]), 1) - 1
				for k := 0; k <= extra; k++ {
					row := area.row + d.set.offsetOf(areaIndex) + k
					for _, merge := range area.merges {
						piece.WriteString(`<` + qualifiedElementName(prefix, "mergeCell") + ` ref="` + string(appendColumnName(nil, merge.first-1)) + strconv.Itoa(row) + ":" + string(appendColumnName(nil, merge.last-1)) + strconv.Itoa(row) + `"/>`)
					}
				}
			}
			_, err := io.WriteString(output, piece.String())
			return err
		}
	}
	return options
}

func (d *sheetConformanceDriver) runAreaSheet(sheetIndex int) string {
	part := d.plan.sheets[sheetIndex].part
	fill := newSheetFill(d.optionsOf(sheetIndex))
	var output bytes.Buffer
	run := newSheetRun(blockedSource(d.input[part], d.blockBytes), fill, part, &output)
	defer run.close()
	for {
		step, more, err := run.advance()
		if err != nil {
			d.t.Fatal(err)
		}
		if !more {
			break
		}
		d.areaRows(step.index, step.tag, step.output)
	}
	return output.String()
}

func (d *sheetConformanceDriver) runPlainSheet(sheetIndex int) string {
	part := d.plan.sheets[sheetIndex].part
	var output bytes.Buffer
	fill := newSheetFill(d.optionsOf(sheetIndex))
	rewriter := newXMLRewriter(fill.handler(), part, &output)
	rewriter.scanner.minFill = d.blockBytes
	if err := rewriter.run(blockedSource(d.input[part], d.blockBytes)); err != nil {
		d.t.Fatal(err)
	}
	return output.String()
}

var sheetFillWriterOnlyCases = map[string]bool{"table-r1": true, "table-r3": true, "date-utc-r3": true, "empty-string-keeps-write-rows": true, "empty-string-with-formula-or-link": true, "tail-after-added-merges": true, "tail-without-merges": true}

func TestTemplateSheetFillConformance(t *testing.T) {
	root := filepath.Join("testdata", "conformance", "template")
	folders, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	compared := 0
	for _, folder := range folders {
		base := filepath.Join(root, folder.Name())
		if _, statErr := os.Stat(filepath.Join(base, "result.json")); statErr != nil {
			continue
		}
		t.Run(folder.Name(), func(t *testing.T) {
			if sheetFillWriterOnlyCases[folder.Name()] || strings.HasPrefix(folder.Name(), "prefix-") {
				t.Skip("TestTemplateConformance covers this case: it needs the table key match or a date style")
			}
			var info sheetConformanceCase
			readTemplateJSON(t, filepath.Join(base, "case.json"), &info)
			source, err := os.ReadFile(filepath.Join(base, "input.xlsx"))
			if err != nil {
				t.Fatal(err)
			}
			template, err := OpenTemplateReader(bytes.NewReader(source), int64(len(source)), templateOptionsOfCase(info.templateCaseFile), templateOpenOptionsOfCase(info.templateCaseFile)...)
			if err != nil {
				t.Fatal(err)
			}
			defer template.Close()
			choices, err := deriveAreas(template.base, info.Values)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := analyzeAreas(template.base, choices)
			if err != nil {
				t.Fatal(err)
			}
			planAreas := make([]planArea, len(plan.areas))
			for index, area := range plan.areas {
				planAreas[index] = planArea{sheetIndex: area.sheetIndex, row: area.row}
			}
			for _, blockBytes := range []int{1, 2, 3, 7, 64, 0} {
				driver := &sheetConformanceDriver{
					blockBytes: blockBytes,
					t:          t, plan: plan, values: info.Values, input: map[string][]byte{},
					set:  newPlanSet(planAreas, plan.sheets, newHiddenNames(plan.firstHiddenName)),
					rows: make([][]map[string]any, len(plan.areas)),
				}
				for _, write := range info.Writes {
					index := 0
					if write.Area != nil {
						for position, area := range plan.areas {
							if area.name == *write.Area {
								index = position
							}
						}
					}
					driver.rows[index] = append(driver.rows[index], write.Objects...)
				}
				reader, err := zip.NewReader(bytes.NewReader(source), int64(len(source)))
				if err != nil {
					t.Fatal(err)
				}
				for _, file := range reader.File {
					handle, err := file.Open()
					if err != nil {
						t.Fatal(err)
					}
					data, err := io.ReadAll(handle)
					handle.Close()
					if err != nil {
						t.Fatal(err)
					}
					driver.input[file.Name] = data
				}
				rewritten := map[int]string{}
				for _, sheet := range plan.areaSheets {
					rewritten[sheet.sheetIndex] = driver.runAreaSheet(sheet.sheetIndex)
				}
				for index, sheet := range plan.sheets {
					if _, done := rewritten[index]; done || sheet.part == "" {
						continue
					}
					_, forced := plan.markerSheets[index]
					if plan.candidateParts[jsToLower(sheet.part)] == "sheet" || forced {
						rewritten[index] = driver.runPlainSheet(index)
					}
				}
				if len(rewritten) == 0 {
					t.Fatal("no sheet was rewritten")
				}
				expectedParts, err := filepath.Glob(filepath.Join(base, "parts", "xl", "worksheets", "*.xml"))
				if err != nil {
					t.Fatal(err)
				}
				if len(expectedParts) != len(rewritten) {
					t.Fatalf("npm wrote %d sheet parts, the test rewrote %d", len(expectedParts), len(rewritten))
				}
				for index, got := range rewritten {
					want, err := os.ReadFile(filepath.Join(base, "parts", filepath.FromSlash(plan.sheets[index].part)))
					if err != nil {
						t.Fatal(err)
					}
					if got != string(want) {
						t.Fatalf("sheet part %s differs\n got: %s\nwant: %s", plan.sheets[index].part, got, want)
					}
					compared++
				}
			}
		})
	}
	if compared == 0 {
		t.Fatal("no sheet part was compared")
	}
}

func blockedSource(data []byte, blockBytes int) io.Reader {
	if blockBytes == 0 {
		blockBytes = 1 << 20
	}
	return &blockReader{data: data, size: blockBytes}
}
