package xlsx

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	shapesPerBlock  = 1024
	shortestRow     = 20
	commentTop      = 2
	commentSideStep = 15
	firstTailRow    = MaxRows - 64

	commentsOpening = xmlDeclaration + `<comments xmlns="` + spreadsheetNamespace + `"><authors>`
	commentsEnding  = `</commentList></comments>`
	vmlOpening      = `<xml xmlns:v="urn:schemas-microsoft-com:vml" xmlns:o="urn:schemas-microsoft-com:office:office" xmlns:x="urn:schemas-microsoft-com:office:excel"><o:shapelayout v:ext="edit"><o:idmap v:ext="edit" data="`
	vmlShapeType    = `"/></o:shapelayout><v:shapetype id="_x0000_t202" coordsize="21600,21600" o:spt="202" path="m,l,21600r21600,l21600,xe"><v:stroke joinstyle="miter"/><v:path gradientshapeok="t" o:connecttype="rect"/></v:shapetype>`
	vmlEnding       = `</xml>`
	vmlShapeBody    = `" fillcolor="#ffffe1" o:insetmode="auto"><v:fill color2="#ffffe1"/><v:shadow on="t" color="black" obscured="t"/><v:path o:connecttype="none"/><v:textbox style="mso-direction-alt:auto"><div style="text-align:left"/></v:textbox><x:ClientData ObjectType="Note"><x:SizeWithCells/><x:Anchor>`
)

type queuedComment struct {
	row     int
	end     int
	column  int32
	width   uint16
	height  uint16
	visible bool
}

type commentSheet struct {
	list            textSpool
	shapes          textSpool
	firstShapeBlock int
	count           int
	emitted         int
	authorIDs       map[string]int
	authors         []string
	queue           []queuedComment
	lowestEnd       int
	top             int
	nextRow         int
	edges           []int32
	tailHeights     []uint16
}

func (c *commentSheet) nextShapeBlock() int {
	if c.count == 0 {
		return c.firstShapeBlock
	}
	return (c.firstShapeBlock*shapesPerBlock+c.count)/shapesPerBlock + 1
}

func (c *commentSheet) authorID(author string) (int, error) {
	if id, found := c.authorIDs[author]; found {
		return id, nil
	}
	id := len(c.authors)
	if id >= maxAuthorsPerSheet {
		return 0, newWorkbookLimitError(fmt.Sprintf("A sheet can have %d different comment authors at most.", maxAuthorsPerSheet))
	}
	if c.authorIDs == nil {
		c.authorIDs = make(map[string]int)
	}
	owned := strings.Clone(author)
	c.authorIDs[owned] = id
	c.authors = append(c.authors, owned)
	return id, nil
}

func (c *commentSheet) add(note *resolvedNote, row, column int, widths []float64) error {
	authorID, err := c.authorID(note.author)
	if err != nil {
		return err
	}
	text := append(c.list.pending, `<comment ref="`...)
	text = appendCellReference(text, row, column)
	text = append(text, `" authorId="`...)
	text = strconv.AppendInt(text, int64(authorID), 10)
	text = append(text, `"><text>`...)
	if note.runs == nil {
		text = append(text, `<t xml:space="preserve">`...)
		text = appendExcelText(text, note.text)
		text = append(text, "</t>"...)
	} else {
		var style Style
		font := cellRunFont(&style)
		text = appendRunsContent(text, "", note.text, note.runs, &font, true)
	}
	c.list.pending = append(text, "</text></comment>"...)
	if err := c.list.flushWhenFull(); err != nil {
		return err
	}
	c.count++
	if c.edges == nil {
		c.edges = columnEdges(widths)
	}
	if len(c.queue) == 0 {
		c.top = 0
		c.nextRow = row
	}
	end := c.top + (row-c.nextRow)*shortestRow + commentTop + note.height
	if len(c.queue) == 0 || end < c.lowestEnd {
		c.lowestEnd = end
	}
	c.queue = append(c.queue, queuedComment{row: row, end: end, column: int32(column), width: uint16(note.width), height: uint16(note.height), visible: note.visible})
	return nil
}

func (c *commentSheet) addRow(row, pixels int) error {
	if row >= firstTailRow {
		if c.tailHeights == nil {
			c.tailHeights = make([]uint16, MaxRows-firstTailRow)
		}
		c.tailHeights[row-firstTailRow] = uint16(pixels)
	}
	if len(c.queue) == 0 {
		return nil
	}
	if row > c.nextRow {
		if err := c.advance(row-c.nextRow, shortestRow); err != nil {
			return err
		}
	}
	return c.advance(1, pixels)
}

func (c *commentSheet) advance(rows, pixels int) error {
	limit := c.top + rows*pixels
	if len(c.queue) > 0 && c.lowestEnd < limit {
		kept := c.queue[:0]
		lowest := 0
		for _, waiting := range c.queue {
			if waiting.end < limit {
				below := (waiting.end - c.top) / pixels
				if err := c.emit(&waiting, waiting.row, commentTop, c.nextRow+below, waiting.end-c.top-below*pixels); err != nil {
					return err
				}
				continue
			}
			if len(kept) == 0 || waiting.end < lowest {
				lowest = waiting.end
			}
			kept = append(kept, waiting)
		}
		c.queue = kept
		c.lowestEnd = lowest
	}
	c.top = limit
	c.nextRow += rows
	return nil
}

