# 19: List sheets

This example opens a workbook, lists its sheets and reads one sheet by name and one sheet by index.

```sh
go run ./examples/19-list-sheets
```

Input file: `workbook.xlsx`. It has 3 sheets: `Orders`, `Customers` and `Archive`. The sheet `Archive` is hidden.

The program makes no output file.

## What it shows

- **Open once.** `xlsx.OpenWorkbook` reads the sheet list. It does not read the rows.
- **The sheet list.** `workbook.Sheets()` gives the index, the name, the state and the type of each sheet. The state is `visible`, `hidden` or `veryHidden`.
- **Select a sheet.** `xlsx.SheetByName` and `xlsx.SheetByIndex` set `ReadOptions.Sheet`.
- **Hidden sheets.** You can read a hidden sheet. Check the state first if you want to skip it.
- **Reuse.** `workbook.Rows` can read more than one sheet from the same open workbook.

## Check

The file in `expected/` holds the stdout.

```sh
go test ./examples/
```

Next: [20-formulas-round-trip](../20-formulas-round-trip/README.md)
