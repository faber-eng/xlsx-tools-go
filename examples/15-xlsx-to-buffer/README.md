# 15: XLSX to a buffer

This example builds a workbook in memory. It then uses the bytes as an e-mail attachment and as the body of a Lambda response.

```sh
go run ./examples/15-xlsx-to-buffer
```

Output: `examples/output/15-xlsx-to-buffer.xlsx`

## What it shows

- **A buffer as output.** `xlsx.NewWriter(&buffer, options)` writes to a `bytes.Buffer`. Use `buffer.Bytes()` after `Close`.
- **An e-mail attachment.** The program builds a MIME message with `mime/multipart`. The attachment is the file in base64.
- **A Lambda response.** The body is the file in base64. `IsBase64Encoded` is `true`.
- **A read-back.** `xlsx.OpenWorkbookReader` reads the buffer. The program prints the rows.

The whole file is in memory. Use this way for small files only. For large files, write to a file or to an `io.Writer` that sends the data out. See [05-outputs](../05-outputs/README.md).

## Check

The program prints no sizes, because the size of a compressed file can change. The files in `expected/` hold the stdout and the cell values of the output file.

```sh
go test ./examples/
```

Next: [16-import-objects](../16-import-objects/README.md)
