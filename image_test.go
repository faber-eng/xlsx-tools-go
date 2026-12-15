package xlsx

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPixelMath(t *testing.T) {
	if columnPixels(0) != 64 || columnPixels(10.83203125) != 76 || columnPixels(20) != (5120+18)*7/256 {
		t.Fatalf("column pixels: %d %d %d", columnPixels(0), columnPixels(10.83203125), columnPixels(20))
	}
	if spanPixels([]float64{10, 0, 10}, 0, 3) != columnPixels(10)*2+64 {
		t.Fatal("span pixels")
	}
	if rowPixels(15) != 20 || rowPixels(409.5) != 546 {
		t.Fatalf("row pixels: %d %d", rowPixels(15), rowPixels(409.5))
	}
}

func TestRequestedSizeAndFitUseFloorSteps(t *testing.T) {
	cases := []struct {
		got, want pixelSize
	}{
		{requestedSize(100, 50, 0, 0), pixelSize{100, 50}},
		{requestedSize(100, 50, 33, 0), pixelSize{33, 16}},
		{requestedSize(100, 50, 0, 7), pixelSize{14, 7}},
		{requestedSize(100, 50, 10, 99), pixelSize{10, 99}},
		{requestedSize(10, 1, 0, 1), pixelSize{10, 1}},
		{requestedSize(1, 100, 1, 0), pixelSize{1, 100}},
		{fitWidth(100, 50, 200), pixelSize{100, 50}},
		{fitWidth(100, 51, 33), pixelSize{33, 16}},
		{fitBox(100, 100, 50, 200), pixelSize{50, 50}},
		{fitBox(100, 100, 200, 30), pixelSize{30, 30}},
		{fitBox(1000, 1, 10, 10), pixelSize{10, 1}},
	}
	for index, c := range cases {
		if c.got != c.want {
			t.Fatalf("case %d: got %+v, want %+v", index, c.got, c.want)
		}
	}
	if alignedOffset(11, alignStart) != 0 || alignedOffset(11, alignMiddle) != 5 || alignedOffset(11, alignEnd) != 11 {
		t.Fatal("aligned offset")
	}
}

func TestCellAnchorUsesEMUAndMovesIntoNextColumn(t *testing.T) {
	xml := string(appendCellAnchor(nil, 7, 3, "a & b", []float64{10, 10}, 0, 4, 70, 2, pixelSize{20, 10}))
	for _, want := range []string{
		"<xdr:to><xdr:col>1</xdr:col>", `descr="a &amp; b"`, `r:embed="rId3"`, `<xdr:cNvPr id="7" name="Picture 6"`,
		fmt.Sprintf(`<a:ext cx="%d" cy="%d"/>`, 20*9525, 10*9525),
	} {
		if !strings.Contains(xml, want) {
			t.Fatalf("missing %s in %s", want, xml)
		}
	}
}

func TestCellReferences(t *testing.T) {
	for reference, want := range map[string]cellPosition{"A1": {0, 0}, "xfd1048576": {16383, 1048575}, "AB12": {27, 11}} {
		got, err := parseCellReference(reference)
		if err != nil || got != want {
			t.Fatalf("%s: got %+v %v", reference, got, err)
		}
	}
	for _, bad := range []string{"", "A0", "1A", "XFE1", "A1048577", "AAAA1", "A-1", "A01", "A12345678"} {
		if _, err := parseCellReference(bad); err == nil || !strings.Contains(err.Error(), "cell") {
			t.Fatalf("%q must fail, got %v", bad, err)
		}
	}
}

