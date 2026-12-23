# 23: Stop an export on a timeout

This example stops an export when a `context.Context` ends. The partial file does not stay on the disk.

```sh
go run ./examples/23-stop-export-on-timeout
```

Output: `examples/output/23-stop-export-on-timeout.xlsx`. This is the file of the run with no limit.

## What it shows

The program runs the same export 4 times:

| Run | Result |
|---|---|
| No limit | 21 rows, the header and 20 orders. |
| Canceled before the start | `context canceled`. |
| Canceled after 10 rows | `context canceled`. |
| Deadline in the past | `context deadline exceeded`. |

- **Check the context for each page.** `ctx.Err()` runs before each page. A cancel stops the export at the next page.
- **Abort.** `writer.Abort(err)` removes the new data. An old file at the path does not change. The program joins the error and the abort result with `errors.Join`.
- **No partial file.** After each stopped run, the program checks the path. The file does not exist.
- **Page size.** A small page stops the export soon. A page of 1,000 rows is a good size for a real export.

The writer has no `context` parameter. Your loop checks the context.

## Use it in a real job

Make the context in `main`. Pass it to your export function.

```go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
defer stop()
ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
defer cancel()

rows, err := exportOrders(ctx, "orders.xlsx", afterPage)
```

- `signal.NotifyContext` ends the context on Ctrl+C.
- `context.WithTimeout` ends the context after 30 seconds.
- In an HTTP handler, use `r.Context()`. It ends when the client leaves.
- Pass the context to your database query too. Then the query stops with the export.

## Check

The program has no timer, so the result is the same on each run. The files in `expected/` hold the stdout and the cell values of the complete file.

```sh
go test ./examples/
```

Next: [24-web-frameworks](../24-web-frameworks/README.md)
