package main

import (
	"github.com/tealeg/xlsx/v3"
)

func tealegOperation(op string) operation {
	switch op {
	case "write":
		return func(source, destination string, rows int) (int, error) { return tealegWrite(destination, rows, false) }
	case "write-styled":
		return func(source, destination string, rows int) (int, error) { return tealegWrite(destination, rows, true) }
	case "read-plain", "read-shared":
		return func(source, destination string, rows int) (int, error) { return tealegRead(source) }
	}
	return nil
}

func tealegWrite(path string, rows int, styled bool) (int, error) {
	book := xlsx.NewFile()
	sheet, err := book.AddSheet("Sheet1")
	if err != nil {
		return 0, err
	}
	var headerStyle *xlsx.Style
	if styled {
		headerStyle = xlsx.NewStyle()
		headerStyle.Font.Bold = true
		headerStyle.Fill = *xlsx.NewFill("solid", "00D9D9D9", "00D9D9D9")
		headerStyle.ApplyFont = true
		headerStyle.ApplyFill = true
	}
	header := sheet.AddRow()
	for _, name := range headerNames {
		cell := header.AddCell()
		cell.SetString(name)
		if styled {
			cell.SetStyle(headerStyle)
		}
	}
	for index := 0; index < rows; index++ {
		row := sheet.AddRow()
		row.AddCell().SetInt(index)
		row.AddCell().SetString(rowName(index))
		row.AddCell().SetString(rowEmail(index))
		amount := row.AddCell()
		amount.SetFloat(rowAmount(index))
		if styled {
			amount.SetFormat(amountFormat)
		}
		row.AddCell().SetString(rowStatus(index))
	}
	if err := book.Save(path); err != nil {
		return 0, err
	}
	return rows + 1, nil
}

func tealegRead(path string) (int, error) {
	book, err := xlsx.OpenFile(path)
	if err != nil {
		return 0, err
	}
	counted := 0
	err = book.Sheets[0].ForEachRow(func(row *xlsx.Row) error {
		cells := 0
		visitor := func(cell *xlsx.Cell) error {
			cells++
			return nil
		}
		if err := row.ForEachCell(visitor); err != nil {
			return err
		}
		if cells > 0 {
			counted++
		}
		return nil
	})
	return counted, err
}
