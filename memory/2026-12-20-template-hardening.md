# Template hardening: fuzz targets, hostile inputs, memory tests

**Date:** 2026-12-20 · **Version:** unreleased

**Context:** Unit U7 of the template port. It adds tests. It has one fix in the sheet scan.

**Decision:**
- There are three native fuzz targets. `FuzzTemplateOpen` gets the bytes of a package. `FuzzTemplateSheetXML` gets a changed `sheet1.xml` in a valid package. `FuzzTemplateParts` gets a changed workbook, styles, shared strings or `definedNames` element. The seeds are the same shapes as in npm: simple, full, full with the template content type, two areas, wide, and a table area. There is one more seed with shared strings.
- Each input opens the template, fills 1 row and 3 rows, closes the writer and checks the output. The result must be a fill or a `*ReadError`, a `*TemplateError`, a `*WorkbookLimitError` or a `*SheetRowLimitError`. A panic or any other error type fails the input. The checks of the output (a sound zip, safe names, rows that read) apply only when the source is sound. A template copies untouched parts as raw bytes, so a bad part of the source stays bad in the output.
- The limit of 2 seconds for each input is CPU time of the process, not wall time. Windows uses `GetProcessTimes`, Unix uses `Getrusage`. Other systems use wall time.
- The Go fuzz engine shows a very low `execs` count here. A worker runs one long batch and reports its count only at the end. `TEMPLATE_FUZZ_COUNT_FILE` makes each worker write its own count every 500 inputs. Add the highest count of each process for the true number.
- `TestTemplateMutants` ports the mutators of the npm test (the same names, including `xml-comments-after-typed-cell` and `zip-bad-name-bytes`). `TEMPLATE_FUZZ_ITERATIONS` sets the count (default 300). It checks the live heap after a garbage collection every 10 mutants (growth below 32 MB). Only a file that once failed goes into `testdata/template-fuzz`.
- `template_hostile_test.go` has one test for each hostile case. Each asserts the error class and the message. The cases are in this list. A zip bomb at the inflate limit (true sizes and a false size). A source of 64 MiB. 20,001 entries. XML nested past 256 levels. A held tag past 4,194,304 characters. 16,384 markers. 64 areas. 65,536 hidden names. Formulas of 8,192 characters. Bad UTF-8 names, duplicate names and `..` names. Encrypted entries, macros and active content.
- `template_memory_test.go` fills 200,000 rows (one area, then two areas) and checks that the live heap after a garbage collection stays flat. It also copies a 128 MiB part of a source file. The heap must not grow by half of that size. The tests skip under `-short`.

**Fix:** A cell with a `{{key}}` text outside a `row` element now gives `BAD_XML` at open. Before, the cell had row 0 (or the row before it). The area got an insert point of row 0. Then `NewWriter` returned a plain error: "The insert points need rows from 1 to 1,048,576 in strict ascending order". npm has the same plain error. Go differs from npm here until npm has the same fix.

**Consequences:** `go test -short` skips the memory tests. Run `go test -run '^$' -fuzz FuzzTemplateOpen -fuzztime 60s .` for each target before a release.

**Saved mutant:** `testdata/template-fuzz/mutant-2953-full-template-type-xml-hostile.xlsx` comes from the `xml-hostile` mutator. It puts a `{{key}}` cell outside a `row` element. Before the `BAD_XML` check in the sheet scan, the open passed. Then the plan returned the plain error "The insert points need rows from 1 to 1,048,576 in strict ascending order".
- CI: six heavy tests (`TestTemplateMutants`, the 256 MiB zip bomb, the 19,990-part template, the three `TestTemplateMemory` tests) skip under `-race` with `skipUnderRace`. A CI step runs them without `-race`. The race detector changes the heap and makes them slow: with them, one Linux job passed the 30-minute timeout.

**0.18.3 (2026-12-22, npm 0.28.8):**
- `isInvisibleRune` in `templatescan.go` has a fixed list, the same as `PLACEHOLDER_PATTERN` of npm. We did not use the Unicode category `Cf`, because its content depends on the Unicode version of Go and Node.js. The rule applies to the ends of a key and to both sides of the first dot. The rule allows white space next to the dot.
- `TemplateTooManyCells` is a new code. The other named errors of npm 0.28.8 were in Go before.
- The open does not check the parts that it does not read. The fill copies their compressed bytes.
