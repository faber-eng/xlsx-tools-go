package xlsx

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const (
	maxFontSize        = 409
	maxCachedCSSStyles = 4096
)

var (
	namedColors = map[string]string{
		"red": "FF0000", "green": "00FF00", "blue": "0000FF", "yellow": "FFFF00",
		"black": "000000", "white": "FFFFFF", "gray": "808080", "grey": "808080",
		"orange": "FFA500", "purple": "800080", "pink": "FFC0CB", "brown": "A52A2A",
		"cyan": "00FFFF", "magenta": "FF00FF",
	}
	hexColorPattern    = regexp.MustCompile(`(?i)^#([0-9a-f]{3}|[0-9a-f]{6})$`)
	rgbFunctionPattern = regexp.MustCompile(`(?i)^rgba?\((.*)\)$`)
	importantPattern   = regexp.MustCompile(`(?i)!important`)
	channelSeparator   = regexp.MustCompile(`[\s,/]+`)

	underlineWordPattern = regexp.MustCompile(`\bunderline\b`)
	strikeWordPattern    = regexp.MustCompile(`\bline-through\b`)
	noneWordPattern      = regexp.MustCompile(`\bnone\b`)
)

type cssKey struct {
	style     string
	className string
}

type cssCache struct {
	styles      map[cssKey]Style
	readsLocked bool
	rich        *htmlRichText

	logger              func(string)
	commentSizeReported bool
}

func newCSSCache() *cssCache {
	return &cssCache{styles: make(map[cssKey]Style)}
}

func newWriterCSSCache(options Options) *cssCache {
	cache := newCSSCache()
	cache.logger = options.Logger
	if options.RichText {
		cache.rich = newHTMLRichText(options.Logger)
	}
	return cache
}

func (c *cssCache) reportCommentSize() {
	if c.commentSizeReported || c.logger == nil {
		return
	}
	c.commentSizeReported = true
	c.logger(fmt.Sprintf("A comment size must be from %d to %d pixels. The writer uses the default size.", minCommentSide, maxCommentSide))
}

func (c *cssCache) parse(styleAttribute, classAttribute string) Style {
	if styleAttribute == "" && classAttribute == "" {
		return Style{}
	}
	key := cssKey{style: styleAttribute, className: classAttribute}
	if style, found := c.styles[key]; found {
		return style
	}
	style := parseCellStyle(styleAttribute, classAttribute)
	if len(c.styles) < maxCachedCSSStyles {
		c.styles[key] = style
	}
	return style
}

func inheritStyle(rowStyle, cellStyle Style) Style {
	merged := rowStyle
	if cellStyle.BackgroundColor != "" {
		merged.BackgroundColor = cellStyle.BackgroundColor
	}
	if cellStyle.TextAlign != "" {
		merged.TextAlign = cellStyle.TextAlign
	}
	if cellStyle.FontSize != 0 {
		merged.FontSize = cellStyle.FontSize
	}
	if cellStyle.FontWeight != "" {
		merged.FontWeight = cellStyle.FontWeight
	}
	if cellStyle.Color != "" {
		merged.Color = cellStyle.Color
	}
	if cellStyle.BorderColor != "" {
		merged.BorderColor = cellStyle.BorderColor
	}
	if cellStyle.BorderStyle != "" {
		merged.BorderStyle = cellStyle.BorderStyle
	}
	if cellStyle.NumberFormat != "" {
		merged.NumberFormat = cellStyle.NumberFormat
	}
	if cellStyle.Wrap != WrapDefault {
		merged.Wrap = cellStyle.Wrap
	}
	if cellStyle.VerticalAlign != "" {
		merged.VerticalAlign = cellStyle.VerticalAlign
	}
	if cellStyle.Underline != UnderlineDefault {
		merged.Underline = cellStyle.Underline
	}
	if cellStyle.Locked != LockDefault {
		merged.Locked = cellStyle.Locked
	}
	return merged
}

func toHexByte(channel string) (string, bool) {
	trimmed := jsTrim(channel)
	value, valid := jsParseFloat(trimmed)
	if !valid {
		return "", false
	}
	if strings.HasSuffix(trimmed, "%") {
		value *= 2.55
	}
	rounded := int(math.Floor(math.Min(255, math.Max(0, value)) + 0.5))
	hex := strings.ToUpper(strconv.FormatInt(int64(rounded), 16))
	if len(hex) < 2 {
		hex = "0" + hex
	}
	return hex, true
}

