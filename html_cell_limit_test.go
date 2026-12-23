package xlsx

import (
	"bytes"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func wideColspanHTML(rows int) string {
	return "<table>" + strings.Repeat(`<tr><td colspan="16384">a</td></tr>`, rows) + "</table>"
}

func wideRowspanHTML(rows int) string {
	return `<table><tr><td colspan="16383" rowspan="65534">a</td><td>z</td></tr>` + strings.Repeat("<tr><td>b</td></tr>", rows) + "</table>"
}

type htmlEntry struct {
	name  string
	write func(output io.Writer, html string, options Options) error
}

func htmlWriterEntries() []htmlEntry {
	through := func(write func(writer *Writer, html string) error) func(io.Writer, string, Options) error {
		return func(output io.Writer, html string, options Options) error {
			writer, err := NewWriter(output, options)
			if err != nil {
				return err
			}
			if err := write(writer, html); err != nil {
				return err
			}
			_, err = writer.Close()
			return err
		}
	}
	return []htmlEntry{
		{"Convert", Convert},
		{"WriteHeader", through(func(writer *Writer, html string) error { return writer.WriteHeader(html) })},
		{"WriteChunk", through(func(writer *Writer, html string) error { return writer.WriteChunk(html) })},
		{"WriteHTML", through(func(writer *Writer, html string) error { return writer.WriteHTML(strings.NewReader(html)) })},
	}
}

func TestHTMLWriterCellLimit(t *testing.T) {
	inputs := map[string]struct {
		html  string
		total int64
	}{
		"colspan":            {wideColspanHTML(5), 5 * 16384},
		"rowspan":            {wideRowspanHTML(4), 5 * 16384},
		"padding":            {"<table><tr><td colspan=100>a</td></tr>" + strings.Repeat("<tr><td>b</td></tr>", 9) + "</table>", 1000},
		"rows without cells": {"<table><tr><td rowspan=5 colspan=10>a</td></tr><tr></tr><tr></tr></table>", 30},
	}
	for name, input := range inputs {
		for _, entry := range htmlWriterEntries() {
			label := entry.name + " " + name
			for variant, options := range map[string]Options{
				"exact":                  {MaxHTMLCells: input.total},
				"default at the total":   {defaultCells: input.total},
				"higher than default":    {MaxHTMLCells: input.total, defaultCells: 1},
				"no limit":               {MaxHTMLCells: math.MaxInt64, defaultCells: 1},
				"near the largest value": {MaxHTMLCells: math.MaxInt64 - 1},
			} {
				if err := entry.write(io.Discard, input.html, options); err != nil {
					t.Errorf("%s %s: %v", label, variant, err)
				}
			}
			expectCodeLimit(t, label+" explicit", entry.write(io.Discard, input.html, Options{MaxHTMLCells: input.total - 1}), "HTML made more than", "This is the MaxHTMLCells limit.")
			expectCodeLimit(t, label+" default", entry.write(io.Discard, input.html, Options{defaultCells: input.total - 1}), "default of MaxHTMLCells", "math.MaxInt64")
			if err := entry.write(io.Discard, input.html, Options{MaxHTMLCells: -1}); err == nil {
				t.Errorf("%s: a negative limit was accepted", label)
			}
		}
	}
}

func TestHTMLWriterCellLimitStopsAHostileFile(t *testing.T) {
	for name, html := range map[string]string{"colspan": wideColspanHTML(3000), "rowspan": wideRowspanHTML(65533)} {
		for _, entry := range htmlWriterEntries() {
			output := &closingBuffer{}
			expectCodeLimit(t, entry.name+" "+name, entry.write(output, html, Options{MaxHTMLCells: 100000}), "100000 cells")
			if entry.name == "Convert" {
				if output.Len() != 0 || output.cause != nil {
					t.Errorf("Convert %s: %d bytes, closed with %v", name, output.Len(), output.cause)
				}
			} else if output.cause == nil {
				t.Errorf("%s %s: the output was not closed with the error", entry.name, name)
			}
		}
	}
}

func TestTheCellLimitStopsBeforeASpanIsExpanded(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{MaxHTMLCells: 100})
	if err != nil {
		t.Fatal(err)
	}
	layout := writer.layout
	expectCodeLimit(t, "colspan", writer.WriteChunk(`<tr><td colspan="16384">a</td></tr>`), "100 cells")
	if len(layout.cells) != 0 {
		t.Errorf("colspan: %d cells were built", len(layout.cells))
	}
	writer, err = NewWriter(io.Discard, Options{MaxHTMLCells: 1500})
	if err != nil {
		t.Fatal(err)
	}
	layout = writer.layout
	if err := writer.WriteChunk(`<tr><td colspan="1000" rowspan="3">a</td></tr>`); err != nil {
		t.Fatal(err)
	}
	layout.cells = layout.cells[:0]
	expectCodeLimit(t, "rowspan", writer.WriteChunk(`<tr><td>b</td></tr>`), "1500 cells")
	if len(layout.cells) != 0 {
		t.Errorf("rowspan: %d cells were built", len(layout.cells))
	}
}

