# The reader opens HTML, SpreadsheetML and tab-separated text with own bounded parsers

**Date:** 2026-12-14 · **Version:** 0.9.0

**Context:** The npm package 0.19.0 reads HTML tables, SpreadsheetML 2003 files and tab-separated text. Many bank, ERP and SAP programs save these files with the name `.xls`. The Go version must give the same rows, the same limits and the same error codes. Memory bugs in a reader are security bugs, so each buffer has a hard limit and the work is linear. Read the npm record `memory/2026-12-14-text-workbooks.md` for the decisions D1 to D18. This record has the Go parts.

**Decision:**
- Detection reads the first 65,536 bytes (`detectSource` in `sourcedetect.go`). It works on a slice of UTF-16 units: a Latin-1 view of the bytes, or the decoded head of a UTF-16 file. The npm code does the same on a JavaScript string. So `\s`, the 4,096-unit window and the `<meta>` search give the same result. The result has the format, the encoding and the length of the byte order mark. A byte order mark wins over a declaration. HTML and tab-separated text with no declaration are UTF-8 when the sniff window is valid UTF-8, else windows-1252. A sequence that the end of the window cuts counts as valid (`isValidUTF8Prefix`).
- The decoders are in `textencoding.go`. `appendUTF8Replacing` follows the WHATWG rule for an invalid sequence. The longest valid start of a sequence gives one U+FFFD, and the next byte starts a new read. This gives the same count as `Buffer.toString('utf8')` in Node.js. `utf8.DecodeRune` gives one U+FFFD for each byte and does not match. Tests use `C0 80`, `E2 82 41`, `ED A0 80`, `F4 90 80 80`, a lone `80` and `F0 9F 98` at the end, in HTML and in tab-separated text.
- Every reader works on a byte range of the source with `rangeReader` (`textfile.go`). It reads blocks of 64 KiB with `ReadAt`, counts each block against the `MaxUncompressedBytes` budget before it reads the block, and checks the `closed` flag. A block is as small as the range when the range is small, so 4,096 small sheets do not allocate 4,096 blocks of 64 KiB. The pre-pass and each `Rows` call read their ranges again, so the budget counts all passes.
- A UTF-16 source goes through one pass to UTF-8, because the readers need byte offsets. The pass writes to memory when the source is 1 MiB or less, else to a temporary file. This keeps the fuzz test free of temporary files. The temporary file goes away on `Close` and on a failed open. Tab-separated text decodes UTF-16 directly with `utf16Transcoder`. An odd last byte gives U+FFFD for UTF-16BE and nothing for UTF-16LE, as in npm (the Node.js `StringDecoder` drops it).
- There is no row queue and no pause. The Go readers call `yield` from inside the tokenizer or the scanner, one row at a time. So the npm problem of the `.xlsx` queue does not exist. See the bugs below.
- `xmlScanner` has these changes. A depth of more than 256 gives `CodeLimit`. An end tag with no start tag gives `CodeBadXML`. A lone surrogate reference gives `CodeBadXML`, and a pair makes one character. The fields `start` and `finish` give the absolute byte offsets of a tag. `skipToClose` skips to the next end tag with the same local name. It does not read attributes. It reads the quotes in a start tag, so a `</Table>` inside an attribute value does not end the table. A raw decoder turns windows-1252 or invalid UTF-8 text to UTF-8 before the scanner reads the references. The scanner waits for 32 KiB of new bytes before it scans. So a slow source cannot make it read a token again and again.
- `htmlTokenizer` is a port of the npm tokenizer. It keeps one tag that has attributes to read (1,048,576 bytes). It keeps a name (256 bytes), at most 32 bytes of a reference and at most 3 bytes of a UTF-8 sequence. It keeps a few bytes for a `<script>`, `<style>` or comment. It skips every other tag and a `data:` URI in constant memory. Handlers return an error. `errReadStopped` ends the read when the loop of the caller breaks.
- A hint of the size of the range gives the XML scanner a small first buffer for a small sheet.
- `WithMaxCells` is one atomic counter in `Workbook`. `readRows` wraps `yield` and adds `len(row.Values)` for each row of every format. Past the limit the wrapper stops the read and `readRows` returns `CodeLimit`. It costs one atomic add for each row, and nothing without the option.
- `ReadOptions.NoTypes` has the zero value `false`, so types are on by default, as in npm (`types: true`). It follows the idiom of `SerialDates`.
- The command maps `html`, `xml`, `spreadsheetml` and `xls` to one input format, `workbook`, as `cli.ts` does.

