# Instructions for AI agents

This file tells AI coding agents how to work in this repository. The README documents the public API.

## Commands

```sh
go test -race ./...
go vet ./...
GOARCH=386 go vet ./...
gofmt -l .
go mod tidy
go test -run '^$' -bench Export -benchmem
go test -run '^$' -fuzz FuzzXLS -fuzztime 10m
go test -run '^$' -fuzz FuzzTextWorkbook -fuzztime 10m
go test -run '^$' -fuzz FuzzEncryptionInfo -fuzztime 5m
go test -run '^$' -fuzz FuzzFilePass -fuzztime 3m
go test -run '^$' -fuzz FuzzEncryptedXls -fuzztime 5m -fuzzminimizetime 1x
go test -run '^$' -fuzz FuzzWriterHTML -fuzztime 5m
go test -run '^$' -fuzz FuzzCSVToXlsx -fuzztime 5m
go test -run '^$' -fuzz FuzzISODate -fuzztime 2m
go test -run '^$' -fuzz FuzzLegacyDecoders -fuzztime 5m
go test -run '^$' -fuzz FuzzODSRows -fuzztime 10m
go test -run '^$' -fuzz FuzzODSScanner -fuzztime 5m
go test -run '^$' -fuzz FuzzImageHeader -fuzztime 5m
go test -run '^$' -fuzz FuzzChartRange -fuzztime 3m
go test -run '^$' -fuzz FuzzFormula -fuzztime 10m
go test -run '^$' -fuzz FuzzInsertRows -fuzztime 3m
go test -run '^$' -fuzz FuzzWriterFormulaRoundTrip -fuzztime 5m
go test -run '^$' -fuzz FuzzTemplateOpen -fuzztime 10m -fuzzminimizetime=0
go test -run '^$' -fuzz FuzzTemplateSheetXML -fuzztime 10m -fuzzminimizetime=0
go test -run '^$' -fuzz FuzzTemplateParts -fuzztime 10m -fuzzminimizetime=0
go run ./bench/images
go run ./bench/charts
```

Run the first four commands before each commit. `readme_samples_test.go` compiles each `go` block of `README.md` with `go vet`. A block that starts with `package` is a program. A block of only `func` lines without a body is a list of signatures, and the test skips it. A block that starts with `{` is a list of cells. A block with a `func` line that has a body is a set of declarations. Any other block is statements inside a function that returns `error`, so a sample can use `return err`. Each sample can use `writer`, `template`, `sales`, `output`, `file`, `response`, `request` and the type `Order` without a declaration. Write each sample so that it compiles, checks its errors and closes what it opens. Go to `conformance` and run `npm run generate:read` after a change of the reader files or of the npm version. Run `npm run generate:convert` after a change of the conversion files or of `conformance/encoded-samples.mjs`. Run `npm run generate:xls` after a change of the .xls reader files or of `conformance/build-xls.mjs`. Run `npm run generate:text` after a change of the HTML, SpreadsheetML or tab-separated reader files or of `conformance/text.mjs`. Run `npm run generate:decoders` after a change of the decoders or of the npm version. Run `npm run generate` after a change of the writer files or of the image and chart cases (`conformance/image-cases.mjs`, `conformance/image-fixtures.mjs`, `conformance/chart-cases.mjs`). Run `npm run generate:image-header` after a change of the image header parser. Run `npm run generate:chart-range` after a change of the chart range parser. Run `npm run generate:formulas` after a change of the formula reader or of `conformance/formulas.mjs`. Run `node width-corpus.mjs` after an npm bump: it writes `width-corpus.json` and needs the npm checkout as a sibling folder. The conformance tests use the npm package 0.37.0. `conformance/package.json` and `conformance/package-lock.json` hold the pin. Run `npm run generate:template-parts` after a change of `templateparts.go` or of `conformance/template-parts.mjs`. Run `npm run generate:template` after a change of the template files or of `conformance/template.mjs`. It needs the npm checkout as a sibling folder, or `XLSX_TOOLS_TEMPLATE_FIXTURES` with the fixture folder, and it writes `testdata/conformance/template`. `npm run generate` also makes the HTML cases of the writer (`conformance/html-cases.mjs`, `testdata/conformance/html-cases.json`). Run `go run ./tools/genhtmlentities <npm encoding-tables folder> htmlentitytable.go` after a new `html-entities.bin` in the npm package. The tool checks the SHA-256 of the file. `TestCSVWriterConformance` uses the cases in `testdata/csvwriter`. We made them with the npm package 0.26.0. The generator with the npm package 0.37.0 writes the same files. Run `XLSX_TOOLS_PACKAGE=<path of dist/index.js of the npm checkout> node csv-writer.mjs` in `conformance` after a change of the CSV writer or of `conformance/csv-writer.mjs`. Run `XLSX_TOOLS_PACKAGE=<path of dist/index.js of the npm checkout> node write-password.mjs` in `conformance` after a change of the encrypted writer or of `conformance/write-password.mjs`. Run `XLSX_TOOLS_XML=<path of dist/src/xml.js of the npm checkout 0.34.1> node escaped-text.mjs` in `conformance` after a change of an escape, and compare the value with `npmEscapedTextSHA256`. Run `XLSX_TOOLS_PACKAGE=<path of dist/index.js of the npm checkout> node sheet-rules.mjs` in `conformance` after a change of sheet protection, conditional formats or `conformance/sheet-rules-cases.mjs`. Run `XLSX_TOOLS_PACKAGE=<path of dist/index.js of the npm checkout> node rich-text.mjs` in `conformance` after a change of rich text or of `conformance/rich-text-cases.mjs`. Run `XLSX_TOOLS_PACKAGE=<path of dist/index.js of the npm checkout> node comments.mjs` in `conformance` after a change of comments or of `conformance/comments-cases.mjs`. `gofmt -l .` must print nothing. `go mod tidy` must not change `go.mod` or `go.sum`.

