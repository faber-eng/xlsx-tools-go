package xlsx

import (
	"bytes"
	"io"
	"testing"
)

const (
	utf8Tail      = " is not valid XML: the part has bytes that are not UTF-8"
	characterTail = " is not valid XML: the part has a character that XML does not allow"
	emoji         = "\U0001F600"
)

type noopScanHandler struct{}

func (noopScanHandler) wantsText() bool                   { return false }
func (noopScanHandler) open([]byte, *xmlAttributes) error { return nil }
func (noopScanHandler) text([]byte) error                 { return nil }
func (noopScanHandler) close([]byte) error                { return nil }

type cutReader struct {
	data  []byte
	cuts  []int
	sizes []int
}

func (r *cutReader) Read(buffer []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	count := min(len(buffer), len(r.data))
	if len(r.cuts) > 0 {
		count = min(count, r.cuts[0])
		r.cuts = r.cuts[1:]
	}
	copy(buffer, r.data[:count])
	r.data = r.data[count:]
	r.sizes = append(r.sizes, count)
	return count, nil
}

func strictScanProblem(data []byte, cuts ...int) error {
	scanner := newStrictXMLScanner(noopScanHandler{}, "p.xml")
	return scanner.scan(&cutReader{data: data, cuts: cuts})
}

func strictRewriteProblem(data []byte, cuts ...int) error {
	handler := &xmlRewriteHandler{
		open:  func([]byte, *xmlAttributes, *xmlTagEdit) error { return nil },
		close: func([]byte, *xmlTagEdit) error { return nil },
	}
	return rewriteXMLStrict(&cutReader{data: data, cuts: cuts}, handler, "p.xml", io.Discard)
}

func scanOutcomes(data []byte, cuts ...int) []error {
	return []error{strictScanProblem(data, cuts...), strictRewriteProblem(data, cuts...)}
}

func insertBeforeLastClose(data []byte, insert string) []byte {
	cut := bytes.LastIndex(data, []byte("</"))
	out := append([]byte{}, data[:cut]...)
	out = append(out, insert...)
	return append(out, data[cut:]...)
}

type utf8PartCase struct {
	seed int
	part string
}

var utf8PartCases = []utf8PartCase{
	{1, "xl/worksheets/sheet1.xml"},
	{1, "xl/workbook.xml"},
	{1, "xl/_rels/workbook.xml.rels"},
	{1, "[Content_Types].xml"},
	{1, "_rels/.rels"},
	{1, "xl/styles.xml"},
	{5, "xl/sharedStrings.xml"},
	{1, "xl/tables/table1.xml"},
	{1, "xl/drawings/drawing1.xml"},
	{1, "xl/charts/chart1.xml"},
}

func TestStrictPartWithBadByteGivesTheNamedText(t *testing.T) {
	seeds := buildTemplateSeeds(t)
	cases := []struct {
		label  string
		insert string
		tail   string
	}{
		{"lone 0xFF", "\xff", utf8Tail},
		{"NUL", "\x00", characterTail},
	}
	for _, item := range utf8PartCases {
		for _, bad := range cases {
			t.Run(item.part+"/"+bad.label, func(t *testing.T) {
				seed := seeds[item.seed]
				data := seed.withPart(item.part, func(part []byte) []byte { return insertBeforeLastClose(part, bad.insert) })
				_, err := tplOpen(t, data, seed.options)
				expectBadXML(t, err, item.part+bad.tail)
			})
		}
	}
}

func TestStrictPartWithGoodTextOpensAndFills(t *testing.T) {
	seeds := buildTemplateSeeds(t)
	for _, item := range utf8PartCases {
		t.Run(item.part, func(t *testing.T) {
			seed := seeds[item.seed]
			data := seed.withPart(item.part, func(part []byte) []byte {
				return insertBeforeLastClose(part, "\u00e9 \u65e5\u672c "+emoji+"\t\n\r\u0085\u007f\ufeff")
			})
			template, err := tplOpen(t, data, seed.options)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			template.Close()
		})
	}
}
