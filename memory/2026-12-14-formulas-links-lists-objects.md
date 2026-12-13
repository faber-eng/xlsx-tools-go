# Formulas, links, dropdown lists and objects

**Date:** 2026-12-14 · **Version:** 0.5.0

**Decision:** The Go library writes the same XML as the npm package 0.14.2 for formulas, links, dropdown lists and underline. A link is a `HYPERLINK` formula in its own cell. A dropdown list is a data validation, one for each column, at the end of the sheet. `fullCalcOnLoad` is in the workbook only when a cell has a formula. `Style.Underline` has three values, like `TextWrap`, because `text-decoration: none` on a link cell must keep the link without an underline.

**Why:** A `<hyperlinks>` element must come after the rows. It would keep all links until the end of the sheet. A formula is part of its row, so memory stays flat. The cost is the 255-character limit of `HYPERLINK`.

**Objects:** `WriteObjects` takes `map[string]any`. A formula or a link comes only from `Formula()` and `Link()`. A text, a map with the key `formula`, or a slice never makes a formula. This stops formula injection from data of users. `Cell.Formula` and `Cell.Link` are explicit fields of the caller, and HTML attributes come from the author of the HTML. Escape data of users with `Escape`.

**Differences from npm:**
- The columns of an object without `Columns` are the sorted keys of the first object, because a Go map has no order.
- An integer past 2^53 becomes text. npm does the same for a `bigint`.
- Maps and slices become JSON text without HTML escaping. Go can write ` ` where JavaScript does not.
- An empty first call without columns does not fix the columns. npm fixes them as empty.

**Impact:**
- Kept until the end of a sheet: one dropdown list for each column, 255 characters at most.
- The conformance cases use `underline`, `formula`, `link` and `list` on a cell, and `objects` steps. The npm package that made the files is 0.14.x.
- See `features.go`, `objects.go`, `layout.go`, `workbook.go` and `htmlrows.go`.
