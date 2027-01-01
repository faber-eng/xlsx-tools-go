package xlsx

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type TextWrap uint8

const (
	WrapDefault TextWrap = iota
	WrapOn
	WrapOff
)

type Underline uint8

const (
	UnderlineDefault Underline = iota
	UnderlineOn
	UnderlineOff
)

type Style struct {
	BackgroundColor string
	TextAlign       string
	FontSize        float64
	FontWeight      string
	Color           string
	BorderColor     string
	BorderStyle     string
	NumberFormat    string
	Wrap            TextWrap
	VerticalAlign   string
	Underline       Underline
	Locked          Lock
}

const (
	maxCellStyles                = 65490
	maxNumberFormatLength        = 255
	maxCachedStyleKeys           = 4 * maxCellStyles
	defaultFontSize              = 11
	defaultFontName              = "Calibri"
	noFillXML                    = `<fill><patternFill patternType="none"/></fill>`
	emptyBorderXML               = "<border><left/><right/><top/><bottom/><diagonal/></border>"
	firstCustomNumberFormatID    = 164
	defaultTextAlign             = "center"
	defaultBorderStyle           = "thin"
	invalidColorARGB             = "FF000000"
	argbOpaquePrefix             = "FF"
	generalNumberFormatLowerCase = "general"
)

func isHexDigits(text string) bool {
	for index := 0; index < len(text); index++ {
		character := text[index]
		isDigit := character >= '0' && character <= '9'
		isLetter := (character >= 'a' && character <= 'f') || (character >= 'A' && character <= 'F')
		if !isDigit && !isLetter {
			return false
		}
	}
	return true
}

func toARGB(color string) string {
	if color == "" {
		return ""
	}
	hex := strings.TrimPrefix(jsTrim(color), "#")
	if !isHexDigits(hex) {
		return invalidColorARGB
	}
	switch len(hex) {
	case 3:
		expanded := []byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]}
		return argbOpaquePrefix + strings.ToUpper(string(expanded))
	case 6:
		return argbOpaquePrefix + strings.ToUpper(hex)
	case 8:
		return strings.ToUpper(hex)
	}
	return invalidColorARGB
}

type internedList struct {
	items       []string
	indexByItem map[string]int
}

func newInternedList(initialItems ...string) *internedList {
	list := &internedList{indexByItem: make(map[string]int)}
	for _, item := range initialItems {
		list.indexOf(item)
	}
	return list
}

func (l *internedList) indexOf(item string) int {
	if index, found := l.indexByItem[item]; found {
		return index
	}
	l.items = append(l.items, item)
	l.indexByItem[item] = len(l.items) - 1
	return len(l.items) - 1
}

func (l *internedList) has(item string) bool {
	_, found := l.indexByItem[item]
	return found
}

func (l *internedList) size() int {
	return len(l.items)
}

func (l *internedList) appendTo(dst []byte) []byte {
	for _, item := range l.items {
		dst = append(dst, item...)
	}
	return dst
}

func fontSizeOf(style *Style) float64 {
	if style.FontSize == 0 {
		return defaultFontSize
	}
	return style.FontSize
}

func fontXML(style Style) string {
	var builder strings.Builder
	builder.WriteString("<font>")
	if style.FontWeight == "bold" {
		builder.WriteString("<b/>")
	}
	if style.Underline == UnderlineOn {
		builder.WriteString("<u/>")
	}
	builder.WriteString(`<sz val="`)
	builder.WriteString(jsNumberText(fontSizeOf(&style)))
	builder.WriteString(`"/>`)
	if color := toARGB(style.Color); color != "" {
		builder.WriteString(`<color rgb="` + color + `"/>`)
	}
	builder.WriteString(`<name val="` + defaultFontName + `"/></font>`)
	return builder.String()
}

func fillXML(style Style) string {
	switch strings.ToLower(jsTrim(style.BackgroundColor)) {
	case "", "none", "transparent":
		return noFillXML
	}
	return `<fill><patternFill patternType="solid"><fgColor rgb="` + toARGB(style.BackgroundColor) + `"/></patternFill></fill>`
}

