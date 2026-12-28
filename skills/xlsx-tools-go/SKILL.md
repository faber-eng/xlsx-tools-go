---
name: xlsx-tools-go
description: Make and read Excel (.xlsx) files in Go with github.com/faber-eng/xlsx-tools-go. Use when Go code exports database rows, API data or an HTML table to .xlsx. Use it to stream an Excel download from an HTTP handler. Use it to read an uploaded .xlsx, .xls or .ods file, or to convert between .xlsx and CSV or JSON. Use it also for large exports with low memory.
---

# Make Excel files with xlsx-tools-go

The library writes a styled `.xlsx` file in parts. Memory stays flat for any number of rows. It also reads `.xlsx`, `.xls` and `.ods` files. It converts them to CSV and JSON, and CSV and JSON to `.xlsx`. Import it as `xlsx "github.com/faber-eng/xlsx-tools-go"`. It needs Go 1.26 or later.

## Choose the API

| Case | Use |
|---|---|
| A small table that is already one HTML string | `xlsx.Convert(output, html, xlsx.Options{})` |
| Rows from a database or an API, any size | `CreateFile(path, options)` or `NewWriter(output, options)` |
| Rows as Go values, no HTML | `WriteRows`, `WriteSeq` (`xlsx.Row`) or `WriteObjects`, `WriteObjectSeq` (`map[string]any`) |
| Rows as HTML from a reader | `WriteHTML(reader)`. `WriteChunk(string)` is the same for a string. |
| A CSV or JSON file to .xlsx | `CSVToXlsx`, `JSONToXlsx` |
| An .xlsx file to CSV or JSON | `XlsxToCSV`, `XlsxToJSON` |
| An old .xls file to .xlsx | `XlsToXlsx` |
| Your own rows to a CSV file, row by row | `CreateCSVFile(path, options)` or `NewCSVWriter(output, options)`, then `WriteRow` or `WriteRows` with `[]xlsx.Value`, then `Close` |
| Read rows from a file | `ReadRows`, `ReadObjects`, `OpenWorkbook` |
| Put the rows of a small sheet in a slice | `xlsx.Collect(xlsx.ReadRows(path, options), maxRows)`. 0 gives the limit of 100,000 rows. Past the limit, it returns `*ReadError` with `CodeLimit`. |
| A hidden sheet | `Options.SheetState` for the first sheet, `WithSheetState` in `AddSheet`. At least one sheet must stay visible. |
| Read the formula text of an .xlsx file | `ReadOptions{Formulas: true}` |
| A picture in a cell or a logo on a sheet | `Cell.Image`, `AddImage` |
| A column, bar, line or pie chart | `AddChart` |

`Convert`, the conversions and `XlsToXlsx` write no pictures and no charts. Each conversion has a file form: `CSVFileToXlsxFile`, `XlsxFileToCSVFile` and so on.

## The pattern for database rows

```go
func writeOrders(path string, pages [][]Order) error {
	writer, err := xlsx.CreateFile(path, xlsx.Options{SheetName: "Orders"})
	if err != nil {
		return err
	}
	header := `<tr style="font-weight:bold"><th>Order</th><th data-type="number" data-format="#,##0.00">Total</th></tr>`
	if err := writer.WriteHeader(header); err != nil {
		return errors.Join(err, writer.Abort(err))
	}
	for _, page := range pages {
		var rows strings.Builder
		for _, order := range page {
			rows.WriteString("<tr><td>")
			rows.WriteString(xlsx.Escape(order.Number))
			rows.WriteString("</td><td>")
			rows.WriteString(strconv.FormatFloat(order.Total, 'f', 2, 64))
			rows.WriteString("</td></tr>")
		}
		if err := writer.WriteChunk(rows.String()); err != nil {
			return errors.Join(err, writer.Abort(err))
		}
	}
	_, err = writer.Close()
	return err
}
```

For Go values, skip the HTML. It is faster:

```go
func writeRows(writer *xlsx.Writer) error {
	rows := []xlsx.Row{{Cells: []xlsx.Cell{
		{Value: xlsx.Text("Laptop")},
		{Value: xlsx.Number(1299.5), Style: xlsx.Style{NumberFormat: "#,##0.00"}},
		{Value: xlsx.Date(time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))},
		{Value: xlsx.Bool(true)},
	}}}
	return writer.WriteRows(rows)
}
```

