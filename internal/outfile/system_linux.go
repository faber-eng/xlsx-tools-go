package outfile

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
)

const accessListName = "system.posix_acl_access"

func hasAccessList(path string) bool {
	size, err := syscall.Getxattr(path, accessListName, nil)
	if err == nil {
		return size > 0
	}
	return !errors.Is(err, syscall.ENODATA) && !errors.Is(err, errors.ErrUnsupported)
}

func removeAccessList(path string) {
	syscall.Removexattr(path, accessListName)
}

func mountOf(file *os.File) (string, bool) {
	text, err := os.ReadFile(fmt.Sprintf("/proc/self/fdinfo/%d", file.Fd()))
	if err != nil {
		return "", false
	}
	for line := range strings.Lines(string(text)) {
		if mount, found := strings.CutPrefix(line, "mnt_id:"); found {
			return strings.TrimSpace(mount), true
		}
	}
	return "", false
}
