# 13: Order form with lists

This example writes an order sheet that people can edit. The status column has a drop-down list. A second sheet has the total.

```sh
go run ./examples/13-order-form-with-lists
```

Output: `examples/output/13-order-form-with-lists.xlsx`

## What it shows

- **Drop-down list.** `ObjectColumn.List` sets the allowed values of a column. `ListLastRow` limits the list to the data rows, so the list does not cover other rows.
- **Links.** `xlsx.Link(url).WithText(...)` writes a link in a cell.
- **A total on its own sheet.** The filter range always ends at the last row of a sheet. The program writes the total to the sheet `Total`, so the filter and the list cover only the data rows. `xlsx.Formula("SUM(Orders!D2:D6)")` writes a formula. `WithResult` stores the value, so a reader that does not calculate still shows the total.
- **Frozen header and filter.** `FreezeRows: 1` keeps the header in view. `AutoFilter: true` adds filter buttons.
- **Row numbers.** `writer.RowCount()` gives the last data row. The program uses it for the `SUM` range.

## Check

The files in `expected/` hold the stdout and the cell values of the output file. They also hold the list, the filter and the frozen row.

```sh
go test ./examples/
```

Next: [14-split-across-sheets](../14-split-across-sheets/README.md)