When each cell has only a value, use `WriteValues`. It makes the same file as `WriteRows` with `Cell{Value: v}` cells, and it needs no `Cell`:

```go
func writeValues(writer *xlsx.Writer) error {
	rows := [][]xlsx.Value{
		{xlsx.Text("Laptop"), xlsx.Number(1299.5), xlsx.Bool(true)},
		{xlsx.Text("Phone"), xlsx.Number(799), xlsx.Bool(false)},
	}
	return writer.WriteValues(rows)
}
```

`WriteValues` cells have no style, link, list, picture, colspan or rowspan. Use `WriteRows` for those. For a big export, make the `[][]xlsx.Value` one time and fill it again for each batch. The writer keeps no reference to your slices after the call.

## Speed

- `Options.Compression: xlsx.CompressionFast` uses a faster deflate level for all sheets. The CPU time is smaller and the file is larger. The default `xlsx.CompressionDefault` keeps the bytes of earlier versions. It also works in the `Writer` options of the conversions.
- The writer is synchronous by default. `Options.Async: true` compresses in a second goroutine. It saves wall time only, and it costs more CPU time.

## Rules

1. **Always call `xlsx.Escape` on a value from data** that you put into HTML. It escapes `&`, `<`, `>`, `"` and `'`. `WriteRows` and `WriteObjects` need no escape.
2. **Write the header one time for each sheet, before the data rows.** Use `WriteHeader`. `WriteObjects` writes the header with the first call of a sheet.
3. **Send one page at a time**, about 1,000 rows. Do not load all rows into one slice. Use keyset pagination: `WHERE id > $cursor ORDER BY id LIMIT $n`.
4. **Check each error.** When a write method returns an error, the writer stops the export. Each next call returns an error.
5. **Call `Abort(err)` on your own errors**, for example a database error. `Abort` is safe to call again after a writer error.
6. **Use plain `for` loops.** Do not build rows with `map` and `join` chains.
7. **Use one writer from one goroutine.** The writer has no lock. Only `Abort` is safe from another goroutine.
8. **Call `Close` one time**, after the last row. `Close` does not close the output of `NewWriter`. Close it yourself.
9. **Keep the number of different colors and formats low.** More than 65,490 different cell styles cause an error.

## Stream to an HTTP response

Set the headers before the first write. Do not set `Content-Length`.

```go
func exportHandler(response http.ResponseWriter, request *http.Request) {
	response.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	response.Header().Set("Content-Disposition", `attachment; filename="orders.xlsx"`)
	writer, err := xlsx.NewWriter(response, xlsx.Options{SheetName: "Orders"})
	if err != nil {
		http.Error(response, "The export failed.", http.StatusInternalServerError)
		return
	}
	if err := exportOrders(request.Context(), writer); err != nil {
		panic(http.ErrAbortHandler)
	}
}
```

The function `exportOrders` is your code. It writes all rows, calls `Abort` on an error and calls `Close` at the end.

- After the first write, the status 200 is gone. You cannot send an error status.
- A plain `http.ResponseWriter` has no `CloseWithError` method. `Abort` cannot tell the client about the error. Without more work, the handler returns and the server ends the response as if it were complete. The client gets a truncated file that looks like a complete download.
- **On an error, the handler must `panic(http.ErrAbortHandler)`.** The server then breaks the connection, and the client sees a failed download. The server does not log this panic.
- A `*io.PipeWriter` has `CloseWithError`. `Abort(cause)` calls it, so the reader of the pipe gets `cause`. Without a cause, the reader gets `xlsx.ErrExportStopped`.

## Write to a file

`CreateFile` writes to a temporary file in the folder of the output. `Close` renames it over the output. If the export fails, call `Abort`. The old file then does not change. Do not write to a `.part` file yourself.

- The new file does not keep the access list of the old file. For a private report, limit the folder.
- The user must have the right to make files in the folder. In a container, mount the folder and not one file.
- To write directly into a file, open it with `os.Create` and pass it to `NewWriter`. A failed export then destroys the old file.

## Context and cancel

