package xlsx

import (
	"bytes"
	"errors"
	"io"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

const htmlBlockSize = 64 * 1024

var writerAttributeTags = []string{"tr", "td", "th", "a", "img"}

var tableStructureTags = map[string]bool{"table": true, "thead": true, "tbody": true, "tfoot": true, "tr": true, "td": true, "th": true}

const (
	attributeStyle uint16 = 1 << iota
	attributeClass
	attributeColspan
	attributeRowspan
	attributeDataFormat
	attributeDataType
	attributeDataValue
	attributeDataFormula
	attributeDataList
	attributeHref
	attributeSrc
	attributeWidth
	attributeHeight
	attributeAlt
	attributeDataLocked
)

type tagAttributes struct {
	seen        uint16
	locked      Lock
	style       string
	class       string
	colspan     string
	rowspan     string
	dataFormat  string
	dataType    string
	dataValue   string
	dataFormula string
	dataList    string
	href        string
	src         string
	width       string
	height      string
	alt         string
	note        *noteAttributes
}

type noteAttributes struct {
	seen   uint16
	text   string
	author string
	width  string
	height string
}

func (a *tagAttributes) has(attribute uint16) bool {
	return a.seen&attribute != 0
}

func (a *tagAttributes) set(attribute uint16, field *string, value []byte) {
	if a.has(attribute) {
		return
	}
	a.seen |= attribute
	*field = string(value)
}

func (a *tagAttributes) read(key, value []byte) {
	switch string(key) {
	case "style":
		a.set(attributeStyle, &a.style, value)
	case "class":
		a.set(attributeClass, &a.class, value)
	case "colspan":
		a.set(attributeColspan, &a.colspan, value)
	case "rowspan":
		a.set(attributeRowspan, &a.rowspan, value)
	case "data-format":
		a.set(attributeDataFormat, &a.dataFormat, value)
	case "data-type":
		a.set(attributeDataType, &a.dataType, value)
	case "data-value":
		a.set(attributeDataValue, &a.dataValue, value)
	case "data-formula":
		a.set(attributeDataFormula, &a.dataFormula, value)
	case "data-list":
		a.set(attributeDataList, &a.dataList, value)
	case "href":
		a.set(attributeHref, &a.href, value)
	case "src":
		a.set(attributeSrc, &a.src, value)
	case "width":
		a.set(attributeWidth, &a.width, value)
	case "height":
		a.set(attributeHeight, &a.height, value)
	case "alt":
		a.set(attributeAlt, &a.alt, value)
	case "data-comment":
		a.noteOf().set(noteText, &a.note.text, value)
	case "data-comment-author":
		a.noteOf().set(noteAuthor, &a.note.author, value)
	case "data-comment-width":
		a.noteOf().set(noteWidth, &a.note.width, value)
	case "data-comment-height":
		a.noteOf().set(noteHeight, &a.note.height, value)
	case "data-locked":
		if !a.has(attributeDataLocked) {
			a.seen |= attributeDataLocked
			a.locked = parseLock(value)
		}
	}
}

const (
	noteText uint16 = 1 << iota
	noteAuthor
	noteWidth
	noteHeight
)

func (a *tagAttributes) noteOf() *noteAttributes {
	if a.note == nil {
		a.note = &noteAttributes{}
	}
	return a.note
}

func (n *noteAttributes) set(attribute uint16, field *string, value []byte) {
	if n.seen&attribute != 0 {
		return
	}
	n.seen |= attribute
	*field = string(value)
}

func parseLock(value []byte) Lock {
	switch strings.ToLower(jsTrim(string(value))) {
	case "true":
		return LockOn
	case "false":
		return LockOff
	}
	return LockDefault
}

func (a *tagAttributes) spanOrOne(attribute uint16, value string) int {
	if !a.has(attribute) {
		return 1
	}
	span, _ := jsParseInt(value)
	return span
}

func (a *tagAttributes) readAll(attributes *htmlAttributes) {
	for index := 0; index < attributes.count; index++ {
		a.read(attributes.names[index], attributes.values[index])
	}
}

const breakSpace = " \t\r\n"

type htmlRowParser struct {
	emit            func(Row) error
	styles          *cssCache
	tracker         htmlTableTracker
	tableCount      int
	countTables     bool
	detectFragment  bool
	structureKnown  bool
	fragment        bool
	rowAttributes   *htmlAttributes
	inRow           bool
	rowOverflowed   bool
	rowStyle        Style
	onlyHeaderCells bool
	cells           []Cell
	inCell          bool
	cellAttributes  tagAttributes
	cellText        []byte
	cellTextUnits   int
	lineStart       int
	cellLink        string
	cellHasLink     bool
	cellImage       tagAttributes
	cellHasImage    bool
	tag             tagAttributes
	rich            *htmlRichText
}

func newHTMLRowParser(styles *cssCache, emit func(Row) error) *htmlRowParser {
	parser := &htmlRowParser{emit: emit, styles: styles, countTables: true, rich: styles.rich}
	parser.tracker.listener = parser
	return parser
}

func (p *htmlRowParser) beginFragment() error {
	p.countTables = false
	err := p.tracker.startTag([]byte("table"), nil, 0)
	p.countTables = true
	p.fragment = true
	return err
}

func writerHTMLError(err error) error {
	var failure *ReadError
	if !errors.As(err, &failure) {
		return err
	}
	if failure.Code == CodeLimit {
		return newWorkbookLimitError(failure.Message)
	}
	return err
}

func runHTMLRows(parser *htmlRowParser, input io.Reader, maxTagBytes, maxImageTagBytes int) (int, error) {
	view, err := newViewDecoder(encodingUTF8)
	if err != nil {
		return 0, err
	}
	attributeTags := writerAttributeTags
	if parser.rich != nil {
		attributeTags = append(inlineTagNames(), writerAttributeTags...)
	}
	tokenizer := newHTMLTokenizer(parser, view, attributeTags, 0)
	tokenizer.maxTagBytes = maxTagBytes
	tokenizer.maxImageTagBytes = maxImageTagBytes
	block := make([]byte, htmlBlockSize)
	var offset int64
	for {
		count, readErr := input.Read(block)
		if count > 0 {
			if err := tokenizer.write(block[:count]); err != nil {
				return parser.tableCount, writerHTMLError(err)
			}
			offset += int64(count)
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return parser.tableCount, readErr
			}
			break
		}
	}
	if err := tokenizer.end(); err != nil {
		return parser.tableCount, writerHTMLError(err)
	}
	return parser.tableCount, writerHTMLError(parser.tracker.finish(offset))
}

