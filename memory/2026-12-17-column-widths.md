# Column width rules, AutoWidth and MaxColumnWidth

**Date:** 2026-12-17 · **Version:** 0.14.0 · **Source:** npm 0.24.0 (`src/column-width.ts`, commit bc64384 for the parse bounds)

**Context:** The npm package changed how it calculates the width of a column. Each change fixes a width that was wrong. The Go writer must write the same bytes, so it uses the same rules.

**Decision:**
- A character with East Asian Width W or F counts 2 (Unicode 16.0, 122 ranges in `eastasianwidth.go`, the same table as npm). A surrogate pair is one character. A character below U+1100 counts 1 with no table lookup.
- A text counts its longest line. A number counts the text that its number format shows. A number without a format counts at most 11 characters. A format of more than 255 UTF-16 units counts as General. A font size other than 11 counts `ceil(length * fontSize / 11)`. A cell that has a `Colspan` of 2 or more does not count (`gridCell.spanned`). A rowspan alone still counts.
- The format parser works on UTF-16 units, as the npm parser does. A character outside the BMP in a format, outside quotes, counts 2. The parser stops at the end of the format and has no recursion. The parse of each format is cached for one sheet start, with at most 1,024 formats. The cache is not global, because the rules forbid package variables that change.
- `AutoWidth` has three values, as `TextWrap` has: `AutoWidthDefault`, `AutoWidthOn` and `AutoWidthOff`. A plain `bool` cannot hold the npm rule "without a value, a sheet with fixed widths calculates nothing". `AutoWidthOff` writes `<sheetData>` at once and holds back no rows. `AutoWidthOn` with fixed widths writes the fixed widths and calculates the other columns. `MaxColumnWidth` is a number from 1 to 255. 0 means 50. A value below 10 also sets the minimum width. The check uses `!(width >= 1 && width <= 255)`, so a NaN is an error.
- `Options`, `WithAutoWidth` and `WithMaxColumnWidth` set the options. `AddSheet` falls back to the options of the writer for the first sheet only, as npm does. A sheet that `SheetOverflow` adds keeps both options.
- The command has `--no-auto-width` and `--max-column-width <n>`. The value must match `digits` or `digits.digits`, as in npm.

**Where the Go code differs from npm:**
- JavaScript `toFixed` rounds a tie up, and `strconv` rounds it to even. Only 0.5 with no decimals gives a different digit count (JavaScript gives 1, `strconv` gives 0). `formattedNumberLength` has one line for this case. A test corpus of 17,374 numbers from npm found it.
- npm `convert` ignores `autoWidth` and `maxColumnWidth` at run time, although its README lists them. The Go `Convert` takes `Options`, so it uses them. No conformance case can compare this.

**Memory and CPU:** The width code runs only for the sampled rows (1,000 rows, 131,072 cells and 1,048,576 characters at most, as before). It makes no allocation for each cell. The writer after the sample has one new store (`cell.spanned`) in the padding of `gridCell`, which stays 256 bytes. `TestSpannedFlagDoesNotChangeTheCellSize` guards the size. CPU time for 1,000,000 rows of 5 columns at `GOMAXPROCS=1` did not change.

**Tests:** `conformance/width-cases.mjs` makes 51 cases (npm output, byte for byte). `conformance/width-corpus.mjs` loads the npm rules from `../xlsx-tools/src/column-width.ts` and writes `testdata/conformance/width-corpus.json` (4,000 texts and 17,374 numbers). `TestWidthRulesMatchNpm` compares each entry. The generator needs the npm checkout next to this repository.