No function of the library takes a `context.Context`. Check `ctx.Err()` between batches. Stop the export with `Abort`. `Abort` is safe from any goroutine: a running call then returns an error. For a timeout, check the context between the writes:

```go
func exportOrders(ctx context.Context, writer *xlsx.Writer) error {
	header := `<tr style="font-weight:bold"><th>Order</th><th>Total</th></tr>`
	if err := writer.WriteHeader(header); err != nil {
		return errors.Join(err, writer.Abort(err))
	}
	cursor := 0
	for {
		if err := ctx.Err(); err != nil {
			return errors.Join(err, writer.Abort(err))
		}
		page, err := fetchOrders(ctx, cursor)
		if err != nil {
			return errors.Join(err, writer.Abort(err))
		}
		if len(page) == 0 {
			break
		}
		var rows strings.Builder
		for _, order := range page {
			rows.WriteString("<tr><td>")
			rows.WriteString(xlsx.Escape(order.Number))
			rows.WriteString("</td><td>")
			rows.WriteString(strconv.FormatFloat(order.Total, 'f', 2, 64))
			rows.WriteString("</td></tr>")
			cursor = order.ID
		}
		if err := writer.WriteChunk(rows.String()); err != nil {
			return errors.Join(err, writer.Abort(err))
		}
	}
	_, err := writer.Close()
	return err
}
```

Do the same in a read loop: check `ctx.Err()` in the body and `break` or `return`.

## Numbers and dates

Values in HTML are text by default. Declare the type in the header, so `SUM`, sorting and date filters work:

```go
const header = `<tr>
	<th>Item</th>
	<th data-type="number" data-format="#,##0.00">Amount</th>
	<th data-type="date" data-format="dd mmm yyyy">Date</th>
	<th data-type="boolean">Paid</th>
</tr>`
```

- Types: `number`, `date`, `datetime`, `boolean`, `text`. A `<th>` type applies to the column. A `<td>` type applies to that cell.
- Put the raw value in the cell, or in `data-value` when the text has a format.
- Dates are ISO 8601 text: `2026-12-05` or `2026-12-05T14:30:00Z`. Set `Options.Location` for the time zone. The default is `time.Local`.
- Text that does not match the type stays text. Use `data-type="text"` for IDs with leading zeros.
- `Options.DetectNumbers` converts plain number text in body cells. It is off by default.
- With `WriteRows`, use `xlsx.Text`, `xlsx.Number`, `xlsx.Int`, `xlsx.Bool` and `xlsx.Date`.

## Objects

```go
func writeObjects(writer *xlsx.Writer, items []map[string]any) error {
	columns := []xlsx.ObjectColumn{
		{Key: "name", Header: "Name"},
		{Key: "qty", Header: "Quantity", Type: xlsx.TypeNumber, Format: "#,##0"},
		{Key: "total", Header: "Total"},
		{Key: "site", Header: "Site"},
	}
	return writer.WriteObjects(items, columns...)
}
```

- Without columns, the keys of the first object are the columns, in alphabetical order.
- Use `xlsx.Formula("B2*2").WithResult(xlsx.Number(2400))` (add `.WithArray("C2:C4")` for an array formula) and `xlsx.Link(url).WithText(xlsx.Text("Example"))` for formulas and links. A text such as `=1+1` stays data. A map or a slice becomes JSON text.
- `WriteObjectSeq` takes an `iter.Seq[map[string]any]`. `WriteSeq` takes an `iter.Seq[xlsx.Row]`.

## More than one sheet and the row limit

A sheet holds 1,048,576 rows at most, with the header. `Options.MaxRows` can set a lower limit. A write past the limit stops the export with `*xlsx.SheetRowLimitError`. It has the fields `Limit` and `Rows`. `errors.Is(err, xlsx.ErrSheetRowLimit)` also works.

For a writer, you start the new sheet. Check `RemainingRows()` before each page, and call `AddSheet` when the page does not fit:

```go
func writePage(writer *xlsx.Writer, rows []xlsx.Row, sheetNumber int) (int, error) {
	if writer.RemainingRows() < len(rows) {
		sheetNumber++
		name := "Orders " + strconv.Itoa(sheetNumber)
		if err := writer.AddSheet(name); err != nil {
			return sheetNumber, err
		}
		if err := writer.WriteHeaderRows(headerRows()); err != nil {
			return sheetNumber, err
		}
	}
	return sheetNumber, writer.WriteRows(rows)
}
```

