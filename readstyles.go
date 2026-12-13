package xlsx

import "fmt"

const (
	maxStyleEntries         = 1000000
	maxCustomNumberFormats  = 65536
	initialStyleFlagsLength = 256
)

type dateStyleFlags struct {
	flags []byte
}

func (f *dateStyleFlags) isDate(styleIndex int) bool {
	return styleIndex >= 0 && styleIndex < len(f.flags) && f.flags[styleIndex] == 1
}

func (f *dateStyleFlags) add(isDate bool) error {
	if len(f.flags) >= maxStyleEntries {
		return readError(CodeLimit, fmt.Sprintf("The workbook has more than %d cell styles", maxStyleEntries))
	}
	flag := byte(0)
	if isDate {
		flag = 1
	}
	f.flags = append(f.flags, flag)
	return nil
}

type stylesHandler struct {
	dateStyles    dateStyleFlags
	customFormats map[int]bool
	inFormats     bool
	inCellXfs     bool
}

func newStylesHandler() *stylesHandler {
	return &stylesHandler{
		dateStyles:    dateStyleFlags{flags: make([]byte, 0, initialStyleFlagsLength)},
		customFormats: map[int]bool{},
	}
}

func (h *stylesHandler) wantsText() bool {
	return false
}

func (h *stylesHandler) text(_ []byte) error {
	return nil
}

func attributeInt(attributes *xmlAttributes, name string) (int, bool) {
	value, found := attributes.get(name)
	if !found {
		return 0, false
	}
	number, valid := jsToNumber(value)
	if !valid || number != float64(int(number)) {
		return 0, false
	}
	return int(number), true
}

func (h *stylesHandler) open(name []byte, attributes *xmlAttributes) error {
	switch string(name) {
	case "numFmts":
		h.inFormats = true
	case "numFmt":
		if !h.inFormats {
			return nil
		}
		if len(h.customFormats) >= maxCustomNumberFormats {
			return readError(CodeLimit, fmt.Sprintf("The workbook has more than %d number formats", maxCustomNumberFormats))
		}
		code, _ := attributes.get("formatCode")
		if id, valid := attributeInt(attributes, "numFmtId"); valid {
			h.customFormats[id] = isDateFormatCode(code)
		}
	case "cellXfs":
		h.inCellXfs = true
	case "xf":
		if !h.inCellXfs {
			return nil
		}
		id, valid := attributeInt(attributes, "numFmtId")
		if !valid {
			if _, present := attributes.get("numFmtId"); !present {
				id, valid = 0, true
			}
		}
		isDate := false
		if valid {
			custom, isCustom := h.customFormats[id]
			isDate = custom
			if !isCustom {
				isDate = isBuiltinDateFormat(id)
			}
		}
		return h.dateStyles.add(isDate)
	}
	return nil
}

func (h *stylesHandler) close(name []byte) error {
	switch string(name) {
	case "numFmts":
		h.inFormats = false
	case "cellXfs":
		h.inCellXfs = false
	}
	return nil
}
