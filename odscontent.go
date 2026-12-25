package xlsx

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

const (
	odsMinimumDroppedBytes int64  = 64 << 20
	odsMaximumSpoolBytes   uint64 = 4 << 30
	odsTemporaryPattern           = "xlsx-tools-ods-*"
)

type odsRanges struct {
	archive        zipArchive
	entry          zipEntry
	closed         *atomic.Bool
	minimumDropped int64
	maximumBytes   uint64
	mutex          sync.Mutex
	dropped        int64
	attempt        *odsSpoolAttempt
}

type odsSpoolAttempt struct {
	once  sync.Once
	spool *odsSpool
	err   error
}

type odsSpool struct {
	directory string
	mutex     sync.RWMutex
	file      *os.File
}

func newODSRanges(archive *zipArchive, entry zipEntry, closed *atomic.Bool) *odsRanges {
	ranges := &odsRanges{archive: *archive, entry: entry, closed: closed, minimumDropped: odsMinimumDroppedBytes, maximumBytes: odsMaximumSpoolBytes}
	ranges.archive.budget = nil
	return ranges
}

func (r *odsRanges) open(start, end int64) (io.Reader, func(), error) {
	if r.takeFromZip(start) {
		return r.fromZip(start, end)
	}
	spool, err := r.spooled()
	if err != nil {
		return nil, nil, err
	}
	source := odsSpoolReader{inner: newRangeReader(spool, start, end, nil, r.closed), closed: r.closed}
	return source, func() {}, nil
}

func (r *odsRanges) takeFromZip(start int64) bool {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	allowed := int64(math.MaxInt64)
	if r.entry.size <= math.MaxInt64/2 {
		allowed = max(2*int64(r.entry.size), r.minimumDropped)
	}
	if r.attempt != nil || start > allowed-r.dropped {
		return false
	}
	r.dropped += start
	return true
}

func (r *odsRanges) fromZip(start, end int64) (io.Reader, func(), error) {
	reader, err := r.archive.open(r.entry, r.closed)
	if err != nil {
		return nil, nil, err
	}
	release := func() { reader.Close() }
	if _, err := io.CopyN(io.Discard, reader, start); err != nil && !errors.Is(err, io.EOF) {
		release()
		return nil, nil, err
	}
	return io.LimitReader(reader, end-start), release, nil
}

func (r *odsRanges) spooled() (*odsSpool, error) {
	attempt, err := r.spoolAttempt()
	if err != nil {
		return nil, err
	}
	attempt.once.Do(func() {
		attempt.spool, attempt.err = r.writeSpool()
		if attempt.err != nil {
			r.forget(attempt)
		}
	})
	return attempt.spool, attempt.err
}

func (r *odsRanges) spoolAttempt() (*odsSpoolAttempt, error) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if r.closed.Load() {
		return nil, readError(CodeClosed, "The workbook is closed")
	}
	if r.entry.size > r.maximumBytes {
		return nil, readError(CodeLimit, fmt.Sprintf("%s has %d bytes. The reader can read many sheets only from a part of %d bytes at most.", odsContentPart, r.entry.size, r.maximumBytes))
	}
	if r.attempt == nil {
		r.attempt = &odsSpoolAttempt{}
	}
	return r.attempt, nil
}

func (r *odsRanges) forget(attempt *odsSpoolAttempt) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if r.attempt == attempt {
		r.attempt = nil
	}
}

func odsSpoolError(err error) error {
	var failure *ReadError
	if errors.As(err, &failure) {
		return err
	}
	return readErrorCause(CodeIO, fmt.Sprintf("Cannot write %s to a temporary file: %s", odsContentPart, err), err)
}

func (r *odsRanges) writeSpool() (*odsSpool, error) {
	directory, err := os.MkdirTemp("", odsTemporaryPattern)
	if err != nil {
		return nil, odsSpoolError(err)
	}
	file, err := r.copyContent(filepath.Join(directory, odsContentPart))
	if err != nil {
		os.RemoveAll(directory)
		return nil, odsSpoolError(err)
	}
	return &odsSpool{directory: directory, file: file}, nil
}

func (r *odsRanges) copyContent(path string) (*os.File, error) {
	reader, err := r.archive.open(r.entry, r.closed)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(file, reader); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func (r *odsRanges) close() error {
	r.mutex.Lock()
	attempt := r.attempt
	r.attempt = nil
	r.mutex.Unlock()
	if attempt == nil {
		return nil
	}
	attempt.once.Do(func() {
		attempt.err = readError(CodeClosed, "The workbook is closed")
	})
	if attempt.spool == nil {
		return nil
	}
	return attempt.spool.remove()
}

func (s *odsSpool) ReadAt(buffer []byte, offset int64) (int, error) {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	if s.file == nil {
		return 0, os.ErrClosed
	}
	return s.file.ReadAt(buffer, offset)
}

func (s *odsSpool) remove() error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	err := s.file.Close()
	s.file = nil
	if removeErr := os.RemoveAll(s.directory); err == nil {
		err = removeErr
	}
	return err
}

type odsSpoolReader struct {
	inner  io.Reader
	closed *atomic.Bool
}

func (r odsSpoolReader) Read(buffer []byte) (int, error) {
	count, err := r.inner.Read(buffer)
	if err != nil && r.closed.Load() {
		return 0, readError(CodeClosed, "The workbook is closed")
	}
	return count, err
}
