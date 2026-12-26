package xlsx

import "strings"

const (
	maxTemplateFonts   = 4096
	maxFontValueUnits  = 64
	maxFontRestEntries = 3
)

func fontValue(value []byte) string {
	return strings.Clone(truncateUTF16(string(value), maxFontValueUnits))
}

func isOnFontValue(value []byte) bool {
	switch string(value) {
	case "0", "false", "off":
		return false
	}
	return true
}

func escapedFontValue(value []byte) string {
	return string(appendEscapedAttribute(nil, []byte(fontValue(value))))
}

func isFontColorAttribute(name []byte) bool {
	switch string(name) {
	case "auto", "indexed", "rgb", "theme", "tint":
		return true
	}
	return false
}

func readFontElement(font *runFont, name []byte, attributes *xmlAttributes) {
	value, found := attributes.get("val")
	switch string(name) {
	case "b":
		font.bold = !found || isOnFontValue(value)
	case "i":
		font.italic = !found || isOnFontValue(value)
	case "strike":
		font.strike = !found || isOnFontValue(value)
	case "u":
		if !found {
			font.underline, font.underlineAttributes = true, ""
		} else if string(value) != "none" {
			font.underline, font.underlineAttributes = true, ` val="`+escapedFontValue(value)+`"`
		}
	case "vertAlign":
		if found && string(value) != "baseline" {
			font.verticalAlign = fontValue(value)
		}
	case "sz":
		if found {
			font.size = fontValue(value)
		}
	case "name":
		if found {
			font.name = fontValue(value)
		}
	case "family", "charset", "scheme":
		if found && len(font.rest) < maxFontRestEntries {
			font.rest = append(font.rest, [2]string{string(name), fontValue(value)})
		}
	case "color":
		readFontColor(font, attributes)
	}
}

func readFontColor(font *runFont, attributes *xmlAttributes) {
	var color []byte
	for position := 0; position < attributes.count; position++ {
		if !isFontColorAttribute(attributes.names[position]) {
			continue
		}
		color = append(color, ' ')
		color = append(color, attributes.names[position]...)
		color = append(color, '=', '"')
		color = append(color, escapedFontValue(attributes.values[position])...)
		color = append(color, '"')
	}
	if len(color) > 0 {
		font.color = string(color)
	}
}

func (s *stylesScan) openFont(name []byte, attributes *xmlAttributes) {
	switch {
	case string(name) == "fonts":
		s.inFonts = true
	case string(name) == "font":
		s.inFont = len(s.fonts) < maxTemplateFonts
		if s.inFont {
			s.fonts = append(s.fonts, cellRunFont(&Style{}))
		}
	case s.inFont:
		readFontElement(&s.fonts[len(s.fonts)-1], name, attributes)
	}
}

func (s *stylesScan) closeFont(name []byte) {
	switch string(name) {
	case "fonts":
		s.inFonts, s.inFont = false, false
	case "font":
		s.inFont = false
	}
}

func (d *styleDeriver) runFont(style int) *runFont {
	if font, found := d.runFonts[style]; found {
		return font
	}
	font := d.templateFont(style)
	if d.runFonts == nil {
		d.runFonts = map[int]*runFont{}
	}
	d.runFonts[style] = font
	return font
}

func (d *styleDeriver) templateFont(style int) *runFont {
	fallback := cellRunFont(&Style{})
	if d.plan == nil {
		return &fallback
	}
	fontID := 0.0
	if raw, found := d.plan.rawXf[style]; found {
		for _, attribute := range raw.attributes {
			if attribute.name != "fontId" {
				continue
			}
			number, valid := jsToNumber([]byte(attribute.value))
			if !valid {
				return &fallback
			}
			fontID = number
		}
	}
	index := int(fontID)
	if float64(index) != fontID || index < 0 || index >= len(d.plan.fonts) {
		return &fallback
	}
	return &d.plan.fonts[index]
}
