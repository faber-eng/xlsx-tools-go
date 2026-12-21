package xlsx

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

const (
	strictWorkbookPart = "xl/workbook.xml"
	strictSheetPart    = "xl/worksheets/sheet1.xml"
	strictDeclaration  = `<?xml version="1.0" encoding="UTF-8"?>`
	strictXMLNamespace = "http://www.w3.org/XML/1998/namespace"
	strictMarkerSheet  = sheetOpenText + markerRowText + `</sheetData></worksheet>`

	messageReference   = "a reference is not valid"
	messageLessThan    = "an attribute value has the character <"
	messageBrackets    = "text has the characters ]]>"
	messageHyphens     = "a comment has two hyphens together"
	messageTarget      = "a processing instruction has a name that is not valid"
	messageNotAtStart  = "the XML declaration is not at the start of the part"
	messageDeclaration = "the XML declaration is not valid"
	messageEncoding    = "the XML declaration names an encoding that is not UTF-8"
	messageNamespace   = "a namespace declaration is not valid"
	messageTwice       = "an element has the same attribute twice"
	messageSpace       = "attributes are not separated by white space"
	messageName        = "an element or attribute name is not valid"
	messageUnbound     = strictWorkbookPart + unboundPrefixText
)

type strictCase struct {
	label   string
	inside  string
	message string
}

func strictWorkbookText(inside string, declaration ...string) string {
	head := strictDeclaration
	if len(declaration) > 0 {
		head = declaration[0]
	}
	return head + `<workbook xmlns="` + tplMainNS + `" xmlns:r="` + tplRelNS + `"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets>` + inside + `</workbook>`
}

func strictPackageWith(t testing.TB, workbook string, sheet ...string) []byte {
	t.Helper()
	text := strictMarkerSheet
	if len(sheet) > 0 {
		text = sheet[0]
	}
	return tplPackage{
		overrides: map[string]string{strictSheetPart: tplWorksheet},
		parts: map[string]string{
			strictWorkbookPart:           workbook,
			"xl/_rels/workbook.xml.rels": tplRels(`<Relationship Id="rId1" Type="` + tplRelNS + `/worksheet" Target="worksheets/sheet1.xml"/>`),
			strictSheetPart:              text,
		},
	}.build(t)
}

func strictOpenMessage(t testing.TB, source []byte) string {
	t.Helper()
	template, err := tplOpen(t, source, TemplateOptions{})
	if err == nil {
		template.Close()
		return "opened"
	}
	var failure *ReadError
	if !errors.As(err, &failure) {
		t.Fatalf("got %v", err)
	}
	return string(failure.Code) + " " + failure.Message
}

func strictBadXML(message string) string {
	if strings.HasPrefix(message, strictWorkbookPart) {
		return "BAD_XML " + message
	}
	return "BAD_XML " + strictWorkbookPart + " is not valid XML: " + message
}

