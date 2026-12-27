package xlsx

import (
	"fmt"
	"sync/atomic"
)

const (
	odsStylesPart        = "styles.xml"
	maxODSStyles         = 65536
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
	units      int
	openFormat string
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

func (t *odsStyleTable) open(space uint8, name []byte, attributes *namespaceAttributes) (bool, error) {
	if space == styleSpace && string(name) == "style" {
		if family, _ := attributes.getIn(styleSpace, "family"); string(family) == "table-cell" {
			return false, t.addCell(attributes)
		}
		return false, nil
	}
	if space != numberSpace {
		return false, nil
	}
	format := odsStyleName(attributes, "name")
	if format == "" {
		return false, nil
	}
	isTime := string(name) == "time-style"
	truncates, _ := attributes.getIn(numberSpace, "truncate-on-overflow")
	isDuration := isTime && string(truncates) == "false"
	if err := t.count(utf16Length(format)); err != nil {
		return false, err
	}
	t.formats[format] = isDuration
	t.openFormat = format
	return isTime && !isDuration, nil
}

func (t *odsStyleTable) openChild(space uint8, name []byte, attributes *namespaceAttributes) {
	if space != styleSpace || string(name) != "map" {
		return
	}
	section, _ := attributes.getIn(styleSpace, "apply-style-name")
	if t.formats[string(section)] {
		t.formats[t.openFormat] = true
	}
}

func (t *odsStyleTable) addCell(attributes *namespaceAttributes) error {
	name := odsStyleName(attributes, "name")
	if name == "" {
		return nil
	}
	style := odsCellStyle{parent: odsStyleName(attributes, "parent-style-name"), format: odsStyleName(attributes, "data-style-name")}
	if err := t.count(utf16Length(name) + utf16Length(style.parent) + utf16Length(style.format)); err != nil {
		return err
	}
	t.cells[name] = style
	return nil
}

func (t *odsStyleTable) count(units int) error {
	if len(t.cells)+len(t.formats) >= maxODSStyles {
		return readError(CodeLimit, fmt.Sprintf("The .ods file has more than %d cell styles and number formats", maxODSStyles))
	}
	t.units += units
	if t.units > maxODSStyleTextUnits {
		return readError(CodeLimit, fmt.Sprintf("The .ods file has more than %d characters in the names of its cell styles and number formats", maxODSStyleTextUnits))
	}
	return nil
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

func odsDurationStyles(content, common *odsStyleTable) map[string]struct{} {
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
	return names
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
		hasSections, err := h.table.open(space, name, attributes)
		if err != nil {
			return err
		}
		if hasSections {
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
	common := newODSStyleTable()
	entry, found := archive.find(odsStylesPart)
	if !found {
		return odsDurationStyles(content, common), nil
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
	return odsDurationStyles(content, common), nil
}
