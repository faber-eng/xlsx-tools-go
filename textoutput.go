package xlsx

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
)

const textFlushBytes = 65536

type textOutput struct {
	destination io.Writer
	pending     []byte
	failed      error
	written     int64
	limit       int64
	byDefault   bool
}

func newTextOutput(destination io.Writer) *textOutput {
	return &textOutput{destination: destination, pending: make([]byte, 0, textFlushBytes+4096), limit: math.MaxInt64}
}

func (o *textOutput) full() bool {
	return len(o.pending) >= textFlushBytes
}

func (o *textOutput) flush() error {
	if o.failed != nil {
		return o.failed
	}
	if len(o.pending) == 0 {
		return nil
	}
	if int64(len(o.pending)) > o.limit-o.written {
		o.pending = o.pending[:0]
		o.failed = readError(CodeLimit, fmt.Sprintf("The output is larger than %d bytes. %s", o.limit, limitReason("MaxOutputBytes", "MaxOutputBytes", o.byDefault)))
		return o.failed
	}
	count, err := o.destination.Write(o.pending)
	o.written += int64(count)
	o.pending = o.pending[:0]
	if err != nil {
		o.failed = err
	}
	return err
}

func (o *textOutput) flushWhenFull() error {
	if o.full() {
		return o.flush()
	}
	return nil
}

func (o *textOutput) abort(cause error) error {
	o.pending = o.pending[:0]
	if closer, ok := o.destination.(errorCloser); ok {
		return closer.CloseWithError(cause)
	}
	return nil
}

type LazyFile struct {
	path    string
	file    *os.File
	created bool
	closed  bool
}

func NewLazyFile(path string) *LazyFile {
	return &LazyFile{path: absolutePath(path)}
}

func (f *LazyFile) Write(data []byte) (int, error) {
	if f.closed {
		return 0, os.ErrClosed
	}
	if f.file == nil {
		file, err := os.Create(f.path)
		if err != nil {
			return 0, err
		}
		f.file = file
		f.created = true
	}
	return f.file.Write(data)
}

func (f *LazyFile) Close() error {
	if f.closed {
		return nil
	}
	if f.file == nil {
		file, err := os.Create(f.path)
		if err != nil {
			f.closed = true
			return err
		}
		f.file = file
		f.created = true
	}
	f.closed = true
	file := f.file
	f.file = nil
	return file.Close()
}

func (f *LazyFile) CloseWithError(error) error {
	if f.closed {
		return nil
	}
	f.closed = true
	var closeErr error
	if f.file != nil {
		closeErr = f.file.Close()
		f.file = nil
	}
	if !f.created {
		return closeErr
	}
	removeErr := os.Remove(f.path)
	if errors.Is(removeErr, os.ErrNotExist) {
		removeErr = nil
	}
	return errors.Join(closeErr, removeErr)
}
