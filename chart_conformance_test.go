package xlsx

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type conformanceChartSeries struct {
	Values string `json:"values"`
	Key    string `json:"key"`
	Name   string `json:"name"`
	Color  string `json:"color"`
}

type conformanceChart struct {
	Type          ChartType                `json:"type"`
	Grouping      ChartGrouping            `json:"grouping"`
	Cell          string                   `json:"cell"`
	Width         int                      `json:"width"`
	Height        int                      `json:"height"`
	OffsetX       int                      `json:"offsetX"`
	OffsetY       int                      `json:"offsetY"`
	DataSheet     string                   `json:"dataSheet"`
	Categories    string                   `json:"categories"`
	CategoriesKey string                   `json:"categoriesKey"`
	Series        []conformanceChartSeries `json:"series"`
	Title         string                   `json:"title"`
	XAxisTitle    string                   `json:"xAxisTitle"`
	YAxisTitle    string                   `json:"yAxisTitle"`
	Legend        ChartLegend              `json:"legend"`
	DataLabels    json.RawMessage          `json:"dataLabels"`
	NumberFormat  string                   `json:"numberFormat"`
	Gridlines     *bool                    `json:"gridlines"`
	Markers       *bool                    `json:"markers"`
}

func (c conformanceChart) labels() ChartLabels {
	switch string(c.DataLabels) {
	case "", "null", "false":
		return LabelsNone
	case "true":
		return LabelsValue
	}
	var text string
	if err := json.Unmarshal(c.DataLabels, &text); err != nil {
		return ChartLabels("invalid")
	}
	return ChartLabels(text)
}

func (c conformanceChart) toChart() Chart {
	series := make([]ChartSeries, len(c.Series))
	for index, item := range c.Series {
		series[index] = ChartSeries{Values: item.Values, Key: item.Key, Name: item.Name, Color: item.Color}
	}
	return Chart{
		Type: c.Type, Grouping: c.Grouping, Width: c.Width, Height: c.Height, OffsetX: c.OffsetX, OffsetY: c.OffsetY,
		DataSheet: c.DataSheet, Categories: c.Categories, CategoriesKey: c.CategoriesKey, Series: series,
		Title: c.Title, XAxisTitle: c.XAxisTitle, YAxisTitle: c.YAxisTitle, Legend: c.Legend, DataLabels: c.labels(),
		NumberFormat: c.NumberFormat, NoGridlines: c.Gridlines != nil && !*c.Gridlines, NoMarkers: c.Markers != nil && !*c.Markers,
	}
}

func loadConformanceChartCases(t *testing.T) []conformanceCase {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", "conformance", "chart-cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []conformanceCase
	if err := json.Unmarshal(content, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func checkChartError(testCase conformanceCase, err error) error {
	var chartErr *ChartError
	if err == nil || !errors.As(err, &chartErr) {
		return fmt.Errorf("want a ChartError %s, got %v", testCase.Code, err)
	}
	if string(chartErr.Code) != testCase.Code {
		return fmt.Errorf("want code %s, got %s: %s", testCase.Code, chartErr.Code, chartErr.Message)
	}
	expected, readErr := os.ReadFile(filepath.Join("testdata", "conformance", testCase.Name, "message.txt"))
	if readErr == nil && chartErr.Message != strings.ReplaceAll(string(expected), "writeObjects", "WriteObjects") {
		return fmt.Errorf("want message %q, got %q", expected, chartErr.Message)
	}
	return nil
}

func TestChartConformanceCasesExist(t *testing.T) {
	cases := loadConformanceChartCases(t)
	if len(cases) < 30 {
		t.Fatalf("only %d chart cases", len(cases))
	}
	for _, testCase := range cases {
		if testCase.Error == "ChartError" && testCase.Code == "" {
			t.Fatalf("%s has no code", testCase.Name)
		}
	}
}
