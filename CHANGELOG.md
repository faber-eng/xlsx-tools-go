# Changelog

## 0.28.3 (2027-01-01)

### Fixed

- **A date that Excel cannot store no longer becomes an empty cell.** A `Date` before 1900-03-01 or after 9999-12-31 is now text such as `1899-06-01`, as the README says. Before, the cell was empty and there was no error. If your data has such dates, for example dates of birth, check the files that you made. The zero `time.Time` stays an empty cell.
- **A wrong value in a style no longer damages the file.** `TextAlign`, `BorderStyle` and `FontSize` now give an error for a value that Excel does not know. Before, the writer put the value into the file without a check. If your program takes these values from users, update now.
- `SkipRows` skips all its rows after a cell with a rowspan. Before, it stopped at the last row of the rowspan, so the next row could be too high in the sheet. Check your files if you use `SkipRows` below a cell with a rowspan.
- A header row after `SkipRows` inside a rowspan keeps the column types and formats of the header.
- **A damaged sheet no longer loses a row without an error.** When the start or the end tag of a row is missing or has a wrong name, the reader now gives `CodeBadXML`. Before, it could drop the row or give it a wrong number. This applies to `.xlsx` and SpreadsheetML files.
- An `.xlsx` row or cell with an extension list (`extLst`) keeps its values, also when the list has elements with the names of rows or cells.
- A number in a cell can have each white space of JavaScript around it, as in the npm package. An example is a no-break space. Before, the reader gave `CodeBadValue`.
- A zip directory that ends too early gives `CodeBadZip`, also when the name of its last entry is too long. Before, it gave `CodeLimit`.
- The README table of differences from the npm package had two wrong rows. The npm package also puts quotes around a number that contains the CSV delimiter, and it also keeps a year below 100. The table has six new rows.

### Changed

- **`Int` past 2^53 (9,007,199,254,740,992), or below -2^53, now makes a text cell with all the digits.** Before, it made a number with other last digits, for example for a 19-digit ID. Excel functions such as `SUM` ignore a text cell. To keep the number, use `Number(float64(id))`. This applies to rows, formula results, templates and `NewCSVWriter`. A CSV file now has all the digits. `AsNumber` returns false for such a value, and `AsText` gives the digits. A conditional format gives an error for it. A plain Go integer in `WriteObjects` was already text.
- The conformance tests now use the npm package 0.39.1.

## 0.28.2 (2026-12-30)

### Fixed

- The reader of `.xls` files needs less processor time for a long sheet without row blocks. Before, it could move up to 1,024 rows in memory for each new row. A file from Excel has row blocks, so it is not affected. The rows and the errors stay the same.

## 0.28.1 (2026-12-29)

### Fixed

- A date in the last 8 milliseconds of the year 9999 is now a date. Before, `9999-12-31 23:59:59.999` came back as the number 2958465.9999999884. Databases often use this value for "no end date".
- In a file with the 1904 date system, a cell with a date format and a value after 9999-12-31 now gives the number. Before, it gave a date with a year of 5 digits, such as 10004-01-01. This is the same rule as for the 1900 date system.
- A text of a date after 9999-12-31 23:59:59.999, such as `9999-12-31T24:00:00`, now stays text in each file format. Before, a reader could give a date in the year 10000, or a number. With `SerialDates`, a date cell of an `.ods` or SpreadsheetML file still gives its serial number.
- A read stops at once when it goes past a limit, for example `WithMaxTextBytes`. Before, it gave the same error, but it read the rest of the sheet first.
- The README gave the wrong code and unit for the limit of a tag, a text or a comment in XML. The code is `CodeLimit`, and the limit is 1,048,576 characters.
- With `Async`, `Abort` in the `Write` method of the output no longer waits for ever. The cleanup runs directly after `Write` returns.
- A panic of the `Logger` during a stop no longer leaves a temporary file. The cleanup runs first, and then the panic goes on.
- When `Close` cannot remove its temporary pictures, an output with `CloseWithError` now gets the error. Before, the reader of a pipe could wait for ever.
- `Abort` of a template writer at the moment when `Close` completes no longer gives the reader of a pipe an error. Before, `Close` could report success and the reader an error.
- `Abort(cause)` after a good `Close` no longer writes "Export stopped" to the `Logger`.
- The README said that `Abort` never waits. With `Async`, it waits for the current `Write` of the output. So the output gets no bytes after `Abort`.

### Changed

- **`WriteRows(nil)` and the other empty writes after `Close` now give an error.** Before, `Writer` and `CSVWriter` did nothing. A write with rows always gave this error.
- **A damaged file that also goes past a limit can now give `CodeLimit`.** Before, it gave `CodeBadZip`. If your code looks for `CodeBadZip` to find a damaged file, look for `CodeLimit` also. Without a limit error, a damaged part still gives `CodeBadZip`.
- The conformance tests now use the npm package 0.38.1.

## 0.28.0 (2026-12-28)

### Fixed

- `Convert` calls the `CloseWithError` method of the output for each error. Before, it did not call it when the last step failed, for example on a full disk. A reader of an `io.Pipe` could then wait for the rest of the file.
- A template that closes during a fill gives a `*ReadError` with `CodeClosed` and the text "The template is closed" in each call. Before, a call could also say that the workbook is closed or that the writer is busy.

### Changed

- **A cell that shows an amount of time, such as 36 hours with the format `[h]:mm`, now gives the number of days.** Before, it gave a date in 1900. 36 hours is `1.5`, and hours are the value times 24. This is the value that Excel keeps. It applies to a number format with `[h]`, `[m]` or `[s]` and no year or day, in each file format. In an `.ods` file, the reader now reads the style of the cell to find this. A cell with a time of day, such as `h:mm`, still gives a date.
- **`<br>`, `<p>`, `<div>` and `<li>` in a cell now start a new line, in each function that writes a table from HTML.** Before, `one<br>two` gave `onetwo`. To keep the text on one line, use a space in place of the tag.
- **A read of an `.ods` file with too many styles now fails with `CodeLimit`.** The limits are 131,072 cell styles and 65,536 number formats for each part of the file. The names of the styles also have a limit of 4,194,304 characters together. The reader needs the styles to find a duration. With `SerialDates`, such a file opens as before.
- **The HTML reader now ends a line at `</p>`, `</div>` and `</li>`.** Before, `<p>a</p>b` in a cell gave `ab`. Now it gives two lines, as in a browser.
- **The row height now counts the lines of a text with line feeds.** Before, a row without fixed column widths had the height of one line, so Excel hid the other lines. This also changes rows that do not come from HTML. A line in such a text now has 1.375 times the font size, so Excel shows the last line completely.
- **A date before 1904 in a SpreadsheetML file with the 1904 date system is now a date.** Before, 1902-05-05 gave the number -606. With `SerialDates`, it still gives -606, the serial number of that system.
- **A tag, a text or a comment with more than 1,048,576 characters in an XML part of a workbook always fails with `CodeLimit`.** Before, it failed with `CodeBadXML`, or the reader read it. This depended on where a block of the file ended. If your code looks for `CodeBadXML` to find such a file, look for `CodeLimit` also.
- More than 65,490 different cell styles now cause a `*WorkbookLimitError` with the code `LIMIT`. Before, this was a plain error. The message is the same.
- After an `Abort` during a call of a `TemplateWriter`, a write call from a callback returns the error of the stop. Before, it said that the writer is busy.
- The conformance tests now use the npm package 0.38.0.

## 0.27.0 (2026-12-27)

### Changed

- **The unpacked sheet is smaller.** A text cell has `xml:space="preserve"` only when the text has white space at its start or end, as in the files of Excel. The values in the cells do not change. If a test of yours compares the XML of a sheet, update the expected XML.
- The conformance tests now use the npm package 0.37.0. The expected files differ only in this attribute.
- `CSVWriter.WriteRow` needs less processor time than in 0.26.1: about 9% less in our test with rows of 4 cells and no output file. For a row of one short text, the gain is different from test to test.

## 0.26.1 (2026-12-27)

### Fixed

- `Writer.Abort` and `CSVWriter.Abort` could cause a panic or a data race when another goroutine ran a write call or `Close`. Now `Abort` is safe from any goroutine and from any callback. It does not wait for a running call.
- After an `Abort` during a call, the temporary files stay until the outermost call ends.
- `Abort` from the `Logger` after the file is complete writes no "Export stopped" message.
- `Abort` of a `Writer`, a `CSVWriter` or a `TemplateWriter` does not call `CloseWithError` on a `LazyFile` output while a call runs, because a `LazyFile` is not safe for two goroutines. The running call closes it.
- `TemplateWriter.Close` of an output with no file returns the error of the stop when `Abort` comes before the end of `Close`. Before, it could report success and close the output with the cause.

### Changed

- After `Abort`, each write method and `Close` returns a `*ReadError` with `CodeClosed`, which wraps the cause. This is true for the call that runs at that time and for each later call. So `errors.Is(err, context.DeadlineExceeded)` works after a timeout. Before, a call returned "the writer is closed", an error of the output, or no error. If your code compares the text, use `errors.Is` or the code.
- The `CloseWithError` method of your own output can now run while its `Write` runs. Make it safe for two goroutines if you call `Abort` from a different goroutine.
- A panic that leaves a call of a `Writer` or a `CSVWriter` now aborts the writer and removes its temporary files. The `Logger` then gets "Export stopped: xlsx: the writer stopped on a panic". `runtime.Goexit` in a callback does the same.
- **Each `WriteRow` call of a `CSVWriter` needs about 10 nanoseconds more processor time than in 0.26.0.** This is the price of the safe `Abort`. A row of one short text shows it most: about 16% more, or about 0.01 seconds for 1,000,000 rows. `WriteRows` pays this price one time for each call, not for each row.

## 0.26.0 (2026-12-27)

### Added

- **Comments.** `Comment`, `RichComment` and, for HTML, `data-comment` put a note of Excel on a cell, with an author, a box size and a visible setting. See "Comments" in the README.
- The value kind `ValueComment`.

## 0.25.0 (2026-12-27)

### Added

- **Rich text.** `RichText` and `Run` make a cell with parts of a text that have their own format: bold, italic, underline, strikethrough, color, size, superscript and subscript. See "Rich text" in the README.
- **Rich text from HTML.** `Options.RichText` and `TemplateWriterOptions.RichText` turn the tags `b`, `strong`, `i`, `em`, `u`, `ins`, `s`, `strike`, `del`, `sub`, `sup` and `span` into formats. They are off by default.
- The value kind `ValueRichText`. `AsText` gives the plain text.

### Changed

- **Small new `.xlsx` files need about 4% more processor time than in 0.21.0.** This is measured with files of 2,000 rows. It is also true when you do not use rich text.

## 0.24.0 (2026-12-26)

### Added

- **Sheet protection.** `Options.Protection` and the sheet options `WithProtection` and `WithoutProtection` protect a sheet as "Protect Sheet" in Excel does, with an optional password and a list of allowed actions. The conversions to `.xlsx` and `Convert` take it too. It stops an accident. It is not security. See "Protect a sheet" in the README.
- Unlocked cells: the type `Lock` in `Style.Locked` and `Column.Locked`, and `data-locked="false"` in HTML.
- **Conditional formats.** `Options.ConditionalFormats` and the sheet option `WithConditionalFormats` add cell value rules, color scales and data bars to a sheet. A range such as `C2:C` ends at the last row of the sheet. The conversions to `.xlsx` and `Convert` take it too. See "Conditional formats" in the README.

## 0.23.0 (2026-12-26)

### Added

- **Save `.xlsx` files with a password.** `Options.Password` and `TemplateWriterOptions.Password` set the password that Excel and LibreOffice ask for. It works with the writers, the conversions to `.xlsx` and the templates. An empty text means no password.
- The writer encrypts the package and the temporary files of pictures and drawings. Temporary copies of an input do not change.
- The output of such a writer gets its first byte in `Close`. The package has 2,097,152,000 bytes at most.
- The command line has `--output-password-file <file>` and the variable `XLSX_TOOLS_OUTPUT_PASSWORD`. There is no `--output-password` option.

## 0.22.0 (2026-12-26)

### Added

- **Open files with a password.** `WithPassword` opens an `.xlsx` file with AES encryption and an `.xls` file with RC4 encryption. It works with the readers, `OpenTemplate` and the conversions. A file that Excel encrypted with its fixed password opens without the option.
- The library decrypts while it reads. No decrypted byte goes to the disk.
- The new code `CodeWrongPassword` (`WRONG_PASSWORD`) tells a wrong password.
- The command line has `--password-file <file>` and the variable `XLSX_TOOLS_PASSWORD`. There is no `--password` option.