## Structure

| File | Function |
|---|---|
| `writer.go` | The public writer: `NewWriter`, `CreateFile`, `Options`, `Compression`, `WriteRows`, `WriteValues`, `AddSheet`, `Close`, `Abort`, `Escape`. `WriteValues` copies each `[]Value` into a reused `[]Cell` and calls the layout, so the bytes equal those of `WriteRows`. |
| `callgate.go` | `stopState`: the stop flag, the cause and the commit point that `Writer`, `CSVWriter` and `TemplateWriter` share. |
| `callcounter.go` | `callCounter` of `Writer` and `CSVWriter`: a count of running calls, not a busy flag, because callbacks call the writer again. Exactly one side cleans up after a stop. |
| `writergate.go`, `csvwritergate.go` | `Abort`, the start and the end of each call, and the cleanup after a stop. Each public call sets `result = errCallDidNotReturn` before `defer w.leave(&result)`, so that `leave` sees a panic. `fail` uses `abortLocked`, not `Abort`. |
| `convert.go` | `Convert`: all tables in one HTML string to one sheet. |
| `workbook.go` | Writes the sheet XML row by row into a zip. Column widths, row heights, merges, the row limit, the sheet state and the `bookViews` of the first visible tab. |
| `asyncwriter.go` | `sheetSink`: the writer of the sheet entry. `syncWriter` (default) writes in the goroutine of the caller. `asyncWriter` (`Options.Async`) compresses the sheet in a second goroutine. |
| `protection.go` | `SheetProtection`, its check, the attributes of `<sheetProtection>` and the hash of the sheet password. |
| `protectedstyles.go` | The type `Lock`, the unlocked styles and the `dxfs` list of `styles.xml`. |
| `sheetrules.go` | The sheet options of protection and conditional formats, and which sheet gets them. |
| `conditionalformats.go` | The public types and constructors of conditional formats. |
| `conditionalplan.go` | The checks, the limits and the messages of conditional formats. It copies the rules one time. |
| `conditionalxml.go` | The `<conditionalFormatting>` elements and the limit of the workbook. |
| `richtext.go` | `TextRun`, `Run`, `RichText`, the check of the runs and the list of runs of one cell. |
| `richxml.go` | The XML of a rich text cell, the font of a run and the row height of larger sizes. |
| `comments.go` | `CommentNote`, `Comment`, `RichComment`, the check of a note and the limits of comments. |
| `commentsheet.go` | The comments of one sheet: the XML, the VML boxes, the anchors that wait for the row heights and the authors. |
| `workbookcomments.go` | The count limits of comments, their parts, and the relationships of a sheet. |
| `textspool.go` | The spool of the drawings and the comments: a buffer, then a temporary file, encrypted with a password. |
| `htmlruns.go` | The format tags of an HTML cell with the option `RichText`. |
| `templatefonts.go` | The fonts of the styles of a template, for the runs. |
| `styles.go` | Stores each different style one time and writes `styles.xml`. |
| `features.go` | Rules for formulas, links and dropdown lists. |
| `objects.go` | `WriteObjects`, `Formula` and `Link`. |
| `mergelist.go` | Merged cells in 12 bytes each, with a limit. |
| `layout.go` | Puts cells into columns. Keeps open rowspans between chunks. |
| `htmlrows.go` | Reads `<tr>`, `<td>` and `<th>` of the HTML input of the writer with the tokenizer and the table rules of the HTML reader (`htmlTableTracker`). It does not make a DOM. `parseHTMLText` (strings) finds a fragment as the npm package does. `parseHTMLRows` (a reader) finds it from the first table tag that the tokenizer gives. |
| `htmltagscanner.go` | `tableTagScanner`: the scan for the first table tag of an HTML string, with the same rules as the regular expression of the npm package `src/html-rows.ts`. |
| `css.go` | Reads the `style` and `class` attributes. |
| `cells.go`, `isodate.go`, `value.go` | Cell types, numbers, dates and true/false values. `isodate.go` scans ISO text. A `Z` or an offset is valid only after a time, with hours 0 to 23 and minutes 0 to 59. The writer and the readers give the UTC clock time and never use the zone of the computer. |
| `collect.go` | `Collect`: puts the rows or objects of an iterator in a slice, with a limit (`CodeLimit` past it). |
| `xml.go`, `jsparse.go` | XML escape, cell references, and number and text rules that copy JavaScript. |
| `reader.go` | The public reader: `ReadRows`, `ReadObjects`, `OpenWorkbook`, `OpenWorkbookReader`, `OpenWorkbookStream`, `Workbook`, `ReadOptions`. It finds the format and gives the work to the .xlsx, the .xls or a text reader. It applies `WithMaxCells`. |
| `sourcedetect.go` | Finds .xlsx, .xls, HTML, SpreadsheetML, tab-separated text and old BIFF from the first 65,536 bytes. It finds the encoding in this order: byte order mark, `WithEncoding`, `<meta charset>` or XML declaration, sniff. It works on UTF-16 units of the head, as the npm code does on a JavaScript string. |
| `textencoding.go` | The text encoding names (`textEncoding` is a string such as `utf8`, `utf16le` or `shift_jis`), the windows-1252 table, `viewDecoder` (the decoder of a byte range for the tokenizers). The UTF-8 decoder with the WHATWG replacement rule, and the UTF-8 sniff. |
| `textfile.go` | `rangeReader` (blocks of 64 KiB of a byte range, counted against the budget), `textFile`. Also the transcode of UTF-16 and multi-byte text (Shift_JIS, EUC-JP, GBK, GB18030, Big5, EUC-KR) to UTF-8. The transcode uses memory up to 1 MiB of input, else a temporary file, and removes the file on each error and on `Close`. Single-byte text makes no file. |
| `htmltokenizer.go`, `htmlentities.go`, `htmlentitytable.go` | The HTML tokenizer with a bounded buffer. It has the rules for references: legacy names, the attribute rule, numeric references without a semicolon and a hold-back of 33 bytes. It has the table of 2,231 named references. `tools/genhtmlentities` makes the table from `encoding-tables/html-entities.bin` of the npm package. It loads at the first use. |
| `htmltablerows.go` | The table rules (`htmlTableTracker`), the cell text builder and the rows of one table. |
| `htmlnumberformats.go` | CSS classes, `mso-number-format` and the kind of a number format. |
| `htmlreader.go` | The HTML pre-pass (a byte range for each table) and the HTML side of `Workbook.Rows`. |
| `spreadsheetml.go` | The SpreadsheetML pre-pass (sheets, states, styles), the rows handler and `excelSerialFromISOText`. |
| `tsvreader.go`, `textcelltyping.go` | The tab-separated reader (it uses `csvparser.go`) and the types of HTML and tab-separated cells. |
| `cfbreader.go` | Reads the compound file of an .xls file with positional reads. Walks each chain one time into a `[]uint32`. The FAT stays in memory up to 8 MiB. |
| `officepassword.go` | The password rules, the key derivation and the verifier of agile and standard encryption. |
| `encryptioninfo.go` | The parser of the `EncryptionInfo` stream and its limits. |
| `encryptedsource.go` | `encryptedSource`: an `io.ReaderAt` of the decrypted package. The integrity check at open and the table of block hashes. |
| `cfbstream.go` | Positional reads of one stream of a compound file, as runs of sectors. |
| `cfbwriter.go` | Writes a compound file (version 3) as a stream: header, DIFAT, FAT, directory, mini FAT and streams. |
| `encryptionwriter.go` | The password rules of the output, the keys, the `EncryptionInfo` stream and the data space streams. |
| `encryptedsink.go` | `encryptedSink`: encrypts the package into a temporary file and writes the compound file at the end. |
| `spoolcipher.go` | AES-256-CTR for the temporary files of pictures and drawings. |
| `xlsencryption.go`, `xlsdecryptor.go` | The `FILEPASS` record, the RC4 keys and the decryption of the Workbook stream. |
| `biffrecords.go` | Cuts a stream into BIFF records. Strings across `CONTINUE`, RK numbers, error text. |
| `xlsglobals.go` | The open pass (sheet list, date system) and the data pass (shared strings, date styles) of the Workbook stream. |
| `xlssheetrows.go` | Turns the cell records of one sheet into rows. A sort window of 1,024 rows. |
| `xlsreader.go` | The .xls side of `Workbook.Rows`. |
| `xlstoxlsx.go` | `XlsToXlsx`, `XlsFileToXlsxFile` and `Workbook.ToXlsx`. |
| `readerror.go` | `ReadError` and its codes. |
| `zipreader.go` | Reads the zip directory (Zip64 too) and the entries. Checks sizes and CRC-32. |
| `xmlscanner.go` | A small pull scanner for XML. It has no DTD and no custom entities. It limits the depth to 256 and refuses a lone surrogate reference. It reports the byte offsets of a tag and decodes raw text for windows-1252. It skips a `Table` element with a quote-aware search. |
| `xmlchars.go` | `xmlCharChecker`: the strict scanner (template path only) checks each read for bytes that are not UTF-8 and for characters that XML does not allow. It keeps at most 3 bytes between reads. The scanner runs the bytes before the problem, so the first problem in byte order gives the error. The readers do not use it. `xmlstrict.go` has the strict rules of the template scan. They cover references, `<` in attribute values, `]]>`, comments and processing instructions. They also cover the XML declaration, namespace declarations, the expanded names of attributes and the name characters of XML 1.0 Fifth Edition. |
| `entrydamage.go` | `preferDamage`: after a content error of a zip entry, reads the rest of the entry. A `CodeBadZip` error from the rest replaces the content error. The consumers are `scanArchivePart`, `Workbook.scanPart` and the sheet rows of `readFormatRows`. |
| `sheetrows.go` | Builds rows from the sheet XML. |
| `zipraw.go`, `zipwriterraw.go` | `validateForRawCopy` checks a zip file for a raw copy: repeated names, unsafe names, Zip64, encryption, shared bytes. `rawChunks` reads an entry in blocks of 64 KiB. It reuses one buffer between the calls of the callback. The callback must copy the chunk, or finish with it, before it returns. A writer that works in the background must copy the chunk. A raw copy refuses an entry name that is not valid UTF-8. `copyRawZipEntry` copies the compressed bytes into a `zip.Writer` with `CreateRaw`. |
| `xmlrewriter.go` | `rewriteXML`: copies an XML part and changes only what a handler names (attributes, content, a whole element, text before or after a tag). It keeps a window of the input and a 64 KiB output buffer. A held tag can have at most 4,194,304 characters after it (`CodeLimit`). `keepHeld` keeps the held tag for one more event. `dropHeld` removes the text between the held tag and the tag of the event. After an output error, the next step of the scan returns that error. |
| `formulainsert.go` | `compileFormulaWithPrefixes` data, `newRowInsertPlan` and `insertRows`: the rule of a row insert for the references of a formula. `TestInsertRowsMatchesTheNpmCorpus` reads `testdata/conformance/formula-insert-rows-corpus.json`, a copy of the npm test corpus. |
| `jslower.go` | `jsToLower` gives the lower case of JavaScript (`İ` and the final sigma). The keys of zip entry names use it, so Go and npm refuse the same repeated names. |
| `formularefs.go` | The formula tokenizer (`compileFormula`), the shift of a shared formula (`appendShifted`), the R1C1 converters (`r1c1ToA1`, `r1c1RangeToA1`) and the limits. It works on bytes, and it never panics. |
| `arrayareas.go` | The array range parser and the array rules of the writer and the readers. A segment tree over the 16,384 columns holds the state of one sheet. |
| `sheetformulas.go` | The `.xlsx` side of `ReadOptions.Formulas`: plain, shared and array formulas, the table of shared masters (65,536 entries, 32 MiB, 320 bytes each) and its eviction lists. It runs only for a read with `Formulas`. |
| `smlformulas.go` | The SpreadsheetML side: `ss:Formula` and `ss:ArrayRange`. |
| `sharedstrings.go`, `readstyles.go`, `readvalues.go` | The shared string table, the date styles, and date, number and escape rules. |
| `openoptions.go` | `OpenOption`, `WithEncoding` (a label that the reader does not know is an error at once), `WithMaxUncompressedBytes` (one budget of bytes for a workbook). `WithMaxSourceBytes` (the size of the source). `WithMaxTextBytes` and `WithMaxTextChars` give one counter of cell text for a workbook. `WithMaxCells` gives one counter of cell slots for a workbook. |
| `limits.go` | The default limits and `cellAllowance`, the cell counter of the writer for HTML, `CSVToXlsx` and `JSONToXlsx`. Read `memory/2026-12-23-default-limits.md`. |
| `converterror.go` | `ConvertError` and its codes. |
| `templateerror.go`, `templateoptions.go` | `TemplateError` and its nine codes. `TemplateOptions`, `TableArea`, `CellArea`, and the template defaults of the open limits (64 MiB source, 256 MiB inflated) unless the caller passes `WithMaxSourceBytes` or `WithMaxUncompressedBytes`. |
| `templateparts.go` | The rewrites of the parts that are not the area sheet: content types, workbook relationships, workbook, styles, tables, charts, drawings, and `styleDeriver`. |
| `templatesheetfill.go` | `sheetFill` (the handler of the area sheet) and `sheetRun` (`iter.Pull` over `rewriteXML`). `sheetRun.close` must run on each path of a writer. |
| `templatewriter.go` | `TemplateWriter`, `TemplateAreaWriter`, `NewWriter`, `CreateFile`, the plan cache (8 plans) and the stop of open writers by `Template.Close`. |
| `templateareafill.go` | The area row of one area: key lookup, the keep rule, `WriteObjects`, `WriteRows`, `WriteValues` and the HTML input. |
| `templateoutput.go` | The zip of the output: raw copy of entries, rewritten entries, and the async sink of the large sheet entry. |
| `textdecode.go` | The decoder of CSV input. It changes each supported encoding to UTF-8 and keeps a split character. |
| `csvparser.go`, `csvtoxlsx.go` | The CSV pull parser, the delimiter detection, the typed cells and `CSVToXlsx`. A byte order mark in the first 3 bytes wins over `Encoding`. |
| `jsonscanner.go`, `jsonvalue.go`, `jsontoxlsx.go` | The JSON object scanner, the parser that writes nested values as `JSON.stringify` does, and `JSONToXlsx`. |
| `xlsxtotext.go`, `valuetext.go`, `textoutput.go` | `ToCSV`, `ToJSON`, the text of values, the 64 KiB output buffer and `LazyFile`. |
| `csvwriter.go` | `NewCSVWriter`, `CreateCSVFile`, `CSVWriterOptions`, `CSVSummary`. It uses `csvFieldWriter.writeRow` and `textOutput` of `XlsxToCSV`, so the text of a value is the same. It checks the row length first. `textOutput.written` counts the bytes. |
| `internal/outfile` | Each output path: a temporary file in the same folder, and a rename at the end. A failed export keeps the old file. |
| `target.go` | The .xlsx side of a conversion: the lazy writer, `SheetOverflow` and the refusal of `Options.SheetState`. |
| `imageheader.go` | The streaming parser of PNG, JPEG and GIF headers. It never decodes pixels. The messages are the table of `src/image-header.ts` of the npm package. |
| `imagetypes.go` | `ImageSource`, `Image`, `ImageValue`, `ImageError`, `WorkbookLimitError` and the image options. |
| `imagestore.go` | The temporary spool, SHA-256 dedupe, the limits, the caches of sources, the data URI decoder. `cancel` stops all writes before `Abort` closes the files. |
| `imagecells.go` | Resolves the pictures of a row before the layout. `AddImage`. The cell reference parser. The HTML `width` and `height` rules. |
| `drawing.go` | The pixel math, the anchor XML, the anchors of a sheet and the relationship parts. |
| `workbookimages.go` | The part of `workbook` for pictures and drawings. It has the row height, the anchors and the drawing and media entries. It also has the zip byte counter, the entry limit, the entry budget (also for charts) and the compressor levels. `createEntry` sends all entries to the fast cache when `Options.Compression` is `CompressionFast`. The drawing folder (`xlsx-tools-drawings-*`) does not need an image store. |
| `charttypes.go` | `Chart`, `ChartSeries`, `ChartError` and its codes. The range parser (`parseChartReference`) and the option checks (`resolveChart`). The messages are the npm messages. |
| `chartpart.go` | Writes `xl/charts/chartN.xml` from a resolved chart and the size of its data sheet. No cached values. |
| `chart.go` | `AddChart`. The map from key to column for each sheet, with the 1,048,576-unit limit for the workbook and the ambiguous-key rule. |
| `workbookcharts.go` | The part of `workbook` for charts. It has the data sheet lookup, the limits and the chart anchor. It writes the chart parts when the sheet of the chart closes. |
| `odspackage.go`, `odsindex.go` | Find `content.xml` in the zip and refuse other OpenDocument types. One pass at open gives the name, the state and the byte range of each sheet. |
| `odsscanner.go` | The namespace-aware XML scanner with an exact token limit. |
| `odsreader.go`, `odscontent.go` | The byte ranges of the sheets, from the zip or from one temporary file. |
| `odsrows.go`, `odstext.go`, `odsvalues.go` | The rows with their repeats, the text of a cell, and the values of the attributes. |
| `ods_conformance_test.go`, `conformance/ods.mjs`, `ods_rows_fuzz_test.go` | The comparison with the npm package, and `FuzzODSRows`. |
| `cmd/xlsx-tools` | The `xlsx-tools` command. `--encoding <label>` sets `WithEncoding` for text input and `CSVToXlsxOptions.Encoding` for CSV input. |
| `bench/read`, `bench/convert` | Read a file or convert it, and print the time and the peak memory. |
| `xlsbuild_test.go` | Test-only writer for .xls files: records, SST, compound files with sector options. A port of `test/support/build-xls.ts` of the npm package. |
| `encryptedbuild_test.go` | Test-only builder of files with a password. |
| `encrypted_read_test.go`, `xls_encrypted_test.go`, `encryption_info_test.go`, `encrypted_memory_test.go`, `conformance/password.mjs` | Tests of files with a password, the fuzz targets `FuzzEncryptionInfo`, `FuzzFilePass` and `FuzzEncryptedXls`, and the comparison with the npm package. |
| `encrypted_write_test.go`, `encrypted_write_paths_test.go`, `encrypted_write_memory_test.go`, `encrypted_write_support_test.go` | Tests of the writer with a password. |
| `encrypted_write_conformance_test.go`, `conformance/write-password.mjs`, `testdata/write-password` | The bytes of npm and the two-way open. `XLSX_TOOLS_PACKAGE=<dist/index.js>` also runs the open of Go files with npm. |
| `sheet_protection_test.go`, `conditional_formats_test.go` | Tests of sheet protection and conditional formats. |
| `sheet_rules_conformance_test.go`, `conformance/sheet-rules.mjs`, `testdata/sheet-rules` | The parts and the error messages of npm for both features. |
| `rich_text_test.go`, `rich_text_memory_test.go` | Tests of rich text. |
| `rich_text_conformance_test.go`, `conformance/rich-text.mjs`, `conformance/rich-text-cases.mjs`, `testdata/rich-text` | The parts of npm for rich text. |
| `rich_text_excel_test.go`, `conformance/excel/check-rich-text.ps1` | `XLSX_RICHTEXT_FIXTURES=<folder> go test -run TestWriteExcelRichTextFixtures` writes the files. The script opens them in Excel and compares each part. |
| `comments_test.go`, `comments_memory_test.go` | The behaviour, the limits, the temporary files and the memory of comments. |
| `comments_conformance_test.go`, `conformance/comments.mjs`, `conformance/comments-cases.mjs`, `testdata/comments` | The parts of npm for comments. |
| `comments_excel_test.go`, `conformance/excel/check-comments.ps1` | `XLSX_COMMENT_FIXTURES=<folder> go test -run TestWriteExcelCommentFixtures` writes the files. The script opens them in Excel and compares the comments. |
| `sheet_protection_excel_test.go`, `conditional_formats_excel_test.go` | `XLSX_PROTECTION_FIXTURES=<folder>` and `XLSX_CONDITIONAL_FIXTURES=<folder>` with `go test -run FixturesForExcel` write files and `manifest.json`. Check them with `test/excel/check-protection.ps1` and `check-conditional.ps1` of the npm checkout. |
| `encrypted_write_excel_test.go` | `XLSX_PASSWORD_FIXTURES=<folder> go test -run TestWriteExcelPasswordFixtures` writes files and `manifest.json` for a check in Excel. |
| `xls_fuzz_test.go` | `FuzzXLS`. The seeds are the npm fixtures and the builder cases. A failing input goes to `testdata/fuzz`. |
| `reader_fuzz_time_test.go` | The time limits of `FuzzXLS`, `FuzzTextWorkbook`, `FuzzXlsxWorkbook`, `FuzzFormula` and `FuzzCSVToXlsx`: 5 seconds of CPU time and 10 seconds of clock time for one run. An input fails only when four runs are slow. A slow first run goes to the file in `TEMPLATE_FUZZ_SLOW_FILE`. |
| `text_fuzz_test.go` | `FuzzTextWorkbook` and `TestTextWorkbookMutants`. The seeds are the files in `testdata/read/text/files`. It also seeds one HTML, one tab-separated and one SpreadsheetML file for each encoding, and a second input picks `WithEncoding`. The test opens each input with `WithMaxCells`, because a row of far-right cells makes a large output by design. |
| `image_header_test.go`, `image_test.go`, `image_security_test.go`, `image_review_test.go`, `image_memory_test.go`, `image_conformance_test.go` | Tests of the pictures. `FuzzImageHeader` has the seeds of the builders and of the npm corpus. `TestHeaderVerdictsMatchNpm` reads `testdata/conformance/image-header-corpus.json` (npm verdicts for 6,215 inputs). The 62 cases `image-*` of `TestConformance` compare the parts byte for byte, with the fixtures in `testdata/conformance/_fixtures` and the counts in `_results`. |
| `bench/images` | 1,000,000 rows with 10,000 different thumbnails, and the same rows without pictures. It prints the time and the peak memory. |
| `chart_test.go`, `chart_security_test.go`, `chart_review_test.go`, `chart_memory_test.go`, `chart_identity_test.go` | Tests of the charts. `chart_identity_test.go` pins the hashes of workbooks without charts from version 0.10.0. |
| `chart_range_test.go` | `TestChartRangeVerdictsMatchNpm` reads `testdata/conformance/chart-range-corpus.json` (npm verdicts for 29,681 inputs). `FuzzChartRange` compares the parser with a regular expression port of the npm parser. |
| `chart_conformance_test.go`, `conformance/chart-cases.mjs` | The 54 cases `chart-*` of `TestConformance` compare every part with the npm package, byte for byte. |
| `chart_excel_test.go`, `conformance/excel/check-charts.ps1` | `XLSX_CHART_FIXTURES=<folder> go test -run TestWriteExcelChartFixtures` writes the files. The script opens them in Excel through COM and checks the chart type, the series and the points. It does not run with `go test`. |
| `escaped_text_test.go`, `escaped_text_excel_test.go`, `conformance/excel/check-escaped.ps1` | The `_xHHHH_` escape in each place. `XLSX_TEXT_FIXTURES=<folder> go test -run TestWriteExcelTextFixtures` writes the files, and the script compares the texts in Excel. |
| `bench/charts` | 1,000,000 rows with and without 4 charts. It prints the time and the peak memory. |
| `text_conformance_test.go`, `conformance/text.mjs`, `conformance/encoded-samples.mjs` | The npm package 0.27.0 makes the expected rows and error codes. The generator has the hostile cases and the cases for each encoding: declared, set with `encoding`, byte order mark against declaration, option against declaration, unsupported labels. |
| `html_entities_test.go`, `html_conformance_test.go`, `html_fuzz_test.go`, `conformance/html-cases.mjs` | Tests of the references, the hold-back of 33 bytes, the table tag scanner and the writer rules. The rows must not depend on the chunk size. `TestConformance` runs the HTML cases of the writer with the npm package 0.27.0. `FuzzWriterHTML` checks the chunk size on random HTML. |
| `formulas_conformance_test.go`, `conformance/formulas.mjs` | `TestFormulaConformance` compares the formula values of the files in `testdata/formulas/files` with the npm package 0.27.0. The files include the Excel fixtures and the hostile cases. |
| `formulas_read_test.go`, `formularefs_test.go`, `formulas_parity_test.go`, `formulas_write_test.go` | Unit tests of the tokenizer, the readers, the text of Excel and the writer. |
| `formulas_safety_test.go` | The limits, and the heap tests. They check the live heap after a garbage collection, not a peak. |
| `formulas_fuzz_test.go`, `formulas_writer_fuzz_test.go` | `FuzzFormula`, `TestFormulaMutants` and `FuzzWriterFormulaRoundTrip`. |
| `writer_sync_test.go` | Tests of `Options.Async`: same SHA-256 on both paths, goroutine counts, errors, `Abort`, heap and allocations. |
| `collect_test.go`, `date_zone_test.go`, `isodate_test.go` (`FuzzISODate`), `sheet_state_test.go`, `writer_reuse_test.go`, `writer_alloc_test.go` | Tests of `Collect` (limit, temporary files, heap). Tests of the UTC clock time in several zones (`time.Local` swaps). Tests of the sheet state, of the reuse of row slices and of the allocations of `WriteRows`. |
| `conformance/zone-dates.mjs` | The date texts with `Z` and offsets that the read, text and convert generators share. The sheet state cases are in `testdata/conformance/cases.json`. |
| `writer_values_test.go`, `writer_compression_test.go` | `TestWriteValuesGivesTheBytesOfWriteRows` compares the bytes of `WriteValues` with those of `WriteRows` in many cases, with sync and async. Tests of the reuse, the allocations and the heap of `WriteValues`. `TestDefaultCompressionKeepsTheBytesOfVersion0150` pins three hashes from 0.15.0. Tests of `CompressionFast` and of a bad value. |
| `memory_limits_test.go` | Tests of the width sample budgets, the JSON value limit and the live heap of wide CSV, JSON and .xlsx conversions. |
| `columnwidth.go`, `eastasianwidth.go` | The width rules and the Unicode 16.0 East Asian Width table. |
| `width_conformance_test.go` | The width-* cases and `TestWidthRulesMatchNpm`. `conformance/width-corpus.mjs` writes `width-corpus.json`. It needs the npm checkout as a sibling folder. Run it with `node width-corpus.mjs` after an npm bump. |
| `legacydecoder.go` | The decoders for Shift_JIS, EUC-JP, GB18030 (and GBK), Big5, EUC-KR and the single-byte encodings. They append UTF-8, hold at most 3 bytes between calls, and check the output bound once each call. |
| `legacytable.go`, `legacytables.go` | The table inflate code and the generated tables (`go run ./tools/gentables <npm encoding-tables folder> legacytables.go`). |
| `legacylabels.go`, `legacyencodings.go` | The 224 WHATWG labels, the 37 names and the lookup. |
| `legacydecoder_test.go` | The tests of the decoders against the npm vectors in `testdata/conformance/_decoders` (made by `conformance/decoders.mjs`), and `FuzzLegacyDecoders`. |
| `encoding_test.go`, `text_encoding_memory_test.go`, `csv_fuzz_test.go` | The tests of `WithEncoding` and of the temporary files, the heap tests for 64 MB Shift_JIS files, and `FuzzCSVToXlsx`. |
| `text_safety_test.go`, `text_reader_test.go`, `max_cells_test.go`, `xml_scanner_test.go`, `xlsx_hardening_test.go` | Tests of the text readers, the limits, the memory and the XML scanner. |

