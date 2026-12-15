package xlsx

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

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
	sum := sha256.Sum256(output.Bytes())
	return hex.EncodeToString(sum[:])
}

func TestWorkbooksWithoutChartsKeepTheirBytes(t *testing.T) {
	png := buildPNG(40, 30)
	small := buildPNG(20, 10)
	cases := []struct {
		name string
		hash string
		run  func(w *Writer) error
	}{
		{"plain", "df2db67ae0dc2da9c57e78fa5020755f30c20bbb70f4a2f4ac23ce2b6cb1d669", func(w *Writer) error {
			if err := w.WriteHeader("<tr><th>A</th><th>B</th></tr>"); err != nil {
				return err
			}
			return w.WriteRows([]Row{{Cells: []Cell{{Value: Text("x")}, {Value: Int(1)}}}, {Cells: []Cell{{Value: Text("y")}, {Value: Int(2)}}}})
		}},
		{"multi-sheet", "9ab6c7fc9d601d1b768d7623701a978cd1670c49f53a573faa8a9a2521521678", func(w *Writer) error {
			if err := w.WriteRows([]Row{{Cells: []Cell{{Value: Text("x")}}}}); err != nil {
				return err
			}
			if err := w.AddSheet("Two", AtPosition(0)); err != nil {
				return err
			}
			return w.WriteRows([]Row{{Cells: []Cell{{Value: Text("z")}}}})
		}},
		{"image-only", "1a84beb2fe51e81272ee43406904d4e9bb8fee9c2309a1f6accfdd28e3f27d35", func(w *Writer) error {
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
		{"cell-images", "8f695f2793133bf23c14b62b4de406af21e54484671aafe7cd9d56ee0277daf6", func(w *Writer) error {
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
