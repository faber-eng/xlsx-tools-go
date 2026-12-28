package xlsx

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func parsedCell(t *testing.T, content string, rich bool) Cell {
	t.Helper()
	styles := newCSSCache()
	if rich {
		styles.rich = newHTMLRichText(nil)
	}
	rows, _, err := collectHTMLRows("<table><tr><td>"+content+"</td></tr></table>", styles)
	if err != nil {
		t.Fatal(err)
	}
	return rows[0].Cells[0]
}

func TestTagLineBreaks(t *testing.T) {
	long := strings.Repeat("x", 32766)
	cases := []struct{ name, content, want string }{
		{"br", "one<br>two", "one\ntwo"},
		{"br with a slash", "one<br/>two<BR />three", "one\ntwo\nthree"},
		{"br and a source line", "one<br>\n  two", "one\ntwo"},
		{"white space before br", "one \t\r\n<br>two", "one\ntwo"},
		{"two br", "one<br><br>two", "one\n\ntwo"},
		{"two br with white space", "one <br> <br> two", "one\n\ntwo"},
		{"br at the start and the end", "<br>one<br>", "one"},
		{"p", "<p>a</p><p>b</p>", "a\nb"},
		{"p on source lines", "\n  <p>a</p>\n  <p>b</p>\n", "a\nb"},
		{"li on source lines", "<ul>\n<li>a</li>\n<li>b</li>\n</ul>", "a\nb"},
		{"div in div", "<div>a<div>b</div></div>", "a\nb"},
		{"br and p", "a<br><p>b</p>", "a\nb"},
		{"text and p", "a<p>b</p>", "a\nb"},
		{"text after p", "<p>a</p>b", "a\nb"},
		{"text after div", "<div>x</div><span>y</span>", "x\ny"},
		{"text after a list", "<ul><li>a</li></ul>b", "a\nb"},
		{"text and spaces after p", "<p>a</p>\n  b", "a\nb"},
		{"one p", "<p>a</p>", "a"},
		{"nested div", "<div><div>a</div></div>b", "a\nb"},
		{"br after p", "<p>a</p><br>b", "a\n\nb"},
		{"br at the end of p", "<p>a<br></p>b", "a\nb"},
		{"an empty div line", "<div>a</div><div><br></div><div>b</div>", "a\n\nb"},
		{"a plain source line feed stays", "one\n  two", "one\n  two"},
		{"a line feed from data stays", "one&#10;two", "one\ntwo"},
		{"nbsp at a line break stays", "one&nbsp;<br>&nbsp;two", "one\u00a0\n\u00a0two"},
		{"spaces in the text stay", "a  b <b> c</b> d", "a  b  c d"},
		{"only br", "<br><br>", ""},
		{"a tag with a similar name", "a<pre>b</pre><link>c", "abc"},
		{"a nested table", "x<table><tr><td>y<br>z</td></tr></table>", "xyz"},
		{"the cut", long + "<br>two", long},
		{"the cut after a space", long + " two<br>three", long},
		{"the cut in a text", long + "yz<br>three", long + "y"},
		{"the cut after a line break", long[1:] + "<br>two", long[1:] + "\nt"},
		{"the cut at a surrogate pair", long + "\U0001F600<br>three", long},
	}
	for _, entry := range cases {
		if got := parsedCell(t, entry.content, false).Value.text; got != entry.want {
			t.Errorf("%s: %q, want %q", entry.name, got, entry.want)
		}
	}
}