func TestPictureInCellMakesAllParts(t *testing.T) {
	png := colorPNG(60, 40, 255, 0, 0)
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		if err := writer.WriteHeader("<tr><th>Name</th><th>Picture</th></tr>"); err != nil {
			t.Fatal(err)
		}
		mustWriteRows(t, writer, imageRow(ImageBytes(png), [2]int{}, "red", "one"), plainImageRow(ImageBytes(buildJPEG(10, 10, 0xc0))), plainImageRow(ImageBytes(buildGIF(8, 8, "89a"))))
	})
	if built.result.Rows != 4 || built.result.Images != 3 || built.result.SkippedImages != 0 {
		t.Fatalf("result %+v", built.result)
	}
	names := strings.Join(partNames(built.parts), ",")
	want := "[Content_Types].xml,_rels/.rels,xl/_rels/workbook.xml.rels,xl/drawings/_rels/drawing1.xml.rels,xl/drawings/drawing1.xml,xl/media/image1.png,xl/media/image2.jpeg,xl/media/image3.gif,xl/styles.xml,xl/workbook.xml,xl/worksheets/_rels/sheet1.xml.rels,xl/worksheets/sheet1.xml"
	if names != want {
		t.Fatalf("parts %s", names)
	}
	types := string(built.parts["[Content_Types].xml"])
	for _, fragment := range []string{`<Default Extension="png" ContentType="image/png"/>`, `<Default Extension="jpeg" ContentType="image/jpeg"/>`, `<Default Extension="gif" ContentType="image/gif"/>`,
		`<Override PartName="/xl/drawings/drawing1.xml" ContentType="application/vnd.openxmlformats-officedocument.drawing+xml"/>`} {
		if !strings.Contains(types, fragment) {
			t.Fatalf("content types lack %s", fragment)
		}
	}
	if !strings.HasSuffix(string(built.parts["xl/worksheets/sheet1.xml"]), `header="0.3" footer="0.3"/><drawing r:id="rId1"/></worksheet>`) {
		t.Fatal("the drawing element is not after the page margins")
	}
	if strings.Count(string(built.parts["xl/drawings/drawing1.xml"]), `<xdr:twoCellAnchor editAs="twoCell">`) != 3 {
		t.Fatal("anchor count")
	}
	if !bytes.Equal(built.parts["xl/media/image1.png"], png) {
		t.Fatal("media bytes differ")
	}
}

func TestSameImageGivesOneMediaPartFromDifferentSources(t *testing.T) {
	folder := t.TempDir()
	png := colorPNG(16, 16, 9, 0, 0)
	other := colorPNG(16, 16, 10, 0, 0)
	file := writeFile(t, t.TempDir(), "same.png", png)
	built := buildImages(t, Options{TempDir: folder}, func(writer *Writer) {
		mustWriteRows(t, writer,
			plainImageRow(ImageBytes(png)), plainImageRow(ImageBytes(bytes.Clone(png))), plainImageRow(ImageFile(file)),
			plainImageRow(ImageReader(io.MultiReader(bytes.NewReader(png[:10]), bytes.NewReader(png[10:])))),
			plainImageRow(ImageDataURI("data:image/png;base64,"+base64.StdEncoding.EncodeToString(png))),
			plainImageRow(ImageBytes(other)), plainImageRow(ImageBytes(png)), plainImageRow(ImageBytes(other)))
	})
	if built.result.Images != 8 {
		t.Fatalf("images %d", built.result.Images)
	}
	if names := mediaNames(built.parts); strings.Join(names, ",") != "xl/media/image1.png,xl/media/image2.png" {
		t.Fatalf("media %v", names)
	}
	if strings.Count(string(built.parts["xl/drawings/_rels/drawing1.xml.rels"]), "<Relationship ") != 2 {
		t.Fatal("relationship count")
	}
	if names := leftovers(t, folder); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
}

func TestDuplicateAfterBadImageDoesNotMoveMedia(t *testing.T) {
	first, second := colorPNG(8, 8, 1, 0, 0), colorPNG(9, 9, 2, 0, 0)
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		mustWriteRows(t, writer, plainImageRow(ImageBytes(first)), plainImageRow(ImageBytes([]byte("not an image"))), plainImageRow(ImageBytes(first)),
			plainImageRow(ImageBytes(second)), plainImageRow(ImageBytes(first)))
	})
	if !bytes.Equal(built.parts["xl/media/image1.png"], first) || !bytes.Equal(built.parts["xl/media/image2.png"], second) {
		t.Fatal("media bytes moved")
	}
	if built.result.Images != 4 || built.result.SkippedImages != 1 {
		t.Fatalf("result %+v", built.result)
	}
}

func TestBadImageIsSkippedAndKeepsText(t *testing.T) {
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		mustWriteRows(t, writer,
			Row{Cells: []Cell{{Value: Text("keep"), Image: Image(ImageBytes([]byte("not an image")))}}},
			Row{Cells: []Cell{{Value: Text(""), Image: Image(ImageBytes([]byte("abc"))).WithAlt("alternative")}}},
			Row{Cells: []Cell{{Value: Text("ok"), Image: Image(nil)}}},
			Row{Cells: []Cell{{Value: Text("file"), Image: Image(ImageFile(filepath.Join(t.TempDir(), "no-such-file.png")))}}})
	})
	if built.result.Images != 0 || built.result.SkippedImages != 4 {
		t.Fatalf("result %+v", built.result)
	}
	sheet := string(built.parts["xl/worksheets/sheet1.xml"])
	if !strings.Contains(sheet, "keep") || !strings.Contains(sheet, "alternative") || strings.Contains(sheet, "<drawing") {
		t.Fatal("sheet text")
	}
	if _, found := built.parts["xl/drawings/drawing1.xml"]; found {
		t.Fatal("a drawing exists")
	}
}