func borderXML(style Style) string {
	if style.BorderStyle == "none" {
		return emptyBorderXML
	}
	lineStyle := style.BorderStyle
	if lineStyle == "" {
		lineStyle = defaultBorderStyle
	}
	colorXML := ""
	if color := toARGB(style.BorderColor); color != "" {
		colorXML = `<color rgb="` + color + `"/>`
	}
	var builder strings.Builder
	builder.WriteString("<border>")
	for _, side := range [...]string{"left", "right", "top", "bottom"} {
		builder.WriteString("<" + side + ` style="` + lineStyle + `">` + colorXML + "</" + side + ">")
	}
	builder.WriteString("<diagonal/></border>")
	return builder.String()
}

type styleRegistry struct {
	fonts           *internedList
	fills           *internedList
	borders         *internedList
	cellFormats     *internedList
	indexByStyle    map[Style]int
	numberFormatIDs map[string]int
	numberFormats   []string

	unlockedIndexes     map[int]int
	differentialFormats *internedList
}

func newStyleRegistry() *styleRegistry {
	return &styleRegistry{
		fonts: newInternedList(`<font><sz val="11"/><name val="` + defaultFontName + `"/></font>`),
		fills: newInternedList(
			noFillXML,
			`<fill><patternFill patternType="gray125"/></fill>`,
		),
		borders:         newInternedList(emptyBorderXML),
		cellFormats:     newInternedList(`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>`),
		indexByStyle:    make(map[Style]int),
		numberFormatIDs: make(map[string]int),
	}
}

func (r *styleRegistry) size() int {
	return r.cellFormats.size()
}

func (r *styleRegistry) indexOf(style Style) (int, error) {
	if index, found := r.indexByStyle[style]; found {
		return index, nil
	}
	format, err := r.cellFormatXML(style)
	if err != nil {
		return 0, err
	}
	index, err := r.addCellFormat(format)
	if err != nil {
		return 0, err
	}
	if len(r.indexByStyle) >= maxCachedStyleKeys {
		clear(r.indexByStyle)
	}
	r.indexByStyle[style] = index
	return index, nil
}

func (r *styleRegistry) addCellFormat(format string) (int, error) {
	if r.cellFormats.size() >= maxCellStyles && !r.cellFormats.has(format) {
		return 0, newWorkbookLimitError(fmt.Sprintf("the workbook has more than %d different cell styles. Excel cannot open it. Use fewer different colors, fonts, borders, alignments or number formats", maxCellStyles))
	}
	return r.cellFormats.indexOf(format), nil
}

func checkStyle(style Style) error {
	switch style.VerticalAlign {
	case "", "top", "center", "bottom":
	default:
		return errors.New(`xlsx: Cell style: VerticalAlign must be "top", "center" or "bottom"`)
	}
	switch style.TextAlign {
	case "", "left", "center", "right", "justify", "fill", "general", "centerContinuous", "distributed":
	default:
		return errors.New("xlsx: Cell style: TextAlign must be one of left, center, right, justify, fill, general, centerContinuous, distributed")
	}
	switch style.BorderStyle {
	case "", "none", "thin", "medium", "thick", "hair", "dotted", "dashed", "double", "dashDot", "dashDotDot",
		"mediumDashed", "mediumDashDot", "mediumDashDotDot", "slantDashDot":
	default:
		return errors.New("xlsx: Cell style: BorderStyle must be one of none, thin, medium, thick, hair, dotted, dashed, double, dashDot, dashDotDot, mediumDashed, mediumDashDot, mediumDashDotDot, slantDashDot")
	}
	if style.FontSize != 0 && !(style.FontSize >= minRunFontSize && style.FontSize <= maxFontSize) {
		return fmt.Errorf("xlsx: Cell style: FontSize must be a number from %d to %d", minRunFontSize, maxFontSize)
	}
	return nil
}

