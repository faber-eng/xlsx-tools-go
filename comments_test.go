package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

type foundNote struct {
	ref    string
	author string
	text   string
	xml    string
}

type foundShape struct {
	id      int
	row     int
	column  int
	visible bool
	anchor  []int
}

type foundBox struct {
	row       int
	column    int
	width     int
	height    int
	bottomRow int
}

var (
	authorPattern  = regexp.MustCompile(`(?s)<author>(.*?)</author>`)
	notePattern    = regexp.MustCompile(`(?s)<comment ref="([A-Z0-9]+)" authorId="(\d+)"><text>(.*?)</text></comment>`)
	piecePattern   = regexp.MustCompile(`(?s)<t xml:space="preserve">(.*?)</t>`)
	shapePattern   = regexp.MustCompile(`(?s)<v:shape id="_x0000_s(\d+)"(.*?)</v:shape>`)
	anchorPattern  = regexp.MustCompile(`<x:Anchor>(.*?)</x:Anchor><x:AutoFill>False</x:AutoFill><x:Row>(\d+)</x:Row><x:Column>(\d+)</x:Column>`)
	widthPattern   = regexp.MustCompile(`<col min="(\d+)" max="\d+" width="([^"]+)"`)
	heightPattern  = regexp.MustCompile(`<row r="(\d+)" ht="([^"]+)"`)
	commentPartRun = regexp.MustCompile(`comment|vml|_rels/sheet`)
)

func commentBytes(t testing.TB, options Options, write func(writer *Writer)) []byte {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	mustWrite(t, err)
	write(writer)
	_, err = writer.Close()
	mustWrite(t, err)
	return output.Bytes()
}

func commentParts(t *testing.T, options Options, write func(writer *Writer)) map[string]string {
	t.Helper()
	return textParts(t, commentBytes(t, options, write))
}

func textParts(t *testing.T, file []byte) map[string]string {
	t.Helper()
	parts := map[string]string{}
	for name, content := range unzipParts(t, file) {
		parts[name] = string(content)
	}
	return parts
}

func notesOf(parts map[string]string, sheet int) []foundNote {
	xml := parts["xl/comments"+strconv.Itoa(sheet)+".xml"]
	var authors []string
	for _, match := range authorPattern.FindAllStringSubmatch(xml, -1) {
		authors = append(authors, html.UnescapeString(match[1]))
	}
	var notes []foundNote
	for _, match := range notePattern.FindAllStringSubmatch(xml, -1) {
		id, _ := strconv.Atoi(match[2])
		var text strings.Builder
		for _, piece := range piecePattern.FindAllStringSubmatch(match[3], -1) {
			text.WriteString(html.UnescapeString(piece[1]))
		}
		notes = append(notes, foundNote{ref: match[1], author: authors[id], text: text.String(), xml: match[3]})
	}
	return notes
}

func shapesOf(t testing.TB, parts map[string]string, sheet int) []foundShape {
	t.Helper()
	var shapes []foundShape
	for _, match := range shapePattern.FindAllStringSubmatch(parts["xl/drawings/vmlDrawing"+strconv.Itoa(sheet)+".vml"], -1) {
		id, _ := strconv.Atoi(match[1])
		found := anchorPattern.FindStringSubmatch(match[2])
		if found == nil {
			t.Fatalf("shape without an anchor: %s", match[2])
		}
		shape := foundShape{id: id, visible: strings.Contains(match[2], "<x:Visible/>") && strings.Contains(match[2], "visibility:visible")}
		shape.row, _ = strconv.Atoi(found[2])
		shape.column, _ = strconv.Atoi(found[3])
		for _, number := range strings.Split(found[1], ", ") {
			value, err := strconv.Atoi(number)
			mustWrite(t, err)
			shape.anchor = append(shape.anchor, value)
		}
		shapes = append(shapes, shape)
	}
	return shapes
}