func TestHTMLCellLimitCountsAllSheetsAndOnlyHTMLRows(t *testing.T) {
	writer, err := NewWriter(io.Discard, Options{MaxHTMLCells: 20})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows([]Row{{Cells: make([]Cell, 50)}}); err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("Two"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteChunk("<tr><td colspan=20>a</td></tr>"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteValues([][]Value{{Text("b")}}); err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("Three"); err != nil {
		t.Fatal(err)
	}
	expectCodeLimit(t, "third sheet", writer.WriteChunk("<tr><td>c</td></tr>"), "20 cells")
}

func TestHTMLCellLimitRemovesTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.xlsx")
	writer, err := CreateFile(path, Options{MaxHTMLCells: 100000, WidthSampleRows: 1})
	if err != nil {
		t.Fatal(err)
	}
	expectCodeLimit(t, "file", writer.WriteChunk(wideColspanHTML(100)))
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file is still there: %v", err)
	}
	if err := writer.WriteChunk("<tr><td>a</td></tr>"); err == nil {
		t.Error("the writer is still open")
	}
}

func TestTemplateHTMLCellLimit(t *testing.T) {
	template := tplMustOpen(t, tplSimpleTemplate(t), TemplateOptions{})
	html := strings.Repeat("<tr><td>x</td><td>y</td><td>9</td></tr>", 4)
	writes := map[string]func(writer *TemplateWriter) error{
		"WriteChunk": func(writer *TemplateWriter) error { return writer.WriteChunk(html) },
		"WriteHTML": func(writer *TemplateWriter) error {
			return writer.WriteHTML(strings.NewReader("<table>" + html + "</table>"))
		},
		"area WriteChunk": func(writer *TemplateWriter) error {
			area, err := writer.Area(writer.AreaNames()[0])
			if err != nil {
				return err
			}
			return area.WriteChunk(html)
		},
		"area WriteHTML": func(writer *TemplateWriter) error {
			area, err := writer.Area(writer.AreaNames()[0])
			if err != nil {
				return err
			}
			return area.WriteHTML(strings.NewReader("<table>" + html + "</table>"))
		},
	}
	for name, write := range writes {
		run := func(options TemplateWriterOptions) (*closingBuffer, error) {
			output := &closingBuffer{}
			writer, err := template.NewWriter(output, options)
			if err != nil {
				return output, err
			}
			if err := write(writer); err != nil {
				return output, err
			}
			_, err = writer.Close()
			return output, err
		}
		for variant, options := range map[string]TemplateWriterOptions{"exact": {MaxHTMLCells: 12}, "default at the total": {defaultCells: 12}, "no limit": {MaxHTMLCells: math.MaxInt64, defaultCells: 1}} {
			if _, err := run(options); err != nil {
				t.Errorf("%s %s: %v", name, variant, err)
			}
		}
		output, err := run(TemplateWriterOptions{MaxHTMLCells: 11})
		expectCodeLimit(t, name+" explicit", err, "This is the MaxHTMLCells limit.")
		if output.cause == nil {
			t.Errorf("%s: the output was not closed with the error", name)
		}
		_, err = run(TemplateWriterOptions{defaultCells: 11})
		expectCodeLimit(t, name+" default", err, "default of MaxHTMLCells")
		if _, err := run(TemplateWriterOptions{MaxHTMLCells: -1}); err == nil {
			t.Errorf("%s: a negative limit was accepted", name)
		}
	}
	var output bytes.Buffer
	writer, err := template.NewWriter(&output, TemplateWriterOptions{MaxHTMLCells: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteValues([][]Value{{Text("a"), Text("b"), Number(1)}}); err != nil {
		t.Errorf("rows that are not HTML: %v", err)
	}
}
