package xlsx

import (
	"io"
	"time"
)

type XlsxToCSVOptions struct {
	ReadOptions
	Open           []OpenOption
	Delimiter      string
	EOL            string
	BOM            bool
	EscapeFormulas bool
	MaxOutputBytes int64
}

type XlsxToJSONOptions struct {
	ReadOptions
	Open   []OpenOption
	Format JSONFormat
	Rows   RowShape

	MaxOutputBytes int64
}

type RowShape string

const (
	RowsAsObjects RowShape = "objects"
	RowsAsArrays  RowShape = "arrays"
)

type ConvertSummary struct {
	Rows  int
	Sheet string
}

func checkMaxOutputBytes(limit int64) error {
	if limit < 0 {
		return convertError(ConvertBadOption, 0, "The MaxOutputBytes option must be a number of bytes, 0 or more")
	}
	return nil
}

func checkCSVFormat(options XlsxToCSVOptions) (string, string, error) {
	if err := checkMaxOutputBytes(options.MaxOutputBytes); err != nil {
		return "", "", err
	}
	delimiter := options.Delimiter
	if delimiter == "" {
		delimiter = ","
	}
	if err := checkDelimiterCharacter(delimiter, false); err != nil {
		return "", "", err
	}
	eol := options.EOL
	if eol == "" {
		eol = "\r\n"
	}
	if eol != "\r\n" && eol != "\n" {
		return "", "", convertError(ConvertBadOption, 0, `The EOL option must be "\r\n" or "\n"`)
	}
	return delimiter, eol, nil
}

func (w *Workbook) summaryFor(options ReadOptions, rows int) ConvertSummary {
	name := options.Sheet.name
	if !options.Sheet.byName {
		name = ""
		if index, err := w.resolveSheet(options.Sheet); err == nil {
			name = w.sheets[index].Name
		}
	}
	return ConvertSummary{Rows: rows, Sheet: name}
}

func (w *Workbook) convertText(dst io.Writer, options ReadOptions, maxBytes int64, write func(*textOutput) (int, error)) (ConvertSummary, error) {
	if err := w.refuseAsOutput(dst); err != nil {
		return ConvertSummary{}, err
	}
	output := newTextOutput(dst)
	output.limit, output.byDefault = fieldLimit(maxBytes, w.defaultOutput, defaultMaxOutputBytes)
	rows, err := write(output)
	if err == nil {
		err = output.flush()
	}
	if err != nil {
		return ConvertSummary{}, joinAbort(err, output.abort(err))
	}
	return w.summaryFor(options, rows), nil
}

func (w *Workbook) ToCSV(dst io.Writer, options XlsxToCSVOptions) (ConvertSummary, error) {
	delimiter, eol, err := checkCSVFormat(options)
	if err != nil {
		return ConvertSummary{}, err
	}
	location := options.Location
	if location == nil {
		location = time.Local
	}
	fields := newCSVFieldWriter(delimiter, eol, options.EscapeFormulas, location)
	return w.convertText(dst, options.ReadOptions, options.MaxOutputBytes, func(output *textOutput) (int, error) {
		if options.BOM {
			output.pending = append(output.pending, byteOrderMark...)
		}
		count := 0
		for row, err := range w.Rows(options.ReadOptions.withoutFormulas()) {
			if err != nil {
				return count, err
			}
			if err := fields.writeRow(output, row.Values); err != nil {
				return count, err
			}
			count++
		}
		return count, nil
	})
}

func (f *csvFieldWriter) writeRow(output *textOutput, values []Value) error {
	if len(values) == 0 {
		output.pending = append(output.pending, f.eol...)
		return output.flushWhenFull()
	}
	for index := range values {
		if index > 0 {
			output.pending = append(output.pending, f.delimiter...)
		}
		before := len(output.pending)
		output.pending = f.appendField(output.pending, values[index])
		if len(values) == 1 && len(output.pending) == before {
			output.pending = append(output.pending, '"', '"')
		}
		if err := output.flushWhenFull(); err != nil {
			return err
		}
	}
	output.pending = append(output.pending, f.eol...)
	return output.flushWhenFull()
}

func checkJSONOutput(options XlsxToJSONOptions) (ndjson, arrays bool, err error) {
	switch options.Format {
	case "", FormatJSON:
	case FormatNDJSON:
		ndjson = true
	default:
		return false, false, convertError(ConvertBadOption, 0, `The Format option must be "json" or "ndjson"`)
	}
	switch options.Rows {
	case "", RowsAsObjects:
	case RowsAsArrays:
		arrays = true
	default:
		return false, false, convertError(ConvertBadOption, 0, `The Rows option must be "objects" or "arrays"`)
	}
	return ndjson, arrays, nil
}

type jsonRowWriter struct {
	ndjson   bool
	location *time.Location
	count    int
	keys     []string
	prefixes [][]byte
}

func (j *jsonRowWriter) begin(output *textOutput) {
	switch {
	case j.count == 0 && !j.ndjson:
		output.pending = append(output.pending, '[', '\n')
	case j.count > 0 && !j.ndjson:
		output.pending = append(output.pending, ',', '\n')
	}
}

func (j *jsonRowWriter) end(output *textOutput) error {
	if j.ndjson {
		output.pending = append(output.pending, '\n')
	}
	j.count++
	return output.flushWhenFull()
}

