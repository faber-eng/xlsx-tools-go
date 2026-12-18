package xlsx

import (
	"io"
	"reflect"
	"strings"
	"testing"
	"time"
)

var htmlFuzzSeeds = []string{
	"<table><tr><td>&ge; &le; &NotNestedGreaterGreater; &notit; &amp &copy2 &#169 &#x41 &#128 &#0 &#xD800 &#x110000</td></tr></table>",
	"<tr><td data-value=\"&notit; &amp=1 &copy1 &copy; &amp\">a</td><td>x&copy=y &AMP &COPY &Amp;</td></tr>",
	"<td>a</td><td>b<script>&ge;</script></td><!-- <td>x</td> --><td>c &am",
	"<table><tr><td>" + strings.Repeat("&", 40) + "&#" + strings.Repeat("0", 31) + "65; &" + strings.Repeat("a", 33) + ";</td></tr></table>",
	"<table><tr><td>a<",
	"<table><tr><td>a</td></tr></table><!-- x",
	"<table><tr><td title=\"x>a</td></tr></table>",
	"<table><tr><td>a</td></tr></table><plaintext>x",
	"<table><tr><td>a<textarea>x</td></tr></table>",
	"<table><tr><td><b>a<td>b</td></tr><table><tr><td>c</td></tr></table></table>",
	"<TD>a</TD><Tr\n><tD\t>b &#x41</tD></tR>",
	"<!-- <td> --><thead><tr><th>h</th></tr></thead><tbody><tr><td>1<td>2",
}

func FuzzWriterHTML(f *testing.F) {
	for _, seed := range htmlFuzzSeeds {
		f.Add(seed, uint8(0))
		f.Add(seed, uint8(7))
	}
	f.Fuzz(func(t *testing.T, html string, size uint8) {
		if len(html) > fuzzInputLimit {
			t.Skip()
		}
		watchdog := time.AfterFunc(fuzzHangLimit, abortOnHang)
		defer watchdog.Stop()
		whole := parseHTMLWithChunks(html, 1<<20)
		chunked := parseHTMLWithChunks(html, 1+int(size)%70)
		if !reflect.DeepEqual(whole, chunked) {
			t.Fatalf("the chunk size changes the result\nwhole   %+v\nchunked %+v", whole, chunked)
		}
		wholeName, wholeFound, _ := scanTableTag(html, 1<<20)
		chunkName, chunkFound, _ := scanTableTag(html, 1+int(size)%70)
		if wholeName != chunkName || wholeFound != chunkFound {
			t.Fatalf("the chunk size changes the table tag scan: %q %v and %q %v", wholeName, wholeFound, chunkName, chunkFound)
		}
		Convert(io.Discard, html, Options{})
	})
}
