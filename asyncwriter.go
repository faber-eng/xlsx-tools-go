package xlsx

import (
	"io"
	"sync/atomic"
)

const asyncBufferCount = 3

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
