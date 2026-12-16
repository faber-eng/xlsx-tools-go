# Memory limits for the width sample, the JSON values and the long row

**Date:** 2026-12-16 · **Version:** 0.13.1

**Context:** The npm package 0.23.1 limits four things. These are the column width sample, the batches of the conversions, the values of one JSON object and the size of one row XML. The Go port measured the same problems before it copied the fixes.

**Measured (peak of the heap, 0.13.0 then 0.13.1):** CSV 200 rows of 16,384 fields 860 then 74 MB. NDJSON 300 objects of 16,384 keys 1,285 then 98 MB. Ragged CSV (one row of 16,384 fields, then short rows) 4,042 then 70 MB. .xlsx copy of 120 rows of 16,384 columns 696 then 115 MB. One CSV row of 1,000 fields of 32,760 `&` 393 then 142 MB. A `gridCell` has 256 bytes, so the sample was the cause.

**Decision:**
- **Width sample budget.** `workbook.writeRow` adds `len(cells)` and the UTF-16 length of text and formulas to two counters of the sheet. After a row, the sample ends at 1,000 rows (`WidthSampleRows`), 131,072 cells or 1,048,576 units. The widths and so the bytes are the same as npm.
- **JSON value limit.** `jsonScanner.scanElement` counts `{`, `[` and `,` outside strings. It carries the count across chunks and resets it for each record. More than 1,048,576 gives `ConvertRecordTooBig` before the parse. The separator commas are not in the count.
- **Row pieces.** `appendRow` hands the pending buffer to the compression goroutine each 256 KiB, in the middle of a row. The bytes are the same.
- **No batches.** Go converts one row at a time and `io.Writer` gives backpressure. So the batch rules of npm (256 rows, 65,536 cells, 1,048,576 characters, 262,144 values) and the wait after 65,536 cells have no use here.
- **Constants stay private.** npm exports only `EXCEL_MAX_ROWS` from its index. Go keeps `widthSampleCells`, `widthSampleChars`, `rowPieceLength` and `jsonMaxRecordValues` unexported.
- **First-record keys.** `columnsFromRecord` keeps a map from key to last index and stops at the 16,385th distinct key with `ConvertTooManyFields`. It does not scan the fields for each key, and it does not build the columns of a record that is too wide.
- **Invalid UTF-8.** All UTF-8 decoders replace a maximal bad sequence with one U+FFFD, as WHATWG and npm do. The CSV decoder, the JSON strings and the .xlsx strings use `invalidUTF8Length`. A decoder must not replace each byte.
