package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

const batchSize = 8

var readLimits = []xlsx.OpenOption{
	xlsx.WithMaxSourceBytes(1 << 20),
	xlsx.WithMaxUncompressedBytes(8 << 20),
	xlsx.WithMaxCells(100000),
}

type stockRecord struct {
	SKU        string
	Name       string
	Quantity   int
	Price      float64
	ReceivedOn string
}

type rowError struct {
	Row     int
	Message string
}

func (e *rowError) Error() string {
	return fmt.Sprintf("row %d: %s", e.Row, e.Message)
}

type stockTable struct {
	rows    []stockRecord
	batches int
}

func (t *stockTable) insertBatch(batch []stockRecord) error {
	known := make(map[string]bool, len(t.rows))
	for _, row := range t.rows {
		known[row.SKU] = true
	}
	for _, record := range batch {
		if known[record.SKU] {
			return fmt.Errorf("sku %s already exists", record.SKU)
		}
		known[record.SKU] = true
	}
	t.rows = append(t.rows, batch...)
	t.batches++
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	table := &stockTable{}

	path, err := exampledb.InputPath("16-import-objects", "stock.xlsx")
	if err != nil {
		return err
	}
	inserted, err := importStock(table, path)
	if err != nil {
		return err
	}
	fmt.Println("inserted", inserted, "rows in", table.batches, "batches")
	for _, record := range table.rows[:min(3, len(table.rows))] {
		fmt.Println(record.SKU, record.Name, record.Quantity, record.Price, record.ReceivedOn)
	}

	badPath, err := exampledb.InputPath("16-import-objects", "stock-bad.xlsx")
	if err != nil {
		return err
	}
	_, err = importStock(table, badPath)
	var bad *rowError
	if !errors.As(err, &bad) {
		return fmt.Errorf("expected a row error, got %v", err)
	}
	fmt.Println("import failed,", bad)
	fmt.Println("rows in the table:", len(table.rows))
	return nil
}

func importStock(table *stockTable, path string) (int, error) {
	batch := make([]stockRecord, 0, batchSize)
	inserted := 0
	options := xlsx.ReadOptions{Location: time.UTC}
	for object, err := range xlsx.ReadObjects(path, options, readLimits...) {
		if err != nil {
			return inserted, err
		}
		record, err := toRecord(object)
		if err != nil {
			return inserted, err
		}
		batch = append(batch, record)
		if len(batch) == batchSize {
			if err := table.insertBatch(batch); err != nil {
				return inserted, err
			}
			inserted += len(batch)
			batch = batch[:0]
		}
	}
	if len(batch) > 0 {
		if err := table.insertBatch(batch); err != nil {
			return inserted, err
		}
		inserted += len(batch)
	}
	return inserted, nil
}

func toRecord(object xlsx.ReadObject) (stockRecord, error) {
	var record stockRecord

	sku, _ := object.Get("SKU")
	text, ok := sku.AsText()
	if !ok || text == "" {
		return stockRecord{}, &rowError{object.Number, "SKU must be text"}
	}
	record.SKU = text

	product, _ := object.Get("Product")
	text, ok = product.AsText()
	if !ok || text == "" {
		return stockRecord{}, &rowError{object.Number, "Product must be text"}
	}
	record.Name = text

	quantity, _ := object.Get("Quantity")
	number, ok := quantity.AsNumber()
	if !ok || number != math.Trunc(number) || number < 0 {
		return stockRecord{}, &rowError{object.Number, "Quantity must be a whole number, not " + describe(quantity)}
	}
	if number > math.MaxInt32 {
		return stockRecord{}, &rowError{object.Number, "Quantity must not be more than 2147483647"}
	}
	record.Quantity = int(number)

	price, _ := object.Get("Price")
	number, ok = price.AsNumber()
	if !ok || number < 0 {
		return stockRecord{}, &rowError{object.Number, "Price must be a number, not " + describe(price)}
	}
	record.Price = number

	received, _ := object.Get("Received")
	date, ok := received.AsTime()
	if !ok {
		return stockRecord{}, &rowError{object.Number, "Received must be a date"}
	}
	record.ReceivedOn = date.Format("2006-01-02")
	return record, nil
}

func describe(value xlsx.Value) string {
	if text, ok := value.AsText(); ok {
		return strconv.Quote(text)
	}
	if number, ok := value.AsNumber(); ok {
		return strconv.FormatFloat(number, 'f', -1, 64)
	}
	return "a value of another type"
}
