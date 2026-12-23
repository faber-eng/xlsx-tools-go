# 26: Fill a template

This example fills an invoice template. The template has single values in the header and a row of line items. It has a total row under the lines and a grand total above the lines. The program writes the lines. The library moves the total row down. It keeps all formulas correct.

```sh
go run ./examples/26-fill-template
```

Input file: `template.xlsx`. In your project, you make the template in Excel. See "Make your own template in Excel" in the README of the repository.

Output: `examples/output/26-invoice.xlsx`

## The template

| Row | Cells |
|---|---|
| 1 | `Invoice` |
| 2 to 4 | `Customer`, `Invoice number` and `Date` with `{{customer}}`, `{{number}}` and `{{date}}` next to them |
| 5 | `Grand total` and the formula `=SUM(D8:D8)` |
| 7 | The header: `Item`, `Quantity`, `Unit price`, `Line total`, `Share` |
| 8 | The row of the area: `{{item}}`, `{{quantity}}`, `{{price}}`, `=B8*C8` and `=D8/$D$9` |
| 9 | `Total`, `=SUM(B8:B8)` and `=SUM(D8:D8)` |

## What it shows

- **Open once, fill many times.** `xlsx.OpenTemplate` reads and checks the template. `template.CreateFile` makes one output file. One template can make many files.
- **Single values.** `TemplateWriterOptions.Values` gives the text of `{{customer}}` and `{{number}}`. It gives a `time.Time` for `{{date}}`. A `{{key}}` cell whose key is in `Values` is a single value, not part of the area.
- **The area.** The other `{{key}}` cells are in one row. This row is the area. `WriteObjects` maps each key to its column. The row is the style of each new line, and the formulas in it repeat for each line.
- **Rows below move.** The total row was row 9. With 23 lines it is row 31. `=SUM(B8:B8)` becomes `=SUM(B8:B30)`.
- **A total above the lines.** The grand total in row 5 is above the area. The library writes it before it knows how many lines you write. It writes a hidden name, `_fill_1`, and defines the name after the last line: `'Invoice'!$D$8:$D$30`. The formula bar shows `=SUM(_fill_1)`. The same is true for `=D8/$D$9` in the area row. This formula becomes `=D8/_fill_2` in the first line, `=D9/_fill_2` in the next line, and so on. `_fill_2` is `'Invoice'!$D$31`.
- **Pages.** The program reads the lines in pages of 10, as an application reads rows from a database. Only one page is in memory at a time.
- **A clean stop.** Call `Abort` when your own code fails. When a call of the writer fails, the writer aborts itself. In both cases, an old output file does not change.

## Rules

- A cell must hold only the marker, for example `{{customer}}`. A cell with `Customer: {{customer}}` is not a marker.
- A formula in the area row must use an absolute reference (`$D$9`) for a cell below the area. A relative reference such as `D9` fails with `TemplateUnsupportedFeature`.
- The library does not write the results of the formulas. Excel and LibreOffice calculate them when a person opens the file. Excel then asks to save the file when the person closes it.

## Check

The files in `expected/` hold the stdout, the cell values and formulas of the output, and its hidden names (`definedNames`).

```sh
go test ./examples/
```

Previous: [25-command-line-job](../25-command-line-job/README.md)