func boxesOf(t testing.TB, parts map[string]string, sheet int) []foundBox {
	t.Helper()
	xml := parts["xl/worksheets/sheet"+strconv.Itoa(sheet)+".xml"]
	widths, heights := map[int]int{}, map[int]int{}
	for _, match := range widthPattern.FindAllStringSubmatch(xml, -1) {
		column, _ := strconv.Atoi(match[1])
		width, _ := strconv.ParseFloat(match[2], 64)
		widths[column-1] = int((math.Round(width*256) + 18) * 7 / 256)
	}
	for _, match := range heightPattern.FindAllStringSubmatch(xml, -1) {
		row, _ := strconv.Atoi(match[1])
		height, _ := strconv.ParseFloat(match[2], 64)
		heights[row-1] = int(math.Floor(math.Round(height*20) / 15))
	}
	sizeOf := func(sizes map[int]int, index, usual int) int {
		if size, found := sizes[index]; found {
			return size
		}
		return usual
	}
	span := func(first, last int, sizes map[int]int, usual int) int {
		total := 0
		for index := first; index < last; index++ {
			total += sizeOf(sizes, index, usual)
		}
		return total
	}
	var boxes []foundBox
	for _, shape := range shapesOf(t, parts, sheet) {
		leftColumn, leftOffset, topRow, topOffset := shape.anchor[0], shape.anchor[1], shape.anchor[2], shape.anchor[3]
		rightColumn, rightOffset, bottomRow, bottomOffset := shape.anchor[4], shape.anchor[5], shape.anchor[6], shape.anchor[7]
		inside := leftOffset >= 0 && leftOffset <= sizeOf(widths, leftColumn, 64) && rightOffset >= 0 && rightOffset <= sizeOf(widths, rightColumn, 64) &&
			topOffset >= 0 && topOffset <= sizeOf(heights, topRow, 20) && bottomOffset >= 0 && bottomOffset <= sizeOf(heights, bottomRow, 20) &&
			bottomRow < MaxRows && rightColumn < maxColumns
		if !inside {
			t.Fatalf("anchor outside the sheet or a cell: %v", shape.anchor)
		}
		boxes = append(boxes, foundBox{
			row: shape.row, column: shape.column, bottomRow: bottomRow,
			width:  span(leftColumn, rightColumn, widths, 64) - leftOffset + rightOffset,
			height: span(topRow, bottomRow, heights, 20) - topOffset + bottomOffset,
		})
	}
	return boxes
}

func commented(note CommentNote, value Value) Cell {
	return Cell{Value: note.On(value)}
}

func noteRow(cells ...Cell) Row {
	return Row{Cells: cells}
}

func refsAndTexts(notes []foundNote) string {
	var list []string
	for _, note := range notes {
		list = append(list, note.ref+"="+note.text)
	}
	return strings.Join(list, " ")
}

func TestACommentKeepsTheValueOfItsCell(t *testing.T) {
	values := []Value{
		Text("text"), Number(42), Date(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)), Bool(true),
		Formula("1+1").WithResult(Number(2)).Value(), RichText(Run("a").Bold(), Run("b")), Empty(),
	}
	build := func(withNotes bool) map[string]string {
		return commentParts(t, Options{Location: time.UTC}, func(writer *Writer) {
			row := Row{}
			for _, value := range values {
				cell := Cell{Value: value}
				if withNotes {
					cell = commented(Comment("n"), value)
				}
				row.Cells = append(row.Cells, cell)
			}
			link := Cell{Value: Text("go"), Link: "https://example.com/"}
			if withNotes {
				link = Cell{Value: Comment("n").OnLink(Link("https://example.com/").WithText(Text("go")))}
			}
			row.Cells = append(row.Cells, link)
			mustWriteRows(t, writer, row)
		})
	}
	with, without := build(true), build(false)
	sheet := strings.Replace(with["xl/worksheets/sheet1.xml"], legacyElement, "", 1)
	if sheet != without["xl/worksheets/sheet1.xml"] || with["xl/workbook.xml"] != without["xl/workbook.xml"] {
		t.Fatalf("a comment changed the cells\nwith: %s\nwithout: %s", sheet, without["xl/worksheets/sheet1.xml"])
	}
	if notes := notesOf(with, 1); len(notes) != len(values)+1 {
		t.Fatalf("%d notes", len(notes))
	}
}

func TestTheCallCopiesTheNote(t *testing.T) {
	runs := []TextRun{Run("run").Bold()}
	note := Comment("first").WithAuthor("Ann").WithSize(100, 50).Visible()
	cells := []Cell{commented(note, Int(1)), commented(RichComment(runs...), Int(2))}
	note = note.WithAuthor("changed").WithSize(900, 900)
	runs[0] = Run("changed")
	parts := commentParts(t, Options{}, func(writer *Writer) { mustWriteRows(t, writer, noteRow(cells...)) })
	notes := notesOf(parts, 1)
	if len(notes) != 2 || notes[0].text != "first" || notes[0].author != "Ann" || notes[1].text != "run" || notes[1].author != "" {
		t.Fatalf("notes %+v", notes)
	}
	if shape := shapesOf(t, parts, 1)[0]; !shape.visible || boxesOf(t, parts, 1)[0].width != 100 || note.author != "changed" {
		t.Fatalf("shape %+v", shape)
	}
}

