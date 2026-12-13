# xlsx-tools-go

Make and read Excel (`.xlsx`) files in Go.

This is the Go version of [`@faber-eng/xlsx-tools`](https://github.com/faber-eng/xlsx-tools). For the same input, the two libraries write the same sheet XML. For the same file, they read the same rows. Tests compare the writer with the npm package 0.14.2 and the reader with the npm package 0.15.1. Versions 0.15.0 and 0.15.1 of npm change no writer function.

- **Use the HTML that you have.** Your table and its CSS styles become the Excel file. `colspan` and `rowspan` become merged cells.
- **Large files, low memory.** The library writes the file in parts. 1,000,000 rows take 5 to 7 seconds. Memory use stays at approximately 15 MB for 1,000 rows or 1,000,000 rows.
- **Read large files.** `ReadRows` reads 1,000,000 rows in 2.7 seconds with 15 MB of memory. See [Read files](#read-files).
- **Numbers and dates.** Declare the type in the header. Excel can then calculate with the values.
- **More than one sheet.** Write each sheet in turn. Put the tabs in any order.
- **Send the file anywhere.** Write to a file, to an HTTP response, or to any `io.Writer`.
- **One dependency:** [`golang.org/x/net/html`](https://pkg.go.dev/golang.org/x/net/html).

## Install

```sh
go get github.com/faber-eng/xlsx-tools-go
```

You need Go 1.26 or later.

## Start

### A small table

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

### A large table from a database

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

### Rows without HTML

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

### Formulas, links and dropdown lists

A formula is a text, with or without the first `=`. The cell value is the saved result. The workbook asks Excel to calculate all formulas when it opens. A formula has 8,192 characters at most.

```go
{Value: xlsx.Number(3), Formula: "B2*C2"}
```

In HTML, use `data-formula` on a cell: `<td data-formula="B2*C2">3</td>`.

A link makes a `HYPERLINK` formula in the cell. The cell is blue and underlined, unless the style sets a color or an underline. The cell value is the shown text. Without a value, the shown text is the link. In HTML, the `href` of the first `<a>` in a cell is the link.

```go
{Value: xlsx.Text("Docs"), Link: "https://example.com/docs"}
{Value: xlsx.Text("Jump"), Link: "#Sheet2!A1"}
```

- The schemes `http`, `https`, `mailto`, `ftp` and `file` make a link. A link that starts with `#` goes to a cell. A link without a scheme, for example `page.html`, also makes a link. Other schemes, for example `javascript:`, make no link.
- A link has 255 characters at most. This is the Excel limit of `HYPERLINK`.
- A cell cannot have a formula and a link. This causes an error.

A dropdown list is in the header cell. It applies to the data rows of the column. Items cannot contain a comma. The items have 255 characters at most.

```go
{Value: xlsx.Text("Status"), List: []string{"Open", "Closed"}}
```

In HTML, use `data-list="Open, Closed"` on a `<th>`.

`Style.Underline` is `UnderlineOn` or `UnderlineOff`. In CSS, `text-decoration: underline` and `text-decoration: none` set it.

### Objects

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

## Examples

The [`examples`](examples/README.md) folder has 7 programs. They use the same data as the examples of the npm package.

```sh
go run ./examples/01-flat-table
```

## Speed and memory

These results come from a Windows 10 laptop (AMD Ryzen 5 4600H) with Go 1.27. Each row has 5 columns with styles, a number column and a date column.

| Rows | Library | Time | Memory (peak) | File size |
|---|---|---|---|---|
| 100,000 | npm 0.8.0 | 1.9 s | 238 MB | 1.9 MB |
| 100,000 | **Go** | **0.5 to 1.2 s** | **15 MB** | **2.7 MB** |
| 1,000,000 | npm 0.8.0 | 15 s | 352 MB | 18 MB |
| 1,000,000 | **Go** | **5 to 7 s** | **15 MB** | **28 MB** |

"Memory (peak)" is the largest memory use of the process during the export. The Go files are larger in this table because the test rows are different. The compression is the same as zlib level 5 or 6.

The library compresses the sheet in a second goroutine. Thus, the HTML parser and the compression run at the same time.

Run the benchmarks:

```sh
go test -run '^$' -bench Export -benchmem
```

## API

### `CreateFile(path, options)` and `NewWriter(output, options)`

`CreateFile` makes the file. If the export fails, `Abort` removes the partial file.

`NewWriter` writes to an `io.Writer`, for example an `http.ResponseWriter`. `Close` does not close this writer. Close it yourself.

| Method | What it does |
|---|---|
| `WriteHeader(html string)` | Writes the header rows of the open sheet. Call it one time for each sheet, before the data rows. |
| `WriteHeaderRows(rows []Row)` | The same as `WriteHeader`, with `Row` values. |
| `WriteChunk(html string)` | Writes data rows from an HTML fragment that contains `<tr>` elements. |
| `WriteHTML(input io.Reader)` | The same as `WriteChunk`. It reads the HTML from a reader. |
| `WriteRows(rows []Row)` | Writes data rows without HTML. |
| `WriteSeq(rows iter.Seq[Row])` | Writes data rows from an iterator. |
| `AddSheet(name string, options ...SheetOption)` | Completes the open sheet and starts a new sheet. Before the first row, it gives a name to the first sheet. |
| `Close() (Result, error)` | Completes the file. Call it one time, after the last row. |
| `Abort(cause error) error` | Stops the export. Removes the partial file of `CreateFile`. If the output has a `CloseWithError` method, for example `*io.PipeWriter`, `Abort` calls it with `cause`. The reader then gets the error, not a complete file. Without a cause, the reader gets `ErrExportStopped`. |
| `RowCount() int` | The number of rows in the open sheet, with the header rows. |
| `RemainingRows() int` | The number of rows that the open sheet can still hold. |

When a method returns an error, the writer stops the export. The next calls return an error.

`Options`:

| Field | Default | What it does |
|---|---|---|
| `SheetName` | `"Sheet1"` | The name of the first sheet. |
| `ColumnWidths` | none | The width of each column of the first sheet, in characters, from column A. For example `[]float64{8, 40}`. Each width is more than 0 and not more than 255. With this field, the writer does not calculate the widths and does not hold back rows. Columns after the last width get the Excel default width. |
| `Columns`, `FreezeRows`, `AutoFilter`, `MaxRowHeight` | none | See [Sheet layout](#sheet-layout). |
| `WidthSampleRows` | `1000` | The number of rows that the writer uses to calculate the column widths, when you do not set `ColumnWidths`. |
| `ExpectedRows` | `0` | The number of data rows that you expect. If this number is more than the sheet limit, `NewWriter` fails before it writes data. |
| `MaxRows` | `1048576` | The maximum number of rows in each sheet. Use a smaller value to test the limit. |
| `DetectNumbers` | `false` | Converts plain number text such as `1234.5` in body cells to numbers. Text with a leading zero (`007`) or more than 11 digits stays text. |
| `Location` | `time.Local` | The time zone for a `time.Time` value, and for date text with an offset such as `Z`. Use `time.UTC` to keep UTC times. |
| `Logger` | none | A function that receives progress messages. The writer does not write to the console. |

### More than one sheet

```go
if err := writer.AddSheet("Summary", xlsx.AtPosition(0)); err != nil {
	return err
}
```

- `AtPosition(n)` sets the tab position, from 0. The default is after the last tab.
- `WithExpectedRows(n)` gives the number of data rows that you expect in this sheet.
- `WithColumnWidths(8, 40)` sets the width of each column of this sheet, in characters, from column A.
- `WithColumns`, `WithFreezeRows`, `WithAutoFilter` and `WithMaxRowHeight` set the layout of this sheet. See [Sheet layout](#sheet-layout).
- Each sheet has its own header, column widths and row limit.
- You cannot go back to a sheet after `AddSheet`.
- `Close` returns each sheet in tab order, with its number of rows.

### `Convert(output, html, options)`

Converts all tables in an HTML string to one sheet. If the HTML has no table, `Convert` returns `ErrNoTable`. The full HTML string stays in memory. For large exports, use `NewWriter`.

### `Escape(text)`

Replaces `&`, `<`, `>`, `"` and `'` with HTML entities. Use it on each value that you put into the HTML.

### Values

| Function | Excel cell |
|---|---|
| `Text(string)` | Text. |
| `Number(float64)`, `Int(int64)` | A number. |
| `Bool(bool)` | TRUE or FALSE. |
| `Date(time.Time)` | A date. Excel shows it with the number format of the cell or the column. |
| `Empty()` | An empty cell. The zero `Value` is also empty. |

### Errors

| Error | When |
|---|---|
| `ErrSheetRowLimit`, `*SheetRowLimitError` | A sheet gets more rows than `MaxRows`. Use `errors.Is` or `errors.As`. The error has the fields `Limit` and `Rows`. |
| `ErrNoTable` | `Convert` gets HTML without a table. |

## Read files

The reader streams an `.xlsx` file. It gives one row at a time. Memory does not grow with the number of rows.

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
}

workbook, err := xlsx.OpenWorkbook("in.xlsx")
if err != nil {
	return err
}
defer workbook.Close()
for _, sheet := range workbook.Sheets() {
	for row, err := range workbook.Rows(xlsx.ReadOptions{Sheet: xlsx.SheetByIndex(sheet.Index)}) {
		_, _ = row, err
	}
}
```

The signatures:

```go
func ReadRows(path string, options ReadOptions) iter.Seq2[ReadRow, error]
func ReadObjects(path string, options ReadOptions) iter.Seq2[ReadObject, error]
func OpenWorkbook(path string) (*Workbook, error)
func OpenWorkbookReader(source io.ReaderAt, size int64) (*Workbook, error)
func OpenWorkbookStream(source io.Reader) (*Workbook, error)
func (w *Workbook) Sheets() []SheetInfo
func (w *Workbook) Rows(options ReadOptions) iter.Seq2[ReadRow, error]
func (w *Workbook) Objects(options ReadOptions) iter.Seq2[ReadObject, error]
func (w *Workbook) Close() error
```

`OpenWorkbookReader` reads from a file or from bytes in memory (`bytes.NewReader`). The caller owns the source. `OpenWorkbookStream` copies the stream to a temporary file and reads that file. `Close` removes the temporary file. The open call also removes the file when it fails. The temporary file uses disk, not memory.

A `break` in the loop closes the zip entry. `ReadRows` and `ReadObjects` close the file when the loop ends, breaks or fails. A `Workbook` keeps its file until `Close`. The reader starts no goroutine. Do not put all rows into one slice, because then memory grows with the file. Several loops can read one `Workbook` at the same time.

A `ReadRow` has `Number` (the Excel row number, from 1) and `Values`. Index 0 of `Values` is column A. Each row has a new `Values` slice, so you can keep it. A row has no empty cells at its end.

### Options

| Option | Default | Meaning |
|---|---|---|
| `Sheet` | the first sheet | `SheetByName(name)` or `SheetByIndex(index)`. An unknown sheet causes an error that lists the names. |
| `SerialDates` | `false` | With `true`, a number with a date format stays a number. |
| `Location` | `time.Local` | The time zone of a date. The same meaning as `Options.Location` of the writer, so write and read give the same time. |
| `BlankRows` | `false` | With `true`, rows that are not in the file come as rows without values, so `Number` has no gaps. |
| `MaxSharedStringBytes` | 268,435,456 | The limit for the shared string table. See below. 0 gives the default. |
| `HeaderRow` | the first row with a value | `Objects` and `ReadObjects` only. The row number of the header. |

### Values

The reader uses the `Value` type of the writer. Use `Kind()`, `AsText`, `AsNumber`, `AsBool` and `AsTime`.

| In the file | You get |
|---|---|
| Text (shared, inline or formula text) | `ValueText` |
| Number | `ValueNumber` |
| Number with a date or time format | `ValueDate` (a `time.Time`), or `ValueNumber` with `SerialDates` |
| `TRUE` or `FALSE` | `ValueBoolean` |
| Error such as `#DIV/0!` | `ValueText` with the error text |
| Formula | The result that the file saved. The reader gives no formula text. |
| Empty cell | `ValueEmpty` |

A time without a date gives a `time.Time` on 1899-12-30. The 1904 date system works. The reader decodes `_x000D_` escapes and the 5 XML names and numeric references. It does not accept a DTD or custom entities. A text that is not valid UTF-8 gets the character U+FFFD for each wrong byte.

A `Text` value from a shared string points into the shared string table. If you keep it, you keep a chunk of approximately 64 KiB of the table. Copy the text with `strings.Clone` to avoid this.

`ReadObject` has `Number`, `Keys`, `Values`, `Get(key)` and `Map()`. `Keys` and `Values` have the order of the header. All rows share the `Keys` slice. Do not change it. An empty header gives the column letter, for example `C`. A duplicate header gives `name_2`, `name_3`. Cells after the last header are not in the object. The reader skips rows before the header and rows with no value.

### Read errors

All read errors are `*ReadError`. Use `errors.As`. `Code` is one of `CodeNotZip`, `CodeBadZip`, `CodeEncrypted`, `CodeMissingPart`, `CodeBadXML`, `CodeBadValue`, `CodeLimit`, `CodeUnsupported`, `CodeUnknownSheet`, `CodeClosed` and `CodeIO`. The code texts are the same as in the npm package. An encrypted file or an old `.xls` file causes the message `The file is encrypted or is an .xls file`.

The reader checks the CRC-32 of each zip entry that it reads to the end. This includes the rest of a sheet after `</sheetData>`. A damaged entry causes `CodeBadZip`. If your loop stops early, the reader does not check the rest of the entry. A wrong option value (a negative `MaxSharedStringBytes` or `HeaderRow`) causes a plain error.

### Memory of the reader

The reader holds one block of 64 KiB of the sheet and one row. It reads the next block when your loop asks for the next row. These parts stay in memory until the sheet or the file ends. Each has a size and a hard limit. Past a limit, the reader stops with a `*ReadError`.

| What | Size | Limit |
|---|---|---|
| Shared strings, until `Close()` | The text bytes and 6 bytes for each string, counted. 73.9 bytes of heap for each string of 67 bytes, measured with 100,000 strings | `MaxSharedStringBytes`, 256 MiB |
| Cell styles | 1 byte for each style | 1,000,000 styles, 65,536 number formats |
| Zip directory | 163 bytes for each entry, measured (20,000 entries use 3.3 MB) | 20,000 entries, 1,024 bytes in a name |
| Sheet list and relationships | small | 4,096 sheets, 8,192 relationships |
| One XML token (text, attribute) | kept only when incomplete at the end of a block | 1,048,576 bytes |
| One row | 64 bytes for each cell, and its text | 16,384 cells, 64 MiB of text |
| One zip entry | 2 buffers of 32 KiB and the inflate state. Nothing grows | stops when it inflates past its declared size |

A file with many different strings needs memory for them. Set `MaxSharedStringBytes` higher only when you have the memory. The test `TestReadingManyRowsKeepsTheHeapFlat` reads 200,000 rows and checks that the heap after a garbage collection does not change.

### Speed

`bench/read` reads a file and prints the time and the peak memory. These numbers come from the files that `bench/compare/read.js` of the npm package makes: 5 columns, 1,000,000 rows. The first file has no shared strings. The second file comes from `exceljs` and has approximately 2,000,000 different strings. Each number is the median of 3 runs on Windows 10 (AMD Ryzen 5 4600H) with Go 1.27. The peak memory is the peak working set of the process.

| File | 100,000 rows | Peak memory | 1,000,000 rows | Peak memory |
|---|---|---|---|---|
| Plain (no shared strings) | 0.27 s | 12 MB | 2.7 s | 15 MB |
| Shared strings | 0.24 s | 19 MB | 2.4 s | 115 MB |

Run it:

```sh
go run ./bench/read file.xlsx
go test -run '^$' -bench Read -benchmem
```

## Numbers and dates

By default, each value is text. To make numbers, dates and true/false values that Excel can calculate with, give the type in the header.

```go
header := `<tr>
	<th>Item</th>
	<th data-type="number" data-format="#,##0.00">Amount</th>
	<th data-type="date" data-format="dd mmm yyyy">Date</th>
	<th data-type="boolean">Paid</th>
</tr>`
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
| `datetime` | `2026-12-05 14:30`, `2026-12-05T14:30:00Z` |
| `boolean` | `true`, `false`, `yes`, `no`, `1`, `0` |
| `text` | All text. Use it for IDs such as `007`. |

- **Text that does not match the type stays text.** The export does not fail.
- **Use `data-value` for formatted text.** For `$1,299.50`, write `<td data-value="1299.5">$1,299.50</td>`.
- **Dates before 1 March 1900 stay text.** Excel shows these dates incorrectly.
- **A date without a format** gets `yyyy-mm-dd`. A date and time without a format gets `yyyy-mm-dd hh:mm:ss`.

## Styles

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

The default style is Calibri 11, centered text that goes on more than one line when necessary, thin borders and a white background.

## Merged cells

- `colspan` and `rowspan` become merged cells in Excel.
- A `rowspan` can continue from one `WriteChunk` call to the next. You can split the pages at any row.
- A `rowspan` that goes past the last row stops at the last row.
- A row with no cells is not written. For an empty row, write one empty cell: `xlsx.Row{Cells: []xlsx.Cell{{}}}`.

## Sheet layout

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
```

| Field | Default | What it does |
|---|---|---|
| `Columns` | none | Settings for each column, from column A. `Width` is the width in characters, from more than 0 to 255. `0` gives no width. `Wrap: xlsx.WrapOff` keeps the text on one line, and the text does not make the row higher. `VerticalAlign` is `"top"`, `"center"` or `"bottom"`. |
| `ColumnWidths` | none | The width of each column, from column A. A `Width` in `Columns` replaces the same entry. |
| `FreezeRows` | `0` | The number of top rows that stay on the screen when you scroll. Use the number of header rows. |
| `AutoFilter` | `false` | Adds filter buttons to the last header row. The filter covers all columns and all rows of the sheet. |
| `MaxRowHeight` | `409.5` | The maximum row height in points, from 15 to 409.5. `0` gives the default. |

For a new sheet, use `WithColumns`, `WithColumnWidths`, `WithFreezeRows`, `WithAutoFilter` and `WithMaxRowHeight` in `AddSheet`. If you call `AddSheet` before the first row, the first sheet keeps the fields of `Options` that `AddSheet` does not set. `WithAutoFilter(false)` and `WithFreezeRows(0)` turn off the fields of `Options`.

Row height:

- Without `Columns` and `ColumnWidths`, the writer counts 30 characters for each line.
- With `Columns` or `ColumnWidths`, the writer uses the width of each column. A text of 100 characters in a column with a width of 20 gets 5 lines. Each line break in the text starts a new line. A column without a width uses the Excel default width of 8.43.
- A cell with `WrapOff`, or with the CSS `white-space: nowrap`, has one line.
- The style of a cell has priority over the settings of its column. `Style.Wrap` and `Style.VerticalAlign` set the same values for one cell. The CSS properties `white-space` and `vertical-align` set them in HTML.

## Limits

- **1,048,576 rows in each sheet**, with the header. More rows cause a `SheetRowLimitError`. Start a new sheet with `AddSheet` before the limit.
- **Column widths** come from the first 1,000 rows. Change this number with `WidthSampleRows`, or set each width with `ColumnWidths`.
- **Cell text** stops at 32,767 characters. This is the Excel limit for one cell. The HTML reader keeps only these characters.
- **16,384 columns in each sheet.** A `colspan` that goes past the last column stops at column XFD. A cell that starts after column XFD causes an error.
- **65,490 different cell styles.** More styles cause an error, because Excel cannot open the file. Use fewer different colors, fonts, borders, alignments or number formats.
- **255 characters in a number format.** A longer format causes an error.
- **1,048,576 merged cells in each sheet.** Merged cells use 12 bytes each, until the sheet is complete. More merged cells cause an error. Use fewer `colspan` and `rowspan` cells, or start a new sheet with `AddSheet`.
- **8,192 characters in a formula, 255 in a link, 255 in a dropdown list.** A longer text causes an error.
- **The reader gives cell values only.** It gives no styles, formulas, images or charts. See [Read files](#read-files) for the reader limits.

## Memory

Memory stays flat for any number of rows when you obey these rules:

1. Send rows in parts, for example 1,000 rows for each call. The HTML of one `WriteChunk` call, or the rows of one `WriteRows` call, stay in memory until the call is complete.
2. Set `ColumnWidths` or `Columns` for very long text. Without fixed widths, the writer keeps the first 1,000 rows in memory to calculate the widths.
3. Keep the number of different styles low. The writer keeps each different style in memory until the end of the file.
4. Call `Abort` when something fails. It removes the partial file. It also closes the output with the cause, if the output has a `CloseWithError` method, so that `Abort` does not wait for a blocked reader.
5. Use one writer from one goroutine. The writer does not have a lock.

Merged cells and different styles are the parts of memory that grow. A merged cell uses 12 bytes, and a sheet has 1,048,576 at most, so merged cells use 12.6 MB at most. A dropdown list stays in memory until the end of the sheet: one entry for each column, 255 characters at most. A formula or a link stays in memory only while the writer writes its row. A link does not use a `<hyperlinks>` element, because this element would keep all links until the end of the sheet. `Convert` keeps all rows of the HTML in memory.

## Work on this repository

```sh
go test -race ./...
go vet ./...
gofmt -l .
```

The test `TestConformance` compares the output with files in `testdata/conformance`. The npm package 0.14.2 made these files. The test `TestReaderConformance` compares the rows that the reader gives with the rows that the npm package 0.15.1 gives for each file in `testdata/read/files`. To make them again after you change `cases.json`:

```sh
cd conformance
npm install
npm run generate
npm run generate:read
```

Read [`AGENTS.md`](AGENTS.md) and [`MEMORY.md`](MEMORY.md) before you change the code.

## License

MIT
