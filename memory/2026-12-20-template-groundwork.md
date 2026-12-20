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
- Go-only limit: an area row has 16,384 cells at most. Reason: duplicate `<c r="B5"/>` cells would fill memory, and a real row has one cell per column. npm has no limit here, so npm differs only on a hostile file.
- Go-only limit: one sheet has 1,048,576 far merges and 1,048,576 far data validations at most. Reason: the scan keeps one number for each, and the count must have a bound. npm has no limit here, so npm differs only on a hostile file.
- Rule: an attribute number that is not a whole number (`headerRowCount`, `totalsRowCount`, `si`, `s`, `numFmtId`) is as if absent. Reason: npm turns it into NaN or a fraction, and the area row or the style index becomes nonsense. npm differs on such a file.
- An ACTIVE_CONTENT link target is cut at 80 UTF-16 units, as npm `substring(0, 80)`. A cut inside a surrogate pair leaves the high half in npm. A Go string cannot hold it, so the message shows U+FFFD. This is the same text that the npm error shows after UTF-8 encoding, and the same text that a JSON reader gives for the `\ud83d` in `error.json`. The conformance case `error-active-content-cut-in-pair` matches. npm and Go give the same result.
- Unit U3 (P1): the plan has `templateplanset.go` (`planSet`, `hiddenNames`, `threeDRule`, `refuseThreeD`). The range rules are in `templaterefs.go` (`movedRow`, `movedBounds`, `moveRangeList`). `analyzeAreas` now has the checks that need the plan. These are the 3-D reference refusal and the refusal of a relative reference to a row below the area. The third is the dry run over the formulas of the area rows. The scan of sheets that have only cross-sheet formulas is also new. So are the `affected` flags of tables and charts. The plan has `otherSheetParts`.
- `planSet.move` reads `formulaTooLong` and `threeDHit` of the plan after each `insertRows` call and clears them at once, also when the call fails. A test covers it.
- `referenceNamer.name` returns a string, as in the U0 code. A failure of the namer is a relative reference, 65,536 hidden names, or a number of 1e15 or more. The call keeps the failure in a variable, and the namer returns an empty string after the first failure. `move` returns this error before it checks the 3-D flag, as npm throws inside `insertRows`.
- `analyzeAreas` makes `planSet` values with extra rows of 1 (`hypothetical`), 0 for the earlier areas (`dry`), and one for each sheet for rules (`partialSetOf`). All of them use `newHiddenNames(1)`. The names of a real fill start after the highest `_fill_<n>` of the template (U6).
- The conformance folder has 4 new open-stage error cases of npm 0.28.1: `error-three-d-reference`, `error-relative-rule-later-sheet`, `error-relative-below-area` and `error-formula-too-long-after-move`. The old cases did not change.
- Unit U5 (P1): `appendCellXML` in `workbook.go` makes the XML of one cell from a column name, a row text, a style index and a cell. `appendCell` finds the style first and then calls it. The bytes do not change. Tests that pin the bytes (`TestDefaultCompressionKeepsTheEntriesOfVersion0150`, `chart_identity_test.go`) and the tests of the allocations per row stay green. The benchmarks on the laptop show no difference above noise, so the template fill uses the same function and has no copy of it.
- `templatesheetfill.go` has `sheetFill` (the handler of the sheet rewrite) and `sheetRun`. `sheetRun` uses `iter.Pull` over `rewriteXML`. `advance` returns each area that the handler reaches, with the row tag and the output writer. The caller writes the rows of the area into that writer. The next `advance` goes on with the sheet. `close` stops a run that waits at an area. No second goroutine runs.
- `xmlTagEdit.pauseAfterTag(callback)` is new. The callback runs after the tag of the event. The old `pauseBefore` runs before the tag. The sheet fill needs the new one for a missing area row after `</row>` or after `<sheetData>`, and for the merges inside `<mergeCells>`. In npm both are `pauseRequested` and `pauseBefore`.
- `sheetFill` asks for the plan of the sheet each time (`getPlan`). `planSet` builds it again after each `setExtra`, and the rows below an area need the new plan.
- The limits of the sheet fill: `maxHeldWindowUnits` (4,194,304) in the rewriter, 1,048,576 merges for each sheet (`WorkbookLimitError` at the `<mergeCells>` element), and `sheetRowLimit` for the rows (`SheetRowLimitError`). The writer (U6) calls `sheetRowLimit` before each area row.
- `TestTemplateSheetFillConformance` runs `sheetFill` on the 17 conformance cases that have a result and compares each rewritten sheet part to the npm bytes. A test row builder makes the area rows (keep rule, moved formulas, values) and uses the style of the template cell for given values. The writer of U6 must derive styles for date values.
- Unit U4 (P1): `templateparts.go` has the rewrites of the parts that are not the target sheet: `contentTypesFix`, `workbookRelationshipsFix`, `workbookFix`, `derivedXfXML`, `stylesFix`, `tableFix`, `chartFix`, `drawingFix` and `styleDeriver`. They are `xmlRewriteHandler` values. A factory that reads a plan of the plan set (`tableFix`, `drawingFix`) returns an error, because `planSet.planOf` can fail.
- The part rewrites read only the plain attributes `PartName`, `Type`, `ContentType`, `ref`, `count`. None of them reads or writes a relationship id (`r:id`), so `getPrefixed` and `prefixed=true` of design section 19 have no place in U4. The code that follows relationships by id is in the scans of U2.
- `partFormulaMover` and the formula move of `chartFix` pass `inside: -1` to `planSet.move`, as npm passes `-1`. A zero value would mean the first area.
- `styleDeriver.styleFor` has the arguments `(base, format, isNumber)`. U6 gives the number format of the cell and whether the value is a number. The error of the style limit is a plain error (`errTemplateStyleLimit`), as the npm `Error`.
- The count of `numFmts` and `cellXfs` uses the JavaScript rule `Number(x ?? 0) || 0`. A missing or not valid count is 0, so the new count can be lower than the real number of children. npm does the same, and the test keeps the bytes equal.
- A `row` text of a drawing anchor goes through `jsToNumber`, so `" 6 "`, `0x7` and `1e1` move as in npm. A number that is not a whole number, is negative or is not a number stays as it is.
- `conformance/template-parts.mjs` (`npm run generate:template-parts`) makes `testdata/conformance/template-parts`: 10 cases with the rewritten parts of npm 0.28.1. `TestTemplatePartsMatchNpm` runs each handler over the input parts of these cases and of `testdata/conformance/template`, and compares the bytes with the part of the npm output. It sets the extra rows of the plan set from the writes of `case.json`. It also puts the hidden names in the plan set first (`hiddenReferences` of the case, or a table in the test for the older cases). Reason: in npm the sheets of U5 make these names.
- The cases of `template-parts.mjs` use Date values in local time, so the output is the same in each zone. Correction in U6: npm does use `dateTimeZone` for `writeObjects` and for single values, so the first version of this line was wrong.
- Unit U6 (P1): `templatewriter.go`, `templateareafill.go` and `templateoutput.go` make the public writer. `NewWriter` and `CreateFile` resolve the plan at once, so a plan error comes from `NewWriter` or `CreateFile` and not from the first write. `CreateFile` makes the file after the plan is ready. A plan error leaves an old file as it is. A later error removes the new file.
- Named-error decision: the limit of cell styles is a `*ReadError` with the code LIMIT, and the limit is in the message. A header row or a picture in a row of the template is a `TemplateError` UNSUPPORTED_FEATURE. A row with more cells than the area is a plain error that names the cell count and the columns. A negative `MaxRows` is a plain error. npm uses plain errors for the last two, and should keep them.
- The messages of the writer name the Go API (`TemplateOptions{Area: xlsx.TableArea("Sales")}`, `TemplateWriterOptions{Values: ...}`, `writer.Area(name)`). The conformance test compares the npm message after a table of replacements. The messages of U2 and U3 still have the npm words. A separate pass changes them.
- The keep rule: a value that is empty, or `Text("")` without a formula and link, keeps the template cell. A formula or a link makes the cell a real cell. npm 0.28.1 does not keep the cell for `''`. npm 0.28.2 will, so the Go code and the README agree with 0.28.2. There is no conformance case for it, and the pin stays at 0.28.1.
- The default `Location` of the Go writer is UTC. The default of npm is the local time zone. A Date at UTC midnight with the location UTC gives an integer serial in both. The conformance case `date-utc-r3` uses `dateTimeZone: 'utc'`.
- `UNKNOWN_KEYS` lists the keys of the object in sorted order. npm lists them in the order of insertion, because a Go map has no order.
- The match of a key without regard to case in a table area uses the one spelling that matches. A Go map has no order, so an object with two spellings of one column gives no set result. The exact spelling always wins.
- `candidateParts` of the plan keeps the order of the first insertion (`candidateOrder`), as the JavaScript Map. The entry order of the output depends on it. `affectedOrder` replaces the random map order in `analyzeAreas`.
- Each writer has a stop flag. `Abort` and `Template.Close` set it before they wait for the writer lock. A long raw copy or a long write then stops at the next part or row. Each path (error, `Abort`, `Close`, `Template.Close`) closes the run of the sheet. A test counts the goroutines for each path, sync and async.
- The conformance test `TestTemplateConformance` runs the 36 cases of `testdata/conformance/template` on the sync and the async path. It compares the entry names, the bytes of each part, the CRC-32 and sizes, the compressed SHA-256 of raw entries, and `result.json`. The table cases (`table-r0`, `table-r1`, `table-r3`) now fill a table, and `date-utc-r3` is new.
- Unit U5 review changes. A pause (`pauseBefore` or `pauseAfterTag`) takes only attribute edits and drop on its own tag. A pause with `insertBefore`, `insertAfter`, `replaceContent`, `transformContent`, `holdForChild`, `keepHeld`, `dropHeld` or `removeHeldAttribute` on the same event gives a named error (`errPauseWithInsertBefore`, `errPauseWithInsertAfter`, `errPauseWithContentEdit`, `errPauseWithHeldEdit`). The rewriter never drops such an edit silently. `pauseBefore` writes its text, then the attribute edits of the tag apply. `pauseAfterTag` on a self-closing tag with an attribute edit is an error (`errPauseAfterDeferred`). `pauseBefore` on the end tag of an element with replaced or transformed content is an error (`errPauseBeforeAtEndEdit`). The handler gets no end-tag event for a dropped element, so it cannot ask for a pause there.
- The first tail element after `<sheetData>` keeps its own edits when the fill inserts `<mergeCells>` before it. The npm package has the same change in 0.28.2.
- `checkMergeLimit(existing, added int64)` is the merge limit check. The writer (U6) must call it before it writes rows: `existing` is the merge count of the sheet minus the merges of its area rows. `added` is `(extraRows+1) * merges of the area + merges of the fill`, summed over the areas of the sheet. The total counts the far merges that the fill drops. npm `checkMerges` does the same. `openMergeCells` and the insert of a new `<mergeCells>` call it too.
- `moveFormula` of `sheetFillOptions` gets `where` as a function. It builds the text only for an error. The fill has a new option `partName` for the message of a bad row number.
- A row number that is not a whole number from 1 to 1,048,576 is `BAD_VALUE` with the message `<part> has a row with the number "<given>"`. The check does not convert a float to an integer before the range check. A row with more than 16,384 cells is a `LIMIT` error.
- `sheetRun.close` is safe in each state and can run again. A write to the output of a step after the next `advance` or after `close` gives `errSheetStepClosed`. A run that nobody closes keeps its goroutine, so the caller must call `close`.
- Parity notes, the same in npm. The fill builds a cell reference again from the number of its row, not from its own `r` attribute. The fill writes rows that are out of order or twice in the file as they are. The `ref` of a data table does not move.

