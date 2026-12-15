package main

import (
	"bufio"
	"encoding/csv"
	"os"

	"github.com/xuri/excelize/v2"
)

func excelizeOperation(lib, op string) operation {
	switch op {
	case "write":
		if lib == "excelize" {
			return func(source, destination string, rows int) (int, error) {
				return excelizeWrite(destination, rows, false)
			}
		}
	case "write-styled":
		if lib == "excelize" {
			return func(source, destination string, rows int) (int, error) { return excelizeWrite(destination, rows, true) }
		}
	case "read-plain", "read-shared":
		if lib == "excelize-getrows" {
			return func(source, destination string, rows int) (int, error) { return excelizeGetRows(source) }
		}
		return func(source, destination string, rows int) (int, error) { return excelizeIterate(source) }
	case "csv":
		if lib == "excelize" {
			return func(source, destination string, rows int) (int, error) { return excelizeCSV(source, destination) }
		}
	}
	return nil
}

func excelizeWrite(path string, rows int, styled bool) (int, error) {
	file := excelize.NewFile()
	defer file.Close()
	stream, err := file.NewStreamWriter("Sheet1")
	if err != nil {
		return 0, err
	}
	headerStyle, amountStyle := 0, 0
	if styled {
		headerStyle, err = file.NewStyle(&excelize.Style{
			Font: &excelize.Font{Bold: true},
			Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"D9D9D9"}},
		})
		if err != nil {
			return 0, err
		}
		format := amountFormat
		amountStyle, err = file.NewStyle(&excelize.Style{CustomNumFmt: &format})
		if err != nil {
			return 0, err
		}
	}
	header := make([]any, len(headerNames))
	for column, name := range headerNames {
		header[column] = excelize.Cell{StyleID: headerStyle, Value: name}
	}
	if err := stream.SetRow("A1", header); err != nil {
		return 0, err
	}
	values := make([]any, 5)
	for index := 0; index < rows; index++ {
		values[0] = index
		values[1] = rowName(index)
		values[2] = rowEmail(index)
		if styled {
			values[3] = excelize.Cell{StyleID: amountStyle, Value: rowAmount(index)}
		} else {
			values[3] = rowAmount(index)
		}
		values[4] = rowStatus(index)
		cell, err := excelize.CoordinatesToCellName(1, index+2)
		if err != nil {
			return 0, err
		}
		if err := stream.SetRow(cell, values); err != nil {
			return 0, err
		}
	}
	if err := stream.Flush(); err != nil {
		return 0, err
	}
	if err := file.SaveAs(path); err != nil {
		return 0, err
	}
	return rows + 1, nil
}

func excelizeIterate(path string) (int, error) {
	file, err := excelize.OpenFile(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	iterator, err := file.Rows(file.GetSheetName(0))
	if err != nil {
		return 0, err
	}
	defer iterator.Close()
	counted := 0
	for iterator.Next() {
		columns, err := iterator.Columns()
		if err != nil {
			return counted, err
		}
		if len(columns) > 0 {
			counted++
		}
	}
	return counted, iterator.Error()
}

func excelizeGetRows(path string) (int, error) {
	file, err := excelize.OpenFile(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	table, err := file.GetRows(file.GetSheetName(0))
	if err != nil {
		return 0, err
	}
	counted := 0
	for _, row := range table {
		if len(row) > 0 {
			counted++
		}
	}
	return counted, nil
}

func excelizeCSV(source, destination string) (int, error) {
	file, err := excelize.OpenFile(source)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	iterator, err := file.Rows(file.GetSheetName(0))
	if err != nil {
		return 0, err
	}
	defer iterator.Close()
	output, err := os.Create(destination)
	if err != nil {
		return 0, err
	}
	defer output.Close()
	buffered := bufio.NewWriterSize(output, 64*1024)
	writer := csv.NewWriter(buffered)
	counted := 0
	for iterator.Next() {
		columns, err := iterator.Columns()
		if err != nil {
			return counted, err
		}
		if err := writer.Write(columns); err != nil {
			return counted, err
		}
		counted++
	}
	if err := iterator.Error(); err != nil {
		return counted, err
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return counted, err
	}
	return counted, buffered.Flush()
}
