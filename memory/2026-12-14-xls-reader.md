# The .xls reader reads BIFF8 with positional reads and walks each chain one time

**Date:** 2026-12-14 · **Version:** 0.8.0

**Context:** The npm package 0.18.1 reads `.xls` files (Excel 97-2003, BIFF8). The Go version must give the same rows, the same limits and the same error codes. An `.xls` file is a compound file. Its FAT and its directory can be anywhere, often at the end. A reader that loads the file breaks the flat memory rule. A security review of the npm package found a file of 21.9 MB that took 94.7 s to open. A chain that jumps between sectors made the reader walk the chain again for each sector. The Go version has the fixes from the start.

**Decision:**
- `OpenWorkbook`, `OpenWorkbookReader` and `OpenWorkbookStream` read the first 512 bytes and find the format from them, not from the file name. `PK` is `.xlsx`. The compound file magic is `.xls`. Raw BIFF2 to BIFF4, and text that starts with `<`, give `CodeUnsupported`. The message names an HTML table or SpreadsheetML 2003 and says to save the file as `.xlsx`. `Workbook.Format()` gives `xlsx` or `xls`.
- The `.xls` reader uses `io.ReaderAt`. It never loads the file. A path or an `io.ReaderAt` needs no copy. `OpenWorkbookStream` copies the stream to a temporary file on disk, as for `.xlsx`.
- It keeps the header, the list of FAT sectors (65,536 at most, 4 bytes each) and the FAT. The FAT stays in memory when it is 8 MiB or less (a file of 1 GiB or less with 512-byte sectors). A bigger FAT uses one cached sector. Both modes are linear. The reader frees the directory table (26 bytes for each entry, 65,536 at most) after the open.
- Each chain walk builds a `[]uint32` of sectors and uses a visited bitset. The walk detects each loop exactly. The reader walks the chain of the Workbook stream one time and keeps the list (4 bytes for each sector). It reads the mini stream, the MiniFAT chain and the root chain one time. A seek to a sheet offset is an index into the list. The reader never walks a chain again for each mini sector, for each sheet or for each `Rows` call.
- A damaged chain in the Workbook stream gives `CodeBadXLS` at the first read of a sheet, not at the damaged sector.
- `CodeBadXLS` is a new error code for a damaged compound file or BIFF record. A password gives `CodeEncrypted`. BIFF5 and older give `CodeUnsupported`.
- `sheets` lists worksheets, chart sheets and macro sheets in tab order, so the indexes are the same as for `.xlsx`. `Rows` of a chart or macro sheet gives `CodeUnsupported`. VBA modules are not listed.
- A sort window holds 1,024 rows at most and 64 MiB of text at most. A cell for a row that the reader already gave gives `CodeUnsupported`.
- `WithMaxUncompressedBytes` is one counter for all bytes that the reader takes from the streams of one open workbook. The chain walks do not count.
- `WithMaxSourceBytes` limits the size of the source. It works for a path, for an `io.ReaderAt` and for a stream. The copy of a stream stops at the limit, removes the temporary file and gives `CodeLimit`. The default is no limit.
- `Close` removes the temporary file also when the close of the file fails. The error of the close comes back.
- `XlsToXlsx` copies the values of one sheet. A missing row has no XML (`Row.SkipRows`), and an empty cell has no XML (`Row.Sparse`). The size of the output follows the cells that exist. A sheet name that `.xlsx` cannot hold gives `CodeBadXLS` (`CodeBadXML` for an `.xlsx` source). Set `Options.SheetName` to rename it.
- The fix of npm 0.18.0 for the 1904 date system is in the `.xlsx` reader: a second `workbookPr` element (`x15:workbookPr` in the extension list) must not reset `date1904`. The Go reader had the same error. The reader now changes `date1904` only when the element has the attribute.

**Measured (Windows 10, AMD Ryzen 5 4600H, Go 1.27, files from `bench/compare/read-xls.js` of the npm package):**

| Input | Seconds | Peak working set (MB) |
|---|---|---|
| 1 sheet, 65,536 rows, 5 columns, LABEL text | 0.08 | 12 |
| 16 sheets, 1,048,576 rows, LABEL text | 1.26 | 17 |

The memory test reads 262,144 rows. The heap after a garbage collection does not change.

**Differences from npm:**
- The limit for the shared strings counts UTF-8 bytes, as for `.xlsx`. npm counts 2 bytes for each UTF-16 unit.
- The text limit of the sort window counts UTF-8 bytes (64 MiB). npm counts 33,554,432 characters.
- A lone surrogate in a string becomes U+FFFD. JavaScript keeps it. The conformance files have none.
- The messages name the Go options (`MaxUncompressedBytes`, `MaxSourceBytes`, `MaxSharedStringBytes`) and show sheet names with `%q`.
- `XlsToXlsx` has one time zone for the read and the write: `ReadOptions.Location`, then `Options.Location`.
- The read counts of the chain tests include the reads of sheet data. npm reads a `Buffer` source without `readInto`, so its counts have no data reads.

