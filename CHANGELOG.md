# Changelog

## 0.5.0 (not released)

This version has the same functions as `@faber-eng/xlsx-tools` 0.14.0. The output of files without the new functions is the same as before.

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
- An empty first call of `WriteObjects` without columns does not fix the columns. The npm package 0.14.0 fixes empty columns for the rest of the sheet. This is a bug.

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
