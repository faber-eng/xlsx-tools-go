package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type blockReader struct {
	data []byte
	size int
}

func (c *blockReader) Read(buffer []byte) (int, error) {
	if len(c.data) == 0 {
		return 0, io.EOF
	}
	count := min(c.size, len(buffer), len(c.data))
	copy(buffer, c.data[:count])
	c.data = c.data[count:]
	return count, nil
}

type sizeRecorder struct {
	buffer bytes.Buffer
	sizes  []int
}

func (s *sizeRecorder) Write(chunk []byte) (int, error) {
	s.sizes = append(s.sizes, len(chunk))
	return s.buffer.Write(chunk)
}

func runRewriteWith(xml string, handler *xmlRewriteHandler, size int, output io.Writer) error {
	rewriter := newXMLRewriter(handler, "test.xml", output)
	rewriter.scanner.minFill = size
	return rewriter.run(&blockReader{data: []byte(xml), size: size})
}

func runRewrite(t testing.TB, xml string, handler *xmlRewriteHandler, size int) string {
	t.Helper()
	var output bytes.Buffer
	if err := runRewriteWith(xml, handler, size, &output); err != nil {
		t.Fatalf("size %d: %v", size, err)
	}
	return output.String()
}

func rewriteFailure(xml string, handler *xmlRewriteHandler) error {
	return runRewriteWith(xml, handler, 1<<20, io.Discard)
}

func expectRewrite(t *testing.T, xml string, handler *xmlRewriteHandler, want string, sizes ...int) {
	t.Helper()
	for _, size := range sizes {
		if got := runRewrite(t, xml, handler, size); got != want {
			t.Fatalf("size %d:\n got  %q\n want %q", size, got, want)
		}
	}
}

const rewriterSample = "\uFEFF<?xml version=\"1.0\" encoding=\"UTF-8\" standalone=\"yes\"?>\n<!-- c < > -->\n<worksheet xmlns=\"urn:a\" xmlns:x=\"urn:x\">\n  <dimension ref=\"A1:C3\"/>\n  <sheetData>\n    <row r=\"1\" spans=\"1:3\"><c r=\"A1\" t=\"s\"><v>0</v></c><c r=\"B1\"><f t=\"shared\" si=\"0\" ref=\"B1:B2\">A1+1</f><v>2</v></c></row>\n    <row r=\"2\"><c r=\"A2\" t=\"inlineStr\"><is><t xml:space=\"preserve\">a &amp; b &lt; c ü 日本</t></is></c><x:ext a='1' b=\"x>y\"/></row>\n  </sheetData>\n  <![CDATA[ raw <> ]]>\n</worksheet>\n"

var rewriterBlockSizes = []int{1, 2, 3, 5, 7, 16, 64, 1000, 1 << 20}

func attributeText(attributes *xmlAttributes, name string) string {
	value, _ := attributes.get(name)
	return string(value)
}

func TestRewriterWithNoEditsGivesTheInputForEveryBlockSize(t *testing.T) {
	expectRewrite(t, rewriterSample, &xmlRewriteHandler{}, rewriterSample, rewriterBlockSizes...)
}

func TestRewriterWithAHandlerThatEditsNothingGivesTheInput(t *testing.T) {
	handler := &xmlRewriteHandler{
		wantsText: true,
		open:      func([]byte, *xmlAttributes, *xmlTagEdit) error { return nil },
		close:     func([]byte, *xmlTagEdit) error { return nil },
		text:      func([]byte) error { return nil },
	}
	expectRewrite(t, rewriterSample, handler, rewriterSample, 1, 4, 33, 1<<20)
}

func TestSetAttributeChangesOneValueAndKeepsTheRestOfTheTag(t *testing.T) {
	handler := &xmlRewriteHandler{open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
		switch string(name) {
		case "c":
			if attributeText(attributes, "r") == "A2" {
				edit.setAttribute("r", `A<"9">&`, false)
			}
		case "dimension":
			edit.removeAttribute("ref", false)
		case "row":
			if attributeText(attributes, "r") == "2" {
				edit.setAttribute("ht", "20", false)
			}
		}
		return nil
	}}
	want := strings.Replace(rewriterSample, `<dimension ref="A1:C3"/>`, `<dimension/>`, 1)
	want = strings.Replace(want, `<c r="A2"`, `<c r="A&lt;&quot;9&quot;&gt;&amp;"`, 1)
	want = strings.Replace(want, `<row r="2">`, `<row r="2" ht="20">`, 1)
	expectRewrite(t, rewriterSample, handler, want, 1, 7, 1<<20)
}

func TestSetAttributeWorksWithSingleQuotesAndAPrefixName(t *testing.T) {
	xml := `<a><x:ext a='1' x:b="2"/></a>`
	handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) == "ext" {
			edit.setAttribute("a", "it's", false)
			edit.setAttribute("b", "3", false)
		}
		return nil
	}}
	expectRewrite(t, xml, &xmlRewriteHandler{}, xml, 1<<20)
	expectRewrite(t, xml, handler, `<a><x:ext a='it&apos;s' x:b="3"/></a>`, 1<<20)
}

func replaceContentHandler(name, text string) *xmlRewriteHandler {
	return &xmlRewriteHandler{open: func(tag []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		if string(tag) == name {
			edit.replaceContent(text)
		}
		return nil
	}}
}

func TestReplaceContentChangesTheTextOfAnElementAndEscapesIt(t *testing.T) {
	want := strings.Replace(rewriterSample, ">A1+1</f>", ">SUM(A1:A2)&amp;&quot;&lt;</f>", 1)
	expectRewrite(t, rewriterSample, replaceContentHandler("f", `SUM(A1:A2)&"<`), want, 1, 9, 1<<20)
}

func TestReplaceContentOpensAnEmptyElement(t *testing.T) {
	handler := replaceContentHandler("f", "1+1")
	expectRewrite(t, `<c><f t="x"/><v>1</v></c>`, handler, `<c><f t="x">1+1</f><v>1</v></c>`, 1<<20, 1)
	expectRewrite(t, `<c><f/></c>`, handler, `<c><f>1+1</f></c>`, 1<<20, 1)
	expectRewrite(t, `<c><f></f></c>`, handler, `<c><f>1+1</f></c>`, 1<<20, 1)
}

func TestTransformContentGetsTheDecodedTextAndDropsChildElements(t *testing.T) {
	var seen []string
	handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) == "f" {
			edit.transformContent(func(text string) (string, error) {
				seen = append(seen, text)
				return strings.ToUpper(text) + "&", nil
			}, maxXMLTransformUnits)
		}
		return nil
	}}
	xml := `<c><f>a&amp;b<!-- x --><![CDATA[<c>]]></f><v>1</v></c>`
	for _, size := range []int{1, 5, 1 << 20} {
		seen = nil
		expectRewrite(t, xml, handler, `<c><f>A&amp;B&lt;C&gt;&amp;</f><v>1</v></c>`, size)
		if len(seen) != 1 || seen[0] != "a&b<c>" {
			t.Fatalf("size %d: seen %q", size, seen)
		}
	}
}

