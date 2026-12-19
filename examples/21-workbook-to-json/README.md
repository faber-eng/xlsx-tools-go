# 21: Workbook to JSON

This example converts a sheet to a JSON array and to NDJSON. The sheet has a title row above the header row. It can also serve the JSON over HTTP.

```sh
go run ./examples/21-workbook-to-json
go run ./examples/21-workbook-to-json -serve
```

Input file: `orders.xlsx`. Row 1 has a title. Row 2 has the keys.

Output: `examples/output/21-orders.json` and `examples/output/21-orders.ndjson`

The flag `-serve` starts a server on `http://localhost:8080`. The paths are `/orders.json` and `/orders.ndjson`.

## What it shows

- **File to file.** `xlsx.XlsxFileToJSONFile` converts without a list of rows in memory.
- **Header row.** `ReadOptions.HeaderRow: 2` uses row 2 for the keys. The reader skips the title row.
- **Formats.** `FormatJSON` writes one array. `FormatNDJSON` writes one object on each line.
- **Types.** Numbers and true/false values keep their type. An empty cell becomes `null`. A date becomes text.
- **HTTP.** `workbook.ToJSON(response, options)` writes straight to the response. Memory use stays flat for large sheets.
- **Errors in HTTP.** An error before the first write gives status 500. An error after the first write calls `panic(http.ErrAbortHandler)`, so the client sees a broken download and not a cut body with status 200.
- **Server timeouts.** The server has `ReadHeaderTimeout` of 10 seconds and `WriteTimeout` of 2 minutes. A download that takes longer than `WriteTimeout` stops. Set a longer value for a large sheet.

## Check

The files in `expected/` are the exact bytes of both output files and the stdout. The test does not start the server.

```sh
go test ./examples/
```

Next: [22-json-to-xlsx](../22-json-to-xlsx/README.md)
