package xlsx

import (
	"archive/zip"
	"bufio"
	"errors"
	"io"
	"sync/atomic"
)

type templateEntry struct {
	output  *templateOutput
	name    string
	writer  io.Writer
	stream  sheetSink
	pending []byte
	failure error
}

func (e *templateEntry) Write(chunk []byte) (int, error) {
	if e.failure != nil {
		return 0, e.failure
	}
	if e.stream == nil {
		return e.writer.Write(chunk)
	}
	e.pending = append(e.pending, chunk...)
	if len(e.pending) >= pendingFlushLength {
		e.pending = e.stream.send(e.pending)
		if e.stream.hasFailed() {
			e.failure = e.stream.finish(nil)
			e.stream = nil
			return 0, e.failure
		}
	}
	return len(chunk), nil
}

func (e *templateEntry) end() error {
	if e.failure != nil {
		return e.failure
	}
	if e.stream != nil {
		stream := e.stream
		e.stream = nil
		e.failure = stream.finish(e.pending)
		e.pending = nil
	}
	e.output.entry = nil
	return e.failure
}

func (e *templateEntry) stop() {
	if e.stream != nil {
		stream := e.stream
		e.stream = nil
		stream.finish(nil)
	}
	e.output.entry = nil
}

type templateOutput struct {
	target      io.Writer
	buffered    *bufio.Writer
	counter     *zipCounter
	archive     *zip.Writer
	directory   int64
	normalFlate flateCache
	registered  bool
	async       bool
	entry       *templateEntry
	finished    bool
}

func newTemplateOutput(target io.Writer, async bool) *templateOutput {
	buffered := bufio.NewWriterSize(target, outputBufferSize)
	output := &templateOutput{target: target, buffered: buffered, async: async, directory: zipEndRecordBytes}
	output.normalFlate.level = zipDefaultLevel
	output.counter = &zipCounter{target: buffered, limit: maxZip32Bytes, reserved: &output.directory}
	output.archive = zip.NewWriter(output.counter)
	return output
}

func (o *templateOutput) compress(target io.Writer) (io.WriteCloser, error) {
	return o.normalFlate.acquire(target)
}

func (o *templateOutput) beginEntry(name string, large bool) (*templateEntry, error) {
	o.directory += int64(zipDirectoryEntry + len(name))
	if o.counter.written+o.directory > o.counter.limit {
		return nil, zipLimitError(o.counter.limit)
	}
	if !o.registered {
		o.registered = true
		o.archive.RegisterCompressor(zip.Deflate, o.compress)
	}
	raw, err := o.archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
	if err != nil {
		return nil, err
	}
	entry := &templateEntry{output: o, name: name, writer: &entryWriter{target: raw, name: name, limit: maxZip32Bytes}}
	if large && o.async {
		entry.stream, entry.pending = startAsyncWriter(entry.writer, pendingFlushLength+outputBufferSize)
	}
	o.entry = entry
	return entry, nil
}

func (o *templateOutput) copyRaw(source *zipArchive, entry zipEntry, closed *atomic.Bool) error {
	o.directory += int64(zipDirectoryEntry + len(entry.name))
	if o.counter.written+o.directory > o.counter.limit {
		return zipLimitError(o.counter.limit)
	}
	return copyRawZipEntry(o.archive, source, entry, closed)
}

func (o *templateOutput) finish(check func() error) error {
	o.counter.ending = true
	if err := o.archive.Close(); err != nil {
		return err
	}
	if err := o.buffered.Flush(); err != nil {
		return err
	}
	if sealed, ok := o.target.(*encryptedSink); ok {
		if err := sealed.seal(check); err != nil {
			return err
		}
	}
	o.finished = true
	return nil
}

func (o *templateOutput) abort(cause error) error {
	if o.finished {
		return nil
	}
	o.finished = true
	closer, closable := o.target.(errorCloser)
	var closeErr error
	if closable {
		if cause == nil {
			cause = ErrExportStopped
		}
		closeErr = closer.CloseWithError(cause)
	}
	if o.entry != nil {
		o.entry.stop()
	}
	sealed, _ := o.target.(*encryptedSink)
	return errors.Join(closeErr, sealed.dispose())
}
