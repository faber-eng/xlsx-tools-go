# Memory safety: fail at the Excel limits

**Date:** 2026-12-13 · **Version:** 0.4.0

**Decision:** Some input is past an Excel limit. It makes memory grow, or it makes a file that Excel cannot open. For this input, the writer stops with an error. This applies to cells after column 16,384, more than 65,490 cell styles and number formats of more than 255 characters. A `colspan` that goes past the last column stops at the last column. The HTML reader keeps at most 32,767 UTF-16 units of cell text. `Abort` closes the output with the cause before it waits for the compression goroutine.

**Why:** One `colspan` attribute made the layout allocate one slot for each column. `colspan="3000000"` used 2.3 GB. Each different style stays in memory until the end. If the pipe reader stops, the compression goroutine waits in `Write`. `Abort` waited for this goroutine. The npm package 0.11.0 has the same fixes for the first three problems.

**Not applicable:** The npm package 0.11.0 also runs calls in order and waits for the output after 256 rows. It removes listeners. It copies no HTML chunk to find the first table tag. In Go, `Write` blocks, so the writer cannot run ahead of the output. The HTML tokenizer reads a stream and has no copy to avoid. The writer has no listeners. Use one writer from one goroutine, as before.

**Impact:**
- The style cache `indexByStyle` clears itself at 4 × 65,490 keys. Different CSS text for the same style makes new keys, but not new styles.
- When the output has `CloseWithError`, `Abort` returns only the error of this call. The write error that the close causes is not an error of the caller.
- Go does not cut a surrogate pair at the text limit. The npm package can cut it.
- See `layout.go`, `styles.go`, `htmlrows.go`, `workbook.go` and `memory_safety_test.go`.