var strictRefused = []strictCase{
	{"a reference to U+0001 in text", "<a>&#1;</a>", messageReference},
	{"a reference to U+0000 in text", "<a>&#0;</a>", messageReference},
	{"a reference to U+000B in text", "<a>&#xB;</a>", messageReference},
	{"a pair of surrogate references in text", "<a>&#xD83D;&#xDE00;</a>", messageReference},
	{"a low surrogate reference in text", "<a>&#xDC00;</a>", messageReference},
	{"a reference to U+FFFE in text", "<a>&#xFFFE;</a>", messageReference},
	{"a reference above U+10FFFF", "<a>&#x110000;</a>", messageReference},
	{"an unknown named reference in text", "<a>&nbsp;</a>", messageReference},
	{"a bare ampersand in text", "<a>a & b</a>", messageReference},
	{"an empty hex reference", "<a>&#x;</a>", messageReference},
	{"a reference to U+0001 in an attribute", `<a x="&#1;"/>`, messageReference},
	{"a bare ampersand in an attribute", `<a x="a&b"/>`, messageReference},
	{"a surrogate pair reference in an attribute", `<a x="&#xD83D;&#xDE00;"/>`, messageReference},
	{"a bad reference in a namespace declaration", `<a xmlns:p="u&#1;"/>`, messageReference},
	{"< in an attribute value", `<a x="a<b"/>`, messageLessThan},
	{"< in a namespace declaration", `<a xmlns:p="u<v"/>`, messageLessThan},
	{"]]> in text", "<a>x]]>y</a>", messageBrackets},
	{"-- inside a comment", "<!-- a -- b -->", messageHyphens},
	{"a comment that ends with --->", "<!-- a --->", messageHyphens},
	{"a processing instruction target that starts with a digit", "<?1a x?>", messageTarget},
	{"a processing instruction target with a colon", "<?a:b x?>", messageTarget},
	{"a processing instruction target with a bad character", "<?a$b x?>", messageTarget},
	{"a processing instruction with no target", "<? x?>", messageTarget},
	{"a processing instruction target XML in upper case", `<?XML version="1.0"?>`, messageTarget},
	{"an XML declaration after the start", `<?xml version="1.0"?>`, messageNotAtStart},
	{"an empty prefix binding", `<a xmlns:p=""/>`, messageNamespace},
	{"a declaration of the prefix xmlns", `<a xmlns:xmlns="u"/>`, messageNamespace},
	{"the prefix xml bound to another URI", `<a xmlns:xml="u"/>`, messageNamespace},
	{"another prefix bound to the XML namespace", `<a xmlns:p="` + strictXMLNamespace + `"/>`, messageNamespace},
	{"another prefix bound to the XML namespace with a reference", `<a xmlns:p="http://www.w3.org/XML/1998/namespac&#x65;"/>`, messageNamespace},
	{"a prefix bound to the xmlns namespace", `<a xmlns:p="http://www.w3.org/2000/xmlns/"/>`, messageNamespace},
	{"the default namespace bound to the XML namespace", `<a xmlns="` + strictXMLNamespace + `"/>`, messageNamespace},
	{"two attributes with the same expanded name", `<a xmlns:p="u" xmlns:q="u" p:x="1" q:x="2"/>`, messageTwice},
	{"xml:lang and a prefix bound to the XML namespace through another name", `<a xmlns:p="u" p:x="1" xml:x="2" xmlns:q="u" q:x="3"/>`, messageTwice},
	{"no white space between attributes", `<a x="1"y="2"/>`, messageSpace},
	{"no white space after a namespace declaration", `<a xmlns:p="u"p:x="1"/>`, messageSpace},
	{"U+00D7 in an element name", "<a\u00d7b/>", messageName},
	{"$ in an element name", "<a$b/>", messageName},
	{"$ after the colon of an element name", `<a:b$c xmlns:a="u"/>`, messageName},
	{"U+00B7 at the start of an element name", "<\u00b7a/>", messageName},
	{"U+0300 at the start of an attribute name", "<a \u0300b=\"1\"/>", messageName},
	{"U+F0000 in an element name", "<a\U000F0000/>", messageName},
	{"the prefix xmlns on an element", "<xmlns:a/>", messageUnbound},
}

var strictDeclarations = []strictCase{
	{"version 1. without digits", `<?xml version="1."?>`, messageDeclaration},
	{"version 2.0", `<?xml version="2.0"?>`, messageDeclaration},
	{"encoding before version", `<?xml encoding="UTF-8" version="1.0"?>`, messageDeclaration},
	{"an encoding name with a space", `<?xml version="1.0" encoding="UTF 8"?>`, messageDeclaration},
	{"an encoding name that starts with a digit", `<?xml version="1.0" encoding="8bit"?>`, messageDeclaration},
	{"standalone maybe", `<?xml version="1.0" standalone="maybe"?>`, messageDeclaration},
	{"no white space before version", `<?xmlversion="1.0"?>`, messageTarget},
	{"a declaration with no version", `<?xml?>`, messageDeclaration},
	{"white space before the declaration", ` <?xml version="1.0"?>`, messageNotAtStart},
	{"a comment before the declaration", `<!-- c --><?xml version="1.0"?>`, messageNotAtStart},
	{"encoding UTF-16", `<?xml version="1.0" encoding="UTF-16"?>`, messageEncoding},
	{"encoding ISO-8859-1", `<?xml version="1.0" encoding="ISO-8859-1"?>`, messageEncoding},
	{"encoding windows-1252 in single quotes", `<?xml version='1.0' encoding='windows-1252'?>`, messageEncoding},
}

