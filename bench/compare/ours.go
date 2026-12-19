package main

import (
	"strings"

	xlsx "github.com/faber-eng/xlsx-tools-go"
)

type oursVariant struct {
	reuse       bool
	async       bool
	values      bool
	compression xlsx.Compression
}

func parseOursVariant(lib string) (oursVariant, bool) {
	name, fast := strings.CutSuffix(lib, "-fast")
	variant := oursVariant{compression: xlsx.CompressionDefault}
	if fast {
		variant.compression = xlsx.CompressionFast
	}
	switch name {
	case "ours", "ours-rows-new":
	case "ours-reuse", "ours-rows-reuse":
		variant.reuse = true
	case "ours-values-new":
		variant.values = true
	case "ours-values-reuse":
		variant.values = true
		variant.reuse = true
	case "ours-async":
		variant.reuse = true
		variant.async = true
	default:
		return variant, false
	}
	return variant, true
}

func oursOperation(variant oursVariant, op string) operation {
	switch op {
	case "write":
		return func(source, destination string, rows int) (int, error) {
			return oursWrite(destination, rows, false, variant)
		}
	case "write-styled":
		if variant.values {
			return nil
		}
		return func(source, destination string, rows int) (int, error) {
			return oursWrite(destination, rows, true, variant)
		}
	case "read-plain", "read-shared":
		return func(source, destination string, rows int) (int, error) { return oursRead(source) }
	case "csv":
		return func(source, destination string, rows int) (int, error) {
			summary, err := xlsx.XlsxFileToCSVFile(source, destination, xlsx.XlsxToCSVOptions{})
			return summary.Rows, err
		}
	}
	return nil
}

func oursWrite(path string, rows int, styled bool, variant oursVariant) (int, error) {
	reuse := variant.reuse
	writer, err := xlsx.CreateFile(path, xlsx.Options{ExpectedRows: rows + 1, Async: variant.async, Compression: variant.compression})
	if err != nil {
		return 0, err
	}
	fail := func(err error) (int, error) {
		writer.Abort(err)
		return 0, err
	}
	if variant.values {
		header := make([]xlsx.Value, len(headerNames))
		for column, name := range headerNames {
			header[column] = xlsx.Text(name)
		}
		if err := writer.WriteValues([][]xlsx.Value{header}); err != nil {
			return fail(err)
		}
		var batch [][]xlsx.Value
		if reuse {
			batch = make([][]xlsx.Value, 1000)
			for index := range batch {
				batch[index] = make([]xlsx.Value, 5)
			}
		} else {
			batch = make([][]xlsx.Value, 0, 1000)
		}
		for start := 0; start < rows; start += 1000 {
			end := min(start+1000, rows)
			if reuse {
				for index := start; index < end; index++ {
					values := batch[index-start]
					values[0] = xlsx.Int(int64(index))
					values[1] = xlsx.Text(rowName(index))
					values[2] = xlsx.Text(rowEmail(index))
					values[3] = xlsx.Number(rowAmount(index))
					values[4] = xlsx.Text(rowStatus(index))
				}
				if err := writer.WriteValues(batch[:end-start]); err != nil {
					return fail(err)
				}
				continue
			}
			batch = batch[:0]
			for index := start; index < end; index++ {
				batch = append(batch, []xlsx.Value{
					xlsx.Int(int64(index)),
					xlsx.Text(rowName(index)),
					xlsx.Text(rowEmail(index)),
					xlsx.Number(rowAmount(index)),
					xlsx.Text(rowStatus(index)),
				})
			}
			if err := writer.WriteValues(batch); err != nil {
				return fail(err)
			}
		}
		if _, err := writer.Close(); err != nil {
			return 0, err
		}
		return rows + 1, nil
	}
	headerStyle := xlsx.Style{}
	amountStyle := xlsx.Style{}
	if styled {
		headerStyle = xlsx.Style{FontWeight: "bold", BackgroundColor: "D9D9D9"}
		amountStyle = xlsx.Style{NumberFormat: amountFormat}
	}
	header := make([]xlsx.Cell, len(headerNames))
	for column, name := range headerNames {
		header[column] = xlsx.Cell{Value: xlsx.Text(name), Style: headerStyle}
	}
	if err := writer.WriteRows([]xlsx.Row{{Cells: header}}); err != nil {
		return fail(err)
	}
	var batch []xlsx.Row
	if reuse {
		batch = make([]xlsx.Row, 1000)
		for index := range batch {
			batch[index].Cells = make([]xlsx.Cell, 5)
		}
	} else {
		batch = make([]xlsx.Row, 0, 1000)
	}
	for start := 0; start < rows; start += 1000 {
		end := min(start+1000, rows)
		if reuse {
			for index := start; index < end; index++ {
				cells := batch[index-start].Cells
				cells[0] = xlsx.Cell{Value: xlsx.Int(int64(index))}
				cells[1] = xlsx.Cell{Value: xlsx.Text(rowName(index))}
				cells[2] = xlsx.Cell{Value: xlsx.Text(rowEmail(index))}
				cells[3] = xlsx.Cell{Value: xlsx.Number(rowAmount(index)), Style: amountStyle}
				cells[4] = xlsx.Cell{Value: xlsx.Text(rowStatus(index))}
			}
			if err := writer.WriteRows(batch[:end-start]); err != nil {
				return fail(err)
			}
			continue
		}
		batch = batch[:0]
		for index := start; index < end; index++ {
			batch = append(batch, xlsx.Row{Cells: []xlsx.Cell{
				{Value: xlsx.Int(int64(index))},
				{Value: xlsx.Text(rowName(index))},
				{Value: xlsx.Text(rowEmail(index))},
				{Value: xlsx.Number(rowAmount(index)), Style: amountStyle},
				{Value: xlsx.Text(rowStatus(index))},
			}})
		}
		if err := writer.WriteRows(batch); err != nil {
			return fail(err)
		}
	}
	if _, err := writer.Close(); err != nil {
		return 0, err
	}
	return rows + 1, nil
}

func oursRead(path string) (int, error) {
	counted := 0
	for row, err := range xlsx.ReadRows(path, xlsx.ReadOptions{}) {
		if err != nil {
			return counted, err
		}
		if len(row.Values) > 0 {
			counted++
		}
	}
	return counted, nil
}