**Bugs that the work found in Go code that existed before:**
- `headerKeys` searched the suffixes of a repeated name from `_2` each time. A header of 16,384 equal cells took seconds, in quadratic time. The npm code has the same bug. The npm package 0.19.0 took 11.1 s for 16,384 equal `<td>a</td>` cells in a file of 164 KB. It took 2.3 s for 8,192 cells and 0.5 s for 4,096 cells. The fuzz test found it with a tab-separated file of 12 KB. The fix keeps the next suffix for each name. The test is `TestHeaderWithManyEqualNamesGivesKeysInLinearTime`.
- The XML scanner read an incomplete token again after each `Read`. A source that gives one byte in each read (`iotest.OneByteReader`) took 10.6 s for a name of 150,000 bytes. A name of 1 MiB would take about 8 minutes. The Go `flate` reader gives blocks of up to 32 KiB, so no real zip file made this slow. The test is `TestXMLScannerLinearWorkForASlowSource`.
- The scanner had no depth limit and no floor, and it turned a surrogate reference into U+FFFD. The sheet name and the relationship attributes of `.xlsx` had no limit (1 MiB each, 4,096 sheets, 8,192 relationships). The work fixed all of these, as npm did.
- The `.xlsx` far-right row problem of npm does not exist in Go: 8,000 rows of `<c r="XFD1">` keep the heap under 6 MB. The cost of the slots remains. A row of 16,384 slots makes an array of 1 MiB. A test with 20,000 such rows took 6.1 s. A file of 900 KB with 200,000 such rows would take approximately 60 s. `WithMaxCells` is the hard cap. A reader cannot reuse the `Values` array, because a caller can keep a row.
- The mutant test found a panic in the new code: a `Cell` outside a `Row` in SpreadsheetML gave the column -1. The cell is now dropped, as npm drops it (JavaScript writes a property `-1` on the array).

**Measured (Windows 10, AMD Ryzen 5 4600H, Go 1.27, files from `bench/compare/read-text.js` of the npm package, 10 cells in each row, median of 3):**

| File | Rows | Seconds | Peak working set |
|---|---|---|---|
| HTML, 53.7 MB | 262,144 | 1.41 s | 13 MB |
| HTML, 217.2 MB | 1,048,576 | 5.63 s | 13 MB |
| SpreadsheetML, 596.6 MB | 1,048,576 | 4.95 s | 13 MB |

The npm package needs 12.61 s and 73 MB for the HTML file, and 13.87 s and 101 MB for the SpreadsheetML file. The memory tests read 262,144 rows with a 48 MB heap limit (`debug.SetMemoryLimit`). The spread of the heap after a garbage collection is under 4 MB. One test reads 1,000,000 tiny cells in 100,000 rows with 32 MB. One test reads a `data:` URI of 50 MB. Three tests read an unclosed comment, script or style of 40 MB. One test reads 100,000 nested `<div>` tags. One test reads a `rowspan` of 65,534 over 16,384 columns. The tests use a generated `io.ReaderAt`, so they write no file.

**Differences from npm:**
- Tokens, tags and the text of a cell have limits in bytes. npm counts UTF-16 units. The limit of the text of one row is 64 MiB in bytes.
- A year from 0 to 99 in the text of a `DateTime` is that year. JavaScript `Date.UTC` adds 1900.
- A lone UTF-16 surrogate in tab-separated text is U+FFFD. JavaScript keeps it. The conformance files have none.
- The messages name the Go options, and the number preview in a message uses `%q`.
- The conformance test reads dates in UTC only, so the npm option sets `{}` and `{ dateTimeZone: 'utc' }` are one run. The test compares the codes of the errors, not the messages. Unit tests compare the main messages.

**Conformance with npm 0.19.0:** The only expected file that changed is `testdata/read/expected/bad-not-zip.xlsx.json`. The text "this is plain text, not a zip file at all" has a comma, so it gives `UNSUPPORTED` (the hint for `csvToXlsx`), not `NOT_ZIP`. The two cases `bad-html.xls` and `bad-spreadsheetml-bom.xls` open now. So the generator `conformance/xls.mjs` names them `ok-html-table.xls` and `ok-spreadsheetml-empty-bom.xls`. All other expected files are the same.

**Impact:**
- Run `npm run generate:text` in `conformance` after you change the npm version, `conformance/text.mjs` or a text reader. `TestTextConformance` reads each file as a path, as an `io.ReaderAt` and as a stream, in the modes `utc`, `notypes`, `serial`, `blank` and `objects`.
- Run `FuzzTextWorkbook` for 10 minutes after each change of a text reader. The test opens each input with `WithMaxCells`. A hostile row of far-right cells makes a large output by design, and it would break the limit of allocated bytes. `TestTextWorkbookMutants` runs on each test run with a fixed seed.
- A new table in a text reader needs a measured size, a hard limit and a `*ReadError`. A scan of a text must not start again for each `&`, `:` or `;`.
