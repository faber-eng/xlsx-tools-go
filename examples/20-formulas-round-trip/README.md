# 20: Formulas round trip

This example reads a quote template with formulas, changes the inputs and writes a new file. It also removes formulas that are not on an allowlist from a file from a supplier.

```sh
go run ./examples/20-formulas-round-trip
```

Input files: `template.xlsx` (a quote with formulas) and `untrusted.xlsx` (a file with 7 formulas to block and 2 safe formulas).

Output: `examples/output/20-quote.xlsx` and `examples/output/20-untrusted-copy.xlsx`

## What it shows

- **Read formulas.** `ReadOptions{Formulas: true}` gives a formula cell as `FormulaValue`. It has the `Formula` text, the `Result` and the `Array` range.
- **Write formulas.** `xlsx.Formula(text).WithResult(value).WithArray(range)` writes the formula back. The program sets new results, because the library does not calculate.
- **Array formulas.** The cell `E2` has an array formula for `E2:E4`. The program keeps the range.
- **Allowlist.** The program keeps a formula only if each function name is `SUM`, `AVERAGE`, `MIN`, `MAX`, `COUNT`, `COUNTA`, `ROUND`, `IF`, `AND`, `OR`, `NOT` or `ABS`. It also blocks a formula with `|`, `[` or `\`, and a formula with a `!` reference to a sheet other than `Quote`, the sheet the program writes. It replaces each blocked formula with its stored result. The blocked cases in `untrusted.xlsx` are `WEBSERVICE`, `HYPERLINK`, an old external link, a DDE call, `IMAGE`, a network share path and a link to another file.
- **Safe formulas stay.** `COUNTA` and `IF` formulas in `untrusted.xlsx` stay formulas.
- **Rows and columns.** The program puts each row at its row number, so an empty row does not move the references. It converts column numbers to names after `Z`.
- **Limits.** `WithMaxSourceBytes`, `WithMaxUncompressedBytes` and `WithMaxCells` stop a large file from a supplier.
- **First sheet only.** The program copies only the first sheet of each input file.

This is an example of an allowlist. It is not a complete defence. Do not use it as the only protection for a file from an unknown source.

To export untrusted data to CSV, use the formula-escaping option of the library. `CSVWriterOptions` escapes formulas unless you set `NoEscapeFormulas`. `XlsxToCSVOptions` escapes formulas only when `EscapeFormulas` is `true`.

Excel calculates the formulas again when a person opens the file. The stored results are for programs that do not calculate.

## Check

The files in `expected/` hold the stdout and the cell values of both output files. The formulas show with their results.

```sh
go test ./examples/
```

Next: [21-workbook-to-json](../21-workbook-to-json/README.md)
