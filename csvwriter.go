package xlsx

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/faber-eng/xlsx-tools-go/internal/outfile"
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
	callCounter
	output   *textOutput
	fields   *csvFieldWriter
	file     *outfile.File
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
	file, err := outfile.Open(absolutePath(path))
	if err != nil {
		return nil, fmt.Errorf("xlsx: create file: %w", err)
	}
	writer, err := NewCSVWriter(file, options)
	if err != nil {
		return nil, errors.Join(err, file.Discard())
	}
	writer.file = file
	return writer, nil
}

func (w *CSVWriter) RowCount() int {
	return w.rows
}

func (w *CSVWriter) WriteRow(values []Value) (result error) {
	if err := w.enter(); err != nil {
		return err
	}
	result = errCallDidNotReturn
	defer w.leave(&result)
	if err := w.addRow(values); err != nil {
		return w.fail(err)
	}
	return nil
}

func (w *CSVWriter) WriteRows(rows [][]Value) (result error) {
	if err := w.enter(); err != nil {
		return err
	}
	result = errCallDidNotReturn
	defer w.leave(&result)
	for _, values := range rows {
		if !w.finished && w.stopping.Load() {
			return nil
		}
		if err := w.addRow(values); err != nil {
			return w.fail(err)
		}
	}
	return nil
}

func (w *CSVWriter) Close() (summary CSVSummary, failure error) {
	if err := w.enter(); err != nil {
		return CSVSummary{}, err
	}
	failure = errCallDidNotReturn
	defer w.leave(&failure)
	return w.close()
}

func (w *CSVWriter) close() (CSVSummary, error) {
	if w.finished {
		return CSVSummary{}, errCSVWriterClosed
	}
	if err := w.output.flush(); err != nil {
		return CSVSummary{}, w.fail(err)
	}
	err := w.closeFile()
	if w.stopRequested() {
		return CSVSummary{}, err
	}
	w.finished = true
	w.done.Store(true)
	if err != nil {
		return CSVSummary{}, err
	}
	return CSVSummary{Rows: w.rows, Bytes: w.output.written}, nil
}

func (w *CSVWriter) addRow(values []Value) error {
	if w.finished {
		return errCSVWriterClosed
	}
	if len(values) > maxCSVWriterFields {
		return convertError(ConvertTooManyFields, w.rows+1, "Row %d has more than %d fields. Excel cannot show more columns.", w.rows+1, maxCSVWriterFields)
	}
	for index := range values {
		if values[index].kind >= ValueFormula {
			return convertError(ConvertBadValue, w.rows+1, "Row %d: A value must be a text, a number, a boolean, a date or empty", w.rows+1)
		}
	}
	if err := w.fields.writeRow(w.output, values); err != nil {
		return err
	}
	w.rows++
	return nil
}

func (w *CSVWriter) fail(err error) error {
	if w.stopRequested() {
		return err
	}
	if abortErr := w.abortLocked(err); abortErr != nil {
		return errors.Join(err, abortErr)
	}
	return err
}

func (w *CSVWriter) closeFile() error {
	if w.file == nil {
		return w.commit()
	}
	return w.file.Commit(w.commit)
}

func (w *CSVWriter) removeFile() error {
	if w.file == nil {
		return nil
	}
	return w.file.Discard()
}
