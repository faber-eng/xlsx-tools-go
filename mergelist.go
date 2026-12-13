package xlsx

import "fmt"

const (
	maxMergesPerSheet = 1048576
	columnBits        = 14
	columnMask        = 1<<columnBits - 1
	valuesPerMerge    = 3
)

type mergeList struct {
	values []uint32
}

func (m *mergeList) length() int {
	return len(m.values) / valuesPerMerge
}

func (m *mergeList) add(firstRow, firstColumn, lastRow, lastColumn int) error {
	if m.length() >= maxMergesPerSheet {
		return fmt.Errorf("xlsx: the sheet has more than %d merged cells. Use fewer colspan and rowspan cells, or start a new sheet with AddSheet", maxMergesPerSheet)
	}
	m.values = append(m.values, uint32(firstRow), uint32(lastRow), uint32(firstColumn)<<columnBits|uint32(lastColumn))
	return nil
}

func (m *mergeList) appendReference(dst []byte, index int) []byte {
	offset := index * valuesPerMerge
	columns := m.values[offset+2]
	dst = appendCellReference(dst, int(m.values[offset]), int(columns>>columnBits))
	dst = append(dst, ':')
	return appendCellReference(dst, int(m.values[offset+1]), int(columns&columnMask))
}
