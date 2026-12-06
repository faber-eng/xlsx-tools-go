package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

const (
	pageSize    = 10
	contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	headerHTML  = `<tr style="font-weight:bold"><th>ID</th><th>Description</th><th>Amount</th></tr>`
)

type exportHandler struct {
	transactions []exampledb.Transaction
}

func (h exportHandler) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	response.Header().Set("Content-Type", contentType)
	response.Header().Set("Content-Disposition", `attachment; filename="transactions.xlsx"`)
	writer, err := xlsx.NewWriter(response, xlsx.Options{})
	if err != nil {
		fmt.Fprintln(os.Stderr, "The export failed before the server sent the headers:", err)
		return
	}
	if _, err := writeTransactions(writer, h.transactions); err != nil {
		fmt.Fprintln(os.Stderr, "The export failed after the server sent the headers:", err)
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	transactions, err := exampledb.LoadTransactions()
	if err != nil {
		return err
	}
	if err := toFile(transactions); err != nil {
		return err
	}
	if err := toHTTPResponse(transactions); err != nil {
		return err
	}
	return toBuffer(transactions)
}

func writeTransactions(writer *xlsx.Writer, transactions []exampledb.Transaction) (int, error) {
	if err := writer.WriteHeader(headerHTML); err != nil {
		return 0, errors.Join(fmt.Errorf("write header: %w", err), writer.Abort(err))
	}
	for page := range exampledb.KeysetPages(transactions, pageSize) {
		if err := writer.WriteChunk(pageHTML(page)); err != nil {
			return 0, errors.Join(fmt.Errorf("write page: %w", err), writer.Abort(err))
		}
	}
	result, err := writer.Close()
	if err != nil {
		return 0, fmt.Errorf("close writer: %w", err)
	}
	return result.Rows, nil
}

func pageHTML(page []exampledb.Transaction) string {
	var rows strings.Builder
	for _, transaction := range page {
		rows.WriteString("<tr>")
		rows.WriteString("<td>" + strconv.Itoa(transaction.ID) + "</td>")
		rows.WriteString("<td>" + xlsx.Escape(transaction.Description) + "</td>")
		rows.WriteString("<td>" + exampledb.FormatPlain(transaction.Amount) + "</td>")
		rows.WriteString("</tr>")
	}
	return rows.String()
}

func toFile(transactions []exampledb.Transaction) error {
	path, err := exampledb.OutputPath("05-outputs-file.xlsx")
	if err != nil {
		return err
	}
	writer, err := xlsx.CreateFile(path, xlsx.Options{})
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	rows, err := writeTransactions(writer, transactions)
	if err != nil {
		return err
	}
	fmt.Printf("File: %d rows in %s\n", rows, path)
	return nil
}

func toHTTPResponse(transactions []exampledb.Transaction) error {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	server := &http.Server{Handler: exportHandler{transactions: transactions}}
	serverDone := make(chan error, 1)
	go func() {
		serverDone <- server.Serve(listener)
	}()
	size, downloadErr := download("http://" + listener.Addr().String() + "/export")
	closeErr := server.Close()
	serveErr := <-serverDone
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}
	if err := errors.Join(downloadErr, closeErr, serveErr); err != nil {
		return fmt.Errorf("http output: %w", err)
	}
	fmt.Printf("HTTP: downloaded %d bytes from the server\n", size)
	return nil
}

func download(url string) (int64, error) {
	response, err := http.Get(url)
	if err != nil {
		return 0, fmt.Errorf("download: %w", err)
	}
	size, copyErr := io.Copy(io.Discard, response.Body)
	closeErr := response.Body.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return 0, fmt.Errorf("read download: %w", err)
	}
	return size, nil
}

func toBuffer(transactions []exampledb.Transaction) error {
	var buffer bytes.Buffer
	writer, err := xlsx.NewWriter(&buffer, xlsx.Options{})
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	if _, err := writeTransactions(writer, transactions); err != nil {
		return err
	}
	fmt.Printf("Buffer: %d bytes in memory\n", buffer.Len())
	return nil
}
