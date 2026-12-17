# The writer is synchronous by default

**Date:** 2026-12-18 · **Version:** 0.15.0

**Context:** The bench on bonnie (1,000,000 rows, 5 columns, 2 CPUs) measured the writer with a second goroutine for the compression (`asyncwriter.go`). It compared that with the same code at `GOMAXPROCS=1`. The second goroutine used 31% more CPU time when the caller reused its rows, and 58% more when the caller built new rows. It saved wall time only with reused rows (3.88 s against 4.33 s). With new rows it was slower: 5.91 s against 5.66 s.

**Decision (user, 2026-12-18):**
- `WriteRows` and all other write calls do their work in the goroutine of the caller. The writer starts no goroutine.
- `Options.Async` (`false` by default) turns the compression goroutine on. The conversions pass `Writer Options` through, so `Writer.Async` works there too. They use the sync default.
- Reason: the project rule is resource efficiency. CPU time and memory count together, and we judge at 1 CPU. A second core must not hide CPU cost.

**How it works:** `sheetSink` is the small interface between the workbook and the zip entry (`send`, `hasFailed`, `finish`). `asyncWriter` sends full buffers over a channel to a goroutine. `syncWriter` writes the buffer to the entry in the call of the caller and returns it empty. It keeps the first error, and it writes nothing after an error. `finish` returns that error. Both paths cut the sheet at the same places, so the files have the same bytes. `TestSyncAndAsyncWritersGiveTheSameBytes` compares SHA-256 for 8 workloads.

**Tests:** goroutine counts after `Close`, `Abort` and an output error on both paths. Heap and allocations on both paths (`TestWriterHeapStaysFlatOnBothWriters`, `TestWriteRowsAllocationsPerRowOnBothWriters`). `TestAbortDoesNotWaitForABlockedOutput` uses `Async: true`: with the sync writer, a blocked `Write` blocks `WriteRows` in the caller, and `Abort` runs from the same goroutine in normal code.

**How to apply:** Do not make `Async` the default again without a new measurement at 1 CPU. Branding claims about CPU time are only for the reuse pattern, never for code that builds new rows for each row. Replace the table in the README with the bonnie numbers of the sync writer.