### Changed

- **A compound file that holds only one of the two encryption streams** now causes `CodeBadZip`. Before, it caused `CodeEncrypted`.
- A damaged encryption record can now cause `CodeBadXLS` or `CodeUnsupported` in the place of `CodeEncrypted`.
- The messages of `CodeEncrypted` changed. Test the code, not the message.

## 0.21.1 (2026-12-26)

### Fixed

- **Text of the form `_xHHHH_` keeps its characters.** In an `.xlsx` file, Excel reads `_x`, 4 hex digits and `_` as one character. Older versions did not escape such text. The cell text `a_x0041_b` showed as `aAb`, and `file_x0020_name` showed as `file name`, in Excel and in the reader. With the text `_x0000_`, Excel did not open the file. The writer now puts `_x005F_` in the place of the first underscore of each such form.
- The fix applies to cells, headers, formulas and their text results, links and dropdown lists. It applies to sheet names, number formats and chart series names. It applies to all functions that write them, template fills included. The text of a template stays as it is in the file.
- A file of an older version stays as it is. To fix it, make the file again.
- The reader now reads each run of a rich text alone, as Excel does. Before, a form in 2 runs became one character.
- The reader now gives each sheet name as Excel shows it. `OpenTemplate` now does this for sheet names, `{{key}}` cells, table names and table column names.

### Changed

- **Remove your own escape.** A program that gave `_x005F_x0041_` to get the text `_x0041_` now gets `_x005F_x0041_`, exactly as given. Remove the escape from that program.
- A sheet name, a table name or a key that holds `_x005F_` in the file now has the shorter name of Excel. Use that name in the options and in `Values`.

## 0.21.0 (2026-12-26)

### Added

- **Read `.ods` files.** `OpenWorkbook`, `ReadRows`, `ReadObjects`, the conversions and the command now read OpenDocument spreadsheets, for example from LibreOffice Calc. Memory use stays flat. The reader gives values and the results of formulas. It does not give the formulas, and it does not open files with a password. See "Read an .ods file" in the README.

### Changed

- `Workbook.Format()` has the new value `"ods"`. If your code has a `switch` over all formats, add a case.
- An `.ods` file caused an error before. It now opens.
- Two error messages for files that are not a workbook now name `.ods`. The codes did not change.
- The conformance tests now use the npm package 0.31.0. The expected results did not change.

### Fixed

- A `DateTime` cell of a SpreadsheetML file with a date before 1900 now stays text, as in the npm package. 1899-12-30 and 1899-12-31 hold a time only.
- **`CSVWriter` lost formula values.** It wrote a formula value as an empty field with no error. Now `WriteRow` and `WriteRows` give a `*ConvertError` with `ConvertBadValue`, as the npm package does. An export with such a value stops now. To write the result, give the field `Result` of the formula.

## 0.20.3 (2026-12-25)

### Security

- A small crafted template file could keep the processor busy for a long time in `OpenTemplate`. The time is now in proportion to the size of the file. Update if you open templates from people you do not trust. All older versions with templates have this fault.

## 0.20.2 (2026-12-25)

### Fixed

- The reader gave a wrong date for a date text with a time that does not exist. For example, `2026-12-05T25:00:00` gave 01:00 on the next day. Such a text now stays text, as in the writer. `24:00:00` gives the start of the next day, now also in SpreadsheetML files.
- A template with an element name longer than 1,024 characters now fails with the code `LIMIT`. The same applies to more than 1,048,576 characters of namespace declarations in scope.

## 0.20.1 (2026-12-24)

### Fixed

- **Exports to a new path are fast again.** Since v0.20.0, the library waited for the disk one time for each file. It now waits only when an old file exists, because there is nothing to protect without one. In our test with 100 files of 2,000 rows, each new file took approximately 8 ms, and 36 ms in v0.20.0. After a power failure, a new file can be empty or incomplete, as in v0.19.1. An export that replaces an old file keeps the wait and its cost.

## 0.20.0 (2026-12-24)

### Changed

- **A failed export keeps the old output file.** This applies to each function that writes to a path: `CreateFile`, `CreateCSVFile`, `LazyFile`, the file conversions, `CreateFile` of a template and the command. The library makes a temporary file in the same folder and renames it at the end. Before, a failed export or an `Abort` removed the old file. What you must know:
  - **The new file can give more people access than the old file**, because it does not keep access lists. If you limit who can read a report, limit the folder, or open the file with `os.Create` and pass it to `NewWriter`. See "The output file" in the README.
  - An export now fails when the user cannot make a file in the folder. It also fails when a container mounts only the output file. Mount the folder, or pass a stream.
  - On Windows, `Close` fails when another program has the old file open. Before, the library could overwrite the file in some of these cases.
  - The old and the new file need disk space at the same time. A stopped process can leave a file with the name `.xlsx-tools-<16 hex characters>.tmp`.
  - The output path has no file that grows. A program that watches the size of the file sees nothing until the end.
  - A program that writes many small files is slower, because the library waits for the disk one time for each file. In our test, each file with 2,000 rows took approximately 33 ms, and 18 ms in v0.19.1. This line was not in the first text of this release. See "The output file" in the README.
- An `Abort` of a template writer during `Close` has one clear result. `Close` returns the error and the old file stays, or `Close` reports success and the new file is complete.

### Fixed

- A failed export to a device or a pipe tried to remove the device or the pipe.

## 0.19.1 (2026-12-23)

### Fixed

- **A conversion to its own input file lost data.** With the same file as the input and the output, `CSVFileToXlsxFile` could give a file with only a part of the rows and no error. `JSONFileToXlsxFile`, `XlsFileToXlsxFile`, `XlsxFileToCSVFile`, `XlsxFileToJSONFile` and `CreateFile` of a template could destroy the input file. All versions with these functions have this problem. Now each function returns an error before it changes the file.
- An `Abort` after `os.Chdir` could remove a file with the same name in the new folder, and leave the partial file in the old folder. The writers, `LazyFile` and the option `TempDir` now keep the folder of the start.
- The command compared only the text of the two paths. It now also finds a link and a different spelling of the same file.

### Changed

- **Behaviour change: the same path as input and output is now always an error.** It is a `*ConvertError` with `ConvertBadOption`, or a `*ReadError` with `CodeIO` for a template. Before, this often worked for a small file, and a larger file lost data. If your code does this, write to a new file, then rename it.

## 0.19.0 (2026-12-23)

### Changed

- **Behaviour change: text and cell slots now have default limits.** A workbook from `OpenWorkbook`, `OpenWorkbookReader` or `OpenWorkbookStream` gives 1 GiB of UTF-8 cell text and 500,000,000 cell slots at most. This also applies to `ReadRows`, `ReadObjects`, the conversions from a workbook and the command. Before, there was no limit. A larger read now fails with `CodeLimit`. To keep the old behaviour, pass `WithMaxTextBytes(math.MaxInt64)` and `WithMaxCells(math.MaxInt64)`. Templates do not change.
- `WithMaxCells` counts a row without a cell as one slot. Before, a blank row did not count, so nothing stopped a small file with many sheets of blank rows (`BlankRows: true`).
- **Behaviour change: conversions to CSV and JSON write 4 GiB at most.** Set `MaxOutputBytes` to change the limit.
- **Behaviour change: `CSVToXlsx` and `JSONToXlsx` write 500,000,000 cells at most.** The count includes the empty cells that fill a short row. Set `MaxCells` to change the limit.
- **Behaviour change: the writer makes 500,000,000 cells from HTML at most.** This applies to `Convert`, `WriteHeader`, `WriteChunk` and `WriteHTML`, also in a template writer. Set `MaxHTMLCells` to change the limit.
- `XlsToXlsx` uses much less CPU time for a sheet with many empty cells between the values. The output does not change.

### Added

- The fields `XlsxToCSVOptions.MaxOutputBytes`, `XlsxToJSONOptions.MaxOutputBytes`, `CSVToXlsxOptions.MaxCells`, `JSONToXlsxOptions.MaxCells`, `Options.MaxHTMLCells` and `TemplateWriterOptions.MaxHTMLCells`. For these fields, 0 means the default.
- The command option `--max-output-bytes`. Each limit option of the command also takes the value `none`.

## 0.18.3 (2026-12-22)

This version follows `@faber-eng/xlsx-tools` 0.28.8 for templates. The conformance tests use this npm version.

### Changed

- A template key cannot start or end with an invisible character. The first dot of a key such as `{{items.price}}` cannot have one next to it. Before, a `{{date}}` cell with a zero width space before `date` was a marker with a different key, and the fill left the column empty. Now the cell is plain text, the same as `{{ date }}`. The characters are U+00AD, U+061C, U+180E, U+200B to U+200F, U+202A to U+202E, U+2060 to U+206F and U+FEFF. An invisible character at another place in a key does not change. If the library does not find a marker that looks right, type the cell again.
- A row with more cells than the area has columns gives a `*TemplateError` with the new code `TemplateTooManyCells`. Before, it was a plain error. The text now starts with a capital letter and ends with a period, as in the npm package.
- The README says which parts of a template the library checks. The library copies the other parts as they are.

## 0.18.2 (2026-12-21)

This version follows the fixes of `@faber-eng/xlsx-tools` 0.28.7 for templates. The conformance tests use this npm version.

### Fixed

- A template part with XML that a strict parser refuses opened, and the fill copied it into a file that Excel cannot open. Now the open gives a `*ReadError` with the code `CodeBadXML` and a message that names the part and the problem. These parts fail:
  - a reference that is not `&amp;`, `&lt;`, `&gt;`, `&quot;`, `&apos;` or the number of a character that XML allows (`&#1;`, `&#xD83D;&#xDE00;`, `&nbsp;` and a bare `&` fail): `a reference is not valid`.
  - a `<` in an attribute value: `an attribute value has the character <`.
  - the characters `]]>` in text: `text has the characters ]]>`.
  - two hyphens together in a comment, also `--->` at the end: `a comment has two hyphens together`.
  - a processing instruction with a name that is not valid, such as `<?1a?>` or `<?XML?>`: `a processing instruction has a name that is not valid`.
  - an XML declaration that is not at the start of the part, that is not valid, or that names an encoding that is not UTF-8.
  - a namespace declaration that binds a prefix to an empty name, declares the prefix `xmlns`, or uses the names of the `xml` and `xmlns` namespaces: `a namespace declaration is not valid`.
  - two attributes with the same namespace and the same local name: `an element has the same attribute twice`.
  - no white space between two attributes: `attributes are not separated by white space`.
  - a name with a character that is not a name character of XML 1.0 Fifth Edition, such as `a$b` or `a×b`.
- A part that declares the encoding ISO-8859-1 with only ASCII text opened. Now it fails with `the XML declaration names an encoding that is not UTF-8`.
- A zip entry with a bad CRC-32 and also a problem in its data gave the error of the data. An example is `CodeBadValue` for a bad row number. Now a damaged entry gives `CodeBadZip`, whatever else is wrong in its data. After an error in the data, the library reads the rest of the entry to check it. This applies to the template open and to the readers. A size limit during this read keeps the error of the data. When the caller stops, or you close the workbook, the library does not read the rest.
- The first problem in the file wins. The check of the prefixes and the check of two attributes with the same namespace run at the end of a start tag. The readers do not change.
- A byte order mark that came in two reads was not removed when the first read gave fewer than 3 bytes. The scanner now waits for 3 bytes.
- The library decodes the references of a namespace name before it compares the name. This applies to the main namespace too.

## 0.18.1 (2026-12-21)

This version follows the fixes of `@faber-eng/xlsx-tools` 0.28.6 for templates. The conformance tests use this npm version.

### Fixed

