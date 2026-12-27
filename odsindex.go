package xlsx

import (
	"fmt"
	"regexp"
)

const (
	officeSpace  uint8 = 1
	styleSpace   uint8 = 2
	tableSpace   uint8 = 3
	textSpace    uint8 = 4
	calcextSpace uint8 = 5
	numberSpace  uint8 = 6

	odsContentPart           = "content.xml"
	maxHiddenODSStyles       = 65536
	maxHiddenODSStyleUnits   = 4194304
	maxODSStyleNameUnits     = 1024
	maxODSTypeInMessageChars = 100
)

var odsNamespaces = []string{
	"urn:oasis:names:tc:opendocument:xmlns:office:1.0",
	"urn:oasis:names:tc:opendocument:xmlns:style:1.0",
	"urn:oasis:names:tc:opendocument:xmlns:table:1.0",
	"urn:oasis:names:tc:opendocument:xmlns:text:1.0",
	"urn:org:documentfoundation:names:experimental:calc:xmlns:calcext:1.0",
	"urn:oasis:names:tc:opendocument:xmlns:datastyle:1.0",
}

var externalLinkTablePattern = regexp.MustCompile(`(?s)^'[A-Za-z][A-Za-z0-9+.\-]*:[^#]*'#.`)

type odsPlace uint8

const (
	odsBeforeRoot odsPlace = iota
	odsInDocument
	odsInStyles
	odsInStyle
	odsInFormat
	odsInBody
	odsInSpreadsheet
)

type odsSheet struct {
	name  string
	state SheetState
	start int64
	end   int64
}

type odsIndexHandler struct {
	scanner          *namespaceScanner
	sheets           []odsSheet
	scope            *namespaceScope
	place            odsPlace
	inSkipped        bool
	inSheet          bool
	styleName        string
	hasStyleName     bool
	hiddenStyles     map[string]struct{}
	hiddenStyleUnits int
	cellStyles       *odsStyleTable
	sawRoot          bool
	sawBody          bool
	sawSpreadsheet   bool
}

func newODSIndexHandler() *odsIndexHandler {
	return &odsIndexHandler{hiddenStyles: map[string]struct{}{}, cellStyles: newODSStyleTable()}
}

func (h *odsIndexHandler) wantsText() bool {
	return false
}

func (h *odsIndexHandler) text(_ []byte) error {
	return nil
}

func (h *odsIndexHandler) open(name []byte, attributes *namespaceAttributes) error {
	space := h.scanner.elementSpace
	switch h.place {
	case odsBeforeRoot:
		return h.openRoot(space, name)
	case odsInDocument:
		switch {
		case space == officeSpace && string(name) == "automatic-styles":
			h.place = odsInStyles
		case space == officeSpace && string(name) == "body":
			return h.openBody()
		default:
			h.skip()
		}
	case odsInStyles:
		if space == styleSpace && string(name) == "style" {
			if family, _ := attributes.getIn(styleSpace, "family"); string(family) == "table" {
				h.openStyle(attributes)
				return nil
			}
		}
		hasSections, err := h.cellStyles.open(space, name, attributes)
		if err != nil {
			return err
		}
		if hasSections {
			h.place = odsInFormat
			return nil
		}
		h.skip()
	case odsInFormat:
		h.cellStyles.openChild(space, name, attributes)
		h.skip()
	case odsInStyle:
		if space == styleSpace && string(name) == "table-properties" {
			if display, _ := attributes.getIn(tableSpace, "display"); string(display) == "false" {
				if err := h.hideStyle(); err != nil {
					return err
				}
			}
		}
		h.skip()
	case odsInBody:
		return h.openBodyChild(space, name)
	case odsInSpreadsheet:
		if space == tableSpace && string(name) == "table" {
			if err := h.openTable(attributes); err != nil {
				return err
			}
		}
		h.skip()
	}
	return nil
}

func (h *odsIndexHandler) close(_ []byte) error {
	if h.inSkipped {
		h.inSkipped = false
		if h.inSheet {
			h.sheets[len(h.sheets)-1].end = h.scanner.tokenEnd()
			h.inSheet = false
		}
		return nil
	}
	switch h.place {
	case odsInSpreadsheet:
		h.place = odsInBody
	case odsInStyle, odsInFormat:
		h.place = odsInStyles
	case odsInStyles, odsInBody:
		h.place = odsInDocument
	case odsInDocument:
		h.place = odsBeforeRoot
	}
	return nil
}

