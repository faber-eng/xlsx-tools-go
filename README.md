# xlsx-tools-go

Make Excel (`.xlsx`) files from HTML tables in Go.

This is the Go version of [`@faber-eng/xlsx-tools`](https://github.com/faber-eng/xlsx-tools). For the same input, the two libraries write the same sheet XML. A test compares the output of each version with the output of the npm package 0.11.0.

- **Use the HTML that you have.** Your table and its CSS styles become the Excel file. `colspan` and `rowspan` become merged cells.
- **Large files, low memory.** The library writes the file in parts. 1,000,000 rows take 5 to 7 seconds. Memory use stays at approximately 15 MB for 1,000 rows or 1,000,000 rows.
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
- **Merged cells use memory** until the sheet is complete.
- **No images, charts or formulas.** The library writes files. It does not read them.

## Memory

Memory stays flat for any number of rows when you obey these rules:

1. Send rows in parts, for example 1,000 rows for each call. The HTML of one `WriteChunk` call, or the rows of one `WriteRows` call, stay in memory until the call is complete.
2. Set `ColumnWidths` or `Columns` for very long text. Without fixed widths, the writer keeps the first 1,000 rows in memory to calculate the widths.
3. Keep the number of different styles low. The writer keeps each different style in memory until the end of the file.
4. Call `Abort` when something fails. It removes the partial file. It also closes the output with the cause, if the output has a `CloseWithError` method, so that `Abort` does not wait for a blocked reader.
5. Use one writer from one goroutine. The writer does not have a lock.

Merged cells and different styles are the parts of memory that grow. `Convert` keeps all rows of the HTML in memory.

## Work on this repository

```sh
go test -race ./...
go vet ./...
gofmt -l .
```

The test `TestConformance` compares the output with files in `testdata/conformance`. The npm package 0.11.0 made these files. To make them again after you change `cases.json`:

```sh
cd conformance
npm install
npm run generate
```

Read [`AGENTS.md`](AGENTS.md) and [`MEMORY.md`](MEMORY.md) before you change the code.

## License

MIT
