# Instructions for AI agents

This file tells AI coding agents how to work in this repository. The README documents the public API.

## Commands

```sh
go test -race ./...
go vet ./...
gofmt -l .
go mod tidy
go test -run '^$' -bench Export -benchmem
go test -run '^$' -fuzz FuzzXLS -fuzztime 10m
```

Run the first four commands before each commit. Go to `conformance` and run `npm run generate:read` after a change of the reader files or of the npm version. Run `npm run generate:convert` after a change of the conversion files. Run `npm run generate:xls` after a change of the .xls reader files or of `conformance/build-xls.mjs`. The npm package 0.18.0 is not on the registry yet. Until it is, install it in `conformance` from a local pack: `npm install --no-save <the tgz>`. `gofmt -l .` must print nothing. `go mod tidy` must not change `go.mod` or `go.sum`.

## Structure

| File | Function |
|---|---|
| `writer.go` | The public writer: `NewWriter`, `CreateFile`, `Options`, `AddSheet`, `Close`, `Abort`, `Escape`. |
| `convert.go` | `Convert`: all tables in one HTML string to one sheet. |
| `workbook.go` | Writes the sheet XML row by row into a zip. Column widths, row heights, merges, the row limit. |
| `asyncwriter.go` | Compresses the sheet in a second goroutine. |
| `styles.go` | Stores each different style one time and writes `styles.xml`. |
| `features.go` | Rules for formulas, links and dropdown lists. |
| `objects.go` | `WriteObjects`, `Formula` and `Link`. |
| `mergelist.go` | Merged cells in 12 bytes each, with a limit. |
| `layout.go` | Puts cells into columns. Keeps open rowspans between chunks. |
| `htmlrows.go` | Reads `<tr>`, `<td>` and `<th>` with the `golang.org/x/net/html` tokenizer. It does not make a DOM. |
| `css.go` | Reads the `style` and `class` attributes. |
| `cells.go`, `isodate.go`, `value.go` | Cell types, numbers, dates and true/false values. |
| `xml.go`, `jsparse.go` | XML escape, cell references, and number and text rules that copy JavaScript. |
| `reader.go` | The public reader: `ReadRows`, `ReadObjects`, `OpenWorkbook`, `OpenWorkbookReader`, `OpenWorkbookStream`, `Workbook`, `ReadOptions`. It finds the format and gives the work to the .xlsx or the .xls reader. |
| `sourcedetect.go` | Finds .xlsx, .xls, HTML, XML and old BIFF from the first 512 bytes. |
| `cfbreader.go` | Reads the compound file of an .xls file with positional reads. Walks each chain one time into a `[]uint32`. The FAT stays in memory up to 8 MiB. |
| `biffrecords.go` | Cuts a stream into BIFF records. Strings across `CONTINUE`, RK numbers, error text. |
| `xlsglobals.go` | The open pass (sheet list, date system) and the data pass (shared strings, date styles) of the Workbook stream. |
| `xlssheetrows.go` | Turns the cell records of one sheet into rows. A sort window of 1,024 rows. |
| `xlsreader.go` | The .xls side of `Workbook.Rows`. |
| `xlstoxlsx.go` | `XlsToXlsx`, `XlsFileToXlsxFile` and `Workbook.ToXlsx`. |
| `readerror.go` | `ReadError` and its codes. |
| `zipreader.go` | Reads the zip directory (Zip64 too) and the entries. Checks sizes and CRC-32. |
| `xmlscanner.go` | A small pull scanner for XML. It has no DTD and no custom entities. |
| `sheetrows.go` | Builds rows from the sheet XML. |
| `sharedstrings.go`, `readstyles.go`, `readvalues.go` | The shared string table, the date styles, and date, number and escape rules. |
| `openoptions.go` | `OpenOption`, `WithMaxUncompressedBytes` (one budget of bytes for a workbook) and `WithMaxSourceBytes` (the size of the source). |
| `converterror.go` | `ConvertError` and its codes. |
| `textdecode.go` | Changes `utf8`, `latin1` and `utf16le` input to UTF-8 and keeps a split character. |
| `csvparser.go`, `csvtoxlsx.go` | The CSV pull parser, the delimiter detection, the typed cells and `CSVToXlsx`. |
| `jsonscanner.go`, `jsonvalue.go`, `jsontoxlsx.go` | The JSON object scanner, the parser that writes nested values as `JSON.stringify` does, and `JSONToXlsx`. |
| `xlsxtotext.go`, `valuetext.go`, `textoutput.go` | `ToCSV`, `ToJSON`, the text of values, the 64 KiB output buffer and `LazyFile`. |
| `target.go` | The .xlsx side of a conversion: the lazy writer and `SheetOverflow`. |
| `cmd/xlsx-tools` | The `xlsx-tools` command. |
| `bench/read`, `bench/convert` | Read a file or convert it, and print the time and the peak memory. |
| `xlsbuild_test.go` | Test-only writer for .xls files: records, SST, compound files with sector options. A port of `test/support/build-xls.ts` of the npm package. |
| `xls_fuzz_test.go` | `FuzzXLS`. The seeds are the npm fixtures and the builder cases. A failing input goes to `testdata/fuzz`. |

## Rules

1. **No comments in Go code.** Also no doc comments. Write the reason in `memory/` and add a line to `MEMORY.md`.
2. **Keep the output the same as the npm package.** `TestConformance`, `TestReaderConformance` and `TestConvertConformance` must pass. Do not edit `testdata/conformance/<case>/` by hand. See `memory/2026-12-06-byte-exact-with-npm.md`.
3. **Memory must stay flat.** Do not keep rows after the writer writes them. Do not keep a `Row` from the HTML parser after the call. The reader keeps one row. Each thing that the reader keeps for the whole sheet has a measured size, a hard limit and an error. Read `memory/2026-12-14-streaming-reader.md` before you add one. Do not read a whole zip entry into memory. A conversion reads the input in blocks of 64 KiB, writes one row at a time, and waits for `Write` before it reads more. Each buffer for input has a limit and an error. Read `memory/2026-12-14-conversion-and-cli.md` before you add one. The .xls reader does not load the file. Read `memory/2026-12-14-xls-reader.md` before you change it. Walk each chain of the compound file one time. Give each chain a visited bitset. A damaged file must end in a `*ReadError` in linear time.
4. **Use plain `for` loops** in code that runs for each row or each cell. Do not make a new map or slice for each cell.
5. **Return each error.** Wrap it with `%w` when the context helps. Do not panic. Do not ignore an error.
6. **No package-level variables that change.** You can use read-only tables and compiled regular expressions.
7. **Write documents in ASD-STE100 Simplified Technical English.** Short sentences. Active voice. Run the STE linter on each changed Markdown file.
8. **Runtime dependency:** only `golang.org/x/net`.

## Releases

A release is a git tag `vX.Y.Z`. Do not move or delete a tag after you push it: the Go module proxy keeps each version permanently. Write the changes in `CHANGELOG.md` before you make the tag.
