package xlsx

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	readerFuzzCPULimit  = 5 * time.Second
	readerFuzzWallLimit = 10 * time.Second
)

type fuzzSample struct {
	cpu  time.Duration
	wall time.Duration
}

func (s fuzzSample) slow() bool {
	return s.cpu >= readerFuzzCPULimit || s.wall >= readerFuzzWallLimit
}

func (s fuzzSample) String() string {
	return fmt.Sprintf("cpu %v wall %v", s.cpu, s.wall)
}

func timedFuzzRun(run func()) func() fuzzSample {
	return func() fuzzSample {
		watchdog := time.AfterFunc(fuzzHangLimit, abortOnHang)
		defer watchdog.Stop()
		started, startedCPU := time.Now(), processCPUTime()
		run()
		return fuzzSample{cpu: processCPUTime() - startedCPU, wall: time.Since(started)}
	}
}

func checkFuzzTime(t testing.TB, label string, data []byte, run func() fuzzSample) {
	t.Helper()
	samples := []fuzzSample{run()}
	for samples[len(samples)-1].slow() && len(samples) <= mutantSlowRepeats {
		samples = append(samples, run())
	}
	if !samples[0].slow() {
		return
	}
	reportSlowFirstRun(t, label, data, samples)
	if samples[len(samples)-1].slow() {
		t.Fatalf("%s: slow in each of %d runs: %v, %d bytes of input", label, len(samples), samples, len(data))
	}
}

func TestReaderFuzzTimeFailsOnlyWhenEachRunIsSlow(t *testing.T) {
	t.Setenv("TEMPLATE_FUZZ_SLOW_FILE", "")
	fast := fuzzSample{cpu: readerFuzzCPULimit - 1, wall: readerFuzzWallLimit - 1}
	busy := fuzzSample{cpu: readerFuzzCPULimit}
	waiting := fuzzSample{wall: readerFuzzWallLimit}
	cases := []struct {
		name    string
		samples []fuzzSample
		fails   bool
	}{
		{name: "fast", samples: []fuzzSample{fast}},
		{name: "one busy run", samples: []fuzzSample{busy, fast}},
		{name: "one run that waits", samples: []fuzzSample{waiting, fast}},
		{name: "fast only in the last run", samples: []fuzzSample{busy, waiting, busy, fast}},
		{name: "busy in each run", samples: []fuzzSample{busy, busy, busy, busy}, fails: true},
		{name: "waits in each run", samples: []fuzzSample{waiting, waiting, waiting, waiting}, fails: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			failures := failuresOf(func(recorder testing.TB) {
				checkFuzzTime(recorder, "label", nil, func() fuzzSample {
					calls++
					return test.samples[calls-1]
				})
			})
			if calls != len(test.samples) {
				t.Errorf("%d runs, expected %d", calls, len(test.samples))
			}
			if (len(failures) == 1 && strings.Contains(failures[0], "slow in each of 4 runs")) != test.fails || len(failures) > 1 {
				t.Errorf("the failures are %q", failures)
			}
		})
	}
}

func TestTimedFuzzRunMeasuresAWaitAsWallTime(t *testing.T) {
	sample := timedFuzzRun(func() { time.Sleep(60 * time.Millisecond) })()
	if sample.wall < 50*time.Millisecond || sample.cpu >= sample.wall {
		t.Fatalf("a wait of 60 ms gave %v", sample)
	}
}

func TestSlowFirstFuzzRunGoesToTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "slow.txt")
	t.Setenv("TEMPLATE_FUZZ_SLOW_FILE", path)
	samples := []fuzzSample{{cpu: readerFuzzCPULimit}, {}}
	calls := 0
	failures := failuresOf(func(recorder testing.TB) {
		checkFuzzTime(recorder, "label", []byte("input"), func() fuzzSample {
			calls++
			return samples[calls-1]
		})
	})
	data, err := os.ReadFile(path)
	if err != nil || len(failures) != 0 || calls != 2 {
		t.Fatalf("%d runs, failures %q, %v", calls, failures, err)
	}
	if strings.Count(string(data), "\n") != 1 || !strings.Contains(string(data), "label") {
		t.Fatalf("the file has %q", data)
	}
}

func TestTimedFuzzRunMeasuresTheProcessorTime(t *testing.T) {
	const busy = 300 * time.Millisecond
	sample := timedFuzzRun(func() {
		for started := processCPUTime(); processCPUTime()-started < busy; {
		}
	})()
	if sample.cpu < busy {
		t.Fatalf("a busy loop of %v gave %v", busy, sample)
	}
}