func TestTransformContentRefusesTextPastItsLimit(t *testing.T) {
	handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) == "f" {
			edit.transformContent(func(text string) (string, error) { return text, nil }, 10)
		}
		return nil
	}}
	err := rewriteFailure("<c><f>"+strings.Repeat("x", 50)+"</f></c>", handler)
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeLimit {
		t.Fatalf("got %v", err)
	}
}

func TestTransformContentCountsUTF16UnitsLikeTheNpmLimit(t *testing.T) {
	handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) == "f" {
			edit.transformContent(func(text string) (string, error) { return text, nil }, 4)
		}
		return nil
	}}
	if err := rewriteFailure("<c><f>"+strings.Repeat("日", 4)+"</f></c>", handler); err != nil {
		t.Fatalf("4 units: %v", err)
	}
	if err := rewriteFailure("<c><f>"+strings.Repeat("😀", 3)+"</f></c>", handler); err == nil {
		t.Fatal("6 units must pass the limit of 4")
	}
}

func TestDropRemovesAnElementWithItsChildrenAlsoANestedElementOfTheSameName(t *testing.T) {
	handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) == "drop" {
			edit.drop()
		}
		return nil
	}}
	expectRewrite(t, `<a>1<drop><drop>x</drop><b/></drop>2<drop/>3</a>`, handler, `<a>123</a>`, 1, 3, 1<<20)
}

func TestInsertBeforeAndInsertAfterWriteRawXMLAroundTags(t *testing.T) {
	handler := &xmlRewriteHandler{
		open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
			if string(name) == "b" {
				edit.insertBefore("<pre/>")
				edit.insertAfter("<first/>")
			}
			return nil
		},
		close: func(name []byte, edit *xmlTagEdit) error {
			if string(name) == "a" {
				edit.insertBefore("<last/>")
			}
			if string(name) == "b" {
				edit.insertAfter("<post/>")
			}
			return nil
		},
	}
	expectRewrite(t, `<a><b>t</b><c/></a>`, handler, `<a><pre/><b><first/>t</b><post/><c/><last/></a>`, 1, 4, 1<<20)
}

func TestEventsInsideADroppedElementDoNotReachTheHandler(t *testing.T) {
	var names []string
	handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		names = append(names, string(name))
		if string(name) == "x" {
			edit.drop()
		}
		return nil
	}}
	runRewrite(t, `<a><x><y/></x><z/></a>`, handler, 1<<20)
	if strings.Join(names, ",") != "a,x,z" {
		t.Fatalf("%v", names)
	}
}

func TestABrokenDocumentFailsWithBadXML(t *testing.T) {
	for _, xml := range []string{"<a><b></a", "<a>"} {
		err := rewriteFailure(xml, &xmlRewriteHandler{})
		var failure *ReadError
		if !errors.As(err, &failure) || failure.Code != CodeBadXML {
			t.Fatalf("%q: %v", xml, err)
		}
	}
}

func TestALargePartGoesOutInPiecesAndThePiecesStaySmall(t *testing.T) {
	var xml strings.Builder
	xml.WriteString("<sheetData>")
	for row := 1; row <= 40000; row++ {
		fmt.Fprintf(&xml, `<row r="%d"><c r="A%d"><f>A%d+1</f></c></row>`, row, row, row)
	}
	xml.WriteString("</sheetData>")
	handler := &xmlRewriteHandler{open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
		switch string(name) {
		case "row":
			number, _ := strconv.Atoi(attributeText(attributes, "r"))
			edit.setAttribute("r", strconv.Itoa(number+1), false)
		case "f":
			edit.replaceContent(strings.Repeat("X", 200))
		}
		return nil
	}}
	recorder := &sizeRecorder{}
	rewriter := newXMLRewriter(handler, "big.xml", recorder)
	if err := rewriter.run(&blockReader{data: []byte(xml.String()), size: 65536}); err != nil {
		t.Fatal(err)
	}
	if len(recorder.sizes) <= 100 {
		t.Fatalf("%d pieces", len(recorder.sizes))
	}
	largest := slices.Max(recorder.sizes)
	if largest >= 4*xmlOutputBufferBytes {
		t.Fatalf("largest piece %d", largest)
	}
	if recorder.buffer.Len() <= xml.Len() {
		t.Fatal("the output must be larger than the input")
	}
}

func TestTheHandlerGetsCloseForAnElementWithReplacedOrTransformedContentAndItsEditsApply(t *testing.T) {
	var closed []string
	handler := &xmlRewriteHandler{
		open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
			switch string(name) {
			case "f":
				edit.replaceContent("1")
			case "g":
				edit.transformContent(func(text string) (string, error) { return text + "!", nil }, maxXMLTransformUnits)
			}
			return nil
		},
		close: func(name []byte, edit *xmlTagEdit) error {
			closed = append(closed, string(name))
			if string(name) == "f" {
				edit.insertBefore("<in/>")
				edit.insertAfter("<out/>")
			}
			return nil
		},
	}
	for _, size := range []int{1, 6, 1 << 20} {
		closed = nil
		expectRewrite(t, `<a><f>old</f><g>x<h/></g><f/></a>`, handler, `<a><f>1<in/></f><out/><g>x!</g><f>1<in/></f><out/></a>`, size)
		if strings.Join(closed, ",") != "f,g,f,a" {
			t.Fatalf("size %d: %v", size, closed)
		}
	}
}

func TestTheHandlerGetsNoCloseForADroppedElementAndTwoContentEditsAreRefused(t *testing.T) {
	var closed []string
	runRewrite(t, `<a><x><y/></x></a>`, &xmlRewriteHandler{
		open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
			if string(name) == "x" {
				edit.drop()
			}
			return nil
		},
		close: func(name []byte, _ *xmlTagEdit) error {
			closed = append(closed, string(name))
			return nil
		},
	}, 1<<20)
	if strings.Join(closed, ",") != "a" {
		t.Fatalf("%v", closed)
	}
	notReadError := func(err error) {
		t.Helper()
		var failure *ReadError
		if err == nil || errors.As(err, &failure) {
			t.Fatalf("got %v", err)
		}
	}
	notReadError(rewriteFailure(`<a><x/></a>`, &xmlRewriteHandler{open: func(_ []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		edit.replaceContent("1")
		edit.drop()
		return nil
	}}))
	notReadError(rewriteFailure(`<a><x/></a>`, &xmlRewriteHandler{open: func(_ []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		edit.drop()
		edit.transformContent(func(text string) (string, error) { return text, nil }, 10)
		return nil
	}}))
	notReadError(rewriteFailure(`<a><x/></a>`, &xmlRewriteHandler{close: func(_ []byte, edit *xmlTagEdit) error {
		edit.setAttribute("a", "b", false)
		return nil
	}}))
}