func parseRGBFunction(color string) (string, bool) {
	match := rgbFunctionPattern.FindStringSubmatch(color)
	if match == nil {
		return "", false
	}
	channels := nonEmpty(channelSeparator.Split(match[1], -1))
	if len(channels) < 3 {
		return "", false
	}
	if len(channels) > 3 {
		alpha, valid := jsParseFloat(channels[3])
		if valid && alpha == 0 {
			return "", false
		}
	}
	hex := ""
	for index := 0; index < 3; index++ {
		channelHex, valid := toHexByte(channels[index])
		if !valid {
			return "", false
		}
		hex += channelHex
	}
	return hex, true
}

func nonEmpty(parts []string) []string {
	kept := parts[:0]
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return kept
}

func parseKnownColor(token string) (string, bool) {
	color := jsTrim(token)
	if hexColorPattern.MatchString(color) {
		return expandHex(color[1:]), true
	}
	if hex, valid := parseRGBFunction(color); valid {
		return hex, true
	}
	hex, found := namedColors[strings.ToLower(color)]
	return hex, found
}

func expandHex(hex string) string {
	if len(hex) != 3 {
		return strings.ToUpper(hex)
	}
	expanded := []byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]}
	return strings.ToUpper(string(expanded))
}

func parseColor(value string) (string, bool) {
	for _, token := range splitCSSValue(value) {
		if color, valid := parseKnownColor(token); valid {
			return color, true
		}
	}
	return "", false
}

func splitCSSValue(value string) []string {
	var tokens []string
	var current strings.Builder
	depth := 0
	for _, character := range value {
		if character == '(' {
			depth++
		}
		if character == ')' {
			depth = max(0, depth-1)
		}
		if isJSSpace(character) && depth == 0 {
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
			}
			current.Reset()
			continue
		}
		current.WriteRune(character)
	}
	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}
	return tokens
}

func borderStyleFromWidth(token string) (string, bool) {
	pixels, valid := jsParseInt(token)
	if !valid {
		return "", false
	}
	switch {
	case pixels <= 0:
		return "none", true
	case pixels <= 1:
		return "thin", true
	case pixels <= 3:
		return "medium", true
	}
	return "thick", true
}

func parseBorderStyleKeyword(token string) (string, bool) {
	switch keyword := strings.ToLower(token); keyword {
	case "thin", "medium", "thick", "none":
		return keyword, true
	case "hidden":
		return "none", true
	case "solid":
		return "thin", true
	}
	return "", false
}

func applyBorderShorthand(style *Style, value string) {
	widthStyle := ""
	keywordStyle := ""
	for _, token := range splitCSSValue(value) {
		if color, valid := parseKnownColor(token); valid {
			style.BorderColor = color
			continue
		}
		if token[0] >= '0' && token[0] <= '9' {
			if parsed, valid := borderStyleFromWidth(token); valid {
				widthStyle = parsed
			}
			continue
		}
		if parsed, valid := parseBorderStyleKeyword(token); valid {
			keywordStyle = parsed
		}
	}
	style.BorderStyle = shorthandBorderStyle(style.BorderStyle, widthStyle, keywordStyle)
}

func shorthandBorderStyle(current, widthStyle, keywordStyle string) string {
	if keywordStyle == "none" {
		return "none"
	}
	if widthStyle != "" {
		return widthStyle
	}
	if keywordStyle != "" {
		return keywordStyle
	}
	return current
}

func applyFontWeight(style *Style, value string) {
	weight, isNumber := jsParseInt(value)
	if value == "bold" || value == "bolder" || (isNumber && weight >= 600) {
		style.FontWeight = "bold"
		return
	}
	if value == "normal" || (isNumber && weight < 600) {
		style.FontWeight = "normal"
	}
}

func applyColorTo(field *string, value string) {
	if color, valid := parseColor(value); valid {
		*field = color
	}
}

