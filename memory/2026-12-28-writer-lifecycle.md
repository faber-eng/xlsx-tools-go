# The end of a writer

A TLA+ model of the writers showed these faults. `writer_lifecycle_test.go` has a test for each one, and one test makes calls in random order.

- **`Abort` waits for the second goroutine.** A handler often does `defer writer.Abort(nil)`. If `Abort` did not wait, `Write` could run after the handler ended. With HTTP/2, that is a panic in our goroutine, and it stops the server.
- **The exception: `Abort` that runs inside the second goroutine.** It cannot wait for itself. It gives the cleanup to the goroutine, which does it when `Write` returns. `calledFromAsyncWriter` looks for `(*asyncWriter).run` in the stack. This costs nothing for a row, a buffer or a call, because only `Abort` does it.
- **A failed cleanup in the goroutine goes to the `Logger`**, because no caller can get the error. The library recovers a panic of the `Logger` there, because a panic in that goroutine stops the process.
- **The stack does not say which writer the goroutine belongs to.** When the output of writer A calls `Abort` of writer B, and both use `Async`, B does not wait. B still cleans up after its own `Write`. An exact check needs an identity in the stack, so we leave this case.
- **`enter` refuses a call after the end**, also an empty write.
- **The `Logger` runs after the cleanup.** So a panic there leaves no temporary file.
- **A workbook is finished only when its temporary pictures are gone.** Before that, an error still goes to the output.
