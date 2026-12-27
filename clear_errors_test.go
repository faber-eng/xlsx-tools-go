package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

type skippingHandler struct {
	recordingHandler
	scanner *xmlScanner
	skip    string
}

func (h *skippingHandler) open(name []byte, attributes *xmlAttributes) error {
	if h.skip != "" && string(name) == h.skip {
		h.scanner.skipToClose(string(name))
	}
	return nil
}

func TestTheTokenLimitDoesNotDependOnTheBlocks(t *testing.T) {
	tokens := []struct{ label, start, end string }{
		{"text", "", ""}, {"start tag", `<b n="`, `">`}, {"empty tag", `<b n="`, `"/>`}, {"comment", "<!--", "-->"},
		{"CDATA", "<![CDATA[", "]]>"}, {"instruction", "<?p ", "?>"}, {"end tag", "</b", ">"},
	}
	for _, token := range tokens {
		fillers := []string{"y", "é"}
		before, after := "", ""
		switch token.label {
		case "start tag":
			after = "</b>"
		case "end tag":
			before, fillers = "<b>", []string{" "}
		}
		for _, filler := range fillers {
			for _, skip := range []string{"", "a"} {
				if skip != "" && token.label == "text" {
					continue
				}
				for extra := range 2 {
					content := token.start + strings.Repeat(filler, maxXMLTokenBytes-len(token.start)-len(token.end)+extra) + token.end
					document := "<a>" + before + content + after + "</a>"
					for name, source := range map[string]io.Reader{"one block": strings.NewReader(document), "half reads": iotest.HalfReader(strings.NewReader(document))} {
						handler := &skippingHandler{recordingHandler: recordingHandler{wants: true}, skip: skip}
						handler.scanner = newXMLScanner(handler, "The part")
						err := handler.scanner.scan(source)
						label := fmt.Sprintf("%s of %q, skip %q, %s, %d more", token.label, filler, skip, name, extra)
						if extra == 0 && err != nil {
							t.Errorf("%s: %v", label, err)
						}
						if extra == 1 {
							wantReadFailure(t, label, err, CodeLimit, "^The part has a tag, a text or a comment longer than 1048576 characters$")
						}
					}
				}
			}
		}
	}
}

type closingOutput struct {
	bytes.Buffer
	limit  int
	causes []error
}

var errClosingOutput = errors.New("disk full")

func (o *closingOutput) Write(data []byte) (int, error) {
	if room := o.limit - o.Len(); len(data) > room {
		count, _ := o.Buffer.Write(data[:room])
		return count, errClosingOutput
	}
	return o.Buffer.Write(data)
}

func (o *closingOutput) CloseWithError(cause error) error {
	o.causes = append(o.causes, cause)
	return nil
}

func TestConvertClosesTheOutputWithEachError(t *testing.T) {
	const html = `<table><tr><td>one</td></tr><tr><td>two</td></tr></table>`
	complete := &closingOutput{limit: 1 << 20}
	if err := Convert(complete, html, Options{}); err != nil || len(complete.causes) != 0 {
		t.Fatalf("%v, %d closes", err, len(complete.causes))
	}
	size := complete.Len()
	for _, limit := range []int{0, 1, size / 4, size / 2, size - 1} {
		output := &closingOutput{limit: limit}
		err := Convert(output, html, Options{})
		if !errors.Is(err, errClosingOutput) {
			t.Errorf("%d of %d bytes: got %v", limit, size, err)
		}
		if len(output.causes) != 1 || !errors.Is(output.causes[0], errClosingOutput) {
			t.Errorf("%d of %d bytes: closed with %v", limit, size, output.causes)
		}
	}
}

type hookOutput struct {
	hook func()
}

func (o *hookOutput) Write(data []byte) (int, error) {
	if o.hook != nil {
		hook := o.hook
		o.hook = nil
		hook()
	}
	return len(data), nil
}

func wantTemplateClosed(t *testing.T, label string, err error) {
	t.Helper()
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeClosed || err.Error() != "xlsx: The template is closed" {
		t.Errorf("%s: got %v", label, err)
	}
}

