package xlsx

import (
	"io"
	"sync/atomic"
)

const asyncBufferCount = 3

type sheetSink interface {
	send(full []byte) []byte
	hasFailed() bool
	finish(last []byte) error
}

type syncWriter struct {
	target  io.Writer
	failure error
}

func startSyncWriter(target io.Writer, bufferSize int) (*syncWriter, []byte) {
	return &syncWriter{target: target}, make([]byte, 0, bufferSize)
}

func (s *syncWriter) send(full []byte) []byte {
	if s.failure == nil {
		_, s.failure = s.target.Write(full)
	}
	return full[:0]
}

func (s *syncWriter) hasFailed() bool {
	return s.failure != nil
}

func (s *syncWriter) finish(last []byte) error {
	if len(last) > 0 {
		s.send(last)
	}
	return s.failure
}

type asyncWriter struct {
	target  io.Writer
	work    chan []byte
	free    chan []byte
	done    chan error
	failed  atomic.Bool
	failure error
}

func startAsyncWriter(target io.Writer, bufferSize int) (*asyncWriter, []byte) {
	writer := &asyncWriter{
		target: target,
		work:   make(chan []byte, asyncBufferCount),
		free:   make(chan []byte, asyncBufferCount),
		done:   make(chan error, 1),
	}
	for range asyncBufferCount - 1 {
		writer.free <- make([]byte, 0, bufferSize)
	}
	go writer.run()
	return writer, make([]byte, 0, bufferSize)
}

func (a *asyncWriter) run() {
	for buffer := range a.work {
		if !a.failed.Load() {
			a.write(buffer)
		}
		a.free <- buffer[:0]
	}
	a.done <- a.failure
}

func (a *asyncWriter) write(buffer []byte) {
	if _, err := a.target.Write(buffer); err != nil {
		a.failure = err
		a.failed.Store(true)
	}
}

func (a *asyncWriter) send(full []byte) []byte {
	a.work <- full
	return <-a.free
}

func (a *asyncWriter) hasFailed() bool {
	return a.failed.Load()
}

func (a *asyncWriter) finish(last []byte) error {
	if len(last) > 0 {
		a.work <- last
	}
	close(a.work)
	return <-a.done
}
