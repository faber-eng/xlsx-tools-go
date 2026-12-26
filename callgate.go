package xlsx

import (
	"errors"
	"io"
	"sync"
	"sync/atomic"
)

type stopState struct {
	done      atomic.Bool
	stopping  atomic.Bool
	stopMu    sync.Mutex
	stopCause error
	committed bool
}

func (s *stopState) requestStop(cause error) {
	s.stopMu.Lock()
	if !s.committed && !s.done.Load() && !s.stopping.Load() {
		s.stopCause = cause
		s.stopping.Store(true)
	}
	s.stopMu.Unlock()
}

func (s *stopState) stopRequested() bool {
	return s.stopping.Load() && !s.done.Load()
}

func (s *stopState) recordedCause() error {
	s.stopMu.Lock()
	defer s.stopMu.Unlock()
	return s.stopCause
}

func (s *stopState) stoppedError() error {
	cause := s.recordedCause()
	var readFailure *ReadError
	if errors.As(cause, &readFailure) && readFailure.Code == CodeClosed {
		return readFailure
	}
	if cause == nil {
		return readError(CodeClosed, "The writer is closed")
	}
	return readErrorCause(CodeClosed, "The writer is closed: "+cause.Error(), cause)
}

func (s *stopState) checkStop() error {
	if s.stopping.Load() {
		return s.stoppedError()
	}
	return nil
}

func (s *stopState) commit() error {
	s.stopMu.Lock()
	s.committed = !s.stopping.Load()
	s.stopMu.Unlock()
	return s.checkStop()
}

func closeWithCause(output io.Writer, cause error) error {
	closer, closable := output.(errorCloser)
	if !closable {
		return nil
	}
	if cause == nil {
		cause = ErrExportStopped
	}
	return closer.CloseWithError(cause)
}

func interruptOutput(output io.Writer, cause error) {
	if _, unsafeWhileWriting := output.(*LazyFile); unsafeWhileWriting {
		return
	}
	closeWithCause(output, cause)
}
