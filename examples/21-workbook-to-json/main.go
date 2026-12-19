package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

var readOptions = xlsx.ReadOptions{
	Sheet:     xlsx.SheetByName("Orders"),
	HeaderRow: 2,
	Location:  time.UTC,
}

const (
	serveAddress    = "localhost:8080"
	downloadTimeout = 2 * time.Minute
)

type target struct {
	urlPath     string
	fileName    string
	format      xlsx.JSONFormat
	contentType string
}

var targets = []target{
	{"/orders.json", "21-orders.json", xlsx.FormatJSON, "application/json; charset=utf-8"},
	{"/orders.ndjson", "21-orders.ndjson", xlsx.FormatNDJSON, "application/x-ndjson; charset=utf-8"},
}

func main() {
	serve := flag.Bool("serve", false, "serve the JSON files on http://localhost:8080")
	flag.Parse()
	if err := run(*serve); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(serve bool) error {
	source, err := exampledb.InputPath("21-workbook-to-json", "orders.xlsx")
	if err != nil {
		return err
	}
	for _, t := range targets {
		path, err := exampledb.OutputPath(t.fileName)
		if err != nil {
			return err
		}
		summary, err := xlsx.XlsxFileToJSONFile(source, path, xlsx.XlsxToJSONOptions{
			ReadOptions: readOptions,
			Format:      t.format,
		})
		if err != nil {
			return fmt.Errorf("convert to %s: %w", t.fileName, err)
		}
		fmt.Printf("%s: %d objects from sheet %s\n", t.fileName, summary.Rows, summary.Sheet)
	}
	if !serve {
		return nil
	}
	server := &http.Server{
		Addr:              serveAddress,
		Handler:           ordersHandler(source),
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      downloadTimeout,
	}
	fmt.Println("Listening on http://localhost:8080")
	return server.ListenAndServe()
}

func ordersHandler(source string) http.Handler {
	mux := http.NewServeMux()
	for _, t := range targets {
		mux.HandleFunc("GET "+t.urlPath, func(response http.ResponseWriter, request *http.Request) {
			workbook, err := xlsx.OpenWorkbook(source)
			if err != nil {
				http.Error(response, "The workbook is not available", http.StatusInternalServerError)
				return
			}
			defer workbook.Close()
			output := &lazyResponse{response: response, contentType: t.contentType}
			_, err = workbook.ToJSON(output, xlsx.XlsxToJSONOptions{ReadOptions: readOptions, Format: t.format})
			if err == nil {
				return
			}
			log.Println(err)
			if output.started {
				panic(http.ErrAbortHandler)
			}
			http.Error(response, "The export failed", http.StatusInternalServerError)
		})
	}
	return mux
}

type lazyResponse struct {
	response    http.ResponseWriter
	contentType string
	started     bool
}

func (l *lazyResponse) Write(data []byte) (int, error) {
	if !l.started && len(data) > 0 {
		l.response.Header().Set("Content-Type", l.contentType)
		l.started = true
	}
	return l.response.Write(data)
}
