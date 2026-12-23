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
| [10-merged-header-and-groups](10-merged-header-and-groups/README.md) | A merged header and order groups with `rowspan`. |
| [11-sales-charts](11-sales-charts/README.md) | Sales data and charts on a summary sheet. |
| [12-product-catalog-pictures](12-product-catalog-pictures/README.md) | A product photo in each row and a logo. |
| [13-order-form-with-lists](13-order-form-with-lists/README.md) | Drop-down lists, links, a total formula and a filter. |
| [14-split-across-sheets](14-split-across-sheets/README.md) | A new sheet when a sheet has no more space. |
| [15-xlsx-to-buffer](15-xlsx-to-buffer/README.md) | A workbook in memory, as an e-mail attachment and as a Lambda body. |
| [16-import-objects](16-import-objects/README.md) | Read rows as objects, check the types and insert in batches. |
| [17-read-bank-export](17-read-bank-export/README.md) | Read HTML, SpreadsheetML and tab-text exports with the name `.xls`. |
| [18-convert-old-xls](18-convert-old-xls/README.md) | Read an `.xls` file and convert it to `.xlsx`. |
| [19-list-sheets](19-list-sheets/README.md) | List the sheets and read one by name or by index. |
| [20-formulas-round-trip](20-formulas-round-trip/README.md) | Read and write formulas. Remove risky formulas. |
| [21-workbook-to-json](21-workbook-to-json/README.md) | Convert a sheet to JSON and NDJSON, also over HTTP. |
| [22-json-to-xlsx](22-json-to-xlsx/README.md) | Convert JSON and NDJSON to `.xlsx`. Conversion errors. |
| [23-stop-export-on-timeout](23-stop-export-on-timeout/README.md) | Stop an export with a `context.Context`. No partial file stays. |
| [24-web-frameworks](24-web-frameworks/README.md) | An `.xlsx` download with `net/http`, Gin and Echo. |
| [25-command-line-job](25-command-line-job/README.md) | A command-line tool with flags and exit codes. |
| [26-fill-template](26-fill-template/README.md) | Fill an invoice template. Single values, a row area, a total above the data. |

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
- `Abort` stops the export when an error occurs. An old file at the path does not change.

## Check the examples

```sh
go vet ./...
go test ./examples/
```

The first command checks that all examples compile. The second command runs the examples 10 to 25. It compares the output of each example with the files in its `expected/` folder.

For an `.xlsx` output, the expected file is a JSON file. It lists the cell values of each sheet, as the library reads them. It also lists merged cells, charts, pictures, lists and filters. For CSV and JSON output, the expected file has the exact bytes.

To rewrite the expected files after a change that you want, run `go test ./examples/ -update`. Read the changes in the diff before you commit them.

The examples 10 to 25 each read their input files from their own folder. They write their output to `examples/output/`.