func applyDeclaration(style *Style, property, value string) {
	switch property {
	case "background-color", "background":
		applyColorTo(&style.BackgroundColor, value)
	case "text-align":
		if value == "left" || value == "center" || value == "right" {
			style.TextAlign = value
		}
	case "font-size":
		if size, valid := jsParseInt(value); valid && size > 0 {
			style.FontSize = float64(min(size, maxFontSize))
		}
	case "font-weight":
		applyFontWeight(style, value)
	case "color":
		applyColorTo(&style.Color, value)
	case "border":
		applyBorderShorthand(style, value)
	case "border-color":
		applyColorTo(&style.BorderColor, value)
	case "border-style":
		if borderStyle, valid := parseBorderStyleKeyword(value); valid {
			style.BorderStyle = borderStyle
		}
	case "white-space":
		switch strings.ToLower(value) {
		case "nowrap", "pre":
			style.Wrap = WrapOff
		case "normal", "pre-wrap", "pre-line", "break-spaces":
			style.Wrap = WrapOn
		}
	case "text-decoration", "text-decoration-line":
		keyword := strings.ToLower(value)
		switch {
		case underlineWordPattern.MatchString(keyword):
			style.Underline = UnderlineOn
		case noneWordPattern.MatchString(keyword):
			style.Underline = UnderlineOff
		}
	case "vertical-align":
		switch keyword := strings.ToLower(value); keyword {
		case "top", "bottom":
			style.VerticalAlign = keyword
		case "middle":
			style.VerticalAlign = "center"
		}
	}
}

func applyClass(style *Style, className string) {
	switch strings.ToLower(className) {
	case "text-left":
		style.TextAlign = "left"
	case "text-center":
		style.TextAlign = "center"
	case "text-right":
		style.TextAlign = "right"
	case "font-bold", "bold":
		style.FontWeight = "bold"
	case "font-normal":
		style.FontWeight = "normal"
	case "border-none":
		style.BorderStyle = "none"
	}
}

func removeFirstImportant(value string) string {
	location := importantPattern.FindStringIndex(value)
	if location == nil {
		return value
	}
	return value[:location[0]] + value[location[1]:]
}

func parseRunStyle(styleAttribute string) runStyle {
	var style runStyle
	for _, declaration := range strings.Split(styleAttribute, ";") {
		separator := strings.IndexByte(declaration, ':')
		if separator < 0 {
			continue
		}
		property := strings.ToLower(jsTrim(declaration[:separator]))
		value := strings.ToLower(jsTrim(removeFirstImportant(declaration[separator+1:])))
		applyRunDeclaration(&style, property, value)
	}
	return style
}

func applyRunDeclaration(style *runStyle, property, value string) {
	switch property {
	case "color":
		if color, valid := parseColor(value); valid {
			style.colored, style.color = true, argbNumber(color)
		}
	case "font-weight":
		var parsed Style
		applyFontWeight(&parsed, value)
		if parsed.FontWeight != "" {
			style.weight = parsed.FontWeight
		}
	case "font-style":
		switch value {
		case "italic", "oblique":
			style.italic = ItalicOn
		case "normal":
			style.italic = ItalicOff
		}
	case "text-decoration", "text-decoration-line":
		if noneWordPattern.MatchString(value) {
			style.underline, style.strike = UnderlineOff, StrikeOff
		}
		if underlineWordPattern.MatchString(value) {
			style.underline = UnderlineOn
		}
		if strikeWordPattern.MatchString(value) {
			style.strike = StrikeOn
		}
	case "font-size":
		if size, valid := jsParseInt(value); valid && size >= minRunFontSize && size <= maxFontSize {
			style.size = float64(size)
		}
	}
}

func parseCellStyle(styleAttribute, classAttribute string) Style {
	var style Style
	for _, declaration := range strings.Split(styleAttribute, ";") {
		separator := strings.IndexByte(declaration, ':')
		if separator < 0 {
			continue
		}
		property := strings.ToLower(jsTrim(declaration[:separator]))
		value := jsTrim(removeFirstImportant(declaration[separator+1:]))
		if property != "" && value != "" {
			applyDeclaration(&style, property, value)
		}
	}
	for _, className := range strings.FieldsFunc(classAttribute, isJSSpace) {
		applyClass(&style, className)
	}
	return style
}
