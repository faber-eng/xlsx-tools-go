package xlsx

import (
	"errors"
	"io"
)

var ErrNoTable = errors.New("xlsx: no table found in HTML")

type measuringTarget struct{}

func (measuringTarget) writeRow([]gridCell) error { return nil }

func (measuringTarget) skipRows(int) error { return nil }

func (measuringTarget) addMerge(int, int, int, int) error { return nil }

func tableWidth(rows []Row, allowance cellAllowance) (int, error) {
	layout := newTableLayout(measuringTarget{}, typingOptions{}, 0)
	allowance.uniform = true
	layout.allowance = &allowance
	for _, row := range rows {
		if err := layout.addRow(row); err != nil {
			return 0, err
		}
	}
	return layout.columnCount(), nil
}

func Convert(output io.Writer, html string, options Options) error {
	settings, err := resolveOptions(options)
	if err != nil {
		return err
	}
	styles := newWriterCSSCache(options)
	styles.readsLocked = settings.layout.protection != nil
	rows, tableCount, err := collectHTMLRows(html, styles)
	if err != nil {
		return err
	}
	if tableCount == 0 {
		return ErrNoTable
	}
	allowance, err := newHTMLAllowance(options.MaxHTMLCells, options.defaultCells)
	if err != nil {
		return err
	}
	width, err := tableWidth(rows, allowance)
	if err != nil {
		return err
	}
	sink, err := sinkFor(options)
	if err != nil {
		return err
	}
	book := newWorkbook(sink.wrap(output), settings)
	layout := newTableLayout(book, typingFrom(options), width)
	for _, row := range rows {
		if err := layout.addRow(row); err != nil {
			return errors.Join(err, book.abort(err))
		}
	}
	if err := layout.finish(); err != nil {
		return errors.Join(err, book.abort(err))
	}
	if _, err := book.finish(); err != nil {
		return errors.Join(err, book.abort(err))
	}
	return nil
}
