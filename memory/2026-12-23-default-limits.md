# Default limits against small files with much output

**Date:** 2026-12-23. **Release:** 0.19.0.

A small file can repeat one long text or make many cell slots. Before this change, all limits were off by default.

## Decisions

- Text of a workbook: 1 GiB, in UTF-8 bytes. Bytes need no scan of each text, and the disk gets bytes. The npm package counts UTF-16 units.
- A row without a cell counts as one slot. A 3 KB SpreadsheetML file can make 20 sheets of 1,048,576 blank rows.
- Cell slots of a workbook, cells of `CSVToXlsx` and `JSONToXlsx`, cells from HTML: 500,000,000.
- Output of a conversion to CSV or JSON: 4 GiB.
- `math.MaxInt64` means no limit. The counters count down from the limit, so no addition can overflow.
- For a struct field, 0 means the default. A Go struct field cannot show that the caller did not set it. For an `OpenOption`, 0 is a limit of 0.
- Tests reach the default path with a low value in an unexported field or option (`withDefaultLimits`, `defaultCells`). There is no package variable that changes.

## HTML cells

`Convert` makes each row as wide as the table. A wide row near the end makes all earlier rows wide. So its check is rows times width, in the measure pass, before it writes. A `Writer` counts row by row. It checks a span before it makes the cells.

Only rows from HTML count. Rows from the caller are already in memory with their size.

## Empty slots

`XlsToXlsx` keeps a run of empty slots as one `gridCell` with `run`. The packed row has its own internal type, `packedRow`. A new field in the public type `Row` breaks unkeyed literals. `CSVToXlsx` and `JSONToXlsx` keep full rows, because their empty cells have borders.
