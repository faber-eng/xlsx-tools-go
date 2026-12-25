package xlsx

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const commentsFolder = "testdata/comments"

var commentPartPattern = regexp.MustCompile(`^(\[Content_Types\]\.xml|xl/comments\d+\.xml|xl/drawings/vmlDrawing\d+\.vml|xl/worksheets/(sheet\d+\.xml|_rels/sheet\d+\.xml\.rels))$`)

type commentNoteSpec struct {
	Text    string        `json:"text"`
	Rich    []richRunSpec `json:"rich"`
	Author  string        `json:"author"`
	Width   int           `json:"width"`
	Height  int           `json:"height"`
	Visible bool          `json:"visible"`
}

func (s commentNoteSpec) note() CommentNote {
	note := Comment(s.Text)
	if s.Rich != nil {
		note = RichComment(commentRuns(s.Rich)...)
	}
	note = note.WithAuthor(s.Author).WithSize(s.Width, s.Height)
	if s.Visible {
		note = note.Visible()
	}
	return note
}

func commentRuns(specs []richRunSpec) []TextRun {
	runs := make([]TextRun, len(specs))
	for index := range specs {
		runs[index] = specs[index].run()
	}
	return runs
}

type commentCellSpec struct {
	Value json.RawMessage  `json:"value"`
	Note  *commentNoteSpec `json:"note"`
	Image *struct {
		Base64 string `json:"base64"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	} `json:"image"`
	Style   *richStyleSpec `json:"style"`
	Colspan int            `json:"colspan"`
	Rowspan int            `json:"rowspan"`
}

type commentRowSpec struct {
	Cells    []commentCellSpec `json:"cells"`
	SkipRows int               `json:"skipRows"`
	Sparse   bool              `json:"sparse"`
	Repeat   int               `json:"repeat"`
	Pad      int               `json:"pad"`
}

type commentStepSpec struct {
	Call          string                       `json:"call"`
	HTML          string                       `json:"html"`
	Name          string                       `json:"name"`
	Cell          string                       `json:"cell"`
	Values        string                       `json:"values"`
	Rows          []commentRowSpec             `json:"rows"`
	Objects       []map[string]commentCellSpec `json:"objects"`
	ObjectColumns []struct {
		Key string `json:"key"`
	} `json:"objectColumns"`
}

type commentCaseSpec struct {
	Name    string `json:"name"`
	Options struct {
		rulesLayout
		RichText        bool      `json:"richText"`
		DetectNumbers   bool      `json:"detectNumbers"`
		AutoWidth       *bool     `json:"autoWidth"`
		ColumnWidths    []float64 `json:"columnWidths"`
		MaxRowHeight    float64   `json:"maxRowHeight"`
		WidthSampleRows int       `json:"widthSampleRows"`
	} `json:"options"`
	Steps []commentStepSpec `json:"steps"`
}

func (s commentCellSpec) content(t testing.TB) (Value, *LinkValue) {
	t.Helper()
	if !bytes.HasPrefix(s.Value, []byte("{")) {
		return rulesValue(t, s.Value), nil
	}
	var given struct {
		Rich    []richRunSpec   `json:"rich"`
		Date    string          `json:"date"`
		Formula string          `json:"formula"`
		Result  json.RawMessage `json:"result"`
		Link    string          `json:"link"`
		Text    *string         `json:"text"`
	}
	mustWrite(t, json.Unmarshal(s.Value, &given))
	switch {
	case given.Rich != nil:
		return RichText(commentRuns(given.Rich)...), nil
	case given.Date != "":
		moment, err := time.Parse(time.RFC3339, given.Date)
		mustWrite(t, err)
		return Date(moment), nil
	case given.Formula != "":
		return Formula(given.Formula).WithResult(rulesValue(t, given.Result)).Value(), nil
	}
	link := Link(given.Link)
	if given.Text != nil {
		link = link.WithText(Text(*given.Text))
	}
	return Value{}, &link
}

func (s commentCellSpec) cell(t testing.TB) Cell {
	t.Helper()
	value, link := s.content(t)
	cell := Cell{Value: value, Style: s.Style.style(), Colspan: s.Colspan, Rowspan: s.Rowspan}
	switch {
	case s.Note != nil && link != nil:
		cell.Value = s.Note.note().OnLink(*link)
	case s.Note != nil:
		cell.Value = s.Note.note().On(value)
	case link != nil:
		cell.Value, cell.Link = link.text, link.url
	}
	if s.Image != nil {
		data, err := base64.StdEncoding.DecodeString(s.Image.Base64)
		mustWrite(t, err)
		cell.Image = Image(ImageBytes(data)).WithSize(s.Image.Width, s.Image.Height)
	}
	return cell
}

func commentRows(t testing.TB, specs []commentRowSpec) []Row {
	t.Helper()
	var rows []Row
	for _, spec := range specs {
		row := Row{SkipRows: spec.SkipRows, Sparse: spec.Sparse, Cells: make([]Cell, spec.Pad, spec.Pad+len(spec.Cells))}
		for _, cell := range spec.Cells {
			row.Cells = append(row.Cells, cell.cell(t))
		}
		for range max(1, spec.Repeat) {
			rows = append(rows, row)
		}
	}
	return rows
}

func runCommentStep(t testing.TB, writer *Writer, step commentStepSpec) {
	t.Helper()
	switch step.Call {
	case "header":
		if step.HTML != "" {
			mustWrite(t, writer.WriteHeader(step.HTML))
			return
		}
		mustWrite(t, writer.WriteHeaderRows(commentRows(t, step.Rows)))
	case "chunk":
		mustWrite(t, writer.WriteChunk(step.HTML))
	case "rows":
		mustWrite(t, writer.WriteRows(commentRows(t, step.Rows)))
	case "sheet":
		mustWrite(t, writer.AddSheet(step.Name))
	case "chart":
		mustWrite(t, writer.AddChart(step.Cell, Chart{Type: ChartColumn, Series: []ChartSeries{{Values: step.Values}}}))
	case "objects":
		var objects []map[string]any
		for _, given := range step.Objects {
			object := map[string]any{}
			for key, spec := range given {
				object[key] = spec.cell(t).Value
			}
			objects = append(objects, object)
		}
		var columns []ObjectColumn
		for _, column := range step.ObjectColumns {
			columns = append(columns, ObjectColumn{Key: column.Key})
		}
		mustWrite(t, writer.WriteObjects(objects, columns...))
	default:
		t.Fatalf("unknown step %q", step.Call)
	}
}

func runCommentCase(t testing.TB, testCase commentCaseSpec) []byte {
	t.Helper()
	given := testCase.Options
	protection, _ := given.protection(t)
	options := Options{
		RichText: given.RichText, DetectNumbers: given.DetectNumbers, ColumnWidths: given.ColumnWidths, MaxRowHeight: given.MaxRowHeight,
		WidthSampleRows: given.WidthSampleRows, Columns: given.columns(), Protection: protection, Location: time.UTC,
		ConditionalFormats: rulesFormats(t, given.ConditionalFormats), random: &fixedRandom{},
	}
	if given.AutoWidth != nil && !*given.AutoWidth {
		options.AutoWidth = AutoWidthOff
	}
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	mustWrite(t, err)
	for _, step := range testCase.Steps {
		runCommentStep(t, writer, step)
	}
	_, err = writer.Close()
	mustWrite(t, err)
	return output.Bytes()
}

func expectedCommentParts(t *testing.T, folder string) (map[string][]byte, map[string]string) {
	t.Helper()
	parts := readExpectedParts(t, folder)
	hashes := map[string]string{}
	listed, err := os.ReadFile(filepath.Join(folder, "hashes.txt"))
	if err != nil {
		return parts, hashes
	}
	delete(parts, "hashes.txt")
	for _, line := range strings.Split(strings.TrimSpace(string(listed)), "\n") {
		hash, name, _ := strings.Cut(line, " ")
		hashes[name] = hash
	}
	return parts, hashes
}

func TestCommentsGiveThePartsOfTheNpmPackage(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(commentsFolder, "cases.json"))
	mustWrite(t, err)
	var cases []commentCaseSpec
	mustWrite(t, json.Unmarshal(raw, &cases))
	if len(cases) < 26 {
		t.Fatalf("only %d cases", len(cases))
	}
	for _, testCase := range cases {
		t.Run(testCase.Name, func(t *testing.T) {
			want, hashes := expectedCommentParts(t, filepath.Join(commentsFolder, testCase.Name))
			got := map[string][]byte{}
			for name, content := range unzipParts(t, runCommentCase(t, testCase)) {
				if commentPartPattern.MatchString(name) {
					got[name] = content
				}
			}
			if len(got) != len(want)+len(hashes) {
				t.Fatalf("parts differ\nwant: %v %v\ngot:  %v", sortedKeys(want), slices.Sorted(maps.Keys(hashes)), sortedKeys(got))
			}
			for _, name := range sortedKeys(want) {
				comparePart(t, name, want[name], got[name])
			}
			for _, name := range slices.Sorted(maps.Keys(hashes)) {
				sum := sha256.Sum256(got[name])
				if hex.EncodeToString(sum[:]) != hashes[name] {
					t.Errorf("%s differs: %d bytes, start %.600s", name, len(got[name]), got[name])
				}
			}
		})
	}
}
