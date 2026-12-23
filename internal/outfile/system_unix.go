//go:build unix && !linux

package outfile

import "os"

func hasAccessList(string) bool {
	return false
}

func removeAccessList(string) {}

func mountOf(*os.File) (string, bool) {
	return "", false
}
