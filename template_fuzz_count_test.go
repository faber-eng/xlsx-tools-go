package xlsx

import (
	"fmt"
	"os"
	"sync/atomic"
)

const fuzzCountEvery = 500

var fuzzExecCount atomic.Int64

func countFuzzExec() {
	count := fuzzExecCount.Add(1)
	if count%fuzzCountEvery != 0 {
		return
	}
	path := os.Getenv("TEMPLATE_FUZZ_COUNT_FILE")
	if path == "" {
		return
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	fmt.Fprintf(file, "%d %d\n", os.Getpid(), count)
	file.Close()
}