func TestMaxImageBytesSkipsBigImageFromEverySource(t *testing.T) {
	big := colorPNG(200, 200, 5, 0, 0)
	file := writeFile(t, t.TempDir(), "big.png", big)
	folder := t.TempDir()
	built := buildImages(t, Options{MaxImageBytes: int64(len(big) - 1), TempDir: folder}, func(writer *Writer) {
		mustWriteRows(t, writer, plainImageRow(ImageBytes(big)), plainImageRow(ImageFile(file)), plainImageRow(ImageReader(bytes.NewReader(big))),
			plainImageRow(ImageDataURI("data:image/png;base64,"+base64.StdEncoding.EncodeToString(big))), plainImageRow(ImageBytes(colorPNG(2, 2, 1, 0, 0))))
	})
	if built.result.SkippedImages != 4 || built.result.Images != 1 {
		t.Fatalf("result %+v", built.result)
	}
	if names := leftovers(t, folder); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
}

func TestMaxImageBytesChecksTheSizeOfALargeFileBeforeReading(t *testing.T) {
	content := noisePNG(700, 700, 1)
	if len(content) <= smallImageFileBytes {
		t.Fatalf("the test file is too small: %d", len(content))
	}
	file := writeFile(t, t.TempDir(), "large.png", content)
	built := buildImages(t, Options{MaxImageBytes: 1000, TempDir: t.TempDir()}, func(writer *Writer) {
		mustWriteRows(t, writer, plainImageRow(ImageFile(file)))
	})
	if built.result.SkippedImages != 1 {
		t.Fatalf("result %+v", built.result)
	}
}

func imageErrorOf(t *testing.T, err error) *ImageError {
	t.Helper()
	var imageErr *ImageError
	if !errors.As(err, &imageErr) {
		t.Fatalf("want an ImageError, got %v", err)
	}
	return imageErr
}

func TestStrictModeStopsWithImageErrorAndRemovesTheOutput(t *testing.T) {
	folder := t.TempDir()
	output := filepath.Join(folder, "out.xlsx")
	writer, err := CreateFile(output, Options{OnImageError: ImageErrorStop, TempDir: folder})
	if err != nil {
		t.Fatal(err)
	}
	failure := imageErrorOf(t, writer.WriteRows([]Row{plainImageRow(ImageBytes([]byte("GIF89a")))}))
	if failure.Code != CodeBadImage || !strings.Contains(failure.Message, "Image in row 1, cell 2") {
		t.Fatalf("error %+v", failure)
	}
	if names := leftovers(t, folder); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
	webp := []byte("RIFF\x00\x00\x00\x00WEBPVP8 ")
	second, _ := CreateFile(filepath.Join(folder, "w.xlsx"), Options{OnImageError: ImageErrorStop, TempDir: folder})
	if imageErrorOf(t, second.WriteRows([]Row{plainImageRow(ImageBytes(webp))})).Code != CodeUnsupportedImage {
		t.Fatal("webp code")
	}
	third, _ := CreateFile(filepath.Join(folder, "l.xlsx"), Options{OnImageError: ImageErrorStop, TempDir: folder, MaxImageBytes: 10})
	if imageErrorOf(t, third.WriteRows([]Row{plainImageRow(ImageBytes(colorPNG(4, 4, 1, 0, 0)))})).Code != CodeImageTooLarge {
		t.Fatal("too large code")
	}
	if names := leftovers(t, folder); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
}

func distinctImageRows(count int) []Row {
	rows := make([]Row, count)
	for index := range rows {
		rows[index] = plainImageRow(ImageBytes(colorPNG(2, 2, byte(index), byte(index>>8), 3)))
	}
	return rows
}

