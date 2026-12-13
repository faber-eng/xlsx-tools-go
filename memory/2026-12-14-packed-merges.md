# Packed merged cells with a limit

**Date:** 2026-12-14 · **Version:** 0.5.0

**Decision:** The writer keeps the merged cells of a sheet in one `[]uint32`, with 3 values for each merge. The values are the first row, the last row, and the first and last column in one value (14 bits each). It writes the text `A1:B2` only at the end of the sheet. A sheet has at most 1,048,576 merged cells. One more causes an error.

**Why:** A struct of four `int` values uses 32 bytes. Many merged cells made memory grow with the rows. Packed values use 12 bytes each, so the limit costs 12.6 MB at most. The npm package has the same limit and the same error text.

**Impact:** The XML does not change. `addMerge` returns an error, and `layout.finish` returns it. See `mergelist.go` and `mergelist_test.go`.
