# The full HTML reference table and the HTML input of the writer

**Date:** 2026-12-19 · **Version:** 0.17.0

**Context:** The npm package 0.27.0 decodes all 2,231 WHATWG named references. Its writer reads HTML with the tokenizer and the table rules of the reader. The Go reader knew 143 names. The Go writer used the `golang.org/x/net/html` tokenizer with its own stack of open elements, so it had other rules than the reader.

**Decisions:**
- The table is `encoding-tables/html-entities.bin` of the npm package. `tools/genhtmlentities` makes it into a Go string, as for `legacytables.go`. The tool checks the SHA-256 of the file and the counts (2,231 names, 106 legacy names). It loads at the first use with `sync.OnceValue`, so a program that reads no HTML pays nothing.
- The rules for references are a port of `resolveReferences` of npm 0.27.0. They are: the longest legacy prefix of 2 to 6 letters, and the attribute rule (`=` or a letter or a digit after a legacy name). Numeric references have an optional `;`. The digits must end before 32 bytes from the `#`. The tokenizer holds back 33 bytes for a reference at the end of a block. A lone `<` at the end of the input is text.
- The writer HTML input (`Convert`, `WriteHeader`, `WriteChunk`, `WriteHTML`) now uses `htmlTokenizer` and `htmlTableTracker`. The x/net module is gone, and the library has no dependency. `htmlrows.go` is the handler that builds `Row` values.
- A fragment (a chunk with no `<table>` at its start) gets a virtual table. For a string, `tableTagScanner` finds the first table tag with the rules of the npm regular expression (`<` and the name, then a space or `>`). For `WriteHTML` the input is a reader, so the handler uses the first table tag that the tokenizer gives. The two ways differ only for a tag such as `<td/>` as the only table tag. The rows of a reader do not depend on the size of the blocks that it returns (a test and `FuzzWriterHTML` check this).
- `WriteHTML` keeps the limit of 1,048,576 bytes for a tag, because a reader can be a network stream. A string has no tag limit, as in npm.
- Input that ends inside a comment, a declaration, a raw text element, a `<plaintext>` element or a quoted value returns the `*ReadError` of the reader (`CodeBadXML`). A `LIMIT` error becomes a `*WorkbookLimitError`, as in npm.
- The conformance pin moves to npm 0.27.0 for all generators. The generators for the reader, the conversions, the .xls files, the decoders and the formulas made the same files as with 0.25.0.

**Impact:**
- A file that has the text `&amp`, `&copy` or `&#169` and means it as text now gives `&`, `©` and `©`. This follows npm 0.27.0 and the HTML standard.
- Do not add a second table-rule code path for the writer. Change `htmlTableTracker` and run `TestConformance`, `TestTextConformance` and `TestHTMLRowsDoNotDependOnTheChunkSize`.