func (r *styleRegistry) cellFormatXML(style Style) (string, error) {
	if err := checkStyle(style); err != nil {
		return "", err
	}
	fontID := r.fonts.indexOf(fontXML(style))
	fillID := r.fills.indexOf(fillXML(style))
	borderID := r.borders.indexOf(borderXML(style))
	horizontal := style.TextAlign
	if horizontal == "" {
		horizontal = defaultTextAlign
	}
	vertical := style.VerticalAlign
	if vertical == "" {
		vertical = "center"
	}
	wrapText := "1"
	if style.Wrap == WrapOff {
		wrapText = "0"
	}
	numberFormatID, err := r.numberFormatID(style.NumberFormat)
	if err != nil {
		return "", err
	}
	applyNumberFormat := ""
	if numberFormatID != 0 {
		applyNumberFormat = ` applyNumberFormat="1"`
	}
	return `<xf numFmtId="` + strconv.Itoa(numberFormatID) +
		`" fontId="` + strconv.Itoa(fontID) +
		`" fillId="` + strconv.Itoa(fillID) +
		`" borderId="` + strconv.Itoa(borderID) +
		`" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"` + applyNumberFormat + `>` +
		`<alignment horizontal="` + escapeXML(horizontal) + `" vertical="` + escapeXML(vertical) + `" wrapText="` + wrapText + `"/></xf>`, nil
}

func (r *styleRegistry) numberFormatID(numberFormat string) (int, error) {
	if numberFormat == "" || strings.ToLower(numberFormat) == generalNumberFormatLowerCase {
		return 0, nil
	}
	if utf16Length(numberFormat) > maxNumberFormatLength {
		return 0, fmt.Errorf("xlsx: the number format %q is longer than %d characters. Excel cannot use it", truncateUTF16(numberFormat, 40)+"...", maxNumberFormatLength)
	}
	if id, found := r.numberFormatIDs[numberFormat]; found {
		return id, nil
	}
	id := firstCustomNumberFormatID + len(r.numberFormats)
	r.numberFormatIDs[numberFormat] = id
	r.numberFormats = append(r.numberFormats, numberFormat)
	return id, nil
}

func (r *styleRegistry) appendNumberFormats(dst []byte) []byte {
	if len(r.numberFormats) == 0 {
		return dst
	}
	dst = append(dst, `<numFmts count="`...)
	dst = strconv.AppendInt(dst, int64(len(r.numberFormats)), 10)
	dst = append(dst, `">`...)
	for index, formatCode := range r.numberFormats {
		dst = append(dst, `<numFmt numFmtId="`...)
		dst = strconv.AppendInt(dst, int64(firstCustomNumberFormatID+index), 10)
		dst = append(dst, `" formatCode="`...)
		dst = appendExcelText(dst, formatCode)
		dst = append(dst, `"/>`...)
	}
	return append(dst, "</numFmts>"...)
}

func appendCountedList(dst []byte, element string, list *internedList) []byte {
	dst = append(dst, "<"+element+` count="`...)
	dst = strconv.AppendInt(dst, int64(list.size()), 10)
	dst = append(dst, `">`...)
	dst = list.appendTo(dst)
	return append(dst, "</"+element+">"...)
}

func (r *styleRegistry) xml() []byte {
	dst := []byte(xmlDeclaration + `<styleSheet xmlns="` + spreadsheetNamespace + `">`)
	dst = r.appendNumberFormats(dst)
	dst = appendCountedList(dst, "fonts", r.fonts)
	dst = appendCountedList(dst, "fills", r.fills)
	dst = appendCountedList(dst, "borders", r.borders)
	dst = append(dst, `<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>`...)
	dst = appendCountedList(dst, "cellXfs", r.cellFormats)
	dst = append(dst, `<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>`...)
	if r.differentialFormats != nil {
		dst = appendCountedList(dst, "dxfs", r.differentialFormats)
	}
	return append(dst, "</styleSheet>"...)
}
