package xlsx

import (
	"fmt"
	"strings"
)

const (
	maxSharedFormulas      = 65536
	maxSharedFormulaBytes  = 33554432
	maxSharedIndex         = 2147483647
	maxRefPreviewBytes     = 40
	evictionCompactPending = 2 * maxSharedFormulas
)

const (
	formulaNone = iota
	formulaPlain
	formulaShared
	formulaArray
)

type sharedFormula struct {
	row      int
	column   int
	compiled compiledFormula
	lastRow  int
	bytes    int64
}

type sheetFormulas struct {
	kind             int
	inFormula        bool
	text             []byte
	decoded          []byte
	scratch          []byte
	ref              string
	hasRef           bool
	index            string
	arrayRange       string
	shared           map[int]sharedFormula
	sharedBytes      int64
	evictions        map[int][]int
	evictedUpTo      int
	pendingEvictions int
	areas            arrayAreas
}

func (f *sheetFormulas) open(attributes *xmlAttributes) {
	kind, _ := attributes.get("t")
	if string(kind) == "dataTable" {
		return
	}
	f.inFormula = true
	f.text = f.text[:0]
	f.arrayRange = ""
	f.hasRef = false
	switch string(kind) {
	case "shared":
		f.kind = formulaShared
		index, _ := attributes.get("si")
		f.index = string(index)
		ref, found := attributes.get("ref")
		f.ref, f.hasRef = string(ref), found
	case "array":
		f.kind = formulaArray
		ref, found := attributes.get("ref")
		f.ref, f.hasRef = string(ref), found
	default:
		f.kind = formulaPlain
	}
}

func shownRef(text string) string {
	if len(text) <= maxRefPreviewBytes {
		return strings.ToValidUTF8(text, "�")
	}
	return strings.ToValidUTF8(text[:maxRefPreviewBytes], "�") + "..."
}

func parseSharedIndex(text string) int {
	if len(text) == 0 || len(text) > 10 {
		return -1
	}
	var value int64
	for index := 0; index < len(text); index++ {
		if !isDigit(text[index]) {
			return -1
		}
		value = value*10 + int64(text[index]-'0')
	}
	if value > maxSharedIndex {
		return -1
	}
	return int(value)
}

func lastRowOfRange(text string) int {
	index := 0
	for part := 0; part < 2; part++ {
		column := 0
		letters := 0
		for ; index < len(text) && isLetter(text[index]); index++ {
			column = column*26 + int(text[index]&31)
			letters++
			if letters > 3 {
				return -1
			}
		}
		digits := 0
		row := 0
		for ; index < len(text) && isDigit(text[index]); index++ {
			row = row*10 + int(text[index]-'0')
			digits++
			if digits > 7 {
				return -1
			}
		}
		if letters == 0 || digits == 0 || column > maxSheetColumns || row < 1 || row > maxSheetRows {
			return -1
		}
		if index == len(text) {
			return row
		}
		if part == 1 || text[index] != ':' {
			return -1
		}
		index++
	}
	return -1
}

func (h *sheetRowsHandler) cellName() string {
	return string(appendCellReference(nil, h.rowNumber-1, h.cellColumn))
}

func (h *sheetRowsHandler) closeFormulaCell() (bool, error) {
	formula, found, err := h.resolveFormula()
	if err != nil || !found {
		return false, err
	}
	if h.formula.arrayRange == "" {
		if problem := h.formula.areas.formulaProblem(h.rowNumber-1, h.cellColumn); problem != "" {
			return false, h.badCell("its formula " + problem)
		}
	}
	result := Value{}
	if h.hasValue {
		if result, err = h.cellValue(); err != nil {
			return false, err
		}
	}
	if h.textLimit != nil {
		if result.kind == ValueText {
			if err := h.textLimit.spend(result.text); err != nil {
				return false, err
			}
		}
		if err := h.textLimit.spend(formula); err != nil {
			return false, err
		}
	}
	h.store(FormulaValue{Formula: formula, Result: result, Array: h.formula.arrayRange}.Value())
	return true, nil
}

