# Abort closes the output with the cause

**Date:** 2026-12-13 · **Version:** 0.2.0

**Decision:** `Abort(cause)` calls `CloseWithError(cause)` on the output when the output has this method. Without a cause, it uses `ErrExportStopped`. The writer does not close an output that does not have this method.

**Why:** The npm package 0.9.0 destroys a `Writable` output with the error. The same thing in Go is `CloseWithError` on an `*io.PipeWriter`. An upload to R2 or S3 reads from the pipe. If the pipe stays open, the reader waits. If the pipe closes without an error, the upload keeps a partial file. A plain `io.Writer` has no way to carry an error, so the caller stays responsible for it.

**Impact:** Do not call `Close` or `CloseWithError` on the pipe after `Abort`. `WithColumnWidths` copies the widths when the caller calls it, so a later change to the slice does not change the sheet. See `workbook.go`, `writer.go`, `columnwidths_test.go`.