func parseHTMLRows(input io.Reader, styles *cssCache, maxTagBytes, maxImageTagBytes int, emit func(Row) error) (int, error) {
	parser := newHTMLRowParser(styles, emit)
	parser.detectFragment = true
	return runHTMLRows(parser, input, maxTagBytes, maxImageTagBytes)
}

func parseHTMLText(text string, styles *cssCache, emit func(Row) error) (int, error) {
	parser := newHTMLRowParser(styles, emit)
	var scanner tableTagScanner
	block := make([]byte, htmlBlockSize)
	name, found := "", false
	for offset := 0; offset < len(text) && !found; offset += len(block) {
		count := copy(block, text[offset:])
		name, found = scanner.feed(block[:count], false)
	}
	if !found {
		name, found = scanner.feed(nil, true)
	}
	if found && name != "table" {
		if err := parser.beginFragment(); err != nil {
			return 0, writerHTMLError(err)
		}
	}
	return runHTMLRows(parser, strings.NewReader(text), math.MaxInt, math.MaxInt)
}

func collectHTMLRows(text string, styles *cssCache) ([]Row, int, error) {
	var rows []Row
	tableCount, err := parseHTMLText(text, styles, func(row Row) error {
		row.Cells = slices.Clone(row.Cells)
		rows = append(rows, row)
		return nil
	})
	return rows, tableCount, err
}

func (p *htmlRowParser) wantsText() bool {
	return p.inCell
}

