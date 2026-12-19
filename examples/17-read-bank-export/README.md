# 17: Read a bank export

Many banks give an export with the name `.xls`, but the file is not a real Excel file. This example reads 3 such files.

```sh
go run ./examples/17-read-bank-export
```

Input files:

| File | What is inside |
|---|---|
| `bank-html.xls` | An HTML table. |
| `bank-spreadsheetml.xls` | A SpreadsheetML 2003 XML file. |
| `bank-tab.xls` | Text with a tab between the cells. |

The program makes no output file.

## What it shows

- **One reader for all.** `xlsx.OpenWorkbook` and `xlsx.ReadRows` find the format from the first bytes. The extension does not matter.
- **The format name.** `workbook.Format()` gives `html`, `spreadsheetml` or `tsv`. A real file gives `xlsx` or `xls`.
- **Types from text.** The reader turns `2026-11-03` into a date and `3200.00` into a number. In the HTML file, `3,200.00` becomes the number 3200.
- **Empty cells.** An empty cell is a value of the kind `ValueEmpty`.
- **Same rows.** All 3 files give the same rows.
- **Reader limits.** Set limits when a person gives you the file. `WithMaxSourceBytes`, `WithMaxUncompressedBytes` and `WithMaxCells` stop a file that is too large.

To keep all cells as text, set `ReadOptions.NoTypes`.

## Check

The file in `expected/` holds the stdout.

```sh
go test ./examples/
```

Next: [18-convert-old-xls](../18-convert-old-xls/README.md)
