# 14: Split across sheets

This example writes 12 orders. One sheet holds 6 rows only. The program starts a new sheet when the sheet is full.

```sh
go run ./examples/14-split-across-sheets
```

Output: `examples/output/14-split-across-sheets.xlsx`

## What it shows

- **A row limit.** `Options.MaxRows` sets the most rows in one sheet. The real Excel limit is 1,048,576 rows. This example uses 6, so the output stays small.
- **Space left.** `writer.RemainingRows()` gives the number of rows that fit in the sheet. The program writes no more than that.
- **A new sheet.** `AddSheet` starts the next sheet. The program writes the header again at the top of each sheet.
- **A better size hint.** `WithExpectedRows` tells the writer how many rows the next sheet gets.
- **The summary.** `Result.Sheets` gives the name and the row count of each sheet.

## Check

The files in `expected/` hold the stdout and the cell values of all 3 sheets.

```sh
go test ./examples/
```

Next: [15-xlsx-to-buffer](../15-xlsx-to-buffer/README.md)
