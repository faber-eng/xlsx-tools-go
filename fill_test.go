package xlsx

import (
	"bytes"
	"regexp"
	"strconv"
	"testing"
)

func TestCellHasNoFillUnlessBackgroundColorIsAColor(t *testing.T) {
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	backgrounds := []string{"", "none", " Transparent ", "#fff", "FFFF00"}
	cells := make([]Cell, len(backgrounds))
	for index, background := range backgrounds {
		cells[index] = Cell{Value: Text("x"), Style: Style{BackgroundColor: background}}
	}
	if err := writer.WriteRows([]Row{{Cells: cells}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	parts := unzipParts(t, output.Bytes())
	fills := regexp.MustCompile(`<fill>.*?</fill>`).FindAllString(string(parts["xl/styles.xml"]), -1)
	formats := regexp.MustCompile(`<xf [^>]*fillId="(\d+)"[^>]*xfId="0" applyFont`).FindAllStringSubmatch(string(parts["xl/styles.xml"]), -1)
	styleIndexes := regexp.MustCompile(`<c r="[A-Z]+1" s="(\d+)"`).FindAllStringSubmatch(string(parts["xl/worksheets/sheet1.xml"]), -1)
	if len(styleIndexes) != len(backgrounds) {
		t.Fatalf("got %d cells, want %d", len(styleIndexes), len(backgrounds))
	}
	const none = `<fill><patternFill patternType="none"/></fill>`
	want := []string{none, none, none, solidFill("FFFFFFFF"), solidFill("FFFFFF00")}
	for index, match := range styleIndexes {
		styleIndex, _ := strconv.Atoi(match[1])
		fillID, _ := strconv.Atoi(formats[styleIndex-1][1])
		if got := fills[fillID]; got != want[index] {
			t.Errorf("cell %d (%q): fill %s, want %s", index, backgrounds[index], got, want[index])
		}
	}
}

func solidFill(argb string) string {
	return `<fill><patternFill patternType="solid"><fgColor rgb="` + argb + `"/></patternFill></fill>`
}