- `AddSheet` completes the open sheet. You cannot go back to it. Write each sheet in full, then the next.
- `xlsx.AtPosition(0)` makes the tab first. `xlsx.WithColumnWidths`, `xlsx.WithFreezeRows`, `xlsx.WithAutoFilter` and `xlsx.WithExpectedRows` set the layout of one sheet.
- Sheet names must be different. Upper case and lower case letters count as the same.
- `Options.ExpectedRows` fails in `NewWriter`, before the first write, when the number is more than the limit.

`OverflowNewSheet` is an option of the conversions only: `CSVToXlsxOptions.SheetOverflow`, `JSONToXlsxOptions.SheetOverflow` and `XlsToXlsxOptions.SheetOverflow`. The default `OverflowError` returns `*SheetRowLimitError` when a sheet is full. `OverflowNewSheet` continues on `Sheet1 (2)`, `Sheet1 (3)` and so on, and repeats the header row:

```go
func csvToXlsx(source io.Reader, output io.Writer) error {
	_, err := xlsx.CSVToXlsx(source, output, xlsx.CSVToXlsxOptions{
		SheetOverflow: xlsx.OverflowNewSheet,
	})
	return err
}
```

## Sheet layout

- `Options.FreezeRows: 1` keeps the header on the screen. Use the number of header rows.
- `Options.AutoFilter: true` adds filter buttons to the last header row.
- `Options.ColumnWidths: []float64{8, 40}` sets the widths from column A, in characters. Without it, the widths come from the first 1,000 rows (`WidthSampleRows`).
- `Options.MaxRowHeight` stops very high rows.
- `Options.Columns` sets width, wrap and vertical alignment for each column.
- Use the same settings in `AddSheet` with the `With...` options.

## Styles

- `style` on `<tr>`, `<th>` and `<td>`. A cell style has priority over the row style.
- CSS: `background-color`, `color`, `font-size` (px), `font-weight`, `text-align`, `border`, `border-color`, `border-style`, `white-space` (`nowrap`), `vertical-align`.
- Classes: `text-left`, `text-center`, `text-right`, `bold`, `font-bold`, `font-normal`, `border-none`.
- `colspan` and `rowspan` become merged cells. A `rowspan` can continue into the next `WriteChunk`.

## Pictures and charts

```go
func addPictureAndChart(writer *xlsx.Writer) error {
	if err := writer.AddImage(xlsx.ImageFile("logo.png"), "F1", xlsx.WithImageSize(120, 40), xlsx.WithImageAlt("Logo")); err != nil {
		return err
	}
	return writer.AddChart("F10", xlsx.Chart{
		Type:       xlsx.ChartColumn,
		Categories: "A",
		Series:     []xlsx.ChartSeries{{Values: "B"}},
		Title:      "Revenue",
	})
}
```

- A picture is PNG, JPEG or GIF. Make an `ImageSource` with `ImageBytes`, `ImageFile`, `ImageReader` or `ImageDataURI`. Put a picture in a row with `Cell.Image` set to `xlsx.Image(source)`, or in objects with an `xlsx.Image(source)` value.
- An `<img src="data:...">` in HTML works. Other `src` values need `Options.ResolveImage`. The writer never opens a file or the network for an HTML `src`.
- The writer skips a bad picture and counts it in `Result.SkippedImages`. `OnImageError: xlsx.ImageErrorStop` returns `*xlsx.ImageError` instead. Picture bytes go to a temporary file in `Options.TempDir`.
- Chart types: `ChartColumn`, `ChartBar`, `ChartLine` and `ChartPie` (exactly one series). `Grouping: xlsx.ChartStacked` is for column and bar charts. `DataLabels: xlsx.LabelsPercent` is for pie charts.
- `Values` and `Categories` are a column letter (`"B"`, all data rows), a range of one column or one row (`"B2:B13"`, capital letters, no sheet name). `Key` and `CategoriesKey` give the column of a `WriteObjects` key.
- The data sheet (`DataSheet`, default the open sheet) must be open or complete. Write the data sheet first. Then call `AddSheet("Summary", xlsx.AtPosition(0))` and add the charts with `DataSheet: "Sheet1"`.
- The file has no cached chart values. Excel, LibreOffice and Google Sheets draw the chart. macOS Quick Look and Numbers show an empty chart.
- A bad chart returns `*xlsx.ChartError` with `CodeBadRange`, `CodeBadSheet`, `CodeBadOption`, `CodeTooManySeries` or `CodeTooManyCharts`. The limits are 255 series, 64 charts on a sheet and 4,096 in a workbook. The error stops the writer. An old file at the path does not change, and each later call fails, also `Close`. A key is ambiguous when it is in two columns, or when a different key is in its column. Use a column letter then.

