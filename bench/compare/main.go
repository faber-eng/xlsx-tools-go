package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

func oursVersion() string {
	out, err := exec.Command("git", "describe", "--tags", "--dirty").Output()
	if err != nil {
		return "local"
	}
	return string(out[:len(out)-1])
}

type result struct {
	Lib     string  `json:"lib"`
	Version string  `json:"version"`
	Op      string  `json:"op"`
	Rows    int     `json:"rows"`
	Seconds float64 `json:"seconds"`
	PeakMB  float64 `json:"peakMB"`
	SizeMB  float64 `json:"sizeMB,omitempty"`
	Counted int     `json:"counted,omitempty"`
	File    string  `json:"file,omitempty"`
	Error   string  `json:"error,omitempty"`
}

type operation func(source, destination string, rows int) (counted int, err error)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "run":
		os.Exit(runAll(os.Args[2:]))
	case "verify":
		os.Exit(verify(os.Args[2:]))
	case "make-plain", "make-shared":
		os.Exit(makeInput(os.Args[1:]))
	}
	if len(os.Args) < 3 {
		usage()
	}
	rows := 1000000
	if len(os.Args) > 3 {
		parsed, err := strconv.Atoi(os.Args[3])
		if err != nil || parsed < 1 {
			usage()
		}
		rows = parsed
	}
	os.Exit(runOne(os.Args[1], os.Args[2], rows))
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: compare LIB OP [ROWS]")
	fmt.Fprintln(os.Stderr, "       compare run [ROWS]")
	fmt.Fprintln(os.Stderr, "       compare verify FILE ROWS")
	fmt.Fprintln(os.Stderr, "       compare make-plain ROWS")
	fmt.Fprintln(os.Stderr, "       compare make-shared ROWS")
	fmt.Fprintln(os.Stderr, "LIB: ours, ours-reuse, ours-async, ours-rows-new, ours-rows-reuse, ours-values-new, ours-values-reuse, excelize, excelize-getrows, tealeg")
	fmt.Fprintln(os.Stderr, "     add -fast to an ours write name for CompressionFast")
	fmt.Fprintln(os.Stderr, "OP: write, write-styled, read-plain, read-shared, csv")
	os.Exit(2)
}

func workDir() string {
	if dir := os.Getenv("COMPARE_DIR"); dir != "" {
		return dir
	}
	return os.TempDir()
}

func inputPath(kind string, rows int) string {
	return filepath.Join(workDir(), fmt.Sprintf("xlsx-compare-read-%s-%d.xlsx", kind, rows))
}

func outputPath(lib, op string, rows int) string {
	extension := ".xlsx"
	if op == "csv" {
		extension = ".csv"
	}
	return filepath.Join(workDir(), fmt.Sprintf("xlsx-go-compare-%s-%s-%d%s", lib, op, rows, extension))
}

func lookup(lib, op string) (operation, string) {
	if variant, ok := parseOursVariant(lib); ok {
		return oursOperation(variant, op), oursVersion()
	}
	switch lib {
	case "excelize", "excelize-getrows":
		return excelizeOperation(lib, op), moduleVersion("github.com/xuri/excelize/v2")
	case "tealeg":
		return tealegOperation(op), moduleVersion("github.com/tealeg/xlsx/v3")
	}
	return nil, ""
}

func runOne(lib, op string, rows int) int {
	run, version := lookup(lib, op)
	if run == nil {
		fmt.Fprintf(os.Stderr, "unsupported case: %s %s\n", lib, op)
		return 2
	}
	report := result{Lib: lib, Version: version, Op: op, Rows: rows}
	source, destination := "", ""
	switch op {
	case "write", "write-styled":
		destination = outputPath(lib, op, rows)
	case "read-plain", "csv":
		source = inputPath("plain", rows)
	case "read-shared":
		source = inputPath("shared", rows)
	}
	if op == "csv" {
		destination = outputPath(lib, op, rows)
	}
	if source != "" {
		if _, err := os.Stat(source); err != nil {
			report.Error = "missing input " + source
			return emit(report, 1)
		}
	}
	started := time.Now()
	counted, err := run(source, destination, rows)
	report.Seconds = time.Since(started).Seconds()
	report.PeakMB = float64(peakMemory()) / 1048576
	report.Counted = counted
	if err != nil {
		report.Error = err.Error()
		return emit(report, 1)
	}
	if destination != "" {
		report.File = destination
		if info, err := os.Stat(destination); err == nil {
			report.SizeMB = float64(info.Size()) / 1048576
		}
	}
	return emit(report, 0)
}

func emit(report result, code int) int {
	encoded, err := json.Marshal(report)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println(string(encoded))
	return code
}