- A template with a part that is not well formed XML opened and filled, and the output did not read. Now the open gives a `*ReadError` with the code `CodeBadXML`. An end tag must name the open element (`</>` fails). A name must be valid (`<0>` fails). A part has one root element. Text cannot be outside the root element. A worksheet needs the end of its `sheetData`. A `row` of the main namespace after it also gives `CodeBadXML`. An `xdr:row` in the anchor of a form control or an OLE object is not a sheet row. A sheet with these objects gives the error for the object, not `CodeBadXML`. The check covers these parts of the template: worksheets, workbook, relationships, content types, styles, shared strings, tables, drawings and charts. The readers of `OpenWorkbook` do not change.
- A template that used a prefix for its elements (for example `<x:row>`) filled into a file with elements of mixed form. Now the elements that the fill writes use the prefix of the main namespace that is in scope. This covers the rows, the cells, the added merges, the hidden names and the new styles. A template with a prefix that the main namespace does not use gives a `*ReadError` with the code `CodeBadXML` when you open it.
- An element with the same attribute twice (for example `<row r="2" r="2">`) opened and filled into a file that was not well formed. Now the open gives a `*ReadError` with the code `CodeBadXML`.
- A template part with bytes that are not UTF-8 opened, and the fill copied those bytes into a file that did not read. A template part with a character that XML does not allow did the same. Examples: U+0000 to U+0008, U+000B, U+000C, U+000E to U+001F, U+FFFE and U+FFFF. Now the open gives a `*ReadError` with the code `CodeBadXML`. The message is `<part> is not valid XML: the part has bytes that are not UTF-8` or `<part> is not valid XML: the part has a character that XML does not allow`. The first problem in byte order gives the message. UTF-16 text and Latin-1 text with bytes above 0x7F fail with the first message. A UTF-8 byte order mark at the start does not fail. Tab, line feed, carriage return and the characters U+007F to U+009F do not fail. A character reference such as `&#1;` is not in this check. The readers (`OpenWorkbook` and the others) do not change.
- A template part with a bad name opened, and the fill copied it into a file that did not read. A name with more than one colon, or a colon at the start or at the end, is bad (for example `a:b:c`, `:a` or `a:`). A name with a prefix that has no binding in scope is also bad (for example `<q:foo/>` with no `xmlns:q`). Now the open gives a `*ReadError` with the code `CodeBadXML`. The first message is `<part> is not valid XML: an element or attribute name is not valid`. The second is `<part> has an element or attribute with a prefix that is not bound`. The prefix `xml` always has a binding, and a declaration on the same element counts. The readers (`OpenWorkbook` and the others) do not change.
- A template part can have 1,024 namespace declarations in one element, and 1,024 in scope together. A part with more gives a `*ReadError` with the code `CodeLimit` when you open it. Before, deeply nested declarations used much time and memory.

## 0.18.0 (2026-12-20)

This version adds templates. It follows the template feature of `@faber-eng/xlsx-tools` 0.28.3. The conformance tests use this npm version.

### Added