func (c *commentSheet) finish() error {
	if len(c.queue) == 0 {
		return nil
	}
	if err := c.advance(MaxRows-c.nextRow, shortestRow); err != nil {
		return err
	}
	for index := range c.queue {
		if err := c.emitInLastRows(&c.queue[index]); err != nil {
			return err
		}
	}
	c.queue = nil
	return nil
}

func (c *commentSheet) rowPixelsAt(row int) int {
	if row >= firstTailRow && c.tailHeights != nil {
		if height := c.tailHeights[row-firstTailRow]; height != 0 {
			return int(height)
		}
	}
	return shortestRow
}

func (c *commentSheet) emitInLastRows(waiting *queuedComment) error {
	bottomRow := MaxRows - 1
	remaining := int(waiting.height)
	topRow := bottomRow
	for c.rowPixelsAt(topRow) < remaining {
		remaining -= c.rowPixelsAt(topRow)
		topRow--
	}
	return c.emit(waiting, topRow, c.rowPixelsAt(topRow)-remaining, bottomRow, c.rowPixelsAt(bottomRow))
}

func (c *commentSheet) emit(waiting *queuedComment, topRow, topOffset, bottomRow, bottomOffset int) error {
	column := int(waiting.column)
	width := int(waiting.width)
	left := edgeOf(c.edges, column+1) + commentSideStep
	if left+width > edgeOf(c.edges, maxColumns) {
		left = max(0, edgeOf(c.edges, column)-commentSideStep-width)
	}
	leftColumn := findColumn(c.edges, left)
	rightColumn := findColumn(c.edges, left+width)
	visibility := "hidden"
	if waiting.visible {
		visibility = "visible"
	}
	c.emitted++
	shape := append(c.shapes.pending, `<v:shape id="_x0000_s`...)
	shape = strconv.AppendInt(shape, int64(c.firstShapeBlock*shapesPerBlock+c.emitted), 10)
	shape = append(shape, `" type="#_x0000_t202" style="position:absolute;visibility:`...)
	shape = append(shape, visibility...)
	shape = append(shape, vmlShapeBody...)
	anchor := [...]int{
		leftColumn, left - edgeOf(c.edges, leftColumn), topRow, topOffset,
		rightColumn, left + width - edgeOf(c.edges, rightColumn), bottomRow, bottomOffset,
	}
	for index, value := range anchor {
		if index > 0 {
			shape = append(shape, ", "...)
		}
		shape = strconv.AppendInt(shape, int64(value), 10)
	}
	shape = append(shape, `</x:Anchor><x:AutoFill>False</x:AutoFill><x:Row>`...)
	shape = strconv.AppendInt(shape, int64(waiting.row), 10)
	shape = append(shape, `</x:Row><x:Column>`...)
	shape = strconv.AppendInt(shape, int64(column), 10)
	shape = append(shape, `</x:Column>`...)
	if waiting.visible {
		shape = append(shape, `<x:Visible/>`...)
	}
	c.shapes.pending = append(shape, `</x:ClientData></v:shape>`...)
	return c.shapes.flushWhenFull()
}

func columnEdges(widths []float64) []int32 {
	edges := make([]int32, min(len(widths), maxColumns)+1)
	for column := 1; column < len(edges); column++ {
		edges[column] = edges[column-1] + int32(columnPixels(widths[column-1]))
	}
	return edges
}

func edgeOf(edges []int32, column int) int {
	last := len(edges) - 1
	if column <= last {
		return int(edges[column])
	}
	return int(edges[last]) + (column-last)*defaultColumnPixels
}

func findColumn(edges []int32, x int) int {
	low, high := 0, maxColumns-1
	for low < high {
		middle := (low + high + 1) >> 1
		if edgeOf(edges, middle) <= x {
			low = middle
		} else {
			high = middle - 1
		}
	}
	return low
}

func (c *commentSheet) writeComments(output io.Writer) error {
	header := []byte(commentsOpening)
	for _, author := range c.authors {
		header = append(header, "<author>"...)
		header = appendExcelText(header, author)
		header = append(header, "</author>"...)
	}
	header = append(header, "</authors><commentList>"...)
	return c.list.writeTo(output, string(header), commentsEnding)
}

func (c *commentSheet) writeShapes(output io.Writer) error {
	header := []byte(vmlOpening)
	header = strconv.AppendInt(header, int64(c.firstShapeBlock), 10)
	for block := c.firstShapeBlock + 1; block < c.nextShapeBlock(); block++ {
		header = append(header, ',')
		header = strconv.AppendInt(header, int64(block), 10)
	}
	header = append(header, vmlShapeType...)
	return c.shapes.writeTo(output, string(header), vmlEnding)
}

func (c *commentSheet) close() error {
	c.queue = nil
	return errors.Join(c.list.close(), c.shapes.close())
}
