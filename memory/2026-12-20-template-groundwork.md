# Template groundwork: raw zip copy, XML rewriter, insert rows

**Date:** 2026-12-20 · **Version:** unreleased

**Context:** The npm package has a fill-templates feature. Phase P0 ports its groundwork to Go. It has no public API. The template writer (P1) uses it.

**Decision:**
- `zipArchive.validateForRawCopy` has the rules and messages of npm. It keeps the order of the central directory (`order`), so the first error is the same as in npm. A raw read (`rawChunks`) fails until the check passes. The source is an `io.ReaderAt`, so one open file serves all positioned reads. A block is 64 KiB at most. The check reads local headers in blocks of 256 KiB.
- `copyRawZipEntry` uses `zip.Writer.CreateRaw` with the data descriptor flag. This gives a data descriptor, as the other entries have. The entry has no modified time, as the other entries.
- The XML rewriter has no pause and resume. `pauseBefore(callback)` runs the callback at once, after the output up to the tag. The callback writes into the output, and the tag follows. `rewriteXML` writes to a 64 KiB buffer, so a slow output slows the read.
- The rewriter keeps a window of the input: the bytes that the scanner reads and the rewriter does not copy yet. `settle` runs before each read and copies up to the start of the unread token. The window holds one block and one incomplete token at most.
- The rewriter copies bytes. npm decodes the input to text, and an invalid UTF-8 byte becomes U+FFFD there. The Go rewriter keeps the byte.
- `xmlAttributes.get` returns the plain attribute before a prefixed one with the same local name. `getPrefixed` does the opposite. The reader uses `getPrefixed("id")` for the relationship of a sheet.
- `compileFormulaWithPrefixes` also records the sheet name before each `!`. `insertRows` is the insert rule. `testdata/conformance/formula-insert-rows-corpus.json` is a copy of `test/formula-insert-rows-corpus.json` of the npm package. `TestInsertRowsMatchesTheNpmCorpus` checks 26,000 results. Copy the file again after a change of the npm test.
- Sheet names fold one UTF-16 unit at a time. In Go, a rune above U+FFFF and U+0130 stay as they are. U+03C2 becomes U+03C3. Other runes use `unicode.ToLower`. A change of the Unicode version can make a difference to npm.
- The length limit of a result counts UTF-16 units. The check first compares the bytes, because a byte count is never smaller than the unit count.
- The P1 `PlanSet` must clear `formulaTooLong` and `threeDHit` after each call of `insertRows` (design section 19).
- A raw copy refuses an entry name that is not valid UTF-8, also when the flag 0x800 is not set. The message quotes the name with each bad byte as U+FFFD.
- The code has `keepHeld` and `dropHeld` from npm. `transformContent` refuses a `maxUnits` below 1.
- Unit U1 (P1): the key of a zip entry name that is not valid UTF-8 uses `replaceBadUTF8` before `jsToLower`, so it equals the npm key. The not-valid-UTF-8 message shows at most 80 UTF-16 units of the repaired name, as npm cuts the link target of an ACTIVE_CONTENT note with `substring(0, 80)`. The cut has no suffix. A cut in the middle of a surrogate pair shows the high surrogate as `\ud83d`, as `JSON.stringify` does. npm must make the same change: `JSON.stringify(entry.name.substring(0, 80))` in `src/zip-reader.ts`.
- The conformance data of templates is in `testdata/conformance/template/<case>`. A case with several row counts is several folders (`basic-r0`, `basic-r3`). The files are `case.json`, `input.xlsx`, then `open.json`, `parts/`, `entries.json` and `result.json`, or `error.json` with a `stage` (`open`, `createWriter` or `write`). The compressed SHA-256 and the method are in `entries.json` for the raw entries. The Go test compares uncompressed bytes of the parts, as the deflate output of the two libraries differs.
- Unit U2 (P1): the open path has `templatescan.go`, `templatesheetscan.go`, `templateopen.go`, `templaterefs.go` and `sharedformulatable.go`. `OpenTemplate`, `OpenTemplateReader` and `OpenTemplateStream` run the same checks as npm `openTemplate`. `Areas()` is empty when the areas depend on the values, as in npm.
- U2 does the area analysis without `PlanSet`. The checks that need `PlanSet` (3-D references, formulas that the rows change, `affected` of tables and charts) come in U3. `formulaTextScan` has a `formulaMover` hook for it. `templaterefs.go` and `sharedformulatable.go` come early because the sheet scan needs them.
- The marker rule of npm 0.28.1: a key that starts or ends with JavaScript white space is not a marker. `isJSSpace` is the set. A key length counts UTF-16 units. The conformance package uses npm 0.28.1.
- Added limits that npm does not have. Each buffer has a bound. An area row has 16,384 cells at most. One sheet has 1,048,576 far merges and 1,048,576 far data validations at most.
- Differences from npm: an attribute number that is not a whole number (`headerRowCount`, `si`, `s`, `numFmtId`) is as if absent. A link target cut at 80 units in an ACTIVE_CONTENT message drops a split surrogate pair.
