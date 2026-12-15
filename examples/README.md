# Examples

These examples show how to export database data to `.xlsx` files with `github.com/faber-eng/xlsx-tools-go`.

Each example reads rows in pages, as an application reads rows from a database. Each example then writes the rows to the file one page at a time. Only one page is in memory at a time.

## Run an example

1. Go to the repository root.

2. Run an example:

   ```sh
   go run ./examples/01-flat-table
   ```

3. Open the file in `examples/output/`.

The examples import the package with `xlsx "github.com/faber-eng/xlsx-tools-go"`.

## Examples

| Example | What it shows |
|---|---|
| [01-flat-table](01-flat-table/README.md) | A simple table. Header style, cell colors from the data, escaping. |
| [02-multi-level-header](02-multi-level-header/README.md) | Header rows with `colspan` and `rowspan`, and a title row. |
| [03-grouped-rowspan](03-grouped-rowspan/README.md) | Body cells with `rowspan` that continue into the next page. |
| [04-large-export](04-large-export/README.md) | 1,000,000 rows with flat memory use. |
| [05-outputs](05-outputs/README.md) | Output to a file, an HTTP response and a buffer. |
| [06-multiple-sheets](06-multiple-sheets/README.md) | More than one sheet. Tab order. Split large data into sheets. |
| [07-numbers-and-dates](07-numbers-and-dates/README.md) | Number, date and true/false columns with Excel formats. |
| [08-images](08-images/README.md) | Pictures in cells and a logo on the sheet. |
| [09-charts](09-charts/README.md) | Column, line and pie charts, also on a summary sheet. |

## The sample data

The files in [`data/`](data) contain JSON rows. Each row has the shape of a database row.

| File | Rows | Use |
|---|---|---|
| `transactions.json` | 40 | Flat rows: one row for each transaction. |
| `sales-by-region.json` | 9 | Branches in regions, with sales for each quarter. |
| `orders.json` | 23 | Order lines. One order has one or more lines. |

The package [`internal/exampledb`](internal/exampledb) gives the rows in pages. It works like this SQL query (keyset pagination):

```sql
SELECT * FROM transactions WHERE id > $cursor ORDER BY id LIMIT $pageSize
```

To use your database, replace `exampledb.KeysetPages(...)` with your own query loop. Keep these rules:

- Read one page at a time. Do not collect all rows in one slice.
- Sort in SQL. Use a cursor column with an index, for example `id`.
- Write the page, check the error, then read the next page. This stops the database read when the output is slow.

## The pattern

All examples use the same steps:

```go
writer, err := xlsx.CreateFile("report.xlsx", xlsx.Options{})
if err != nil {
    return err
}

err = writer.WriteHeader(`<tr><th>ID</th><th>Customer</th></tr>`)
for page := range pages {
    if err != nil {
        break
    }
    var rows strings.Builder
    for _, row := range page {
        rows.WriteString("<tr><td>" + strconv.Itoa(row.ID) + "</td><td>" + xlsx.Escape(row.Customer) + "</td></tr>")
    }
    err = writer.WriteChunk(rows.String())
}
if err != nil {
    return errors.Join(err, writer.Abort(err))
}

result, err := writer.Close()
```

- `xlsx.Escape` escapes each text value. A customer name such as `Tom & Jerry` or `<b>` stays as text.
- The examples use `for` loops and a `strings.Builder`. They do not build one string for each cell.
- `Abort` removes the partial file when an error occurs.

## Check the examples

```sh
go vet ./...
```

This command checks all examples.
