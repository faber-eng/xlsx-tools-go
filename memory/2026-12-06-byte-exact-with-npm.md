# Byte-exact output with the npm package

**Date:** 2026-12-06 · **Milestone:** 0.1.0

**Decision:** For the same input, the Go library writes the same XML parts as `@faber-eng/xlsx-tools` 0.11.0. `TestConformance` compares each part, byte for byte. The zip container is different, because Go uses `archive/zip`.

**Why:** One test suite then covers both libraries. A user can move from Node.js to Go and get the same file. A golden file from the npm package is a better reference than a second reading of the TypeScript code.

**Impact:**

- `conformance/generate.mjs` runs the npm package for each case in `testdata/conformance/cases.json`. It writes the unzipped parts into `testdata/conformance/<case>/`. Do not edit these files by hand.
- To change the output, change the npm package first. Then make the files again and change the Go code until the test passes.
- Some rules copy JavaScript behavior on purpose. Do not "fix" them in Go only:
  - Numbers print as JavaScript prints them (`appendJSNumber`): `1e+21`, `1.5e-7`, `-0` as `0`.
  - Text lengths and the 32,767 limit count UTF-16 units (`utf16Length`, `truncateUTF16`).
  - `jsTrim`, `jsParseInt` and `jsParseFloat` copy `String.prototype.trim`, `parseInt` and `parseFloat`.
  - The HTML parser copies `htmlparser2`: its table of implied end tags, void elements, and end tags that close all open elements above the match. An end tag without a match does nothing. The first of two attributes with the same name wins.
- The writer removes invalid UTF-8 and XML control characters from the cell text, because Excel cannot open a file that contains them.
