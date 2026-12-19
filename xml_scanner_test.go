package xlsx

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

type recordingHandler struct {
	opened []string
	texts  []string
	closed []string
	wants  bool
}

func (h *recordingHandler) wantsText() bool { return h.wants }

func (h *recordingHandler) open(name []byte, attributes *xmlAttributes) error {
	h.opened = append(h.opened, string(name))
	return nil
}

func (h *recordingHandler) text(text []byte) error {
	h.texts = append(h.texts, string(text))
	return nil
}

func (h *recordingHandler) close(name []byte) error {
	h.closed = append(h.closed, string(name))
	return nil
}

func scanText(t *testing.T, document string) (*recordingHandler, error) {
	t.Helper()
	handler := &recordingHandler{wants: true}
	err := newXMLScanner(handler, "The part").scan(strings.NewReader(document))
	return handler, err
}

func readCode(t *testing.T, err error) ReadErrorCode {
	t.Helper()
	var failure *ReadError
	if !errors.As(err, &failure) {
		t.Fatalf("got %v, want a ReadError", err)
	}
	return failure.Code
}

func TestXMLScannerReadsASurrogatePairAsOneCharacter(t *testing.T) {
	handler, err := scanText(t, `<a>x&#xD83D;&#xDE00;y&#55357;&#56832;</a>`)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(handler.texts, ""); got != "x\U0001F600y\U0001F600" {
		t.Errorf("got %q", got)
	}
}

func TestXMLScannerRefusesALoneSurrogateAndBadReferences(t *testing.T) {
	for _, reference := range []string{"&#xD83D;", "&#xDE00;", "&#xD83D;x", "&#xDE00;&#xD83D;", "&#0;", "&#x0;", "&#x110000;", "&nosuch;", "&#xD83D;&#65;"} {
		_, err := scanText(t, "<a>"+reference+"</a>")
		if code := readCode(t, err); code != CodeBadXML {
			t.Errorf("%s: got %s", reference, code)
		}
	}
	handler, err := scanText(t, "<a>&#x10FFFF;&#xD7FF;&#xE000;</a>")
	if err != nil || strings.Join(handler.texts, "") != "\U0010FFFF퟿" {
		t.Errorf("got %v %v", handler.texts, err)
	}
}

func TestXMLScannerLimitsTheDepth(t *testing.T) {
	nested := func(depth int) string {
		return strings.Repeat("<x>", depth) + strings.Repeat("</x>", depth)
	}
	if _, err := scanText(t, nested(256)); err != nil {
		t.Fatalf("256 levels: %v", err)
	}
	_, err := scanText(t, nested(257))
	if code := readCode(t, err); code != CodeLimit || !strings.Contains(err.Error(), "nested more than 256 levels deep") {
		t.Errorf("257 levels: %v", err)
	}
	_, err = scanText(t, strings.Repeat("<x>", 256)+"<y/>"+strings.Repeat("</x>", 256))
	if code := readCode(t, err); code != CodeLimit {
		t.Errorf("an empty element at depth 257: %v", err)
	}
}

func TestXMLScannerRefusesAnEndTagWithNoStartTag(t *testing.T) {
	_, err := scanText(t, strings.Repeat("</a>", 5000)+"<b/>")
	if code := readCode(t, err); code != CodeBadXML || !strings.Contains(err.Error(), "end tag has no start tag") {
		t.Errorf("got %v", err)
	}
}

func TestXMLScannerLinearWorkForASlowSource(t *testing.T) {
	document := `<row r="1" ` + strings.Repeat("a", 150000) + `="1"><c/></row>`
	started := time.Now()
	handler := &recordingHandler{}
	err := newXMLScanner(handler, "The part").scan(iotest.OneByteReader(strings.NewReader(document)))
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Errorf("a one-byte source took %v", elapsed)
	}
	if len(handler.opened) != 2 {
		t.Errorf("opened %v", handler.opened)
	}
}

type skipHandler struct {
	scanner *xmlScanner
	events  []string
	offsets [][2]int64
}

func (h *skipHandler) wantsText() bool { return false }

