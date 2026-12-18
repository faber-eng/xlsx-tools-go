package xlsx

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestHTMLEntityTable(t *testing.T) {
	table := htmlNamedReferences()
	if len(table) != 2231 {
		t.Fatalf("%d names", len(table))
	}
	legacy := 0
	for name, replacement := range table {
		if replacement == "" {
			t.Fatalf("%s has no text", name)
		}
		if !strings.HasSuffix(name, ";") {
			legacy++
			if table[name+";"] != replacement {
				t.Errorf("%s differs from its form with a semicolon", name)
			}
			if len(name) > maxLegacyReferenceName {
				t.Errorf("%s is longer than %d", name, maxLegacyReferenceName)
			}
		}
	}
	if legacy != 106 {
		t.Errorf("%d names without a semicolon", legacy)
	}
	samples := map[string]string{
		"amp;": "&", "AMP;": "&", "AMP": "&", "ge;": "≥", "le;": "≤", "infin;": "∞", "check;": "✓", "hearts;": "♥", "rArr;": "⇒",
		"NotNestedGreaterGreater;": "⪢̸", "NotEqualTilde;": "≂̸", "ThickSpace;": "\u205f\u200a", "fjlig;": "fj", "copy": "©", "Aacute;": "Á",
	}
	for name, want := range samples {
		if table[name] != want {
			t.Errorf("%s: %q, want %q", name, table[name], want)
		}
	}
	for _, name := range []string{"alpha", "ge", "Amp;", "amp ;", "notit;"} {
		if _, found := table[name]; found {
			t.Errorf("%s must not be a name", name)
		}
	}
}

func TestResolveReferences(t *testing.T) {
	cases := []struct {
		text, text0, attribute string
	}{
		{"&ge; &le;", "≥ ≤", "≥ ≤"},
		{"&amp &AMP &copy &COPY", "& & © ©", "& & © ©"},
		{"&Amp; &LT &ALPHA;", "&Amp; < &ALPHA;", "&Amp; < &ALPHA;"},
		{"&notit; &notin; &notin", "¬it; ∉ ¬in", "&notit; ∉ &notin"},
		{"&notit", "¬it", "&notit"},
		{"&copy=1 &copy1 &copy.", "©=1 ©1 ©.", "&copy=1 &copy1 ©."},
		{"&amp=1 &amp; &amp", "&=1 & &", "&amp=1 & &"},
		{"&copy2 &copy ", "©2 © ", "&copy2 © "},
		{"&ampere", "&ere", "&ampere"},
		{"&#169 &#x41 &#X41; &#65;&#66", "© A A AB", "© A A AB"},
		{"&#128 &#159 &#129", "€ Ÿ \u0081", "€ Ÿ \u0081"},
		{"&#0 &#x0; &#xD800 &#x110000 &#4294967296", "\ufffd \ufffd \ufffd \ufffd \ufffd", "\ufffd \ufffd \ufffd \ufffd \ufffd"},
		{"&#; &#x; &# &#xg &#a &#-1; & &&amp;", "&#; &#x; &# &#xg &#a &#-1; & &&", "&#; &#x; &# &#xg &#a &#-1; & &&"},
		{"&#" + strings.Repeat("0", 29) + "65;", "A", "A"},
		{"&#" + strings.Repeat("0", 30) + "65;", "&#" + strings.Repeat("0", 30) + "65;", "&#" + strings.Repeat("0", 30) + "65;"},
		{"&#x" + strings.Repeat("0", 28) + "41", "A", "A"},
		{"&#x" + strings.Repeat("0", 29) + "41", "&#x" + strings.Repeat("0", 29) + "41", "&#x" + strings.Repeat("0", 29) + "41"},
		{"&" + strings.Repeat("a", 31) + ";", "&" + strings.Repeat("a", 31) + ";", "&" + strings.Repeat("a", 31) + ";"},
		{"&", "&", "&"},
		{"a&", "a&", "a&"},
		{"&a;", "&a;", "&a;"},
		{"&1;", "&1;", "&1;"},
	}
	var buffer []byte
	for _, entry := range cases {
		if got := string(resolveReferences(&buffer, []byte(entry.text), false)); got != entry.text0 {
			t.Errorf("text %q: got %q, want %q", entry.text, got, entry.text0)
		}
		if got := string(resolveReferences(&buffer, []byte(entry.text), true)); got != entry.attribute {
			t.Errorf("attribute %q: got %q, want %q", entry.text, got, entry.attribute)
		}
	}
}

type splitReader struct {
	data []byte
	size int
}

func (r *splitReader) Read(buffer []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	count := min(r.size, len(r.data), len(buffer))
	copy(buffer, r.data[:count])
	r.data = r.data[count:]
	return count, nil
}

type parsedHTML struct {
	rows   []Row
	tables int
	err    string
}

