# 20: Formulas round trip

This example reads a quote template with formulas, changes the inputs and writes a new file. It also removes risky formulas from a file from a supplier.

```sh
go run ./examples/20-formulas-round-trip
```

Input files: `template.xlsx` (a quote with formulas) and `untrusted.xlsx` (a file with 3 risky formulas).

Output: `examples/output/20-quote.xlsx` and `examples/output/20-untrusted-copy.xlsx`

## What it shows

- **Read formulas.** `ReadOptions{Formulas: true}` gives a formula cell as `FormulaValue`. It has the `Formula` text, the `Result` and the `Array` range.
- **Write formulas.** `xlsx.Formula(text).WithResult(value).WithArray(range)` writes the formula back. The program sets new results, because the library does not calculate.
- **Array formulas.** The cell `E2` has an array formula for `E2:E4`. The program keeps the range.
- **Risky formulas.** The program finds `WEBSERVICE`, `HYPERLINK` and external references. It replaces each one with its stored result.
- **Safe formulas stay.** `COUNTA(A2:A4)` stays a formula.

Excel calculates the formulas again when a person opens the file. The stored results are for programs that do not calculate.

## Check

The files in `expected/` hold the stdout and the cell values of both output files. The formulas show with their results.

```sh
go test ./examples/
```

Next: [21-workbook-to-json](../21-workbook-to-json/README.md)
