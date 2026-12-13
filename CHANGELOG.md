# Changelog

## 0.6.0 (2026-12-14)

This version has the same functions as `@faber-eng/xlsx-tools` 0.15.1. The writer does not change.

### Added

- A streaming `.xlsx` reader. `ReadRows(path, options)` gives one row at a time. `ReadObjects(path, options)` uses a header row for the keys. `OpenWorkbook`, `OpenWorkbookReader` and `OpenWorkbookStream` give a `*Workbook` with `Sheets`, `Rows`, `Objects` and `Close`. The functions return `iter.Seq2`, so you use them with `for range`.
- `OpenWorkbookStream` copies an `io.Reader` to a temporary file and removes the file on `Close`, and when the open fails.
- Cell values with the existing `Value` type: text, number, true/false, error text and the saved result of a formula. A number with a date format becomes a `time.Time`. The 1900 and 1904 date systems work. `Value` has the new methods `Kind`, `IsEmpty`, `AsText`, `AsNumber`, `AsBool` and `AsTime`, and the exported kinds `ValueEmpty`, `ValueText`, `ValueNumber`, `ValueBoolean` and `ValueDate`.
- `ReadError` with a `Code` that has the same text as the npm codes. Use `errors.As`.
- Options `Sheet`, `SerialDates`, `Location`, `BlankRows`, `MaxSharedStringBytes` and `HeaderRow`.
- Hard limits for everything that stays in memory. The limits are:
  - Shared strings: 256 MiB (option).
  - Cell styles: 1,000,000.
  - Sheets: 4,096.
  - Zip entries: 20,000.
  - A row: 16,384 cells and 64 MiB of text.

  A token has 1,048,576 bytes at most. See the README.
- The reader checks the CRC-32 of each zip entry that it reads to the end, also the rest of a sheet after the sheet data.
- `TestReaderConformance` reads 70 files with the npm package 0.15.1 and with this library. The files are 8 npm fixtures, 36 files of the writer cases and 26 bad files. The rows and the error codes must be the same.
- Tests for each limit, a bad zip file, a wrong CRC-32, a DOCTYPE, a stream source and an early `break` without an open file. A memory test reads 200,000 rows and checks that the heap does not grow.
- `bench/read` and `BenchmarkRead100k`.

### Changed

- The unexported value kinds are now exported: `ValueEmpty`, `ValueText`, `ValueNumber`, `ValueBoolean` and `ValueDate`. Code outside the package did not use the unexported names.
- The limit `MaxSharedStringBytes` counts the UTF-8 bytes of the text and 6 bytes for each string. The npm package counts 2 bytes for each UTF-16 unit. The default is the same: 268,435,456.
- A row holds 64 MiB of text at most. The npm package 0.15.1 has the same limit, but it counts 33,554,432 characters, not bytes.
## 0.5.0 (2026-12-14)

This version has the same functions as `@faber-eng/xlsx-tools` 0.14.2. The output of files without the new functions is the same as before.

### Added

- Formulas. Use `Cell.Formula` or `data-formula` in HTML. The cell value is the saved result. The workbook asks Excel to calculate on load, only when a formula or a link exists.
- Links. Use `Cell.Link`, or the `href` of the first `<a>` in an HTML cell. The writer makes a `HYPERLINK` formula, so it keeps no link in memory. The cell is blue and underlined.
- Dropdown lists. Use `Cell.List` or `data-list` on a header cell.
- `WriteObjects`, `WriteObjectSeq` and `ObjectColumn`.
- `Formula(text)` with `WithResult`, and `Link(url)` with `WithText`. Only these make formula cells and link cells in `WriteObjects`. A plain map with the key `formula` becomes JSON text.
- `Style.Underline` with `UnderlineOn` and `UnderlineOff`, and `text-decoration` in CSS.
- Limits with errors: a formula has 8,192 characters at most, a link 255 and a dropdown list 255. A dropdown list item cannot contain a comma. A cell cannot have a formula and a link.
- Merged cells use 12 bytes each, and a sheet has at most 1,048,576. More merged cells cause an error.
- Nine conformance cases for these functions.

