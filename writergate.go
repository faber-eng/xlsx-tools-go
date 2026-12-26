package xlsx

import "errors"

func (w *Writer) Abort(cause error) error {
	w.requestStop(cause)
	if !w.claimCleanup() {
		if w.stopping.Load() {
			interruptOutput(w.destination, cause)
		}
		return nil
	}
	defer w.endCleanup()
	return w.abortLocked(cause)
}

func (w *Writer) enter() error {
	if w.countIn() {
		return nil
	}
	return w.enterStopped()
}

func (w *Writer) enterStopped() error {
	if w.mayStart() {
		return nil
	}
	err := w.refusal(errWriterClosed)
	if w.countOut() {
		err = joinAbort(err, w.cleanStopped())
	}
	return err
}

func (w *Writer) leave(result *error) {
	if *result == errCallDidNotReturn || w.stopping.Load() {
		w.leaveStopped(result)
		return
	}
	if w.countOut() {
		w.cleanStopped()
	}
}

func (w *Writer) leaveStopped(result *error) {
	if *result == errCallDidNotReturn {
		if w.running.Add(-1) == 0 && !w.done.Load() && w.claimCleanup() {
			defer w.endCleanup()
			w.abortLocked(errWriterPanicked)
		}
		return
	}
	if w.stopRequested() {
		*result = w.stoppedError()
	}
	if w.countOut() {
		*result = joinAbort(*result, w.cleanStopped())
	}
}

func (w *Writer) cleanStopped() error {
	defer w.endCleanup()
	cause := w.recordedCause()
	finished := w.workbook.state == stateFinished
	err := w.abortLocked(cause)
	if finished {
		return errors.Join(err, closeWithCause(w.destination, cause))
	}
	return err
}

func (w *Writer) abortLocked(cause error) error {
	w.closed = true
	if cause != nil {
		w.log("Export stopped: " + cause.Error())
	}
	w.done.Store(true)
	return errors.Join(w.workbook.abort(cause), w.removeFile())
}
