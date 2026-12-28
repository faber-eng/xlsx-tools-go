package xlsx

import (
	"io"
	"reflect"
	"runtime"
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
	rest    func()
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
	if a.rest != nil {
		a.rest()
	}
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

func (a *asyncWriter) finishAfterWrite(rest func()) {
	a.rest = rest
	a.failed.Store(true)
	close(a.work)
}

func calledFromAsyncWriter() bool {
	callers := make([]uintptr, 64)
	count := runtime.Callers(2, callers)
	for count == len(callers) {
		callers = make([]uintptr, 2*len(callers))
		count = runtime.Callers(2, callers)
	}
	name := runtime.FuncForPC(reflect.ValueOf((*asyncWriter).run).Pointer()).Name()
	frames := runtime.CallersFrames(callers[:count])
	for {
		frame, more := frames.Next()
		if frame.Function == name {
			return true
		}
		if !more {
			return false
		}
	}
}

func takeStreamOfCaller(place *sheetSink) *asyncWriter {
	stream, async := (*place).(*asyncWriter)
	if !async || !calledFromAsyncWriter() {
		return nil
	}
	*place = nil
	return stream
}

func logWithoutPanic(log func(string)) func(string) {
	return func(message string) {
		defer func() { _ = recover() }()
		log(message)
	}
}