## Rules

1. **No comments in Go code.** Also no doc comments. Write the reason in `memory/` and add a line to `MEMORY.md`.
2. **Keep the output the same as the npm package.** `TestConformance`, `TestReaderConformance` and `TestConvertConformance` must pass. Do not edit `testdata/conformance/<case>/` by hand. See `memory/2026-12-06-byte-exact-with-npm.md`.
3. **Memory must stay flat.** Do not keep rows after the writer writes them. Do not keep a `Row` from the HTML parser after the call. The reader keeps one row. Each thing that the reader keeps for the whole sheet has a measured size, a hard limit and an error. Read `memory/2026-12-14-streaming-reader.md` before you add one. Do not read a whole zip entry into memory. A conversion reads the input in blocks of 64 KiB, writes one row at a time, and waits for `Write` before it reads more. Each buffer for input has a limit and an error. Read `memory/2026-12-14-conversion-and-cli.md` before you add one. The .xls reader does not load the file. Read `memory/2026-12-14-xls-reader.md` before you change it. Walk each chain of the compound file one time. Give each chain a visited bitset. A damaged file must end in a `*ReadError` in linear time. The writer keeps no picture bytes in memory. Read `memory/2026-12-15-images.md` before you change the pictures. Read `memory/2026-12-15-charts.md` before you change the charts. Read `memory/2026-12-16-read-formulas.md` before you change the formula reader or the array rules. A chart waits as a small description (numbers, not caller text) until its sheet closes. The writer never puts a caller string into a formula element. Every file handle closes on every path, and `imageStore.cancel` runs before each close. The text readers (HTML, SpreadsheetML, tab-separated text) read a byte range in blocks of 64 KiB. Read `memory/2026-12-14-text-workbooks.md` before you change them. A hostile file must cost memory and time that follow its size, not its structure. Never scan the last character of a growing string in a loop, and never search from each `&` or `:` to the end of a text.
4. **Use plain `for` loops** in code that runs for each row or each cell. Do not make a new map or slice for each cell.
5. **Return each error.** Wrap it with `%w` when the context helps. Do not panic. Do not ignore an error.
6. **No package-level variables that change.** You can use read-only tables and compiled regular expressions.
7. **Write documents in ASD-STE100 Simplified Technical English.** Short sentences. Active voice. Run the STE linter on each changed Markdown file.
8. **No runtime dependency.** The library uses only the standard library.

## Releases

A release is a git tag `vX.Y.Z`. Do not move or remove a tag after you push it: the Go module proxy keeps each version permanently. Write the changes in `CHANGELOG.md` before you make the tag. Run the template fuzz gate of `memory/2026-12-20-template-fuzz-gate.md` before a release that changes the template code. Before a release that changes library code, run the cost guard against v0.19.1. The report of the release commit must exist before the tag. Name the version that brought the cost of each FAIL, and write an answer to each NOT CLEAR row, before the tag. Measure one time. Do not start a second run to find a cause. A cost that the published version has, and that does not grow, does not hold a release. Compare the growth with the previous release and with the accepted number against v0.19.1. A NOT CLEAR row with a mean above +4% against the previous release is a new cost. A new cost above 4% needs a saving or the answer of the owner. A release can go without the guard only when its diff does not change the measured code and the reviewer agrees in writing. Do not move the base. Set `fallbackVersion` in `cmd/xlsx-tools/main.go` to the new version in the same commit.
