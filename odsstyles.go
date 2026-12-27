package xlsx

import (
	"fmt"
	"sync/atomic"
)

const (
	odsStylesPart        = "styles.xml"
	maxODSCellStyles     = 131072
	maxODSFormats        = 65536
	maxODSStyleTextUnits = 4194304
	maxODSStyleParents   = 16
)

type odsCellStyle struct {
	parent string
	format string
}

type odsStyleTable struct {
	cells      map[string]odsCellStyle
	formats    map[string]bool
	sections   []odsFormatSection
	units      int
	openFormat string
	failure    error
}

type odsFormatSection struct {
	format  string
	section string
}

func newODSStyleTable() *odsStyleTable {
	return &odsStyleTable{cells: map[string]odsCellStyle{}, formats: map[string]bool{}}
}

func odsStyleName(attributes *namespaceAttributes, name string) string {
	value, found := attributes.getIn(styleSpace, name)
	if !found || unitsExceed(value, maxODSStyleNameUnits) {
		return ""
	}
	return string(value)
}

func (t *odsStyleTable) open(space uint8, name []byte, attributes *namespaceAttributes) bool {
	if t.failure != nil {
		return false
	}
	if space == styleSpace && string(name) == "style" {
		if family, _ := attributes.getIn(styleSpace, "family"); string(family) == "table-cell" {
			t.addCell(attributes)
		}
		return false
	}
	if space != numberSpace {
		return false
	}
	format := odsStyleName(attributes, "name")
	if format == "" {
		return false
	}
	isTime := string(name) == "time-style"
	truncates, _ := attributes.getIn(numberSpace, "truncate-on-overflow")
	isDuration := isTime && string(truncates) == "false"
	if !t.hasRoom(len(t.formats)+len(t.sections), maxODSFormats, "number formats", utf16Length(format)) {
		return false
	}
	t.formats[format] = isDuration
	t.openFormat = format
	return isTime && !isDuration
}

func (t *odsStyleTable) openChild(space uint8, name []byte, attributes *namespaceAttributes) {
	if space != styleSpace || string(name) != "map" {
		return
	}
	section := odsStyleName(attributes, "apply-style-name")
	if section == "" || t.failure != nil {
		return
	}
	if t.hasRoom(len(t.formats)+len(t.sections), maxODSFormats, "number formats", utf16Length(section)) {
		t.sections = append(t.sections, odsFormatSection{t.openFormat, section})
	}
}

func (t *odsStyleTable) finish() error {
	for _, entry := range t.sections {
		if t.formats[entry.section] {
			t.formats[entry.format] = true
		}
	}
	t.sections = nil
	return t.failure
}

func (t *odsStyleTable) addCell(attributes *namespaceAttributes) {
	name := odsStyleName(attributes, "name")
	if name == "" {
		return
	}
	style := odsCellStyle{parent: odsStyleName(attributes, "parent-style-name"), format: odsStyleName(attributes, "data-style-name")}
	if t.hasRoom(len(t.cells), maxODSCellStyles, "cell styles", utf16Length(name)+utf16Length(style.parent)+utf16Length(style.format)) {
		t.cells[name] = style
	}
}

func (t *odsStyleTable) clear() {
	*t = odsStyleTable{failure: t.failure}
}

func (t *odsStyleTable) hasRoom(used, limit int, kind string, units int) bool {
	t.units += units
	if used < limit && t.units <= maxODSStyleTextUnits {
		return true
	}
	if used < limit {
		limit, kind = maxODSStyleTextUnits, "characters in the names of its cell styles and number formats"
	}
	*t = odsStyleTable{failure: readError(CodeLimit, fmt.Sprintf("The .ods file has more than %d %s. With SerialDates, the reader does not use them.", limit, kind))}
	return false
}

func (s odsCellStyle) isDuration(own, common *odsStyleTable) bool {
	current, found := s, true
	for step := 0; step <= maxODSStyleParents && found; step++ {
		if current.format != "" {
			if duration, known := own.formats[current.format]; known {
				return duration
			}
			return common.formats[current.format]
		}
		current, found = common.cells[current.parent]
		own = common
	}
	return false
}

func odsDurationStyles(content, common *odsStyleTable) (map[string]struct{}, error) {
	if err := content.finish(); err != nil {
		return nil, err
	}
	if err := common.finish(); err != nil {
		return nil, err
	}
	names := map[string]struct{}{}
	for name, style := range common.cells {
		if _, replaced := content.cells[name]; !replaced && style.isDuration(common, common) {
			names[name] = struct{}{}
		}
	}
	for name, style := range content.cells {
		if style.isDuration(content, common) {
			names[name] = struct{}{}
		}
	}
	return names, nil
}

type odsStylesPlace uint8

const (
	odsStylesBeforeRoot odsStylesPlace = iota
	odsStylesInDocument
	odsStylesInList
	odsStylesInFormat
)

type odsStylesHandler struct {
	scanner   *namespaceScanner
	table     *odsStyleTable
	place     odsStylesPlace
	inSkipped bool
}

func (h *odsStylesHandler) wantsText() bool {
	return false
}

func (h *odsStylesHandler) text(_ []byte) error {
	return nil
}

func (h *odsStylesHandler) open(name []byte, attributes *namespaceAttributes) error {
	space := h.scanner.elementSpace
	switch h.place {
	case odsStylesBeforeRoot:
		h.place = odsStylesInDocument
		return nil
	case odsStylesInDocument:
		if space == officeSpace && string(name) == "styles" {
			h.place = odsStylesInList
			return nil
		}
	case odsStylesInList:
		if h.table.open(space, name, attributes) {
			h.place = odsStylesInFormat
			return nil
		}
	case odsStylesInFormat:
		h.table.openChild(space, name, attributes)
	}
	h.inSkipped = true
	h.scanner.skipElement()
	return nil
}

func (h *odsStylesHandler) close(_ []byte) error {
	if h.inSkipped {
		h.inSkipped = false
	} else if h.place != odsStylesBeforeRoot {
		h.place--
	}
	return nil
}

func readODSDurationStyles(archive *zipArchive, closed *atomic.Bool, content *odsStyleTable) (map[string]struct{}, error) {
	defer content.clear()
	common := newODSStyleTable()
	entry, found := archive.find(odsStylesPart)
	if !found {
		return odsDurationStyles(content, common)
	}
	reader, err := archive.open(entry, closed)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	handler := &odsStylesHandler{table: common}
	if err := scanODSPart(reader, entry.size, odsStylesPart, handler, func(scanner *namespaceScanner) { handler.scanner = scanner }); err != nil {
		return nil, preferDamage(reader, err)
	}
	return odsDurationStyles(content, common)
}
