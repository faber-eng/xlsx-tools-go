# The CSV writer

**Date:** 2026-12-18 · **Version:** 0.16.0

**Context:** The npm package 0.26.0 has `createCsvWriter`. The Go library had only `XlsxToCSV`, so a Go program could not write its own rows as CSV with flat memory.

**Decisions:**
- `NewCSVWriter(io.Writer, CSVWriterOptions)` and `CreateCSVFile(path, options)` use the same field writer (`csvFieldWriter.writeRow`) and the same 64 KiB `textOutput` as `XlsxToCSV`. We do not keep a second formatter. The text of a value cannot drift from `XlsxToCSV`.
- The defaults that are true in npm (`bom`, `escapeFormulas`) are `NoBOM` and `NoEscapeFormulas` in Go, as `NoHeader` and `NoTypes`. The zero value of the options struct gives the npm defaults. `XlsxToCSVOptions` keeps its own `BOM` and `EscapeFormulas`, which are off by default, because it is older and changing it would break callers.
- The line end is `EOL`, as in `XlsxToCSVOptions`, not `LineEnding`. Both CSV options share `checkCSVFormat`, so the messages and the rules are the same.
- The writer checks `len(values)` against 16,384 before it reads a value. A row that is too long causes `ConvertTooManyFields` with the row number in `Record`, and the writer stops.
- The writer stops on each error, as the npm writer does, and calls `Abort`. For a file, `Abort` closes and removes it. For an output with `CloseWithError`, it passes the cause. A `nil` cause becomes `ErrExportStopped`, because `CloseWithError(nil)` on a pipe would give the reader a clean end of file.
- `Abort` after a successful `Close` does nothing and returns `nil`. This is the 0.26.0 fix of the npm package: a `defer Abort` must not remove a complete file.
- `textOutput` counts the bytes that the destination accepts (`written`). `CSVSummary.Bytes` uses it and includes the byte order mark.
- Conformance: `conformance/csv-writer.mjs` writes `testdata/csvwriter/<case>/case.json` and `expected.csv` with the npm package. The package.json of `conformance` stays at 0.25.0, because the other generators must not change their files. The generator takes the package from `XLSX_TOOLS_PACKAGE` (the `dist/index.js` of an npm checkout) until the pin moves to 0.26.0 or later.

**Impact:**
- Do not add a second CSV formatter. Change `csvFieldWriter` and run `TestConvertConformance` and `TestCSVWriterConformance`.
- A new option with an on-by-default meaning uses a `No` field.
