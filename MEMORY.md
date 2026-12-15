# Memory

Decisions for this library, newest first. Read the entry before you change that area.

- [The readers give formulas](memory/2026-12-16-read-formulas.md) — Same text, limits and error codes as npm 0.22.0, with its security fixes from the start. `ReadOptions.Formulas` gives `ValueFormula` values. 8,192 characters (32,768 in SpreadsheetML), 65,536 masters, 32 MiB, 320 bytes each. Array rules in one place for the writer and both readers. No row queue, so no pause at 4,194,304 characters. Heap tests check the live heap after `runtime.GC()`, not a peak.
- [Charts that read cells, no cache](memory/2026-12-15-charts.md) — Same bytes as npm 0.21.0. Column, bar, line and pie charts in the drawing of the sheet. The data sheet is open or complete. Range parser with npm verdicts and a fuzz test. Entry budget at every sheet, key map with a limit, sheet names without XML-invalid characters (an older error).
- [Pictures with a temporary spool](memory/2026-12-15-images.md) — Same bytes as npm 0.20.1. PNG, JPEG and GIF as floating DrawingML pictures. A `0600` spool file and SHA-256 dedupe keep the bytes out of memory. `Abort` cancels the spool before it closes any file. 4 GiB zip guard, 20,000 entries and 4,096 sheets. The writer skips and counts a bad picture.
- [The reader opens HTML, SpreadsheetML and tab-separated text](memory/2026-12-14-text-workbooks.md) — Same rows, limits and error codes as npm 0.19.0. Own tokenizer and XML scanner with a bounded buffer for each token, a byte range for each sheet, one pre-pass, no queue. `WithMaxCells` limits the cell slots. `NoTypes` gives text. Fixes in old code: the quadratic header keys, slow-source token rescans, the XML depth, surrogate and name limits.
- [The .xls reader reads BIFF8 with positional reads](memory/2026-12-14-xls-reader.md) — Same rows, limits and error codes as npm 0.18.1. It finds the format from the first bytes. It walks each chain of the compound file one time. 1,024 pending rows at most. Each sheet has a byte range. One counter limits the text (`WithMaxTextBytes`, or `WithMaxTextChars` in UTF-16 units for the command). A new sheet drops the gap. Chain tests and a fuzz test guard against hostile files.
- [Conversions and the command](memory/2026-12-14-conversion-and-cli.md) — Same bytes, limits and error codes as npm 0.17.1. Own CSV and JSON scanners, one row at a time, 64 KiB blocks, a limit for each input buffer. The limit for inflated bytes is an `OpenOption`.
- [Streaming reader with limits](memory/2026-12-14-streaming-reader.md) — Same rows and error codes as npm 0.15.1. Own zip reader, own XML scanner, a packed shared string table, a limit and an error for each thing in memory.
- [Formulas, links, dropdown lists and objects](memory/2026-12-14-formulas-links-lists-objects.md) — Same XML as npm 0.14.2. A formula or a link in `WriteObjects` comes only from `Formula()` and `Link()`.
- [Packed merged cells with a limit](memory/2026-12-14-packed-merges.md) — 12 bytes for each merge, 1,048,576 for each sheet, an error past the limit.
- [Memory safety: fail at the Excel limits](memory/2026-12-13-memory-safety-limits.md) — Errors past column 16,384, 65,490 styles and 255-character number formats. `Abort` closes the output first.
- [Sheet layout options](memory/2026-12-13-sheet-layout-options.md) — `TextWrap` is a type with three values. A column with settings registers the base style first, as npm does.
- [Abort closes the output with the cause](memory/2026-12-13-abort-closes-output-with-cause.md) — `Abort` calls `CloseWithError` on the output when it has this method.
- [Byte-exact output with the npm package](memory/2026-12-06-byte-exact-with-npm.md) — The Go library writes the same XML as the npm package 0.11.0. Some rules copy JavaScript on purpose.
- [Performance design](memory/2026-12-06-performance-design.md) — Reused buffers, a compression goroutine, hand-written scanners. A `Row` from the parser is valid only during the call.
- [Typed cell values](memory/2026-12-06-typed-value.md) — `Cell.Value` is a `Value`, not `any`.
- [No comments in the Go code](memory/2026-12-06-no-comments-in-go.md) — The README documents the API. Reasons go into this folder.

The decisions of the npm package also apply. See [its MEMORY.md](https://github.com/faber-eng/xlsx-tools/blob/main/MEMORY.md). Examples: HTML first, and the header declares the cell types.