func (h *sheetRowsHandler) resolveFormula() (string, bool, error) {
	f := h.formula
	raw := f.text
	if hasEscapes(raw) {
		f.decoded = appendDecodedEscapes(f.decoded[:0], raw)
		raw = f.decoded
	}
	if len(raw) > 0 && raw[0] == '=' {
		raw = raw[1:]
	}
	text := validUTF8String(raw)
	f.text = f.text[:0]
	if len(text) > maxFormulaChars && utf16Length(text) > maxFormulaChars {
		return "", false, formulaTooLong("Cell "+h.cellName(), maxFormulaChars)
	}
	switch f.kind {
	case formulaArray:
		if len(text) == 0 {
			return "", false, nil
		}
		if err := h.claimArrayRange(); err != nil {
			return "", false, err
		}
		f.arrayRange = f.ref
		return text, true, nil
	case formulaShared:
		index := parseSharedIndex(f.index)
		if index == -1 {
			return "", false, h.badCell(fmt.Sprintf("the shared formula index \"%s\" is not a number", f.index))
		}
		if len(text) > 0 {
			return text, true, h.registerShared(index, text)
		}
		master, found := f.shared[index]
		if !found {
			return "", false, h.badCell(fmt.Sprintf("it uses the shared formula %d, which has no master cell before it", index))
		}
		f.scratch = appendShifted(f.scratch[:0], master.compiled, h.rowNumber-master.row, h.cellColumn-master.column)
		if len(f.scratch) > maxFormulaChars && utf16UnitsOfBytes(f.scratch) > maxFormulaChars {
			return "", false, formulaTooLong("Cell "+h.cellName(), maxFormulaChars)
		}
		h.rowTextBytes += len(f.scratch)
		if h.rowTextBytes > maxRowTextBytes {
			return "", false, readError(CodeLimit, fmt.Sprintf("Row %d holds more than %d bytes of text", h.rowNumber, maxRowTextBytes))
		}
		return string(f.scratch), true, nil
	}
	return text, len(text) > 0, nil
}

func (h *sheetRowsHandler) claimArrayRange() error {
	f := h.formula
	bounds, ok := parseArrayBounds(f.ref)
	if !ok {
		return h.badCell(fmt.Sprintf("it has an array formula with the bad range \"%s\"", shownRef(f.ref)))
	}
	problem := arrayRangeProblem(bounds, h.rowNumber-1, h.cellColumn)
	if problem == "" {
		problem = f.areas.claim(bounds)
	}
	if problem != "" {
		return h.badCell(fmt.Sprintf("it has an array formula with the range \"%s\" that %s", shownRef(f.ref), problem))
	}
	return nil
}

func (h *sheetRowsHandler) registerShared(index int, text string) error {
	f := h.formula
	compiled := compileFormula(strings.Clone(text))
	bytes := compiled.bytes()
	if f.shared == nil {
		f.shared = map[int]sharedFormula{}
	}
	previous, replaced := f.shared[index]
	if replaced {
		f.sharedBytes -= previous.bytes
		delete(f.shared, index)
	}
	if len(f.shared) >= maxSharedFormulas {
		return readError(CodeLimit, fmt.Sprintf("The sheet has more than %s shared formulas at one time", groupedInteger(maxSharedFormulas)))
	}
	if f.sharedBytes+bytes > maxSharedFormulaBytes {
		return readError(CodeLimit, fmt.Sprintf("The sheet has more than %s bytes of shared formulas", groupedInteger(maxSharedFormulaBytes)))
	}
	lastRow := maxSheetRows
	if f.hasRef {
		if declared := lastRowOfRange(f.ref); declared != -1 {
			lastRow = max(declared, h.rowNumber)
		}
	}
	f.shared[index] = sharedFormula{row: h.rowNumber, column: h.cellColumn, compiled: compiled, lastRow: lastRow, bytes: bytes}
	f.sharedBytes += bytes
	if replaced && previous.lastRow == lastRow {
		return nil
	}
	if f.evictions == nil {
		f.evictions = map[int][]int{}
	}
	f.evictions[lastRow] = append(f.evictions[lastRow], index)
	f.pendingEvictions++
	if f.pendingEvictions > evictionCompactPending {
		f.compactEvictions()
	}
	return nil
}

func (f *sheetFormulas) compactEvictions() {
	evictions := make(map[int][]int, len(f.shared))
	for index, entry := range f.shared {
		evictions[entry.lastRow] = append(evictions[entry.lastRow], index)
	}
	f.evictions = evictions
	f.pendingEvictions = len(f.shared)
}

func (f *sheetFormulas) evict(row int) {
	if len(f.evictions) > 0 && f.shared != nil {
		for last := f.evictedUpTo + 1; last < row; last++ {
			list, found := f.evictions[last]
			if !found {
				continue
			}
			delete(f.evictions, last)
			f.pendingEvictions -= len(list)
			for _, index := range list {
				if entry, live := f.shared[index]; live && entry.lastRow == last {
					f.sharedBytes -= entry.bytes
					delete(f.shared, index)
				}
			}
		}
	}
	f.evictedUpTo = row - 1
}
