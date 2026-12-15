# Compare with other Go libraries

This folder is its own Go module. It has a `replace` directive to `../..`. The `go.mod` and `go.sum` of the library do not change.

## Libraries

| Name | Library | Use |
|---|---|---|
| `ours` | xlsx-tools-go | `CreateFile` and `WriteRows`, `ReadRows`, `XlsxFileToCSVFile` |
| `excelize` | `github.com/xuri/excelize/v2` | `StreamWriter`, the `Rows()` iterator, `encoding/csv` |
| `excelize-getrows` | `github.com/xuri/excelize/v2` | `GetRows` (read only) |
| `tealeg` | `github.com/tealeg/xlsx/v3` | Write the whole book in memory. Read with `OpenFile` and `ForEachRow`. |

## Operations

| Operation | Test |
|---|---|
| `write` | Write the header and N rows. 5 columns: ID (integer), Name, Email, Amount (decimal), Status. |
| `write-styled` | The same rows. The header is bold with a fill. The Amount column has the number format `#,##0.00`. |
| `read-plain` | Read a file that has inline strings. |
| `read-shared` | Read a file with shared strings (approximately 2,000,000 different strings for 1,000,000 rows). |
| `csv` | Convert the plain file to CSV. `ours` uses `XlsxFileToCSVFile`. `excelize` uses `Rows()` and `encoding/csv`. |

The data is the same as in `bench/compare/all.js` of the npm package. A run is correct only when it counts N + 1 rows (the header and N rows).

## Method

- Each case is one process. The program prints one line of JSON.
- The time is the wall-clock time of the operation.
- The memory is the peak working set of the process. On Windows it comes from `GetProcessMemoryInfo`. On Linux it comes from `VmHWM`.
- `run` does each case 3 times and prints the median.
- A run that is longer than 10 minutes stops. The table shows the timeout.
- The read cases use the files that `compare make-plain` and `compare make-shared` make. The npm script `bench/compare/read.js` makes files with the same rows.

## Commands

Build, make the input files and run the full set. The computer must do no other work.

```sh
cd bench/compare
go build -o compare.exe .
./compare.exe make-plain 1000000
./compare.exe make-shared 1000000
./compare.exe run 1000000
```

`make-plain` writes inline strings with the writer of xlsx-tools-go. `make-shared` writes a shared string table with a small streaming writer in `make.go`. The files go to the temporary folder of the system. To use a different folder, set `COMPARE_DIR`.

Run one case:

```sh
./compare.exe excelize write-styled 1000000
```

Check a written file with the two readers:

```sh
./compare.exe verify FILE 1000001
```

A `run` deletes the files that it writes. Set `COMPARE_KEEP=1` to keep them.

For a quick test, make the input files with 10000 rows and run `./compare.exe run 10000`.
