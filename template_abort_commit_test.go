package xlsx

import (
	"testing"
)

type lastWriteAbort struct {
	abort  func()
	closed []error
}

func (o *lastWriteAbort) Write(chunk []byte) (int, error) {
	o.abort()
	return len(chunk), nil
}

func (o *lastWriteAbort) CloseWithError(cause error) error {
	o.closed = append(o.closed, cause)
	return nil
}

func TestAnAbortAtTheEndOfACloseToAStreamIsAnError(t *testing.T) {
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	defer template.Close()
	output := &lastWriteAbort{}
	writer, err := template.NewWriter(output, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	output.abort = func() { writer.Abort(errAbortTest) }
	mustWrite(t, writer.WriteObjects(keepOutputObjects()))
	_, err = writer.Close()
	expectStopped(t, "Close", err, errAbortTest)
	if len(output.closed) == 0 || output.closed[0] != errAbortTest {
		t.Fatalf("closed with %v", output.closed)
	}
}
