package xlsx

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func keepOutputNoTemporaryFile(t *testing.T, folder string) {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(folder, ".xlsx-tools-*"))
	if err != nil || len(names) != 0 {
		t.Fatalf("temporary files: %v %v", names, err)
	}
}

func keepOutputWriter(t *testing.T, path string, options TemplateWriterOptions) (*Template, *TemplateWriter) {
	t.Helper()
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	writer, err := template.CreateFile(path, options)
	if err != nil {
		t.Fatal(err)
	}
	return template, writer
}

func keepOutputObjects() []map[string]any {
	return []map[string]any{{"item": "a", "qty": 1}, {"item": "b", "qty": 2}}
}

func TestTemplateFillReplacesTheOldFileOnlyAtTheEnd(t *testing.T) {
	path := tplOldReport(t)
	_, writer := keepOutputWriter(t, path, TemplateWriterOptions{})
	if err := writer.WriteObjects(keepOutputObjects()); err != nil {
		t.Fatal(err)
	}
	tplExpectOldReport(t, path)
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(data, []byte("PK")) {
		t.Fatalf("%d bytes, %v", len(data), err)
	}
	if err := writer.Abort(errors.New("late")); err != nil {
		t.Fatal(err)
	}
	keepOutputNoTemporaryFile(t, filepath.Dir(path))
}

func TestTemplateFailuresKeepTheOldFile(t *testing.T) {
	failure := errors.New("stop")
	for name, fail := range map[string]func(*Template, *TemplateWriter){
		"abort before the first write": func(_ *Template, writer *TemplateWriter) { writer.Abort(failure) },
		"abort after rows": func(_ *Template, writer *TemplateWriter) {
			writer.WriteObjects(keepOutputObjects())
			writer.Abort(failure)
		},
		"bad row": func(_ *Template, writer *TemplateWriter) {
			if err := writer.WriteObjects([]map[string]any{{"unknown": 1}}); err == nil {
				t.Error("the bad row gave no error")
			}
		},
		"template closed": func(template *Template, writer *TemplateWriter) {
			writer.WriteObjects(keepOutputObjects())
			template.Close()
		},
		"panic": func(_ *Template, writer *TemplateWriter) {
			defer func() {
				if recover() == nil {
					t.Error("the panic is lost")
				}
			}()
			writer.WriteObjectSeq(func(yield func(map[string]any) bool) {
				yield(keepOutputObjects()[0])
				panic("stop")
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			path := tplOldReport(t)
			template, writer := keepOutputWriter(t, path, TemplateWriterOptions{})
			fail(template, writer)
			tplExpectOldReport(t, path)
			keepOutputNoTemporaryFile(t, filepath.Dir(path))
			if _, err := writer.Close(); err == nil {
				t.Fatal("Close after the failure gave no error")
			}
		})
	}
}

func TestTemplateAbortBeforeAndAfterTheCommit(t *testing.T) {
	path := tplOldReport(t)
	_, writer := keepOutputWriter(t, path, TemplateWriterOptions{})
	if err := writer.WriteObjects(keepOutputObjects()); err != nil {
		t.Fatal(err)
	}
	writer.requestStop(errors.New("early"))
	if err := writer.commitOutput(); err == nil {
		t.Fatal("the commit wins over an earlier abort")
	}
	if _, err := writer.Close(); err == nil {
		t.Fatal("Close gave no error")
	}
	tplExpectOldReport(t, path)

	_, second := keepOutputWriter(t, path, TemplateWriterOptions{})
	if err := second.commitOutput(); err != nil {
		t.Fatal(err)
	}
	second.requestStop(errors.New("late"))
	if err := second.checkStop(); err != nil {
		t.Fatalf("an abort after the commit has an effect: %v", err)
	}
	if err := second.Abort(nil); err != nil {
		t.Fatal(err)
	}
}

func TestTemplateAbortDuringCloseHasOneResult(t *testing.T) {
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	completed, stopped := 0, 0
	for step := range 60 {
		path := tplOldReport(t)
		writer, err := template.CreateFile(path, TemplateWriterOptions{Async: step%2 == 0})
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.WriteObjects(keepOutputObjects()); err != nil {
			t.Fatal(err)
		}
		var group sync.WaitGroup
		group.Go(func() {
			time.Sleep(time.Duration(step) * 100 * time.Microsecond)
			writer.Abort(errors.New("stop"))
		})
		_, closeErr := writer.Close()
		group.Wait()
		if closeErr == nil {
			completed++
			data, err := os.ReadFile(path)
			if err != nil || !bytes.HasPrefix(data, []byte("PK")) {
				t.Fatalf("step %d: Close reports success, the file is %q, %v", step, data[:min(len(data), 10)], err)
			}
		} else {
			stopped++
			tplExpectOldReport(t, path)
		}
		keepOutputNoTemporaryFile(t, filepath.Dir(path))
	}
	t.Logf("completed %d, stopped %d", completed, stopped)
}