## No unsafe in the rewriter (U5 round 2)

- `setAttributeBytes` copies the value into a new string. It does not make a string view of the arena with `unsafe`. A view that lives after the arena reset reads bytes that a later append changed.
- The cost is one allocation for each moved `r` attribute of a row below the area: about 4 for each such row with two cells. The rows that the writer adds do not use this path.
- Speed pass on the bench box: keep the value bytes in the arena and store offsets in the edit, with no string at all.
- `TestTemplateSheetFillConformance` skips `table-r1`, `table-r3` and `date-utc-r3`. Its row builder has no table key match and no date style. `TestTemplateConformance` runs these cases with the real writer.
- `moveOptions` has `whereText`, a function that builds the place text only when an error needs it. The sheet fill passes it, so a formula move builds no text on the normal path. The merge limit check calls `checkMergeLimit` at each merge of an area row, before the writer writes the row.

## Fill checks equal to npm 0.28.2 (U5 round 2, review R1)

- The fill checks the column of each cell, not the count of cells. A cell after column XFD gives `LIMIT` with the npm text `Row <row> of the sheet "<name>" has more than 16384 cells`. The marker key is `markerKey(row, column)`. It is never the key of a cell in the next row.
- A bad row number gives `BAD_VALUE` with the npm text `The sheet "<name>" has a row with the number "<given>".`
- A bad shared index gives `BAD_VALUE` with the npm text `The sheet "<name>" has a shared formula with the index "<si>".` A shared formula without `si`, or with `si="-1"`, stays legal.
- Difference: npm accepts a whole number index above 2,147,483,647. Go refuses it, because the index is an `int` on 32-bit builds too.
- Difference: take a self-closing tag with an attribute edit and a pause, and an insert before its end in the close event. Go writes the tag and the insert in the right order. npm 0.28.2 refuses this case with an error. The fill does not use it.