**Why:** Positional reads keep memory flat for a format that has no order. A cached chain makes each seek an array index. A visited bitset costs 1 bit for each sector and finds each loop. A fixed window stops a writer with an odd cell order from growing memory.

**Impact:**
- Run `npm run generate:xls` in `conformance` after you change `build-xls.mjs`, the .xls reader or the npm version. `TestXlsReaderConformance` compares each file as a path, as an `io.ReaderAt` and as a stream. `TestConvertConformance` compares `XlsToXlsx` byte by byte.
- `FuzzXLS` runs mutated .xls files through the reader and `XlsToXlsx`. Run it for 10 minutes after each change of the reader: `go test -run '^$' -fuzz FuzzXLS -fuzztime 10m`. Each input that fails goes to `testdata/fuzz` and becomes a regression test.
- A new table in the .xls reader needs a measured size, a hard limit and a `*ReadError`.
- The fuzz test must not create temporary files. A stream source makes and removes one file for each input, and on Windows this stalled for 6 s under 6 workers. The test reads from `io.ReaderAt` and converts with `Workbook.ToXlsx`.
- The fuzz test found a file with 4,096 sheets. Each empty sheet looked at the 65,536 row bits one by one. The scan now skips empty bytes. The file is the regression test `testdata/fuzz/FuzzXLS/9908654d9d445cce`.
- One `Rows` call is linear in the file size. Each sheet has a byte range, so a loop over all sheets reads each byte of the Workbook stream one time at most (npm D15). See the decisions below.

**Sheet ranges, text limit and sheet gap (npm 0.18.1, D15 to D17):**
- At open, `assignSheetRanges` checks each sheet offset in tab order. An offset at or past the end of the Workbook stream gives `CodeBadXLS`. An offset before the end of the workbook globals gives `CodeBadXLS`. The end of the globals is the byte after the EOF record of the globals. Then it sorts the sheets by offset with a stable sort. Two sheets with the same offset give `CodeBadXLS`, and the message names the lower tab first. The end of a range is the offset of the next sheet in the sorted order, or the stream size for the last sheet. `readStream` takes this end. A sheet that does not finish before its end gives `CodeBadXLS` ("runs past byte N, where the next sheet starts") at the first read. The messages are the same as in npm.
- `TestReadingAllSheetsOfAHostileFileReadsAtMostTheStreamSize` makes a file with 4,096 sheets and the same data for each. It counts the bytes that the reads of all sheets take from the budget. The count must not be more than the stream size. The test loads the shared strings first, because that pass reads the globals one time and is not part of a sheet.
- The text limit is one counter for one open workbook. It is an atomic `int64`, because `Rows` calls can run at the same time. It counts each text cell when the reader builds the cell: the `.xlsx` cell close and the `.xls` `put`. A shared string counts for each cell. An error text and the empty text of a formula also count, as in npm. A file under the limit reads the same as without it.
- The unit. npm counts UTF-16 code units, because the JavaScript `length` costs nothing. In Go, `len` of a string costs nothing and gives UTF-8 bytes. A count in UTF-16 units needs a scan of each text. The Go API has two options. `WithMaxTextBytes` counts UTF-8 bytes with one addition for each text cell, and it is the recommended option. `WithMaxTextChars` counts UTF-16 units with one scan of each text. It exists for the command: `--max-text-chars` must keep the meaning that it has in npm, and bytes cannot give that meaning. The last option that you pass sets the unit. An ASCII text has the same size in both units. UTF-8 bytes are never fewer than UTF-16 units, and they are at most 3 times more. Thus a limit in bytes is the safe side of a limit in characters. The error message names the option that you used. The hot path with bytes is one atomic addition and one compare.
- The default is no limit, as in npm. A negative limit is an error at open.
- `XlsToXlsx` drops the rest of the gap of skipped rows when a sheet is full and a new sheet starts. The next row goes to the top of the new sheet, with `SkipRows` 0. Before, the gap counted against each new sheet. A file with a cell in row 1 and a cell in row 65,536 and `MaxRows` 2 gave about 65,535 sheets. It gives 2 sheets now.
- A security review of the Go code found that the rest of the .xls code is sound. Its proof inputs are regression tests: the shared string amplification (`TestSharedStringAmplificationStopsAtTheTextLimit`) and the gap (`TestXlsToXlsxDropsTheGapAtASheetBreak`).
- Conformance with npm 0.18.1: the only expected file that changed is `bad-sheet-offset-outside-stream.xls`. npm 0.18.0 opened it and failed at the read of the sheet. npm 0.18.1 fails at open with `CodeBadXLS`. New cases cover the same offset, an offset inside the globals, a sheet that runs into the next sheet, and sheets in another order. They also cover the text limit with a hostile file and the gap with a sheet break.