func TestTagLineBreaksKeepTheFormats(t *testing.T) {
	type part struct {
		text      string
		formatted bool
	}
	cases := []struct {
		content string
		want    []part
	}{
		{"<b>one</b><br>two", []part{{"one\n", true}, {"two", false}}},
		{"one<br><b>two</b>", []part{{"one\n", false}, {"two", true}}},
		{"<b>one </b>two", []part{{"one ", true}, {"two", false}}},
		{"<b>one</b> <i> </i> <br> <b>two</b> three", []part{{"one\ntwo", true}, {" three", false}}},
		{"one<b> </b><br>two<b>three</b>", []part{{"one\ntwo", false}, {"three", true}}},
		{"<p>one<b>two</b></p>three", []part{{"one", false}, {"two\n", true}, {"three", false}}},
		{"<p>one <b>two</b></p>", []part{{"one ", false}, {"two", true}}},
	}
	partsOf := func(value Value) []part {
		var parts []part
		runs := value.detail.rich.runs
		for index, run := range runs {
			end := len(value.text)
			if index+1 < len(runs) {
				end = int(runs[index+1].start)
			}
			parts = append(parts, part{value.text[run.start:end], run.bits != 0})
		}
		return parts
	}
	for _, entry := range cases {
		got := partsOf(parsedCell(t, entry.content, true).Value)
		if len(got) != len(entry.want) {
			t.Errorf("%s: %v, want %v", entry.content, got, entry.want)
			continue
		}
		for index := range got {
			if got[index] != entry.want[index] {
				t.Errorf("%s: %v, want %v", entry.content, got, entry.want)
			}
		}
	}
	full := partsOf(parsedCell(t, strings.Repeat("a<b>b</b>", 600)+"<i> </i><br>end", true).Value)
	last := full[len(full)-1]
	if len(full) > maxRunsPerCell || last.formatted || !strings.HasSuffix(last.text, "\nend") {
		t.Errorf("a full list: %d runs, the last is %v", len(full), last)
	}
}

func TestManyTagLineBreaks(t *testing.T) {
	want := strings.Repeat("a\n", 16383) + "a"
	if got := parsedCell(t, strings.Repeat("a <br> ", 200000), true).Value.text; got != want {
		t.Errorf("the text has %d bytes, want %d", len(got), len(want))
	}
}

func rowHeightsOf(t *testing.T, file []byte) []float64 {
	t.Helper()
	var heights []float64
	for _, match := range regexp.MustCompile(`<row r="\d+" ht="([\d.]+)"`).FindAllStringSubmatch(sheetXML(t, file, 1), -1) {
		height, err := strconv.ParseFloat(match[1], 64)
		if err != nil {
			t.Fatal(err)
		}
		heights = append(heights, height)
	}
	return heights
}

func assertHeights(t *testing.T, name string, rows []Row, want []float64, layout ...SheetOption) {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.AddSheet("Data", layout...); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows(rows); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	got := rowHeightsOf(t, output.Bytes())
	if len(got) != len(want) {
		t.Fatalf("%s: %v, want %v", name, got, want)
	}
	for index := range got {
		if difference := got[index] - want[index]; difference > 0.001 || difference < -0.001 {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

func TestRowHeightCountsLines(t *testing.T) {
	row := func(value string, style Style) Row {
		return Row{Cells: []Cell{{Value: Text(value), Style: style}}}
	}
	rows := []Row{
		row("a", Style{}), row("a\nb", Style{}), row("a\n\nb", Style{}), row(strings.Repeat("x", 60)+"\nb", Style{}),
		row("a\nb", Style{Wrap: WrapOff}), row("a\nb", Style{FontSize: 22}),
	}
	assertHeights(t, "no widths", rows, []float64{15, 30.25, 45.375, 45.375, 15, 60.5})
	assertHeights(t, "a maximum", rows[2:3], []float64{20}, WithMaxRowHeight(20))
	fixed := []Row{
		row("a\nb", Style{}), row(strings.Repeat("x", 25), Style{}), row(strings.Repeat("x", 25)+"\nb", Style{}),
		{Cells: []Cell{{Value: Text("a")}, {Value: Text("a\nb")}}},
	}
	assertHeights(t, "fixed widths", fixed, []float64{30.25, 39.6, 60.5, 15}, WithColumns(Column{Width: 10}, Column{Wrap: WrapOff}))
}
