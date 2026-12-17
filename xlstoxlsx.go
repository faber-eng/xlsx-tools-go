package xlsx

import (
	"fmt"
	"io"
	"time"
)

type XlsToXlsxOptions struct {
	ReadOptions
	Open          []OpenOption
	Writer        Options
	NoHeader      bool
	SheetOverflow SheetOverflow
}

func xlsCell(value Value, location *time.Location, bold bool) Cell {
	if value.kind == ValueDate {
		if _, valid := dateToSerial(value.moment, location); !valid {
			value = Text(string(appendDateText(nil, value.moment, location)))
		}
	}
	cell := Cell{Value: value}
	if bold && value.kind != ValueEmpty {
		cell.Style = boldHeaderStyle
	}
	return cell
}

func xlsRow(values []Value, location *time.Location, header bool) Row {
	if len(values) == 0 {
		return Row{Cells: []Cell{{}}, Sparse: true}
	}
	cells := make([]Cell, len(values))
	for index := range values {
		cells[index] = xlsCell(values[index], location, header)
	}
	return Row{Cells: cells, Sparse: true}
}

func (w *Workbook) sourceSheetName(options XlsToXlsxOptions, index int) (string, error) {
	if options.Writer.SheetName != "" {
		return options.Writer.SheetName, nil
	}
	name := w.sheets[index].Name
	if err := validateSheetName(name); err != nil {
		code := CodeBadXML
		if w.format == formatXLS {
			code = CodeBadXLS
		}
		return "", readErrorCause(code, fmt.Sprintf("The source sheet name %q is not valid for an .xlsx file. Set the SheetName option.", name), err)
	}
	return name, nil
}

func (w *Workbook) ToXlsx(dst io.Writer, options XlsToXlsxOptions) (Result, error) {
	overflow, err := checkSheetOverflow(options.SheetOverflow)
	if err != nil {
		return Result{}, err
	}
	if err := checkConversionOptions(options.Writer); err != nil {
		return Result{}, err
	}
	location := options.Location
	if location == nil {
		location = options.Writer.Location
	}
	if location == nil {
		location = time.Local
	}
	hasHeader := !options.NoHeader
	writerOptions := options.Writer
	writerOptions.DetectNumbers = false
	writerOptions.Location = location
	if writerOptions.FreezeRows == 0 && hasHeader {
		writerOptions.FreezeRows = 1
	}
	index, err := w.resolveSheet(options.Sheet)
	if err != nil {
		return Result{}, abortDestination(dst, err)
	}
	if writerOptions.SheetName, err = w.sourceSheetName(options, index); err != nil {
		return Result{}, abortDestination(dst, err)
	}
	target := newXlsxTarget(dst, writerOptions, overflow)
	readOptions := options.ReadOptions.withoutFormulas()
	readOptions.Sheet = SheetByIndex(index)
	readOptions.Location = location
	readOptions.BlankRows = false
	var header *Row
	nextNumber := 1
	for row, err := range w.Rows(readOptions) {
		if err != nil {
			return Result{}, joinAbort(err, target.abort(err))
		}
		if err := w.copyRow(target, row, &header, &nextNumber, location, hasHeader); err != nil {
			return Result{}, joinAbort(err, target.abort(err))
		}
	}
	result, err := target.finish()
	if err != nil {
		return Result{}, joinAbort(err, target.abort(err))
	}
	return result, nil
}

func (w *Workbook) copyRow(target *xlsxTarget, row ReadRow, header **Row, nextNumber *int, location *time.Location, hasHeader bool) error {
	if hasHeader && *header == nil && row.Number == 1 {
		built := xlsRow(row.Values, location, true)
		*header = &built
		*nextNumber = 2
		return target.writeHeader(built)
	}
	gap := row.Number - *nextNumber
	*nextNumber = row.Number + 1
	next, err := target.needsNextSheetFor(gap)
	if err != nil {
		return err
	}
	if next {
		if err := target.nextSheet(*header); err != nil {
			return err
		}
		gap = 0
	}
	body := xlsRow(row.Values, location, false)
	body.SkipRows = gap
	return target.writeRow(body)
}

func XlsToXlsx(src io.Reader, dst io.Writer, options XlsToXlsxOptions) (Result, error) {
	workbook, err := OpenWorkbookStream(src, options.Open...)
	if err != nil {
		return Result{}, abortDestination(dst, err)
	}
	return finishToXlsx(workbook, dst, options)
}

func abortDestination(dst io.Writer, cause error) error {
	if closer, ok := dst.(errorCloser); ok {
		return joinAbort(cause, closer.CloseWithError(cause))
	}
	return cause
}

func finishToXlsx(workbook *Workbook, dst io.Writer, options XlsToXlsxOptions) (Result, error) {
	result, err := workbook.ToXlsx(dst, options)
	if closeErr := workbook.Close(); err == nil && closeErr != nil {
		err = closeErr
	}
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

func XlsFileToXlsxFile(srcPath, dstPath string, options XlsToXlsxOptions) (Result, error) {
	workbook, err := OpenWorkbook(srcPath, options.Open...)
	if err != nil {
		return Result{}, err
	}
	destination := NewLazyFile(dstPath)
	result, err := finishToXlsx(workbook, destination, options)
	if err != nil {
		if abortErr := destination.CloseWithError(err); abortErr != nil {
			return Result{}, joinAbort(err, abortErr)
		}
		return Result{}, err
	}
	if err := destination.Close(); err != nil {
		return Result{}, err
	}
	return result, nil
}
