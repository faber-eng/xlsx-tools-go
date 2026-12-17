# Text encodings in the readers and in CSV

**Date:** 2026-12-17 · **Version:** 0.14.0 · **Source:** npm 0.24.0 (`src/text-encoding.ts`, `src/text-file.ts`, `src/workbook-source.ts`, `src/tsv-reader.ts`, `src/csv-to-xlsx.ts`)

**Context:** npm 0.24.0 reads text in all WHATWG encodings of the 37 names, and `csvToXlsx` takes the same labels. The Go decoders (`legacydecoder.go`) were ready. This change connects them to the readers and to CSV.

**Decision:**
- The option is `WithEncoding(label)`, an `OpenOption`. npm has `encoding` in `OpenWorkbookOptions`, and the Go equivalent of that type is `OpenOption`. `ReadRows`, `ReadObjects`, `XlsxToCSV`, `XlsxToJSON` and `XlsToXlsx` already take open options. A field in `ReadOptions` would do nothing, because `Workbook.Rows` runs after the open. `CSVToXlsxOptions.Encoding` was already there.
- A label that the library does not know is an error at once, from `WithEncoding` at the open, and from `CSVToXlsx` as `ConvertBadOption`. `WithEncoding("")` is an error, as in npm. For `CSVToXlsxOptions.Encoding` an empty string means the default (UTF-8), because a Go string has no "not set" value.
- The order is: byte order mark, option, `<meta charset>` or XML declaration, sniff. `detectSource` takes the requested encoding as an argument. The option also stops the check of the declaration, so a file that declares UTF-32 or ISO-2022-JP opens when the option is set.
- `textEncoding` is a string alias with the npm names (`utf8`, `utf16le`, `utf16be`, `windows-1252`, `shift_jis` and so on). `lookupTextEncoding` makes the name from a label.
- HTML and SpreadsheetML: UTF-16 and multi-byte sources go to UTF-8 in memory (up to 1 MiB of input) or in a temporary file, as UTF-16 did before. Each call of a decoder checks its output bound. The file is removed on each error and on `Close`. Single-byte sources make no file: `viewDecoder` decodes the high bytes of each token with the table of the encoding. Tab-separated text decodes each block (`tsvDecoder`) and never makes a file.
- `maxUncompressedBytes` counts like npm: the source bytes once for the transcode, then the UTF-8 bytes that each pass reads from the file.
- CSV: `CSVToXlsx` reads the first 3 bytes before it picks the decoder. A UTF-8, UTF-16LE or UTF-16BE byte order mark wins over `Encoding` and the function removes it. `latin1` is windows-1252.

**Where the Go code differs from npm:**
- A lone UTF-16 surrogate in CSV input gives U+FFFD in Go. npm keeps the surrogate in the string, and its XML writer removes it. A field that holds only a lone surrogate is an empty text cell in npm and a cell with U+FFFD in Go. No conformance case has this input, because Go cannot match it without a hidden marker in the text.

**Fix in old code:** `CSVToXlsx` with UTF-16LE input and an odd last byte wrote U+FFFD. npm drops the byte, as the tab-separated reader does. Go now drops it too.

**Tests:** `conformance/text.mjs` and `conformance/convert.mjs` use the samples of `conformance/encoded-samples.mjs` for 17 encodings, in HTML, SpreadsheetML, tab-separated text and CSV. `encoding_test.go` checks the errors, the labels and the temporary files. `text_encoding_memory_test.go` reads 64 MB Shift_JIS files with a bounded heap. `FuzzTextWorkbook` and `FuzzCSVToXlsx` pick an encoding from their second input.
