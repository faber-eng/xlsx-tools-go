package xlsx

import (
	"errors"
	"io"
	"sync/atomic"
)

const formatODS = "ods"

type odsBook struct {
	content odsContent
	ranges  *odsRanges
	inflate *inflateBudget
	cells   *cellBudget
	text    *textBudget
	sheets  []SheetInfo
}

func openODSBook(archive *zipArchive, entry zipEntry, closed *atomic.Bool, cells *cellBudget, text *textBudget) (*odsBook, error) {
	content, err := readODSIndex(archive, entry, closed)
	if err != nil {
		return nil, err
	}
	book := &odsBook{content: content, ranges: newODSRanges(archive, entry, closed), inflate: archive.budget, cells: cells, text: text}
	for position, sheet := range content.sheets {
		book.sheets = append(book.sheets, SheetInfo{Name: sheet.name, Index: position, State: sheet.state, Type: SheetWorksheet})
	}
	return book, nil
}

func (b *odsBook) sheetList() []SheetInfo {
	return b.sheets
}

func (b *odsBook) close() error {
	return b.ranges.close()
}

func (b *odsBook) rows(options ReadOptions, sheet int, yield func(ReadRow, error) bool) error {
	start, end := b.content.sheets[sheet].start, b.content.sheets[sheet].end
	source, release, err := b.ranges.open(start, end)
	if err != nil {
		return err
	}
	defer release()
	handler := newODSRowsHandler(options, b.cells, b.text, yield)
	scanner, err := newNamespaceScanner(handler, odsContentPart, odsNamespaces, start, b.content.scope)
	if err != nil {
		return err
	}
	handler.scanner = scanner
	scanner.hintSize(min(end-start, xmlBlockBytes))
	err = scanner.scan(odsNULReader{inflateCountingReader{inner: source, budget: b.inflate}})
	switch {
	case errors.Is(err, errReadStopped):
		return nil
	case err != nil:
		return err
	case handler.tableEnd != end:
		return readError(CodeBadXML, odsContentPart+" is not valid XML: a table does not end where the sheet ends")
	}
	return nil
}

type inflateCountingReader struct {
	inner  io.Reader
	budget *inflateBudget
}

func (r inflateCountingReader) Read(buffer []byte) (int, error) {
	count, err := r.inner.Read(buffer)
	if count > 0 && r.budget != nil && !r.budget.spend(count) {
		return 0, r.budget.exceeded()
	}
	return count, err
}
