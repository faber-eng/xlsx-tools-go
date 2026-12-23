# 05: Outputs

The writer sends the file to a file path or to an `io.Writer`. This example writes the same table to a file, to an HTTP response and to a buffer.

```sh
go run ./examples/05-outputs
```

Output: `examples/output/05-outputs-file.xlsx`

## File

```go
writer, err := xlsx.CreateFile("/data/exports/report.xlsx", xlsx.Options{})
```

`Abort` removes the new data. An old file at the path does not change.

## HTTP response

```go
response.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
response.Header().Set("Content-Disposition", `attachment; filename="report.xlsx"`)
writer, err := xlsx.NewWriter(response, xlsx.Options{})
```

- Do not set `Content-Length`. The size is not known before the end.
- Do all checks (permissions, filters, row count) before you write the first row. After the server sends the headers, it cannot send an error page.
- `Abort` does not close the response. If an error occurs, the download is incomplete. Write the error to your log.
- Use this for exports that complete in less time than the timeout of your server or proxy. For large exports, write the file in a background job.

## Other destinations

`xlsx.NewWriter` accepts any `io.Writer`. It does not close the writer that you give it. To send the file to Amazon S3, give the writer the write end of an `io.Pipe`. Read the other end in the upload. Close the write end after `Close`.

## Buffer

```go
var buffer bytes.Buffer
writer, err := xlsx.NewWriter(&buffer, xlsx.Options{})
```

A buffer holds the full file in memory. A file with 1,000,000 rows is about 32 MB. Use a buffer only for small files. For large files, use a file path or a stream.

Previous: [04-large-export](../04-large-export/README.md). Next: [06-multiple-sheets](../06-multiple-sheets/README.md). Back to [all examples](../README.md)