## Writer rules after review of U6

- The template writer has no lock. A flag `busy` shows that a Write call, `Close` or `Abort` runs. A Write call or `Close` while a call runs returns `errWriterBusy`. This also applies to a call from the iterator of `WriteObjectSeq` or from the `Logger`.
- `RowCount` and `RemainingRows` read atomic values. They are safe at any time and from any callback. The fill updates the values after each row.
- The `Logger` runs with no lock held. It can call `RowCount`, `RemainingRows` and `Abort`.
- `Abort` is safe from any goroutine and from any callback. It sets the stop flag first. Then it closes an output that has `CloseWithError` (an `io.PipeWriter`), so a Write call that blocks on the output returns. It never waits.
- If a Write call runs, that call aborts the writer, removes the file and returns an error. `Template.Close` uses `Abort`, so it does not wait for a blocked write.
- A panic in the iterator of the caller aborts the writer. The file handle closes and the new file goes away. Then the panic goes on.
- `CreateFile` makes the file at the first Write call, in `ensureStarted`. An `Abort`, a `Template.Close` or a refused call before the start leaves an old file as it is. An error after the start removes the file that this writer made. npm also opens the file at the first write.
- The key of a column comes from `plan.keys` in the order of insertion. A cell with a marker key and a table column name takes the last one, as npm does. A Go map is never the source of an order in the template files.
- The merge limit follows npm `checkMerges`. The total is the merge count of the sheet. For each filled area it adds the extra rows times the merges of the area row, plus the merges of the fill.
- The check of the area row also runs at each row, so one `WriteObjectSeq` stops at the limit row. The message gives the total at that row. npm gives the total at the end of the call.

## Caller rules of TemplateWriter (U6 round 2, README text in U8)

TemplateWriter fills one template into one output. Call the Write methods and
Close from one goroutine, one at a time. The writer has no lock that can block.

A Write call or Close while another call of the writer runs returns
errWriterBusy. This is also true from a callback of the writer: the iterator
of WriteObjectSeq and the Logger. The Logger runs with no lock held.

RowCount and RemainingRows are safe at any time, also from a callback.

Abort is safe from any goroutine and from any callback, and it never waits.
It closes an output that has CloseWithError, such as an io.PipeWriter. Then a
Write call that waits on that output returns. A Write call that runs at that
time stops the writer, removes the file and returns an error. Go cannot stop
a Write that waits on an output with no CloseWithError. To stop it, close
that output yourself.

CreateFile makes the file at the first Write call. A writer that stops before
that call leaves an old file as it is.
