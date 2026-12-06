# 06: Multiple sheets

This example writes one file with more than one sheet:

- The transactions go into sheets of 16 rows each: `Transactions 1`, `Transactions 2` and the next sheets.
- A `Summary` sheet has the totals for each status. The example writes this sheet last, but its tab is first.

```sh
go run ./examples/06-multiple-sheets
```

Output: `examples/output/06-multiple-sheets.xlsx`

## What it shows

- **`AddSheet(name)`** completes the open sheet and starts a new sheet. Each sheet has its own header, column widths and merged cells.
- **`AddSheet(name, xlsx.AtPosition(0))`** puts the tab first. The tab order does not have to be the write order.
- **`RemainingRows()`** tells you how many rows the open sheet can still hold. Start a new sheet before it becomes 0.
- **Totals during the export.** The example adds each row to the totals while it writes the row. It does not keep the rows.

## Split large data into sheets

An Excel sheet holds a maximum of 1,048,576 rows. To export more rows into one file, start a new sheet before the limit:

```go
for page := range pages {
    if writer.RemainingRows() < len(page) {
        sheetNumber++
        err := writer.AddSheet("Data " + strconv.Itoa(sheetNumber))
        err = writer.WriteHeader(headerHTML)
    }
    err := writer.WriteChunk(pageHTML(page))
}
```

This example sets `MaxRows: 16` to show this with a small number of rows. In your application, do not set `MaxRows`. The default is the Excel limit.

## Rules

- Write each sheet completely before you start the next sheet. You cannot go back to an earlier sheet.
- Each sheet name must be different. Upper case and lower case letters count as the same.
- A `rowspan` that is open at `AddSheet` stops at the last row of its sheet.

Previous: [05-outputs](../05-outputs/README.md). Next: [07-numbers-and-dates](../07-numbers-and-dates/README.md). Back to [all examples](../README.md)
