package xlsx

import (
	"os"
	"path/filepath"
	"testing"
)

func FuzzXlsxWorkbook(f *testing.F) {
	files, err := filepath.Glob(filepath.Join("testdata", "read", "files", "*.xlsx"))
	if err != nil {
		f.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			f.Fatal(err)
		}
		if len(data) <= fuzzSeedFileLimit {
			f.Add(data)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > fuzzInputLimit {
			t.Skip()
		}
		exerciseText(t, data, 0)
	})
}
