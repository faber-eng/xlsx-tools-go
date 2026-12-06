# Performance design

**Date:** 2026-12-06 · **Milestone:** 0.1.0

**Decision:** The hot path reuses its buffers, and a second goroutine compresses the sheet.

- The HTML parser keeps one set of attribute fields, one text buffer and one cell slice. It does not make a map for each tag.
- The `Row` that the parser sends is valid only during the call. `collectHTMLRows` copies the cells, because it keeps the rows.
- The table layout reuses one row of grid cells. The workbook copies the row only while it holds the first rows for the column widths.
- `asyncWriter` sends full 64 KB buffers to a goroutine that writes the zip entry. Three buffers go around between the two goroutines.
- Hand-written scanners read ISO dates and plain numbers. A test compares them with the old regular expressions.
- The workbook keeps the last style of each column, because most cells in a column have the same style.

**Why:** Performance comes first. Before these changes, 1,000,000 rows took 17 s. After them, they take 5 to 7 s with a peak of 15 MB. The npm package takes 15 s and 352 MB.

**Impact:** Do not keep a reference to a `Row` or a cell slice after the call that received it. Do not write to the zip archive while a sheet stream is open: `closeSheet` waits for the goroutine first. Run `go test -race` after each change to `asyncwriter.go` or `workbook.go`.
