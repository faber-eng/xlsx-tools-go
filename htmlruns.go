package xlsx

import (
	"fmt"
	"slices"
)

const maxOpenInlineTags = 256

type inlineTag struct {
	name  string
	style runStyle
}

var inlineTags = [...]inlineTag{
	{"b", runStyle{weight: "bold"}},
	{"strong", runStyle{weight: "bold"}},
	{"i", runStyle{italic: ItalicOn}},
	{"em", runStyle{italic: ItalicOn}},
	{"u", runStyle{underline: UnderlineOn}},
	{"ins", runStyle{underline: UnderlineOn}},
	{"s", runStyle{strike: StrikeOn}},
	{"strike", runStyle{strike: StrikeOn}},
	{"del", runStyle{strike: StrikeOn}},
	{"sub", runStyle{position: positionSubscript}},
	{"sup", runStyle{position: positionSuperscript}},
	{"span", runStyle{}},
}

func inlineTagIndex(name []byte) (int, bool) {
	for index := range inlineTags {
		if string(name) == inlineTags[index].name {
			return index, true
		}
	}
	return 0, false
}

func inlineTagNames() []string {
	names := make([]string, len(inlineTags))
	for index := range inlineTags {
		names[index] = inlineTags[index].name
	}
	return names
}

func (s runStyle) merged(own runStyle) runStyle {
	if own.weight != "" {
		s.weight = own.weight
	}
	if own.italic != ItalicDefault {
		s.italic = own.italic
	}
	if own.underline != UnderlineDefault {
		s.underline = own.underline
	}
	if own.strike != StrikeDefault {
		s.strike = own.strike
	}
	if own.position != positionDefault {
		s.position = own.position
	}
	if own.colored {
		s.colored, s.color = true, own.color
	}
	if own.size != 0 {
		s.size = own.size
	}
	return s
}

type openInlineTag struct {
	tag    int
	own    runStyle
	total  runStyle
	format runFormat
}

type htmlRichText struct {
	logger   func(string)
	reported bool
	active   bool
	open     []openInlineTag
	ignored  [len(inlineTags)]int
	list     runList
}

func newHTMLRichText(logger func(string)) *htmlRichText {
	return &htmlRichText{logger: logger}
}

func (h *htmlRichText) startCell() {
	if !h.active {
		return
	}
	h.active = false
	h.open = h.open[:0]
	h.ignored = [len(inlineTags)]int{}
	h.list.reset()
}

func (h *htmlRichText) totalBefore(position int) runStyle {
	if position == 0 {
		return runStyle{}
	}
	return h.open[position-1].total
}

func (h *htmlRichText) openTag(tag int, styleAttribute []byte) {
	h.active = true
	if len(h.open) >= maxOpenInlineTags {
		h.ignored[tag]++
		return
	}
	own := inlineTags[tag].style
	if len(styleAttribute) > 0 {
		own = own.merged(parseRunStyle(string(styleAttribute)))
	}
	total := h.totalBefore(len(h.open)).merged(own)
	h.open = append(h.open, openInlineTag{tag: tag, own: own, total: total, format: total.format()})
}

func (h *htmlRichText) closeTag(name []byte) {
	tag, found := inlineTagIndex(name)
	if !found {
		return
	}
	if h.ignored[tag] > 0 {
		h.ignored[tag]--
		return
	}
	position := len(h.open) - 1
	for position >= 0 && h.open[position].tag != tag {
		position--
	}
	if position < 0 {
		return
	}
	h.open = slices.Delete(h.open, position, position+1)
	for index := position; index < len(h.open); index++ {
		h.open[index].total = h.totalBefore(index).merged(h.open[index].own)
		h.open[index].format = h.open[index].total.format()
	}
}

func (h *htmlRichText) mark(start int) {
	var format runFormat
	if len(h.open) > 0 {
		format = h.open[len(h.open)-1].format
	}
	if h.list.add(start, format) || h.reported {
		return
	}
	h.reported = true
	if h.logger != nil {
		h.logger(fmt.Sprintf("A cell has more than %d parts with a format. The rest of its text has the format of the cell.", maxRunsPerCell))
	}
}
