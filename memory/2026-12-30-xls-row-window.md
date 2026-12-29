# Row window of the .xls reader

A sheet without row blocks keeps its last 1,024 rows in a window, because its cells can come in any order. `slices.Delete` for each row moved the whole window each time.

- `windowStart` is the index of the first row that is still open. Closed rows go away together, 1,024 at once.
- A closed row releases its values at once, so its texts do not stay in memory.
- Each use of `len(h.windowRows)` must subtract `windowStart`. `flushAll` sets it to 0.
- `slices.BinarySearch` gets only the open rows. Its result is relative to `windowStart`.

The npm package has the same change since 0.38.2. A comparison of the old and the new code with 1,500 random sheets gave the same rows and the same errors.

A `Cell` without a `Value` is an empty cell in Go, because the zero `Value` is empty. The npm package has this rule since 0.39.0.
