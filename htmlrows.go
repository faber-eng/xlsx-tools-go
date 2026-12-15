package xlsx

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

var (
	formTags         = []string{"input", "option", "optgroup", "select", "button", "datalist", "textarea"}
	paragraphTag     = []string{"p"}
	tableSectionTags = []string{"thead", "tbody"}
	definitionTags   = []string{"dd", "dt"}
	rubyTags         = []string{"rt", "rp"}
	openImpliesClose = map[string][]string{
		"tr": {"tr", "th", "td"}, "th": {"th"}, "td": {"thead", "th", "td"},
		"body": {"head", "link", "script"}, "li": {"li"},
		"p": paragraphTag, "h1": paragraphTag, "h2": paragraphTag, "h3": paragraphTag,
		"h4": paragraphTag, "h5": paragraphTag, "h6": paragraphTag,
		"select": formTags, "input": formTags, "output": formTags, "button": formTags,
		"datalist": formTags, "textarea": formTags,
		"option": {"option"}, "optgroup": {"optgroup", "option"},
		"dd": definitionTags, "dt": definitionTags,
		"address": paragraphTag, "article": paragraphTag, "aside": paragraphTag, "blockquote": paragraphTag,
		"details": paragraphTag, "div": paragraphTag, "dl": paragraphTag, "fieldset": paragraphTag,
		"figcaption": paragraphTag, "figure": paragraphTag, "footer": paragraphTag, "form": paragraphTag,
		"header": paragraphTag, "hr": paragraphTag, "main": paragraphTag, "nav": paragraphTag,
		"ol": paragraphTag, "pre": paragraphTag, "section": paragraphTag, "table": paragraphTag,
		"ul": paragraphTag, "rt": rubyTags, "rp": rubyTags,
		"tbody": tableSectionTags, "tfoot": tableSectionTags,
	}
	voidElements = map[string]bool{
		"area": true, "base": true, "basefont": true, "br": true, "col": true, "command": true,
		"embed": true, "frame": true, "hr": true, "img": true, "input": true, "isindex": true,
		"keygen": true, "link": true, "meta": true, "param": true, "source": true, "track": true, "wbr": true,
	}
	tableStructureTags = map[string]bool{
		"table": true, "thead": true, "tbody": true, "tfoot": true, "tr": true, "td": true, "th": true,
	}
	knownTagNames = internedTagNames()
)

func internedTagNames() map[string]string {
	names := make(map[string]string)
	for name, implied := range openImpliesClose {
		names[name] = name
		for _, impliedName := range implied {
			names[impliedName] = impliedName
		}
	}
	for name := range voidElements {
		names[name] = name
	}
	for _, name := range []string{"table", "span", "b", "i", "strong", "em", "a", "small", "u", "colgroup", "caption"} {
		names[name] = name
	}
	return names
}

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
)

type tagAttributes struct {
	seen        uint16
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
	}
}

func (a *tagAttributes) spanOrOne(attribute uint16, value string) int {
	if !a.has(attribute) {
		return 1
	}
	span, _ := jsParseInt(value)
	return span
}

type htmlRowParser struct {
	emit            func(Row) error
	styles          *cssCache
	stack           []string
	tableDepth      int
	structureKnown  bool
	tableCount      int
	tag             tagAttributes
	rowOpen         bool
	rowStyle        Style
	onlyHeaderCells bool
	cells           []Cell
	cellOpen        bool
	cellAttributes  tagAttributes
	cellText        []byte
	cellTextUnits   int
	cellTableDepth  int
	cellLink        string
	cellHasLink     bool
	cellImage       tagAttributes
	cellHasImage    bool
	err             error
}

func parseHTMLRows(input io.Reader, styles *cssCache, emit func(Row) error) (tableCount int, err error) {
	parser := &htmlRowParser{emit: emit, styles: styles}
	tokenizer := html.NewTokenizer(input)
	for parser.err == nil {
		tokenType := tokenizer.Next()
		switch tokenType {
		case html.ErrorToken:
			if tokenErr := tokenizer.Err(); !errors.Is(tokenErr, io.EOF) {
				return parser.tableCount, tokenErr
			}
			parser.closeAll()
			return parser.tableCount, parser.err
		case html.StartTagToken, html.SelfClosingTagToken:
			parser.openTag(parser.readTag(tokenizer))
		case html.EndTagToken:
			name, _ := tokenizer.TagName()
			parser.closeTag(internTagName(name))
		case html.TextToken:
			if parser.cellOpen {
				parser.appendCellText(tokenizer.Text())
			}
		}
	}
	return parser.tableCount, parser.err
}

func collectHTMLRows(text string, styles *cssCache) ([]Row, int, error) {
	var rows []Row
	tableCount, err := parseHTMLRows(strings.NewReader(text), styles, func(row Row) error {
		row.Cells = slices.Clone(row.Cells)
		rows = append(rows, row)
		return nil
	})
	return rows, tableCount, err
}

func internTagName(name []byte) string {
	if interned, found := knownTagNames[string(name)]; found {
		return interned
	}
	return string(name)
}

