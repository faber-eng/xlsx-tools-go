package xlsx

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

const (
	probeTable    = "urn:table"
	probeOffice   = "urn:office"
	probeCalcext  = "urn:calcext"
	probeDeclared = `xmlns:t="` + probeTable + `" xmlns:o="` + probeOffice + `" xmlns:c="` + probeCalcext + `"`
)

var probeNamespaces = []string{probeTable, probeOffice, probeCalcext}

type probeSpan struct {
	start, end int64
}

type probeRecorder struct {
	scanner   *namespaceScanner
	skip      string
	useSkip   bool
	events    []string
	scope     *namespaceScope
	skipped   []probeSpan
	skipStart int64
	skipDepth int
	depth     int
}

func newProbeRecorder(skip string, useSkip bool) *probeRecorder {
	return &probeRecorder{skip: skip, useSkip: useSkip, skipStart: -1}
}

func (r *probeRecorder) wantsText() bool {
	return true
}

func (r *probeRecorder) open(name []byte, attributes *namespaceAttributes) error {
	r.depth++
	if r.skipStart != -1 {
		return nil
	}
	event := fmt.Sprintf("<%d:%s", r.scanner.elementSpace, name)
	for index := 0; index < attributes.count; index++ {
		event += fmt.Sprintf(" %d:%s=%s", attributes.spaces[index], attributes.names[index], attributes.values[index])
	}
	r.events = append(r.events, event)
	if string(name) != r.skip {
		return nil
	}
	if r.scope == nil {
		scope := r.scanner.outerScope()
		r.scope = &scope
	}
	r.skipStart = r.scanner.tokenStart()
	r.skipDepth = r.depth
	if r.useSkip {
		r.scanner.skipElement()
	}
	return nil
}

func (r *probeRecorder) text(text []byte) error {
	if r.skipStart != -1 {
		return nil
	}
	if last := len(r.events) - 1; last >= 0 && strings.HasPrefix(r.events[last], "t:") {
		r.events[last] += string(text)
	} else {
		r.events = append(r.events, "t:"+string(text))
	}
	return nil
}

func (r *probeRecorder) close(name []byte) error {
	if r.skipStart != -1 && !r.useSkip && r.depth != r.skipDepth {
		r.depth--
		return nil
	}
	if r.skipStart != -1 {
		r.skipped = append(r.skipped, probeSpan{r.skipStart, r.scanner.tokenEnd()})
		r.depth = r.skipDepth
		r.skipStart = -1
	}
	r.depth--
	r.events = append(r.events, fmt.Sprintf("</%d:%s", r.scanner.elementSpace, name))
	return nil
}

type probePieceReader struct {
	text string
	size int
}

func (r *probePieceReader) Read(buffer []byte) (int, error) {
	if r.text == "" {
		return 0, io.EOF
	}
	count := copy(buffer[:min(len(buffer), r.size)], r.text)
	r.text = r.text[count:]
	return count, nil
}

func probeSource(recorder *probeRecorder, source io.Reader, origin int64, scope *namespaceScope) error {
	scanner, err := newNamespaceScanner(recorder, "content.xml", probeNamespaces, origin, scope)
	if err != nil {
		return err
	}
	recorder.scanner = scanner
	scanner.core.minFill = 1
	return scanner.scan(source)
}

func probeScan(recorder *probeRecorder, xml string, size int) error {
	return probeSource(recorder, &probePieceReader{xml, max(size, 1)}, 0, nil)
}

func probeEvents(t *testing.T, xml string) []string {
	t.Helper()
	recorder := newProbeRecorder("", true)
	if err := probeScan(recorder, xml, len(xml)); err != nil {
		t.Fatalf("%.80s: %v", xml, err)
	}
	return recorder.events
}

func wantEvents(t *testing.T, label string, got []string, want ...string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %q, want %q", label, got, want)
	}
}

func wantReadFailure(t *testing.T, label string, err error, code ReadErrorCode, pattern string) {
	t.Helper()
	var failure *ReadError
	if !errors.As(err, &failure) {
		t.Errorf("%.80s: got %v, want a ReadError", label, err)
		return
	}
	if failure.Code != code || !regexp.MustCompile(pattern).MatchString(failure.Message) {
		t.Errorf("%.80s: got %s %q, want %s %q", label, failure.Code, failure.Message, code, pattern)
	}
}