var strictAccepted = []strictCase{
	{"a processing instruction xml-stylesheet", `<?xml-stylesheet href="a.xsl"?>`, ""},
	{"a processing instruction with no data", `<?pi?>`, ""},
	{"the prefix xml bound to its own URI", `<a xmlns:xml="` + strictXMLNamespace + `" xml:lang="en"/>`, ""},
	{"the empty comment", `<!---->`, ""},
	{"a comment with a single hyphen", `<!-- a - b -->`, ""},
	{"a comment that starts with ->", `<!---> x -->`, ""},
	{"]]> in an attribute value", `<a x="]]>"/>`, ""},
	{"& and < inside a comment", `<!-- a & b < c -->`, ""},
	{"& inside a processing instruction", `<?pi a & b?>`, ""},
	{"& inside CDATA", `<a><![CDATA[a & b < c]]></a>`, ""},
	{"the references of tab, line feed and carriage return", `<a x="&#9;&#xA;&#xD;">&#9;&#xa;&#13;</a>`, ""},
	{"references at the ends of the ranges", `<a>&#x20;&#xD7FF;&#xE000;&#xFFFD;&#x10000;&#x10FFFF;</a>`, ""},
	{"the five named references", `<a x="&amp;&lt;&gt;&quot;&apos;">&amp;&lt;&gt;&quot;&apos;</a>`, ""},
	{"> in text and in an attribute value", `<a x=">">a > b</a>`, ""},
	{"the default namespace undeclared", `<a xmlns=""/>`, ""},
	{"two prefixes with different URIs and the same local name", `<a xmlns:p="u" xmlns:q="v" p:x="1" q:x="2" x="3"/>`, ""},
	{"the same local name with and without a prefix", `<a xmlns:p="u" p:x="1" x="2"/>`, ""},
	{"a prefix bound again in a child", `<a xmlns:p="u"><b xmlns:p="v" p:x="1"/></a>`, ""},
	{"white space around the equals sign", "<a x \t=\r\n \"1\"/>", ""},
	{"names with characters above U+007F", "<\u00e9t\u00e9 a\u00b7b=\"1\" \u65e5\u672c=\"2\"><\U00010000/></\u00e9t\u00e9>", ""},
	{"a name with a combining mark after the first character", "<a\u0300/>", ""},
}

var strictDeclarationsAccepted = []strictCase{
	{"single quotes and white space around the equals sign", `<?xml version = '1.0' encoding = 'utf-8' standalone = 'yes' ?>`, ""},
	{"version 1.1", `<?xml version="1.1"?>`, ""},
	{"encoding UTF-8 in upper case", `<?xml version="1.0" encoding="UTF-8" standalone="no"?>`, ""},
	{"no declaration", "", ""},
	{"a byte order mark before the declaration", "\ufeff" + `<?xml version="1.0"?>`, ""},
}

func TestEachConstructThatXMLDoesNotAllowIsBadXMLAtOpen(t *testing.T) {
	for _, item := range strictRefused {
		got := strictOpenMessage(t, strictPackageWith(t, strictWorkbookText(item.inside)))
		if got != strictBadXML(item.message) {
			t.Errorf("%s: got %q, want %q", item.label, got, strictBadXML(item.message))
		}
	}
}

func TestEachBadXMLDeclarationIsBadXMLAtOpen(t *testing.T) {
	for _, item := range strictDeclarations {
		got := strictOpenMessage(t, strictPackageWith(t, strictWorkbookText("", item.inside)))
		if got != strictBadXML(item.message) {
			t.Errorf("%s: got %q, want %q", item.label, got, strictBadXML(item.message))
		}
	}
}

func TestTheRulesOracleRefusesEveryCaseThatTheOpenRefuses(t *testing.T) {
	for _, item := range strictRefused {
		if item.message == messageUnbound {
			continue
		}
		if strictRulesProblem([]byte(strictWorkbookText(item.inside))) == nil {
			t.Errorf("%s: the oracle accepts it", item.label)
		}
	}
	for _, item := range strictDeclarations {
		if strictRulesProblem([]byte(strictWorkbookText("", item.inside))) == nil {
			t.Errorf("%s: the oracle accepts it", item.label)
		}
	}
	if strictRulesProblem([]byte(strictWorkbookText("<xmlns:a/>"))) == nil {
		t.Error("the prefix xmlns on an element: the oracle accepts it")
	}
}

func TestValidXMLNearARefusedCaseOpensFillsAndGivesStrictParts(t *testing.T) {
	for _, item := range strictAccepted {
		workbook := strictWorkbookText(item.inside)
		if err := strictRulesProblem([]byte(workbook)); err != nil {
			t.Errorf("%s: the oracle says %v", item.label, err)
		}
		fillAndReadBack(t, strictPackageWith(t, workbook))
	}
	for _, item := range strictDeclarationsAccepted {
		workbook := strictWorkbookText("", item.inside)
		if err := strictRulesProblem([]byte(workbook)); err != nil {
			t.Errorf("%s: the oracle says %v", item.label, err)
		}
		fillAndReadBack(t, strictPackageWith(t, workbook))
	}
}

