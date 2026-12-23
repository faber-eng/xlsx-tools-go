package xlsx

import (
	"fmt"
	"io"
	"math"
	"os"

	"github.com/faber-eng/xlsx-tools-go/internal/outfile"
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
	path   string
	file   *outfile.File
	closed bool
}

func NewLazyFile(path string) *LazyFile {
	return &LazyFile{path: absolutePath(path)}
}

func (f *LazyFile) open() error {
	if f.file != nil {
		return nil
	}
	file, err := outfile.Open(f.path)
	if err != nil {
		return err
	}
	f.file = file
	return nil
}

func (f *LazyFile) Write(data []byte) (int, error) {
	if f.closed {
		return 0, os.ErrClosed
	}
	if err := f.open(); err != nil {
		return 0, err
	}
	return f.file.Write(data)
}

func (f *LazyFile) Close() error {
	if f.closed {
		return nil
	}
	f.closed = true
	if err := f.open(); err != nil {
		return err
	}
	return f.file.Commit(nil)
}

func (f *LazyFile) CloseWithError(error) error {
	if f.closed {
		return nil
	}
	f.closed = true
	if f.file == nil {
		return nil
	}
	return f.file.Discard()
}