func TestTheLastAttributeEditOfANameWins(t *testing.T) {
	apply := func(xml string, edits func(edit *xmlTagEdit)) string {
		return runRewrite(t, xml, &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
			if string(name) == "c" {
				edits(edit)
			}
			return nil
		}}, 1<<20)
	}
	cases := []struct {
		xml   string
		edits func(edit *xmlTagEdit)
		want  string
	}{
		{`<c t="x"/>`, func(e *xmlTagEdit) { e.setAttribute("t", "s", false); e.setAttribute("t", "n", false) }, `<c t="n"/>`},
		{`<c t="x"/>`, func(e *xmlTagEdit) { e.setAttribute("t", "s", false); e.removeAttribute("t", false) }, `<c/>`},
		{`<c t="x"/>`, func(e *xmlTagEdit) { e.removeAttribute("t", false); e.setAttribute("t", "s", false) }, `<c t="s"/>`},
		{`<c/>`, func(e *xmlTagEdit) { e.setAttribute("t", "s", false); e.setAttribute("t", "n", false) }, `<c t="n"/>`},
		{`<c/>`, func(e *xmlTagEdit) { e.setAttribute("t", "s", false); e.removeAttribute("t", false) }, `<c/>`},
		{`<c x:b="0"/>`, func(e *xmlTagEdit) { e.setAttribute("b", "1", false); e.setAttribute("x:b", "2", false) }, `<c x:b="2"/>`},
	}
	for _, item := range cases {
		if got := apply(item.xml, item.edits); got != item.want {
			t.Fatalf("%s: got %s, want %s", item.xml, got, item.want)
		}
	}
}

func TestSetAttributeEscapesLineBreaksAndTabs(t *testing.T) {
	handler := &xmlRewriteHandler{open: func(_ []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		edit.setAttribute("v", "a\nb\rc\td", false)
		return nil
	}}
	expectRewrite(t, `<c/>`, handler, `<c v="a&#10;b&#13;c&#9;d"/>`, 1<<20)
}

type slowWriter struct {
	buffer bytes.Buffer
	writes int
}

func (s *slowWriter) Write(chunk []byte) (int, error) {
	s.writes++
	return s.buffer.Write(chunk)
}

func TestEditsAtManyBlockSizesGiveTheSameText(t *testing.T) {
	filler := strings.Repeat("X", 100)
	var xml, want strings.Builder
	xml.WriteString("<sheetData>")
	want.WriteString("<sheetData>")
	for row := 1; row <= 1500; row++ {
		fmt.Fprintf(&xml, `<row r="%d"><c r="A%d"><f>old%d</f></c><c r="B%d"/></row>`, row, row, row, row)
		fmt.Fprintf(&want, `<row r="%d"><c r="A%d"><f>%s</f></c><c r="B%d"/></row>`, row+1, row, filler, row)
	}
	xml.WriteString("</sheetData>")
	want.WriteString("</sheetData>")
	handler := &xmlRewriteHandler{open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
		switch string(name) {
		case "row":
			number, _ := strconv.Atoi(attributeText(attributes, "r"))
			edit.setAttribute("r", strconv.Itoa(number+1), false)
		case "f":
			edit.replaceContent(filler)
		}
		return nil
	}}
	for _, size := range []int{1, 7, 100, 4093, 65536} {
		output := &slowWriter{}
		if err := runRewriteWith(xml.String(), handler, size, output); err != nil {
			t.Fatal(err)
		}
		if output.buffer.String() != want.String() {
			t.Fatalf("size %d differs", size)
		}
		if output.writes < 2 {
			t.Fatalf("size %d: %d writes", size, output.writes)
		}
	}
}

func TestAnEditOnTheFirstTagAfterAByteOrderMarkWorks(t *testing.T) {
	handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) == "a" {
			edit.setAttribute("x", "2", false)
		}
		return nil
	}}
	expectRewrite(t, "\uFEFF<a x=\"1\"><b/></a>", handler, "\uFEFF<a x=\"2\"><b/></a>", 1, 2, 3, 1<<20)
	expectRewrite(t, "\uFEFF<?xml version=\"1.0\"?><a x=\"1\"/>", handler, "\uFEFF<?xml version=\"1.0\"?><a x=\"2\"/>", 1, 2, 3, 1<<20)
}

func TestAMultiByteCharacterSplitAcrossChunksInsideAnEditedTagStaysWhole(t *testing.T) {
	handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) == "a" {
			edit.setAttribute("n", "日本", false)
		}
		return nil
	}}
	expectRewrite(t, `<a t="日本語" u="é😀" n="x">ü日</a>`, handler, `<a t="日本語" u="é😀" n="日本">ü日</a>`, 1, 2, 3, 4, 5)
}

func TestWantsTextSetInOpenWorksWhenTheHandlerAlsoEditsTheTag(t *testing.T) {
	for _, size := range []int{1, 3, 1 << 20} {
		var texts []string
		var handler *xmlRewriteHandler
		handler = &xmlRewriteHandler{
			open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
				if string(name) != "n" {
					return nil
				}
				edit.setAttribute("k", "2", false)
				handler.wantsText = true
				return nil
			},
			close: func([]byte, *xmlTagEdit) error { handler.wantsText = false; return nil },
			text:  func(text []byte) error { texts = append(texts, string(text)); return nil },
		}
		expectRewrite(t, `<n k="1">hello</n><m>no</m>`, handler, `<n k="2">hello</n><m>no</m>`, size)
		if strings.Join(texts, "|") != "hello" {
			t.Fatalf("size %d: %q", size, texts)
		}
		var around []string
		var withInsert *xmlRewriteHandler
		withInsert = &xmlRewriteHandler{
			open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
				if string(name) == "n" {
					edit.insertBefore("<b/>")
					withInsert.wantsText = true
				}
				return nil
			},
			close: func([]byte, *xmlTagEdit) error { withInsert.wantsText = false; return nil },
			text:  func(text []byte) error { around = append(around, string(text)); return nil },
		}
		runRewrite(t, `<n>hello</n><m>no</m>`, withInsert, size)
		if strings.Join(around, "|") != "hello" {
			t.Fatalf("size %d: %q", size, around)
		}
	}
}

func TestWantsTextClearedInCloseStopsTheNextText(t *testing.T) {
	for _, size := range []int{1, 3, 1 << 20} {
		var texts []string
		var handler *xmlRewriteHandler
		handler = &xmlRewriteHandler{
			wantsText: true,
			close: func(name []byte, edit *xmlTagEdit) error {
				if string(name) == "a" {
					handler.wantsText = false
					edit.insertAfter("<z/>")
				}
				return nil
			},
			text: func(text []byte) error { texts = append(texts, string(text)); return nil },
		}
		expectRewrite(t, `<r><a>one</a>two<b>three</b></r>`, handler, `<r><a>one</a><z/>two<b>three</b></r>`, size)
		if strings.Join(texts, "|") != "one" {
			t.Fatalf("size %d: %q", size, texts)
		}
		var plain []string
		var other *xmlRewriteHandler
		other = &xmlRewriteHandler{
			wantsText: true,
			close: func(name []byte, _ *xmlTagEdit) error {
				if string(name) == "a" {
					other.wantsText = false
				}
				return nil
			},
			text: func(text []byte) error { plain = append(plain, string(text)); return nil },
		}
		runRewrite(t, `<r><a>one</a>two</r>`, other, size)
		if strings.Join(plain, "|") != "one" {
			t.Fatalf("size %d: %q", size, plain)
		}
	}
}