func TestNamespaceNumberDecidesNotThePrefix(t *testing.T) {
	events := probeEvents(t, `<x:a xmlns:x="`+probeTable+`" xmlns="`+probeOffice+`" xmlns:other="urn:other"><b x:n="1" n="2" other:n="3"/><other:b/></x:a>`)
	wantEvents(t, "prefixes", events, "<1:a", "<2:b 1:n=1 0:n=2 0:n=3", "</2:b", "<0:b", "</0:b", "</1:a")
}

type getInHandler struct {
	found []string
}

func (h *getInHandler) wantsText() bool    { return false }
func (h *getInHandler) text([]byte) error  { return nil }
func (h *getInHandler) close([]byte) error { return nil }

func (h *getInHandler) open(_ []byte, attributes *namespaceAttributes) error {
	for _, space := range []uint8{2, 3, 1} {
		value, found := attributes.getIn(space, "type")
		if !found {
			value = []byte("-")
		}
		h.found = append(h.found, string(value))
	}
	return nil
}

func TestGetInFindsTheAttributeOfOneNamespace(t *testing.T) {
	handler := &getInHandler{}
	for _, xml := range []string{`<a ` + probeDeclared + ` c:type="error" o:type="string"/>`, `<a ` + probeDeclared + ` o:type="string" c:type="error"/>`} {
		scanner, err := newNamespaceScanner(handler, "content.xml", probeNamespaces, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := scanner.scan(strings.NewReader(xml)); err != nil {
			t.Fatal(err)
		}
	}
	wantEvents(t, "getIn", handler.found, "string", "error", "-", "string", "error", "-")
}

func TestADeclarationAfterItsUseAndANewDeclarationInside(t *testing.T) {
	events := probeEvents(t, `<p:a p:n="1" xmlns:p="`+probeTable+`"><p:b xmlns:p="`+probeOffice+`" p:n="2"><p:c/></p:b><p:d/></p:a>`)
	wantEvents(t, "declarations", events, "<1:a 1:n=1", "<2:b 2:n=2", "<2:c", "</2:c", "</2:b", "<1:d", "</1:d", "</1:a")
}

func TestAnEmptyDefaultDeclarationRemovesTheNamespace(t *testing.T) {
	events := probeEvents(t, `<a xmlns="`+probeTable+`"><b xmlns=""/><c/></a>`)
	wantEvents(t, "default", events, "<1:a", "<0:b", "</0:b", "<1:c", "</1:c", "</1:a")
}

func TestTheFirstAttributeWithAnExpandedNameWins(t *testing.T) {
	events := probeEvents(t, `<a `+probeDeclared+` xmlns:t2="`+probeTable+`" t:n="1" t2:n="2"/>`)
	if events[0] != "<0:a 1:n=1 1:n=2" {
		t.Errorf("got %q", events[0])
	}
	attributes := &namespaceAttributes{xmlAttributes: &xmlAttributes{}, spaces: []uint8{1, 1}}
	attributes.set([]byte("n"), []byte("1"), true)
	attributes.set([]byte("n"), []byte("2"), true)
	if value, _ := attributes.getIn(1, "n"); string(value) != "1" {
		t.Errorf("got %q", value)
	}
}

func TestThePrefixXMLNeedsNoDeclaration(t *testing.T) {
	wantEvents(t, "xml", probeEvents(t, `<a xml:id="i" xml:space="preserve"/>`), "<0:a 0:id=i 0:space=preserve", "</0:a")
	wantEvents(t, "xml declared", probeEvents(t, `<a xmlns:xml="http://www.w3.org/XML/1998/namespace" xml:id="i"/>`), "<0:a 0:id=i", "</0:a")
}

func TestBadDeclarationsPrefixesAndNames(t *testing.T) {
	cases := [][2]string{
		{"<p:a/>", "prefix that is not bound"},
		{`<a p:n="1"/>`, "prefix that is not bound"},
		{`<a><p:b xmlns:p="` + probeTable + `"/><p:c/></a>`, "prefix that is not bound"},
		{`<:a xmlns="` + probeTable + `"/>`, "prefix that is not bound"},
		{`<a xmlns="` + probeTable + `" :n="1"/>`, "prefix that is not bound"},
		{`<a xmlns:xml="urn:other"/>`, "namespace declaration is not valid"},
		{`<a xmlns:xmlns="urn:other"/>`, "namespace declaration is not valid"},
		{`<a xmlns:p="http://www.w3.org/XML/1998/namespace"/>`, "namespace declaration is not valid"},
		{`<a xmlns:p="http://www.w3.org/2000/xmlns/"/>`, "namespace declaration is not valid"},
		{`<a xmlns:p=""/>`, "namespace declaration is not valid"},
		{`<a xmlns:=""/>`, "namespace declaration is not valid"},
		{`<a xmlns:p="` + probeTable + `" xmlns:p="` + probeOffice + `"/>`, "same attribute twice"},
		{"<a></b>", "does not name the open element"},
		{`<a ` + probeDeclared + `><t:b></o:b></a>`, "does not name the open element"},
		{"</a>", "an end tag has no start tag"},
		{"<a>", "ends before all elements close"},
		{"<a><b", "ends inside a token"},
		{"<!DOCTYPE a><a/>", "DOCTYPE"},
		{`<a=">">`, "name is not valid"},
		{`<a'b/>`, "name is not valid"},
		{"<a<b/>", "name is not valid"},
		{"<></>", "has no name"},
	}
	for _, item := range cases {
		for _, size := range []int{1, len(item[0])} {
			wantReadFailure(t, item[0], probeScan(newProbeRecorder("", true), item[0], size), CodeBadXML, item[1])
		}
	}
}

func TestTheLimitsOfNamesDeclarationsPrefixesAndDepth(t *testing.T) {
	name := strings.Repeat("n", 1024)
	if events := probeEvents(t, "<"+name+"></"+name+">"); len(events) != 2 {
		t.Errorf("got %d events", len(events))
	}
	failure := func(xml, message string) {
		t.Helper()
		err := probeScan(newProbeRecorder("", true), xml, len(xml))
		var read *ReadError
		if !errors.As(err, &read) || read.Code != CodeLimit || message != "" && read.Message != message {
			t.Errorf("%.60s: got %v, want LIMIT %q", xml, err, message)
		}
	}
	failure("<"+name+"n/>", "content.xml has an element name longer than 1024 characters")
	var builder strings.Builder
	for index := range 1024 {
		fmt.Fprintf(&builder, ` xmlns:p%d="urn:z"`, index)
	}
	many := builder.String()
	if events := probeEvents(t, "<a"+many+"/>"); len(events) != 2 {
		t.Errorf("got %d events", len(events))
	}
	failure("<a"+many+`><b xmlns:q="urn:z"/></a>`, "content.xml has more than 1024 namespace declarations in scope")
	failure("<a"+many+` xmlns:q="urn:z"/>`, "content.xml has an element with more than 1024 namespace declarations")
	repeated := "<a>" + strings.Repeat("<b"+many[:strings.Index(many, " xmlns:p1000=")]+"></b>", 3) + "</a>"
	if events := probeEvents(t, repeated); len(events) != 8 {
		t.Errorf("got %d events", len(events))
	}
	wide := ""
	for index := range 3 {
		wide += fmt.Sprintf(`<a xmlns:%d%s="urn:z">`, index, strings.Repeat("p", 400000))
	}
	failure(wide, "content.xml has more than 1048576 characters of namespace declarations in scope")
	if events := probeEvents(t, strings.Repeat("<a>", 256)+strings.Repeat("</a>", 256)); len(events) != 512 {
		t.Errorf("got %d events", len(events))
	}
	failure(strings.Repeat("<a>", 257), "content.xml has elements nested more than 256 levels deep.")
}

func TestALineEndInAnAttributeValueIsOneSpace(t *testing.T) {
	events := probeEvents(t, "<a n=\"1\r\n2\n3\r4\t5\n\n6&#10;7&#9;8\"/>")
	wantEvents(t, "attribute", events, "<0:a 0:n=1 2 3 4 5  6\n7\t8", "</0:a")
}

func TestSkipElementEndsAtItsOwnEndTag(t *testing.T) {
	inner := `<t:x><t:x/><!-- </t:x> --><![CDATA[</t:x>]]><?p </t:x> ?><t:y n="</t:x>" m='>'>text</t:y><t:x></t:x></t:x>`
	xml := `<a ` + probeDeclared + `><t:x n="1">` + inner + `</t:x><t:x/><t:z/></a>`
	for _, size := range []int{1, 7, 100, len(xml)} {
		recorder := newProbeRecorder("x", true)
		if err := probeScan(recorder, xml, size); err != nil {
			t.Fatal(err)
		}
		wantEvents(t, fmt.Sprint(size), recorder.events, "<0:a", "<1:x 0:n=1", "</1:x", "<1:x", "</1:x", "<1:z", "</1:z", "</0:a")
		if got := xml[recorder.skipped[0].start:recorder.skipped[0].end]; got != `<t:x n="1">`+inner+`</t:x>` {
			t.Errorf("%d: skipped %q", size, got)
		}
	}
}

func TestSkipElementRefusesWhatTheParserRefuses(t *testing.T) {
	cases := []struct {
		xml     string
		code    ReadErrorCode
		pattern string
	}{
		{"<a><x><b></b></y></a>", CodeBadXML, "does not name the open element"},
		{`<a><x><b=">"></b></x></a>`, CodeBadXML, "name is not valid"},
		{"<a><x><!DOCTYPE b></x></a>", CodeBadXML, "DOCTYPE"},
		{"<a><x><b>", CodeBadXML, "ends before all elements close"},
		{"<a><x>" + strings.Repeat("<b>", 255), CodeLimit, "nested more than"},
	}
	for _, item := range cases {
		wantReadFailure(t, item.xml, probeScan(newProbeRecorder("x", true), item.xml, len(item.xml)), item.code, item.pattern)
	}
	recorder := newProbeRecorder("x", true)
	deep := "<a><x>" + strings.Repeat("<b>", 254) + strings.Repeat("</b>", 254) + "</x></a>"
	if err := probeScan(recorder, deep, len(deep)); err != nil || len(recorder.events) != 4 {
		t.Errorf("got %d events, %v", len(recorder.events), err)
	}
}

func TestSkipElementDropsATextLongerThanOneToken(t *testing.T) {
	block := strings.Repeat("QUJD", 16384)
	readers := []io.Reader{strings.NewReader("<a><x>")}
	for range 64 {
		readers = append(readers, strings.NewReader(block))
	}
	readers = append(readers, strings.NewReader("</x></a>"))
	recorder := newProbeRecorder("x", true)
	if err := probeSource(recorder, io.MultiReader(readers...), 0, nil); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, "long text", recorder.events, "<0:a", "<0:x", "</0:x", "</0:a")
}