func TestAWrongCommentIsAnErrorAtTheWriteCall(t *testing.T) {
	one := Comment("n").On(Int(1))
	cases := []struct {
		name string
		cell Cell
		want string
	}{
		{"comment on comment", commented(Comment("n"), one), "comment takes no image and no comment as its value"},
		{"formula result", Cell{Value: Formula("A1").WithResult(one).Value()}, "has a comment"},
		{"link and link", Cell{Value: Comment("n").OnLink(Link("https://example.com/")), Link: "https://example.com/"}, "has a link value and a link"},
		{"bad run", commented(RichComment(Run("a").Color("red")), Int(1)), "color must be a hex color"},
		{"too many runs", commented(RichComment(make([]TextRun, maxRunsPerCell+1)...), Int(1)), "runs at most"},
		{"bad rich value", commented(Comment("n"), RichText(Run("a").FontSize(0.5))), "fontSize must be"},
	}
	for _, size := range []int{19, 1001, -1, math.MaxInt32} {
		cases = append(cases, []struct {
			name string
			cell Cell
			want string
		}{
			{fmt.Sprintf("width %d", size), commented(Comment("n").WithSize(size, 0), Int(1)), "xlsx: The comment width must be a number from 20 to 1000"},
			{fmt.Sprintf("height %d of an empty text", size), commented(Comment("").WithSize(0, size), Int(1)), "xlsx: The comment height must be a number from 20 to 1000"},
		}...)
	}
	for _, testCase := range cases {
		writer, err := NewWriter(io.Discard, Options{})
		mustWrite(t, err)
		err = writer.WriteRows([]Row{noteRow(testCase.cell)})
		if err == nil || !strings.Contains(err.Error(), testCase.want) {
			t.Errorf("%s: %v", testCase.name, err)
		}
		if _, err := writer.Close(); err == nil {
			t.Errorf("%s: Close works after the error", testCase.name)
		}
	}
	writer, err := NewWriter(io.Discard, Options{})
	mustWrite(t, err)
	err = writer.WriteObjects([]map[string]any{{"a": Comment("n")}})
	if err == nil || !strings.Contains(err.Error(), "a comment note needs a value") {
		t.Errorf("a note without a value: %v", err)
	}
}

func TestAnEmptyTextMakesNoComment(t *testing.T) {
	parts := commentParts(t, Options{}, func(writer *Writer) {
		mustWriteRows(t, writer, noteRow(commented(Comment(""), Text("a")), commented(RichComment().WithAuthor("Ann"), Text("b"))))
		mustWrite(t, writer.WriteChunk(`<tr><td data-comment="">c</td><td data-comment-author="Ann" data-comment-width="100">d</td></tr>`))
	})
	for name := range parts {
		if commentPartRun.MatchString(name) {
			t.Errorf("part %s", name)
		}
	}
	if strings.Contains(parts["xl/worksheets/sheet1.xml"], "legacyDrawing") {
		t.Error("legacyDrawing without a comment")
	}
}

func TestEachSizeOfABoxArrives(t *testing.T) {
	sizes := []int{20, 21, 999, 1000}
	parts := commentParts(t, Options{ColumnWidths: []float64{10}}, func(writer *Writer) {
		for _, size := range sizes {
			mustWriteRows(t, writer, noteRow(commented(Comment("n").WithSize(size, size), Int(1))))
		}
	})
	for _, box := range boxesOf(t, parts, 1) {
		if want := sizes[box.row]; box.width != want || box.height != want {
			t.Errorf("box %+v, want %d", box, want)
		}
	}
}

func TestTheBoxHasTheRequestedSizeWithTallRowsGapsNarrowColumnsAndImages(t *testing.T) {
	seed := 1
	random := func(limit int) int {
		seed = seed * 48271 % 2147483647
		return seed % limit
	}
	picture := buildPNG(1, 1)
	for _, options := range []Options{{}, {ColumnWidths: []float64{0.1, 0.1, 80, 0.1, 3}}, {AutoWidth: AutoWidthOff}} {
		options.WidthSampleRows = 50
		wanted := map[string][2]int{}
		parts := commentParts(t, options, func(writer *Writer) {
			rowIndex := 0
			var rows []Row
			for range 300 {
				row := Row{}
				if random(5) == 0 {
					row.SkipRows = 1 + random(30)
				}
				rowIndex += row.SkipRows
				for column := range 6 {
					switch {
					case random(6) == 0:
						width, height := 20+random(981), 20+random(981)
						wanted[fmt.Sprintf("%d,%d", rowIndex, column)] = [2]int{width, height}
						row.Cells = append(row.Cells, commented(Comment("n").WithSize(width, height), Text("v")))
					case random(8) == 0:
						row.Cells = append(row.Cells, Cell{Value: Text(strings.Repeat("word ", random(200))), Style: Style{FontSize: float64(6 + random(60))}})
					default:
						cell := Cell{Value: Text("v")}
						if random(20) == 0 {
							cell.Image = Image(ImageBytes(picture)).WithSize(60, 90)
						}
						row.Cells = append(row.Cells, cell)
					}
				}
				rows = append(rows, row)
				rowIndex++
			}
			mustWrite(t, writer.WriteRows(rows))
		})
		boxes := boxesOf(t, parts, 1)
		if len(boxes) != len(wanted) {
			t.Fatalf("%d boxes, want %d", len(boxes), len(wanted))
		}
		for _, box := range boxes {
			if want := wanted[fmt.Sprintf("%d,%d", box.row, box.column)]; box.width != want[0] || box.height != want[1] {
				t.Fatalf("box %+v, want %v", box, want)
			}
		}
	}
}

