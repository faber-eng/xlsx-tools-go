package xlsx

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func readUntilFailure(t *testing.T, file []byte) (string, ReadErrorCode) {
	t.Helper()
	workbook, err := OpenWorkbookReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	rows := ""
	for row, err := range workbook.Rows(ReadOptions{}) {
		if err != nil {
			var failure *ReadError
			if !errors.As(err, &failure) {
				t.Fatal(err)
			}
			return rows, failure.Code
		}
		cells := make([]string, 0, len(row.Values))
		for _, value := range row.Values {
			if number, ok := value.AsNumber(); ok {
				cells = append(cells, fmt.Sprint(number))
			} else if value.IsEmpty() {
				cells = append(cells, "")
			} else {
				t.Fatalf("row %d has a value that is not a number", row.Number)
			}
		}
		rows += fmt.Sprintf("%d[%s]", row.Number, strings.Join(cells, " "))
	}
	return rows, ""
}

type damagedCase struct {
	name string
	xml  string
	rows string
	code ReadErrorCode
}

func checkDamagedCases(t *testing.T, cases []damagedCase, build func(xml string) []byte) {
	t.Helper()
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			rows, code := readUntilFailure(t, build(test.xml))
			if rows != test.rows || code != test.code {
				t.Errorf("got rows %q and code %q, want %q and %q", rows, code, test.rows, test.code)
			}
		})
	}
}

func TestSheetDataMustCloseAtTheDepthOfItsStart(t *testing.T) {
	row := `<row r="1"><c r="A1"><v>1</v></c></row>`
	second := `<row r="2"><c r="A2"><v>2</v></c></row>`
	third := `<row r="3"><c r="A3"><v>3</v></c></row>`
	cases := []damagedCase{
		{"valid", `<sheetData>` + row + `</sheetData>`, "1[1]", ""},
		{"self-closing", `<sheetData/>`, "", ""},
		{"inside another element", `<w><sheetData>` + row + `</sheetData></w>`, "1[1]", ""},
		{"nested", `<sheetData><sheetData>` + row + `</sheetData></sheetData>`, "1[1]", ""},
		{"extLst in a row", `<sheetData><row r="1"><c r="A1"><v>1</v></c><extLst><ext><q:row>7</q:row></ext></extLst></row>` + second + `</sheetData>`, "1[1]2[2]", ""},
		{"extLst in a cell", `<sheetData><row r="1"><c r="A1"><v>1</v><extLst><ext><q:v>7</q:v><q:c/></ext></extLst></c></row>` + second + `</sheetData>`, "1[1]2[2]", ""},
		{"self-closing extLst", `<sheetData><row r="1"><c r="A1"><v>1</v><extLst/></c><extLst /></row>` + second + `</sheetData>`, "1[1]2[2]", ""},
		{"extLst inside extLst", `<sheetData><row r="1"><c r="A1"><v>1</v></c><extLst><ext><q:extLst a="/>"><q:row/></q:extLst><q:extLst/><q:row>7</q:row></ext></extLst></row>` + second + `</sheetData>`, "1[1]2[2]", ""},
		{"long extLst with nested ones", `<sheetData><row r="1"><c r="A1"><v>1</v></c><extLst><ext>` + strings.Repeat(`<q:extLst a="1"><q:row>7</q:row></q:extLst>`, 30000) + `</ext></extLst></row>` + second + `</sheetData>`, "1[1]2[2]", ""},
		{"extLst that does not close", `<sheetData><row r="1"><c r="A1"><v>1</v></c><extLst><ext></row>` + second + `</sheetData>`, "", CodeBadXML},
		{"self-closing row", `<sheetData><row r="1"/>` + second + `</sheetData>`, "1[]2[2]", ""},
		{"row start with a wrong name", `<sheetData>` + row + strings.Replace(second, "<row", "<rox", 1) + `</sheetData>`, "1[1]", CodeBadXML},
		{"row end with a wrong name", `<sheetData>` + row + strings.Replace(second, "</row>", "</rox>", 1) + third + `</sheetData>`, "1[1]", CodeBadXML},
		{"last row end with a wrong name", `<sheetData>` + row + strings.Replace(second, "</row>", "</rox>", 1) + `</sheetData>`, "1[1]", CodeBadXML},
		{"fault far after the data", `<sheetData>` + row + `</sheetData>` + strings.Repeat(`<f a="1"/>`, 30000) + `</x>`, "1[1]", ""},
		{"wrong end tag after the data", `<sheetData>` + row + `</sheetData></x>`, "1[1]", ""},
		{"row end without a start", `<sheetData></row></sheetData>`, "", CodeBadXML},
		{"row end before the data", `</row></sheetData>`, "", CodeBadXML},
		{"no start of the data", `<cols><c r="A1"><v>1</v></c></row></sheetData>`, "", CodeBadXML},
		{"wrong start of the data", `<sheetDat>` + row + `</sheetData>`, "1[1]", CodeBadXML},
		{"row that does not close", `<sheetData>` + row + `<row r="2"><c r="A2"><v>2</v></c></sheetData>`, "1[1]", CodeBadXML},
		{"element that does not close", `<sheetData><x>` + row + `</sheetData>`, "1[1]", CodeBadXML},
	}
	plain := `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`
	checkDamagedCases(t, cases, func(xml string) []byte {
		return buildTestXLSX(t, plain+xml+`</worksheet>`, buildOptions{})
	})
	prefixed := `<p:worksheet xmlns:p="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`
	t.Run("with a prefix", func(t *testing.T) {
		checkDamagedCases(t, cases, func(xml string) []byte {
			marked := strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(xml, "<", "<p:"), "<p:/", "</p:"), "p:q:", "q:")
			return buildTestXLSX(t, prefixed+marked+`</p:worksheet>`, buildOptions{})
		})
	})
}