### Changed

- `WriteObjects` without columns uses the keys of the first object in alphabetical order, because a Go map has no order.
- An empty first call of `WriteObjects` without columns does not fix the columns. The next call with objects sets the columns, as in npm 0.14.2.

## 0.4.0 (2026-12-13)

This version has the same functions as `@faber-eng/xlsx-tools` 0.11.0. It makes the memory use safe for bad input.

### Added

- `TestAbortDoesNotWaitForABlockedOutput` and other tests in `memory_safety_test.go` check each fix.
- Two conformance cases, `colspan-past-last-column` and `long-html-cell-text`.

### Fixed

- A very large `colspan`, for example `colspan="1000000000"`, used all memory. Now the cell stops at the last Excel column, 16,384.
- The HTML reader kept all text of a cell until the writer cut it to 32,767 characters. Now the reader keeps only 32,767 characters.
- `Abort` did not return when the output was a pipe that nobody reads. It waited for the compression goroutine, and this goroutine waited for the pipe. Now `Abort` closes the output with the cause first.

### Changed

- **A cell after column 16,384 causes an error.** Before, the writer wrote a file that Excel cannot open.
- **More than 65,490 different cell styles cause an error.** Before, memory grew with each style, and Excel could not open the file.
- **A number format with more than 255 characters causes an error.**
- **`Abort` returns only the error of the output close, when the output has `CloseWithError`.** Before, it could also return the write error that the close caused.
  What to do: nothing, unless your export makes a new color or format for each row. Then use a small set of colors.

## 0.3.0 (2026-12-13)

This version has the same functions as `@faber-eng/xlsx-tools` 0.10.1. Without the new options, the output is the same as before.

### Added

- `Options.FreezeRows` and `WithFreezeRows` keep the top rows on the screen.
- `Options.AutoFilter` and `WithAutoFilter` add filter buttons to the last header row, with the `_xlnm._FilterDatabase` name.
- `Options.Columns`, `WithColumns` and the `Column` type set `Width`, `Wrap` and `VerticalAlign` for each column.
- `Options.MaxRowHeight` and `WithMaxRowHeight` set the maximum row height.
- `Style.Wrap`, `Style.VerticalAlign`, and the CSS properties `white-space` and `vertical-align`.

### Changed

- **With `ColumnWidths` or `Columns`, the row height comes from the width of each column.** Before, the writer counted 30 characters for each line in all columns.
  What to do: nothing, unless you use `ColumnWidths` and want the old heights. Set `MaxRowHeight` to stop very high rows.

## 0.2.0 (2026-12-13)

This version has the same functions as `@faber-eng/xlsx-tools` 0.9.0. You do not have to change your code.

### Added

- `Options.ColumnWidths` and `WithColumnWidths` set the width of each column, in characters, from column A. With fixed widths, the writer does not hold back the first rows.
- `ErrExportStopped` is the error that the reader of a pipe gets when you call `Abort(nil)`.

### Changed

- **`Abort(cause)` calls `CloseWithError(cause)` on the output, if the output has this method.** An `*io.PipeWriter` is an example. Before, the reader of the pipe waited for more data. Now the reader gets the error, so an upload does not keep a partial file.
  What to do: nothing. Do not call `CloseWithError` on the pipe again after `Abort`.

## 0.1.0 (2026-12-06)

The first version. It has the same functions as `@faber-eng/xlsx-tools` 0.8.0.

- `NewWriter` and `CreateFile` write a large export row by row with low memory.
- `WriteHeader`, `WriteChunk` and `WriteHTML` read HTML rows. `WriteRows` and `WriteSeq` take `Row` values without HTML.
- `AddSheet` adds sheets in any tab order.
- `data-type`, `data-format` and `data-value` make number, date and true/false cells.
- `Convert` converts all tables in an HTML string.
- `ErrSheetRowLimit` and `SheetRowLimitError` stop an export that is too large for one sheet.
- 1,000,000 rows take 5 to 7 seconds with a peak memory of 15 MB.
