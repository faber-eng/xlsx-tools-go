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

type product struct {
	SKU   string
	Name  string
	Price float64
	Color color.RGBA
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	path, err := exampledb.OutputPath("12-product-catalog-pictures.xlsx")
	if err != nil {
		return err
	}
	writer, err := xlsx.CreateFile(path, xlsx.Options{
		SheetName:    "Catalog",
		ColumnWidths: []float64{12, 24, 12, 14, 4, 20},
	})
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	if err := writeCatalog(writer, loadProducts()); err != nil {
		return errors.Join(err, writer.Abort(err))
	}
	result, err := writer.Close()
	if err != nil {
		return fmt.Errorf("close writer: %w", err)
	}
	fmt.Printf("Wrote %d rows and %d pictures\n", result.Rows, result.Images)
	return nil
}

func writeCatalog(writer *xlsx.Writer, products []product) error {
	logo, err := solidPNG(120, 40, color.RGBA{31, 78, 121, 255})
	if err != nil {
		return err
	}
	if err := writer.AddImage(logo, "F1", xlsx.WithImageAlt("Company logo")); err != nil {
		return fmt.Errorf("add logo: %w", err)
	}
	header := xlsx.Row{Header: true, Cells: []xlsx.Cell{
		{Value: xlsx.Text("SKU")},
		{Value: xlsx.Text("Name")},
		{Value: xlsx.Text("Price")},
		{Value: xlsx.Text("Photo")},
	}}
	if err := writer.WriteHeaderRows([]xlsx.Row{header}); err != nil {
		return fmt.Errorf("write header: %w", err)
	}
	for _, p := range products {
		photo, err := solidPNG(64, 64, p.Color)
		if err != nil {
			return err
		}
		row := xlsx.Row{Cells: []xlsx.Cell{
			{Value: xlsx.Text(p.SKU)},
			{Value: xlsx.Text(p.Name)},
			{Value: xlsx.Number(p.Price), Style: xlsx.Style{NumberFormat: "#,##0.00"}},
			{Image: xlsx.Image(photo).WithSize(48, 0).WithAlt(p.Name)},
		}}
		if err := writer.WriteRows([]xlsx.Row{row}); err != nil {
			return fmt.Errorf("write product %s: %w", p.SKU, err)
		}
	}
	return nil
}

func solidPNG(width, height int, fill color.RGBA) (xlsx.ImageSource, error) {
	picture := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			picture.SetRGBA(x, y, fill)
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		return nil, fmt.Errorf("encode picture: %w", err)
	}
	return xlsx.ImageBytes(encoded.Bytes()), nil
}

func loadProducts() []product {
	return []product{
		{"CH-100", "Office chair", 189.9, color.RGBA{200, 70, 60, 255}},
		{"DK-210", "Standing desk", 429, color.RGBA{60, 140, 200, 255}},
		{"LM-305", "Desk lamp", 39.5, color.RGBA{240, 180, 40, 255}},
	}
}