## Read files

```go
func readOrders(path string) error {
	options := []xlsx.OpenOption{
		xlsx.WithMaxSourceBytes(50 << 20),
		xlsx.WithMaxUncompressedBytes(500 << 20),
		xlsx.WithMaxTextBytes(200 << 20),
		xlsx.WithMaxCells(10_000_000),
	}
	readOptions := xlsx.ReadOptions{Sheet: xlsx.SheetByName("Orders")}
	for row, err := range xlsx.ReadRows(path, readOptions, options...) {
		if err != nil {
			return describeReadError(err)
		}
		fmt.Println(row.Number, len(row.Values))
	}
	return nil
}

func describeReadError(err error) error {
	var readErr *xlsx.ReadError
	if !errors.As(err, &readErr) {
		return err
	}
	switch readErr.Code {
	case xlsx.CodeLimit:
		return fmt.Errorf("the file is too big: %w", err)
	case xlsx.CodeEncrypted:
		return fmt.Errorf("the file has a password: %w", err)
	case xlsx.CodeWrongPassword:
		return fmt.Errorf("the password is wrong: %w", err)
	case xlsx.CodeNotZip, xlsx.CodeBadZip, xlsx.CodeBadXLS, xlsx.CodeBadXML:
		return fmt.Errorf("the file is not a good workbook: %w", err)
	case xlsx.CodeUnsupported:
		return fmt.Errorf("save the file as .xlsx: %w", err)
	}
	return err
}
```