func TestEachRowHasTwentyPixelsOrMore(t *testing.T) {
	parts := commentParts(t, Options{MaxRowHeight: 15, AutoWidth: AutoWidthOff}, func(writer *Writer) {
		mustWriteRows(t, writer, noteRow(Cell{Value: Text("")}), noteRow(Cell{Value: Text("a"), Style: Style{FontSize: 1}}))
	})
	for _, match := range heightPattern.FindAllStringSubmatch(parts["xl/worksheets/sheet1.xml"], -1) {
		if height, _ := strconv.ParseFloat(match[2], 64); rowPixels(height) < shortestRow {
			t.Errorf("height %s", match[2])
		}
	}
}

func TestACommentInTheLastColumnGoesToTheLeft(t *testing.T) {
	cells := make([]Cell, maxColumns)
	cells[maxColumns-1] = commented(Comment("n").WithSize(300, 0), Text("XFD"))
	parts := commentParts(t, Options{AutoWidth: AutoWidthOff}, func(writer *Writer) {
		mustWriteRows(t, writer, Row{Sparse: true, Cells: cells})
	})
	shape := shapesOf(t, parts, 1)[0]
	if shape.column != maxColumns-1 || shape.anchor[4] >= maxColumns-1 || shape.anchor[0] >= shape.anchor[4] || boxesOf(t, parts, 1)[0].width != 300 {
		t.Fatalf("shape %+v", shape)
	}
}

func TestACommentInTheLastRowsMovesUp(t *testing.T) {
	parts := commentParts(t, Options{AutoWidth: AutoWidthOff}, func(writer *Writer) {
		tall := func(size float64) Cell { return Cell{Value: Text("tall"), Style: Style{FontSize: size}} }
		mustWriteRows(t, writer,
			Row{SkipRows: MaxRows - 62, Cells: []Cell{tall(60)}},
			Row{SkipRows: 55, Cells: []Cell{commented(Comment("a").WithSize(0, 400), Text("near"))}},
			noteRow(tall(60)), noteRow(tall(30)), noteRow(Cell{Value: Text("x")}), noteRow(Cell{Value: Text("x")}),
			noteRow(commented(Comment("b").WithSize(0, 1000), Text("last"))),
		)
		if writer.RemainingRows() != 0 {
			t.Errorf("%d rows left", writer.RemainingRows())
		}
	})
	got := map[int][2]int{}
	for _, box := range boxesOf(t, parts, 1) {
		got[box.row] = [2]int{box.height, box.bottomRow}
	}
	if len(got) != 2 || got[1048570] != [2]int{400, 1048575} || got[1048575] != [2]int{1000, 1048575} {
		t.Fatalf("boxes %v", got)
	}
}

func TestTextAndAuthorAreCutWithoutHalfACharacter(t *testing.T) {
	cases := []struct {
		length int
		tail   string
		want   int
	}{{32766, "", 32766}, {32767, "", 32767}, {32768, "", 32767}, {32766, "\U0001F600", 32766}, {32765, "\U0001F600", 32767}}
	parts := commentParts(t, Options{AutoWidth: AutoWidthOff}, func(writer *Writer) {
		for _, testCase := range cases {
			mustWriteRows(t, writer, noteRow(commented(Comment(strings.Repeat("t", testCase.length)+testCase.tail), Int(1))))
		}
		var cells []Cell
		for _, author := range []string{strings.Repeat("a", 254), strings.Repeat("a", 255), strings.Repeat("a", 256), strings.Repeat("a", 254) + "\U0001F600"} {
			cells = append(cells, commented(Comment("n").WithAuthor(author), Int(1)))
		}
		mustWriteRows(t, writer, noteRow(cells...))
	})
	notes := notesOf(parts, 1)
	for index, testCase := range cases {
		if got := utf16Length(notes[index].text); got != testCase.want {
			t.Errorf("text %d: %d units, want %d", index, got, testCase.want)
		}
	}
	for index, want := range []int{254, 255, 255, 254} {
		if got := utf16Length(notes[len(cases)+index].author); got != want {
			t.Errorf("author %d: %d units, want %d", index, got, want)
		}
	}
}

