# Sheet layout options

**Date:** 2026-12-13 · **Version:** 0.3.0

**Decision:** `Style.Wrap` is a `TextWrap` with three values: `WrapDefault`, `WrapOn` and `WrapOff`. A `bool` has only two values, and the CSS of a cell must be able to turn wrap on in a column with `WrapOff`. `Column.Width` `0` means "no width", because a width of `0` is not valid in Excel. The `With...` options for `AddSheet` keep a flag for `FreezeRows` and `AutoFilter`, so that `WithAutoFilter(false)` can turn off the value of `Options`.

**Why:** The npm package uses `undefined` for these cases. Go has zero values, so the library needs a third value or a flag.

**Impact:** For a cell in a column with `Wrap` or `VerticalAlign`, the writer registers the style of the cell before the changed style. The npm package does the same, and the order of the styles in `styles.xml` must be the same. The conformance test of this feature found a bug in npm 0.10.0. npm 0.10.1 has the fix. See `workbook.go`, `styles.go`, `layout_test.go`.
