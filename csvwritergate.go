package xlsx

import "errors"

func (w *CSVWriter) Abort(cause error) error {
	w.requestStop(cause)
	if !w.claimCleanup() {
		if w.stopping.Load() {
			interruptOutput(w.output.destination, cause)
		}
		return nil
	}
	defer w.endCleanup()
	return w.abortLocked(cause)
}

func (w *CSVWriter) enter() error {
	if w.done.Load() {
		return w.refusal(errCSVWriterClosed)
	}
	if w.countIn() {
		return nil
	}
	return w.enterStopped()
}

func (w *CSVWriter) enterStopped() error {
	if w.mayStart() {
		return nil
	}
	err := w.refusal(errCSVWriterClosed)
	if w.countOut() {
		err = joinAbort(err, w.cleanStopped())
	}
	return err
}

func (w *CSVWriter) leave(result *error) {
	if *result == errCallDidNotReturn || w.stopping.Load() {
		w.leaveStopped(result)
		return
	}
	if w.countOut() {
		w.cleanStopped()
	}
}

func (w *CSVWriter) leaveStopped(result *error) {
	if *result == errCallDidNotReturn {
		if w.running.Add(-1) == 0 && w.claimCleanup() {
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

func (w *CSVWriter) cleanStopped() error {
	defer w.endCleanup()
	return w.abortLocked(w.recordedCause())
}

func (w *CSVWriter) abortLocked(cause error) error {
	if w.finished {
		return nil
	}
	w.finished = true
	w.done.Store(true)
	if cause == nil {
		cause = ErrExportStopped
	}
	return errors.Join(w.output.abort(cause), w.removeFile())
}