func authoredRows(count int) []Row {
	rows := make([]Row, count)
	for index := range rows {
		rows[index] = noteRow(commented(Comment("n").WithAuthor("a"+strconv.Itoa(index)), Int(1)))
	}
	return rows
}

func expectCommentLimit(t testing.TB, err error, message string) {
	t.Helper()
	var limit *WorkbookLimitError
	if !errors.As(err, &limit) || limit.Code != "LIMIT" || !strings.Contains(limit.Message, message) {
		t.Fatalf("want the limit %q, got %v", message, err)
	}
}

func TestASheetHasAtMost1024Authors(t *testing.T) {
	for _, count := range []int{1023, 1024} {
		parts := commentParts(t, Options{}, func(writer *Writer) {
			mustWrite(t, writer.WriteRows(authoredRows(count)))
			mustWrite(t, writer.WriteRows(authoredRows(count)))
			mustWrite(t, writer.AddSheet("two"))
			mustWrite(t, writer.WriteRows(authoredRows(count)))
		})
		if len(notesOf(parts, 2)) != count || strings.Count(parts["xl/comments1.xml"], "<author>") != count {
			t.Errorf("%d authors do not work", count)
		}
	}
	writer, err := NewWriter(io.Discard, Options{})
	mustWrite(t, err)
	expectCommentLimit(t, writer.WriteRows(authoredRows(1025)), "A sheet can have 1024 different comment authors at most.")
}

func manyNotes(count int, note CommentNote) []Row {
	cell := commented(note, Int(1))
	full := make([]Cell, 16)
	for index := range full {
		full[index] = cell
	}
	rows := make([]Row, 0, count/16+1)
	for range count / 16 {
		rows = append(rows, Row{Cells: full})
	}
	if count%16 > 0 {
		rows = append(rows, Row{Cells: full[:count%16]})
	}
	return rows
}

func TestAWorkbookHasAtMost65536Comments(t *testing.T) {
	for _, last := range []int{32767, 32768} {
		parts := commentParts(t, Options{AutoWidth: AutoWidthOff}, func(writer *Writer) {
			mustWrite(t, writer.WriteRows(manyNotes(32768, Comment("n"))))
			mustWrite(t, writer.AddSheet("two"))
			mustWrite(t, writer.WriteRows(manyNotes(last, Comment("n"))))
		})
		if first, second := len(shapesOf(t, parts, 1)), len(shapesOf(t, parts, 2)); first != 32768 || second != last {
			t.Errorf("%d and %d shapes", first, second)
		}
	}
	folder, spools := t.TempDir(), temporaryFolder(t)
	path := filepath.Join(folder, "old.xlsx")
	mustWrite(t, os.WriteFile(path, []byte("old"), 0o600))
	writer, err := CreateFile(path, Options{AutoWidth: AutoWidthOff, TempDir: spools})
	mustWrite(t, err)
	mustWrite(t, writer.WriteRows(manyNotes(32768, Comment("n"))))
	mustWrite(t, writer.AddSheet("two"))
	expectCommentLimit(t, writer.WriteRows(manyNotes(32769, Comment("n"))), "A workbook can have 65536 comments at most.")
	expectOldFileOnly(t, folder, path)
	expectEmptyFolder(t, spools)
}

func expectOldFileOnly(t testing.TB, folder, path string) {
	t.Helper()
	content, err := os.ReadFile(path)
	mustWrite(t, err)
	entries, err := os.ReadDir(folder)
	mustWrite(t, err)
	if string(content) != "old" || len(entries) != 1 {
		t.Fatalf("the old file changed, or %d files are in the folder", len(entries))
	}
}

func TestTheTextsOfAllCommentsHaveAtMost64MiUnits(t *testing.T) {
	shared := Comment(strings.Repeat("s", maxCommentTextUnits))
	free := maxCommentUnits - 2048*maxCommentTextUnits
	write := func(last int) error {
		writer, err := NewWriter(io.Discard, Options{AutoWidth: AutoWidthOff, Compression: CompressionFast})
		mustWrite(t, err)
		rows := make([]Row, 2048)
		for index := range rows {
			rows[index] = noteRow(commented(shared, Int(1)))
		}
		rows = append(rows, noteRow(commented(Comment(strings.Repeat("x", last)), Int(1))))
		if err := writer.WriteRows(rows); err != nil {
			return err
		}
		_, err = writer.Close()
		return err
	}
	mustWrite(t, write(free-1))
	mustWrite(t, write(free))
	expectCommentLimit(t, write(free+1), "The texts of all comments of a workbook can have 67108864 UTF-16 units at most.")
}

