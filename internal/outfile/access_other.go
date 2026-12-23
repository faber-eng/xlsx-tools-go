//go:build !unix

package outfile

import (
	"errors"
	"os"
)

type access struct{}

func (f *File) takeAccess(os.FileInfo) error {
	return nil
}

func requireTrustedLink(string, os.FileInfo) error {
	return nil
}

func requireReplaceable(target, string) error {
	return nil
}

func isMounted(_, _ *os.File, _ string) bool {
	return false
}

func syncNotSupported(err error) bool {
	return errors.Is(err, errors.ErrUnsupported)
}