- `ReadRows` and `ReadObjects` take a path. They close the file when the loop ends, breaks or fails. For bytes in memory, use `OpenWorkbookReader(bytes.NewReader(data), int64(len(data)))`. For a stream, use `OpenWorkbookStream(reader)`. It copies the stream to a temporary file. Call `workbook.Close()` with `defer`.
- Use `for row, err := range`. Do not collect all rows into one slice, because memory then grows with the file.
- The reader finds the format from the first bytes, not from the file name. `workbook.Format()` is `"xlsx"`, `"xls"`, `"ods"`, `"html"`, `"spreadsheetml"` or `"tsv"`.
- A `ReadRow` has `Number` (the Excel row number, from 1) and `Values` (index 0 is column A, no trailing empty cells). A `ReadObject` has `Get(key)`, `Map()`, `Keys` and `Values`. Do not change `Keys`.
- A formula cell gives its saved result. With `ReadOptions{Formulas: true}`, an .xlsx or SpreadsheetML formula cell gives a `ValueFormula` value. See below. A date gives a `time.Time`. Set `ReadOptions.SerialDates` to get the number. Set `ReadOptions.Location` for the time zone.
- **Always set the limits for files from users.** Without an option, the text has a limit of 1 GiB and the cells have a limit of 500,000,000. The size of the source and the inflated bytes have no limit. The options are `WithMaxSourceBytes`, `WithMaxUncompressedBytes`, `WithMaxTextBytes` (or `WithMaxTextChars`) and `WithMaxCells`. They apply to a whole workbook, and they are the last arguments of `ReadRows`, `ReadObjects` and `OpenWorkbook`.
- A read error is `*xlsx.ReadError`. Use `errors.As`. The field `Code` is one of `CodeNotZip`, `CodeBadZip`, `CodeBadXLS`, `CodeEncrypted`, `CodeWrongPassword`, `CodeMissingPart`, `CodeBadXML`, `CodeBadValue`, `CodeLimit`, `CodeUnsupported`, `CodeUnknownSheet`, `CodeClosed` and `CodeIO`.
- `.xls` files are BIFF8 only. A sheet has 65,536 rows and 256 columns at most. Excel 5.0 and 95 files cause `CodeUnsupported`.
- A duration is a number of days, in each file format: a cell with `[h]:mm` and 36 hours gives `1.5`, so hours are the value times 24. A time of day (`h:mm`) and a date give a `time.Time`. Do not set `SerialDates` for durations, because then real dates are numbers too.
- `.ods` files give the results of formulas, not the formulas. Call `Close` on a workbook from `OpenWorkbook`, because an `.ods` file with many sheets can use a temporary file. The library does not write `.ods` files.
- Comma-separated text causes `CodeUnsupported`. Use `CSVToXlsx` for it.
- For an `.xlsx` or `.xls` file with a password, add `xlsx.WithPassword(password)` to the open options. It also works for `OpenTemplate` and for the field `Open` of the conversion options. Without it, the code is `CodeEncrypted`. An `.ods` file with a password does not open. The command line takes `--password-file <file>` or the variable `XLSX_TOOLS_PASSWORD`. Never put a password in a log or in the arguments of a process.
- To write a file with a password, set `Options.Password`, or `TemplateWriterOptions.Password` for a template. A conversion takes it in `Writer.Password`. **An empty text means no password**, so check that the variable has a value before you use it. The first byte of the output arrives in `Close`. The command line takes `--output-password-file <file>` or the variable `XLSX_TOOLS_OUTPUT_PASSWORD`.
- To protect a sheet from changes by accident, set `Options.Protection` to `&xlsx.SheetProtection{Password: password, AllowSort: true}`, or use `xlsx.WithProtection` in `AddSheet`. Unlock cells with `Style{Locked: xlsx.LockOff}`, `Column{Locked: xlsx.LockOff}` or `data-locked="false"`. It is not security: to protect the content, use `Options.Password`. Excel sorts only unlocked cells. No protection of the workbook structure and no hidden formulas.
- Rich text in one cell: `xlsx.RichText(xlsx.Run("Pay "), xlsx.Run("today").Bold().Color("#c00000"))`. For HTML tags such as `<b>` and `<span style="color:red">`, set `Options.RichText`. A number, a formula or a link has no parts. A cell has 1,024 runs at most.
- A note on a cell: `xlsx.Comment("Check this").WithAuthor("Ann").On(xlsx.Int(42))`, or `data-comment` in HTML. `RichComment` takes runs. A workbook has 65,536 comments at most. Templates and the CSV writer refuse a comment, and the reader does not read comments.
- Conditional formats: `Options.ConditionalFormats` or `xlsx.WithConditionalFormats`, with `xlsx.CellValueFormat("C2:C", xlsx.OperatorGreaterThan, xlsx.Int(1000)).WithStyle(...)`, `xlsx.ColorScaleFormat` and `xlsx.DataBarFormat`. `C2:C` ends at the last row. Colors are hex only. Never put text from a stranger into a formula. No icon sets, formula rules or text rules.

### Read formulas

```go
for row, err := range xlsx.ReadRows("in.xlsx", xlsx.ReadOptions{Formulas: true}) {
	if err != nil {
		return err
	}
	for column, value := range row.Values {
		if formula, ok := value.AsFormula(); ok {
			fmt.Println(row.Number, column, formula.Formula, formula.Result.Kind(), formula.Array)
		}
	}
}
```

- `AsFormula` gives a `FormulaValue` with `Formula` (A1 text, no leading `=`), `Result` (a `Value`) and `Array` (the range of an array formula, or an empty text). Other cells do not change.
- The reader makes the text of each shared formula for its own cell. A cell of a data table gives its result. `.xls`, `.ods`, HTML and tab-separated text give plain values.
- A formula has 8,192 characters at most (32,768 in SpreadsheetML). The reader keeps 65,536 shared masters and 32 MiB of shared formula data at most. Past a limit, it stops with `CodeLimit`. A bad shared formula or a bad array range causes `CodeBadValue`.
- Write the values again with `Cell{Value: value}`. The writer writes a live formula with its result. It writes a shared formula as a plain formula in each cell. An array formula must be in the top left cell of its range. Ranges cannot overlap, and no formula can be inside a range.
- A formula from a file that you do not trust is live when you write it again. Check `Formula` first, or write `Result` as a plain value.
- `XlsxToCSV`, `XlsxToJSON`, `XlsToXlsx` and the command never read formulas.