func TestTheCommentPartsCountToTheZipLimits(t *testing.T) {
	picture := buildPNG(1, 1)
	build := func(images int) (map[string]string, error) {
		var output bytes.Buffer
		writer, err := NewWriter(&output, Options{})
		mustWrite(t, err)
		cell := commented(Comment("n"), Int(1))
		mustWriteRows(t, writer, noteRow(cell))
		for index := range images {
			data := append(bytes.Clone(picture), strconv.Itoa(index)...)
			if err := writer.AddImage(ImageBytes(data), "A1"); err != nil {
				return nil, err
			}
		}
		for sheet := 2; sheet <= maxSheets; sheet++ {
			if err := writer.AddSheet("s" + strconv.Itoa(sheet)); err != nil {
				return nil, err
			}
			if err := writer.WriteRows([]Row{noteRow(cell)}); err != nil {
				return nil, err
			}
		}
		if _, err := writer.Close(); err != nil {
			return nil, err
		}
		return textParts(t, output.Bytes()), nil
	}
	free := maxZipEntries - (5 + maxSheets + 3*maxSheets + 2) - 2
	parts, err := build(free)
	mustWrite(t, err)
	if len(parts) != maxZipEntries-2 {
		t.Fatalf("%d entries", len(parts))
	}
	_, err = build(free + 1)
	expectCommentLimit(t, err, "zip entries")

	writer, err := NewWriter(io.Discard, Options{maxEntryBytes: 100000, AutoWidth: AutoWidthOff})
	mustWrite(t, err)
	for range 4 {
		mustWriteRows(t, writer, noteRow(commented(Comment(strings.Repeat("x", 30000)), Int(1))))
	}
	_, err = writer.Close()
	expectCommentLimit(t, err, "comments1.xml")
}

func everyCommentFeature(t *testing.T, options Options) map[string]string {
	t.Helper()
	picture := buildPNG(1, 1)
	options.RichText = true
	options.Protection = &SheetProtection{}
	options.ConditionalFormats = []ConditionalFormat{DataBarFormat("B1:B", "#638ec6")}
	return commentParts(t, options, func(writer *Writer) {
		var rows []Row
		for index := range 2000 {
			image := Cell{Value: Text("v")}
			if index%500 == 0 {
				image.Image = Image(ImageBytes(picture))
			}
			note := Comment("long " + strings.Repeat("x", 100) + " " + strconv.Itoa(index))
			rows = append(rows, noteRow(commented(note, RichText(Run("a").Bold())), Cell{Value: Int(int64(index))}, image))
		}
		mustWrite(t, writer.WriteRows(rows))
		mustWrite(t, writer.AddImage(ImageBytes(picture), "E1"))
		mustWrite(t, writer.AddChart("F5", Chart{Type: ChartColumn, Series: []ChartSeries{{Values: "B1:B10"}}}))
		mustWrite(t, writer.AddSheet("two"))
		mustWrite(t, writer.WriteChunk(`<tr><td data-comment="second" data-locked="false" colspan="2">b</td></tr>`))
		mustWrite(t, writer.AddSheet("three"))
		mustWrite(t, writer.AddImage(ImageBytes(picture), "A1"))
	})
}

func TestCommentsWithProtectionConditionalFormatsRichTextImagesAndACharts(t *testing.T) {
	parts := everyCommentFeature(t, Options{})
	assertOrder(t, parts["xl/worksheets/sheet1.xml"], "<sheetProtection ", "<conditionalFormatting ", drawingElement, legacyElement, "</worksheet>")
	assertOrder(t, parts["xl/worksheets/_rels/sheet1.xml.rels"], `Id="rId1"`, `Id="rId2"`, `Id="rId3"`)
	if len(notesOf(parts, 1)) != 2000 || len(notesOf(parts, 2)) != 1 {
		t.Fatal("notes are missing")
	}
	if _, found := parts["xl/comments3.xml"]; found || !strings.Contains(parts["xl/drawings/drawing1.xml"], "<xdr:pic>") {
		t.Fatal("wrong parts")
	}
	for name, content := range parts {
		if strings.HasSuffix(name, ".xml") || strings.HasSuffix(name, ".rels") || strings.HasSuffix(name, ".vml") {
			mustWrite(t, strictXMLProblem([]byte(content)))
		}
	}
	again := everyCommentFeature(t, Options{Async: true})
	if len(again) != len(parts) {
		t.Fatalf("%d parts with Async, %d without", len(again), len(parts))
	}
	for name, content := range parts {
		if again[name] != content {
			t.Errorf("%s differs with Async", name)
		}
	}
}

