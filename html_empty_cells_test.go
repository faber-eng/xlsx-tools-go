package xlsx

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

func emptyRowspanHTML(rows int) []byte {
	var head strings.Builder
	head.WriteString("<table><tr>")
	for index := 0; index < 16; index++ {
		head.WriteString(`<td rowspan="65534" colspan="1000"></td>`)
	}
	head.WriteString("<td>x</td>")
	head.WriteString(strings.Repeat("<tr><td>", rows))
	return []byte(head.String())
}

func emptyColspanHTML(rows int) []byte {
	row := "<tr>" + strings.Repeat("<td colspan=1000>", 16)
	return []byte("<table>" + strings.Repeat(row, rows) + "</table>")
}

func measureSlots(t *testing.T, data []byte, options ...OpenOption) (int, error, time.Duration, uint64) {
	t.Helper()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	started := time.Now()
	slots, err := slotsOf(data, options...)
	elapsed := time.Since(started)
	runtime.ReadMemStats(&after)
	return slots, err, elapsed, after.TotalAlloc - before.TotalAlloc
}

func TestEmptyHTMLCellsDoNotPadTheRow(t *testing.T) {
	inputs := map[string][]byte{
		"empty rowspan cells": emptyRowspanHTML(20000),
		"empty colspan cells": emptyColspanHTML(20000),
	}
	for name, data := range inputs {
		_, err, elapsed, allocated := measureSlots(t, data, WithMaxCells(maxCellsTestLimit))
		if elapsed > 5*time.Second {
			t.Errorf("%s took %v", name, elapsed)
		}
		if allocated > 512<<20 {
			t.Errorf("%s allocated %d MB", name, allocated>>20)
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCoveredColumnsCostNothingWithoutALimit(t *testing.T) {
	_, err, elapsed, _ := measureSlots(t, emptyRowspanHTML(20000))
	if err != nil || elapsed > time.Second {
		t.Errorf("got %v after %v", err, elapsed)
	}
}

func TestMaxCellsFiresOnTheSlotsHandedOut(t *testing.T) {
	data := emptyRowspanHTML(20)
	if _, err := slotsOf(data, WithMaxCells(10000)); err == nil {
		t.Fatal("limit 10000 did not fire")
	} else {
		expectLimit(t, err, "limit 10000")
	}
	slots, err := slotsOf(data, WithMaxCells(1000000))
	if err != nil || slots != 16001 {
		t.Errorf("got %d slots, %v", slots, err)
	}
}

func TestEmptyHTMLCellsKeepTheColumnsOfLaterCells(t *testing.T) {
	file := []byte("<table><tr><td><td colspan=2><td>b<td><tr><td rowspan=2><td>c<tr><td>d<td>e</table>")
	got := textValues(t, file, ReadOptions{})
	want := "[[<nil> <nil> <nil> b] [<nil> c] [<nil> d e]]"
	if text := fmt.Sprint(got); text != want {
		t.Errorf("got %s, want %s", text, want)
	}
}

func TestCoveredColumnsAreSkippedInBlocks(t *testing.T) {
	var file strings.Builder
	file.WriteString(`<table><tr><td rowspan=3 colspan=200>a<td>b<tr><td>c<tr><td>d<tr><td>e</table>`)
	rows := textRows(t, []byte(file.String()), ReadOptions{})
	if len(rows) != 4 || len(rows[1].Values) != 201 || len(rows[2].Values) != 201 || len(rows[3].Values) != 1 {
		t.Fatalf("got %d rows", len(rows))
	}
	if rows[1].Values[200].text != "c" || rows[2].Values[200].text != "d" || rows[3].Values[0].text != "e" {
		t.Error("cells in wrong columns")
	}
}

func TestHTMLHintsSurviveTheNextTags(t *testing.T) {
	file := []byte(`<table><tr><td x:str="AAAA"><td x:str="BBBB"><tr class="CCCCCCC"></table>`)
	rows := textRows(t, file, ReadOptions{})
	if len(rows) < 1 || len(rows[0].Values) != 2 || rows[0].Values[0].text != "AAAA" || rows[0].Values[1].text != "BBBB" {
		t.Errorf("got %+v", rows)
	}
	mixed := []byte(`<table><tr><td x:num="12" x:bool="1">q<td x:err="#N/A" x:str="long text here">r<td x:num="7">s<tr></table>`)
	again := textRows(t, mixed, ReadOptions{})
	if len(again) < 1 || len(again[0].Values) != 3 || again[0].Values[1].text != "long text here" || again[0].Values[2].number != 7 {
		t.Fatalf("got %+v", again)
	}
}

func TestSpreadsheetMLHugeIntegersFailAsRowLimit(t *testing.T) {
	for _, span := range []string{"4294967295", "3000000000", "2147483647", "1e300"} {
		data := spreadsheetML(smlWorksheet(`<Row ss:Span="`+span+`"><Cell><Data ss:Type="String">a</Data></Cell></Row><Row><Cell><Data ss:Type="Number">7</Data></Cell></Row>`), "")
		failure := textFailure(t, data, ReadOptions{})
		if failure == nil || failure.Code != CodeBadValue {
			t.Errorf("span %s: got %v", span, failure)
		}
	}
	index := spreadsheetML(smlWorksheet(`<Row ss:Index="4294967295"><Cell><Data ss:Type="String">a</Data></Cell></Row>`), "")
	if failure := textFailure(t, index, ReadOptions{}); failure == nil || failure.Code != CodeBadValue {
		t.Errorf("row index: got %v", failure)
	}
	cell := spreadsheetML(smlWorksheet(`<Row><Cell ss:Index="4294967295"><Data ss:Type="String">a</Data></Cell></Row>`), "")
	if failure := textFailure(t, cell, ReadOptions{}); failure == nil || failure.Code != CodeLimit {
		t.Errorf("cell index: got %v", failure)
	}
	merge := spreadsheetML(smlWorksheet(`<Row><Cell ss:MergeAcross="4294967295"><Data ss:Type="String">a</Data></Cell><Cell><Data ss:Type="String">b</Data></Cell></Row>`), "")
	if failure := textFailure(t, merge, ReadOptions{}); failure == nil || failure.Code != CodeLimit {
		t.Errorf("merge across: got %v", failure)
	}
}

func TestHTMLSpanOfHugeNumbersIsCapped(t *testing.T) {
	file := []byte(`<table><tr><td colspan=4294967295>a<td>b<td rowspan=99999999999>c</table>`)
	rows := textRows(t, file, ReadOptions{})
	if len(rows) != 1 || len(rows[0].Values) != 1002 {
		t.Errorf("got %d rows", len(rows))
	}
}