- Templates. `OpenTemplate`, `OpenTemplateReader` and `OpenTemplateStream` open a styled `.xlsx` or `.xltx` file with `{{key}}` cells and check it. `Template.NewWriter` and `Template.CreateFile` make a `TemplateWriter`. The writer puts your rows into the marked row and keeps the rest of the file. It does not hold the rows in memory. See [Fill a template](README.md#fill-a-template).
- The area of a template is the `{{key}}` row, a table (`TableArea`) or a cell row (`CellArea`). A template can have several areas (`{{name.key}}`) and single values (`TemplateWriterOptions.Values`). `Template.Areas` and `Template.Markers` list them.
- The rows below an area move down. The formulas, defined names, print areas, merged cells, tables, conditional formats, data validations, filters, hyperlinks, row breaks, charts and drawings follow. A total above the data uses a hidden name (`_fill_1`). The library drops the calculation chain, sets `fullCalcOnLoad`, and removes the stored results of formulas.
- `TemplateWriter` has `WriteRows`, `WriteValues`, `WriteObjects`, `WriteObjectSeq`, `WriteChunk`, `WriteHTML`, `Area`, `AreaNames`, `RowCount`, `RemainingRows`, `Close` and `Abort`. `TemplateAreaWriter` has the write methods for one area. `Close` gives a `TemplateResult`.
- `TemplateError` has the codes `TemplateNoArea`, `TemplateBadArea`, `TemplateNoKeys`, `TemplateUnknownKeys`, `TemplateUnsupportedFeature`, `TemplateMacros`, `TemplateActiveContent`, `TemplateMissingValue` and `TemplateAreaOrder`. A problem of the file is a `*ReadError`.
- Safety. The default limits are 64 MiB for the source and 256 MiB of inflated bytes. A template with macros or active content fails, unless you set `TemplateOptions.AllowActiveContent`. The library checks names of zip entries, XML depth, the number of entries, markers, areas, hidden names and merges. Three fuzz targets and the hostile cases check the code.
- `Abort` is safe from any goroutine and from any callback. `CreateFile` makes the file at the first write call. A fill that fails removes the file that it made.
- The program `examples/26-fill-template` fills an invoice.

### Differences from the npm package

- The default `Location` of the template writer is UTC. The default of the npm package is the local time zone.
- `TemplateUnknownKeys` lists the keys of the object in sorted order.
- A plan error comes from `NewWriter` or `CreateFile`, and not from the first write.
- The library refuses a shared formula index above 2,147,483,647.
- `WithMaxCells`, `WithMaxTextBytes` and `WithMaxTextChars` do nothing for a template.
- An area row has 16,384 cells at most. A sheet keeps 1,048,576 far merged cells and 1,048,576 far data validations at most.

### Fixed

- `WithMaxSourceBytes(math.MaxInt64)` works now with `OpenWorkbookStream`. Before, the read limit was one byte more than the largest number. The number wrapped around, and each valid file failed with "not a workbook".
- The reader counts a relationship attribute (limit 4,096) and a sheet name (limit 1,024) in UTF-16 units, as the npm package does. Before, it counted bytes. A sheet name of 400 CJK characters gave `CodeLimit`. A hyperlink target of 1,500 CJK characters gave `CodeLimit` too.
- The message for a token that is too long says "characters" and counts UTF-16 units: "a token is longer than 1048576 characters". Before, it said "bytes" and counted bytes.
- The reader now uses the plain attribute when an element has the same attribute with and without a prefix, for example `r` and `x:r`. For relationship ids it uses the `r:id` attribute. Before, a `sheet` element with `id="rId2" r:id="rId1"` read the relationship `rId2`.
- `xlsx-tools --version` now gives 0.18.0 when you build the command from a clone of the repository. Before, it gave 0.13.1.

## 0.17.0 (2026-12-19)

This version follows the HTML changes of `@faber-eng/xlsx-tools` 0.27.0.

### Changed

- The reader and the writer decode more references. They know the 2,231 names of the WHATWG HTML Standard (before: 143 names), so `&le;`, `&ge;`, `&ne;`, `&infin;`, `&alpha;`, `&check;`, `&rArr;` and `&hearts;` are now characters and not text. Names are case sensitive. The 106 legacy names work without a semicolon (`&amp`, `&copy`, `&AMP`). If a name has no match, the reader uses the longest legacy name in front of it (`&notit;` gives `¬it;`). In an attribute value, a legacy name without a semicolon stays as text when a letter, a digit or `=` follows it. A numeric reference works without a semicolon (`&#169`, `&#x41`). `&#0;`, a surrogate and a value above U+10FFFF give U+FFFD. The values 128 to 159 are windows-1252 characters. A file can have the text `&amp` or `&#169` and mean it as text. Now it gives `&` or `©`. Write `&amp;amp` for the text `&amp`. The SpreadsheetML reader is the same as before.
- The tokenizer holds back 33 bytes at the end of a block. A reference on the border of two blocks gives the same text as a reference inside one block. A `<` at the end of the input is text. Before, the reader and the writer dropped it.
- The HTML input of the writer (`Convert`, `WriteHeader`, `WriteChunk` and `WriteHTML`) uses the same tokenizer and the same table rules as the HTML reader. The output is the same for well-formed tables. These cases are different:
  - A `td` or `th` that follows an unclosed inline element (`<td><b>a<td>b`) starts a new cell. Before, the text of both cells joined.
  - A `table` after a closed row of a table, with no cell between them, is a sibling table, and the writer writes its rows. Before, the writer dropped its rows.
  - A `td` or `th` outside a `tr` makes a row, also in a fragment that has no `table` tag.
  - The text of `script`, `style`, `textarea`, `title`, `xmp`, `iframe`, `noembed`, `noframes` and `noscript` elements is not cell text.
  - Input that ends inside a comment, a declaration, one of these elements, a `plaintext` element or a quoted attribute value is an error. It is a `*ReadError` with `CodeBadXML`, and the message says `The HTML file ends inside`. Before, the writer gave no error, and rows in the rest of the input could be lost. Close the element or the comment, or remove the cut-off end of the input.
  - A tag with more than 256 attributes, and tables nested more than 16 levels deep, give a `*WorkbookLimitError`. A stray closing `table` tag does not end a fragment.
  - `WriteHTML` limits a tag to 1,048,576 bytes and returns a `*WorkbookLimitError` past it. `Convert`, `WriteHeader` and `WriteChunk` have no limit for a tag, as in the npm package.
- The library has no dependency now. It does not use `golang.org/x/net` any more. The program `cmd/xlsx-tools` is smaller.
- `WriteHTML` gives the tag limit in bytes, and not in characters, in its message. An `img` tag has a larger limit: the base64 size of `MaxImageBytes` plus 1,048,576 bytes. Before, a `data:` image of more than about 768 KiB caused a limit error in `WriteHTML`, but not in `WriteChunk`.
- The writer HTML input fails at the 16,385th cell of a row. Before, it kept all cells of the row until `</tr>`, so a row with millions of `<td>` tags used a large amount of memory. The error is the same column limit error as before.
- The conformance tests use the npm package 0.27.0. The expected files of the reader, the conversions, the .xls files, the decoders and the formulas did not change. The only exception is the file of `ok-html-entities`.

### Fixed

- The search for the first table tag of an HTML string (`Convert`, `WriteHeader`, `WriteChunk`) took quadratic time for a long run of letters after a `<`. It now takes linear time and no extra memory.

### Added

- `tools/genhtmlentities` makes `htmlentitytable.go` from `encoding-tables/html-entities.bin` of the npm package. It checks the SHA-256 of the file and the counts of the names. The table loads at the first use. The notice of the WHATWG HTML Standard is in `THIRD_PARTY_NOTICES.md`.
- 78 conformance cases for the HTML input of the writer (`conformance/html-cases.mjs`), and 22 fixtures for the HTML reader. They cover the new names, the legacy names, the attribute rule and numeric references without a semicolon. They also cover a reference between two blocks, a `<` at the end of the input, unclosed constructs and the table rules above.
- `FuzzWriterHTML` checks that the rows of a reader do not depend on the size of the blocks that it returns. `FuzzTextWorkbook` has seeds with the new references.

## 0.16.0 (2026-12-18)

### Added

- `NewCSVWriter(output io.Writer, options CSVWriterOptions) (*CSVWriter, error)` and `CreateCSVFile(path, options)` write a CSV file from rows that you send one by one. This is the port of `createCsvWriter` of the npm package 0.26.0. `WriteRow([]Value)` and `WriteRows([][]Value)` write rows, `Close()` returns a `CSVSummary` with `Rows` and `Bytes` (with the byte order mark), `Abort(cause)` stops the export and `RowCount()` gives the number of rows. The text of each value is the same as in `XlsxToCSV`, because the writer uses the same code. `CSVWriterOptions` has `Delimiter` (default `,`), `EOL` (`"\r\n"` or `"\n"`), `NoBOM`, `NoEscapeFormulas` and `Location` (default `time.Local`). The byte order mark and the formula escape are on by default, so the fields are negative (`NoBOM`, `NoEscapeFormulas`), as `NoHeader` and `NoTypes`. A bad option is a `*ConvertError` with `ConvertBadOption`. A row of more than 16,384 values is a `*ConvertError` with `ConvertTooManyFields`. The writer checks the length before it does any work on the row. After `Close`, `Abort` or an error, each call returns an error. `Abort` after a successful `Close` does nothing and keeps the complete file. For a file, `Abort` and each error remove the partial file. For an output with `CloseWithError`, `Abort` passes the cause (`ErrExportStopped` for `nil`). The writer sends the text in pieces of 64 KiB and keeps no rows. 27 conformance cases compare the output with the npm package 0.26.0, and a test writes 1,000,000 rows with a flat heap. See [Write a CSV file](README.md#write-a-csv-file).
- `Options.Compression` with the type `Compression` and the values `CompressionDefault` (the zero value) and `CompressionFast`. `CompressionFast` compresses all zip entries at the fastest deflate level (`flate.BestSpeed`), the level that the picture and drawing entries already use. The CPU time is smaller and the file is larger. `CompressionDefault` keeps the bytes of 0.15.0 with the same Go version, with and without pictures. The deflate output of Go can change between Go versions, so a test compares the unzipped entries. Another value is an error: `xlsx: compression must be CompressionDefault or CompressionFast`. In `CSVToXlsx`, `JSONToXlsx` and `XlsToXlsx`, the error is a `*ConvertError` with `ConvertBadOption`. `Convert` returns the same error as `NewWriter`. The option works in `NewWriter`, `CreateFile` and `Convert`. It also works in the `Writer` options of `CSVToXlsx`, `JSONToXlsx` and `XlsToXlsx`. It works with `Async` true and false. A test pins the hashes of three files from 0.15.0. See [Compression](README.md#compression).
- `Writer.WriteValues(rows [][]Value) error` writes data rows of plain values, with no `Cell`. The file has the same bytes as `WriteRows` with `Cell{Value: v}` cells. This is also true for column types from a header, widths, automatic width, open rowspans, row limits and several sheets. The writer keeps no reference to the slices of the caller after the call, so the caller can fill them again. It makes no allocation for each row after warm-up. See [Write plain values](README.md#write-plain-values).
- `WriteValues` with a row of more than 16,384 values returns the column error and keeps its memory to 16,385 cells. The length of the row does not change the memory.

### Changed

- The writer calculates the height of a row a little faster. The output is the same.

## 0.15.0 (2026-12-18)

This version has the same functions as `@faber-eng/xlsx-tools` 0.25.0.

### Added

- `Collect(rows, maxRows)` puts the rows or the objects of an iterator in a slice. It works with `ReadRows`, `ReadObjects`, `Workbook.Rows` and `Workbook.Objects`. The signature is `func Collect[T any](rows iter.Seq2[T, error], maxRows int) ([]T, error)`. The whole sheet stays in memory. `maxRows` 0 gives the default of 100,000. A negative value, or a value above 1,048,576, is an error. Past the limit, `Collect` stops the read at once, `ReadRows` and `ReadObjects` close the file and remove their temporary files, and `Collect` returns a `*ReadError` with `CodeLimit`. The constants `DefaultCollectMaxRows` and `MaxCollectRows` give the two numbers. There are no `Load...` functions: the readers always stream. See [A small lookup sheet and a large data sheet](README.md#a-small-lookup-sheet-and-a-large-data-sheet).
- `Options.SheetState` and `WithSheetState(state)` for `AddSheet`. The values are `SheetVisible` (default), `SheetHidden` and `SheetVeryHidden`, the same values as `SheetInfo.State` of the reader. At least one sheet must stay visible: if all sheets are hidden, `Close` returns an error and `CreateFile` removes the partial file. A value that is not one of the three states is an error. When the first tab is not visible, the writer writes `activeTab` and `firstSheet` of the workbook view for the first visible tab. A workbook with only visible sheets has the same bytes as before. A sheet that `SheetOverflow` adds is always visible. `AddSheet` before the first row names the first sheet, and its state has priority over `Options.SheetState`. `CSVToXlsx`, `JSONToXlsx` and `XlsToXlsx` write one visible sheet, so they refuse `Writer.SheetState` with `ConvertBadOption`. See [Hidden sheets](README.md#hidden-sheets).
- Conformance cases for the sheet state, for text with `Z` and offsets in CSV, JSON, HTML, tab-separated text and `t="d"` cells, and for the limit of `Collect`. All compare with the npm package 0.25.0.

### Changed

- `CSVToXlsx` and `JSONToXlsx` with types now type a date and time with `Z` or an offset. Before, they kept it as text. The reader now gives a `time.Time` for such text in an HTML table or in tab-separated text. A `t="d"` cell of an `.xlsx` file with `Z` or an offset now gives the UTC clock time. Before, it gave the exact instant. `ReadOptions.Location` decides the zone of the `time.Time`, as for all other date cells.
- A date and time after 9999-12-31 23:59:59.999 stays text, also when it comes from a `time.Time`. The last Excel date is the upper limit now.
- The message of a bad `Style.VerticalAlign` in a cell is `Cell style: VerticalAlign must be "top", "center" or "bottom"`, as in the npm package.
- The README no longer lists the widths of `Convert` as a difference. `Convert` honored `AutoWidth` and `MaxColumnWidth` since 0.14.0, and the npm package 0.25.0 does the same.
- The writer already makes almost no garbage in `WriteRows`. After warm-up it makes 0 allocations for each row. The set-up costs 3 MB for 1,000,000 rows. The garbage in the 1,000,000-row benchmark comes from the caller. Each `Cell` has 344 bytes, so a new `[]Cell` of 5 cells makes 1,720 bytes for each row. A caller that reuses its rows uses less CPU time. For 1,000,000 rows at 1 CPU, it is 4.26 s with reused rows and 5.61 s with new rows. At 2 CPUs it is 5.19 s and 8.83 s. A test (`TestWriteRowsAllocationsPerRow`) keeps the writer under 0.01 allocations for each row.
- The writer is synchronous by default. It does all the work in the goroutine that calls it, and it starts no goroutine. Before, it compressed the sheet in a second goroutine. A Docker run had 2 CPUs, 1,000,000 rows and reused rows. There, `Async: true` used about 25% more CPU time than the synchronous writer (6.50 s against 5.19 s). It saved about 0.3 s of wall time (4.47 s against 4.78 s). The new option `Options.Async` (`false` by default) turns the second goroutine on. The files have the same bytes on both paths. Set `Async` only when a CPU is free. Use it only when wall time is more important than CPU time. See [CPU time with 2 CPUs](README.md#cpu-time-with-2-cpus) and `memory/2026-12-18-synchronous-writer.md`.

### Fixed

- Date text with `Z` or an offset (for example `2026-12-05T14:30:00Z` or `2026-12-05T14:30:00+02:00`) now gives the UTC date and time in the cell. This is also true when the computer has another time zone. Excel has no time zones. Before, the writer changed the instant to the time zone of `Options.Location`, so the cell changed with the zone. This applies to the type `TypeDate` or `TypeDateTime` of a column, a cell or a header, and to the types of `CSVToXlsx` and `JSONToXlsx`.
- These texts stay text: a text with an invalid offset (for example `+24:00` or `+0160`), and a zone after a date without a time (`2026-12-05+05:00`). A date and time outside the range of Excel after the shift stays text too.
- `XlsxToCSV` and `XlsxToJSON` already put the name of the sheet that they read in `ConvertSummary.Sheet`, also when a chart sheet comes first. A test now guards this.
- A cell style with a bad `VerticalAlign` now has the same message as the npm package.

## 0.14.0 (2026-12-17)

This version has the same functions as `@faber-eng/xlsx-tools` 0.24.0, with one difference for `Convert`. See the entry about widths in the section Changed.

### Added

- Column widths. `Options.AutoWidth` has three values: `AutoWidthDefault`, `AutoWidthOn` and `AutoWidthOff`. `Options.MaxColumnWidth` is a number from 1 to 255, and 0 gives the default of 50. `WithAutoWidth` and `WithMaxColumnWidth` set the two options for `AddSheet`. See [Column widths](README.md#column-widths).
- `AutoWidthDefault` calculates the widths, unless you set fixed widths. `AutoWidthOff` calculates no width and holds back no rows. The first rows reach the output at once. `AutoWidthOn` with fixed widths writes the fixed widths. It calculates the other columns. A `MaxColumnWidth` below 10 also sets the minimum width. A bad value is an error.
- The options work in `Convert`, `CSVToXlsx`, `JSONToXlsx` and `XlsToXlsx` (in their `Writer` options). A sheet that `SheetOverflow` adds keeps them. The command has `--no-auto-width` and `--max-column-width <n>`.
- Text encodings. The readers for HTML, SpreadsheetML and tab-separated text read Shift_JIS, EUC-JP, GBK, GB18030, Big5 and EUC-KR. They read all single-byte encodings of the WHATWG Encoding Standard. Examples: windows-1250 to windows-1258, ISO-8859-2 to ISO-8859-16, KOI8-R and IBM866. See [Text encodings](README.md#text-encodings).
- `WithEncoding(label)` is an `OpenOption`. `ReadRows`, `ReadObjects`, `OpenWorkbook`, `OpenWorkbookReader`, `OpenWorkbookStream`, `XlsxToCSV`, `XlsxToJSON` and `XlsToXlsx` take it. `CSVToXlsxOptions.Encoding` takes all labels. The command has `--encoding <label>` for CSV input and for HTML, SpreadsheetML and tab-separated input.
- The order is: byte order mark, then the option, then the declaration (`<meta charset>` or the XML declaration), then the sniff of the bytes. The option also stops the check of the declaration. A file that declares UTF-32 or ISO-2022-JP then opens.
- A label that the library does not know is an error at once, from `WithEncoding` at the open and from `CSVToXlsx` as `ConvertBadOption`. A file that declares an encoding that the reader does not read causes `CodeUnsupported` with the name of the encoding. `latin1` means windows-1252.
- `CSVToXlsx` reads UTF-16 with a byte order mark without `Encoding`. A UTF-8, UTF-16LE or UTF-16BE byte order mark wins over `Encoding`, and the function removes it.
- The decoders are in this module. There is no new dependency. They add about 100 KB to the size of a binary. A multi-byte or UTF-16 source goes to UTF-8 in memory (up to 1 MiB of input) or in a temporary file. A single-byte source makes no file.
- Sheet types. `SheetInfo.Type` is `SheetWorksheet`, `SheetChartsheet` or `SheetOther`. `Sheets` gives it for `.xlsx` and `.xls` files. An HTML, SpreadsheetML or tab-separated sheet is a worksheet.
- 51 writer cases for the width rules. A test compares 4,000 texts and 17,374 numbers with the npm rules. Conformance files cover 17 encodings in HTML, SpreadsheetML, tab-separated text and CSV. All compare with the npm package 0.24.0. `FuzzLegacyDecoders` and tests with a 64 MB Shift_JIS file check the decoders and the heap.

### Changed

- `CSVToXlsx` with `Encoding: "latin1"` now reads windows-1252, as the WHATWG Encoding Standard says. The bytes 0x80 to 0x9F give the characters that Excel shows, for example 0x80 gives the euro sign. Before, `latin1` read ISO-8859-1.
- The writer uses less CPU time. 1,000,000 rows of 5 columns took 5.1 s of CPU time on one core, and now they take 3.9 s (excelize 2.11.1: 4.5 s). The layout copied each cell several times. It now builds the typed cell in its slot and hands the slots to the workbook. The workbook formats each number one time for each row and writes the row number one time for each row. The files are the same bytes. The memory use does not change.
- The widths of the columns follow the npm 0.24.0 rules. The widths can differ from 0.13 for a sheet with wide characters, number formats, font sizes or a `Colspan`. To keep the old widths, set `ColumnWidths`.
  - East Asian wide characters (width W or F, Unicode 16.0) count 2. A surrogate pair is one character.
  - A text counts its longest line.
  - A number counts the text that its number format shows. A number without a format counts 11 characters at most. A format of more than 255 UTF-16 units counts as General.
  - A font size other than 11 counts `ceil(length * fontSize / 11)`.
  - A cell with a `Colspan` of 2 or more does not count. A `Rowspan` alone still counts.
- The Go `Convert` (HTML) honors `AutoWidth` and `MaxColumnWidth`. The npm 0.24.0 `convert` ignores `autoWidth` and `maxColumnWidth`. npm will add them in 0.25.0.
- The default sheet of a read is the first worksheet, not the first sheet. A workbook that starts with a chart sheet no longer fails with `CodeUnsupported`. The command `sheets` prints a fourth column, the type of the sheet.
- `Rows` of a sheet that is not a worksheet causes `CodeUnsupported`. The message names a chart sheet. For another sheet it says that the sheet is a macro sheet, a dialog sheet or a sheet with no part in the file. The old message called each sheet with no part a chart sheet.
- The `ConvertSummary` of `ToCSV` and `ToJSON` names the sheet that the reader read.
- The conformance tests use the npm package 0.24.0. The npm package made the files in `testdata/read` and `testdata/convert` again, with the sheet type in the read files.

### Fixed

- The `.xls` reader follows the MiniFAT chain when the header declares more MiniFAT sectors than the chain has. Some writers (ExcelLibrary) write a count that is larger than the chain and the file. The reader uses the count as an upper bound, capped at the sector count of the file. Before, it refused the file as `CodeBadXLS`.
- The `.xlsx` reader treats a shared strings part that is not in the zip as optional. Before, `Rows` failed with `CodeMissingPart` for each sheet, also for a sheet with no string cells. Now a cell that uses a shared string causes `CodeBadValue`.
- A file that is only the workbook part (`xl/workbook.xml`) of an `.xlsx` file causes `CodeUnsupported`. The message names the part and tells the user to open the `.xlsx` file. Before, the sniff took the file for SpreadsheetML 2003, and the open failed with `CodeBadXML`.
- `jsTrim` and the splits of the CSS tokens, the class names and the DOCTYPE no longer treat U+0085 as white space. JavaScript does not. They now use the white space set of JavaScript.
- `CSVToXlsx` with UTF-16LE input and an odd last byte wrote U+FFFD for the last byte. It now drops the byte, as npm does. The tab-separated reader already did this.
- A `VerticalAlign` in a cell style that is not `"top"`, `"center"` or `"bottom"` is an error. Before, `"middle"` wrote `vertical="middle"` in `styles.xml`, which is not valid. A column setting already had this check.
- The `UNSUPPORTED` error for a CSV file named the npm function `csvToXlsx`. It now names `CSVToXlsx`.

## 0.13.1 (2026-12-16)

This version has the same functions as `@faber-eng/xlsx-tools` 0.23.1. The numbers below are the peak of the heap in a test. The test reads input from a generator, and it writes to `io.Discard`.

### Fixed

- Memory use of the column width sample. The writer holds the first 1,000 rows to find the column widths. Each cell in a held row uses 256 bytes. A CSV file of 200 rows with 16,384 fields used 860 MB, and a JSON file of 300 objects with 16,384 keys used 1,285 MB. A CSV file with one wide row and then short rows used 4,042 MB, because the writer pads each short row to the widest row.
- The writer now stops the sample at 131,072 cells or at 1,048,576 UTF-16 units of text, or at `WidthSampleRows` rows. It stops at the first limit that it reaches. The cells include the padding cells, and the text includes formulas. The same three files now use 74 MB, 98 MB and 70 MB.
- A sheet that stays under these limits is not different. A wider sheet gets its column widths from the rows that the writer holds at the stop. Two new files in `testdata/convert` (`csv-wide-sample-budget` and `csv-wide-sample-budget-late-value`) compare this with npm.
- `JSONToXlsx` now stops a JSON object that has more than 1,048,576 values with `ConvertRecordTooBig`. A value is each `{`, each `[` and each `,` outside a string. The check runs before the parse. Before, one object of 4 MB with many `[]` used 24 MB, and one object of 15 MB with many `{}` used 93 MB. Now they stop at 9 MB and 23 MB. The limit of `MaxRecordBytes` does not change. The file `json-error-record-too-many-values` compares the error with npm.
- A row with many long text cells is now written in parts of 256 KiB. Before, the writer made the XML of the whole row in one buffer. One CSV row of 1,000 fields of 32,760 `&` used 393 MB, and now it uses 142 MB. The file is the same.
- A copy of an .xlsx file with 16,384 columns (`Workbook.ToXlsx`) used 696 MB, and now it uses 115 MB.
- `CSVToXlsx`, `JSONToXlsx`, `XlsToXlsx` and `WriteObjects` did not change. They already write one row at a time, and `Write` of the destination blocks the source. So they need no batch limit and no wait after 65,536 cells.
- `JSONToXlsx` was slow when the first object had many keys. The code searched all fields again for each key. One object of 11.7 MB with 16,383 keys and 1,000,000 repeated fields took 86 s with `Types: true`. The code now finds each key one time. A test with 150,000 repeated fields took 6.9 s, and now takes 0.11 s. The output is the same.
- `JSONToXlsx` now stops at the 16,385th different key of the first object. Before, it built all columns first. An object with 1,048,575 keys used 469 MB before the error. The error is the same.
- Invalid UTF-8 now gives one U+FFFD for each bad sequence, as the npm package does. Before, the CSV reader, the JSON reader and the .xlsx reader gave one U+FFFD for each bad byte. The column widths can change with this fix. New files in `testdata/convert` and `testdata/read` compare this with npm.

### Changed

- The conformance tests use the npm package 0.23.1. A regeneration with the published package changed no old fixture. It made three new ones.

## 0.13.0 (2026-12-16)

This version has the same functions as `@faber-eng/xlsx-tools` 0.23.0.

### Changed

- A cell without `BackgroundColor` now has no fill. Before, the default style filled each cell with white, and Excel did not show its gridlines. Now Excel shows the gridlines. To keep the white fill, set `BackgroundColor: "#FFFFFF"` on the cells or in the CSS.
- `BackgroundColor` and the CSS `background-color` with `none` or `transparent` now give no fill. Before, they gave a black fill.
- The writer and the conversions write the same bytes as the npm package 0.23.0. The `styles.xml` of a file has no white fill entry when no cell has a background color.
- The conformance tests use the npm package 0.23.0. A regeneration with the published package changed no fixture.
- README: the write speed table now shows Go 0.13.0 and npm 0.23.0.

## 0.12.0 (2026-12-16)

This version has the same functions as `@faber-eng/xlsx-tools` 0.22.1. Without the new option, the reader gives the same rows as before, and it is as fast as before.

### Added

- Read formulas. `ReadOptions.Formulas` makes `Rows`, `Objects`, `ReadRows` and `ReadObjects` give a value of the new kind `ValueFormula` for each formula cell. `Value.AsFormula()` gives a `FormulaValue` with `Formula` (A1 text, no leading `=`), `Result` (the saved value, or an empty value) and `Array` (the range of an array formula). See [Read formulas](README.md#read-formulas).
- `.xlsx` gives plain, shared and array formulas. The reader makes the text of each shared dependant for its own cell. A cell of a data table gives its result. SpreadsheetML 2003 gives `ss:Formula`, converted from R1C1 to A1, and `ss:ArrayRange`. `.xls`, HTML and tab-separated text accept the option and give plain values.
- `FormulaValue` has the exported fields `Formula`, `Result` and `Array`, and the builders `WithResult`, `WithArray` and `Value()`.
- `Cell.Value` and the values of `WriteObjects` accept a formula value. The writer writes a live formula with its result. With `Array`, it writes an array formula (`t="array"` and the range). A read and a write of the same values keep the formulas. A shared formula becomes a plain formula in each cell. A formula value with an error text as result makes an error cell (`t="e"`). A text result stays text, also with `DetectNumbers`.
- Limits: a formula has 8,192 characters in `.xlsx` (also after the shift of a shared dependant) and 32,768 in SpreadsheetML. A sheet has 65,536 shared masters and 32 MiB of shared formula data. The reader counts 320 bytes for each master. Formula text counts against `WithMaxTextBytes` or `WithMaxTextChars` and against the text limit of one row. A bad shared or array reference causes `CodeBadValue`. A limit causes `CodeLimit`.
- Array rules for the writer and for both readers. The formula is in the top left cell of the range. The range has 1,048,576 cells at most. Ranges do not overlap. No formula is inside a range. The writer gives an error. The readers give `CodeBadValue`.
- 98 conformance files in `testdata/formulas` and 16 writer cases `formula-value-*`. They compare with the npm package 0.22.1. `TestFormulasMatchTheTextOfExcel` compares the formulas of two files that Excel saved with the text that Excel reports.
- Unit tests of the tokenizer, the shift, the R1C1 converter, the readers and the writer. Heap tests that check the live heap after a collection. `FuzzFormula` and `TestFormulaMutants`. `FuzzFormula` ran for 10 minutes: 1,660,694 inputs with 12 workers and no failure.
- `BenchmarkReadFormulas100k` and `BenchmarkReadFormulasOff100k`.
- `FuzzWriterFormulaRoundTrip` writes formula values and reads them again.

### Changed

- The conformance tests use the npm package 0.22.1. All older fixtures did not change after the regeneration. The regeneration also made four read files from the writer cases (`writer-formula-value-*`).
- `FormulaValue` had no fields that you could read. It now has `Formula`, `Result` and `Array`.
- `XlsxToCSV`, `XlsxToJSON`, `XlsToXlsx` and the command never read formulas. They ignore `ReadOptions.Formulas`, so they write the saved results as before.
- The reader keeps the text capture of an enclosing `<t>` or `<v>` when an inner `<v>`, `<t>` or `<f>` element closes. The npm package 0.22.0 and later have the same change.
- `BenchmarkRead100k` (no formulas): 235.3 ms before and 230.9 ms after the change (median of 6 runs). The allocations did not change.

### Fixed

- A file with 1,048,576 wide array formulas (`A1:XFD1`, `A2:XFD2` and so on) took 20.9 s with `Formulas`. The array rules now use a tree over the 16,384 columns, so each formula costs a fixed number of steps. The same file takes 0.9 s, 1.35 times the time without the option. The accept and refuse results are the same. The npm package 0.22.0 had column loops. Version 0.22.1 has the same fix.
- On 32-bit platforms, `si="4294967296"` was the shared index 0, and `A1:XFD262144` passed the limit of 1,048,576 cells. The reader and the writer now compute both with 64-bit numbers. The npm package is not affected.
- A SpreadsheetML formula that grows in the R1C1 conversion (up to 8 times) had no limit on its output. The conversion now stops when the output is longer than 32,768 characters, and the reader gives `CodeLimit`. The npm package 0.22.1 has the same limit. Version 0.22.0 checked only the input. Two new conformance files (`s-r1c1-growth-error` and `s-r1c1-growth-under`) cover it.
- The master budget counts the larger of the UTF-8 length of the text and 2 bytes for each UTF-16 unit. CJK masters now count 3 bytes for each character, so 32 MiB of shared data is also 32 MiB in memory. A file of CJK masters can reach the limit earlier than in npm.
- Without `Formulas`, the text of an element `<v>` inside `<t>` of an inline string, and of an inline string inside `<v>`, now continues after the inner element closes. `<is><t>ab<v>1</v>cd</t></is>` gives `abcd`, not `ab`. This is the output of the npm package 0.22.0 and later, so it is a fix toward parity. Two new conformance files cover it.

### Differences from the npm package

- The option is the field `ReadOptions.Formulas`. A formula cell is a `Value` of the kind `ValueFormula`, and `AsFormula` gives the fields.
- The reader gives each row to your loop at once. It has no queue, so the npm pause at 4,194,304 characters of text has no use. The limit of one row is 64 MiB of text bytes, as before. The shifted text of a dependant counts for it.
- The tokenizer works on UTF-8 bytes. The limits count UTF-16 units, as npm does.
- A formula without a saved result has an empty `Result`, not `null`.
- The master budget counts UTF-8 bytes (3 bytes for a CJK character). The npm package counts 2 bytes for each UTF-16 unit.
- Errors of the writer start with `xlsx: `.

## 0.11.0 (2026-12-15)

This version has the same functions as `@faber-eng/xlsx-tools` 0.21.1. The output of files without charts is the same as before, byte for byte, also for files with pictures.

### Added

- Charts. `(*Writer).AddChart(cell, chart)` puts a column, bar, line or pie chart with a fixed size on the open sheet. The chart reads the cells of a data sheet, so it needs no extra memory for the rows. See [Charts](README.md#charts).
- Series data: a column letter (`Values: "B"`, all data rows, resolved when the sheet closes), a range of one column or one row (`Values: "B2:B13"`) or a `WriteObjects` key (`Key: "revenue"`). The name of a series is its header cell, or `Name`.
- The fields of `Chart`: `Grouping`, `Width`, `Height`, `OffsetX`, `OffsetY`, `DataSheet`, `Categories`, `CategoriesKey`, `Title`, `XAxisTitle`, `YAxisTitle`, `Legend`, `DataLabels` (`LabelsPercent` for pie), `NumberFormat`, `NoGridlines`, `NoMarkers` and `Color` for each series. A series without a color gets the Office palette in order.
- A chart on a summary sheet can read a data sheet that is already complete. Write the data sheet first. Then call `AddSheet("Summary", xlsx.AtPosition(0))`.
- The error type `*ChartError` with the codes `CodeBadRange`, `CodeBadSheet`, `CodeBadOption`, `CodeTooManySeries` and `CodeTooManyCharts`. A sheet holds 64 charts, a workbook 4,096, and a chart 255 series.
- The writer builds every range from numbers that it parsed. No text of a caller goes into a formula element. The writer quotes and escapes sheet names.
- The file has no cached chart values. Excel, LibreOffice and Google Sheets read the cells. macOS Quick Look and Numbers show an empty chart.
- Pictures and charts of one sheet share one drawing part. A workbook with charts and no pictures makes no picture store, and `Result.Images` is 0.
- An instruction file for AI agents, `skills/xlsx-tools-go/SKILL.md`. See [Instructions for AI agents](README.md#instructions-for-ai-agents).
- `compare make-plain N` and `compare make-shared N` in `bench/compare` make the input files of the read benchmark. You do not need Node or the npm package to run the benchmark. The files have the same rows and cells as the files of the npm script. The read times stay in the same range.
- The test `readme_samples_test.go` compiles each Go sample in `README.md`. Some samples did not compile before. They compile now.
- A logo in `assets/logo.svg`, and links to the website at the top of `README.md`.
- Example `09-charts`, and the benchmark `bench/charts`. 1,000,000 rows with and without 4 charts take the same time (median of 9 runs: 2.135 s and 2.156 s).
- 54 conformance cases `chart-*`. They compare each part of the file with the npm package 0.21.0, byte for byte. `TestChartRangeVerdictsMatchNpm` compares the verdicts of the range parser for 29,681 inputs. `FuzzChartRange` ran for 3 minutes with 4.4 million inputs and no failure.
- `conformance/excel/check-charts.ps1` opens the files in Excel through COM. It checks that Excel opens each file without a recovery step, and it checks the chart type and the number of points. All 10 files of the Go writer pass. The script does not run with `go test`.

### Fixed

- A sheet name could hold a control character, an invalid UTF-8 byte, U+FFFE or U+FFFF. The XML writer removes these characters. Thus two sheets could get the same name, and Excel could not open the file. Also, a chart could point at the wrong sheet. This error is older than charts. `AddSheet` and `Options.SheetName` now refuse such a name with an error. The npm package 0.21.0 has the same fix.
- The check of the 20,000 entry budget ran only for a workbook with pictures. A workbook with charts and no pictures could get more entries than the reader of this library opens. The writer now checks the budget at each new sheet and fails with a `*WorkbookLimitError` before it writes a file that its own reader refuses.

- Two different keys in one column gave a chart that read the wrong column without an error. An example is `WriteObjects(rows, a, b)` and then `WriteObjects(rows, c, b)`, with a chart on key `a` and a chart on key `c`. Both keys pointed at column A. The writer now keeps the first key of each column. When a column gets a different key, both keys are ambiguous, and `AddChart` fails with `CodeBadRange`. Use a column letter.
- The limit for the stored keys of closed sheets counted characters, not memory. Each stored key now costs its length in UTF-16 units plus 32, against the same limit of 1,048,576. With 1,048,576 one-character keys over 64 sheets, the writer stored 524,288 keys and used 53 MB of heap. It now stores 31,775 keys and uses 25 MB.
- A short key, a sheet name, a title or a series name that came from a long caller string kept the whole long string alive. The writer now copies these texts. A test with a 200 MB parent string keeps the heap under 32 MB. It was 224 MB.

### Changed

- A workbook without charts does not change. The output is byte for byte the same as in 0.10.0. A test pins the hashes of the parts after the unzip, because the deflate code of Go can change between Go versions.
- The anchors of a sheet go to a temporary folder named `xlsx-tools-drawings-*` in `TempDir`, not to the folder of the picture store. The writer removes the folder at the end and on `Abort`.
- The conformance tests use the npm package 0.21.1. The older cases give the same files as before. Two new cases, `chart-error-ambiguous-column-a` and `chart-error-ambiguous-column-c`, compare the error code and the error message with the npm package. The test changes the npm name `writeObjects` to `WriteObjects` first. The fixtures of all other cases did not change.

### Differences from the npm package

- A caller sets `Values` or `Key` for a series, not both. An empty string means "not set". A size of 0 means "not set". npm refuses `width: 0`.
- `NoGridlines` and `NoMarkers` replace `gridlines` and `markers`, so that the zero value is the default.
- `Categories` and `CategoriesKey` are two fields.
- `ChartError.Error()` starts with `xlsx: `. The `Message` field has the npm text.
- The compressed bytes of the parts differ from npm, because the deflate code differs. The parts are the same after the unzip.

## 0.10.0 (2026-12-15)

This version has the same functions as `@faber-eng/xlsx-tools` 0.20.1. The output of files without pictures is the same as before, byte for byte.

### Added

- Pictures. The writer puts PNG, JPEG and GIF pictures on a sheet as floating DrawingML pictures that the writer anchors to a cell. They move and change size with the cell. See [Pictures](README.md#pictures).
- `Cell.Image` takes `Image(source)`, with `.WithSize(width, height)` and `.WithAlt(text)`. `WriteObjects` takes the same value in a map. A source comes from `ImageBytes`, `ImageFile`, `ImageReader` or `ImageDataURI`. A row gets higher for a tall picture. A picture that is too wide or too high becomes smaller and keeps its shape.
- `(*Writer).AddImage(source, cell, options...)` puts a picture with a fixed size on the open sheet, for example a logo. The options are `WithImageSize`, `WithImageOffset` and `WithImageAlt`. The row heights do not change.
- HTML: an `<img>` in a `<td>` or `<th>` makes a picture. The writer decodes only `data:` URIs. The new option `ResolveImage` gives the source for other `src` values. The writer never opens a file and never uses the network for an HTML `src`.
- The options `TempDir`, `MaxImageBytes` (16 MiB), `MaxImages` (100,000), `MaxImageFiles` (10,000), `MaxImageTotalBytes` (1 GiB) and `OnImageError` (`ImageErrorSkip` or `ImageErrorStop`).
- `Result.Images` and `Result.SkippedImages`.
- The error types `*ImageError`, with the codes `CodeBadImage`, `CodeUnsupportedImage`, `CodeImageTooLarge`, `CodeImageSource`, `CodeTooManyImages`, `CodeTooManyImageFiles`, `CodeImageTotalTooLarge` and `CodeTooManyEntries`, and `*WorkbookLimitError` with the code `LIMIT`.
- The writer skips a bad single picture by default. The cell text stays, or the `alt` text becomes the cell text. With `ImageErrorStop`, the writer stops the export. A limit of the workbook always stops the export.
- The writer reads only the header of a picture, with a streaming parser that never decodes pixels. It checks the PNG header checksum and the JPEG frame header. It refuses WebP, BMP, TIFF and SVG with a message that tells what to do.
- The writer keeps no picture bytes in memory. It writes each different picture one time to a temporary file with mode `0600`, in a private folder of `TempDir`. It removes the file at the end, on `Abort` and on each error. It finds equal pictures with SHA-256. The anchors of a sheet go to a second temporary file. The media parts and the drawing use deflate level 1. A test writes 200,000 rows with 20,000 pictures, and the heap changes by less than 4 MB.
- The writer fails before it makes a file with more than 20,000 zip entries, or a file with more than 4,096 sheets. The reader of this library refuses such files.
- The writer fails with a `*WorkbookLimitError` before the output passes 4,294,967,295 bytes, and when one zip entry passes this size. This limit holds for all workbooks, as in the npm package. A reader without Zip64 can then open each file.
- Example `08-images`, and the benchmark `bench/images`. 1,000,000 rows with 10,000 different thumbnails take 4.1 s and 95 MB of peak memory. The same rows without pictures take 1.4 s and 87 MB.
- `FuzzImageHeader` with the seeds of the builders and of the npm corpus. It ran for 5 minutes with 6.2 million inputs and no failure. `TestHeaderVerdictsMatchNpm` compares 6,215 inputs with the verdicts of the npm package.
- 62 conformance cases `image-*`. They compare each part of the file with the npm package 0.20.1, byte for byte.
- Security fixes from the review of this version:
  - `ImageFile` never trusts the size from `Stat`. It reads through a reader with a limit of `MaxImageBytes` plus 1 byte, and it fails when the file passes the limit. A pipe, `/dev/zero` or a file that grows can no longer use unbounded memory.
  - The writer never writes to an `ImageBytes` value. The cache of the bytes sources is in the store of each writer, with at most `MaxImageFiles` entries. Writers in different goroutines can share one logo with no data race and no panic.
  - The package compiles for `GOARCH=386`. The limit constants are `int64`, and the pixel math uses `int64` products. The CI runs `go vet` and `go build` for `GOARCH=386`.
  - The writer limits each side of a picture to 65,535 pixels after it finds the requested size, also for a size that the caller gives. A picture can no longer have an extent past the DrawingML maximum. The npm package 0.20.1 has the same rule. Two new conformance cases cover it.

### Changed

- The conformance tests use the npm package 0.20.1. The older cases give the same files as before.
- `Options` has new fields, and `Result` has two new fields. Code that makes these values with positional fields must use field names.
- A workbook that passes 4 GiB, or has more than 4,096 sheets, now fails with a `*WorkbookLimitError`. Before, the writer wrote a Zip64 file.
- An `<img>` in the HTML of `WriteChunk`, `WriteHeader`, `WriteHTML` and `WriteRows` input now makes a picture when its `src` is a `data:` URI or `ResolveImage` gives a source. Before, the writer ignored it. `Convert` and the conversions of CSV and JSON write no pictures.

### Differences from the npm package

- A size of 0 means "not set". A negative size gives an error.
- `ImageFile` always reads a file. Use `ImageDataURI` for a data URI.
- `ResolveImage` returns an error. `nil, nil` skips the picture.
- `ImageError.Error()` starts with `xlsx: `. The `Message` field has the npm text.
- `Result.Images` and `Result.SkippedImages` are `0`, not missing, when the writer got no picture.
- The compressed bytes of the media parts differ from npm, because the deflate code differs. The parts are the same after the unzip.

## 0.9.0 (2026-12-14)

This version has the same functions as `@faber-eng/xlsx-tools` 0.19.2. The output of files without the new functions is the same as before.

### Added

- The reader opens three more formats that programs save with an `.xls` name. They are HTML tables, SpreadsheetML 2003 files (Excel "XML Spreadsheet 2003") and tab-separated text (Excel "Unicode Text", SAP exports). `ReadRows`, `ReadObjects`, `OpenWorkbook`, `OpenWorkbookReader`, `OpenWorkbookStream`, `XlsxToCSV`, `XlsxToJSON`, `XlsToXlsx` and the command `xlsx-tools` read them. The reader finds the format from the first bytes, not from the file name. `Workbook.Format()` gives `"html"`, `"spreadsheetml"` or `"tsv"`. See [Read HTML tables, SpreadsheetML and tab-separated text](README.md#read-html-tables-spreadsheetml-and-tab-separated-text).
- HTML: each `<table>` is one sheet, named `Table1`, `Table2` and so on. A table in a cell is its own sheet, and its text is not in the outer cell. The reader knows `colspan`, `rowspan` and `<br>` (a line break in the same cell). It knows the Excel attributes `x:num`, `x:str`, `x:bool` and `x:err`. It knows the CSS properties `mso-number-format` and `vnd.ms-excel.numberformat` in a `style` attribute and in a `<style>` element. It never loads an external file. The hidden last row of an Excel "Web Page" save is not a row.
- SpreadsheetML: the reader knows `ss:Index`, `ss:Span`, `ss:MergeAcross`, the date system, the number formats of styles with their `ss:Parent` chain, hidden and very hidden sheets, and rich text. It gives the same rows as the same workbook saved as `.xlsx`. A DOCTYPE or an entity declaration causes `CodeBadXML`.
- Encodings: UTF-8, UTF-16 (with or without a byte order mark, little-endian and big-endian) and windows-1252. Another encoding causes `CodeUnsupported`. An invalid UTF-8 byte becomes U+FFFD, with the same count as Node.js.
- `ReadOptions.NoTypes`. HTML tables and tab-separated text have no cell types. By default the reader gives numbers, `TRUE` and `FALSE`, and ISO dates. Text such as `007`, a number with more than 11 digits, `1.234,56` and `12%` stays text. With `NoTypes` each cell is text. The command option is `--no-types`.
- `WithMaxCells(limit)` for `OpenWorkbook`, `OpenWorkbookReader`, `OpenWorkbookStream`, `ReadRows`, `ReadObjects` and the `Open` field of the conversion options, and the command option `--max-cells`. It limits the cell slots that the workbook gives out. A row has one slot for each column up to its last cell, with the empty cells before it. One counter covers all `Rows` calls of one open workbook and all formats. Past the limit, the reader stops with `CodeLimit`, and the message names `MaxCells`. Without the option, there is no limit. Set it on a server that reads files from users. A file of 180 KB can make 328 million slots. It has one HTML row with 17 cells of `rowspan="65534"` that cover columns 1 to 16,383, and 20,000 short rows. With `WithMaxCells(10_000_000)` the same file stops in less than 1 s.
- `WithMaxUncompressedBytes` counts the bytes that the reader reads from an HTML, SpreadsheetML or tab-separated file, in all passes.
- New limits make a hostile file safe. The limits are 256 levels of XML nesting, 16 levels of nested HTML tables and 256 attributes on a cell tag. A tag has 1,048,576 bytes at most. A file has 65,536 SpreadsheetML styles and 4,096 CSS classes at most. `colspan` stops at 1,000 and `rowspan` stops at 65,534. Each buffer of the new readers has a hard limit, and the work is linear in the size of the file.
- The command `xlsx-tools` reads `.htm`, `.html` and `.xml` files. `--from` takes `html`, `xml` and `spreadsheetml` as other names for a workbook file. `--to html` and `--to xml` cause a usage error.
- `FuzzTextWorkbook`, a native fuzz test. Its seeds are the npm fixtures and the hostile cases. It ran for 11 minutes with 6 workers and made about 2,450,000 inputs without a failure after the fixes below. The mutant test found a panic in the new code and the quadratic header keys. `TestTextWorkbookMutants` runs mutants with a fixed seed on each test run.
- `TestTextConformance` compares 205 files with the npm package 0.19.0: the Excel and hand-written fixtures and the hostile cases. It reads each file as a path, as an `io.ReaderAt` and as a stream, in 5 modes. `TestConvertConformance` has 29 new cases with text input.

### Fixed

- `Workbook.Objects` made the keys of a header with many equal names in quadratic time. Each duplicate searched the suffixes `_2`, `_3` and so on from the start. A header row of 16,384 equal cells (a file of 164 KB) took 11 s in the npm package 0.19.0. The Go version had the same code. The reader now remembers the next suffix for each name. The same header takes 20 ms.
- The XML scanner read the part of a token that was not complete again after each read. A source that returns one byte in each read made the work quadratic. A name of 150,000 bytes took 10.6 s. The scanner now waits for 32 KiB of new bytes before it scans. The same input takes 20 ms.
- The depth counter of the XML scanner went below zero for an end tag with no start tag. The scanner had no limit for the depth. Now an end tag with no start tag causes `CodeBadXML`, and 257 levels cause `CodeLimit`.
- The XML scanner made U+FFFD from a numeric reference to a surrogate (`&#xD800;`). It now refuses a lone surrogate with `CodeBadXML`. A high and a low reference together (`&#xD83D;&#xDE00;`) make one character.
- The `.xlsx` reader kept each sheet name and each relationship attribute without a limit. Now a sheet name has 1,024 bytes at most, and a relationship `Id`, `Type` or `Target` has 4,096 bytes at most. A longer value causes `CodeLimit`.
- The npm package 0.19.0 fixed a queue in the `.xlsx` reader: a sheet of far-right cells (`<c r="XFD1">`) filled the memory. The Go reader has no queue. It gives each row to your loop at once, and a test with 8,000 rows of 16,384 slots keeps the heap under 6 MB. The time still follows the number of slots (0.3 ms for a row of 16,384 slots). `WithMaxCells` is the hard cap.
- An empty HTML cell no longer pads the row. Before, `<td colspan="1000"></td>` made 1,000 empty slots, and the reader cut the trailing empty slots after the work, so `WithMaxCells` never counted them. A file of 160 KB with 16 empty cells of `rowspan="65534" colspan="1000"` and 20,000 short rows took 4.4 s and allocated 19.7 GB. A file of 5.5 MB with 20,000 rows of 16 empty cells of `colspan="1000"` took 53 s and allocated 94 GB. Now an empty cell only moves the column. A cell with a value makes the slots. The first file takes 14 ms. The second takes 130 ms. The reader also skips the columns that an earlier `rowspan` covers in blocks of 64.
- The `x:num`, `x:str`, `x:bool` and `x:err` values of an HTML cell could change before the cell ended, because the next `<td>`, `<th>` or `<tr>` tag overwrote the attribute buffer. The text `<td x:str="AAAA"><td x:str="BBBB"><tr class="CCCCCCC">` gave `BBBB` and `CCCC`. The reader now keeps its own copy of the values.
- On a 32-bit platform, `ss:Span="4294967295"` made a negative row number and passed the row limit. The reader now caps the integer attributes of SpreadsheetML at 16,777,216 before it makes an `int`. `jsParseInt` caps its result at 2,147,483,647, and the `colspan` and `rowspan` reader cannot overflow when it adds a digit.

### Changed

- The reader reads 65,536 bytes from the head of the file to find the format. Before, it read 512 bytes.
- An HTML file with a table, a SpreadsheetML file and a tab-separated file no longer cause `CodeUnsupported`. The reader reads them. `CodeUnsupported` stays for these files. An XML file that is not SpreadsheetML. An HTML page with no table. The main page of an Excel web page with frames. UTF-32 text. An unknown encoding. Comma-separated text.
- The message of the `CodeNotZip` error is now "The file is not a workbook. The reader opens .xlsx files, .xls files (Excel 97-2003), HTML tables, SpreadsheetML 2003 files and tab-separated text." A text file with a comma or a semicolon in its first line now causes `CodeUnsupported` with the hint to use `CSVToXlsx`. Before, it caused `CodeNotZip`.
- The message for an XML file that is not SpreadsheetML is "The file is an XML file, but not a SpreadsheetML 2003 workbook."
- An HTML file that ends inside a comment, a declaration, a `<script>` or `<style>` element, a `<plaintext>` element or a quoted attribute value causes `CodeBadXML`.

### Differences from npm 0.19.0

- Limits for tokens, tags and cell text count UTF-8 bytes. npm counts UTF-16 units. Row text has a limit of 64 MiB in bytes.
- A year from 0 to 99 in the text of a SpreadsheetML `DateTime` is that year. JavaScript adds 1900.
- A lone UTF-16 surrogate in tab-separated text becomes U+FFFD. JavaScript keeps it.
- The messages name the Go options (`MaxCells`, `MaxUncompressedBytes`) and show text with `%q`.
- The tests use the time zone UTC for dates, so `{}` and `{ dateTimeZone: 'utc' }` of the npm options are one run.

## 0.8.0 (2026-12-14)

This version has the same functions as `@faber-eng/xlsx-tools` 0.18.1. The output of files without the new functions is the same as before.

### Added

- An `.xls` reader for Excel 97-2003 files (BIFF8), with no new dependency. `ReadRows`, `ReadObjects`, `OpenWorkbook`, `OpenWorkbookReader`, `OpenWorkbookStream`, `XlsxToCSV`, `XlsxToJSON` and the command `xlsx-tools` open `.xlsx` and `.xls` files. The reader finds the format from the first bytes, not from the file name, so a file with the wrong extension works. See [Read an .xls file](README.md#read-an-xls-file).
- The reader does not load an `.xls` file. It reads the compound file with positional reads (`io.ReaderAt`) and keeps small tables in memory. Each table has a hard limit and a `*ReadError`. The limits are 65,536 FAT sectors, 65,536 directory entries, 8,224 bytes for a record, 1,024 pending rows and 16 nested substreams. The limits for strings, styles and sheets are the same as for `.xlsx`. A damaged file causes an error, not a hang or a crash. The memory test reads 262,144 rows, and the heap does not grow.
- The reader walks each chain of the compound file one time and keeps the sector list of the Workbook stream. It keeps the FAT in memory when the FAT is 8 MiB or less. Each chain walk has a visited bitset. Tests count the reads for a mini stream behind a long, jumping chain, for 3,000 seeks, and for 4,096 sheets. Each case runs in linear time and in less than 1 s.
- `Workbook.Format()` (`"xlsx"` or `"xls"`) and the error code `CodeBadXLS` for a damaged compound file or a damaged BIFF record.
- `WithMaxSourceBytes` for `OpenWorkbook`, `OpenWorkbookReader`, `OpenWorkbookStream`, `ReadRows`, `ReadObjects` and the `Open` field of the conversion options, and the command option `--max-source-bytes`. It limits the size of the source. The copy of a stream to the temporary file stops at the limit, the reader removes the file and the error code is `CodeLimit`. The default is no limit. Set it on a server that reads files from users.
- `XlsToXlsx`, `XlsFileToXlsxFile` and `Workbook.ToXlsx`, and the command `xlsx-tools convert old.xls new.xlsx`. They copy the values of one sheet to a new `.xlsx` file. They copy no formulas, styles, merged cells or other sheets. A missing row and an empty cell have no XML in the new file. The size of the new file follows the number of cells in the source.
- `Row.SkipRows` (row numbers to skip, with no XML) and `Row.Sparse` (write only the cells that have a value, a style or a formula). `XlsToXlsx` uses them.
- A chart sheet or a macro sheet of an `.xls` file is in `Sheets`, as in `.xlsx`. `Rows` of it causes `CodeUnsupported`.
- `FuzzXLS`, a native fuzz test. Its seeds are the npm fixtures and the cases of the test builder. It ran for 10 minutes with 6 workers and made approximately 5,000,000 inputs without a failure. It found one slow input: a file with 4,096 sheets made the reader scan the 65,536 row bits one by one for each sheet. The scan now skips empty bytes. The file is a regression test in `testdata/fuzz`.
- `TestXlsReaderConformance` compares 115 files with the npm package 0.18.1. The files come from three sources: Excel and SheetJS, a port of the npm test builder, and the npm fuzz test. The test reads each file as a path, as an `io.ReaderAt` and as a stream. `TestConvertConformance` has 33 new cases with `.xls` input. It compares the `.xlsx` parts that `XlsToXlsx` writes.
- `WithMaxTextBytes` and `WithMaxTextChars` for `OpenWorkbook`, `OpenWorkbookReader`, `OpenWorkbookStream`, `ReadRows`, `ReadObjects` and the `Open` field of the conversion options, and the command option `--max-text-chars`. They limit the total text that the workbook gives out. The reader counts each text cell (a shared string, inline text, text of a formula) each time a row gives it out. One counter serves all `Rows` calls of one open workbook. A shared string that many cells use counts for each cell. Past the limit, the reader stops with `CodeLimit`, and the message names the option. The default is no limit. Set it with `WithMaxSourceBytes` and `WithMaxUncompressedBytes` on a server that reads files from users. Before, a file of 1 MB could have one string of 32,767 characters and 64,000 cells that point to it. Then the reader gave out 2.1 billion characters. `WithMaxTextBytes` counts UTF-8 bytes and costs one addition for each text cell. `WithMaxTextChars` counts UTF-16 code units, the unit of `maxTextChars` in npm, and costs one scan of each text. The command option `--max-text-chars` uses `WithMaxTextChars`.
- `bench/read` reads an `.xls` file. `BenchmarkReadXls65536` and `BenchmarkReadXls16Sheets` measure the reader.

### Fixed

- The reader lost the 1904 date system when `workbook.xml` had a second `workbookPr` element in its extension list. Excel writes this element (`x15:workbookPr`) in each file that it saves. Dates in a 1904 workbook from Excel were 1,462 days too early. The reader now changes the date system only when the element has the attribute `date1904`. npm 0.18.0 has the same fix.
- The `.xls` reader gave each sheet a start offset but no end. A damaged file could give many sheets (4,096 at most) the same offset, or offsets that overlap. Then a loop over all sheets read the same data again for each sheet. Now each sheet has a range. The range ends at the start of the next sheet in offset order, or at the end of the Workbook stream. A read of all sheets reads each byte of the stream one time at most. A damaged file now fails at open with `CodeBadXLS` in three cases. Two sheets start at the same byte. A sheet starts outside the Workbook stream. A sheet starts inside the workbook globals. A sheet that runs past the start of the next sheet fails with `CodeBadXLS` when you read it. Files that Excel and SheetJS write are not affected.
- `XlsToXlsx` with `OverflowNewSheet` and a small `Writer.MaxRows` counted the rows that it skipped for a gap against each new sheet. A file with cells in row 1 and row 65,536 and `MaxRows` 2 made about 65,535 empty sheets. Now the gap ends at a sheet break, and the next row goes to the top of the new sheet. That file gives 2 sheets.
- A sheet name that `.xlsx` cannot hold, for example an empty name in a damaged `.xls` file, causes a `*ReadError` with the code `CodeBadXLS` (`CodeBadXML` for an `.xlsx` source) in `XlsToXlsx`. Set `Options.SheetName` to give the new sheet a valid name.

### Changed

- An `.xls` file no longer causes `CodeEncrypted`. The reader opens it. A file with a password still causes `CodeEncrypted`, for `.xls` and for `.xlsx`, with a message that names the format.
- A damaged compound file causes `CodeBadXLS`, not `CodeEncrypted`.
- An HTML or XML file with an `.xls` name causes `CodeUnsupported`. The message names the real format (an HTML table or SpreadsheetML 2003) and says to save it as `.xlsx`. Before, it caused `CodeNotZip`.
- Excel 5.0, Excel 95 and Excel 2.x to 4.x files cause `CodeUnsupported` with a message to save them as `.xlsx`.
- The `CodeNotZip` message says "or an .xls file".
- A stream source for an `.xls` file goes to a temporary file on disk, as for `.xlsx`. The copy has no size limit, unless you set `WithMaxSourceBytes`. The temporary file has no `.xlsx` ending.
- A damaged chain in the Workbook stream causes `CodeBadXLS` at the first read of a sheet. It does not wait for the damaged sector.
- If you use a `switch` over `ReadErrorCode` and check that it has all cases, add `CodeBadXLS`.

## 0.7.0 (2026-12-14)

This version has the same functions as `@faber-eng/xlsx-tools` 0.17.1. The output of files without the new functions is the same as before.

### Added

- Conversion between .xlsx and CSV or JSON with streams: `XlsxToCSV`, `XlsxToJSON`, `CSVToXlsx` and `JSONToXlsx`. Each has a path function (`XlsxFileToCSVFile` and so on). `Workbook.ToCSV` and `Workbook.ToJSON` convert an open workbook. Memory does not grow with the number of rows. Each input buffer has a hard limit. A slow destination slows the source. See [Convert files](README.md#convert-files).
- `ConvertError` with a `Code` and a `Record`. The codes have the same text as the npm codes: `BAD_OPTION`, `BAD_CSV`, `BAD_JSON`, `BAD_VALUE`, `FIELD_TOO_LONG`, `TOO_MANY_FIELDS`, `RECORD_TOO_LARGE`, `TOO_DEEP` and `UNKNOWN_KEY`.
- The option `SheetOverflow: OverflowNewSheet` for `CSVToXlsx` and `JSONToXlsx`. It continues on `Sheet1 (2)`, `Sheet1 (3)` and so on, and repeats the header row.
- `JSONToXlsx` stops with `UNKNOWN_KEY` when a later object has a key that the first object does not have. Use `ObjectColumns` or `ExtraKeysIgnore` to accept it.
- The command `xlsx-tools` (`convert` and `sheets`). Install it with `go install github.com/faber-eng/xlsx-tools-go/cmd/xlsx-tools@latest`. See [Command line](README.md#command-line).
- The reader limit `WithMaxUncompressedBytes` for `OpenWorkbook`, `OpenWorkbookReader`, `OpenWorkbookStream`, `ReadRows` and `ReadObjects`. It is one budget of real inflated bytes for all zip entries of one open workbook. A zip entry with a header size above the remaining budget fails at once. The error code is `CodeLimit`.
- Dropdown lists from a formula: `Cell.ListFormula` and `ObjectColumn.ListFormula`. The formula has the limit of 8,192 characters, not 255.
- `Cell.ListLastRow` and `ObjectColumn.ListLastRow` set the last row of the dropdown range, up to 1,048,576. A template with only a header row then gets its dropdown lists.
- `LazyFile` and `NewLazyFile`: an output file that opens at the first byte and that `CloseWithError` removes.
- `TestConvertConformance` compares 149 cases with the npm package 0.17.1. 97 cases convert CSV and JSON to .xlsx, and 38 of them end with an error. The test compares the .xlsx parts one by one. It feeds each input in 3 ways: whole, 7 bytes at a time and 1 byte at a time. 52 cases convert .xlsx to CSV and JSON, and 13 of them end with an error. The test compares the text byte by byte. `TestConformance` has 6 new cases for `ListFormula` and `ListLastRow`. `TestReaderConformance` has 6 new cases for `WithMaxUncompressedBytes`.
- Memory tests. They convert 200,000 rows in each of the 4 directions and check that the heap stays flat. Other tests check that a destination that accepts no data stops the source.
- `bench/convert` measures the 4 conversions.

### Changed

- `Workbook.Objects` uses the same code for the header row as the JSON conversion. The result is the same.
- A CSV field that contains the delimiter gets quotes also when it is a number, a date or a boolean. With the delimiter `.`, the cells 1.5, `a.b` and 2 give `"1.5"."a.b".2`. This port found that npm 0.17.0 wrote `1.5."a.b".2`. npm 0.17.1 has the fix.

## 0.6.0 (2026-12-14)

This version has the same functions as `@faber-eng/xlsx-tools` 0.15.1. The writer does not change.

### Added

- A streaming `.xlsx` reader. `ReadRows(path, options)` gives one row at a time. `ReadObjects(path, options)` uses a header row for the keys. `OpenWorkbook`, `OpenWorkbookReader` and `OpenWorkbookStream` give a `*Workbook` with `Sheets`, `Rows`, `Objects` and `Close`. The functions return `iter.Seq2`, so you use them with `for range`.
- `OpenWorkbookStream` copies an `io.Reader` to a temporary file and removes the file on `Close`, and when the open fails.
- Cell values with the existing `Value` type: text, number, true/false, error text and the saved result of a formula. A number with a date format becomes a `time.Time`. The 1900 and 1904 date systems work. `Value` has the new methods `Kind`, `IsEmpty`, `AsText`, `AsNumber`, `AsBool` and `AsTime`, and the exported kinds `ValueEmpty`, `ValueText`, `ValueNumber`, `ValueBoolean` and `ValueDate`.
- `ReadError` with a `Code` that has the same text as the npm codes. Use `errors.As`.
- Options `Sheet`, `SerialDates`, `Location`, `BlankRows`, `MaxSharedStringBytes` and `HeaderRow`.
- Hard limits for everything that stays in memory. The limits are:
  - Shared strings: 256 MiB (option).
  - Cell styles: 1,000,000.
  - Sheets: 4,096.
  - Zip entries: 20,000.
  - A row: 16,384 cells and 64 MiB of text.

  A token has 1,048,576 bytes at most. See the README.
- The reader checks the CRC-32 of each zip entry that it reads to the end, also the rest of a sheet after the sheet data.
- `TestReaderConformance` reads 70 files with the npm package 0.15.1 and with this library. The files are 8 npm fixtures, 36 files of the writer cases and 26 bad files. The rows and the error codes must be the same.
- Tests for each limit, a bad zip file, a wrong CRC-32, a DOCTYPE, a stream source and an early `break` without an open file. A memory test reads 200,000 rows and checks that the heap does not grow.
- `bench/read` and `BenchmarkRead100k`.

### Changed

- The unexported value kinds are now exported: `ValueEmpty`, `ValueText`, `ValueNumber`, `ValueBoolean` and `ValueDate`. Code outside the package did not use the unexported names.
- The limit `MaxSharedStringBytes` counts the UTF-8 bytes of the text and 6 bytes for each string. The npm package counts 2 bytes for each UTF-16 unit. The default is the same: 268,435,456.
- A row holds 64 MiB of text at most. The npm package 0.15.1 has the same limit, but it counts 33,554,432 characters, not bytes.
## 0.5.0 (2026-12-14)

This version has the same functions as `@faber-eng/xlsx-tools` 0.14.2. The output of files without the new functions is the same as before.

### Added

- Formulas. Use `Cell.Formula` or `data-formula` in HTML. The cell value is the saved result. The workbook asks Excel to calculate on load, only when a formula or a link exists.
- Links. Use `Cell.Link`, or the `href` of the first `<a>` in an HTML cell. The writer makes a `HYPERLINK` formula, so it keeps no link in memory. The cell is blue and underlined.
- Dropdown lists. Use `Cell.List` or `data-list` on a header cell.
- `WriteObjects`, `WriteObjectSeq` and `ObjectColumn`.
- `Formula(text)` with `WithResult`, and `Link(url)` with `WithText`. Only these make formula cells and link cells in `WriteObjects`. A plain map with the key `formula` becomes JSON text.
- `Style.Underline` with `UnderlineOn` and `UnderlineOff`, and `text-decoration` in CSS.
- Limits with errors: a formula has 8,192 characters at most, a link 255 and a dropdown list 255. A dropdown list item cannot contain a comma. A cell cannot have a formula and a link.
- Merged cells use 12 bytes each, and a sheet has at most 1,048,576. More merged cells cause an error.
- Nine conformance cases for these functions.

### Changed

- `WriteObjects` without columns uses the keys of the first object in alphabetical order, because a Go map has no order.
- An empty first call of `WriteObjects` without columns does not fix the columns. The next call with objects sets the columns, as in npm 0.14.2.

## 0.4.0 (2026-12-13)

This version has the same functions as `@faber-eng/xlsx-tools` 0.11.0. It makes the memory use safe for bad input.

### Added

- `TestAbortDoesNotWaitForABlockedOutput` and other tests in `memory_safety_test.go` check each fix.
- Two conformance cases, `colspan-past-last-column` and `long-html-cell-text`.

### Fixed

- A very large `colspan`, for example `colspan="1000000000"`, used all memory. Now the cell stops at the last Excel column, 16,384.
- The HTML reader kept all text of a cell until the writer cut it to 32,767 characters. Now the reader keeps only 32,767 characters.
- `Abort` did not return when the output was a pipe that nobody reads. It waited for the compression goroutine, and this goroutine waited for the pipe. Now `Abort` closes the output with the cause first.

### Changed

- **A cell after column 16,384 causes an error.** Before, the writer wrote a file that Excel cannot open.
- **More than 65,490 different cell styles cause an error.** Before, memory grew with each style, and Excel could not open the file.
- **A number format with more than 255 characters causes an error.**
- **`Abort` returns only the error of the output close, when the output has `CloseWithError`.** Before, it could also return the write error that the close caused.
  What to do: nothing, unless your export makes a new color or format for each row. Then use a small set of colors.

## 0.3.0 (2026-12-13)

This version has the same functions as `@faber-eng/xlsx-tools` 0.10.1. Without the new options, the output is the same as before.

### Added

- `Options.FreezeRows` and `WithFreezeRows` keep the top rows on the screen.
- `Options.AutoFilter` and `WithAutoFilter` add filter buttons to the last header row, with the `_xlnm._FilterDatabase` name.
- `Options.Columns`, `WithColumns` and the `Column` type set `Width`, `Wrap` and `VerticalAlign` for each column.
- `Options.MaxRowHeight` and `WithMaxRowHeight` set the maximum row height.
- `Style.Wrap`, `Style.VerticalAlign`, and the CSS properties `white-space` and `vertical-align`.

### Changed

- **With `ColumnWidths` or `Columns`, the row height comes from the width of each column.** Before, the writer counted 30 characters for each line in all columns.
  What to do: nothing, unless you use `ColumnWidths` and want the old heights. Set `MaxRowHeight` to stop very high rows.

## 0.2.0 (2026-12-13)

This version has the same functions as `@faber-eng/xlsx-tools` 0.9.0. You do not have to change your code.

### Added

- `Options.ColumnWidths` and `WithColumnWidths` set the width of each column, in characters, from column A. With fixed widths, the writer does not hold back the first rows.
- `ErrExportStopped` is the error that the reader of a pipe gets when you call `Abort(nil)`.

### Changed

- **`Abort(cause)` calls `CloseWithError(cause)` on the output, if the output has this method.** An `*io.PipeWriter` is an example. Before, the reader of the pipe waited for more data. Now the reader gets the error, so an upload does not keep a partial file.
  What to do: nothing. Do not call `CloseWithError` on the pipe again after `Abort`.

## 0.1.0 (2026-12-06)

The first version. It has the same functions as `@faber-eng/xlsx-tools` 0.8.0.

- `NewWriter` and `CreateFile` write a large export row by row with low memory.
- `WriteHeader`, `WriteChunk` and `WriteHTML` read HTML rows. `WriteRows` and `WriteSeq` take `Row` values without HTML.
- `AddSheet` adds sheets in any tab order.
- `data-type`, `data-format` and `data-value` make number, date and true/false cells.
- `Convert` converts all tables in an HTML string.
- `ErrSheetRowLimit` and `SheetRowLimitError` stop an export that is too large for one sheet.
- 1,000,000 rows take 5 to 7 seconds with a peak memory of 15 MB.
