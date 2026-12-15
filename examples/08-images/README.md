# 08: Pictures

This example puts a small colored picture in each transaction row, and a logo on the sheet.

```sh
go run ./examples/08-images
```

Output: `examples/output/08-images.xlsx`

## What it shows

- **A picture in a cell.** `Cell.Image` takes `xlsx.Image(source)`. The picture moves and changes size with its cell. A tall picture makes the row higher.
- **One source for many rows.** The example makes one `xlsx.ImageBytes` for each status. The writer finds equal pictures with SHA-256, so the file has two media parts for 40 rows.
- **A logo on the sheet.** `AddImage(source, "H1")` puts a picture with a fixed size at a cell. The row heights do not change.
- **A text for the picture.** `WithAlt` sets the alternative text. The text also stays in the cell when the writer skips a bad picture.

## Sources

`ImageBytes` takes the bytes. `ImageFile` takes a file path. `ImageReader` takes an `io.Reader`. `ImageDataURI` takes a `data:image/...;base64,` text. The writer reads PNG, JPEG and GIF files. It refuses WebP, BMP, TIFF and SVG.

Previous: [07-numbers-and-dates](../07-numbers-and-dates/README.md). Next: [09-charts](../09-charts/README.md). Back to [all examples](../README.md)
