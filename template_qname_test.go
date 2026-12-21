package xlsx

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

const (
	nameTail    = " is not valid XML: an element or attribute name is not valid"
	unboundTail = " has an element or attribute with a prefix that is not bound"
)

func outputNameProblem(data []byte) error {
	decoder := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})))
	decoder.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
	var scopes []map[string]bool
	bound := func(prefix string) bool {
		if prefix == "xml" {
			return true
		}
		for index := len(scopes) - 1; index >= 0; index-- {
			if scopes[index][prefix] {
				return true
			}
		}
		return false
	}
	qualified := func(name xml.Name) string {
		if name.Space == "" {
			return name.Local
		}
		return name.Space + ":" + name.Local
	}
	for {
		token, err := decoder.RawToken()
		if err != nil {
			return nil
		}
		switch item := token.(type) {
		case xml.StartElement:
			declared := map[string]bool{}
			for _, attribute := range item.Attr {
				if attribute.Name.Space == "xmlns" {
					declared[attribute.Name.Local] = true
				}
			}
			scopes = append(scopes, declared)
			names := []xml.Name{item.Name}
			for _, attribute := range item.Attr {
				if attribute.Name.Space == "" && attribute.Name.Local == "xmlns" {
					continue
				}
				names = append(names, attribute.Name)
			}
			for _, name := range names {
				if !isXMLName([]byte(qualified(name))) {
					return fmt.Errorf("the name %q is not a valid name", qualified(name))
				}
				if name.Space != "" && name.Space != "xmlns" && !bound(name.Space) {
					return fmt.Errorf("the prefix of %q is not bound", qualified(name))
				}
			}
		case xml.EndElement:
			scopes = scopes[:len(scopes)-1]
		}
	}
}

