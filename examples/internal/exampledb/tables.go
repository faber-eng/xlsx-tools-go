package exampledb

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type Order struct {
	ID          int     `json:"id"`
	OrderID     int     `json:"order_id"`
	OrderNumber string  `json:"order_number"`
	Customer    string  `json:"customer"`
	OrderedAt   string  `json:"ordered_at"`
	ItemCount   int     `json:"item_count"`
	Product     string  `json:"product"`
	Quantity    int     `json:"quantity"`
	UnitPrice   float64 `json:"unit_price"`
}

type RegionSales struct {
	ID          int    `json:"id"`
	Region      string `json:"region"`
	BranchCount int    `json:"branch_count"`
	Branch      string `json:"branch"`
	Q1          int64  `json:"q1"`
	Q2          int64  `json:"q2"`
	Q3          int64  `json:"q3"`
	Q4          int64  `json:"q4"`
}

type Transaction struct {
	ID          int     `json:"id"`
	BookedAt    string  `json:"booked_at"`
	Description string  `json:"description"`
	Amount      float64 `json:"amount"`
	Currency    string  `json:"currency"`
	Status      string  `json:"status"`
}

func (o Order) Key() int {
	return o.ID
}

func (r RegionSales) Key() int {
	return r.ID
}

func (t Transaction) Key() int {
	return t.ID
}

func LoadOrders() ([]Order, error) {
	return loadTable[Order]("orders")
}

func LoadRegionSales() ([]RegionSales, error) {
	return loadTable[RegionSales]("sales-by-region")
}

func LoadTransactions() ([]Transaction, error) {
	return loadTable[Transaction]("transactions")
}

func loadTable[T any](name string) ([]T, error) {
	root, err := moduleRoot()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(root, "examples", "data", name+".json")
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read table %s: %w", name, err)
	}
	var table []T
	if err := json.Unmarshal(content, &table); err != nil {
		return nil, fmt.Errorf("parse table %s: %w", name, err)
	}
	return table, nil
}
