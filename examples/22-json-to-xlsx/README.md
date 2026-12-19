# 22: JSON to XLSX

This example converts a JSON array and an NDJSON file to `.xlsx` files. It also shows two errors that the converter reports.

```sh
go run ./examples/22-json-to-xlsx
```

Input files: `orders.json` (an array of 3 objects) and `events.ndjson` (3 lines).

Output: `examples/output/22-orders.xlsx` and `examples/output/22-events.xlsx`

## What it shows

- **File to file.** `xlsx.JSONFileToXlsxFile` reads the objects one at a time. Memory use stays flat.
- **Columns.** `ObjectColumns` sets the header text, the type and the format of each column. Without it, the first object gives the keys.
- **Types from text.** `Types: true` turns date text such as `2026-11-03T08:15:00Z` into a date cell.
- **Extra keys.** The third event has a key that the first event does not have. By default this is an error. `ExtraKeysIgnore` drops the key.
- **Errors.** `xlsx.ConvertError` has a `Code`, the object number in `Record` and a `Message`. The program shows `UNKNOWN_KEY` and `TOO_DEEP`.
- **Format.** `FormatNDJSON` reads one object on each line. The default finds the format from the first bytes.

## Check

The files in `expected/` hold the stdout and the cell values of both output files.

```sh
go test ./examples/
```

Next: [23-stop-export-on-timeout](../23-stop-export-on-timeout/README.md)
