package xlsx

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
)

const fuzzCountEvery = 500

var fuzzExecCount atomic.Int64

var fuzzOutcomeTally = struct {
	sync.Mutex
	counts map[string]int
}{counts: map[string]int{}}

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

func tallyFuzzOutcome(outcome mutantOutcome) {
	path := os.Getenv("TEMPLATE_FUZZ_OUTCOME_FILE")
	if path == "" {
		return
	}
	fuzzOutcomeTally.Lock()
	defer fuzzOutcomeTally.Unlock()
	counts := fuzzOutcomeTally.counts
	counts["inputs"]++
	if outcome.filled {
		counts["filled"]++
	} else {
		counts[outcome.failure]++
	}
	if outcome.opened {
		counts["opened"]++
	}
	if strings.Contains(outcome.message, "xl/worksheets/") {
		counts["failedInSheetPart"]++
	}
	if counts["inputs"]%fuzzCountEvery != 0 {
		return
	}
	line, err := json.Marshal(map[string]any{"pid": os.Getpid(), "outcomes": counts})
	if err != nil {
		return
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	file.Write(append(line, '\n'))
	file.Close()
}
