# Changelog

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