func TestWorkbookLimitsAlwaysStop(t *testing.T) {
	folder := t.TempDir()
	open := func(name string, options Options) *Writer {
		options.TempDir = folder
		writer, err := CreateFile(filepath.Join(folder, name), options)
		if err != nil {
			t.Fatal(err)
		}
		return writer
	}
	if imageErrorOf(t, open("a.xlsx", Options{MaxImages: 3}).WriteRows(distinctImageRows(4))).Code != CodeTooManyImages {
		t.Fatal("max images")
	}
	if imageErrorOf(t, open("b.xlsx", Options{MaxImageFiles: 2}).WriteRows(distinctImageRows(3))).Code != CodeTooManyImageFiles {
		t.Fatal("max image files")
	}
	total := int64(len(colorPNG(2, 2, 0, 0, 3)) + len(colorPNG(2, 2, 1, 0, 3)))
	if imageErrorOf(t, open("c.xlsx", Options{MaxImageTotalBytes: total - 1}).WriteRows(distinctImageRows(2))).Code != CodeImageTotalTooLarge {
		t.Fatal("total bytes")
	}
	same := open("d.xlsx", Options{MaxImages: 3, MaxImageFiles: 1})
	png := colorPNG(2, 2, 1, 0, 0)
	if err := same.WriteRows([]Row{plainImageRow(ImageBytes(png)), plainImageRow(ImageBytes(png)), plainImageRow(ImageBytes(png))}); err != nil {
		t.Fatal(err)
	}
	if _, err := same.Close(); err != nil {
		t.Fatal(err)
	}
	if names := leftovers(t, folder); len(names) != 1 || names[0] != "d.xlsx" {
		t.Fatalf("left over %v", names)
	}
}

func TestWriterFailsBeforeMoreThanTwentyThousandEntries(t *testing.T) {
	folder := t.TempDir()
	writer, err := CreateFile(filepath.Join(folder, "many.xlsx"), Options{MaxImageFiles: 30000, TempDir: folder})
	if err != nil {
		t.Fatal(err)
	}
	rows := make([]Row, 20000)
	for index := range rows {
		rows[index] = plainImageRow(ImageBytes(colorPNG(1, 1, byte(index), byte(index>>8), 7)))
	}
	failure := imageErrorOf(t, writer.WriteRows(rows))
	if failure.Code != CodeTooManyEntries || !strings.Contains(failure.Message, "20000") {
		t.Fatalf("error %+v", failure)
	}
	if names := leftovers(t, folder); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
}

