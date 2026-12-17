# The writer makes no garbage for each row

**Date:** 2026-12-17 · **Version:** after 0.14.0

**Context:** The bench on bonnie showed about 1.7 GB of garbage and about 440 garbage collections for 1,000,000 rows of 5 columns. The collector then used the second core. At 2 CPUs the library used 11.3 s of CPU time, and excelize used 6.9 s.

**Measured (this PC, Go 1.27.4, `GOMAXPROCS=1`, memory profile with rate 1):**
- `WriteRows` with rows that the caller built before the timer: 1,297 allocations and 3 MB for 1,000,000 rows. That is 0.0013 allocations and 3 bytes for each row. The sites are the compressor set-up, the buffers of the compression goroutine and one clone of the grid for each sheet.
- `AllocsPerRun` on a writer after warm-up: 0 allocations for each batch of 1,000 rows.
- The garbage in the bench is in `bench/compare`. A `Cell` has 372 bytes. A new `[]Cell` of 5 cells makes 1,860 bytes for each row, and three `fmt.Sprintf` calls make the rest. 376 garbage collections for 1,000,000 rows.
- The same bench with the 1,000 rows and their cells made one time, and only the values set again: 16 garbage collections. CPU time (median of 5, user and system): 1 CPU 3.58 s then 2.80 s. 2 CPUs 3.62 s then 2.64 s.

**Decision:**
- The library code needs no change. The `Cell` type is public, so its size does not change without a change of the API.
- A test (`TestWriteRowsAllocationsPerRow`) fails when the writer makes more than 0.01 allocations for each row. `BenchmarkWriteRows` prints the bytes and the allocations.
- Users who write many rows must reuse their `[]Cell` slices between batches. A test with reused rows gives the same file (same SHA-256) as a test with new rows. Do not reuse a `List` slice that you share between cells.
- `bench/compare` stays as it is. It shows the code that most users write. A reuse variant shows the limit of the library.
- The HTML path (`WriteChunk`) makes about 260 bytes and 22 allocations for each row. About half of it is in `golang.org/x/net/html` (`TagName` and `TagAttr` copy their result). Do not work on this path before a benchmark shows a need.

**Async against sync (this PC, 1,000,000 rows, median of 5, wall and CPU time):**

| Rows of the caller | CPUs | Async wall / CPU | Sync wall / CPU |
|---|---|---|---|
| new for each row (bench) | 1 | 3.65 s / 3.58 s | 3.58 s / 3.53 s |
| new for each row (bench) | 2 | 2.23 s / 3.62 s | 3.42 s / 3.69 s |
| reused | 1 | 2.82 s / 2.73 s | 2.73 s / 2.69 s |
| reused | 2 | 1.66 s / 2.77 s | 2.69 s / 2.67 s |

At 2 CPUs the async writer gives 35% to 38% less wall time for 2% less to 4% more CPU time. The rule says to remove it when it gives under 10% wall time for more than 6% CPU time. The rule does not apply here, so the goroutine stays. The spread of the 5 runs is about 5% to 8%. The bonnie run decides: that box is a KVM guest, and the 0.14.0 run there showed no wall gain.

**Impact:** The files are the same bytes. Do not add a copy of `Cell` or a new allocation to `writeRow`: the test shows it.