func TestSpreadsheetMLTableMustCloseAtTheDepthOfItsStart(t *testing.T) {
	data := `<Data ss:Type="Number">5</Data>`
	row := `<Row><Cell>` + data + `</Cell></Row>`
	checkDamagedCases(t, []damagedCase{
		{"valid", `<Table>` + row + `</Table>`, "1[5]", ""},
		{"self-closing", `<Table/>`, "", ""},
		{"cell end without a start", `<Table><Row>` + data + `</Cell></Row></Table>`, "1[]", CodeBadXML},
		{"row that does not close", `<Table>` + row + `<Row><Cell>` + data + `</Cell></Table>`, "1[5]", CodeBadXML},
		{"row start with a wrong name", `<Table>` + row + strings.Replace(row, "<Row", "<Rox", 1) + `</Table>`, "1[5]", CodeBadXML},
		{"row end with a wrong name", `<Table>` + row + strings.Replace(row, "</Row", "</Rox", 1) + row + `</Table>`, "1[5]", CodeBadXML},
		{"last row end with a wrong name", `<Table>` + row + strings.Replace(row, "</Row", "</Rox", 1) + `</Table>`, "1[5]", CodeBadXML},
		{"wrong start of the table", `<Tabl>` + row + `</Table>`, "1[5]", CodeBadXML},
		{"cells before the first row", `<Table><Rowx><Cell>` + data + `</Cell><Cell><Data ss:Type="Number">6</Data></Cell></Row></Table>`, "", CodeBadXML},
	}, func(xml string) []byte {
		return []byte(`<?xml version="1.0"?><Workbook xmlns="urn:schemas-microsoft-com:office:spreadsheet" xmlns:ss="urn:schemas-microsoft-com:office:spreadsheet"><Worksheet ss:Name="Sheet1">` + xml + `</Worksheet></Workbook>`)
	})
}

func TestNumbersCanHaveUnicodeSpacesAroundThem(t *testing.T) {
	for text, want := range map[string]float64{
		"\ufeff": 0, "\ufeff5": 5, "5\ufeff": 5, "\u00a0-1.5e3\u3000": -1500, "\ufeff 7 \ufeff": 7, "\u2028\t8": 8, " 9 ": 9,
	} {
		if got, ok := jsToNumber([]byte(text)); !ok || got != want {
			t.Errorf("%q gave %v, %v, want %v", text, got, ok, want)
		}
	}
	for _, text := range []string{"5\ufeff5", "\u200b5", "é5", "5é", "\xff5", "5\xbf"} {
		if got, ok := jsToNumber([]byte(text)); ok {
			t.Errorf("%q gave %v, want no number", text, got)
		}
	}
}

func TestALongNameInADirectoryThatIsNotCompleteGivesBadZip(t *testing.T) {
	good := buildTestXLSX(t, simpleSheetXML, buildOptions{})
	last := bytes.LastIndex(good, []byte{0x50, 0x4b, 0x01, 0x02})
	for _, length := range []uint16{maxZipNameBytes + 1, 2000, 0xffff} {
		damaged := bytes.Clone(good)
		binary.LittleEndian.PutUint16(damaged[last+28:], length)
		expectFailure(t, damaged, ReadOptions{}, CodeBadZip, "directory is not complete")
	}
}