func TestANumericReferenceWithMoreDigitsThanTheLimitIsRefused(t *testing.T) {
	for _, inside := range []string{"<a>&#x0000041;</a>", "<a>&#00000065;</a>", `<a x="&#x0000041;"/>`} {
		if err := strictRulesProblem([]byte(strictWorkbookText(inside))); err != nil {
			t.Errorf("%s: the oracle says %v", inside, err)
		}
		if got := strictOpenMessage(t, strictPackageWith(t, strictWorkbookText(inside))); got != strictBadXML(messageReference) {
			t.Errorf("%s: got %q", inside, got)
		}
	}
}

func TestTheFirstProblemInByteOrderWinsInsideOneAttributeValueAndOneText(t *testing.T) {
	cases := []strictCase{
		{"a bad reference before <", `<a x="&bad;<"/>`, messageReference},
		{"< before a bad reference", `<a x="<&bad;"/>`, messageLessThan},
		{"a bad reference before ]]>", "<a>&bad;]]></a>", messageReference},
		{"]]> before a bad reference", "<a>]]>&bad;</a>", messageBrackets},
		{"an attribute twice before a bad reference in its value", `<a x="1" x="&bad;"/>`, messageTwice},
		{"a bad reference before a missing white space", `<a x="&bad;"y="1"/>`, messageReference},
		{"< before a missing white space", `<a x="<"y="1"/>`, messageLessThan},
		{"a missing white space before a namespace declaration that is not valid", `<a xmlns:p=""y="1"/>`, messageSpace},
		{"a missing white space before a bad reference in the next value", `<a xmlns:p=""a="&bad;"/>`, messageSpace},
	}
	for _, item := range cases {
		if got := strictOpenMessage(t, strictPackageWith(t, strictWorkbookText(item.inside))); got != strictBadXML(item.message) {
			t.Errorf("%s: got %q, want %q", item.label, got, strictBadXML(item.message))
		}
	}
}

func TestTheExpandedNameCheckAndTheUnboundPrefixCheckRunAtTheEndOfTheStartTag(t *testing.T) {
	cases := []struct {
		label  string
		inside string
		want   string
	}{
		{"a bad reference in the value of an attribute with the same expanded name", `<a xmlns:p="u" xmlns:q="u" p:x="1" q:x="&bad;"/>`, strictBadXML(messageReference)},
		{"a bad reference after an attribute with an unbound prefix", `<a q:x="1" y="&bad;"/>`, strictBadXML(messageReference)},
		{"an unbound prefix before attributes with the same expanded name", `<a z:y="1" xmlns:p="u" xmlns:q="u" p:x="1" q:x="2"/>`, "BAD_XML " + messageUnbound},
		{"a prefix declared after its use in the same element", `<a p:x="1" xmlns:p="u"/>`, "opened"},
		{"more than 8 attributes with the same expanded name", `<a xmlns:p="u" xmlns:q="u" a1="1" a2="1" a3="1" a4="1" a5="1" a6="1" a7="1" p:x="1" q:x="2"/>`, strictBadXML(messageTwice)},
		{"more than 8 prefixed attributes with different expanded names", `<a xmlns:p="u" xmlns:q="v" p:a="1" p:b="1" p:c="1" p:d="1" p:e="1" p:f="1" p:g="1" p:h="1" q:a="1"/>`, "opened"},
	}
	for _, item := range cases {
		if got := strictOpenMessage(t, strictPackageWith(t, strictWorkbookText(item.inside))); got != item.want {
			t.Errorf("%s: got %q, want %q", item.label, got, item.want)
		}
	}
}

func TestANamespaceURIIsComparedAfterItsReferencesAreDecoded(t *testing.T) {
	encoded := "http://schemas.openxmlformats.org/spreadsheetml/2006/m&#x61;in"
	sheet := `<?xml version="1.0"?><x:worksheet xmlns:x="` + encoded + `"><x:sheetData><x:row r="1">` +
		`<x:c r="A1" t="inlineStr"><x:is><x:t>{{m}}</x:t></x:is></x:c></x:row></x:sheetData></x:worksheet>`
	source := strictPackageWith(t, strictWorkbookText(""), sheet)
	filled := tplFill(t, source, []map[string]any{{"m": "one"}, {"m": "two"}}, nil, TemplateOptions{})
	assertPackageStrict(t, filled.data)
	rows := tplRowsOf(t, filled.data, 0)
	if len(rows) != 2 {
		t.Fatalf("got %d rows", len(rows))
	}
	for number, want := range map[int]string{1: "one", 2: "two"} {
		if text, _ := rows[number][0].AsText(); text != want {
			t.Errorf("row %d: got %q", number, text)
		}
	}
	rowAfterData := strings.Replace(sheet, "</x:sheetData>", "</x:sheetData><x:row/>", 1)
	got := strictOpenMessage(t, strictPackageWith(t, strictWorkbookText(""), rowAfterData))
	if !strings.HasPrefix(got, "BAD_XML "+strictSheetPart) {
		t.Errorf("got %q", got)
	}
}

