package xlsx

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxRunsPerCell   = 1024
	minRunFontSize   = 1
	runSizeHundredth = 100

	sampleCharactersPerRun = 16
)

const (
	runBold uint16 = 1 << iota
	runItalic
	runUnderline
	runStrike
	runSuperscript
	runSubscript
	runNotBold
	runNotItalic
	runNotUnderline
	runNotStrike
	runColored
)

var runColorPattern = regexp.MustCompile(`(?i)^#?([0-9a-f]{3}|[0-9a-f]{6}|[0-9a-f]{8})$`)

type runPosition uint8

const (
	positionDefault runPosition = iota
	positionSuperscript
	positionSubscript
)

type runStyle struct {
	weight    string
	italic    Italic
	underline Underline
	strike    Strike
	position  runPosition
	colored   bool
	color     uint32
	size      float64
}

type TextRun struct {
	text       string
	style      runStyle
	colorText  string
	colorGiven bool
	sizeGiven  bool
}

type runFormat struct {
	bits  uint16
	size  uint16
	color uint32
}

type textRun struct {
	start uint32
	runFormat
}

type richText struct {
	runs []textRun
	err  error
}

func Run(text string) TextRun {
	return TextRun{text: text}
}

func (r TextRun) Bold() TextRun {
	r.style.weight = "bold"
	return r
}

func (r TextRun) WithoutBold() TextRun {
	r.style.weight = "normal"
	return r
}

func (r TextRun) Italic() TextRun {
	r.style.italic = ItalicOn
	return r
}

func (r TextRun) WithoutItalic() TextRun {
	r.style.italic = ItalicOff
	return r
}

func (r TextRun) Underline() TextRun {
	r.style.underline = UnderlineOn
	return r
}

func (r TextRun) WithoutUnderline() TextRun {
	r.style.underline = UnderlineOff
	return r
}

func (r TextRun) Strike() TextRun {
	r.style.strike = StrikeOn
	return r
}

func (r TextRun) WithoutStrike() TextRun {
	r.style.strike = StrikeOff
	return r
}

func (r TextRun) Color(color string) TextRun {
	r.colorText = color
	r.colorGiven = true
	return r
}

func (r TextRun) FontSize(points float64) TextRun {
	r.style.size = points
	r.sizeGiven = true
	return r
}

func (r TextRun) Superscript() TextRun {
	r.style.position = positionSuperscript
	return r
}

func (r TextRun) Subscript() TextRun {
	r.style.position = positionSubscript
	return r
}

func RichText(runs ...TextRun) Value {
	text, kept, err := buildRichText(runs)
	return richValue(text, &richText{runs: kept, err: err})
}

func richValue(text string, rich *richText) Value {
	return Value{kind: ValueRichText, text: text, detail: &valueDetail{rich: rich}}
}

func buildRichText(runs []TextRun) (string, []textRun, error) {
	if len(runs) > maxRunsPerCell {
		return "", nil, fmt.Errorf("xlsx: richText takes %d runs at most. The list has %d runs.", maxRunsPerCell, len(runs))
	}
	var list runList
	var text strings.Builder
	units := 0
	full := false
	for index := range runs {
		format, err := runs[index].format(index + 1)
		if err != nil {
			return "", nil, err
		}
		if runs[index].text == "" || full {
			continue
		}
		piece := truncateUTF16(runs[index].text, maxCellTextLength-units)
		full = len(piece) < len(runs[index].text)
		if piece == "" {
			continue
		}
		list.add(text.Len(), format)
		text.WriteString(piece)
		units += utf16Length(piece)
	}
	return text.String(), list.finish(text.String()), nil
}

