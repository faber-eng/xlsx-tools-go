package xlsx

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

const maxCSVWriterFields = 16384

var errCSVWriterClosed = errors.New("xlsx: the writer is closed")

type CSVWriterOptions struct {
	Delimiter        string
	EOL              string
	NoBOM            bool
	NoEscapeFormulas bool
	Location         *time.Location
}

type CSVSummary struct {
	Rows  int
	Bytes int64
}

type CSVWriter struct {
	output   *textOutput
	fields   *csvFieldWriter
	file     *os.File
	rows     int
	finished bool
}

func NewCSVWriter(output io.Writer, options CSVWriterOptions) (*CSVWriter, error) {
	delimiter, eol, err := checkCSVFormat(XlsxToCSVOptions{Delimiter: options.Delimiter, EOL: options.EOL})
	if err != nil {
		return nil, err
	}
	location := options.Location
	if location == nil {
		location = time.Local
	}
	writer := &CSVWriter{
		output: newTextOutput(output),
		fields: newCSVFieldWriter(delimiter, eol, !options.NoEscapeFormulas, location),
	}
	if !options.NoBOM {
		writer.output.pending = append(writer.output.pending, byteOrderMark...)
	}
	return writer, nil
}

func CreateCSVFile(path string, options CSVWriterOptions) (*CSVWriter, error) {
	if _, _, err := checkCSVFormat(XlsxToCSVOptions{Delimiter: options.Delimiter, EOL: options.EOL}); err != nil {
		return nil, err
	}
	file, err := os.Create(absolutePath(path))
	if err != nil {
		return nil, fmt.Errorf("xlsx: create file: %w", err)
	}
	writer, err := NewCSVWriter(file, options)
	if err != nil {
		return nil, errors.Join(err, file.Close(), os.Remove(file.Name()))
	}
	writer.file = file
	return writer, nil
}

func (w *CSVWriter) RowCount() int {
	return w.rows
}

func (w *CSVWriter) WriteRow(values []Value) error {
	if err := w.addRow(values); err != nil {
		return w.fail(err)
	}
	return nil
}

func (w *CSVWriter) WriteRows(rows [][]Value) error {
	for _, values := range rows {
		if err := w.addRow(values); err != nil {
			return w.fail(err)
		}
	}
	return nil
}

func (w *CSVWriter) Close() (CSVSummary, error) {
	if w.finished {
		return CSVSummary{}, errCSVWriterClosed
	}
	if err := w.output.flush(); err != nil {
		return CSVSummary{}, w.fail(err)
	}
	w.finished = true
	if err := w.closeFile(); err != nil {
		return CSVSummary{}, err
	}
	return CSVSummary{Rows: w.rows, Bytes: w.output.written}, nil
}

func (w *CSVWriter) Abort(cause error) error {
	if w.finished {
		return nil
	}
	w.finished = true
	if cause == nil {
		cause = ErrExportStopped
	}
	return errors.Join(w.output.abort(cause), w.removeFile())
}

func (w *CSVWriter) addRow(values []Value) error {
	if w.finished {
		return errCSVWriterClosed
	}
	if len(values) > maxCSVWriterFields {
		return convertError(ConvertTooManyFields, w.rows+1, "Row %d has more than %d fields. Excel cannot show more columns.", w.rows+1, maxCSVWriterFields)
	}
	if err := w.fields.writeRow(w.output, values); err != nil {
		return err
	}
	w.rows++
	return nil
}

func (w *CSVWriter) fail(err error) error {
	if abortErr := w.Abort(err); abortErr != nil {
		return errors.Join(err, abortErr)
	}
	return err
}

func (w *CSVWriter) closeFile() error {
	if w.file == nil {
		return nil
	}
	file := w.file
	w.file = nil
	if err := file.Close(); err != nil {
		return errors.Join(err, os.Remove(file.Name()))
	}
	return nil
}

func (w *CSVWriter) removeFile() error {
	if w.file == nil {
		return nil
	}
	file := w.file
	w.file = nil
	closeErr := file.Close()
	removeErr := os.Remove(file.Name())
	if errors.Is(removeErr, os.ErrNotExist) {
		removeErr = nil
	}
	return errors.Join(closeErr, removeErr)
}