func TestACommentDoesNotChangeTheCalculatedWidths(t *testing.T) {
	columns := func(first Cell) string {
		parts := commentParts(t, Options{}, func(writer *Writer) {
			mustWriteRows(t, writer, noteRow(first, Cell{Value: Text("second column text")}))
		})
		return regexp.MustCompile(`<cols>.*</cols>`).FindString(parts["xl/worksheets/sheet1.xml"])
	}
	with := columns(commented(Comment(strings.Repeat("a long note ", 50)), Text("abc")))
	if without := columns(Cell{Value: Text("abc")}); with != without || with == "" {
		t.Fatalf("%q and %q", with, without)
	}
}

func TestAPasswordExportHidesTheCommentsInTheTemporaryFiles(t *testing.T) {
	const secret = "Confidential comment text"
	search := func(password string) (found []string, spools int, output []byte) {
		directory := temporaryFolder(t)
		path := filepath.Join(t.TempDir(), "out.xlsx")
		writer, err := CreateFile(path, Options{Password: password, TempDir: directory})
		mustWrite(t, err)
		for index := range 3000 {
			note := Comment(fmt.Sprintf("%s %d", secret, index)).WithAuthor(secret + " author")
			mustWriteRows(t, writer, noteRow(commented(note, Text("v"))))
		}
		for name, content := range filesUnder(t, directory) {
			base := filepath.Base(name)
			if strings.HasPrefix(base, "comments-") || strings.HasPrefix(base, "shapes-") {
				spools++
			}
			if bytes.Contains(content, []byte(secret)) || bytes.Contains(content, []byte("<v:shape")) {
				found = append(found, base)
			}
		}
		_, err = writer.Close()
		mustWrite(t, err)
		expectEmptyFolder(t, directory)
		output, err = os.ReadFile(path)
		mustWrite(t, err)
		return found, spools, output
	}
	found, spools, plain := search("")
	if spools != 2 || len(found) != 2 {
		t.Fatalf("the plain export has %d spools and %v: the search does not work", spools, found)
	}
	found, spools, sealed := search("secret password")
	if spools != 2 || len(found) != 0 {
		t.Fatalf("%d spools, plain text in %v", spools, found)
	}
	want, got := textParts(t, plain), textParts(t, decryptWritten(t, sealed, "secret password").plain)
	for _, name := range []string{"xl/comments1.xml", "xl/drawings/vmlDrawing1.vml"} {
		if got[name] != want[name] || want[name] == "" {
			t.Errorf("%s differs after decryption", name)
		}
	}
}

type fullDisk struct{ left int }

func (f *fullDisk) Write(data []byte) (int, error) {
	f.left -= len(data)
	if f.left < 0 {
		return 0, errors.New("disk full")
	}
	return len(data), nil
}

func TestAbortAndAFailedOutputLeaveNoTemporaryFile(t *testing.T) {
	big := make([]Row, 500)
	for index := range big {
		big[index] = noteRow(commented(Comment(strings.Repeat("x", 1000)), Text("v")))
	}
	for _, async := range []bool{false, true} {
		directory, folder := temporaryFolder(t), t.TempDir()
		path := filepath.Join(folder, "old.xlsx")
		mustWrite(t, os.WriteFile(path, []byte("old"), 0o600))
		writer, err := CreateFile(path, Options{TempDir: directory, Async: async, AutoWidth: AutoWidthOff})
		mustWrite(t, err)
		mustWrite(t, writer.WriteRows(big))
		if len(filesUnder(t, directory)) != 2 {
			t.Fatal("no spool to remove")
		}
		mustWrite(t, writer.Abort(nil))
		expectEmptyFolder(t, directory)
		expectOldFileOnly(t, folder, path)

		for _, room := range []int{0, 3000, 8000, 20000} {
			second, err := NewWriter(&fullDisk{left: room}, Options{TempDir: directory, Async: async, AutoWidth: AutoWidthOff})
			mustWrite(t, err)
			err = second.WriteRows(big)
			if err == nil {
				err = second.AddSheet("two")
			}
			if err == nil {
				err = second.WriteRows(big)
			}
			if err == nil {
				_, err = second.Close()
			}
			if err == nil || !strings.Contains(err.Error(), "disk full") {
				t.Fatalf("room %d: %v", room, err)
			}
			second.Abort(nil)
			expectEmptyFolder(t, directory)
		}
	}
}

func TestATemporaryFolderThatFailsStopsTheExport(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{TempDir: filepath.Join(t.TempDir(), "missing"), AutoWidth: AutoWidthOff})
	mustWrite(t, err)
	err = writer.WriteRows(manyNotes(2000, Comment(strings.Repeat("x", 100))))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%v", err)
	}
}

