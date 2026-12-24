# Conversions with own scanners, bounded buffers and the xlsx-tools command

**Date:** 2026-12-14 · **Version:** 0.7.0

**Context:** The npm package 0.17.1 converts .xlsx to and from CSV and JSON, and it has a command. The reader has a limit for all inflated bytes, and the writer has dropdown lists from a formula. The Go version must give the same output bytes, limits and error codes. Memory must stay flat in every direction, and a slow destination must slow the source.

**Decision:**
- **The same design as npm.** A pull parser for CSV and a pull scanner for JSON, both written for this library. The CSV parser works on UTF-8 bytes. A decoder before it changes `utf8`, `latin1` and `utf16le` to UTF-8 and keeps a split character for the next block. The field limit counts UTF-16 units, as npm does. A field of 16,383 emoji and one letter is the largest field.
- **No batch of rows.** npm sends 256 rows at a time to the writer. The Go writer takes one row at a time. Thus a record of 32 MiB is the only large row in memory. One `Write` call to the destination has at most 64 KiB and one field.
- **Backpressure comes from `io.Writer`.** A `Write` call blocks, so the source is not read. The writer has 3 buffers in its compression goroutine. The memory tests show that a destination that accepts no data stops the source at approximately 2,300 rows.
- **JSON values have JavaScript meaning.** A nested value has the text that `JSON.stringify` gives after `JSON.parse`. Whole-number keys come first, in ascending order. A repeated key keeps its first position and its last value. A number has the text of `String(number)`. A number that is not finite gives `null`. The parser does not build a tree. It writes each nested object into an arena and sorts the keys at the end.
- **`LazyFile` opens the output file at the first byte.** A missing or bad input does not touch an existing file. A failure after the first byte removed the file until v0.20.0. Now an old file does not change: see [2026-12-23-keep-output.md](2026-12-23-keep-output.md). `Close` makes an empty file when the function wrote nothing.
- **The limit for inflated bytes is an `OpenOption`.** It is one budget for a whole workbook, and 0 is a valid budget. A field in `ReadOptions` could not tell 0 from "not set". The package functions `ReadRows` and `ReadObjects` take the options last. The budget is an atomic counter, because a `Workbook` is safe for several goroutines.
- **`ListLastRow` and `Cell.ListFormula` use 0 and the empty text as "not set".** npm treats 0 as a wrong value. The Go zero value cannot say "not set" in another way.
- **The command ignores SIGPIPE.** A write to a closed pipe then returns an error, and the command exits with 0 and prints nothing. On Windows, the errors 109, 232 and 233 have the same meaning.

**Differences from npm:**
- A number, date or boolean in CSV output gets quotes when its text contains the delimiter. This port found that npm 0.17.0 did not do this. npm 0.17.1 has the fix.
- The message of `BAD_JSON` for a record that is not valid JSON is the message of the Go parser, not the message of V8. The code and the record number are the same.
- A text that is not valid UTF-8 gets U+FFFD for each wrong byte. Node.js can give a different count. A lone surrogate in a JSON string (`"\ud800"`) becomes U+FFFD in a cell. In nested JSON text it stays `\ud800`.
- `Writer.FreezeRows` 0 is "not set", so a CSV header cannot switch off the frozen row. Use `NoHeader`.
- The names of the options are Go names. The booleans with a true default are `NoHeader`, `NoTypes` and `KeepEmptyLines`, so the zero value is the default.
- A CSV record can hold up to 3 bytes for each UTF-16 unit. 33,554,432 units can use 96 MiB. npm uses 2 bytes for each unit.
- A parsed JSON object uses approximately 64 bytes for each top-level key, plus its text. A record of 16 MiB with very many short keys can use approximately 250 MB. A JavaScript object with the same keys also uses much memory. `MaxRecordBytes` lowers it.
- A path function does not touch an existing output file when the error happens before the first byte. npm opens the output when the writer starts.

**Measured (Windows 10, Go 1.27.4, 1,000,000 rows):** .xlsx to CSV: 3.2 s and 16 MB. CSV to .xlsx: 2.8 s and 14 MB. .xlsx to NDJSON: 3.2 s and 13 MB. NDJSON to .xlsx: 3.3 s and 13 MB. For the same files, the npm package needs 7.1 to 7.7 s and 111 to 117 MB. The text files have the same bytes as the npm files. All parts of the .xlsx files have the same bytes.

**Impact:**
- Run `npm run generate:convert` in `conformance` after you change the npm version or `convert.mjs`. The case files in `testdata/convert` are the input of `TestConvertConformance`. Do not edit them by hand.
- A change of a limit needs a new case in `conformance/convert.mjs`.
- The npm package 0.17.0 did not exist in the registry when this version had its first commit. `conformance/package.json` names 0.17.0. The folder `node_modules` has the result of `npm pack` on the tag v0.17.0. After the registry has the package, run `npm install` and commit the new `package-lock.json`.
