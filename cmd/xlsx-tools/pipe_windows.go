package main

import (
	"errors"
	"io"
	"syscall"
)

const (
	errorBrokenPipe       syscall.Errno = 109
	errorNoData           syscall.Errno = 232
	errorPipeNotConnected syscall.Errno = 233
)

func isBrokenPipe(err error) bool {
	return errors.Is(err, io.ErrClosedPipe) ||
		errors.Is(err, errorBrokenPipe) ||
		errors.Is(err, errorNoData) ||
		errors.Is(err, errorPipeNotConnected)
}
