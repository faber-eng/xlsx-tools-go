package xlsx

import (
	"bytes"
	"strings"
	"testing"
)

var cellTextSpaces = []rune{
	0x09, 0x0A, 0x0D, 0x20, 0x85, 0xA0, 0x1680, 0x2000, 0x2001, 0x2002, 0x2003, 0x2004, 0x2005, 0x2006, 0x2007, 0x2008, 0x2009, 0x200A,
	0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF,
}

var cellTextNotSpaces = []rune{
	0x21, 0x84, 0x86, 0x9F, 0xA1, 0x167F, 0x1681, 0x180E, 0x1FFF, 0x200B, 0x2027, 0x202A, 0x2030, 0x2060, 0x2FFF, 0x3001, 0xFEFE,
}

func withOldSpaceAttributes(part []byte) []byte {
	return bytes.ReplaceAll(part, []byte("<is><t>"), []byte("<is><t"+spaceAttribute+">"))
}

type cellTextCase struct {
	text, want string
	kept       bool
}

func cellTextCases() []cellTextCase {
	long := strings.Repeat("a", maxCellTextLength-1)
	cases := []cellTextCase{
		{"\x01 abc", " abc", true}, {"abc \x01", "abc ", true}, {"\xff abc", " abc", true}, {"abc \xff", "abc ", true}, {"\x0b abc", " abc", true},
		{" _x0041_", " _x0041_", true}, {" <b>", " <b>", true}, {"   ", "   ", true},
		{long + " tail", long + " ", true}, {long[1:] + " \U0001F600", long[1:] + " ", true},
		{"abc", "abc", false}, {"a  b", "a  b", false}, {"a\tb", "a\tb", false}, {"a\nb", "a\nb", false}, {"one\r\ntwo & three", "one\r\ntwo & three", false},
		{"<b>", "<b>", false}, {`"`, `"`, false}, {"_x0041_", "_x0041_", false}, {"_x0020_a", "_x0020_a", false}, {"\x01abc\x02", "abc", false},
		{"\U0001F600 text \U0001F600", "\U0001F600 text \U0001F600", false}, {"\u65e5\u672c \u8a9e", "\u65e5\u672c \u8a9e", false},
		{long + "a ", long + "a", false}, {long + "\U0001F600", long, false},
	}
	for _, space := range cellTextSpaces {
		text := string(space)
		cases = append(cases, cellTextCase{text + "abc", text + "abc", true}, cellTextCase{"abc" + text, "abc" + text, true}, cellTextCase{text, text, true}, cellTextCase{"a" + text + "b", "a" + text + "b", false})
	}
	for _, character := range cellTextNotSpaces {
		text := string(character)
		cases = append(cases, cellTextCase{text + "abc" + text, text + "abc" + text, false})
	}
	return cases
}

func TestCellTextHasTheSpaceAttributeOnlyForAnEdgeSpace(t *testing.T) {
	for index, item := range append(cellTextCases(), cellTextCase{"\x01", "", true}) {
		cell := &gridCell{kind: kindText, text: item.text}
		var numbers rowNumbers
		numbers.reset(1)
		tag := "t>"
		if item.kept {
			tag = `t xml:space="preserve">`
		}
		content := tag + string(appendExcelText(nil, item.want)) + "</"
		plain := string(appendCellXML([]byte("before"), []byte("A"), []byte("1"), 0, cell, &numbers, 0))
		if want := `before<c r="A1" s="0" t="inlineStr"><is><` + content + "t></is></c>"; plain != want {
			t.Errorf("case %d %.20q: got %.120q, want %.120q", index, item.text, plain, want)
		}
		prefixed := string(appendPrefixedCellXML(nil, newCellTags("x"), []byte("A"), []byte("1"), 0, cell, &numbers, 0))
		if want := `<x:c r="A1" s="0" t="inlineStr"><x:is><x:` + content + "x:t></x:is></x:c>"; prefixed != want {
			t.Errorf("case %d %.20q with a prefix: got %.120q, want %.120q", index, item.text, prefixed, want)
		}
	}
}

func TestReaderGivesEachCellTextWithItsSpace(t *testing.T) {
	cases := cellTextCases()
	var file bytes.Buffer
	writer, err := NewWriter(&file, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range cases {
		if err := writer.WriteRows([]Row{{Cells: []Cell{{Value: Text(item.text)}}}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	index := 0
	for row, err := range ReadRowsFromBytes(t, file.Bytes(), ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := row.Values[0].AsText(); got != cases[index].want {
			t.Errorf("case %d: got %.20q, want %.20q", index, got, cases[index].want)
		}
		index++
	}
	if index != len(cases) {
		t.Errorf("%d rows, want %d", index, len(cases))
	}
}