func (p *htmlRowParser) readTag(tokenizer *html.Tokenizer) string {
	name, hasAttributes := tokenizer.TagName()
	p.tag = tagAttributes{}
	for hasAttributes {
		var key, value []byte
		key, value, hasAttributes = tokenizer.TagAttr()
		p.tag.read(key, value)
	}
	return internTagName(name)
}

func (p *htmlRowParser) openTag(name string) {
	if !p.structureKnown && tableStructureTags[name] {
		p.structureKnown = true
		if name != "table" {
			p.tableDepth = 1
		}
	}
	if implied, found := openImpliesClose[name]; found {
		for len(p.stack) > 0 && slices.Contains(implied, p.stack[len(p.stack)-1]) {
			p.popAndClose()
		}
	}
	if !voidElements[name] {
		p.stack = append(p.stack, name)
	}
	p.handleOpen(name)
}

func (p *htmlRowParser) popAndClose() {
	top := p.stack[len(p.stack)-1]
	p.stack = p.stack[:len(p.stack)-1]
	p.handleClose(top)
}

func (p *htmlRowParser) lastOpenIndex(name string) int {
	for index := len(p.stack) - 1; index >= 0; index-- {
		if p.stack[index] == name {
			return index
		}
	}
	return -1
}

func (p *htmlRowParser) closeTag(name string) {
	if voidElements[name] {
		return
	}
	position := p.lastOpenIndex(name)
	if position < 0 {
		return
	}
	for len(p.stack) > position {
		p.popAndClose()
	}
}

func (p *htmlRowParser) closeAll() {
	for len(p.stack) > 0 {
		p.popAndClose()
	}
}

func (p *htmlRowParser) handleOpen(name string) {
	if name == "table" {
		p.tableDepth++
		if p.tableDepth == 1 {
			p.tableCount++
		}
		return
	}
	if name == "a" && p.cellOpen && p.tableDepth == p.cellTableDepth {
		if !p.cellHasLink && p.tag.has(attributeHref) {
			p.cellLink = p.tag.href
			p.cellHasLink = true
		}
		return
	}
	if name == "img" && p.cellOpen && p.tableDepth == p.cellTableDepth {
		if !p.cellHasImage && p.tag.has(attributeSrc) && jsTrim(p.tag.src) != "" {
			p.cellImage = p.tag
			p.cellHasImage = true
		}
		return
	}
	if p.tableDepth != 1 || p.cellOpen {
		return
	}
	switch {
	case name == "tr":
		p.rowOpen = true
		p.rowStyle = p.styles.parse(p.tag.style, p.tag.class)
		p.onlyHeaderCells = true
		p.cells = p.cells[:0]
	case (name == "td" || name == "th") && p.rowOpen:
		p.cellOpen = true
		p.cellAttributes = p.tag
		p.cellText = p.cellText[:0]
		p.cellTextUnits = 0
		p.cellLink = ""
		p.cellHasLink = false
		p.cellImage = tagAttributes{}
		p.cellHasImage = false
		if name == "td" {
			p.onlyHeaderCells = false
		}
		p.cellTableDepth = p.tableDepth
	}
}

func (p *htmlRowParser) handleClose(name string) {
	if p.err != nil {
		return
	}
	if name == "table" {
		p.tableDepth--
		return
	}
	switch {
	case (name == "td" || name == "th") && p.cellOpen && p.tableDepth == p.cellTableDepth:
		p.cells = append(p.cells, p.toCell())
		p.cellOpen = false
	case name == "tr" && p.rowOpen && !p.cellOpen && p.tableDepth == 1:
		p.rowOpen = false
		p.err = p.emit(Row{Cells: p.cells, Header: p.onlyHeaderCells && len(p.cells) > 0})
		p.cells = p.cells[:0]
	}
}

func (p *htmlRowParser) appendCellText(text []byte) {
	if len(p.cellText) == 0 {
		text = bytes.TrimLeftFunc(text, isJSSpace)
	}
	for index := 0; index < len(text) && p.cellTextUnits < maxCellTextLength; {
		character, size := utf8.DecodeRune(text[index:])
		units := 1
		if character > 0xFFFF {
			units = 2
		}
		if p.cellTextUnits+units > maxCellTextLength {
			return
		}
		p.cellText = append(p.cellText, text[index:index+size]...)
		p.cellTextUnits += units
		index += size
	}
}

func (p *htmlRowParser) toCell() Cell {
	attributes := &p.cellAttributes
	style := inheritStyle(p.rowStyle, p.styles.parse(attributes.style, attributes.class))
	if attributes.has(attributeDataFormat) && jsTrim(attributes.dataFormat) != "" {
		style.NumberFormat = attributes.dataFormat
	}
	value := attributes.dataValue
	if !attributes.has(attributeDataValue) {
		value = jsTrim(string(p.cellText))
	}
	cell := Cell{
		Value:   Text(value),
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
	return cell
}

func splitList(text string) []string {
	items := strings.Split(text, ",")
	for index := range items {
		items[index] = jsTrim(items[index])
	}
	return items
}