func TestATemplateThatClosesDuringAFillAlwaysGivesTheSameError(t *testing.T) {
	calls := map[string]func(writer *TemplateWriter, hook func()) error{
		"from the rows": func(writer *TemplateWriter, hook func()) error {
			return writer.WriteObjectSeq(func(yield func(map[string]any) bool) {
				for index := range 3 {
					if index == 1 {
						hook()
					}
					if !yield(tplItems(1)[0]) {
						return
					}
				}
			})
		},
		"from the output": func(writer *TemplateWriter, hook func()) error {
			writer.output.(*hookOutput).hook = hook
			if err := writer.WriteObjects(tplItems(1)); err != nil {
				return err
			}
			_, err := writer.Close()
			return err
		},
	}
	for label, call := range calls {
		template, err := tplOpen(t, tplSimpleTemplate(t), TemplateOptions{})
		if err != nil {
			t.Fatal(err)
		}
		writer, err := template.NewWriter(&hookOutput{}, TemplateWriterOptions{})
		if err != nil {
			t.Fatal(err)
		}
		var inside []error
		hook := func() {
			template.Close()
			inside = append(inside, writer.WriteObjects(tplItems(1)))
		}
		wantTemplateClosed(t, label, call(writer, hook))
		wantTemplateClosed(t, label+", a call in the callback", errors.Join(slices.Clone(inside)...))
		wantTemplateClosed(t, label+", the next call", writer.WriteObjects(tplItems(1)))
		_, err = writer.Close()
		wantTemplateClosed(t, label+", Close", err)
	}
}

func TestAnAbortBeforeTheTemplateClosesKeepsItsCause(t *testing.T) {
	template, err := tplOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	output := &hookOutput{}
	writer, err := template.NewWriter(output, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	output.hook = func() {
		writer.Abort(errAbortTest)
		template.Close()
	}
	err = writer.WriteObjects(tplItems(1))
	if err == nil {
		_, err = writer.Close()
	}
	expectStopped(t, "the call", err, errAbortTest)
	expectStopped(t, "the next call", writer.WriteObjects(tplItems(1)), errAbortTest)
}

func TestAReadThatFailsOnAClosedTemplateNamesTheTemplate(t *testing.T) {
	template, err := tplOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	writer, err := template.NewWriter(io.Discard, TemplateWriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	closedRead := readError(CodeClosed, "The workbook is closed")
	closedFile := readErrorCause(CodeBadZip, "The zip entry a cannot be read", os.ErrClosed)
	if got := writer.operationError(closedRead); got != error(closedRead) {
		t.Errorf("an open template: got %v", got)
	}
	template.closed.Store(true)
	wantTemplateClosed(t, "a closed workbook", writer.operationError(closedRead))
	wantTemplateClosed(t, "a closed file", writer.operationError(closedFile))
	for _, other := range []error{errAbortTest, os.ErrClosed, readError(CodeBadZip, "damaged")} {
		if got := writer.operationError(other); got != other {
			t.Errorf("%v became %v", other, got)
		}
	}
	template.closed.Store(false)
	template.Close()
}

type endlessToken struct {
	start string
	given int
	limit int
}

func (r *endlessToken) Read(block []byte) (int, error) {
	if r.given >= r.limit {
		return 0, io.EOF
	}
	count := min(len(block), 4096)
	for index := range block[:count] {
		block[index] = 'y'
	}
	if r.given == 0 {
		copy(block, r.start)
	}
	r.given += count
	return count, nil
}

func TestATokenWithNoEndFailsSoonAfterTheLimit(t *testing.T) {
	for _, start := range []string{"<a>", `<a b="`, "<a><!--", "<a><![CDATA[", "<a><?p ", "<a></a"} {
		source := &endlessToken{start: start, limit: 32 * maxXMLTokenBytes}
		err := newXMLScanner(&recordingHandler{wants: true}, "The part").scan(source)
		wantReadFailure(t, start, err, CodeLimit, "^The part has a tag, a text or a comment longer than 1048576 characters$")
		if source.given > maxXMLTokenBytes+4*xmlBlockBytes {
			t.Errorf("%s: the scanner took %d bytes", start, source.given)
		}
	}
}