func (h *odsIndexHandler) finish() error {
	h.hiddenStyles = nil
	if !h.sawSpreadsheet {
		return readError(CodeBadXML, odsContentPart+" is not a valid OpenDocument part: it has no office:spreadsheet element.")
	}
	return nil
}

func (h *odsIndexHandler) skip() {
	h.inSkipped = true
	h.scanner.skipElement()
}

func odsElementInMessage(name []byte) string {
	return latin1Text(name[:min(len(name), maxODSTypeInMessageChars)])
}

func odsNotSpreadsheetError(kind string) error {
	return readError(CodeUnsupported, fmt.Sprintf("The file is an OpenDocument file of the type \"%s\", not a spreadsheet.", kind))
}

func (h *odsIndexHandler) openRoot(space uint8, name []byte) error {
	if h.sawRoot {
		return readError(CodeBadXML, odsContentPart+" is not valid XML: the part has more than one root element")
	}
	h.sawRoot = true
	if space != officeSpace || string(name) != "document-content" {
		return readError(CodeBadXML, fmt.Sprintf("%s is not a valid OpenDocument part: the root element is \"%s\", not \"office:document-content\".", odsContentPart, odsElementInMessage(name)))
	}
	h.place = odsInDocument
	return nil
}

func odsSecondElementError(name string) error {
	return readError(CodeBadXML, fmt.Sprintf("%s is not a valid OpenDocument part: it has more than one %s element.", odsContentPart, name))
}

func (h *odsIndexHandler) openBody() error {
	if h.sawBody {
		return odsSecondElementError("office:body")
	}
	h.sawBody = true
	h.place = odsInBody
	return nil
}

func (h *odsIndexHandler) openBodyChild(space uint8, name []byte) error {
	if space != officeSpace || string(name) != "spreadsheet" {
		return odsNotSpreadsheetError(odsElementInMessage(name))
	}
	if h.sawSpreadsheet {
		return odsSecondElementError("office:spreadsheet")
	}
	h.sawSpreadsheet = true
	h.place = odsInSpreadsheet
	return nil
}

func (h *odsIndexHandler) openStyle(attributes *namespaceAttributes) {
	name, found := attributes.getIn(styleSpace, "name")
	h.hasStyleName = found && !unitsExceed(name, maxODSStyleNameUnits)
	h.styleName = ""
	if h.hasStyleName {
		h.styleName = string(name)
	}
	h.place = odsInStyle
}

func (h *odsIndexHandler) hideStyle() error {
	if !h.hasStyleName {
		return nil
	}
	if _, present := h.hiddenStyles[h.styleName]; present {
		return nil
	}
	if len(h.hiddenStyles) >= maxHiddenODSStyles {
		return readError(CodeLimit, fmt.Sprintf("The .ods file has more than %d hidden table styles", maxHiddenODSStyles))
	}
	h.hiddenStyleUnits += utf16Length(h.styleName)
	if h.hiddenStyleUnits > maxHiddenODSStyleUnits {
		return readError(CodeLimit, fmt.Sprintf("The .ods file has more than %d characters in the names of its hidden table styles", maxHiddenODSStyleUnits))
	}
	h.hiddenStyles[h.styleName] = struct{}{}
	return nil
}

func (h *odsIndexHandler) openTable(attributes *namespaceAttributes) error {
	name, found := attributes.getIn(tableSpace, "name")
	if found && externalLinkTablePattern.Match(name) {
		return nil
	}
	if len(h.sheets) >= maxSheets {
		return readError(CodeLimit, fmt.Sprintf("The workbook has more than %d sheets", maxSheets))
	}
	if unitsExceed(name, maxSheetNameChars) {
		return readError(CodeLimit, fmt.Sprintf("A sheet name is longer than %d characters", maxSheetNameChars))
	}
	if h.scope == nil {
		scope := h.scanner.outerScope()
		h.scope = &scope
	}
	state := SheetVisible
	if style, styled := attributes.getIn(tableSpace, "style-name"); styled {
		if _, hidden := h.hiddenStyles[string(style)]; hidden {
			state = SheetHidden
		}
	}
	var sheetName string
	if found {
		sheetName = string(name)
	} else {
		sheetName = fmt.Sprintf("Sheet%d", len(h.sheets)+1)
	}
	h.sheets = append(h.sheets, odsSheet{name: sheetName, state: state, start: h.scanner.tokenStart(), end: h.scanner.tokenEnd()})
	h.inSheet = true
	return nil
}
