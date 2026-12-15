package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"time"
)

const (
	runsPerCase = 3
	runTimeout  = 10 * time.Minute
)

type benchCase struct {
	op   string
	libs []string
}

var benchCases = []benchCase{
	{"write", []string{"ours", "excelize", "tealeg"}},
	{"write-styled", []string{"ours", "excelize", "tealeg"}},
	{"read-plain", []string{"ours", "excelize", "excelize-getrows", "tealeg"}},
	{"read-shared", []string{"ours", "excelize", "excelize-getrows", "tealeg"}},
	{"csv", []string{"ours", "excelize"}},
}

func runAll(arguments []string) int {
	rows := 1000000
	if len(arguments) > 0 {
		parsed, err := strconv.Atoi(arguments[0])
		if err != nil || parsed < 1 {
			usage()
		}
		rows = parsed
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("Median of %d runs, %d rows, timeout %s per run\n\n", runsPerCase, rows, runTimeout)
	fmt.Println("| Operation | Library | Version | Seconds | Peak memory | Output |")
	fmt.Println("|---|---|---|---|---|---|")
	for _, current := range benchCases {
		for _, lib := range current.libs {
			printCase(self, lib, current.op, rows)
		}
	}
	return 0
}

func printCase(self, lib, op string, rows int) {
	var seconds, memory []float64
	var last result
	for run := 0; run < runsPerCase; run++ {
		outcome, failure := runChild(self, lib, op, rows)
		if failure != "" {
			fmt.Printf("| %s | %s | %s | %s | | |\n", op, lib, outcome.Version, failure)
			return
		}
		seconds = append(seconds, outcome.Seconds)
		memory = append(memory, outcome.PeakMB)
		last = outcome
	}
	output := ""
	if last.File != "" {
		output = fmt.Sprintf("%.1f MB", last.SizeMB)
		if os.Getenv("COMPARE_KEEP") == "" {
			os.Remove(last.File)
		}
	}
	fmt.Printf("| %s | %s | %s | %.2f | %.0f MB | %s |\n", op, lib, last.Version, median(seconds), median(memory), output)
}

func runChild(self, lib, op string, rows int) (result, string) {
	limit, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	command := exec.CommandContext(limit, self, lib, op, strconv.Itoa(rows))
	var stdout bytes.Buffer
	command.Stdout = &stdout
	err := command.Run()
	var outcome result
	if decodeErr := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &outcome); decodeErr == nil && outcome.Error != "" {
		return outcome, "error: " + outcome.Error
	}
	if limit.Err() != nil {
		return outcome, "timeout after " + runTimeout.String()
	}
	if err != nil {
		return outcome, "crash: " + err.Error()
	}
	if outcome.Counted != rows+1 {
		return outcome, fmt.Sprintf("wrong row count %d, expected %d", outcome.Counted, rows+1)
	}
	return outcome, ""
}

func median(values []float64) float64 {
	sorted := append([]float64{}, values...)
	sort.Float64s(sorted)
	return sorted[len(sorted)/2]
}
