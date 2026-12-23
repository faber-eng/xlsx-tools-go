package xlsx

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const mutantSlowRepeats = 3

type mutantRun func() (outcome mutantOutcome, elapsed time.Duration, problem error)

func templateRun(data []byte, seed templateSeed) mutantRun {
	return func() (mutantOutcome, time.Duration, error) {
		started := processCPUTime()
		outcome, problem := exerciseTemplate(data, seed)
		return outcome, processCPUTime() - started, problem
	}
}

func runMutant(run mutantRun) (mutantOutcome, []time.Duration, error) {
	outcome, elapsed, problem := run()
	times := []time.Duration{elapsed}
	for problem == nil && elapsed >= mutantCPULimit && len(times) <= mutantSlowRepeats {
		_, elapsed, problem = run()
		times = append(times, elapsed)
	}
	return outcome, times, problem
}

func slowInEachRun(times []time.Duration) bool {
	for _, elapsed := range times {
		if elapsed < mutantCPULimit {
			return false
		}
	}
	return true
}

func reportSlowFirstRun(t testing.TB, label string, data []byte, runs any) {
	t.Helper()
	sum := fmt.Sprintf("%x", sha256.Sum256(data))
	line := fmt.Sprintf("%s pid=%d %s bytes=%d sha256=%s runs=%v", time.Now().UTC().Format(time.RFC3339), os.Getpid(), label, len(data), sum, runs)
	t.Log("slow first run: " + line)
	path := os.Getenv("TEMPLATE_FUZZ_SLOW_FILE")
	if path == "" {
		return
	}
	inputs := path + ".inputs"
	if err := os.MkdirAll(inputs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inputs, sum), data, 0o644); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := file.WriteString(line + "\n")
	if err := errors.Join(writeErr, file.Close()); err != nil {
		t.Fatal(err)
	}
}

func checkMutantRuns(t testing.TB, label string, data []byte, times []time.Duration, problem error) {
	t.Helper()
	if times[0] >= mutantCPULimit {
		reportSlowFirstRun(t, label, data, times)
	}
	if problem != nil {
		t.Fatalf("%s saved to %s: %v", label, dumpMutant(label, data), problem)
	}
	if slowInEachRun(times) {
		t.Fatalf("%s saved to %s: took %v of CPU time in %d runs", label, dumpMutant(label, data), times, len(times))
	}
}

func scriptedRun(calls *int, times []time.Duration, problems map[int]error) mutantRun {
	return func() (mutantOutcome, time.Duration, error) {
		index := *calls
		*calls++
		return mutantOutcome{filled: index == 0}, times[index], problems[index]
	}
}

func TestSlowMutantFailsOnlyWhenEachRunIsSlow(t *testing.T) {
	fast, slow := mutantCPULimit-1, mutantCPULimit
	broken := errors.New("broken")
	cases := []struct {
		name     string
		times    []time.Duration
		problems map[int]error
		runs     int
		slow     bool
		problem  error
	}{
		{name: "fast", times: []time.Duration{fast}, runs: 1},
		{name: "one stall", times: []time.Duration{slow, fast}, runs: 2},
		{name: "fast only in the last run", times: []time.Duration{slow, slow, slow, fast}, runs: 4},
		{name: "slow in each run", times: []time.Duration{slow, slow, slow, slow}, runs: 4, slow: true},
		{name: "a problem in the first run", times: []time.Duration{slow}, problems: map[int]error{0: broken}, runs: 1, slow: true, problem: broken},
		{name: "a problem in a repeat", times: []time.Duration{slow, fast}, problems: map[int]error{1: broken}, runs: 2, problem: broken},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			outcome, times, problem := runMutant(scriptedRun(&calls, test.times, test.problems))
			if calls != test.runs || len(times) != test.runs {
				t.Errorf("%d calls and %d times, expected %d", calls, len(times), test.runs)
			}
			if slowInEachRun(times) != test.slow {
				t.Errorf("slow in each run is %t for %v", !test.slow, times)
			}
			if !errors.Is(problem, test.problem) {
				t.Errorf("the problem is %v, expected %v", problem, test.problem)
			}
			if !outcome.filled {
				t.Error("the outcome is not the outcome of the first run")
			}
		})
	}
}

type recordingTest struct {
	testing.TB
	failures []string
}

func (r *recordingTest) Helper() {}

func (r *recordingTest) Log(...any) {}

func (r *recordingTest) Fatalf(format string, arguments ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, arguments...))
	runtime.Goexit()
}

func failuresOf(check func(testing.TB)) []string {
	recorder := &recordingTest{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		check(recorder)
	}()
	<-done
	return recorder.failures
}

func TestCheckMutantRunsFailsForAProblemAndForSlowRunsOnly(t *testing.T) {
	t.Setenv("TEMPLATE_FUZZ_SLOW_FILE", "")
	t.Setenv("TEMPLATE_FUZZ_DUMP", t.TempDir())
	fast, slow := mutantCPULimit-1, mutantCPULimit
	cases := []struct {
		name    string
		times   []time.Duration
		problem error
		want    string
	}{
		{name: "fast", times: []time.Duration{fast}},
		{name: "one stall", times: []time.Duration{slow, fast}},
		{name: "slow in each run", times: []time.Duration{slow, slow, slow, slow}, want: "of CPU time in 4 runs"},
		{name: "a problem in a fast run", times: []time.Duration{fast}, problem: errors.New("broken"), want: "broken"},
		{name: "a problem in a repeat", times: []time.Duration{slow, fast}, problem: errors.New("broken"), want: "broken"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			failures := failuresOf(func(recorder testing.TB) {
				checkMutantRuns(recorder, "label", []byte(test.name), test.times, test.problem)
			})
			if test.want == "" && len(failures) != 0 {
				t.Fatalf("failed with %q", failures)
			}
			if test.want != "" && (len(failures) != 1 || !strings.Contains(failures[0], test.want)) {
				t.Fatalf("the failures are %q, expected one with %q", failures, test.want)
			}
		})
	}
}

func TestSlowFirstRunGoesToTheLogAndNotToTheFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "slow.txt")
	failures := t.TempDir()
	t.Setenv("TEMPLATE_FUZZ_SLOW_FILE", path)
	t.Setenv("TEMPLATE_FUZZ_DUMP", failures)
	checkMutantRuns(t, "same label", []byte("a"), []time.Duration{time.Millisecond}, nil)
	checkMutantRuns(t, "same label", []byte("b"), []time.Duration{3 * time.Second, time.Millisecond}, nil)
	checkMutantRuns(t, "same label", []byte("c"), []time.Duration{4 * time.Second, 2 * time.Millisecond}, nil)
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "runs=[3s 1ms]") || !strings.Contains(lines[1], "runs=[4s 2ms]") {
		t.Errorf("the log is %q", text)
	}
	for folder, expected := range map[string]int{path + ".inputs": 2, failures: 0} {
		files, err := os.ReadDir(folder)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != expected {
			t.Errorf("%s has %d files, expected %d", folder, len(files), expected)
		}
	}
}