func TestInsertBeforeInCloseGivesTheSameResultForAnEmptyElementInBothForms(t *testing.T) {
	handler := &xmlRewriteHandler{close: func(name []byte, edit *xmlTagEdit) error {
		if string(name) == "sheetData" {
			edit.insertBefore("<row/>")
		}
		return nil
	}}
	for _, size := range []int{1, 3, 1 << 20} {
		expectRewrite(t, `<w><sheetData/></w>`, handler, `<w><sheetData><row/></sheetData></w>`, size)
		expectRewrite(t, `<w><sheetData></sheetData></w>`, handler, `<w><sheetData><row/></sheetData></w>`, size)
		expectRewrite(t, `<w><x:sheetData a="1" /></w>`, handler, `<w><x:sheetData a="1" ><row/></x:sheetData></w>`, size)
		expectRewrite(t, `<w><sheetData a="1" /></w>`, handler, `<w><sheetData a="1" ><row/></sheetData></w>`, size)
		expectRewrite(t, `<w><sheetData><c/></sheetData></w>`, handler, `<w><sheetData><c/><row/></sheetData></w>`, size)
	}
}

func TestAnEditedEmptyElementWithInsertBeforeInCloseExpandsAndKeepsBothInsertAfterParts(t *testing.T) {
	open := func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) == "s" {
			edit.setAttribute("k", "2", false)
			edit.insertBefore("<o1/>")
			edit.insertAfter("<a1/>")
		}
		return nil
	}
	handler := &xmlRewriteHandler{open: open, close: func(name []byte, edit *xmlTagEdit) error {
		if string(name) == "s" {
			edit.insertBefore("<b2/>")
			edit.insertAfter("<a2/>")
		}
		return nil
	}}
	noBefore := &xmlRewriteHandler{open: open, close: func(name []byte, edit *xmlTagEdit) error {
		if string(name) == "s" {
			edit.insertAfter("<a2/>")
		}
		return nil
	}}
	for _, size := range []int{1, 3, 1 << 20} {
		expectRewrite(t, `<w><s k="1"/></w>`, handler, `<w><o1/><s k="2"><a1/><b2/></s><a2/></w>`, size)
		expectRewrite(t, `<w><s k="1"/></w>`, noBefore, `<w><o1/><s k="2"/><a1/><a2/></w>`, size)
		expectRewrite(t, `<w><s k="1"></s></w>`, handler, `<w><o1/><s k="2"><a1/><b2/></s><a2/></w>`, size)
	}
}

func TestAnUnprefixedAttributeWinsOverAPrefixedOneWithTheSameLocalName(t *testing.T) {
	var seen []string
	handler := &xmlRewriteHandler{open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) != "c" {
			return nil
		}
		value, found := attributes.get("r")
		if !found {
			value = []byte("-")
		}
		seen = append(seen, string(value))
		edit.setAttribute("r", "Z9", false)
		return nil
	}}
	expectRewrite(t, `<c x:r="A1" r="B2"/>`, handler, `<c x:r="A1" r="Z9"/>`, 1<<20)
	expectRewrite(t, `<c r="B2" x:r="A1"/>`, handler, `<c r="Z9" x:r="A1"/>`, 1<<20)
	expectRewrite(t, `<c x:r="A1"/>`, handler, `<c x:r="Z9"/>`, 1<<20)
	if strings.Join(seen, ",") != "B2,B2,A1" {
		t.Fatalf("%v", seen)
	}
	remove := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) == "c" {
			edit.removeAttribute("r", false)
		}
		return nil
	}}
	expectRewrite(t, `<c x:r="A1" r="B2"/>`, remove, `<c x:r="A1"/>`, 1<<20)
}

func TestAnEditWithThePrefixedChoiceGoesToThePrefixedAttributeFirst(t *testing.T) {
	var seen []string
	handler := &xmlRewriteHandler{open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) != "sheet" {
			return nil
		}
		value, found := attributes.getPrefixed("id")
		if !found {
			value = []byte("-")
		}
		seen = append(seen, string(value))
		edit.setAttribute("id", "rId9", true)
		return nil
	}}
	expectRewrite(t, `<sheet id="rId2" r:id="rId1"/>`, handler, `<sheet id="rId2" r:id="rId9"/>`, 1<<20)
	expectRewrite(t, `<sheet r:id="rId1" id="rId2"/>`, handler, `<sheet r:id="rId9" id="rId2"/>`, 1<<20)
	expectRewrite(t, `<sheet id="rId2"/>`, handler, `<sheet id="rId9"/>`, 1<<20)
	if strings.Join(seen, ",") != "rId1,rId1,rId2" {
		t.Fatalf("%v", seen)
	}
	remove := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) == "sheet" {
			edit.removeAttribute("id", true)
		}
		return nil
	}}
	expectRewrite(t, `<sheet id="rId2" r:id="rId1"/>`, remove, `<sheet id="rId2"/>`, 1<<20)
}

func TestRawTagReturnsTheTagTextAsItIsInTheInput(t *testing.T) {
	var tags []string
	handler := &xmlRewriteHandler{
		open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
			if string(name) == "c" || string(name) == "e" {
				tags = append(tags, string(edit.rawTag()))
			}
			return nil
		},
		close: func(name []byte, edit *xmlTagEdit) error {
			if string(name) == "e" {
				tags = append(tags, string(edit.rawTag()))
			}
			return nil
		},
	}
	xml := "<w><c  r=\"A1\"\n s='2'>t</c><e a=\"1\"/><e></e></w>"
	want := []string{"<c  r=\"A1\"\n s='2'>", `<e a="1"/>`, `<e a="1"/>`, `<e>`, `</e>`}
	for _, size := range []int{1, 3, 1 << 20} {
		tags = nil
		expectRewrite(t, xml, handler, xml, size)
		if !slices.Equal(tags, want) {
			t.Fatalf("size %d: %q", size, tags)
		}
	}
}

func TestRawTagIsTheUnchangedTextForAnEditedTagAndForAHeldBackSelfClosingTag(t *testing.T) {
	var seen []string
	handler := &xmlRewriteHandler{
		open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
			if string(name) != "s" {
				return nil
			}
			seen = append(seen, string(edit.rawTag()))
			edit.setAttribute("k", "2", false)
			edit.insertAfter("<a/>")
			seen = append(seen, string(edit.rawTag()))
			return nil
		},
		close: func(name []byte, edit *xmlTagEdit) error {
			if string(name) == "s" {
				edit.insertBefore("<b/>")
			}
			return nil
		},
	}
	expectRewrite(t, `<w><s k="1"/></w>`, handler, `<w><s k="2"><a/><b/></s></w>`, 1<<20)
	if strings.Join(seen, ",") != `<s k="1"/>,<s k="1"/>` {
		t.Fatalf("%v", seen)
	}
}

func TestTagAroundSplitsTheTagAroundTheValueOfOneAttribute(t *testing.T) {
	var parts []string
	handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) == "c" {
			prefix, suffix := edit.tagAround("r")
			parts = append(parts, prefix+"|"+suffix)
		}
		return nil
	}}
	runRewrite(t, `<w><c s="1" r="A1" t="n"/><c s="1"/><c s="1" ></c></w>`, handler, 1<<20)
	want := []string{`<c s="1" r="|" t="n"/>`, `<c s="1" r="|"/>`, `<c s="1"  r="|">`}
	if !slices.Equal(parts, want) {
		t.Fatalf("%q", parts)
	}
}

