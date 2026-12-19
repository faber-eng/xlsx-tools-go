# 24: Web frameworks

This example sends an `.xlsx` file as an HTTP download. The program uses `net/http` only. The same `writeOrders` function works in Gin and in Echo.

```sh
go run ./examples/24-web-frameworks
go run ./examples/24-web-frameworks -check
```

The first command starts a server. Open `http://localhost:3000/orders.xlsx`. The server listens on this computer only. To accept other computers, set `-addr :3000`.

The flag `-check` starts a server on a free port, requests the file once, saves it to `examples/output/24-web-frameworks.xlsx` and stops.

## What it shows

- **Write to the response.** `xlsx.NewWriter(w, options)` takes the response writer. The file goes out while the writer makes it.
- **Headers first.** Set `Content-Type` and `Content-Disposition` before the first write.
- **Stop with the client.** `r.Context()` ends when the client leaves. The loop checks it for each row.
- **Errors in the middle of a download.** The server sent the status already. The handler calls `panic(http.ErrAbortHandler)`. The server then closes the connection, and the client sees a broken download.

- **Server timeouts.** The server has `ReadHeaderTimeout` of 10 seconds. It has `WriteTimeout` of 5 minutes. A download that takes longer than `WriteTimeout` stops. Set a longer value for a large export.

## Gin

Put `writeOrders` and `xlsxContentType` from `main.go` in your module. Then use this handler:

```go
router := gin.New()
router.GET("/orders.xlsx", func(c *gin.Context) {
    c.Header("Content-Type", xlsxContentType)
    c.Header("Content-Disposition", `attachment; filename="orders.xlsx"`)
    if err := writeOrders(c.Request.Context(), c.Writer); err != nil {
        log.Printf("export: %v", err)
        panic(http.ErrAbortHandler)
    }
})
log.Fatal(router.Run("localhost:3000"))
```

The snippet uses `gin.New()` and not `gin.Default()`. `gin.Default()` adds the `Recovery` middleware, and `Recovery` catches `http.ErrAbortHandler`. The connection then ends normally, and the client gets a short file that looks complete. Do not use `Recovery` on a download route. Add `gin.Logger()` if you want a log.

## Echo

The snippet uses Echo v5 (`github.com/labstack/echo/v5`). In v5, the handler takes `*echo.Context`.

```go
e := echo.New()
e.GET("/orders.xlsx", func(c *echo.Context) error {
    c.Response().Header().Set("Content-Type", xlsxContentType)
    c.Response().Header().Set("Content-Disposition", `attachment; filename="orders.xlsx"`)
    if err := writeOrders(c.Request().Context(), c.Response()); err != nil {
        log.Printf("export: %v", err)
        panic(http.ErrAbortHandler)
    }
    return nil
})
log.Fatal(e.Start("localhost:3000"))
```

The Gin and Echo code is not part of this module. CI does not build it. This keeps the library free of dependencies.

## Check

The files in `expected/` hold the stdout and the cell values of the downloaded file.

```sh
go test ./examples/
```

Next: [25-command-line-job](../25-command-line-job/README.md)