func TestAScannerWithASavedScopeReadsOneElement(t *testing.T) {
	element := `<t:x o:n="1"><t:y/>text</t:x>`
	xml := `<a ` + probeDeclared + `><b xmlns:t="` + probeOffice + `"/><c>` + element + `</c></a>`
	first := newProbeRecorder("x", true)
	if err := probeScan(first, xml, len(xml)); err != nil {
		t.Fatal(err)
	}
	start, end := first.skipped[0].start, first.skipped[0].end
	want := namespaceScope{depth: 2, prefixes: []string{"t", "o", "c"}, spaces: []uint8{1, 2, 3}}
	if !reflect.DeepEqual(*first.scope, want) {
		t.Fatalf("scope %+v", *first.scope)
	}
	second := newProbeRecorder("", true)
	if err := probeSource(second, strings.NewReader(xml[start:end]), start, first.scope); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, "scope", second.events, "<1:x 2:n=1", "<1:y", "</1:y", "t:text", "</1:x")
	if second.scanner.tokenEnd() != end {
		t.Errorf("end %d, want %d", second.scanner.tokenEnd(), end)
	}
	err := probeSource(newProbeRecorder("", true), strings.NewReader("</a>"), 0, first.scope)
	wantReadFailure(t, "scope end tag", err, CodeBadXML, "an end tag has no start tag")
}

