package xlsx

import "strings"

type Lock uint8

const (
	LockDefault Lock = iota
	LockOn
	LockOff
)

func (r *styleRegistry) unlockedIndexOf(index int) (int, error) {
	if unlocked, found := r.unlockedIndexes[index]; found {
		return unlocked, nil
	}
	format := strings.Replace(r.cellFormats.items[index], "><alignment", ` applyProtection="1"><alignment`, 1)
	unlocked, err := r.addCellFormat(strings.Replace(format, "</xf>", `<protection locked="0"/></xf>`, 1))
	if err != nil {
		return 0, err
	}
	if r.unlockedIndexes == nil {
		r.unlockedIndexes = make(map[int]int)
	}
	r.unlockedIndexes[index] = unlocked
	return unlocked, nil
}

func (r *styleRegistry) differentialIndexOf(dxf string) int {
	if r.differentialFormats == nil {
		r.differentialFormats = newInternedList()
	}
	return r.differentialFormats.indexOf(dxf)
}

func (w *workbook) protectedStyleIndex(style *Style, columnIndex int) (int, error) {
	index, err := w.styleIndex(style, columnIndex)
	if err != nil {
		return 0, err
	}
	lock := style.Locked
	if columns := w.sheet.columnOverrides; columnIndex < len(columns) {
		column := columns[columnIndex]
		if column.Wrap != WrapDefault || column.VerticalAlign != "" {
			if index, err = w.styles.indexOf(applyColumnStyle(*style, columns, columnIndex)); err != nil {
				return 0, err
			}
		}
		if lock == LockDefault {
			lock = column.Locked
		}
	}
	if lock == LockOff {
		return w.styles.unlockedIndexOf(index)
	}
	return index, nil
}
