package main

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

func median(values []float64) float64 {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	return sorted[len(sorted)/2]
}

func runParent(rows, runs int) error {
	seconds := map[string][]float64{}
	peaks := map[string][]float64{}
	for range runs {
		for _, mode := range []string{"plain", "charts"} {
			output, err := exec.Command(os.Args[0], mode, strconv.Itoa(rows)).CombinedOutput()
			if err != nil {
				return fmt.Errorf("%s: %w: %s", mode, err, output)
			}
			fields := strings.Fields(string(output))
			time, _ := strconv.ParseFloat(fields[1], 64)
			peak, _ := strconv.ParseFloat(fields[2], 64)
			fmt.Printf("%s: %.2f s, peak memory %.0f MB\n", mode, time, peak/1e6)
			seconds[mode] = append(seconds[mode], time)
			peaks[mode] = append(peaks[mode], peak)
		}
	}
	plain, charts := median(seconds["plain"]), median(seconds["charts"])
	fmt.Printf("median of %d runs: plain %.3f s, %.0f MB. With %d charts %.3f s (%+.2f %%), %.0f MB\n",
		runs, plain, median(peaks["plain"])/1e6, chartCount, charts, (charts-plain)/plain*100, median(peaks["charts"])/1e6)
	return nil
}
