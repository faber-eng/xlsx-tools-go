# 16: Import objects

This example reads a stock file. Each row becomes a record. The program checks each value and inserts the records in batches.

```sh
go run ./examples/16-import-objects
```

Input files: `stock.xlsx` (20 rows) and `stock-bad.xlsx` (one cell with text in a number column). The program makes no output file.

## What it shows

- **Rows as objects.** `xlsx.ReadObjects` uses the first row as the keys. `object.Get("SKU")` gives the value of a cell.
- **Typed values.** `AsText`, `AsNumber` and `AsTime` tell you if a cell has the type that you expect.
- **Errors with a row number.** `object.Number` is the row number in the sheet. The `rowError` type carries it to the caller.
- **Batches.** The program collects 8 records and then inserts them. In a real program, use one transaction for each batch.
- **A stop on the first error.** The bad file stops the import at row 5. The table keeps the 20 rows of the first file.
- **Reader limits.** Set limits when a person gives you the file. `WithMaxSourceBytes`, `WithMaxUncompressedBytes` and `WithMaxCells` stop a file that is too large.

The example uses a slice in memory in place of a database. This keeps the module free of dependencies. Replace `stockTable.insertBatch` with your own insert.

## Check

The file in `expected/` holds the stdout.

```sh
go test ./examples/
```

Next: [17-read-bank-export](../17-read-bank-export/README.md)
