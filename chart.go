package xlsx

import "fmt"

const ambiguousColumn = -1

type sheetKeys struct {
	columns    map[string]int
	incomplete bool
}

func (w *Writer) AddChart(cell string, chart Chart) error {
	if err := w.addChart(cell, chart); err != nil {
		return w.fail(err)
	}
	return nil
}

func (w *Writer) addChart(cell string, chart Chart) error {
	if w.closed {
		return errWriterClosed
	}
	dataSheet, err := w.workbook.dataSheetName(chart.DataSheet)
	if err != nil {
		return err
	}
	resolved, err := resolveChart(cell, chart, func(key string) (int, bool, error) {
		return w.keyColumn(dataSheet, key)
	})
	if err != nil {
		return err
	}
	return w.workbook.placeChart(resolved, dataSheet)
}

func (w *Writer) recordKeys(columns []ObjectColumn) {
	stored := &w.openKeys
	if stored.columns == nil {
		stored.columns = make(map[string]int)
	}
	for index := range columns {
		key := columns[index].Key
		first, found := stored.columns[key]
		if !found {
			cost := utf16Length(key) + 1
			if w.storedKeyUnits+cost > maxStoredKeyUnits {
				stored.incomplete = true
				continue
			}
			w.storedKeyUnits += cost
			stored.columns[key] = index
			continue
		}
		if first != index {
			stored.columns[key] = ambiguousColumn
		}
	}
}

func (w *Writer) keyColumn(sheetName, key string) (int, bool, error) {
	stored := w.openKeys
	if sheetName != w.workbook.openSheetName() {
		var found bool
		stored, found = w.closedKeys[sheetName]
		if !found {
			return 0, false, nil
		}
	}
	column, found := stored.columns[key]
	if found && column == ambiguousColumn {
		return 0, false, newChartError(CodeBadRange, fmt.Sprintf("The key \"%s\" is in more than one column of the data sheet, because WriteObjects got different column lists. Use a column letter such as \"B\".", shortKey(key)))
	}
	if !found && stored.incomplete {
		return 0, false, newChartError(CodeBadRange, fmt.Sprintf("The writer does not store the key \"%s\" of this sheet. The keys of all sheets together are limited to %d characters. Use a column letter such as \"B\".", shortKey(key), maxStoredKeyUnits))
	}
	return column, found, nil
}

func (w *Writer) closeKeys() {
	name := w.workbook.openSheetName()
	if name != "" && (len(w.openKeys.columns) > 0 || w.openKeys.incomplete) {
		if w.closedKeys == nil {
			w.closedKeys = make(map[string]sheetKeys)
		}
		w.closedKeys[name] = w.openKeys
	}
	w.openKeys = sheetKeys{}
}
