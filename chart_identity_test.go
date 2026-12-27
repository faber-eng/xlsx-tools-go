package xlsx

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"testing"
)

const identityLargePNG = "89504e470d0a1a0a0000000d49484452000000280000001e0802000000d1bfcb8a0000002849444154789ceccd310100000c02a0355f7563e80105b82f118bc562b1582c168bc562f1709c0100f8c6fa4bbea513c30000000049454e44ae426082"

const identitySmallPNG = "89504e470d0a1a0a0000000d49484452000000140000000a08020000003b37e9b10000001349444154789c62a8a7008c6a1ed54c50336000b84829b8c3f364090000000049454e44ae426082"

func identityPNG(t *testing.T, encoded string) []byte {
	t.Helper()
	data, err := hex.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func identityHash(t *testing.T, write func(w *Writer) error) string {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := write(writer); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.New()
	for _, file := range archive.File {
		part, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		digest.Write([]byte(file.Name))
		digest.Write([]byte{0})
		data, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}
		digest.Write(withOldSpaceAttributes(data))
		part.Close()
		digest.Write([]byte{0})
	}
	return hex.EncodeToString(digest.Sum(nil))
}

func TestWorkbooksWithoutChartsKeepTheirBytes(t *testing.T) {
	png := identityPNG(t, identityLargePNG)
	small := identityPNG(t, identitySmallPNG)
	cases := []struct {
		name string
		hash string
		run  func(w *Writer) error
	}{
		{"plain", "0a8a74fa4035f9335616ccdb06dc63932e480c3fd3bf13629f295f6020cd59c3", func(w *Writer) error {
			if err := w.WriteHeader("<tr><th>A</th><th>B</th></tr>"); err != nil {
				return err
			}
			return w.WriteRows([]Row{{Cells: []Cell{{Value: Text("x")}, {Value: Int(1)}}}, {Cells: []Cell{{Value: Text("y")}, {Value: Int(2)}}}})
		}},
		{"multi-sheet", "fe642b3e6fa4001f27931faaace7481698e34810747c9dd859461996f2258dc3", func(w *Writer) error {
			if err := w.WriteRows([]Row{{Cells: []Cell{{Value: Text("x")}}}}); err != nil {
				return err
			}
			if err := w.AddSheet("Two", AtPosition(0)); err != nil {
				return err
			}
			return w.WriteRows([]Row{{Cells: []Cell{{Value: Text("z")}}}})
		}},
		{"image-only", "bb41d77b01820945f562893c385b1a128c7c03367e08a78898468c00147a4404", func(w *Writer) error {
			if err := w.WriteRows([]Row{{Cells: []Cell{{Value: Text("x")}}}}); err != nil {
				return err
			}
			if err := w.AddImage(ImageBytes(png), "C3", WithImageAlt("logo")); err != nil {
				return err
			}
			if err := w.AddImage(ImageBytes(small), "D5", WithImageSize(50, 0)); err != nil {
				return err
			}
			return w.AddImage(ImageBytes(png), "E7")
		}},
		{"cell-images", "662e95937fce1f56d29bcf975e24427884e122d0ce214b9ad96831b8cb8e4ddc", func(w *Writer) error {
			if err := w.WriteRows([]Row{
				{Cells: []Cell{{Value: Text("x")}, {Image: Image(ImageBytes(png))}}},
				{Cells: []Cell{{Value: Text("y")}, {Image: Image(ImageBytes(small))}}},
			}); err != nil {
				return err
			}
			if err := w.AddSheet("S2"); err != nil {
				return err
			}
			if err := w.WriteRows([]Row{{Cells: []Cell{{Image: Image(ImageBytes(png))}}}}); err != nil {
				return err
			}
			return w.AddImage(ImageBytes(small), "B2")
		}},
	}
	for _, testCase := range cases {
		if got := identityHash(t, testCase.run); got != testCase.hash {
			t.Errorf("%s: hash %s, want %s from version 0.10.0", testCase.name, got, testCase.hash)
		}
	}
}
