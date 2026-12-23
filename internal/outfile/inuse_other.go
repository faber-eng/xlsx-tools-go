//go:build !unix && !windows

package outfile

func fileInUse(error) bool {
	return false
}