func TestFileAtTheEntryLimitOpensWithTheReader(t *testing.T) {
	folder := t.TempDir()
	output := filepath.Join(folder, "edge.xlsx")
	writer, err := CreateFile(output, Options{MaxImageFiles: 30000, TempDir: folder})
	if err != nil {
		t.Fatal(err)
	}
	rows := make([]Row, 19900)
	for index := range rows {
		rows[index] = Row{Cells: []Cell{{Value: Int(int64(index))}, {Value: Text(""), Image: Image(ImageBytes(colorPNG(1, 1, byte(index), byte(index>>8), 7)))}}}
	}
	for start := 0; start < len(rows); start += 1000 {
		mustWriteRows(t, writer, rows[start:min(start+1000, len(rows))]...)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	count := 0
	for row, err := range ReadRows(output, ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		if number, _ := row.Values[0].AsNumber(); number != float64(count) {
			t.Fatalf("row %d has %v", count, row.Values[0])
		}
		count++
	}
	if count != 19900 {
		t.Fatalf("read %d rows", count)
	}
}

func TestTempFilesAreRemovedAfterCloseAbortAndFailure(t *testing.T) {
	folder := t.TempDir()
	ended, _ := CreateFile(filepath.Join(folder, "ok.xlsx"), Options{TempDir: folder})
	mustWriteRows(t, ended, plainImageRow(ImageBytes(colorPNG(4, 4, 1, 0, 0))))
	if names := leftovers(t, folder); len(names) != 2 {
		t.Fatalf("a spool folder is expected, got %v", names)
	}
	if _, err := ended.Close(); err != nil {
		t.Fatal(err)
	}
	if names := leftovers(t, folder); len(names) != 1 || names[0] != "ok.xlsx" {
		t.Fatalf("left over %v", names)
	}
	aborted, _ := CreateFile(filepath.Join(folder, "aborted.xlsx"), Options{TempDir: folder})
	rows := make([]Row, 200)
	for index := range rows {
		rows[index] = imageRow(ImageBytes(colorPNG(40, 40, byte(index), 0, 0)), [2]int{}, strings.Repeat("x", 100), "")
	}
	mustWriteRows(t, aborted, rows...)
	if err := aborted.Abort(nil); err != nil {
		t.Fatal(err)
	}
	if names := leftovers(t, folder); len(names) != 1 || names[0] != "ok.xlsx" {
		t.Fatalf("left over %v", names)
	}
	failing, _ := CreateFile(filepath.Join(folder, "failing.xlsx"), Options{TempDir: folder, MaxRows: 2})
	if err := failing.WriteRows([]Row{plainImageRow(ImageBytes(colorPNG(4, 4, 1, 0, 0))), plainImageRow(ImageBytes(colorPNG(4, 4, 2, 0, 0))), plainImageRow(ImageBytes(colorPNG(4, 4, 3, 0, 0)))}); err == nil {
		t.Fatal("the row limit must stop the writer")
	}
	if names := leftovers(t, folder); len(names) != 1 || names[0] != "ok.xlsx" {
		t.Fatalf("left over %v", names)
	}
}

func TestWriterWithoutImagesMakesNoTempFolderAndNoImageFields(t *testing.T) {
	folder := t.TempDir()
	built := buildImages(t, Options{TempDir: folder}, func(writer *Writer) {
		mustWriteRows(t, writer, Row{Cells: []Cell{{Value: Text("a")}}})
	})
	if built.result.Images != 0 || built.result.SkippedImages != 0 {
		t.Fatalf("result %+v", built.result)
	}
	for name := range built.parts {
		if strings.Contains(name, "drawing") || strings.Contains(name, "media") {
			t.Fatalf("part %s", name)
		}
	}
	if strings.Contains(string(built.parts["[Content_Types].xml"]), "image/") {
		t.Fatal("content types")
	}
	if names := leftovers(t, folder); len(names) != 0 {
		t.Fatalf("left over %v", names)
	}
}

func TestBatchSizeDoesNotChangeTheOutput(t *testing.T) {
	rows := make([]Row, 300)
	for index := range rows {
		rows[index] = Row{Cells: []Cell{{Value: Int(int64(index))}, {Value: Text(""), Image: Image(ImageBytes(colorPNG(10+index%5, 12, byte(index%7), 0, 0))).WithAlt(fmt.Sprintf("row %d", index))}}}
	}
	var outputs []map[string][]byte
	for _, size := range []int{1, 7, 300} {
		built := buildImages(t, Options{WidthSampleRows: 50, TempDir: t.TempDir()}, func(writer *Writer) {
			for start := 0; start < len(rows); start += size {
				mustWriteRows(t, writer, rows[start:min(start+size, len(rows))]...)
			}
		})
		outputs = append(outputs, built.parts)
	}
	for _, other := range outputs[1:] {
		if strings.Join(partNames(other), ",") != strings.Join(partNames(outputs[0]), ",") {
			t.Fatal("part names differ")
		}
		for name, content := range outputs[0] {
			if !bytes.Equal(content, other[name]) {
				t.Fatalf("%s differs", name)
			}
		}
	}
}

func TestReaderReadsRowsOfAFileWithImages(t *testing.T) {
	folder := t.TempDir()
	output := filepath.Join(folder, "round.xlsx")
	writer, _ := CreateFile(output, Options{TempDir: folder})
	if err := writer.AddSheet("Data"); err != nil {
		t.Fatal(err)
	}
	if err := writer.AddImage(ImageBytes(colorPNG(50, 20, 1, 0, 0)), "D1", WithImageAlt("logo")); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteHeader("<tr><th>Id</th><th>Name</th></tr>"); err != nil {
		t.Fatal(err)
	}
	png := colorPNG(10, 10, 2, 0, 0)
	mustWriteRows(t, writer, imageRow(ImageBytes(png), [2]int{}, "", "first"), imageRow(ImageBytes(png), [2]int{}, "", "second"))
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	var first []string
	for row, err := range ReadRows(output, ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		text, _ := row.Values[0].AsText()
		first = append(first, text)
	}
	if strings.Join(first, ",") != "Id,first,second" {
		t.Fatalf("rows %v", first)
	}
}

func TestAddImageChecksItsArguments(t *testing.T) {
	attempt := func(cell string, options ...ImageOption) error {
		writer, err := NewWriter(io.Discard, Options{TempDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		return writer.AddImage(ImageBytes(colorPNG(2, 2, 1, 0, 0)), cell, options...)
	}
	for _, c := range []struct {
		err     error
		pattern string
	}{
		{attempt("bad"), "cell"},
		{attempt("A1", WithImageSize(-1, 0)), "width"},
		{attempt("A1", WithImageSize(0, 70000)), "height"},
		{attempt("A1", WithImageOffset(-1, 0)), "offsetX"},
		{attempt("A1", WithImageOffset(0, 65536)), "offsetY"},
	} {
		if c.err == nil || !strings.Contains(c.err.Error(), c.pattern) {
			t.Fatalf("want %s, got %v", c.pattern, c.err)
		}
	}
}

func TestAddImageWritesAFixedAnchor(t *testing.T) {
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		if err := writer.AddSheet("Logo"); err != nil {
			t.Fatal(err)
		}
		if err := writer.AddImage(ImageBytes(colorPNG(80, 30, 1, 0, 0)), "C3", WithImageSize(40, 0), WithImageOffset(4, 6), WithImageAlt("Company")); err != nil {
			t.Fatal(err)
		}
		if err := writer.AddImage(ImageBytes([]byte("bad")), "A1"); err != nil {
			t.Fatal(err)
		}
		mustWriteRows(t, writer, Row{Cells: []Cell{{Value: Text("x")}}})
	})
	if built.result.Images != 1 || built.result.SkippedImages != 1 {
		t.Fatalf("result %+v", built.result)
	}
	drawing := string(built.parts["xl/drawings/drawing1.xml"])
	if !strings.Contains(drawing, fmt.Sprintf(`<xdr:oneCellAnchor><xdr:from><xdr:col>2</xdr:col><xdr:colOff>%d</xdr:colOff><xdr:row>2</xdr:row><xdr:rowOff>%d</xdr:rowOff></xdr:from>`, 4*9525, 6*9525)) ||
		!strings.Contains(drawing, fmt.Sprintf(`<xdr:ext cx="%d" cy="%d"/>`, 40*9525, 15*9525)) {
		t.Fatal(drawing)
	}
	if !strings.Contains(string(built.parts["xl/worksheets/sheet1.xml"]), "<sheetData><row") {
		t.Fatal("sheet data")
	}
}

func TestEachSheetHasItsOwnDrawing(t *testing.T) {
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		mustWriteRows(t, writer, plainImageRow(ImageBytes(colorPNG(4, 4, 1, 0, 0))))
		writer.AddSheet("Two")
		mustWriteRows(t, writer, Row{Cells: []Cell{{Value: Text("no picture")}}})
		writer.AddSheet("Three")
		mustWriteRows(t, writer, plainImageRow(ImageBytes(colorPNG(4, 4, 1, 0, 0))), plainImageRow(ImageBytes(colorPNG(5, 5, 2, 0, 0))))
	})
	for name, present := range map[string]bool{
		"xl/worksheets/_rels/sheet1.xml.rels": true,
		"xl/worksheets/_rels/sheet2.xml.rels": false,
		"xl/worksheets/_rels/sheet3.xml.rels": true,
		"xl/drawings/_rels/drawing2.xml.rels": true,
		"xl/drawings/_rels/drawing3.xml.rels": false,
	} {
		if _, found := built.parts[name]; found != present {
			t.Fatalf("%s present %v", name, found)
		}
	}
	if strings.Contains(string(built.parts["xl/worksheets/sheet2.xml"]), "<drawing") {
		t.Fatal("sheet 2 has a drawing")
	}
	if !strings.Contains(string(built.parts["xl/worksheets/_rels/sheet3.xml.rels"]), "drawing2.xml") || !strings.Contains(string(built.parts["[Content_Types].xml"]), "/xl/drawings/drawing2.xml") {
		t.Fatal("drawing numbers")
	}
}

