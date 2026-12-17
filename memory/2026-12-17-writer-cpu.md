# The writer copies a cell one time

**Date:** 2026-12-17 · **Version:** after 0.13.1

**Context:** A benchmark at 1 CPU (1,000,000 rows, 5 columns) showed 14.9 s for this library and 7.3 s for excelize 2.11.1. A profile at `GOMAXPROCS=1` showed that the writer spent its own CPU time on copies. A `Cell` has 372 bytes. The layout copied it, and then copied the `gridCell` (256 bytes) about eight times for each cell.

**Measured (this PC, Go 1.27.4, 1 core, median of 3, user and system time):** base 5.11 s, now 3.92 s. excelize 4.53 s. Two cores: 4.97 s then 3.72 s of CPU time, and 3.01 s then 2.21 s of wall time. The peak working set stays at 22 to 25 MB. The compression stays at 36% to 43% of the profile.

**Decision:**
- `placeCell`, `bodyCell`, `headerCell`, `withFeatures` and `fillGridCell` take pointers. The typed cell is built in its slot of `tableLayout.cells`. The slice of the layout goes to `workbook.writeRow` with no second copy. A sparse row still makes a copy.
- `appendRow` formats each number one time (`rowNumbers`). The row height and the cell use the same text. It writes the row number one time for each row, and it keeps the column letters.
- `truncateUTF16` returns at once when the text has fewer bytes than the limit, because a UTF-16 unit needs at least one byte. `utf16Length` has a loop for ASCII. `appendEscapedXML` copies runs of safe bytes. `appendJSNumber` writes a whole number below 1e15 with `AppendInt`.
- The compression goroutine stays. A test with the writes in the first goroutine gave no gain at one core (3.8 s against 3.7 s).
- The compression level stays at 5. `archive/zip` uses level 5 too, so excelize uses it. This writer makes 405 MB of XML for 1,000,000 rows, and excelize makes 287 MB, because this writer writes the same bytes as npm. Level 1 takes 0.64 s against 1.23 s for level 5, and the file is 14% bigger.

**Impact:** The files are the same bytes as before. A test (`hotpath_test.go`) compares the escape, the UTF-16 rules and the number text with simple code. Do not add a field to the `Style` or `Cell` types without a check of the copy cost.