func TestPauseBeforeWritesAtTheTagAndTheTagFollows(t *testing.T) {
	xml := `<w><row r="1"><c/></row><row r="2"><c/></row><row r="3"/></w>`
	for _, size := range []int{1, 2, 7, 1 << 20} {
		calls := 0
		handler := &xmlRewriteHandler{open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
			if string(name) == "row" && attributeText(attributes, "r") == "2" {
				edit.pauseBefore(func(output io.Writer) error {
					calls++
					_, err := io.WriteString(output, "<mid/>")
					return err
				})
			}
			return nil
		}}
		expectRewrite(t, xml, handler, `<w><row r="1"><c/></row><mid/><row r="2"><c/></row><row r="3"/></w>`, size)
		if calls != 1 {
			t.Fatalf("size %d: %d calls", size, calls)
		}
	}
}

func TestPauseBeforeOnASelfClosingTagAndOnAnEndTagKeepsTheTagAfterTheWrittenText(t *testing.T) {
	xml := `<w><sheetData><e a="1"/><x/></sheetData></w>`
	for _, size := range []int{1, 4, 1 << 20} {
		count := 0
		write := func(output io.Writer) error {
			count++
			_, err := io.WriteString(output, fmt.Sprintf("<p%d/>", count))
			return err
		}
		handler := &xmlRewriteHandler{
			open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
				if string(name) == "e" {
					edit.pauseBefore(write)
				}
				return nil
			},
			close: func(name []byte, edit *xmlTagEdit) error {
				if string(name) == "sheetData" {
					edit.pauseBefore(write)
				}
				return nil
			},
		}
		expectRewrite(t, xml, handler, `<w><sheetData><p1/><e a="1"/><x/><p2/></sheetData></w>`, size)
	}
}

func TestASelfClosingTagWithAnAttributeEditStillWaitsForItsCloseWithPauseBeforeOnTheNextTag(t *testing.T) {
	handler := &xmlRewriteHandler{
		open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
			switch string(name) {
			case "e":
				edit.setAttribute("a", "2", false)
			case "n":
				edit.pauseBefore(func(output io.Writer) error {
					_, err := io.WriteString(output, "<mid/>")
					return err
				})
			}
			return nil
		},
		close: func(name []byte, edit *xmlTagEdit) error {
			if string(name) == "e" {
				edit.insertBefore("<in/>")
			}
			return nil
		},
	}
	expectRewrite(t, `<w><e a="1"/><n/></w>`, handler, `<w><e a="2"><in/></e><mid/><n/></w>`, 1, 5, 1<<20)
}

func TestPauseBeforeOnASelfClosingTagThatWasEditedBeforeWritesTheEditedTagFirst(t *testing.T) {
	handler := &xmlRewriteHandler{
		open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
			if string(name) == "e" {
				edit.setAttribute("a", "2", false)
			}
			return nil
		},
		close: func(name []byte, edit *xmlTagEdit) error {
			if string(name) == "e" {
				edit.pauseBefore(func(output io.Writer) error {
					_, err := io.WriteString(output, "<mid/>")
					return err
				})
			}
			return nil
		},
	}
	expectRewrite(t, `<w><e a="1"/><n/></w>`, handler, `<w><e a="2"/><mid/><n/></w>`, 1, 5, 1<<20)
}

const heldXML = `<r><c r="A1" t="str" s="1"> <f>x</f><v>1</v></c><c r="B1" t="str"><v>keep</v></c><c r="C1" t="b"/><c r="D1" t="e"></c></r>`

func heldHandler() *xmlRewriteHandler {
	inFormula := false
	return &xmlRewriteHandler{open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
		switch string(name) {
		case "c":
			inFormula = false
			if _, found := attributes.get("t"); found {
				edit.holdForChild()
			}
		case "f":
			inFormula = true
			edit.removeHeldAttribute("t")
		case "v":
			if inFormula {
				edit.drop()
			}
		}
		return nil
	}}
}

func TestHoldForChildLetsTheNextTagRemoveAnAttributeOfTheHeldTagForEveryBlockSize(t *testing.T) {
	want := `<r><c r="A1" s="1"> <f>x</f></c><c r="B1" t="str"><v>keep</v></c><c r="C1" t="b"/><c r="D1" t="e"></c></r>`
	for _, size := range []int{1, 2, 3, 5, 7, 16, 1 << 20} {
		expectRewrite(t, heldXML, heldHandler(), want, size)
	}
}

func TestHoldForChildWithEditsOfTheSameTagKeepsTheAttributeEditsAndTheTextBetweenTheTags(t *testing.T) {
	handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		switch string(name) {
		case "c":
			edit.setAttribute("r", "Z9", false)
			edit.holdForChild()
		case "f":
			edit.removeHeldAttribute("t")
		}
		return nil
	}}
	expectRewrite(t, "<r><c r=\"A1\" t=\"str\">\n  <f>x</f></c></r>", handler, "<r><c r=\"Z9\">\n  <f>x</f></c></r>", 1, 4, 1<<20)
}

func TestAHandlerErrorStopsTheRewriteAndComesBack(t *testing.T) {
	stop := errors.New("stop here")
	handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, _ *xmlTagEdit) error {
		if string(name) == "b" {
			return stop
		}
		return nil
	}}
	if err := rewriteFailure(`<a><b/></a>`, handler); !errors.Is(err, stop) {
		t.Fatalf("got %v", err)
	}
	pause := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) == "b" {
			edit.pauseBefore(func(io.Writer) error { return stop })
		}
		return nil
	}}
	if err := rewriteFailure(`<a><b/></a>`, pause); !errors.Is(err, stop) {
		t.Fatalf("pause: got %v", err)
	}
}

type rewriterBrokenOutput struct {
	after int
	err   error
}

func (f *rewriterBrokenOutput) Write(chunk []byte) (int, error) {
	if f.after < len(chunk) {
		return 0, f.err
	}
	f.after -= len(chunk)
	return len(chunk), nil
}

func TestAnOutputErrorStopsTheRewriteAndComesBack(t *testing.T) {
	broken := errors.New("disk full")
	var xml strings.Builder
	xml.WriteString("<r>")
	for index := 0; index < 20000; index++ {
		xml.WriteString(`<c r="A1"><v>1</v></c>`)
	}
	xml.WriteString("</r>")
	handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		if string(name) == "c" {
			edit.setAttribute("s", "1", false)
		}
		return nil
	}}
	err := runRewriteWith(xml.String(), handler, 4096, &rewriterBrokenOutput{after: 100000, err: broken})
	if !errors.Is(err, broken) {
		t.Fatalf("got %v", err)
	}
}

func TestTheRewriterKeepsOnlyABoundedWindow(t *testing.T) {
	var xml strings.Builder
	xml.WriteString("<r>")
	for index := 0; index < 200000; index++ {
		xml.WriteString(`<c r="A1"><v>1</v></c>`)
	}
	xml.WriteString("</r>")
	handler := &xmlRewriteHandler{}
	rewriter := newXMLRewriter(handler, "big.xml", io.Discard)
	if err := rewriter.run(&blockReader{data: []byte(xml.String()), size: 65536}); err != nil {
		t.Fatal(err)
	}
	if cap(rewriter.window) > 1<<20 {
		t.Fatalf("the window grew to %d bytes", cap(rewriter.window))
	}
}

