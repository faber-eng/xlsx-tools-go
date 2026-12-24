# 25: Command-line job

This example is a small tool that converts a CSV file to `.xlsx`. It has flags and exit codes. A scheduler can run it.

```sh
go run ./examples/25-command-line-job -in examples/25-command-line-job/orders.csv -out examples/output/25-orders.xlsx -sheet Orders
```

Input files: `orders.csv` and `bad.csv`. The file `bad.csv` has a quote that does not close.

Output: `examples/output/25-orders.xlsx`

## Flags

| Flag | Meaning |
|---|---|
| `-in` | The CSV file to read. Required. |
| `-out` | The `.xlsx` file to write. Required. |
| `-sheet` | The name of the sheet. The default is `Sheet1`. |
| `-delimiter` | The CSV delimiter. The default is `auto`. |

## Exit codes

| Code | Meaning |
|---|---|
| 0 | The tool wrote the file, or `-h` printed the usage on stdout. |
| 1 | The conversion failed. The message is on stderr. |
| 2 | The flags are wrong, or `-in` and `-out` are the same file. The usage is on stderr. |

## What it shows

- **One call.** `xlsx.CSVFileToXlsxFile` reads the CSV and writes the `.xlsx` file in a stream.
- **Error codes.** `xlsx.ConvertError` has a `Code`. The tool prints it, for example `BAD_CSV`.
- **No partial file.** `CSVFileToXlsxFile` puts the new file at `-out` only when the conversion completes. After an error, an old `-out` file does not change. The tool does not need its own temporary file.
- **Testable.** The `run` function takes the arguments and the output streams. It returns the exit code. Only `main` calls `os.Exit`.

## Check

The test runs the tool 6 times. It uses a good file, and `bad.csv` with a new and an old `-out` file. It also uses the same path for `-in` and `-out`, no flags, and `-h`. `expected/stdout.txt` holds the output and the exit code of each run. The test also checks the cell values of `25-orders.xlsx` and that `25-bad.xlsx` does not exist. The test also checks that the output folder holds no temporary file.

```sh
go test ./examples/
```

Next: [26-fill-template](../26-fill-template/README.md)
