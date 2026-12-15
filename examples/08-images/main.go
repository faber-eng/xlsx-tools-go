package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/examples/internal/exampledb"
)

const (
	thumbnailSize = 24
	logoWidth     = 96
	logoHeight    = 32
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	path, err := exampledb.OutputPath("08-images.xlsx")
	if err != nil {
		return err
	}
	transactions, err := exampledb.LoadTransactions()
	if err != nil {
		return err
	}
	writer, err := xlsx.CreateFile(path, xlsx.Options{SheetName: "Transactions"})
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	if err := writeTransactions(writer, transactions); err != nil {
		return errors.Join(err, writer.Abort(err))
	}
	result, err := writer.Close()
	if err != nil {
		return fmt.Errorf("close writer: %w", err)
	}
	fmt.Printf("Wrote %d rows and %d pictures to %s\n", result.Rows, result.Images, path)
	return nil
}

func solidPNG(width, height int, fill color.RGBA) ([]byte, error) {
	picture := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			picture.SetRGBA(x, y, fill)
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		return nil, err
	}
	return encoded.Bytes(), nil
}

func writeTransactions(writer *xlsx.Writer, transactions []exampledb.Transaction) error {
	logo, err := solidPNG(logoWidth, logoHeight, color.RGBA{R: 52, G: 58, B: 64, A: 255})
	if err != nil {
		return err
	}
	if err := writer.AddImage(xlsx.ImageBytes(logo), "H1", xlsx.WithImageAlt("Company logo")); err != nil {
		return fmt.Errorf("add logo: %w", err)
	}
	if err := writer.WriteHeader(`<tr><th>ID</th><th>Description</th><th>Amount</th><th>Status</th></tr>`); err != nil {
		return fmt.Errorf("write header: %w", err)
	}
	thumbnails := map[string]xlsx.ImageSource{}
	for _, transaction := range transactions {
		source, known := thumbnails[transaction.Status]
		if !known {
			fill := color.RGBA{R: 40, G: 167, B: 69, A: 255}
			if transaction.Status != "paid" {
				fill = color.RGBA{R: 220, G: 53, B: 69, A: 255}
			}
			encoded, err := solidPNG(thumbnailSize, thumbnailSize, fill)
			if err != nil {
				return err
			}
			source = xlsx.ImageBytes(encoded)
			thumbnails[transaction.Status] = source
		}
		row := xlsx.Row{Cells: []xlsx.Cell{
			{Value: xlsx.Int(int64(transaction.ID))},
			{Value: xlsx.Text(transaction.Description)},
			{Value: xlsx.Number(transaction.Amount), Style: xlsx.Style{NumberFormat: "#,##0.00"}},
			{Value: xlsx.Text(transaction.Status), Image: xlsx.Image(source).WithAlt(transaction.Status)},
		}}
		if err := writer.WriteRows([]xlsx.Row{row}); err != nil {
			return fmt.Errorf("write row: %w", err)
		}
	}
	return nil
}
