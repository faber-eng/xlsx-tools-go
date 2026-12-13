# The reader holds one row and a few limited tables

**Date:** 2026-12-14 · **Version:** 0.6.0

**Context:** The npm package 0.15.0 has a streaming reader. The Go version must give the same rows and the same error codes. Memory must not grow with the number of rows. Each thing that stays in memory needs a measured size, a hard limit and a clear error.

**Decision:**
- The library has its own zip directory reader, not `archive/zip`. `archive/zip` builds the whole directory before the caller can check the number of entries. It also does not give the error codes and the messages of the npm package. The own reader checks the number of entries (20,000) and the name length (1,024 bytes) while it reads. It handles Zip64, data descriptors (the sizes come from the central directory) and methods 0 and 8. It uses `compress/flate` and `hash/crc32`.
- Each entry reader checks the size and the CRC-32 at the end. It stops with `CodeLimit` when the entry inflates past its declared size. After `</sheetData>` the reader stops the XML scan, but it reads the rest of the entry to check the CRC-32. When the loop stops early, the reader does not read the rest.
- The XML scanner is hand-written and works on a 64 KiB block of bytes. A token that is not complete at the end of a block stays in the buffer. A token over 1,048,576 bytes is an error. `encoding/xml` allocates a string for each name and attribute. The scanner passes slices of its buffer, so a cell makes no allocation until it becomes a `Value`.
- The functions return `iter.Seq2` and call `yield` from inside the scanner callback. There is no queue and no goroutine. A `break` makes `yield` return false, and the scan stops with an internal error value.
- The shared string table keeps the text in chunks of at most 64 KiB. A chunk is a `string`, so a lookup is a substring and does not copy. The index uses pages of 16,384 entries: a 4 byte end offset and a 2 byte chunk number for each string. Pages avoid the copy and the empty room of a growing slice. A chunk of at most 64 KiB makes no waste in the Go allocator. The limit counts the text bytes and 6 bytes for each string.
- A row holds 64 MiB of text at most. A row has 16,384 cells at most, and a cell has 64 bytes. The npm package has no limit for the text of a row, so a row of 16,384 cells of 1 MiB would use 16 GiB.
- `Workbook` is safe for several goroutines. A mutex guards the lazy load of the shared strings and the styles. `Close` sets a flag that each entry reader checks, so an open read stops with `CodeClosed`.
- `OpenWorkbookStream` copies the stream to a file from `os.CreateTemp` and removes it on `Close` and when the open fails.
- `ReadOptions.Sheet` holds the sheet, so `Rows` has one argument. The zero value of `SheetRef` is the first sheet.

**Measured (Windows 10, Go 1.27.4):**

| What | Size |
|---|---|
| Shared string table, 100,000 strings of 67 bytes | 73.9 bytes of heap for each string (the limit counts 73.0) |
| Zip directory, 20,000 entries | 163 bytes for each entry, 3.26 MB in all |
| One `Value` | 64 bytes |
| Heap after GC while it reads 200,000 rows | no change (0.65 MB at each of 8 samples) |
| 1,000,000 rows, no shared strings | 2.7 s, 15 MB peak working set |
| 1,000,000 rows, approximately 2,000,000 different strings | 2.4 s, 115 MB peak working set |

**Differences from npm:**
- The limit for the shared strings counts UTF-8 bytes. npm counts 2 bytes for each UTF-16 unit.
- The row text limit and the entry name limit are new. The Go code has them for safety.
- A token has a limit in bytes, not in characters.
- A year from 0 to 99 in an ISO date text is that year. JavaScript `Date.UTC` adds 1900.
- Objects keep the order of the header. A JavaScript object puts integer keys first. The conformance test sorts the keys of an object before it compares.
- A date that does not exist in the local time zone (the hour of a clock change) can give a different `time.Time` than in JavaScript.
- A text that is not valid UTF-8 gets U+FFFD for each wrong byte. Node.js can give a different count of U+FFFD.

**Impact:**
- Run `npm run generate:read` in `conformance` after you change the npm version or `read.mjs`. The package 0.15.0 was not on the npm registry when we made this version. We installed it from `npm pack` of the tag v0.15.0 with `npm install --no-save`.
- A caller that keeps a `Text` value from a shared string keeps a chunk of the table alive.
