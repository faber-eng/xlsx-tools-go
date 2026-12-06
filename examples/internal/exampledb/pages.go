package exampledb

import (
	"iter"
	"sort"
)

type Keyed interface {
	Key() int
}

func KeysetPages[T Keyed](table []T, pageSize int) iter.Seq[[]T] {
	return func(yield func([]T) bool) {
		cursor := 0
		for {
			start := firstIndexAfter(table, cursor)
			end := min(start+pageSize, len(table))
			if start >= end {
				return
			}
			page := table[start:end]
			if !yield(page) {
				return
			}
			cursor = page[len(page)-1].Key()
		}
	}
}

func firstIndexAfter[T Keyed](table []T, cursor int) int {
	return sort.Search(len(table), func(index int) bool {
		return table[index].Key() > cursor
	})
}
