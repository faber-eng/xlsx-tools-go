# 12: Product catalog with pictures

This example writes a product catalog. Each product row has a photo. A logo is on the sheet.

```sh
go run ./examples/12-product-catalog-pictures
```

Output: `examples/output/12-product-catalog-pictures.xlsx`

## What it shows

- **A picture in a cell.** `Cell.Image` holds an `xlsx.Image`. `WithSize(48, 0)` sets the width to 48 pixels. The height keeps the shape of the picture.
- **A logo on the sheet.** `AddImage` puts a picture at an anchor cell, here `F1`. `WithImageAlt` sets the alternative text.
- **Picture sources.** `xlsx.ImageBytes` takes the bytes of a PNG or JPEG file. The program makes small PNG files in memory. You can use `xlsx.ImageFile` for a file path.
- **Counts.** `Result.Images` gives the number of pictures in the file.

## Check

The files in `expected/` hold the stdout and the cell values of the output file. They also hold the number of pictures.

```sh
go test ./examples/
```

Next: [13-order-form-with-lists](../13-order-form-with-lists/README.md)
