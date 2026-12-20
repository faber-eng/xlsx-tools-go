//go:build !unix && !windows

package xlsx

import "time"

var processStart = time.Now()

func processCPUTime() time.Duration {
	return time.Since(processStart)
}