func (p *htmlRowParser) startTag(name []byte, attributes *htmlAttributes, offset int64) error {
	if p.detectFragment && !p.structureKnown && tableStructureTags[string(name)] {
		p.structureKnown = true
		if string(name) != "table" {
			if err := p.beginFragment(); err != nil {
				return err
			}
		}
	}
	if string(name) == "tr" {
		p.rowAttributes = attributes
	}
	err := p.tracker.startTag(name, attributes, offset)
	p.rowAttributes = nil
	if err != nil {
		return err
	}
	if string(name) == "table" && p.tracker.depth == 1 {
		p.fragment = false
	}
	if p.rich != nil && p.inCell {
		p.openInlineTag(name, attributes)
	}
	if !p.inCell || p.tracker.depth != 1 {
		return nil
	}
	switch string(name) {
	case "br":
		p.breakLine(true)
	default:
		if isLineBlock(name) {
			p.breakLine(false)
		}
	}
	if attributes == nil {
		return nil
	}
	switch string(name) {
	case "a":
		if !p.cellHasLink {
			if href, found := attributes.get("href"); found {
				p.cellLink = string(href)
				p.cellHasLink = true
			}
		}
	case "img":
		if !p.cellHasImage {
			if source, found := attributes.get("src"); found && jsTrim(string(source)) != "" {
				p.cellImage = tagAttributes{}
				p.cellImage.readAll(attributes)
				p.cellHasImage = true
			}
		}
	}
	return nil
}

func (p *htmlRowParser) endTag(name []byte, offset, endOffset int64) error {
	if p.fragment && p.tracker.depth == 1 && string(name) == "table" {
		return nil
	}
	if p.rich != nil && p.inCell && p.rich.active {
		p.rich.closeTag(name)
	}
	if p.inCell && p.tracker.depth == 1 && isLineBlock(name) {
		p.breakLine(false)
	}
	return p.tracker.endTag(name, endOffset)
}

func (p *htmlRowParser) openInlineTag(name []byte, attributes *htmlAttributes) {
	tag, found := inlineTagIndex(name)
	if !found {
		return
	}
	var style []byte
	if attributes != nil {
		style, _ = attributes.get("style")
	}
	p.rich.openTag(tag, style)
}

func (p *htmlRowParser) text(text []byte) error {
	start := len(p.cellText)
	p.appendCellText(text)
	if p.rich != nil && p.rich.active && len(p.cellText) > start {
		p.rich.mark(start)
	}
	return nil
}

func (p *htmlRowParser) styleText([]byte) error {
	return nil
}

func (p *htmlRowParser) tableOpen(depth int, offset int64) error {
	if depth == 1 && p.countTables {
		p.tableCount++
	}
	return nil
}

func (p *htmlRowParser) tableClose(depth int, endOffset int64) error {
	return nil
}

func (p *htmlRowParser) rowOpen(depth int) error {
	if depth != 1 {
		return nil
	}
	p.inRow = true
	p.rowStyle = Style{}
	if attributes := p.rowAttributes; attributes != nil {
		p.tag = tagAttributes{}
		p.tag.readAll(attributes)
		p.rowStyle = p.parseStyle(&p.tag)
	}
	p.onlyHeaderCells = true
	p.rowOverflowed = false
	p.cells = p.cells[:0]
	return nil
}

func (p *htmlRowParser) rowClose(depth int) error {
	if depth != 1 || !p.inRow {
		return nil
	}
	p.inRow = false
	if p.rowOverflowed {
		p.rowOverflowed = false
		return nil
	}
	err := p.emit(Row{Cells: p.cells, Header: p.onlyHeaderCells && len(p.cells) > 0})
	p.cells = p.cells[:0]
	return err
}

func (p *htmlRowParser) cellOpen(depth int, name []byte, attributes *htmlAttributes) error {
	if depth != 1 || string(name) == "caption" || attributes == nil || !p.inRow {
		return nil
	}
	if string(name) == "td" {
		p.onlyHeaderCells = false
	}
	p.inCell = true
	if p.rich != nil {
		p.rich.startCell()
	}
	p.cellAttributes = tagAttributes{}
	p.cellAttributes.readAll(attributes)
	p.cellText = p.cellText[:0]
	p.cellTextUnits = 0
	p.lineStart = 0
	p.cellLink = ""
	p.cellHasLink = false
	p.cellImage = tagAttributes{}
	p.cellHasImage = false
	return nil
}

func (p *htmlRowParser) cellClose(depth int) error {
	if depth != 1 || !p.inCell || !p.inRow {
		return nil
	}
	p.inCell = false
	if p.rowOverflowed {
		return nil
	}
	p.cells = append(p.cells, p.toCell())
	if len(p.cells) > maxColumns {
		p.rowOverflowed = true
		err := p.emit(Row{Cells: p.cells, Header: p.onlyHeaderCells})
		p.cells = p.cells[:0]
		return err
	}
	return nil
}