func TestRewriterWithNoEditsGivesTheInputForEveryBlockSizeFrom1To200(t *testing.T) {
	for size := 1; size <= 200; size++ {
		if got := runRewrite(t, rewriterSample, &xmlRewriteHandler{}, size); got != rewriterSample {
			t.Fatalf("size %d differs", size)
		}
	}
}

func heldXMLWith(filler string) string {
	return `<r><c r="A1" t="str">` + filler + `<f>x</f></c></r>`
}

func TestHoldForChildRefusesMoreThan4MiBOfCharactersAfterTheHeldTagForEveryBlockSize(t *testing.T) {
	filler := strings.Repeat("<!--x-->", 4194304/8+1)
	for _, size := range []int{997, 4096, 65536, 1 << 20} {
		var output bytes.Buffer
		err := runRewriteWith(heldXMLWith(filler), heldHandler(), size, &output)
		var failure *ReadError
		if !errors.As(err, &failure) || failure.Code != CodeLimit || !strings.Contains(failure.Message, "more than 4194304 characters after a held tag") {
			t.Fatalf("size %d: %v", size, err)
		}
	}
}

func TestHoldForChildRefusesALongRunOfTextAfterTheHeldTagThatNeverEnds(t *testing.T) {
	source := `<r><c r="A1" t="str">` + strings.Repeat("<!--x-->", 4194304/8+1)
	for _, size := range []int{4096, 65536} {
		var output bytes.Buffer
		err := runRewriteWith(source, heldHandler(), size, &output)
		var failure *ReadError
		if !errors.As(err, &failure) || failure.Code != CodeLimit {
			t.Fatalf("size %d: %v", size, err)
		}
	}
}

func TestHoldForChildAcceptsTheLimitCountedInCharactersAndNotBytes(t *testing.T) {
	filler := strings.Repeat("<!--"+strings.Repeat("日", 100)+"-->", 14000)
	want := `<r><c r="A1">` + filler + `<f>x</f></c></r>`
	for _, size := range []int{997, 65536, 1 << 18} {
		expectRewrite(t, heldXMLWith(filler), heldHandler(), want, size)
	}
}

func TestHoldForChildCountsEachCharacterOutsideTheBasicPlaneAsTwoUnits(t *testing.T) {
	filler := strings.Repeat("<!--"+strings.Repeat("\U0001F600", 100)+"-->", 21000)
	var output bytes.Buffer
	err := runRewriteWith(heldXMLWith(filler), heldHandler(), 65536, &output)
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Code != CodeLimit {
		t.Fatalf("%v", err)
	}
}

func TestTagEditMethodsOutsideAnEventGiveNothingAndDoNotPanic(t *testing.T) {
	var saved *xmlTagEdit
	handler := &xmlRewriteHandler{
		wantsText: true,
		open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
			saved = edit
			if string(name) == "a" && len(edit.rawTag()) == 0 {
				return errors.New("no tag inside the event")
			}
			return nil
		},
		text: func(_ []byte) error {
			before, after := saved.tagAround("x")
			if saved.rawTag() != nil || before != "" || after != "" {
				return errors.New("a tag outside an event")
			}
			return nil
		},
	}
	for _, size := range []int{1, 3, 1 << 20} {
		var output bytes.Buffer
		if err := runRewriteWith(`<r><a x="1">text</a>tail</r>`, handler, size, &output); err != nil {
			t.Fatalf("size %d: %v", size, err)
		}
	}
	if saved.rawTag() != nil {
		t.Fatal("rawTag after the run")
	}
	before, after := saved.tagAround("x")
	if before != "" || after != "" {
		t.Fatal("tagAround after the run")
	}
}

func TestPauseBeforeWithDropWritesAtTheTagAndDropsTheElement(t *testing.T) {
	for _, size := range []int{1, 2, 5, 1 << 20} {
		calls := 0
		handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
			if string(name) == "n" {
				edit.pauseBefore(func(output io.Writer) error {
					calls++
					_, err := io.WriteString(output, "<mid/>")
					return err
				})
				edit.drop()
			}
			return nil
		}}
		expectRewrite(t, `<w><n>x</n></w>`, handler, `<w><mid/></w>`, size)
		expectRewrite(t, `<w><n a="1"><n>y</n></n><k/></w>`, handler, `<w><mid/><k/></w>`, size)
		expectRewrite(t, `<w><n/><k/></w>`, handler, `<w><mid/><k/></w>`, size)
		if calls != 3 {
			t.Fatalf("size %d: %d calls", size, calls)
		}
	}
}

func keepHeldHandler() *xmlRewriteHandler {
	seenFormula := false
	return &xmlRewriteHandler{open: func(name []byte, attributes *xmlAttributes, edit *xmlTagEdit) error {
		switch string(name) {
		case "c":
			seenFormula = false
			if _, found := attributes.get("t"); found {
				edit.holdForChild()
			}
		case "v":
			if !seenFormula {
				edit.keepHeld()
			}
		case "f":
			seenFormula = true
			edit.removeHeldAttribute("t")
			edit.dropHeld()
		}
		return nil
	}, close: func(name []byte, edit *xmlTagEdit) error {
		if string(name) == "v" && !seenFormula {
			edit.keepHeld()
		}
		return nil
	}}
}

func TestKeepHeldAndDropHeldDropACachedValueBeforeItsFormulaForEveryBlockSize(t *testing.T) {
	xml := `<r><c r="A1" t="str"><v>old</v><f>B5</f></c><c r="B1" t="str"> <v>old</v> <!-- n --> <f>B5</f></c><c r="D1" t="str"><v>keep</v></c><c r="E1" t="b"><f>1</f><v>1</v></c></r>`
	want := `<r><c r="A1"><f>B5</f></c><c r="B1"><f>B5</f></c><c r="D1" t="str"><v>keep</v></c><c r="E1"><f>1</f><v>1</v></c></r>`
	for _, size := range []int{1, 2, 3, 7, 64, 1 << 20} {
		expectRewrite(t, xml, keepHeldHandler(), want, size)
	}
}

func TestKeepHeldRefusesMoreThanTheHeldLimitAndWorksWithManyEvents(t *testing.T) {
	filler := strings.Repeat("<v>x</v>", 4194304/8+1)
	for _, size := range []int{997, 65536} {
		err := runRewriteWith(heldXMLWith(filler), keepHeldHandler(), size, io.Discard)
		var failure *ReadError
		if !errors.As(err, &failure) || failure.Code != CodeLimit || !strings.Contains(failure.Message, "after a held tag") {
			t.Fatalf("size %d: %v", size, err)
		}
	}
}

func TestAnOutputErrorStopsTheScanAtOnce(t *testing.T) {
	broken := errors.New("disk full")
	input := "<r>" + strings.Repeat(`<c r="A1"><v>1</v></c>`, 200000) + "</r>"
	calls := 0
	handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
		calls++
		edit.setAttribute("s", "1", false)
		return nil
	}}
	err := runRewriteWith(input, handler, 4096, &rewriterBrokenOutput{after: 0, err: broken})
	if !errors.Is(err, broken) {
		t.Fatalf("got %v", err)
	}
	if calls > 20000 {
		t.Fatalf("%d handler calls after the output failed", calls)
	}
}