func TestOutputNameCheckerRefusesTheClasses(t *testing.T) {
	for _, text := range []string{"<a xmlnsfoo:bar=\"1\"/>", "<a xmlnsx:y=\"1\"/>", "<q:a/>", "<a q:b=\"1\"/>", "<a><b xmlns:q=\"u\"/><q:c/></a>", "<a:/>"} {
		if outputNameProblem([]byte(text)) == nil {
			t.Errorf("%q must not pass", text)
		}
	}
	for _, text := range []string{"<a xml:space=\"preserve\"/>", "<x:a xmlns:x=\"u\"><x:b x:c=\"1\"/></x:a>", "<q:a q:b=\"1\" xmlns:q=\"u\"/>", "<a xmlns=\"u\"/>", "<a xmlns:xmlnsfoo=\"u\" xmlnsfoo:bar=\"1\"/>"} {
		if err := outputNameProblem([]byte(text)); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestStrictNameRules(t *testing.T) {
	bad := map[string]string{
		"colon at the end of an element":        "<a><row:/></a>",
		"colon at the start of an element":      "<a><:row/></a>",
		"two colons in an element":              "<a><x:a:b/></a>",
		"double colon in an element":            "<a><a::b/></a>",
		"colon at the end of an attribute":      "<a b:=\"1\"/>",
		"colon at the start of an attribute":    "<a :b=\"1\"/>",
		"two colons in an attribute":            "<a a:b:c=\"1\" xmlns:a=\"u\"/>",
		"attribute r:id:":                       "<a r:id:=\"1\" xmlns:r=\"u\"/>",
		"empty local name of a declaration":     "<a xmlns:=\"u\"/>",
		"digit after the colon":                 "<a b:1=\"1\" xmlns:b=\"u\"/>",
		"digit after the colon in an element":   "<a><b:1 xmlns:b=\"u\"/></a>",
		"root with two colons":                  "<a:b:c xmlns:a=\"u\"/>",
		"colon at the end of a declared prefix": "<a xmlns:a:=\"u\"/>",
	}
	for label, text := range bad {
		expectScanText(t, label, []byte(text), nameTail)
	}
	endTag := map[string]string{
		"end tag with a colon at the end":   "<a><x:b xmlns:x=\"u\"></x:b:></a>",
		"end tag with two colons":           "<a><b></a:b:c></a>",
		"end tag with a colon at the start": "<a><b></:b></a>",
	}
	for label, text := range endTag {
		expectScanText(t, label, []byte(text), " is not valid XML: an end tag does not name the open element")
	}
	expectScanText(t, "bad name before a bad end tag", []byte("<a><b:/></b:></a>"), nameTail)
	unbound := map[string]string{
		"element without a binding":         "<q:foo/>",
		"nested element without a binding":  "<a><q:foo/></a>",
		"attribute without a binding":       "<a q:attr=\"1\"/>",
		"binding on a closed sibling":       "<a><b xmlns:q=\"u\"/><q:c/></a>",
		"binding on a closed sibling attr":  "<a><b xmlns:q=\"u\"></b><c q:d=\"1\"/></a>",
		"binding of another prefix":         "<a xmlns:p=\"u\"><q:foo/></a>",
		"prefix xmlns on an element":        "<xmlns:a/>",
		"prefix xmlns on an attribute name": "<a xmlns:p=\"u\" xmlnsx:b=\"1\"/>",
		"xmlnsfoo:bar without a binding":    "<a xmlnsfoo:bar=\"1\"/>",
		"xmlnsx:y without a binding":        "<a xmlnsx:y=\"1\"/>",
	}
	for label, text := range unbound {
		expectScanText(t, label, []byte(text), unboundTail)
	}
	good := map[string]string{
		"prefixed elements":              "<x:a xmlns:x=\"u\"><x:b x:c=\"1\"/></x:a>",
		"xml:space":                      "<a xml:space=\"preserve\"/>",
		"xml:lang on an element":         "<xml:a/>",
		"mc:Ignorable with xmlns:mc":     "<a xmlns:mc=\"u\" mc:Ignorable=\"x\"/>",
		"declaration after the use":      "<q:a q:b=\"1\" xmlns:q=\"u\"/>",
		"default namespace only":         "<a xmlns=\"u\"><b/></a>",
		"xmlns alone":                    "<a xmlns=\"u\"/>",
		"characters after the start":     "<a b.c-d_1=\"1\" e2=\"2\"/>",
		"é on both sides of the colon":   "<\u00e9:\u00e9 xmlns:\u00e9=\"u\" \u00e9:\u00e9=\"1\"/>",
		"CJK on both sides of the colon": "<\u65e5\u672c:\u00e9 xmlns:\u65e5\u672c=\"u\"/>",
		"binding of a parent":            "<a xmlns:q=\"u\"><b><q:c q:d=\"1\"/></b></a>",
		"rebound in a child":             "<a xmlns:q=\"u\"><b xmlns:q=\"v\"><q:c/></b><q:d/></a>",
		"r:id with xmlns:r":              "<a xmlns:r=\"u\" r:id=\"1\"/>",
		"xmlnsfoo with its binding":      "<a xmlns:xmlnsfoo=\"u\" xmlnsfoo:bar=\"1\"/>",
	}
	for label, text := range good {
		for index, err := range scanOutcomes([]byte(text)) {
			if err != nil {
				t.Errorf("%s path %d: %v", label, index, err)
			}
		}
	}
}

func TestStrictNameOrder(t *testing.T) {
	cases := []struct {
		label string
		text  string
		tail  string
	}{
		{"bad name before 0xFF", "<a><x:b:c/>\xff</a>", nameTail},
		{"0xFF before a bad name", "<a>\xff<x:b:c/></a>", utf8Tail},
		{"unbound prefix before 0xFF", "<a><q:b/>\xff</a>", unboundTail},
		{"0xFF before an unbound prefix", "<a>\xff<q:b/></a>", utf8Tail},
		{"control character before a bad name", "<a>\x01<b:/></a>", characterTail},
		{"bad name before an unbound prefix", "<a><b:/><q:c/></a>", nameTail},
		{"unbound prefix before a bad name", "<a><q:c/><b:/></a>", unboundTail},
	}
	for _, item := range cases {
		expectScanText(t, item.label, []byte(item.text), item.tail)
		expectScanText(t, item.label+" split", []byte(item.text), item.tail, 5, 1)
	}
}

func TestTemplateSheetNames(t *testing.T) {
	sheet := func(inside string) string {
		return sheetOpenText + markerRowText + inside + `</sheetData></worksheet>`
	}
	bad := []struct {
		label  string
		inside string
		tail   string
	}{
		{"x:a:b", `<x:a:b/>`, nameTail},
		{":row", `<:row/>`, nameTail},
		{"row:", `<row:/>`, nameTail},
		{"a:", `<row r="2" a:="1"/>`, nameTail},
		{":a", `<row r="2" :a="1"/>`, nameTail},
		{"xmlns:", `<row r="2" xmlns:="u"/>`, nameTail},
		{"a::b", `<row r="2" a::b="1"/>`, nameTail},
		{"r:id:", `<row r="2" r:id:="1" xmlns:r="u"/>`, nameTail},
		{"end tag x:sheetData:", ``, " is not valid XML: an end tag does not name the open element"},
		{"unbound element", `<q:foo/>`, unboundTail},
		{"unbound attribute", `<row r="2" q:attr="1"/>`, unboundTail},
		{"binding on a closed sibling", `<row r="2" xmlns:q="u"/><row r="3"><q:c/></row>`, unboundTail},
	}
	for _, item := range bad {
		t.Run(item.label, func(t *testing.T) {
			text := sheet(item.inside)
			if item.label == "end tag x:sheetData:" {
				text = sheetOpenText + markerRowText + `</x:sheetData:></worksheet>`
			}
			_, err := tplOpen(t, singleSheetPackage(t, text), TemplateOptions{})
			expectBadXML(t, err, malformedPart+item.tail)
		})
	}
	good := map[string]string{
		"plain row":                `<row r="2">` + tplInline("A2", "x") + `</row>`,
		"é names with bindings":    "<row r=\"2\" xmlns:\u00e9=\"u\" \u00e9:\u00e9=\"1\"/>",
		"attribute declared after": `<row r="2" q:z="1" xmlns:q="u"/>`,
	}
	for label, inside := range good {
		t.Run("good "+label, func(t *testing.T) {
			fillAndReadBack(t, singleSheetPackage(t, sheet(inside)))
		})
	}
	text := sheetOpenText + `<row r="1">` + `<c r="A1" t="inlineStr"><is><t xml:space="preserve">{{m}}</t></is></c>` + `</row></sheetData></worksheet>`
	fillAndReadBack(t, singleSheetPackage(t, text))
	mc := `<?xml version="1.0"?><worksheet xmlns="` + tplMainNS + `" xmlns:mc="urn:mc" mc:Ignorable="x"><sheetData>` + markerRowText + `</sheetData></worksheet>`
	fillAndReadBack(t, singleSheetPackage(t, mc))
}

func TestWhichUnboundPrefixErrorWins(t *testing.T) {
	neither := `<?xml version="1.0"?><x:worksheet><x:sheetData><x:row r="1">` + `</x:row></x:sheetData></x:worksheet>`
	_, err := tplOpen(t, singleSheetPackage(t, neither), TemplateOptions{})
	expectBadXML(t, err, malformedPart+unboundTail)
	other := `<?xml version="1.0"?><x:worksheet xmlns:x="urn:other"><x:sheetData></x:sheetData></x:worksheet>`
	_, err = tplOpen(t, singleSheetPackage(t, other), TemplateOptions{})
	var failure *ReadError
	if !errors.As(err, &failure) || failure.Message != malformedPart+badPrefixText {
		t.Fatalf("got %v, want the main namespace text", err)
	}
}

func TestSavedQNameFuzzFailureGivesTheNameText(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "template-fuzz", "badxml-fuzz-qname-workbook-3ed0b4f03d2a3526.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = OpenTemplateReader(bytes.NewReader(data), int64(len(data)), TemplateOptions{})
	expectBadXML(t, err, "xl/workbook.xml is not valid XML: the XML declaration is not at the start of the part")
}
