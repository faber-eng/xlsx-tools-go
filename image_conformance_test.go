package xlsx

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type conformanceImage struct {
	Fixture string `json:"fixture"`
	Via     string `json:"via"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Alt     string `json:"alt"`
}

type conformanceResolve struct {
	Fixture string `json:"fixture"`
	UriOf   string `json:"uriOf"`
	File    string `json:"file"`
	Throw   string `json:"throw"`
}

type conformanceWidthsFill struct {
	Times int     `json:"times"`
	Value float64 `json:"value"`
	Last  float64 `json:"last"`
}

type imageConformanceResult struct {
	Images        int `json:"images"`
	SkippedImages int `json:"skippedImages"`
}

type conformanceAddImage struct {
	Fixture string `json:"fixture"`
	Via     string `json:"via"`
	Cell    string `json:"cell"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	OffsetX int    `json:"offsetX"`
	OffsetY int    `json:"offsetY"`
	Alt     string `json:"alt"`
}

func fixtureBytes(t testing.TB, name string) []byte {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", "conformance", "_fixtures", name))
	if err != nil {
		return nil
	}
	return content
}

func fixtureDataURI(name, mediaType string) string {
	content, _ := os.ReadFile(filepath.Join("testdata", "conformance", "_fixtures", name))
	if mediaType == "" {
		mediaType = "image/png"
	}
	return "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(content)
}

func fixtureSource(fixture, via string) ImageSource {
	path := filepath.Join("testdata", "conformance", "_fixtures", fixture)
	content, _ := os.ReadFile(path)
	switch via {
	case "file":
		return ImageFile(path)
	case "dataUri":
		return ImageDataURI(fixtureDataURI(fixture, ""))
	case "reader":
		return ImageReader(bytes.NewReader(content))
	}
	return ImageBytes(content)
}

func (i conformanceImage) value() ImageValue {
	return Image(fixtureSource(i.Fixture, i.Via)).WithSize(i.Width, i.Height).WithAlt(i.Alt)
}

var conformanceHTMLToken = regexp.MustCompile(`\{\{(uri|path):([^}|]+)(?:\|([^}]+))?\}\}`)

func expandConformanceHTML(text string) string {
	return conformanceHTMLToken.ReplaceAllStringFunc(text, func(match string) string {
		parts := conformanceHTMLToken.FindStringSubmatch(match)
		if parts[1] == "uri" {
			return fixtureDataURI(parts[2], parts[3])
		}
		path, _ := filepath.Abs(filepath.Join("testdata", "conformance", "_fixtures", parts[2]))
		return filepath.ToSlash(path)
	})
}

func (r *conformanceResolve) source() (ImageSource, error) {
	switch {
	case r.Throw != "":
		return nil, errors.New(r.Throw)
	case r.UriOf != "":
		return ImageDataURI(fixtureDataURI(r.UriOf, "")), nil
	case r.File != "":
		return ImageFile(filepath.Join("testdata", "conformance", "_fixtures", r.File)), nil
	}
	return fixtureSource(r.Fixture, ""), nil
}

func resolverFrom(entries map[string]*conformanceResolve) func(src string) (ImageSource, error) {
	if entries == nil {
		return nil
	}
	return func(src string) (ImageSource, error) {
		entry := entries[src]
		if entry == nil {
			return nil, nil
		}
		return entry.source()
	}
}

func (w conformanceWidthsFill) widths() []float64 {
	widths := make([]float64, w.Times)
	for index := range widths {
		widths[index] = w.Value
	}
	widths[w.Times-1] = w.Last
	return widths
}

func loadConformanceImageCases(t *testing.T) []conformanceCase {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", "conformance", "image-cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []conformanceCase
	if err := json.Unmarshal(content, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func readConformanceResult(t *testing.T, name string) (imageConformanceResult, bool) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", "conformance", "_results", name+".json"))
	if err != nil {
		return imageConformanceResult{}, false
	}
	var result imageConformanceResult
	if err := json.Unmarshal(content, &result); err != nil {
		t.Fatal(err)
	}
	return result, true
}

func checkConformanceError(testCase conformanceCase, err error) error {
	if err == nil {
		return fmt.Errorf("want %s, got no error", testCase.Error)
	}
	var imageErr *ImageError
	switch testCase.Error {
	case "SheetRowLimitError":
		if !errors.Is(err, ErrSheetRowLimit) {
			return fmt.Errorf("want %s, got %v", testCase.Error, err)
		}
	case "Error":
		message, readErr := os.ReadFile(filepath.Join("testdata", "conformance", testCase.Name, "message.txt"))
		if readErr == nil && !strings.Contains(err.Error(), string(message)) {
			return fmt.Errorf("want the message %q, got %v", message, err)
		}
	case "ChartError":
		return checkChartError(testCase, err)
	case "ImageError":
		if !errors.As(err, &imageErr) {
			return fmt.Errorf("want %s, got %v", testCase.Error, err)
		}
	}
	return nil
}

func TestImageConformanceFixturesExist(t *testing.T) {
	for _, testCase := range loadConformanceImageCases(t) {
		if strings.TrimSpace(testCase.Name) == "" {
			t.Fatal("a case has no name")
		}
	}
	if len(fixtureBytes(t, "red-60x40.png")) == 0 {
		t.Fatal("the fixtures are missing")
	}
}
