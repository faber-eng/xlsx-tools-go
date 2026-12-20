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
- **No partial file.** The tool writes to a temporary file in the folder of `-out`. On success it renames the temporary file to `-out`, and this replaces an old `-out` file in one step. After an error, it removes the temporary file and does not change an old `-out` file.
- **Testable.** The `run` function takes the arguments and the output streams. It returns the exit code. Only `main` calls `os.Exit`.

## Check

The test runs the tool 5 times: a good file, `bad.csv`, no flags, `-h` and the same path for `-in` and `-out`. `expected/stdout.txt` holds the output and the exit code of each run. The test also checks the cell values of `25-orders.xlsx` and that `25-bad.xlsx` does not exist. The test also checks that the output folder holds no temporary file.

```sh
go test ./examples/
```

Next: [26-fill-template](../26-fill-template/README.md)
