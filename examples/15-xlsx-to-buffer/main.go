package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"net/textproto"
	"os"
	"strings"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

const xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

type item struct {
	SKU   string
	Name  string
	Units int
	Price float64
}

type lambdaResponse struct {
	StatusCode      int
	Headers         map[string]string
	Body            string
	IsBase64Encoded bool
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	file, err := buildWorkbook(loadItems())
	if err != nil {
		return err
	}
	fmt.Println("Buffer starts with the zip signature:", bytes.HasPrefix(file, []byte("PK")))

	message, err := buildMessage(file)
	if err != nil {
		return err
	}
	attachment, err := readAttachment(message)
	if err != nil {
		return err
	}
	fmt.Println("E-mail attachment is the same as the buffer:", bytes.Equal(attachment, file))

	response := lambdaResponse{
		StatusCode: 200,
		Headers: map[string]string{
			"Content-Type":        xlsxType,
			"Content-Disposition": `attachment; filename="stock.xlsx"`,
		},
		Body:            base64.StdEncoding.EncodeToString(file),
		IsBase64Encoded: true,
	}
	decoded, err := base64.StdEncoding.DecodeString(response.Body)
	if err != nil {
		return fmt.Errorf("decode body: %w", err)
	}
	fmt.Printf("Response: status %d, body decodes to the buffer: %t\n", response.StatusCode, bytes.Equal(decoded, file))

	path, err := exampledb.OutputPath("15-xlsx-to-buffer.xlsx")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, file, 0o644); err != nil {
		return fmt.Errorf("write file: %w", err)
	}
	return printRows(file)
}

func buildWorkbook(items []item) ([]byte, error) {
	var buffer bytes.Buffer
	writer, err := xlsx.NewWriter(&buffer, xlsx.Options{SheetName: "Stock"})
	if err != nil {
		return nil, fmt.Errorf("create writer: %w", err)
	}
	bold := xlsx.Style{FontWeight: "bold"}
	err = writer.WriteHeaderRows([]xlsx.Row{{Header: true, Cells: []xlsx.Cell{
		{Value: xlsx.Text("SKU"), Style: bold},
		{Value: xlsx.Text("Name"), Style: bold},
		{Value: xlsx.Text("Units"), Style: bold},
		{Value: xlsx.Text("Price"), Style: bold},
	}}})
	if err == nil {
		err = writer.WriteRows(itemRows(items))
	}
	if err != nil {
		return nil, errors.Join(err, writer.Abort(err))
	}
	if _, err := writer.Close(); err != nil {
		return nil, fmt.Errorf("close writer: %w", err)
	}
	return buffer.Bytes(), nil
}

func itemRows(items []item) []xlsx.Row {
	rows := make([]xlsx.Row, 0, len(items))
	for _, it := range items {
		rows = append(rows, xlsx.Row{Cells: []xlsx.Cell{
			{Value: xlsx.Text(it.SKU)},
			{Value: xlsx.Text(it.Name)},
			{Value: xlsx.Int(int64(it.Units))},
			{Value: xlsx.Number(it.Price), Style: xlsx.Style{NumberFormat: "#,##0.00"}},
		}})
	}
	return rows
}

func buildMessage(file []byte) ([]byte, error) {
	from := mail.Address{Name: "Reports", Address: "reports@example.com"}
	to := mail.Address{Name: "Team", Address: "team@example.com"}

	var message bytes.Buffer
	parts := multipart.NewWriter(&message)
	fmt.Fprintf(&message, "From: %s\r\n", from.String())
	fmt.Fprintf(&message, "To: %s\r\n", to.String())
	fmt.Fprintf(&message, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", "Stock list"))
	fmt.Fprint(&message, "MIME-Version: 1.0\r\n")
	fmt.Fprintf(&message, "Content-Type: multipart/mixed; boundary=%s\r\n\r\n", parts.Boundary())

	text, err := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/plain; charset=utf-8"}})
	if err != nil {
		return nil, fmt.Errorf("create text part: %w", err)
	}
	if _, err := text.Write([]byte("The stock list is attached.\r\n")); err != nil {
		return nil, fmt.Errorf("write text part: %w", err)
	}
	attachment, err := parts.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {xlsxType},
		"Content-Transfer-Encoding": {"base64"},
		"Content-Disposition":       {`attachment; filename="stock.xlsx"`},
	})
	if err != nil {
		return nil, fmt.Errorf("create attachment part: %w", err)
	}
	if _, err := attachment.Write([]byte(wrapLines(base64.StdEncoding.EncodeToString(file), 76))); err != nil {
		return nil, fmt.Errorf("write attachment part: %w", err)
	}
	if err := parts.Close(); err != nil {
		return nil, fmt.Errorf("close message: %w", err)
	}
	return message.Bytes(), nil
}

func wrapLines(text string, width int) string {
	var wrapped strings.Builder
	for len(text) > width {
		wrapped.WriteString(text[:width] + "\r\n")
		text = text[width:]
	}
	wrapped.WriteString(text + "\r\n")
	return wrapped.String()
}

func readAttachment(message []byte) ([]byte, error) {
	parsed, err := mail.ReadMessage(bytes.NewReader(message))
	if err != nil {
		return nil, fmt.Errorf("read message: %w", err)
	}
	_, params, err := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	if err != nil {
		return nil, fmt.Errorf("read content type: %w", err)
	}
	reader := multipart.NewReader(parsed.Body, params["boundary"])
	for {
		part, err := reader.NextPart()
		if err != nil {
			return nil, fmt.Errorf("find attachment: %w", err)
		}
		if part.FileName() != "stock.xlsx" {
			continue
		}
		encoded, err := io.ReadAll(part)
		if err != nil {
			return nil, fmt.Errorf("read attachment: %w", err)
		}
		cleaned := strings.NewReplacer("\r", "", "\n", "").Replace(string(encoded))
		return base64.StdEncoding.DecodeString(cleaned)
	}
}

func printRows(file []byte) error {
	workbook, err := xlsx.OpenWorkbookReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		return fmt.Errorf("open buffer: %w", err)
	}
	defer workbook.Close()
	for row, err := range workbook.Rows(xlsx.ReadOptions{}) {
		if err != nil {
			return fmt.Errorf("read buffer: %w", err)
		}
		var line strings.Builder
		for index, value := range row.Values {
			if index > 0 {
				line.WriteString(" | ")
			}
			line.WriteString(cellText(value))
		}
		fmt.Println(line.String())
	}
	return nil
}

func cellText(value xlsx.Value) string {
	if number, ok := value.AsNumber(); ok {
		return fmt.Sprint(number)
	}
	text, _ := value.AsText()
	return text
}

func loadItems() []item {
	return []item{
		{"A-100", "Laptop", 4, 1299.5},
		{"B-200", "Monitor", 10, 299.05},
		{"C-300", "Dock", 7, 149.11},
	}
}