func TestTransformContentRefusesAMaxUnitsBelowOne(t *testing.T) {
	for _, limit := range []int{0, -1} {
		handler := &xmlRewriteHandler{open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
			edit.transformContent(func(text string) (string, error) { return text, nil }, limit)
			return nil
		}}
		if err := rewriteFailure(`<a>x</a>`, handler); !errors.Is(err, errMaxUnitsNotPositive) {
			t.Fatalf("%d: %v", limit, err)
		}
	}
}

func TestRewriterPauseAfterTagWritesAfterTheTag(t *testing.T) {
	handler := &xmlRewriteHandler{
		open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
			if string(name) == "a" {
				edit.pauseAfterTag(func(output io.Writer) error {
					_, err := io.WriteString(output, "[open]")
					return err
				})
			}
			return nil
		},
		close: func(name []byte, edit *xmlTagEdit) error {
			if string(name) == "b" {
				edit.pauseAfterTag(func(output io.Writer) error {
					_, err := io.WriteString(output, "[close]")
					return err
				})
			}
			return nil
		},
	}
	var output strings.Builder
	if err := rewriteXML(strings.NewReader(`<r><a x="1"> <b/> </a><b></b></r>`), handler, "part.xml", &output); err != nil {
		t.Fatal(err)
	}
	if want := `<r><a x="1">[open] <b/>[close] </a><b></b>[close]</r>`; output.String() != want {
		t.Fatalf("got %s, want %s", output.String(), want)
	}
}

var pauseSizes = []int{1, 2, 3, 7, 1 << 20}

func pauseWriter(text string) func(output io.Writer) error {
	return func(output io.Writer) error {
		_, err := io.WriteString(output, text)
		return err
	}
}

func pauseHandler(onOpen, onClose func(name string, edit *xmlTagEdit)) *xmlRewriteHandler {
	return &xmlRewriteHandler{
		open: func(name []byte, _ *xmlAttributes, edit *xmlTagEdit) error {
			if onOpen != nil {
				onOpen(string(name), edit)
			}
			return nil
		},
		close: func(name []byte, edit *xmlTagEdit) error {
			if onClose != nil {
				onClose(string(name), edit)
			}
			return nil
		},
	}
}

func TestPauseAfterTagGivesTheRightOutputOrANamedErrorForEveryCombination(t *testing.T) {
	pause := pauseWriter("[x]")
	atA := func(action func(edit *xmlTagEdit)) func(name string, edit *xmlTagEdit) {
		return func(name string, edit *xmlTagEdit) {
			if name == "a" {
				action(edit)
				edit.pauseAfterTag(pause)
			}
		}
	}
	atB := func(action func(edit *xmlTagEdit)) func(name string, edit *xmlTagEdit) {
		return func(name string, edit *xmlTagEdit) {
			if name == "b" {
				action(edit)
				edit.pauseAfterTag(pause)
			}
		}
	}
	nothing := func(*xmlTagEdit) {}
	replaceInB := func(name string, edit *xmlTagEdit) {
		if name == "b" {
			edit.replaceContent("n")
		}
	}
	dropB := func(name string, edit *xmlTagEdit) {
		if name == "b" {
			edit.drop()
		}
	}
	cases := []struct {
		name    string
		xml     string
		onOpen  func(name string, edit *xmlTagEdit)
		onClose func(name string, edit *xmlTagEdit)
		want    string
		failure error
	}{
		{name: "self-closing plain", xml: `<r><a/></r>`, onOpen: atA(nothing), want: `<r><a/>[x]</r>`},
		{name: "self-closing set", xml: `<r><a/></r>`, onOpen: atA(func(e *xmlTagEdit) { e.setAttribute("k", "1", false) }), failure: errPauseAfterDeferred},
		{name: "self-closing before", xml: `<r><a/></r>`, onOpen: atA(func(e *xmlTagEdit) { e.insertBefore("<i/>") }), failure: errPauseWithInsertBefore},
		{name: "self-closing after", xml: `<r><a/></r>`, onOpen: atA(func(e *xmlTagEdit) { e.insertAfter("<i/>") }), failure: errPauseWithInsertAfter},
		{name: "open set", xml: `<r><a>t</a></r>`, onOpen: atA(func(e *xmlTagEdit) { e.setAttribute("k", "1", false) }), want: `<r><a k="1">[x]t</a></r>`},
		{name: "open before", xml: `<r><a>t</a></r>`, onOpen: atA(func(e *xmlTagEdit) { e.insertBefore("<i/>") }), failure: errPauseWithInsertBefore},
		{name: "open after", xml: `<r><a>t</a></r>`, onOpen: atA(func(e *xmlTagEdit) { e.insertAfter("<i/>") }), failure: errPauseWithInsertAfter},
		{name: "open drop", xml: `<r><a>t<c/></a></r>`, onOpen: atA(func(e *xmlTagEdit) { e.drop() }), want: `<r>[x]</r>`},
		{name: "self-closing drop", xml: `<r><a/></r>`, onOpen: atA(func(e *xmlTagEdit) { e.drop() }), want: `<r>[x]</r>`},
		{name: "open replace", xml: `<r><a>t</a></r>`, onOpen: atA(func(e *xmlTagEdit) { e.replaceContent("n") }), failure: errPauseWithContentEdit},
		{name: "self-closing replace", xml: `<r><a/></r>`, onOpen: atA(func(e *xmlTagEdit) { e.replaceContent("n") }), failure: errPauseWithContentEdit},
		{name: "open held", xml: `<r><a>t<b/></a></r>`, onOpen: atA(func(e *xmlTagEdit) { e.holdForChild() }), failure: errPauseWithHeldEdit},
		{name: "open drop held", xml: `<r><a>t</a></r>`, onOpen: atA(func(e *xmlTagEdit) { e.dropHeld() }), failure: errPauseWithHeldEdit},
		{name: "open remove held attribute", xml: `<r><a>t</a></r>`, onOpen: atA(func(e *xmlTagEdit) { e.removeHeldAttribute("t") }), failure: errPauseWithHeldEdit},
		{name: "open keep held", xml: `<r><a>t</a></r>`, onOpen: atA(func(e *xmlTagEdit) { e.keepHeld() }), failure: errPauseWithHeldEdit},
		{
			name: "child open while held and kept", xml: `<r><a><b/></a></r>`,
			onOpen: func(name string, edit *xmlTagEdit) {
				if name == "a" {
					edit.holdForChild()
				}
				if name == "b" {
					edit.keepHeld()
					edit.pauseAfterTag(pause)
				}
			},
			failure: errPauseWithHeldEdit,
		},
		{
			name: "child open while held and released", xml: `<r><a t="1"><b/></a></r>`,
			onOpen: func(name string, edit *xmlTagEdit) {
				if name == "a" {
					edit.holdForChild()
				}
				if name == "b" {
					edit.removeHeldAttribute("t")
					edit.pauseAfterTag(pause)
				}
			},
			failure: errPauseWithHeldEdit,
		},
		{
			name: "close while held and kept", xml: `<r><a><b></b></a></r>`,
			onOpen: func(name string, edit *xmlTagEdit) {
				if name == "a" {
					edit.holdForChild()
				}
				if name == "b" {
					edit.keepHeld()
				}
			},
			onClose: func(name string, edit *xmlTagEdit) {
				if name == "b" {
					edit.keepHeld()
					edit.pauseAfterTag(pause)
				}
			},
			failure: errPauseWithHeldEdit,
		},
		{name: "close plain", xml: `<r><b>t</b></r>`, onClose: atB(nothing), want: `<r><b>t</b>[x]</r>`},
		{name: "close self-closing", xml: `<r><b/></r>`, onClose: atB(nothing), want: `<r><b/>[x]</r>`},
		{name: "close self-closing edited at open", xml: `<r><b/></r>`, onOpen: atB(func(e *xmlTagEdit) { e.setAttribute("k", "1", false) }), failure: errPauseAfterDeferred},
		{
			name: "close self-closing edited at open and paused at close", xml: `<r><b/></r>`,
			onOpen: func(name string, edit *xmlTagEdit) {
				if name == "b" {
					edit.setAttribute("k", "1", false)
				}
			},
			onClose: atB(nothing),
			want:    `<r><b k="1"/>[x]</r>`,
		},
		{name: "close insert before", xml: `<r><b>t</b></r>`, onClose: atB(func(e *xmlTagEdit) { e.insertBefore("<i/>") }), failure: errPauseWithInsertBefore},
		{name: "close insert after", xml: `<r><b>t</b></r>`, onClose: atB(func(e *xmlTagEdit) { e.insertAfter("<i/>") }), failure: errPauseWithInsertAfter},
		{
			name: "self-closing set and pause at open, insertBefore at close", xml: `<r><b/></r>`,
			onOpen: func(name string, edit *xmlTagEdit) {
				if name == "b" {
					edit.setAttribute("k", "1", false)
					edit.pauseBefore(pause)
				}
			},
			onClose: func(name string, edit *xmlTagEdit) {
				if name == "b" {
					edit.insertBefore("<i/>")
				}
			},
			want: `<r>[x]<b k="1"><i/></b></r>`,
		},
		{
			name: "close of replaced content", xml: `<r><b>t</b></r>`,
			onOpen:  func(name string, edit *xmlTagEdit) { replaceInB(name, edit) },
			onClose: atB(nothing),
			want:    `<r><b>n</b>[x]</r>`,
		},
		{
			name: "close of replaced self-closing", xml: `<r><b/></r>`,
			onOpen:  func(name string, edit *xmlTagEdit) { replaceInB(name, edit) },
			onClose: atB(nothing),
			want:    `<r><b>n</b>[x]</r>`,
		},
		{
			name: "close of dropped element", xml: `<r><b>t</b></r>`,
			onOpen:  func(name string, edit *xmlTagEdit) { dropB(name, edit) },
			onClose: atB(nothing),
			want:    `<r></r>`,
		},
		{
			name: "pauseBefore at the close of replaced content", xml: `<r><b>t</b></r>`,
			onOpen: func(name string, edit *xmlTagEdit) { replaceInB(name, edit) },
			onClose: func(name string, edit *xmlTagEdit) {
				edit.pauseBefore(pause)
			},
			failure: errPauseBeforeAtEndEdit,
		},
	}
	for _, test := range cases {
		for _, size := range pauseSizes {
			var output bytes.Buffer
			handler := pauseHandler(test.onOpen, test.onClose)
			err := runRewriteWith(test.xml, handler, size, &output)
			if test.failure != nil {
				if !errors.Is(err, test.failure) {
					t.Fatalf("%s size %d: got %v, want %v", test.name, size, err, test.failure)
				}
				continue
			}
			if err != nil || output.String() != test.want {
				t.Fatalf("%s size %d: got %q (%v), want %q", test.name, size, output.String(), err, test.want)
			}
		}
	}
}

