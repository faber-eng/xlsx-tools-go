# Collect, UTC dates and sheet state

**Date:** 2026-12-17 · **Version:** 0.15.0

**Context:** The npm package 0.25.0 has `toArray({ maxRows })`, a UTC rule for date text with a time zone, and the sheet state in the writer. This version ports them with the npm rules and messages.

**Decisions:**
- There are no `Load...` functions. `Collect[T any](rows iter.Seq2[T, error], maxRows int) ([]T, error)` works on each iterator of the library. It needs no copy: each row has its own `Values` slice. `maxRows` 0 gives 100,000. A negative value or a value above 1,048,576 is a plain error. Past the limit it returns `*ReadError` with `CodeLimit`, and a break in the loop makes `ReadRows` and `ReadObjects` close the file and the temporary files.
- A time zone (`Z`, `z`, `+hh:mm`, `+hhmm`, `-hh:mm`) is valid only after a time. The hours are 0 to 23, the minutes 0 to 59. The clock time is the wall clock minus the offset. `Options.Location` and `time.Local` have no effect on text. The writer keeps text as text when the shifted time is before 1900-03-01 or after 9999-12-31 23:59:59.999. The last Excel date also limits a `time.Time`.
- CSV, JSON, HTML and tab-separated typing accept only an uppercase `Z`, and at most 3 fraction digits (the npm patterns have no `i` flag there). A date column, `t="d"` cells and the writer accept `z` and more fraction digits.
- The readers (`parseISODate`, `odsDate`) give a `time.Time` for the shifted instant, also before 1900. Since 2026-12-28, a text at or after 10000-01-01 stays text. Before, it gave a date in the year 10000. Reasons: the same text must give the same result in each reader, and a year with 5 digits breaks programs that read the CSV output.
- `Options.SheetState` and `WithSheetState` use `SheetState` of the reader. An empty value means "not set", so `SheetVisible` in `AddSheet` wins over a hidden `Options.SheetState`. Without a visible sheet, `Close` returns an error, and the file of `CreateFile` goes away. The `state` attribute exists only for hidden sheets. `bookViews` exists only when the first visible tab is not tab 0.
- The conversions refuse any `Writer.SheetState` (also `SheetVisible`) with `ConvertBadOption`, before they read the input.
- The reuse of row slices is safe. The layout copies each cell into a `gridCell`, and the pictures go to the spool during `WriteRows`. `TestReusedRowSlicesGiveTheSameFileAsNewRowSlices` overwrites the rows after each call.

**Differences from npm (on purpose):**
- JavaScript `Date.UTC` maps the years 0 to 99 to 1900 to 1999. The Go reader keeps the year, so `0050-06-01T00:00:00Z` is in the year 50. This is an old difference. The conformance list of date texts has no such text.

**Conformance:** The generators ran with npm 0.25.0. The only changed expected file is `testdata/convert/csv-types` (the text `2024-01-31T10:30:00Z` is now a date cell). New: 17 writer cases `sheet-state-*`, `testdata/read/files/iso-date-zone-t-d-cells.xlsx`, `ok-html-zone-dates`, `ok-tsv-zone-dates`, `csv-types-zone-dates`, `csv-types-off-zone-dates`, `json-types-*zone*` cases and the conversion errors for the sheet state. Node on Windows ignores the `TZ` variable, so the zone tests of this repository swap `time.Local`.
