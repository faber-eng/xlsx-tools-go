package xlsx

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

type xlsBook struct {
	file    *compoundFile
	globals xlsGlobals
	budget  *readBudget
	mutex   sync.Mutex
	data    *xlsGlobalsData
}

func (b *xlsBook) loadData(limit int64) (*xlsGlobalsData, error) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	if b.data != nil {
		return b.data, nil
	}
	data, err := b.file.loadGlobalsData(b.globals, limit, b.budget)
	if err != nil {
		return nil, err
	}
	b.data = data
	return data, nil
}

func (b *xlsBook) release() {
	if b.globals.encryption != nil {
		b.globals.encryption.keys.clear()
	}
	b.mutex.Lock()
	b.data = nil
	b.mutex.Unlock()
}

func (w *Workbook) readXLSRows(options ReadOptions, yield func(ReadRow, error) bool) error {
	book := w.xls
	if w.closed.Load() {
		return readError(CodeClosed, "The workbook is closed")
	}
	limit, err := options.sharedStringLimit()
	if err != nil {
		return err
	}
	index, err := w.resolveSheet(options.Sheet)
	if err != nil {
		return err
	}
	name := w.sheets[index].Name
	if book.globals.sheetKinds[index] != sheetKindWorksheet {
		return notWorksheetError(w.sheets[index])
	}
	data, err := book.loadData(limit)
	if err != nil {
		return err
	}
	if data.strings != nil && data.strings.bytes() > limit {
		return readError(CodeLimit, fmt.Sprintf("The shared string table uses %d bytes, more than the limit of %d bytes. Set the MaxSharedStringBytes option to a higher value.", data.strings.bytes(), limit))
	}
	location := options.Location
	if location == nil {
		location = time.Local
	}
	conversion := rowConversion{
		textLimit: w.text,
		strings:   data.strings,
		date1904:  book.globals.date1904,
		location:  location,
		blankRows: options.BlankRows,
		yield:     yield,
	}
	if !options.SerialDates {
		conversion.dateStyles = &data.dateStyles
	}
	offset := int64(book.globals.sheetOffsets[index])
	end := book.globals.sheetEnds[index]
	handler := newXlsSheetRows(conversion, name)
	reader := newBiffReader(handler, offset)
	err = book.file.workbookStream(offset, end, book.budget, book.globals.encryption, func(chunk []byte) error {
		if err := reader.write(chunk); err != nil {
			return err
		}
		if handler.finished() {
			return errStreamDone
		}
		return nil
	})
	switch {
	case errors.Is(err, errStreamDone), errors.Is(err, errReadStopped):
		return nil
	case err != nil:
		return err
	}
	if end < int64(book.file.workbook.size) {
		return badXLS(fmt.Sprintf("The sheet %q runs past byte %d, where the next sheet starts.", name, end))
	}
	if err := reader.end(); err != nil {
		return err
	}
	return badXLS(fmt.Sprintf("The sheet %q ends before its EOF record.", name))
}