func (j *jsonRowWriter) writeArray(output *textOutput, values []Value, row int) error {
	j.begin(output)
	output.pending = append(output.pending, '[')
	for index := range values {
		if index > 0 {
			output.pending = append(output.pending, ',')
		}
		var err error
		if output.pending, err = appendJSONValue(output.pending, values[index], j.location, row); err != nil {
			return err
		}
		if err := output.flushWhenFull(); err != nil {
			return err
		}
	}
	output.pending = append(output.pending, ']')
	return j.end(output)
}

func (j *jsonRowWriter) writeObject(output *textOutput, keys []string, values []Value, row int) error {
	if len(j.keys) != len(keys) || (len(keys) > 0 && &j.keys[0] != &keys[0]) {
		j.keys = keys
		j.prefixes = j.prefixes[:0]
		for index, key := range keys {
			prefix := make([]byte, 0, len(key)+4)
			if index > 0 {
				prefix = append(prefix, ',')
			}
			prefix = appendJSONString(prefix, key)
			j.prefixes = append(j.prefixes, append(prefix, ':'))
		}
	}
	j.begin(output)
	output.pending = append(output.pending, '{')
	for index := range keys {
		output.pending = append(output.pending, j.prefixes[index]...)
		value := Value{}
		if index < len(values) {
			value = values[index]
		}
		var err error
		if output.pending, err = appendJSONValue(output.pending, value, j.location, row); err != nil {
			return err
		}
		if err := output.flushWhenFull(); err != nil {
			return err
		}
	}
	output.pending = append(output.pending, '}')
	return j.end(output)
}

func (w *Workbook) ToJSON(dst io.Writer, options XlsxToJSONOptions) (ConvertSummary, error) {
	ndjson, arrays, err := checkJSONOutput(options)
	if err != nil {
		return ConvertSummary{}, err
	}
	if err := checkMaxOutputBytes(options.MaxOutputBytes); err != nil {
		return ConvertSummary{}, err
	}
	location := options.Location
	if location == nil {
		location = time.Local
	}
	return w.convertText(dst, options.ReadOptions, options.MaxOutputBytes, func(output *textOutput) (int, error) {
		writer := &jsonRowWriter{ndjson: ndjson, location: location}
		if arrays {
			for row, err := range w.Rows(options.ReadOptions.withoutFormulas()) {
				if err != nil {
					return writer.count, err
				}
				if err := writer.writeArray(output, row.Values, row.Number); err != nil {
					return writer.count, err
				}
			}
		} else {
			for row, err := range keyedRows(w.Rows(options.ReadOptions.withoutFormulas()), options.HeaderRow) {
				if err != nil {
					return writer.count, err
				}
				if err := writer.writeObject(output, row.Keys, row.Values, writer.count+1); err != nil {
					return writer.count, err
				}
			}
		}
		if !ndjson {
			if writer.count == 0 {
				output.pending = append(output.pending, '[', ']', '\n')
			} else {
				output.pending = append(output.pending, '\n', ']', '\n')
			}
		}
		return writer.count, nil
	})
}

func convertFromStream(src io.Reader, open []OpenOption, run func(*Workbook) (ConvertSummary, error)) (ConvertSummary, error) {
	workbook, err := OpenWorkbookStream(src, open...)
	if err != nil {
		return ConvertSummary{}, err
	}
	return finishConversion(workbook, run)
}

func finishConversion(workbook *Workbook, run func(*Workbook) (ConvertSummary, error)) (ConvertSummary, error) {
	summary, err := run(workbook)
	if closeErr := workbook.Close(); err == nil && closeErr != nil {
		err = closeErr
	}
	if err != nil {
		return ConvertSummary{}, err
	}
	return summary, nil
}

func XlsxToCSV(src io.Reader, dst io.Writer, options XlsxToCSVOptions) (ConvertSummary, error) {
	return convertFromStream(src, options.Open, func(workbook *Workbook) (ConvertSummary, error) {
		return workbook.ToCSV(dst, options)
	})
}

func XlsxToJSON(src io.Reader, dst io.Writer, options XlsxToJSONOptions) (ConvertSummary, error) {
	return convertFromStream(src, options.Open, func(workbook *Workbook) (ConvertSummary, error) {
		return workbook.ToJSON(dst, options)
	})
}

func convertFromFile(srcPath, dstPath string, open []OpenOption, run func(*Workbook, io.Writer) (ConvertSummary, error)) (ConvertSummary, error) {
	workbook, err := OpenWorkbook(srcPath, open...)
	if err != nil {
		return ConvertSummary{}, err
	}
	destination := NewLazyFile(dstPath)
	summary, err := finishConversion(workbook, func(workbook *Workbook) (ConvertSummary, error) {
		return run(workbook, destination)
	})
	if err != nil {
		if abortErr := destination.CloseWithError(err); abortErr != nil {
			return ConvertSummary{}, joinAbort(err, abortErr)
		}
		return ConvertSummary{}, err
	}
	if err := destination.Close(); err != nil {
		return ConvertSummary{}, err
	}
	return summary, nil
}

func XlsxFileToCSVFile(srcPath, dstPath string, options XlsxToCSVOptions) (ConvertSummary, error) {
	return convertFromFile(srcPath, dstPath, options.Open, func(workbook *Workbook, dst io.Writer) (ConvertSummary, error) {
		return workbook.ToCSV(dst, options)
	})
}

func XlsxFileToJSONFile(srcPath, dstPath string, options XlsxToJSONOptions) (ConvertSummary, error) {
	return convertFromFile(srcPath, dstPath, options.Open, func(workbook *Workbook, dst io.Writer) (ConvertSummary, error) {
		return workbook.ToJSON(dst, options)
	})
}