## Convert files

```go
func convertUpload(source io.Reader, output io.Writer) error {
	_, err := xlsx.JSONToXlsx(source, output, xlsx.JSONToXlsxOptions{
		ExtraKeys: xlsx.ExtraKeysIgnore,
	})
	var convertErr *xlsx.ConvertError
	if errors.As(err, &convertErr) {
		return fmt.Errorf("record %d: %s: %w", convertErr.Record, convertErr.Code, err)
	}
	return err
}
```

- `XlsxToCSV(src, dst, XlsxToCSVOptions)` and `XlsxToJSON(src, dst, XlsxToJSONOptions)` return a `ConvertSummary` with `Rows` and `Sheet`. `CSVToXlsx` and `JSONToXlsx` return a `Result`.
- The functions stream. A slow `dst` slows the source. They do not close `dst`. On an error, they call `CloseWithError(err)` on `dst` when it has this method.
- A function that reads a workbook from an `io.Reader` copies it to a temporary file first. To avoid the copy, use a path function or `OpenWorkbook` with `ToCSV` and `ToJSON`. Set the limits in the `Open` field of the options.
- A path function opens the output file at the first byte. A bad input does not replace an existing output file.
- CSV to .xlsx: `Delimiter` (`"auto"` by default), `Encoding` (`"utf8"`, `"latin1"`, `"utf16le"`), `NoHeader`, `NoTypes`, `KeepEmptyLines`. Text such as `007` stays text. A text that starts with `=` is always text.
- JSON to .xlsx: an array of objects or NDJSON. The columns come from the first object. A later object with a new key returns `*ConvertError` with `ConvertUnknownKey`. Set `ObjectColumns` or `ExtraKeys: xlsx.ExtraKeysIgnore` when the objects differ.
- .xlsx to CSV: `Delimiter`, `EOL`, `BOM`, and `EscapeFormulas`. **Set `EscapeFormulas` when people open the CSV in a spreadsheet program and the text comes from users.**
- A `*xlsx.ConvertError` has `Code` and `Record`. The codes are `ConvertBadOption`, `ConvertBadCSV`, `ConvertBadJSON`, `ConvertBadValue`, `ConvertFieldTooLong`, `ConvertTooManyFields`, `ConvertRecordTooBig`, `ConvertTooDeep` and `ConvertUnknownKey`.
- `XlsToXlsx` copies the values of one sheet. It copies no formulas, styles or other sheets. `XlsxToCSV` and `XlsxToJSON` also read `.xls` and `.ods` files.
- Command line: `xlsx-tools convert in.xlsx out.csv`.

### Write a CSV file

```go
csvFile, err := xlsx.CreateCSVFile("report.csv", xlsx.CSVWriterOptions{})
if err != nil {
	return err
}
row := make([]xlsx.Value, 2)
for index := 1; index <= 100000; index++ {
	row[0] = xlsx.Int(int64(index))
	row[1] = xlsx.Text("Customer " + strconv.Itoa(index))
	if err := csvFile.WriteRow(row); err != nil {
		return err
	}
}
summary, err := csvFile.Close()
```

- `NewCSVWriter(output io.Writer, options)` writes to a stream. `WriteRows([][]xlsx.Value)` writes a batch. `RowCount()` counts the rows.
- A write error, a bad value or a row of more than 16,384 values stops the writer. An old file at the path does not change. After that, each call returns an error. `Abort(cause)` does the same, or calls `CloseWithError(cause)` on a pipe. `Abort` after `Close` does nothing, so `defer csvFile.Abort(nil)` is safe.
- `CSVWriterOptions`: `Delimiter` (one character), `EOL` (`"\r\n"` or `"\n"`), `NoBOM`, `NoEscapeFormulas` and `Location`. The byte order mark and the formula escape (a `'` before a text that starts with `=`, `+`, `-`, `@`, a tab or a CR) are on by default.
- The text of each value is the same as in `XlsxToCSV`. The memory is flat: the writer keeps no rows.

## More

- README: https://github.com/faber-eng/xlsx-tools-go#readme
- Examples: https://github.com/faber-eng/xlsx-tools-go/tree/main/examples