func TestWriteObjectsTakesImageValues(t *testing.T) {
	png := colorPNG(30, 30, 1, 0, 0)
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		err := writer.WriteObjects([]map[string]any{
			{"name": "a", "picture": Image(ImageBytes(png)).WithSize(15, 0).WithAlt("A")},
			{"name": "b", "picture": Image(ImageBytes(png))},
		}, ObjectColumn{Key: "name"}, ObjectColumn{Key: "picture"})
		if err != nil {
			t.Fatal(err)
		}
	})
	drawing := string(built.parts["xl/drawings/drawing1.xml"])
	if built.result.Images != 2 || !strings.Contains(drawing, fmt.Sprintf(`cx="%d" cy="%d"`, 15*9525, 15*9525)) || !strings.Contains(drawing, `descr="A"`) {
		t.Fatalf("result %+v %s", built.result, drawing)
	}
}

type brokenImageReader struct{}

func (brokenImageReader) Read([]byte) (int, error) {
	return 0, errors.New("boom")
}

func TestFailingStreamIsSkippedOrStopsInStrictMode(t *testing.T) {
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		mustWriteRows(t, writer, plainImageRow(ImageReader(brokenImageReader{})))
	})
	if built.result.SkippedImages != 1 {
		t.Fatalf("result %+v", built.result)
	}
	writer, _ := NewWriter(io.Discard, Options{OnImageError: ImageErrorStop, TempDir: t.TempDir()})
	failure := imageErrorOf(t, writer.WriteRows([]Row{plainImageRow(ImageReader(brokenImageReader{}))}))
	if failure.Code != CodeImageSource || !strings.Contains(failure.Message, "boom") {
		t.Fatalf("error %+v", failure)
	}
}

