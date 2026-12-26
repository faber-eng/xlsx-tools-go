package xlsx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type excelComment struct {
	Address string `json:"address"`
	Text    string `json:"text"`
	Author  string `json:"author"`
	Visible bool   `json:"visible"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
}

type excelCommentSheet struct {
	Sheet    string         `json:"sheet"`
	Count    int            `json:"count"`
	Comments []excelComment `json:"comments"`
}

type excelCommentFixture struct {
	File   string               `json:"file"`
	Sheets []*excelCommentSheet `json:"sheets"`
}

type excelNote struct {
	text    string
	runs    []TextRun
	author  string
	width   int
	height  int
	visible bool
}

func newExcelSheet(name string) *excelCommentSheet {
	return &excelCommentSheet{Sheet: name, Comments: []excelComment{}}
}

func (s *excelCommentSheet) expect(row, column int, note excelNote) {
	text := note.text
	for _, run := range note.runs {
		text += run.text
	}
	width, height := note.width, note.height
	if width == 0 {
		width = defaultCommentWidth
	}
	if height == 0 {
		height = defaultCommentHeight
	}
	address := string(appendCellReference(nil, row, column))
	s.Comments = append(s.Comments, excelComment{Address: address, Text: text, Author: note.author, Visible: note.visible, Width: width, Height: height})
}

func (note excelNote) build() CommentNote {
	built := Comment(note.text)
	if note.runs != nil {
		built = RichComment(note.runs...)
	}
	built = built.WithAuthor(note.author).WithSize(note.width, note.height)
	if note.visible {
		built = built.Visible()
	}
	return built
}

func (s *excelCommentSheet) note(row, column int, value Value, note excelNote) Cell {
	s.Count++
	s.expect(row, column, note)
	return Cell{Value: note.build().On(value)}
}

func excelBasic(t *testing.T, writer *Writer) []*excelCommentSheet {
	sheet := newExcelSheet("Sheet1")
	runs := []TextRun{Run("Pay "), Run("before ").Bold(), Run("Friday").Color("#c00000").FontSize(14), Run(" _x0041_")}
	link := Comment("On a link").WithSize(20, 20).OnLink(Link("https://example.com/").WithText(Text("link")))
	sheet.Count++
	sheet.expect(2, 0, excelNote{text: "On a link", width: 20, height: 20})
	mustWriteRows(t, writer,
		Row{Header: true, Cells: []Cell{sheet.note(0, 0, Text("Head"), excelNote{text: "On a header", author: "Ann"}), {Value: Text("B")}, {Value: Text("C")}}},
		noteRow(
			sheet.note(1, 0, Int(42), excelNote{text: "Check this value", author: "Ann", width: 240, height: 120}),
			sheet.note(1, 1, Text("text"), excelNote{text: "a_x0041_b and _x005F_ and _x0000_", author: "Au_x0041_thor"}),
			sheet.note(1, 2, Date(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)), excelNote{runs: runs, author: `Ben & <Co> "x" ]]>`}),
			sheet.note(1, 3, Formula("1+1").WithResult(Int(2)).Value(), excelNote{text: "line one\nline two & <b> \"q\" ]]>", visible: true}),
		),
		noteRow(
			Cell{Value: link},
			sheet.note(2, 1, RichText(Run("rich ").Italic(), Run("cell")), excelNote{text: "On rich text", width: 1000, height: 1000}),
			sheet.note(2, 2, Empty(), excelNote{text: "On an empty cell"}),
		),
	)
	mustWrite(t, writer.WriteChunk(`<tr><td data-comment="From HTML" data-comment-author="Cy" data-comment-width="200" data-comment-height="60">h</td>`+
		`<td colspan="2" rowspan="2" data-comment="On an area">area</td></tr><tr><td>x</td></tr>`))
	sheet.Count += 2
	sheet.expect(3, 0, excelNote{text: "From HTML", author: "Cy", width: 200, height: 60})
	sheet.expect(3, 1, excelNote{text: "On an area"})
	return []*excelCommentSheet{sheet}
}

func excelTallRows(t *testing.T, writer *Writer) []*excelCommentSheet {
	sheet := newExcelSheet("Sheet1")
	long := Cell{Value: Text(strings.Repeat("word ", 400))}
	mustWriteRows(t, writer,
		noteRow(sheet.note(0, 0, Text("tall rows follow"), excelNote{text: "Before tall rows", width: 300, height: 500}), Cell{Value: Text("b")}),
		noteRow(long),
		noteRow(Cell{Value: Text("big"), Style: Style{FontSize: 100}}),
		noteRow(long),
	)
	mustWriteRows(t, writer,
		noteRow(
			sheet.note(4, 0, Text("before a gap"), excelNote{text: "Before a gap", height: 400}),
			sheet.note(4, 1, Text("narrow"), excelNote{text: "On a narrow column", width: 500}),
		),
		Row{SkipRows: 7, Cells: []Cell{{Value: Text("after the gap"), Style: Style{FontSize: 60}}}},
		noteRow(sheet.note(13, 0, Text("last written row"), excelNote{text: "Ends after the data", width: 90, height: 333})),
	)
	return []*excelCommentSheet{sheet}
}

func excelLastColumnRow(row int, sheet *excelCommentSheet, note excelNote) Row {
	cells := make([]Cell, maxColumns)
	cells[maxColumns-1] = sheet.note(row, maxColumns-1, Text("XFD"), note)
	return Row{Sparse: true, Cells: cells}
}

func excelEdges(t *testing.T, writer *Writer) []*excelCommentSheet {
	sheet := newExcelSheet("Sheet1")
	mustWriteRows(t, writer, excelLastColumnRow(0, sheet, excelNote{text: "In the last column", width: 300, height: 100}))
	tall := func(size float64) Row { return noteRow(Cell{Value: Text("tall"), Style: Style{FontSize: size}}) }
	mustWriteRows(t, writer,
		Row{SkipRows: MaxRows - 1 - 6, Cells: []Cell{sheet.note(1048570, 0, Text("near the end"), excelNote{text: "Near the end", height: 400, width: 200})}},
		tall(60), tall(40), noteRow(Cell{Value: Text("x")}), noteRow(Cell{Value: Text("x")}),
		excelLastColumnRow(1048575, sheet, excelNote{text: "In the last row and column", width: 250, height: 200, visible: true}),
	)
	return []*excelCommentSheet{sheet}
}

func excelLastRow(t *testing.T, writer *Writer) []*excelCommentSheet {
	sheet := newExcelSheet("Sheet1")
	mustWriteRows(t, writer, Row{SkipRows: MaxRows - 1, Cells: []Cell{sheet.note(MaxRows-1, 0, Text("last"), excelNote{text: "Only the last row", height: 1000})}})
	return []*excelCommentSheet{sheet}
}

func excelMany(count, columns, checkedEvery int) func(*testing.T, *Writer) []*excelCommentSheet {
	return func(t *testing.T, writer *Writer) []*excelCommentSheet {
		sheet := newExcelSheet("Sheet1")
		var rows []Row
		for index := 0; index < count; {
			row := index / columns
			var cells []Cell
			for column := 0; column < columns && index < count; column, index = column+1, index+1 {
				note := excelNote{text: "Comment " + strconv.Itoa(index), author: "Author " + strconv.Itoa(index%7)}
				sheet.Count++
				if index%checkedEvery == 0 || index >= count-2 {
					sheet.expect(row, column, note)
				}
				cells = append(cells, Cell{Value: note.build().On(Int(int64(index)))})
			}
			rows = append(rows, Row{Cells: cells})
			if len(rows) == 1000 {
				mustWrite(t, writer.WriteRows(rows))
				rows = rows[:0]
			}
		}
		mustWrite(t, writer.WriteRows(rows))
		return []*excelCommentSheet{sheet}
	}
}

func excelOneSheetDrawings(t *testing.T, writer *Writer) []*excelCommentSheet {
	sheet := newExcelSheet("Sheet1")
	picture := buildPNG(1, 1)
	mustWriteRows(t, writer,
		Row{Header: true, Cells: []Cell{{Value: Text("name")}, {Value: Text("value")}}},
		noteRow(Cell{Value: Text("a")}, sheet.note(1, 1, Int(5), excelNote{text: "With a data bar"})),
		noteRow(sheet.note(2, 0, Text("b"), excelNote{text: "Visible", visible: true}), Cell{Value: Int(7), Image: Image(ImageBytes(picture)).WithSize(40, 40)}),
	)
	mustWrite(t, writer.AddImage(ImageBytes(picture), "D2", WithImageSize(50, 50)))
	mustWrite(t, writer.AddChart("D6", Chart{Type: ChartColumn, Categories: "A2:A3", Series: []ChartSeries{{Values: "B2:B3"}}}))
	return []*excelCommentSheet{sheet}
}

func excelTwoSheetDrawings(t *testing.T, writer *Writer) []*excelCommentSheet {
	picture := buildPNG(1, 1)
	first, second := newExcelSheet("Data"), newExcelSheet("Charts")
	mustWrite(t, writer.AddSheet("Data"))
	mustWriteRows(t, writer, noteRow(Cell{Value: Text("a")}, first.note(0, 1, Int(3), excelNote{text: "On the first sheet"})))
	mustWrite(t, writer.AddSheet("Charts"))
	mustWriteRows(t, writer, noteRow(second.note(0, 0, Text("x"), excelNote{text: "On the second sheet", author: "Ann"})))
	mustWrite(t, writer.AddImage(ImageBytes(picture), "C3", WithImageSize(60, 60)))
	mustWrite(t, writer.AddChart("A6", Chart{Type: ChartLine, DataSheet: "Data", Categories: "A1:A1", Series: []ChartSeries{{Values: "B1:B1"}}}))
	third, fourth := newExcelSheet("Images"), newExcelSheet("More")
	mustWrite(t, writer.AddSheet("Images"))
	mustWrite(t, writer.AddImage(ImageBytes(picture), "A1", WithImageSize(30, 30)))
	mustWrite(t, writer.AddSheet("More"))
	mustWriteRows(t, writer, noteRow(fourth.note(0, 0, Text("y"), excelNote{text: "On the fourth sheet"})))
	return []*excelCommentSheet{first, second, third, fourth}
}

func TestWriteExcelCommentFixtures(t *testing.T) {
	folder := os.Getenv("XLSX_COMMENT_FIXTURES")
	if folder == "" {
		t.Skip("set XLSX_COMMENT_FIXTURES to write the files that conformance/excel/check-comments.ps1 opens")
	}
	mustWrite(t, os.MkdirAll(folder, 0o700))
	widths := func(count int, width float64) []float64 {
		list := make([]float64, count)
		for index := range list {
			list[index] = width
		}
		return list
	}
	files := []struct {
		name    string
		options Options
		write   func(*testing.T, *Writer) []*excelCommentSheet
	}{
		{"basic.xlsx", Options{ColumnWidths: widths(4, 20), RichText: true}, excelBasic},
		{"tall-rows.xlsx", Options{ColumnWidths: []float64{30, 0.1, 0.1, 3, 60, 12}}, excelTallRows},
		{"edges.xlsx", Options{ColumnWidths: []float64{20}, AutoWidth: AutoWidthOff}, excelEdges},
		{"last-row.xlsx", Options{}, excelLastRow},
		{"comments-1025.xlsx", Options{ColumnWidths: widths(5, 8)}, excelMany(1025, 5, 128)},
		{"images-chart-one-sheet.xlsx", Options{Protection: &SheetProtection{}, ConditionalFormats: []ConditionalFormat{DataBarFormat("B2:B", "#638ec6")}}, excelOneSheetDrawings},
		{"images-chart-two-sheets.xlsx", Options{}, excelTwoSheetDrawings},
		{"comments-65536.xlsx", Options{ColumnWidths: widths(4, 8)}, excelMany(65536, 4, 8192)},
	}
	var fixtures []excelCommentFixture
	for _, file := range files {
		writer, err := CreateFile(filepath.Join(folder, file.name), file.options)
		mustWrite(t, err)
		sheets := file.write(t, writer)
		_, err = writer.Close()
		mustWrite(t, err)
		fixtures = append(fixtures, excelCommentFixture{File: file.name, Sheets: sheets})
	}
	manifest, err := json.MarshalIndent(fixtures, "", "  ")
	mustWrite(t, err)
	mustWrite(t, os.WriteFile(filepath.Join(folder, "manifest.json"), manifest, 0o600))
}
