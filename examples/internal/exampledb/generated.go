package exampledb

import (
	"fmt"
	"iter"
)

func GeneratedTransactionPages(totalRows, pageSize int) iter.Seq[[]Transaction] {
	return func(yield func([]Transaction) bool) {
		for start := 1; start <= totalRows; start += pageSize {
			end := min(start+pageSize-1, totalRows)
			page := make([]Transaction, 0, end-start+1)
			for id := start; id <= end; id++ {
				page = append(page, generatedTransaction(id))
			}
			if !yield(page) {
				return
			}
		}
	}
}

func generatedTransaction(id int) Transaction {
	descriptions := [...]string{"Office supplies", "Client lunch", "Software licence", "Taxi", "Customer payment", "Server hosting"}
	statuses := [...]string{"posted", "posted", "posted", "pending", "failed"}
	amount := float64(id%100000) * 7.5
	if id%9 == 0 {
		amount = -float64((id % 5000) * 13)
	}
	return Transaction{
		ID:          id,
		BookedAt:    fmt.Sprintf("2026-%02d-%02d", id%12+1, id%28+1),
		Description: descriptions[id%len(descriptions)],
		Amount:      amount,
		Currency:    "IDR",
		Status:      statuses[id%len(statuses)],
	}
}
