package xlsx

import (
	"errors"
	"fmt"
	"io"
)

type SheetOverflow string

const (
	OverflowError    SheetOverflow = "error"
	OverflowNewSheet SheetOverflow = "newSheet"
)

const maxSheetNameUnits = 31

var boldHeaderStyle = Style{FontWeight: "bold"}

func checkConversionOptions(options *Options) error {
	if err := checkCompression(options.Compression); err != nil {
		return convertError(ConvertBadOption, 0, "The Compression option must be CompressionDefault or CompressionFast")
	}
	if options.SheetState != "" {
		return convertError(ConvertBadOption, 0, "A conversion writes one visible sheet. Remove the SheetState option.")
	}
	if err := checkOutputPassword(options.Password); err != nil {
		return err
	}
	rules, err := planSheetRules(*options)
	options.rules = rules
	return err
}

func checkSheetOverflow(value SheetOverflow) (SheetOverflow, error) {
	switch value {
	case "", OverflowError:
		return OverflowError, nil
	case OverflowNewSheet:
		return OverflowNewSheet, nil
	}
	return "", convertError(ConvertBadOption, 0, `The SheetOverflow option must be "error" or "newSheet"`)
}

type xlsxTarget struct {
	destination io.Writer
	options     Options
	overflow    SheetOverflow
	writer      *Writer
	sheetNumber int
	oneRow      [1]Row
	cells       *cellAllowance
}

func newXlsxTarget(destination io.Writer, options Options, overflow SheetOverflow) *xlsxTarget {
	return &xlsxTarget{destination: destination, options: options, overflow: overflow, sheetNumber: 1}
}

func (t *xlsxTarget) current() (*Writer, error) {
	if t.writer == nil {
		writer, err := NewWriter(t.destination, t.options)
		if err != nil {
			return nil, err
		}
		t.writer = writer
		t.options.Password = ""
	}
	return t.writer, nil
}

func (t *xlsxTarget) claim(fields int) error {
	if t.cells == nil || fields == 0 {
		return nil
	}
	if t.writer != nil {
		fields = max(fields, t.writer.layout.width)
	}
	return t.cells.spend(fields)
}

func (t *xlsxTarget) writePacked(row *packedRow) error {
	writer, err := t.current()
	if err != nil {
		return err
	}
	return writer.writePackedRow(row)
}

func (t *xlsxTarget) writeHeader(header Row) error {
	writer, err := t.current()
	if err != nil {
		return err
	}
	t.oneRow[0] = header
	return writer.WriteHeaderRows(t.oneRow[:])
}

func (t *xlsxTarget) writeRow(row Row) error {
	writer, err := t.current()
	if err != nil {
		return err
	}
	t.oneRow[0] = row
	return writer.WriteRows(t.oneRow[:])
}

func (t *xlsxTarget) needsNextSheet() (bool, error) {
	return t.needsNextSheetFor(0)
}

func (t *xlsxTarget) needsNextSheetFor(pending int) (bool, error) {
	if t.overflow != OverflowNewSheet {
		return false, nil
	}
	writer, err := t.current()
	if err != nil {
		return false, err
	}
	return writer.RemainingRows()-pending <= 0, nil
}

func (t *xlsxTarget) layoutOptions() []SheetOption {
	var options []SheetOption
	if t.options.ColumnWidths != nil {
		options = append(options, WithColumnWidths(t.options.ColumnWidths...))
	}
	if t.options.Columns != nil {
		options = append(options, WithColumns(t.options.Columns...))
	}
	if t.options.FreezeRows > 0 {
		options = append(options, WithFreezeRows(t.options.FreezeRows))
	}
	if t.options.AutoFilter {
		options = append(options, WithAutoFilter(true))
	}
	if t.options.MaxRowHeight > 0 {
		options = append(options, WithMaxRowHeight(t.options.MaxRowHeight))
	}
	if t.options.AutoWidth != AutoWidthDefault {
		options = append(options, WithAutoWidth(t.options.AutoWidth))
	}
	if t.options.MaxColumnWidth != 0 {
		options = append(options, WithMaxColumnWidth(t.options.MaxColumnWidth))
	}
	return options
}

func (t *xlsxTarget) nextSheet(header *Row) error {
	writer, err := t.current()
	if err != nil {
		return err
	}
	t.sheetNumber++
	suffix := fmt.Sprintf(" (%d)", t.sheetNumber)
	base := t.options.SheetName
	if base == "" {
		base = "Sheet1"
	}
	name := truncateUTF16(base, maxSheetNameUnits-len(suffix)) + suffix
	first := writer.workbook.options.layout
	shared := withSharedRules(sheetRules{protection: first.protection, formats: first.formats})
	if err := writer.AddSheet(name, append(t.layoutOptions(), shared)...); err != nil {
		return err
	}
	if header != nil {
		if err := t.claim(len(header.Cells)); err != nil {
			return err
		}
		if err := t.writeHeader(*header); err != nil {
			return err
		}
	}
	if writer.RemainingRows() <= 0 {
		err := convertError(ConvertBadOption, 0, "The MaxRows option is too small: the header row fills a whole sheet")
		return err
	}
	return nil
}

func (t *xlsxTarget) finish() (Result, error) {
	writer, err := t.current()
	if err != nil {
		return Result{}, err
	}
	return writer.Close()
}

func (t *xlsxTarget) abort(cause error) error {
	if t.writer != nil {
		return t.writer.Abort(cause)
	}
	if closer, ok := t.destination.(errorCloser); ok {
		return closer.CloseWithError(cause)
	}
	return nil
}

func joinAbort(cause, abortErr error) error {
	if abortErr == nil {
		return cause
	}
	return errors.Join(cause, abortErr)
}