func TestATemplateRefusesAComment(t *testing.T) {
	source := commentBytes(t, Options{}, func(writer *Writer) {
		mustWriteRows(t, writer, noteRow(Cell{Value: Text("head")}), noteRow(Cell{Value: Text("{{a}}")}), noteRow(Cell{Value: Text("{{total}}")}))
	})
	template := tplMustOpen(t, source, TemplateOptions{})
	defer template.Close()
	one := Comment("n").On(Int(1))
	writes := map[string]func(writer *TemplateWriter) error{
		"rows":   func(writer *TemplateWriter) error { return writer.WriteRows([]Row{noteRow(Cell{Value: one})}) },
		"values": func(writer *TemplateWriter) error { return writer.WriteValues([][]Value{{one}}) },
		"empty text": func(writer *TemplateWriter) error {
			return writer.WriteValues([][]Value{{Comment("").On(Int(1))}})
		},
		"objects": func(writer *TemplateWriter) error { return writer.WriteObjects([]map[string]any{{"a": one}}) },
		"chunk": func(writer *TemplateWriter) error {
			return writer.WriteChunk(`<tr><td data-comment="n">1</td></tr>`)
		},
		"reader": func(writer *TemplateWriter) error {
			return writer.WriteHTML(strings.NewReader(`<tr><td data-comment="n">1</td></tr>`))
		},
	}
	for name, write := range writes {
		writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{Values: map[string]any{"total": 1}})
		mustWrite(t, err)
		err = write(writer)
		if err == nil {
			_, err = writer.Close()
		}
		expectUnsupportedComment(t, name, err)
	}
	_, err := template.NewWriter(io.Discard, TemplateWriterOptions{Values: map[string]any{"total": one}})
	expectUnsupportedComment(t, "value outside the area", err)
}

func expectUnsupportedComment(t testing.TB, name string, err error) {
	t.Helper()
	var failure *TemplateError
	if !errors.As(err, &failure) || failure.Code != TemplateUnsupportedFeature || !strings.Contains(err.Error(), "omment") {
		t.Errorf("%s: %v", name, err)
	}
}

func TestTheCSVWriterRefusesAComment(t *testing.T) {
	writer, err := NewCSVWriter(io.Discard, CSVWriterOptions{})
	mustWrite(t, err)
	err = writer.WriteRow([]Value{Comment("n").On(Int(1))})
	var failure *ConvertError
	if !errors.As(err, &failure) || failure.Code != ConvertBadValue {
		t.Fatalf("%v", err)
	}
}

func TestHTMLCommentsKeepOneMessageForBadSizesOverAllCalls(t *testing.T) {
	var messages []string
	logger := func(message string) {
		if strings.Contains(message, "comment size") {
			messages = append(messages, message)
		}
	}
	parts := commentParts(t, Options{Logger: logger}, func(writer *Writer) {
		mustWrite(t, writer.WriteHeader(`<tr><th data-comment="head" data-comment-width="bad">H</th></tr>`))
		mustWrite(t, writer.WriteChunk(`<tr><td data-comment="chunk" data-comment-height="1001">a</td></tr>`))
		mustWrite(t, writer.WriteHTML(strings.NewReader(`<tr><td data-comment="reader" data-comment-width="19">a</td></tr>`)))
	})
	if len(messages) != 1 || messages[0] != "A comment size must be from 20 to 1000 pixels. The writer uses the default size." {
		t.Fatalf("messages %q", messages)
	}
	if got := refsAndTexts(notesOf(parts, 1)); got != "A1=head A2=chunk A3=reader" {
		t.Fatalf("notes %s", got)
	}
	for _, box := range boxesOf(t, parts, 1) {
		if box.width != defaultCommentWidth || box.height != defaultCommentHeight {
			t.Errorf("box %+v", box)
		}
	}
}

func TestConvertKeepsDataComment(t *testing.T) {
	var output bytes.Buffer
	err := Convert(&output, `<table><tr><td data-comment="one">a</td></tr></table><table><tr><td data-comment="second">b</td></tr></table>`, Options{})
	mustWrite(t, err)
	parts := textParts(t, output.Bytes())
	if got := refsAndTexts(notesOf(parts, 1)); got != "A1=one A2=second" {
		t.Fatalf("notes %s", got)
	}
}

func TestASkippedImageWithACommentShowsItsAltText(t *testing.T) {
	parts := commentParts(t, Options{}, func(writer *Writer) {
		mustWrite(t, writer.WriteChunk(`<tr><td data-comment="n"><img src="data:image/png;base64,AAAA" alt="no picture"></td></tr>`))
		cell := commented(Comment("m"), Empty())
		cell.Image = Image(ImageBytes([]byte("bad"))).WithAlt("also none")
		mustWriteRows(t, writer, noteRow(cell))
	})
	assertContains(t, parts["xl/worksheets/sheet1.xml"], ">no picture</t>", ">also none</t>")
	if got := refsAndTexts(notesOf(parts, 1)); got != "A1=n A2=m" {
		t.Fatalf("notes %s", got)
	}
}