type probePrng struct {
	state uint32
}

func (p *probePrng) below(limit int) int {
	p.state = p.state*1664525 + 1013904223
	return int(p.state>>8) % limit
}

var probePieces = []string{
	"<x>", "</x>", "<x/>", "<b>", "</b>", "<b/>", "<t:x>", "</t:x>", `<b n=">">`, `<b n='</x>'/>`, `<b n = "/>" >`, "<!-- <x> -->", "<![CDATA[</x>]]>",
	"<?p <x>?>", "text", " ", ">", `"`, "'", "=", "/", "<", "&amp;", `<b n="1"m="2">`, `<b "=">">`, `<b /n="1">`, "</x >", "</ x>", "<x\n>", "<!", "]]>", "-->",
}

func probeFailure(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func checkSkipAgainstParser(t *testing.T, xml string, sizes []int) bool {
	t.Helper()
	parsed := newProbeRecorder("x", false)
	parsedErr := probeScan(parsed, xml, len(xml))
	var skipFailure string
	var skipEvents []string
	for position, size := range sizes {
		full := newProbeRecorder("x", false)
		fullErr := probeScan(full, xml, size)
		if probeFailure(fullErr) != probeFailure(parsedErr) || !reflect.DeepEqual(full.events, parsed.events) {
			t.Fatalf("%q in blocks of %d: %v %q, whole %v %q", xml, size, fullErr, full.events, parsedErr, parsed.events)
		}
		skipped := newProbeRecorder("x", true)
		skippedErr := probeScan(skipped, xml, size)
		if position == 0 {
			skipFailure, skipEvents = probeFailure(skippedErr), skipped.events
		} else if probeFailure(skippedErr) != skipFailure || !reflect.DeepEqual(skipped.events, skipEvents) {
			t.Fatalf("%q in blocks of %d: skip gives %v %q, want %q %q", xml, size, skippedErr, skipped.events, skipFailure, skipEvents)
		}
		if parsedErr == nil && (skippedErr != nil || !reflect.DeepEqual(skipped.skipped, parsed.skipped) || !reflect.DeepEqual(skipped.events, parsed.events)) {
			t.Fatalf("%q in blocks of %d: skip %v %v %q, parser %v %q", xml, size, skippedErr, skipped.skipped, skipped.events, parsed.skipped, parsed.events)
		}
	}
	return parsedErr == nil
}

func TestSkipAndParserFindTheSameEndOfAnElement(t *testing.T) {
	prng := &probePrng{20261225}
	accepted := 0
	for range 30000 {
		inner := ""
		count := prng.below(9)
		for range count {
			piece := probePieces[prng.below(len(probePieces))]
			if prng.below(3) == 0 {
				inner += "<x>" + piece + "</x>"
			} else {
				inner += piece
			}
		}
		xml := `<a ` + probeDeclared + `><x>` + inner + `</x><end/></a>`
		if checkSkipAgainstParser(t, xml, []int{1, 5, len(xml)}) {
			accepted++
		}
	}
	if accepted <= 3000 {
		t.Errorf("only %d files are valid", accepted)
	}
}

func TestNamesThatAreNotASCIIGiveTheSameEvents(t *testing.T) {
	xml := `<größe:日本 xmlns:größe="` + probeTable + `" größe:ñ="é&amp;ü" n="日"><größe:x>skipped é</größe:x>text é<größe:y/></größe:日本>`
	want := probeEvents(t, xml)
	recorder := newProbeRecorder("x", true)
	if err := probeScan(recorder, xml, len(xml)); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, "events", recorder.events, "<1:日本 1:ñ=é&ü 0:n=日", "<1:x", "</1:x", "t:text é", "<1:y", "</1:y", "</1:日本")
	if len(want) != 8 {
		t.Errorf("without a skip: %q", want)
	}
	for _, size := range []int{1, 3, 11, len(xml)} {
		again := newProbeRecorder("x", true)
		if err := probeScan(again, xml, size); err != nil {
			t.Fatal(err)
		}
		wantEvents(t, fmt.Sprint(size), again.events, recorder.events...)
	}
}

func TestTheTokenLimitOfTheNamespaceScannerIsExact(t *testing.T) {
	tokens := map[string][2]string{
		"text":    {"", ""},
		"comment": {"<!--", "-->"},
		"CDATA":   {"<![CDATA[", "]]>"},
		"PI":      {"<?p ", "?>"},
		"tag":     {`<b n="`, `"/>`},
	}
	for label, ends := range tokens {
		for _, skip := range []string{"", "a"} {
			for _, extra := range []int{0, 1} {
				token := ends[0] + strings.Repeat("y", maxXMLTokenBytes-len(ends[0])-len(ends[1])+extra) + ends[1]
				if skip != "" && label == "text" {
					continue
				}
				recorder := newProbeRecorder(skip, true)
				err := probeSource(recorder, strings.NewReader("<a>"+token+"</a>"), 0, nil)
				if extra == 0 && err != nil {
					t.Errorf("%s %q at the limit: %v", label, skip, err)
				}
				if extra == 1 {
					wantReadFailure(t, label+" "+skip, err, CodeLimit, "^content.xml has a tag, a text or a comment longer than 1048576 characters$")
				}
			}
		}
	}
}
