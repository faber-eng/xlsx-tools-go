package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

const (
	totalOrders = 20
	pageSize    = 5
)

type order struct {
	ID    int
	Name  string
	Total float64
}

type scenario struct {
	label   string
	file    string
	context func() (context.Context, context.CancelFunc)
	onPage  func(cancel context.CancelFunc, rowsDone int)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	scenarios := []scenario{
		{
			label:   "no limit",
			file:    "23-stop-export-on-timeout.xlsx",
			context: func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
		},
		{
			label: "canceled before the start",
			file:  "23-stopped.xlsx",
			context: func() (context.Context, context.CancelFunc) {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx, cancel
			},
		},
		{
			label:   "canceled after 10 rows",
			file:    "23-stopped.xlsx",
			context: func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			onPage: func(cancel context.CancelFunc, rowsDone int) {
				if rowsDone == 10 {
					cancel()
				}
			},
		},
		{
			label: "deadline in the past",
			file:  "23-stopped.xlsx",
			context: func() (context.Context, context.CancelFunc) {
				return context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			},
		},
	}
	for _, s := range scenarios {
		if err := runScenario(s); err != nil {
			return err
		}
	}
	return nil
}

func runScenario(s scenario) error {
	path, err := exampledb.OutputPath(s.file)
	if err != nil {
		return err
	}
	ctx, cancel := s.context()
	defer cancel()
	rows, err := exportOrders(ctx, path, func(rowsDone int) {
		if s.onPage != nil {
			s.onPage(cancel, rowsDone)
		}
	})
	if err != nil {
		_, statErr := os.Stat(path)
		fmt.Printf("%s: export stopped: %v, file left behind: %t\n", s.label, err, statErr == nil)
		return nil
	}
	fmt.Printf("%s: exported %d rows\n", s.label, rows)
	return nil
}

func exportOrders(ctx context.Context, path string, afterPage func(rowsDone int)) (int, error) {
	writer, err := xlsx.CreateFile(path, xlsx.Options{SheetName: "Orders", FreezeRows: 1})
	if err != nil {
		return 0, fmt.Errorf("create writer: %w", err)
	}
	if err := writePages(ctx, writer, afterPage); err != nil {
		return 0, errors.Join(err, writer.Abort(err))
	}
	result, err := writer.Close()
	if err != nil {
		return 0, fmt.Errorf("close writer: %w", err)
	}
	return result.Rows, nil
}

func writePages(ctx context.Context, writer *xlsx.Writer, afterPage func(rowsDone int)) error {
	bold := xlsx.Style{FontWeight: "bold"}
	err := writer.WriteHeaderRows([]xlsx.Row{{Header: true, Cells: []xlsx.Cell{
		{Value: xlsx.Text("ID"), Style: bold},
		{Value: xlsx.Text("Name"), Style: bold},
		{Value: xlsx.Text("Total"), Style: bold},
	}}})
	if err != nil {
		return fmt.Errorf("write header: %w", err)
	}
	lastID := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		page := fetchPage(lastID)
		if len(page) == 0 {
			return nil
		}
		if err := writer.WriteRows(pageRows(page)); err != nil {
			return fmt.Errorf("write page: %w", err)
		}
		lastID = page[len(page)-1].ID
		afterPage(lastID)
	}
}

func fetchPage(afterID int) []order {
	page := make([]order, 0, pageSize)
	for id := afterID + 1; id <= totalOrders && len(page) < pageSize; id++ {
		page = append(page, order{ID: id, Name: fmt.Sprintf("Order %d", id), Total: float64(id*11) / 10})
	}
	return page
}

func pageRows(page []order) []xlsx.Row {
	rows := make([]xlsx.Row, 0, len(page))
	for _, o := range page {
		rows = append(rows, xlsx.Row{Cells: []xlsx.Cell{
			{Value: xlsx.Int(int64(o.ID))},
			{Value: xlsx.Text(o.Name)},
			{Value: xlsx.Number(o.Total), Style: xlsx.Style{NumberFormat: "#,##0.00"}},
		}})
	}
	return rows
}