func (p *htmlRowParser) appendCellText(text []byte) {
	if len(p.cellText) == 0 {
		text = bytes.TrimLeftFunc(text, isJSSpace)
	} else if len(p.cellText) == p.lineStart {
		text = bytes.TrimLeft(text, breakSpace)
	}
	for index := 0; index < len(text) && p.cellTextUnits < maxCellTextLength; {
		character, size := utf8.DecodeRune(text[index:])
		units := 1
		if character > 0xFFFF {
			units = 2
		}
		if p.cellTextUnits+units > maxCellTextLength {
			p.cellTextUnits = maxCellTextLength
			return
		}
		p.cellText = append(p.cellText, text[index:index+size]...)
		p.cellTextUnits += units
		index += size
	}
}

func (p *htmlRowParser) breakLine(always bool) {
	if len(p.cellText) == 0 || p.cellTextUnits >= maxCellTextLength {
		return
	}
	line := bytes.TrimRight(p.cellText[p.lineStart:], breakSpace)
	if removed := len(p.cellText) - p.lineStart - len(line); removed > 0 {
		p.cellText = p.cellText[:len(p.cellText)-removed]
		p.cellTextUnits -= removed
		if p.rich != nil && p.rich.active {
			p.rich.list.cut(len(p.cellText))
		}
	}
	if len(p.cellText) == p.lineStart && !always {
		return
	}
	p.cellText = append(p.cellText, '\n')
	p.cellTextUnits++
	p.lineStart = len(p.cellText)
}

func (p *htmlRowParser) parseStyle(attributes *tagAttributes) Style {
	style := p.styles.parse(attributes.style, attributes.class)
	if p.styles.readsLocked {
		style.Locked = attributes.locked
	}
	return style
}

func (p *htmlRowParser) toCell() Cell {
	attributes := &p.cellAttributes
	style := inheritStyle(p.rowStyle, p.parseStyle(attributes))
	if attributes.has(attributeDataFormat) && jsTrim(attributes.dataFormat) != "" {
		style.NumberFormat = attributes.dataFormat
	}
	value := attributes.dataValue
	if !attributes.has(attributeDataValue) {
		value = jsTrim(string(p.cellText))
	}
	cell := Cell{
		Value:   p.cellValue(value),
		Colspan: attributes.spanOrOne(attributeColspan, attributes.colspan),
		Rowspan: attributes.spanOrOne(attributeRowspan, attributes.rowspan),
		Style:   style,
	}
	if cellType, valid := parseCellType(attributes.dataType); valid {
		cell.Type = cellType
	}
	if attributes.has(attributeDataFormula) {
		cell.Formula = attributes.dataFormula
	}
	cell.Link = p.cellLink
	if p.cellHasImage {
		image := &p.cellImage
		source := &htmlSource{src: image.src}
		cell.Image = Image(source).WithSize(htmlImageSide(image.width), htmlImageSide(image.height)).WithAlt(capAltText(image.alt))
	}
	if attributes.has(attributeDataList) {
		cell.List = splitList(attributes.dataList)
	}
	if note := attributes.note; note != nil && note.seen&noteText != 0 {
		cell.Value = p.commentNote(note).On(cell.Value)
	}
	return cell
}

func (p *htmlRowParser) cellValue(value string) Value {
	if p.rich == nil || !p.rich.active || p.cellHasLink {
		return Text(value)
	}
	attributes := &p.cellAttributes
	if attributes.has(attributeDataValue) || attributes.has(attributeDataType) || attributes.has(attributeDataFormula) {
		return Text(value)
	}
	runs := p.rich.list.finish(value)
	if runs == nil {
		return Text(value)
	}
	return richValue(value, &richText{runs: runs})
}

func (p *htmlRowParser) commentNote(given *noteAttributes) CommentNote {
	width := p.commentNoteSide(given, noteWidth, given.width)
	height := p.commentNoteSide(given, noteHeight, given.height)
	return Comment(given.text).WithAuthor(given.author).WithSize(width, height)
}

func (p *htmlRowParser) commentNoteSide(given *noteAttributes, attribute uint16, text string) int {
	if given.seen&attribute == 0 {
		return 0
	}
	if side := htmlImageSide(text); side >= minCommentSide && side <= maxCommentSide {
		return side
	}
	p.styles.reportCommentSize()
	return 0
}

func splitList(text string) []string {
	items := strings.Split(text, ",")
	for index := range items {
		items[index] = jsTrim(items[index])
	}
	return items
}
