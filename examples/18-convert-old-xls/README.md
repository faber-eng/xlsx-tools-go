# 18: Convert an old .xls file

This example converts an Excel 97-2003 file (`.xls`) to a `.xlsx` file. It then reads both files and prints the rows.

```sh
go run ./examples/18-convert-old-xls
```

Input file: `old.xls`. It is a small file for tests. Use any `.xls` file in its place.

Output: `examples/output/18-convert-old-xls.xlsx`

## What it shows

- **Read an .xls file.** `xlsx.OpenWorkbook` and `xlsx.ReadRows` read an `.xls` file in the same way as an `.xlsx` file.
- **Convert.** `xlsx.XlsFileToXlsxFile(source, target, options)` writes a new `.xlsx` file. `Result.Rows` gives the number of rows.
- **Dates.** The `.xls` file has dates as numbers with a date format. The reader gives them as dates. The converted file keeps them.
- **Streams.** `xlsx.XlsToXlsx(reader, writer, options)` converts from an `io.Reader` to an `io.Writer`.

The reader does not open `.xls` files with a password.

## Check

The files in `expected/` hold the stdout and the cell values of the converted file.

```sh
go test ./examples/
```

Next: [19-list-sheets](../19-list-sheets/README.md)