func parseHTMLWithChunks(html string, size int) parsedHTML {
	var rows []Row
	reader := &splitReader{data: []byte(html), size: size}
	tables, err := parseHTMLRows(reader, newCSSCache(), maxHTMLTagBytes, maxHTMLTagBytes, func(row Row) error {
		row.Cells = append([]Cell(nil), row.Cells...)
		rows = append(rows, row)
		return nil
	})
	result := parsedHTML{rows: rows, tables: tables}
	if err != nil {
		result.err = err.Error()
	}
	return result
}

var chunkDocuments = []string{
	"<table><tr><td>a &amp; b &notit; &copy2 &#169 &#x41 &NotNestedGreaterGreater; end</td></tr></table>",
	"<tr><td data-value=\"&notit; &amp=1 &copy1 &copy;\">x</td><td>&ge;&le;&#" + strings.Repeat("0", 31) + "65;</td></tr>",
	"<td>a</td><td>b<script>&ge;</script></td><!-- <td>no</td> --><td>c &am",
	"<table><tr><td>1 < 2 <3 </ x <",
	"<table><tr><td>\u00e9\u20ac\U0001f600 &amp &#128512</td></tr></table><!-- x ->",
	"<TD>a</TD><Tr\n><tD\t>b &" + strings.Repeat("a", 40) + ";</tD></tR>",
	"<table><tr><td>a<td>b<tr><td title=\"x>y\">c<plaintext>rest",
	"<table><tr><td>a</td></tr></table><script>var x",
	"<table><tr><td>" + strings.Repeat("&", 70) + "amp;" + strings.Repeat("a", 100) + "&notit",
}

func TestHTMLRowsDoNotDependOnTheChunkSize(t *testing.T) {
	for index, html := range chunkDocuments {
		want := parseHTMLWithChunks(html, 1<<20)
		for _, size := range []int{1, 2, 3, 5, 7, 11, 13, 32, 33, 34, 64} {
			got := parseHTMLWithChunks(html, size)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("document %d, chunks of %d bytes:\ngot  %+v\nwant %+v", index, size, got, want)
			}
		}
	}
}