func strictSplitOutcome(data []byte, cuts ...int) string {
	scanner := newStrictXMLScanner(noopScanHandler{}, "part.xml")
	scanner.minFill = 1
	if err := scanner.scan(&cutReader{data: data, cuts: cuts}); err != nil {
		return err.Error()
	}
	return "ok"
}

func TestEverySplitOfTheInputGivesTheSameResultAsTheWholeInput(t *testing.T) {
	var documents []string
	for _, item := range strictRefused {
		documents = append(documents, strictWorkbookText(item.inside))
	}
	for _, item := range strictDeclarations {
		documents = append(documents, strictWorkbookText("", item.inside))
	}
	for _, item := range strictAccepted {
		documents = append(documents, strictWorkbookText(item.inside))
	}
	for _, item := range strictDeclarationsAccepted {
		documents = append(documents, strictWorkbookText("", item.inside))
	}
	documents = append(documents,
		`<?xml version="1.0"?><a x="&amp;&#x41;&#65;">t&lt;&#x1F600;]]&gt;<!-- c - d --><?pi a?></a>`,
		`<root xmlns:p=""a="1"/>`,
		`<root xmlns:p=""a="&bad;"/>`,
	)
	for _, document := range documents {
		data := []byte(document)
		whole := strictSplitOutcome(data, len(data))
		for split := 0; split <= len(data); split++ {
			if got := strictSplitOutcome(data, split); got != whole {
				t.Fatalf("%q at %d: got %q, want %q", document, split, got, whole)
			}
			if got := strictSplitOutcome(data, split, 1, 1, 1); got != whole {
				t.Fatalf("%q at %d with small reads: got %q, want %q", document, split, got, whole)
			}
		}
	}
}

func TestAByteOrderMarkThatArrivesInPiecesIsStillRemovedBeforeTheDeclaration(t *testing.T) {
	data := append([]byte{0xef, 0xbb, 0xbf}, `<?xml version="1.0"?><a/>`...)
	for first := 0; first <= len(data); first++ {
		for _, size := range []int{1, 2, 3} {
			cuts := []int{first}
			for at := first; at < len(data); at += size {
				cuts = append(cuts, size)
			}
			if got := strictSplitOutcome(data, cuts...); got != "ok" {
				t.Fatalf("first read %d, size %d: %s", first, size, got)
			}
		}
	}
}

type emptyFirstReader struct {
	data  []byte
	empty int
}

func (r *emptyFirstReader) Read(buffer []byte) (int, error) {
	if r.empty > 0 {
		r.empty--
		return 0, nil
	}
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	count := copy(buffer, r.data)
	r.data = r.data[count:]
	return count, nil
}

func TestAByteOrderMarkAfterEmptyReadsIsStillRemoved(t *testing.T) {
	data := append([]byte{0xef, 0xbb, 0xbf}, `<?xml version="1.0"?><a/>`...)
	scanner := newStrictXMLScanner(noopScanHandler{}, "part.xml")
	scanner.minFill = 1
	if err := scanner.scan(&emptyFirstReader{data: data, empty: 3}); err != nil {
		t.Fatal(err)
	}
}

func TestTheReadersKeepTheirBehaviourForADeclaredEncodingAndForReferences(t *testing.T) {
	sheet := `<?xml version="1.0" encoding="ISO-8859-1"?><worksheet xmlns="` + tplMainNS + `"><sheetData><row r="1">` + tplInline("A1", "a&#xD83D;&#xDE00;b") + `</row></sheetData></worksheet>`
	data := singleSheetPackage(t, sheet)
	rows := tplRowsOf(t, data, 0)
	if text, _ := rows[1][0].AsText(); text != "a\U0001F600b" {
		t.Fatalf("got %q", text)
	}
}

func TestTheStrictScannerChecksTextAndAttributesThatTheHandlerDoesNotWant(t *testing.T) {
	for _, item := range strictRefused {
		if item.message == messageUnbound {
			continue
		}
		data := []byte(strictWorkbookText(item.inside))
		if got := strictSplitOutcome(data, len(data)); got == "ok" || !strings.Contains(got, item.message) {
			t.Errorf("%s: got %q", item.label, got)
		}
		if err := strictRewriteProblem(data); err == nil || !bytes.Contains([]byte(err.Error()), []byte(item.message)) {
			t.Errorf("%s: the rewriter gave %v", item.label, err)
		}
	}
}
