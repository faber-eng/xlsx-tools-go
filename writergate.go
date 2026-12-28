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
	if sheet := w.workbook.sheet; sheet != nil {
		if stream := takeStreamOfCaller(&sheet.stream); stream != nil {
			interruptOutput(w.destination, cause)
			stream.finishAfterWrite(func() { w.cleanAfterWrite(cause) })
			return nil
		}
	}
	defer w.endCleanup()
	return w.abortLocked(cause)
}

func (w *Writer) cleanAfterWrite(cause error) {
	defer w.endCleanup()
	w.log = logWithoutPanic(w.log)
	if err := w.abortLocked(cause); err != nil {
		w.log("Cleanup failed: " + err.Error())
	}
}

func (w *Writer) enter() error {
	if w.done.Load() {
		return w.refusal(errWriterClosed)
	}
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
	ended := w.done.Swap(true)
	err := errors.Join(w.workbook.abort(cause), w.removeFile())
	if cause != nil && !ended {
		w.log("Export stopped: " + cause.Error())
	}
	return err
}
