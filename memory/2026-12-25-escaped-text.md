# Text of the form `_xHHHH_`

Date: 2026-12-25. Version 0.21.1. It is the port of the fix of npm 0.34.1.

In an `.xlsx` file, Excel reads `_x`, 4 hex digits (upper or lower case) and `_` as one character. `_X`, 3 digits and 5 digits are plain text. Excel does not open a file with a plain `_x0000_`. The writer puts `_x005F_` in the place of each underscore that starts such a form. It does this after it removes the characters that XML cannot hold, because the removal can make a form. It cuts a cell text at 32,767 units before the escape.

| Place | The writer |
|---|---|
| Cell text, text result of a formula, text in quotes in a formula | Escapes |
| `<formula1>` of a data validation | Escapes |
| Sheet name, also in defined names | Escapes |
| Number format code, also of a chart, and series name of a chart | Escapes |
| Title and axis title of a chart, alternative text, formula of a chart | No escape |
| Text and formulas that a template already has | Stays as it is |

The npm note has the Excel behaviour of each place, also of the places that Go does not have. A later port of conditional formats (the formulas and the `val` of a `cfvo`), sheet protection or passwords must use `appendExcelText` where Excel decodes.

- **Sheet names of a template.** `templateSheetPlan.name` is the text of `workbook.xml`, which the cell formulas use. `shownName` is the text of Excel. A chart formula has the text of Excel, so the fill escapes it before it compares the names.
- **One scan of the output.** `appendExcelText` looks for `_` and then `x` in the bytes that it wrote. A check of the input is not sufficient, because the removal of a character can make a form. A flag in the escape loop made long texts approximately 40% slower in a benchmark.
- **The runs of a template cell go into one buffer.** A `+=` for each run copied the whole text each time, so a cell with very many runs was slow to open. This was also in 0.20.2.
- **One difference from npm.** A surrogate pair in 2 runs of a rich text gives 2 replacement characters. npm gives one character. The writer never makes such a file.

`conformance/escaped-text.mjs` prints the SHA-256 of the escaped texts of npm for 20,000 random texts. `escaped_text_test.go` has the same generator and that value. Run `TestWriteExcelTextFixtures` with `XLSX_TEXT_FIXTURES=<folder>` and then `conformance/excel/check-escaped.ps1` after a change of an escape.
