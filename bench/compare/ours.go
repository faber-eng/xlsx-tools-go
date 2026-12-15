package main

import (
	xlsx "github.com/faber-eng/xlsx-tools-go"
)

func oursOperation(op string) operation {
	switch op {
	case "write":
		return func(source, destination string, rows int) (int, error) { return oursWrite(destination, rows, false) }
	case "write-styled":
		return func(source, destination string, rows int) (int, error) { return oursWrite(destination, rows, true) }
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

func oursWrite(path string, rows int, styled bool) (int, error) {
	writer, err := xlsx.CreateFile(path, xlsx.Options{ExpectedRows: rows + 1})
	if err != nil {
		return 0, err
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
		writer.Abort(err)
		return 0, err
	}
	batch := make([]xlsx.Row, 0, 1000)
	for start := 0; start < rows; start += 1000 {
		batch = batch[:0]
		end := min(start+1000, rows)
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
			writer.Abort(err)
			return 0, err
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
