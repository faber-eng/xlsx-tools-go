package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"iter"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

const (
	xlsxContentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	orderCount      = 20
	batchSize       = 8
	downloadTimeout = 5 * time.Minute
)

type order struct {
	ID       int
	Customer string
	Amount   float64
}

func main() {
	address := flag.String("addr", "localhost:3000", "address to listen on")
	check := flag.Bool("check", false, "request the file once from a local server, save it and stop")
	flag.Parse()
	var err error
	if *check {
		err = runCheck()
	} else {
		log.Printf("Listening on %s. Download the file from the path /orders.xlsx", *address)
		server := &http.Server{
			Addr:              *address,
			Handler:           ordersHandler(),
			ReadHeaderTimeout: 10 * time.Second,
			WriteTimeout:      downloadTimeout,
		}
		err = server.ListenAndServe()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func ordersHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /orders.xlsx", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", xlsxContentType)
		w.Header().Set("Content-Disposition", `attachment; filename="orders.xlsx"`)
		if err := writeOrders(r.Context(), w); err != nil {
			log.Printf("export: %v", err)
			panic(http.ErrAbortHandler)
		}
	})
	return mux
}

func queryOrders() iter.Seq[order] {
	return func(yield func(order) bool) {
		for id := 1; id <= orderCount; id++ {
			o := order{ID: id, Customer: fmt.Sprintf("Customer %d", id%5), Amount: float64(id*735%10000) / 100}
			if !yield(o) {
				return
			}
		}
	}
}

func writeOrders(ctx context.Context, output io.Writer) (err error) {
	writer, err := xlsx.NewWriter(output, xlsx.Options{
		SheetName:  "Orders",
		FreezeRows: 1,
	})
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, writer.Abort(err))
		}
	}()

	bold := xlsx.Style{FontWeight: "bold"}
	err = writer.WriteHeaderRows([]xlsx.Row{{Header: true, Cells: []xlsx.Cell{
		{Value: xlsx.Text("ID"), Style: bold},
		{Value: xlsx.Text("Customer"), Style: bold},
		{Value: xlsx.Text("Amount"), Style: bold},
	}}})
	if err != nil {
		return err
	}

	batch := make([]xlsx.Row, 0, batchSize)
	for o := range queryOrders() {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch = append(batch, xlsx.Row{Cells: []xlsx.Cell{
			{Value: xlsx.Int(int64(o.ID))},
			{Value: xlsx.Text(o.Customer)},
			{Value: xlsx.Number(o.Amount), Style: xlsx.Style{NumberFormat: "#,##0.00"}},
		}})
		if len(batch) == batchSize {
			if err := writer.WriteRows(batch); err != nil {
				return err
			}
			batch = batch[:0]
		}
	}
	if err := writer.WriteRows(batch); err != nil {
		return err
	}
	_, err = writer.Close()
	return err
}

func runCheck() error {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	server := &http.Server{Handler: ordersHandler(), ReadHeaderTimeout: 10 * time.Second}
	go server.Serve(listener)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(ctx)
	}()

	response, err := http.Get("http://" + listener.Addr().String() + "/orders.xlsx")
	if err != nil {
		return fmt.Errorf("request: %w", err)
	}
	defer response.Body.Close()
	fmt.Println("Status:", response.StatusCode)
	fmt.Println("Content-Type:", response.Header.Get("Content-Type"))
	fmt.Println("Content-Disposition:", response.Header.Get("Content-Disposition"))

	path, err := exampledb.OutputPath("24-web-frameworks.xlsx")
	if err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create file: %w", err)
	}
	written, err := io.Copy(file, response.Body)
	if err := errors.Join(err, file.Close()); err != nil {
		return fmt.Errorf("save body: %w", err)
	}
	fmt.Println("Body saved:", written > 0)
	return nil
}
