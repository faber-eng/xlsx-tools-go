# 04: Large export

This example writes 1,000,000 styled rows. Memory use stays flat: it does not increase with the number of rows.

```sh
go run ./examples/04-large-export
go run ./examples/04-large-export 100000
```

The argument is the number of rows. The default is 1,000,000.

Output: `examples/output/04-large-export.xlsx`

The example does not read a JSON file. It makes the rows in pages of 10,000 and does not keep them after it writes them.

## Results

The example prints the time and the memory that the Go runtime got from the system. On a Windows 10 laptop, the run with 1,000,000 rows takes about 6.5 seconds. The runtime gets about 24 MB from the system. The file is about 32 MB.

## Options for large exports

- `ExpectedRows`: the number of rows that you expect. If it is more than the Excel limit, the writer fails before it writes data.
- `Logger`: a function that receives progress messages every 100,000 rows.
- `WidthSampleRows`: the number of rows for the column widths. The default is 1,000.

## Limits

- One sheet holds a maximum of 1,048,576 rows, with the header rows. A larger export fails with `*xlsx.SheetRowLimitError`. Use `errors.Is(err, xlsx.ErrSheetRowLimit)` or `errors.As` to find this error. Split the data into more than one sheet or file.
- Merged cells stay in memory until the end of the sheet. A table with a merge on each row uses more memory.

Previous: [03-grouped-rowspan](../03-grouped-rowspan/README.md). Next: [05-outputs](../05-outputs/README.md)