func (h *skipHandler) text(_ []byte) error { return nil }

func (h *skipHandler) open(name []byte, _ *xmlAttributes) error {
	h.events = append(h.events, "open "+string(name))
	h.offsets = append(h.offsets, [2]int64{h.scanner.start, h.scanner.finish})
	if string(name) == "Table" {
		h.scanner.skipToClose("Table")
	}
	return nil
}

func (h *skipHandler) close(name []byte) error {
	h.events = append(h.events, "close "+string(name))
	h.offsets = append(h.offsets, [2]int64{h.scanner.start, h.scanner.finish})
	return nil
}

func TestXMLScannerSkipsToTheCloseTagAndReportsOffsets(t *testing.T) {
	document := `<W><Table a=">" ><!-- </Table> --><![CDATA[</Table>]]><?x </Table> ?><Table><x a="</Table>"/></Table><y/></W>`
	for _, size := range []int{1, 2, 7, 64, len(document)} {
		handler := &skipHandler{}
		handler.scanner = newXMLScanner(handler, "The part")
		reader := iotest.OneByteReader(strings.NewReader(document))
		if size > 1 {
			reader = &chunkReader{data: []byte(document), size: size}
		}
		if err := handler.scanner.scan(reader); err != nil {
			t.Fatalf("size %d: %v", size, err)
		}
		want := "open W|open Table|close Table|open y|close y|close W"
		if got := strings.Join(handler.events, "|"); got != want {
			t.Errorf("size %d: got %s", size, got)
		}
		table := handler.offsets[1]
		if document[table[0]:table[1]] != `<Table a=">" >` {
			t.Errorf("size %d: the Table tag is %q", size, document[table[0]:table[1]])
		}
		closing := handler.offsets[2]
		if document[closing[0]:closing[1]] != `</Table>` || closing[1] != int64(strings.Index(document, "</Table><y/>")+len("</Table>")) {
			t.Errorf("size %d: the close tag is %q at %v", size, document[closing[0]:closing[1]], closing)
		}
	}
}

func TestXMLScannerFailsForATableThatNeverCloses(t *testing.T) {
	document := `<W><Table><a/></W>`
	handler := &skipHandler{}
	handler.scanner = newXMLScanner(handler, "The part")
	err := handler.scanner.scan(bytes.NewReader([]byte(document)))
	if code := readCode(t, err); code != CodeBadXML {
		t.Errorf("got %v", err)
	}
}

type attributeProbe struct {
	plain    []string
	prefixed []string
}

func (h *attributeProbe) wantsText() bool { return false }

func (h *attributeProbe) open(_ []byte, attributes *xmlAttributes) error {
	plain, found := attributes.get("id")
	if !found {
		plain = []byte("-")
	}
	prefixed, found := attributes.getPrefixed("id")
	if !found {
		prefixed = []byte("-")
	}
	h.plain = append(h.plain, string(plain))
	h.prefixed = append(h.prefixed, string(prefixed))
	return nil
}

func (h *attributeProbe) text([]byte) error  { return nil }
func (h *attributeProbe) close([]byte) error { return nil }

func TestAttributeLookupPrefersThePlainNameAndGetPrefixedPrefersThePrefix(t *testing.T) {
	probe := &attributeProbe{}
	document := `<r><s id="own" r:id="rId1"/><s r:id="rId1" id="own"/><s id="own"/><s r:id="rId3"/><s a="1"/></r>`
	if err := newXMLScanner(probe, "The part").scan(strings.NewReader(document)); err != nil {
		t.Fatal(err)
	}
	wantPlain := []string{"-", "own", "own", "own", "rId3", "-"}
	wantPrefixed := []string{"-", "rId1", "rId1", "own", "rId3", "-"}
	if strings.Join(probe.plain, ",") != strings.Join(wantPlain, ",") {
		t.Fatalf("get: %v", probe.plain)
	}
	if strings.Join(probe.prefixed, ",") != strings.Join(wantPrefixed, ",") {
		t.Fatalf("getPrefixed: %v", probe.prefixed)
	}
}
