package xlsx

import "fmt"

type sharedMaster struct {
	row      int
	column   int
	compiled compiledFormula
	lastRow  int
	bytes    int64
}

type sharedFormulaTable struct {
	masters         map[int]sharedMaster
	evictions       map[int][]int
	bytes           int64
	pending         int
	evictedUpTo     int
	expandedChars   *int64
	maxExpandedChar int64
	sheetName       string
	scratch         []byte
}

func newSharedFormulaTable(maxExpandedChars int64, sheetName string) *sharedFormulaTable {
	return &sharedFormulaTable{
		expandedChars:   new(int64),
		masters:         map[int]sharedMaster{},
		evictions:       map[int][]int{},
		maxExpandedChar: maxExpandedChars,
		sheetName:       sheetName,
	}
}

func (t *sharedFormulaTable) register(index, row, column int, text, ref string, hasRef bool) error {
	compiled := compileFormula(text)
	bytes := compiled.bytes()
	if previous, found := t.masters[index]; found {
		t.bytes -= previous.bytes
		delete(t.masters, index)
	}
	if len(t.masters) >= maxSharedFormulas {
		return readError(CodeLimit, fmt.Sprintf("The sheet has more than %s shared formulas at one time", groupedInteger(maxSharedFormulas)))
	}
	if t.bytes+bytes > maxSharedFormulaBytes {
		return readError(CodeLimit, fmt.Sprintf("The sheet has more than %s bytes of shared formulas", groupedInteger(maxSharedFormulaBytes)))
	}
	lastRow := maxSheetRows
	if hasRef {
		if bounds, ok := parseRangeText(ref); ok {
			lastRow = max(bounds.lastRow, row)
		}
	}
	t.masters[index] = sharedMaster{row: row, column: column, compiled: compiled, lastRow: lastRow, bytes: bytes}
	t.bytes += bytes
	t.evictions[lastRow] = append(t.evictions[lastRow], index)
	t.pending++
	if t.pending > evictionCompactPending {
		t.compact()
	}
	return nil
}

func (t *sharedFormulaTable) expand(index, row, column int) (string, bool, error) {
	master, found := t.masters[index]
	if !found {
		return "", false, nil
	}
	t.scratch = appendShifted(t.scratch[:0], master.compiled, row-master.row, column-master.column)
	units := int64(utf16UnitsOfBytes(t.scratch))
	*t.expandedChars += units
	if *t.expandedChars > t.maxExpandedChar {
		return "", false, readError(CodeLimit, fmt.Sprintf(
			"The shared formulas of the sheets expand to more than %s characters. The count passed the limit in the sheet \"%s\". This is the maxUncompressedBytes limit for the text that the library adds when it gives each cell its own formula.",
			groupedInteger64(t.maxExpandedChar), t.sheetName))
	}
	if units > maxFormulaChars {
		return "", false, readError(CodeLimit, fmt.Sprintf("A shared formula is longer than %d characters at row %d", maxFormulaChars, row))
	}
	return string(t.scratch), true, nil
}

func (t *sharedFormulaTable) advance(row int) {
	if len(t.evictions) > 0 {
		for last := t.evictedUpTo + 1; last < row; last++ {
			list, found := t.evictions[last]
			if !found {
				continue
			}
			delete(t.evictions, last)
			t.pending -= len(list)
			for _, index := range list {
				if entry, live := t.masters[index]; live && entry.lastRow == last {
					t.bytes -= entry.bytes
					delete(t.masters, index)
				}
			}
		}
	}
	if row-1 > t.evictedUpTo {
		t.evictedUpTo = row - 1
	}
}

func (t *sharedFormulaTable) compact() {
	evictions := make(map[int][]int, len(t.masters))
	for index, entry := range t.masters {
		evictions[entry.lastRow] = append(evictions[entry.lastRow], index)
	}
	t.evictions = evictions
	t.pending = len(t.masters)
}
