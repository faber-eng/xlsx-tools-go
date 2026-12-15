package xlsx

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"testing"
)

func TestZZDiag(t *testing.T) {
	png := buildPNG(40, 30)
	var output bytes.Buffer
	w, _ := NewWriter(&output, Options{})
	w.WriteRows([]Row{{Cells: []Cell{{Value: Text("x")}}}})
	w.AddImage(ImageBytes(png), "C3", WithImageAlt("logo"))
	w.Close()
	archive, _ := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
	for _, f := range archive.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		fmt.Printf("PART %s %d %x\n", f.Name, len(b), sha256.Sum256(b))
		if bytes.Contains([]byte(f.Name), []byte("drawing")) || f.Name == "[Content_Types].xml" {
			fmt.Printf("BODY %s\n%s\n", f.Name, b)
		}
	}
}