func TestOptionValuesAreChecked(t *testing.T) {
	for name, options := range map[string]Options{
		"MaxImageBytes":      {MaxImageBytes: -1},
		"MaxImages":          {MaxImages: -5},
		"MaxImageFiles":      {MaxImageFiles: 60001},
		"MaxImageTotalBytes": {MaxImageTotalBytes: 5000000000},
		"OnImageError":       {OnImageError: "ignore"},
	} {
		if _, err := NewWriter(io.Discard, options); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("%s: got %v", name, err)
		}
	}
}

func dataURIOf(content []byte, mediaType string) string {
	return "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(content)
}

func TestHTMLImageDataURIGivesPictures(t *testing.T) {
	png := colorPNG(40, 20, 1, 0, 0)
	uri := dataURIOf(png, "image/jpeg")
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		html := fmt.Sprintf(`<tr><td><img src="%[1]s" alt="inline"></td><td><img src="%[1]s" width="20px"></td><td><img src="%[1]s" height="5"></td><td><img src="%[1]s" width="7" height="9"></td></tr>`, uri)
		if err := writer.WriteChunk(html); err != nil {
			t.Fatal(err)
		}
	})
	drawing := string(built.parts["xl/drawings/drawing1.xml"])
	for _, size := range [][2]int{{40, 20}, {20, 10}, {10, 5}, {7, 9}} {
		if !strings.Contains(drawing, fmt.Sprintf(`cx="%d" cy="%d"`, size[0]*9525, size[1]*9525)) {
			t.Fatalf("size %v missing", size)
		}
	}
	if built.result.Images != 4 || len(mediaNames(built.parts)) != 1 || !strings.Contains(drawing, `descr="inline"`) {
		t.Fatalf("result %+v", built.result)
	}
}

func TestHTMLImageWithoutResolverIsSkippedAndKeepsAltText(t *testing.T) {
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		html := `<tr><td><img src="https://example.invalid/a.png" alt="web"></td><td>text <img src="file:///etc/passwd"></td><td><img src="/etc/passwd" alt="local"></td></tr>`
		if err := writer.WriteChunk(html); err != nil {
			t.Fatal(err)
		}
	})
	sheet := string(built.parts["xl/worksheets/sheet1.xml"])
	if built.result.Images != 0 || built.result.SkippedImages != 3 || !strings.Contains(sheet, ">web<") || !strings.Contains(sheet, ">text<") || !strings.Contains(sheet, ">local<") {
		t.Fatalf("result %+v", built.result)
	}
}

func TestHTMLImageNeverOpensAFileByItself(t *testing.T) {
	secret := writeFile(t, t.TempDir(), "secret.png", colorPNG(3, 3, 1, 0, 0))
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		html := fmt.Sprintf(`<tr><td><img src="%s"></td><td><img src="file://%s"></td></tr>`, filepath.ToSlash(secret), filepath.ToSlash(secret))
		if err := writer.WriteChunk(html); err != nil {
			t.Fatal(err)
		}
	})
	if built.result.Images != 0 || built.result.SkippedImages != 2 {
		t.Fatalf("result %+v", built.result)
	}
}

func TestHTMLResolveImageGetsOtherSources(t *testing.T) {
	png := colorPNG(6, 6, 1, 0, 0)
	var calls []string
	options := Options{TempDir: t.TempDir(), ResolveImage: func(src string) (ImageSource, error) {
		calls = append(calls, src)
		switch src {
		case "a":
			return ImageBytes(png), nil
		case "b":
			return ImageDataURI(dataURIOf(png, "image/png")), nil
		case "c":
			return nil, errors.New("nope")
		}
		return nil, nil
	}}
	built := buildImages(t, options, func(writer *Writer) {
		html := fmt.Sprintf(`<tr><td><img src="a"></td><td><img src="b"></td><td><img src="c"></td><td><img src="d"></td><td><img src="%s"></td></tr>`, dataURIOf(png, "image/png"))
		if err := writer.WriteChunk(html); err != nil {
			t.Fatal(err)
		}
	})
	if strings.Join(calls, ",") != "a,b,c,d" || built.result.Images != 3 || built.result.SkippedImages != 2 {
		t.Fatalf("calls %v result %+v", calls, built.result)
	}
}

