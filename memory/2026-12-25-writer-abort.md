# Abort of the writers from any goroutine

**Fault:** `Writer.Abort` and `CSVWriter.Abort` changed the state of the writer while another goroutine ran a call. This gave a panic and a data race.

**Decision:** Only `Abort` is safe from another goroutine. Calls from callbacks and iterators work as before, so these two writers have no busy flag and no busy error. `TemplateWriter` keeps its busy flag.

**How one side cleans up:**

- `callCounter` counts the running calls. A cleaner changes the count from 0 to a large negative value with one compare-and-swap, so one cleaner exists at a time.
- `Abort` first records the stop, then tries the compare-and-swap. A call first leaves the count, then reads the stop flag. The atomics of Go have one total order. Thus, when `Abort` sees a count that is not 0, the last call that leaves sees the stop.
- A cleaner reads `done` again after the compare-and-swap. Thus the cleanup after a stop runs one time.
- A call that sees the negative value or a stop returns an error and does not touch the writer.

**Other decisions:**

- After a stop, each later call returns the error with the cause, not only the running call. Else the error of a timeout depends on the moment of the stop.
- A nested call that fails aborts at once, as before. A nested call never does the cleanup of a stop.
- No `recover`. A public call sets its result to `errCallDidNotReturn`. If the deferred `leave` still sees it, a panic is in progress.
- `Abort` uses the raw output of the user. It does not touch a `LazyFile`, which is not safe for two goroutines.
- The image store reads the stop flag before each write to the spool, so a long picture read ends at its next block. The folder goes away when the call ends. A reader that blocks in `Read` keeps the folder until it returns.
- An aborted workbook keeps its sheet record, because `RowCount` can read it.
- The commit point of an output with no file is the end of `Close`, for all three writers.

**Both atomic additions of a call are necessary (2026-12-26)**
- Do not remove one of them to make a benchmark faster. At the start, a call shows that it runs, and then it looks for a stop. At the end, it shows that it does not run, and then it looks for a stop. `Abort` sets the stop, and then it looks for a running call.
- Each side must write first and read after that. Without this order at the start, a call and the clean-up can run at the same time. Without it at the end, each side can leave the clean-up to the other side, and the temporary file stays.
- The defer in each call is necessary for a panic and for `runtime.Goexit`.
- The cost is approximately 15 ns for each call on one PC. The two additions are 9 ns of this. A row with one short text shows the cost most. `WriteRows` pays it one time for each call.