func TestHTMLReferenceAtTheEndOfAChunkIsKept(t *testing.T) {
	for _, text := range []string{"&am", "&amp", "&#16", "&#x4", "&notit", "&NotNestedGreaterGreater", "&"} {
		rows, _, err := collectHTMLRows("<tr><td>a"+text, newCSSCache())
		if err != nil {
			t.Fatal(err)
		}
		got, _ := rows[0].Cells[0].Value.AsText()
		want := string(resolveReferences(new([]byte), []byte("a"+text), false))
		if got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

func cellTexts(rows []Row) [][]string {
	result := make([][]string, len(rows))
	for index, row := range rows {
		for _, cell := range row.Cells {
			text, _ := cell.Value.AsText()
			result[index] = append(result[index], text)
		}
	}
	return result
}

func TestWriterHTMLFollowsTheReaderRules(t *testing.T) {
	cases := []struct {
		name, html string
		want       [][]string
		tables     int
	}{
		{"cell after an unclosed inline element", "<table><tr><td><b>a<td>b<td><i>c</table>", [][]string{{"a", "b", "c"}}, 1},
		{"table after a closed row is a sibling", "<table><tr><td>a</td></tr><table><tr><td>b</td></tr></table></table>", [][]string{{"a"}, {"b"}}, 2},
		{"table in a cell is nested", "<table><tr><td>a<table><tr><td>inner</td></tr></table>b</td></tr></table>", [][]string{{"ainnerb"}}, 1},
		{"cells outside a row", "<td>a</td><td>b</td><tr><td>c</td></tr>", [][]string{{"a", "b"}, {"c"}}, 0},
		{"header cells outside a row", "<th>a</th><th>b</th>", [][]string{{"a", "b"}}, 0},
		{"raw text elements", "<table><tr><td>a<script>x</script>b<textarea>t</textarea><title>ti</title><xmp>xm</xmp><iframe>i</iframe><noembed>n</noembed><noframes>f</noframes><noscript>s</noscript>c</td></tr></table>", [][]string{{"abc"}}, 1},
		{"less than at the end", "<table><tr><td>a<", [][]string{{"a<"}}, 1},
		{"references without a semicolon", "<table><tr><td>&amp &#169 &AMP;</td></tr></table>", [][]string{{"& © &"}}, 1},
		{"stray table end in a fragment", "<tr><td>a</td></tr></table><tr><td>b</td></tr>", [][]string{{"a"}, {"b"}}, 0},
		{"comment before the first tag", "<!-- <td>x</td> --><tr><td>a</td></tr>", [][]string{{"a"}}, 0},
	}
	for _, entry := range cases {
		rows, tables, err := collectHTMLRows(entry.html, newCSSCache())
		if err != nil {
			t.Errorf("%s: %v", entry.name, err)
			continue
		}
		if got := cellTexts(rows); !reflect.DeepEqual(got, entry.want) || tables != entry.tables {
			t.Errorf("%s: got %q with %d tables, want %q with %d", entry.name, got, tables, entry.want, entry.tables)
		}
	}
}

func TestWriterHTMLFailsOnInputThatEndsInsideAConstruct(t *testing.T) {
	cases := map[string]string{
		"a comment":          "<table><tr><td>a</td></tr></table><!-- x",
		"a declaration":      "<table><tr><td>a</td></tr></table><!DOCTYPE x",
		"an attribute value": "<table><tr><td title=\"x>a</td></tr></table>",
		"a <plaintext>":      "<table><tr><td>a</td></tr></table><plaintext>x",
		"a <script>":         "<table><tr><td>a</td></tr></table><script>x",
		"a <style>":          "<table><tr><td>a</td></tr></table><style>x",
		"a <textarea>":       "<table><tr><td>a<textarea>x</td></tr></table>",
		"a <title>":          "<title>x<table><tr><td>a</td></tr></table>",
		"a <xmp>":            "<xmp>x",
		"a <iframe>":         "<iframe>x",
		"a <noembed>":        "<noembed>x",
		"a <noframes>":       "<noframes>x",
		"a <noscript>":       "<noscript>x",
	}
	for construct, html := range cases {
		_, _, err := collectHTMLRows(html, newCSSCache())
		var failure *ReadError
		if !errors.As(err, &failure) || failure.Code != CodeBadXML || !strings.Contains(failure.Message, "The HTML file ends inside "+construct) {
			t.Errorf("%s: %v", construct, err)
		}
		var output strings.Builder
		if convertErr := Convert(&output, html, Options{}); convertErr == nil {
			t.Errorf("%s: Convert gave no error", construct)
		}
	}
}

func TestWriterHTMLLimits(t *testing.T) {
	deep := strings.Repeat("<table><tr><td>", 17) + "x"
	_, _, err := collectHTMLRows(deep, newCSSCache())
	var limit *WorkbookLimitError
	if !errors.As(err, &limit) || !strings.Contains(err.Error(), "nested more than 16 levels") {
		t.Errorf("deep tables: %v", err)
	}
	var attributes strings.Builder
	for index := range 257 {
		fmt.Fprintf(&attributes, " a%d=1", index)
	}
	_, _, err = collectHTMLRows("<table><tr><td"+attributes.String()+">a</td></tr></table>", newCSSCache())
	if !errors.As(err, &limit) || !strings.Contains(err.Error(), "more than 256 attributes") {
		t.Errorf("attributes: %v", err)
	}
	if _, _, err := collectHTMLRows("<table><tr><td title=\""+strings.Repeat("x", 2<<20)+"\">a</td></tr></table>", newCSSCache()); err != nil {
		t.Errorf("a long tag in a string: %v", err)
	}
	writer, err := NewWriter(io.Discard, Options{})
	if err != nil {
		t.Fatal(err)
	}
	long := "<tr><td title=\"" + strings.Repeat("x", 2<<20) + "\">a</td></tr>"
	if err := writer.WriteHTML(strings.NewReader(long)); !errors.As(err, &limit) {
		t.Errorf("a long tag in a reader: %v", err)
	}
}

func TestTableTagScannerDoesNotDependOnTheChunkSize(t *testing.T) {
	documents := []string{
		"<td>a</td>", "<TR >a", "<!-- <td> --><thead>", "<!--><td>", "<!---><td>", "<!-- x --\n><tbody\u00a0>", "<p><tdx><td/><th\t>", "<table>", "<tfoot\n>",
		"text only", "<", "<t", "<th", "<th\u3000>", "<script>\"<td>\"</script><tr>", "<!-- <table> --><TD>",
	}
	for _, document := range documents {
		var want, wantFound = (&tableTagScanner{}).feed([]byte(document), true)
		for size := 1; size <= len(document); size++ {
			var scanner tableTagScanner
			var got string
			var found bool
			for rest := []byte(document); len(rest) > 0 && !found; {
				count := min(size, len(rest))
				got, found = scanner.feed(rest[:count], false)
				rest = rest[count:]
			}
			if !found {
				got, found = scanner.feed(nil, true)
			}
			if got != want || found != wantFound {
				t.Errorf("%q in chunks of %d: got %q %t, want %q %t", document, size, got, found, want, wantFound)
			}
		}
	}
}

func TestHTMLTextAndReaderPathsAgree(t *testing.T) {
	for index, html := range chunkDocuments {
		want := parseHTMLWithChunks(html, 1<<20)
		var rows []Row
		tables, err := parseHTMLText(html, newCSSCache(), func(row Row) error {
			row.Cells = append([]Cell(nil), row.Cells...)
			rows = append(rows, row)
			return nil
		})
		got := parsedHTML{rows: rows, tables: tables}
		if err != nil {
			got.err = err.Error()
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("document %d:\ngot  %+v\nwant %+v", index, got, want)
		}
	}
}