func TestPauseBeforeKeepsTheOtherEditsOfTheSameTagAndRefusesContentEdits(t *testing.T) {
	pause := pauseWriter("[x]")
	cases := []struct {
		name    string
		xml     string
		edit    func(edit *xmlTagEdit)
		want    string
		failure error
	}{
		{name: "set", xml: `<r><a>t</a></r>`, edit: func(e *xmlTagEdit) { e.setAttribute("k", "1", false) }, want: `<r>[x]<a k="1">t</a></r>`},
		{name: "set on self-closing", xml: `<r><a/></r>`, edit: func(e *xmlTagEdit) { e.setAttribute("k", "1", false) }, want: `<r>[x]<a k="1"/></r>`},
		{name: "before", xml: `<r><a>t</a></r>`, edit: func(e *xmlTagEdit) { e.insertBefore("<i/>") }, failure: errPauseWithInsertBefore},
		{name: "after", xml: `<r><a>t</a></r>`, edit: func(e *xmlTagEdit) { e.insertAfter("<i/>") }, failure: errPauseWithInsertAfter},
		{name: "hold", xml: `<r><a>t</a></r>`, edit: func(e *xmlTagEdit) { e.holdForChild() }, failure: errPauseWithHeldEdit},
		{name: "keep held", xml: `<r><a>t</a></r>`, edit: func(e *xmlTagEdit) { e.keepHeld() }, failure: errPauseWithHeldEdit},
		{name: "drop held", xml: `<r><a>t</a></r>`, edit: func(e *xmlTagEdit) { e.dropHeld() }, failure: errPauseWithHeldEdit},
		{name: "remove held attribute", xml: `<r><a>t</a></r>`, edit: func(e *xmlTagEdit) { e.removeHeldAttribute("t") }, failure: errPauseWithHeldEdit},
		{name: "remove", xml: `<r><a k="1">t</a></r>`, edit: func(e *xmlTagEdit) { e.removeAttribute("k", false) }, want: `<r>[x]<a>t</a></r>`},
		{name: "drop", xml: `<r><a k="1">t</a></r>`, edit: func(e *xmlTagEdit) { e.drop() }, want: `<r>[x]</r>`},
		{name: "replace", xml: `<r><a>t</a></r>`, edit: func(e *xmlTagEdit) { e.replaceContent("n") }, failure: errPauseWithContentEdit},
		{
			name: "transform", xml: `<r><a>t</a></r>`,
			edit:    func(e *xmlTagEdit) { e.transformContent(func(text string) (string, error) { return text, nil }, 10) },
			failure: errPauseWithContentEdit,
		},
	}
	for _, test := range cases {
		handler := pauseHandler(func(name string, edit *xmlTagEdit) {
			if name == "a" {
				test.edit(edit)
				edit.pauseBefore(pause)
			}
		}, nil)
		for _, size := range pauseSizes {
			var output bytes.Buffer
			err := runRewriteWith(test.xml, handler, size, &output)
			if test.failure != nil {
				if !errors.Is(err, test.failure) {
					t.Fatalf("%s size %d: %v", test.name, size, err)
				}
				continue
			}
			if err != nil || output.String() != test.want {
				t.Fatalf("%s size %d: got %q (%v), want %q", test.name, size, output.String(), err, test.want)
			}
		}
	}
	handler := pauseHandler(nil, func(name string, edit *xmlTagEdit) {
		if name == "a" {
			edit.insertBefore("<i/>")
			edit.pauseBefore(pause)
		}
	})
	if err := rewriteFailure(`<r><a>t</a></r>`, handler); !errors.Is(err, errPauseWithInsertBefore) {
		t.Fatal(err)
	}
}