func TestHTMLStrictModeReportsTheResolverFailure(t *testing.T) {
	writer, _ := NewWriter(io.Discard, Options{OnImageError: ImageErrorStop, TempDir: t.TempDir(), ResolveImage: func(string) (ImageSource, error) {
		return nil, errors.New("no access")
	}})
	failure := imageErrorOf(t, writer.WriteChunk(`<tr><td><img src="x"></td></tr>`))
	if failure.Code != CodeImageSource || !strings.Contains(failure.Message, "no access") {
		t.Fatalf("error %+v", failure)
	}
	strict, _ := NewWriter(io.Discard, Options{OnImageError: ImageErrorStop, TempDir: t.TempDir()})
	if imageErrorOf(t, strict.WriteChunk(`<tr><td><img src="x"></td></tr>`)).Code != CodeImageSource {
		t.Fatal("no resolver code")
	}
}

func TestHTMLEncodedLengthIsCheckedBeforeDecoding(t *testing.T) {
	huge := "data:image/png;base64," + strings.Repeat("A", 4000)
	built := buildImages(t, Options{MaxImageBytes: 1000, TempDir: t.TempDir()}, func(writer *Writer) {
		if err := writer.WriteChunk(fmt.Sprintf(`<tr><td><img src="%s" alt="big"></td></tr>`, huge)); err != nil {
			t.Fatal(err)
		}
	})
	if built.result.SkippedImages != 1 {
		t.Fatalf("result %+v", built.result)
	}
	_, err := decodeDataURI(huge, 1000, "where")
	if imageErrorOf(t, err).Code != CodeImageTooLarge {
		t.Fatal("code")
	}
}

func TestHTMLBadDataURIsAreSkipped(t *testing.T) {
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		if err := writer.WriteChunk(`<tr><td><img src="data:image/png,abc"></td><td><img src="data:image/png;base64"></td><td><img src="data:image/png;base64,AAAA"></td></tr>`); err != nil {
			t.Fatal(err)
		}
	})
	if built.result.SkippedImages != 3 {
		t.Fatalf("result %+v", built.result)
	}
}

func TestHTMLNestedTableAndSecondImageDoNotCount(t *testing.T) {
	uri := dataURIOf(colorPNG(5, 5, 1, 0, 0), "image/png")
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		if err := writer.WriteChunk(fmt.Sprintf(`<tr><td><img src="%[1]s"><img src="%[1]s"></td><td><table><tr><td><img src="%[1]s"></td></tr></table></td></tr>`, uri)); err != nil {
			t.Fatal(err)
		}
	})
	if built.result.Images != 1 {
		t.Fatalf("result %+v", built.result)
	}
}

func TestHTMLImageInHeaderCell(t *testing.T) {
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		if err := writer.WriteHeader(fmt.Sprintf(`<tr><th><img src="%s" alt="icon"></th><th>Name</th></tr>`, dataURIOf(colorPNG(5, 5, 1, 0, 0), "image/png"))); err != nil {
			t.Fatal(err)
		}
	})
	if built.result.Images != 1 {
		t.Fatalf("result %+v", built.result)
	}
}

func TestHTMLInvalidSidesAreIgnored(t *testing.T) {
	built := buildImages(t, Options{TempDir: t.TempDir()}, func(writer *Writer) {
		if err := writer.WriteChunk(fmt.Sprintf(`<tr><td><img src="%s" width="50%%" height="abc"></td></tr>`, dataURIOf(colorPNG(30, 30, 1, 0, 0), "image/png"))); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(string(built.parts["xl/drawings/drawing1.xml"]), fmt.Sprintf(`cx="%d" cy="%d"`, 30*9525, 30*9525)) {
		t.Fatal("size")
	}
}

func TestConvertKeepsHTMLImagesOutOfTheFile(t *testing.T) {
	var output bytes.Buffer
	html := fmt.Sprintf(`<table><tr><td>a<img src="%s"></td></tr></table>`, dataURIOf(colorPNG(3, 3, 1, 0, 0), "image/png"))
	if err := Convert(&output, html, Options{}); err != nil {
		t.Fatal(err)
	}
	for name := range unzipAll(t, output.Bytes()) {
		if strings.Contains(name, "media") || strings.Contains(name, "drawing") {
			t.Fatalf("part %s", name)
		}
	}
}

func TestSpoolFilePermissions(t *testing.T) {
	folder := t.TempDir()
	writer, _ := NewWriter(io.Discard, Options{TempDir: folder})
	mustWriteRows(t, writer, plainImageRow(ImageBytes(colorPNG(4, 4, 1, 0, 0))))
	entries, err := os.ReadDir(folder)
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries %v %v", entries, err)
	}
	spool := filepath.Join(folder, entries[0].Name(), spoolFileName)
	info, err := os.Stat(spool)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("the spool mode is %v", info.Mode())
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}