func (r *TextRun) format(number int) (runFormat, error) {
	style := r.style
	if r.colorGiven {
		color := jsTrim(r.colorText)
		if !runColorPattern.MatchString(color) {
			return runFormat{}, fmt.Errorf("xlsx: Run %d of richText: color must be a hex color such as \"#ff0000\"", number)
		}
		style.colored, style.color = true, argbNumber(color)
	}
	if r.sizeGiven && !(style.size >= minRunFontSize && style.size <= maxFontSize) {
		return runFormat{}, fmt.Errorf("xlsx: Run %d of richText: fontSize must be a number from %d to %d", number, minRunFontSize, maxFontSize)
	}
	return style.format(), nil
}

func argbNumber(color string) uint32 {
	number, _ := strconv.ParseUint(toARGB(color), 16, 32)
	return uint32(number)
}

func (s runStyle) format() runFormat {
	var format runFormat
	switch s.weight {
	case "bold":
		format.bits |= runBold
	case "normal":
		format.bits |= runNotBold
	}
	switch s.italic {
	case ItalicOn:
		format.bits |= runItalic
	case ItalicOff:
		format.bits |= runNotItalic
	}
	switch s.underline {
	case UnderlineOn:
		format.bits |= runUnderline
	case UnderlineOff:
		format.bits |= runNotUnderline
	}
	switch s.strike {
	case StrikeOn:
		format.bits |= runStrike
	case StrikeOff:
		format.bits |= runNotStrike
	}
	switch s.position {
	case positionSuperscript:
		format.bits |= runSuperscript
	case positionSubscript:
		format.bits |= runSubscript
	}
	if s.colored {
		format.bits |= runColored
		format.color = s.color
	}
	format.size = uint16(math.Round(s.size * runSizeHundredth))
	return format
}

type runList struct {
	runs []textRun
	full bool
}

func (l *runList) reset() {
	l.runs = l.runs[:0]
	l.full = false
}

func (l *runList) add(start int, format runFormat) bool {
	if l.full {
		return true
	}
	if len(l.runs) == 0 && start > 0 {
		l.runs = append(l.runs, textRun{})
	}
	count := len(l.runs)
	if count > 0 && l.runs[count-1].runFormat == format {
		return true
	}
	if count < maxRunsPerCell {
		l.runs = append(l.runs, textRun{start: uint32(start), runFormat: format})
		return true
	}
	l.full = true
	if l.runs[count-2].runFormat == (runFormat{}) {
		l.runs = l.runs[:count-1]
	} else {
		l.runs[count-1].runFormat = runFormat{}
	}
	return false
}

func (l *runList) cut(length int) {
	if l.full {
		for index := len(l.runs) - 1; index > 0 && int(l.runs[index].start) > length; index-- {
			l.runs[index].start = uint32(length)
		}
		return
	}
	for len(l.runs) > 1 && int(l.runs[len(l.runs)-1].start) >= length {
		l.runs = l.runs[:len(l.runs)-1]
	}
}

func (l *runList) finish(text string) []textRun {
	for index := 1; index < len(l.runs); index++ {
		l.runs[index].start = uint32(runeBorder(text, int(l.runs[index].start)))
	}
	length := 0
	formatted := false
	for index, run := range l.runs {
		end := len(text)
		if index+1 < len(l.runs) {
			end = int(l.runs[index+1].start)
		}
		if int(run.start) >= len(text) || int(run.start) >= end {
			continue
		}
		if length > 0 && l.runs[length-1].runFormat == run.runFormat {
			continue
		}
		l.runs[length] = run
		length++
		if run.bits != 0 || run.size != 0 {
			formatted = true
		}
	}
	if !formatted {
		return nil
	}
	return append(make([]textRun, 0, length), l.runs[:length]...)
}

func runeBorder(text string, position int) int {
	if position >= len(text) || utf8.RuneStart(text[position]) {
		return position
	}
	first := position
	for first > 0 && position-first < utf8.UTFMax-1 && !utf8.RuneStart(text[first]) {
		first--
	}
	_, size := utf8.DecodeRuneInString(text[first:])
	if first+size > position {
		return first + size
	}
	return position
}
