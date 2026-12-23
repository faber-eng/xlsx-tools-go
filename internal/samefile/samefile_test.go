package samefile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsOpenFileComparesNormalFilesOnly(t *testing.T) {
	folder := t.TempDir()
	first := filepath.Join(folder, "first")
	second := filepath.Join(folder, "second")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("same"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file, err := os.Open(first)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if !IsOpenFile(file, first) || IsOpenFile(file, second) || IsOpenFile(file, filepath.Join(folder, "missing")) || IsOpenFile(nil, first) {
		t.Fatal("wrong comparison of normal files")
	}
	device, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer device.Close()
	if IsOpenFile(device, os.DevNull) {
		t.Fatal("the null device is not a normal file")
	}
}

type inodeInfo struct {
	os.FileInfo
	system any
}

func (i inodeInfo) Sys() any { return i.system }

func TestHasInodeZeroReadsTheInodeOfTheSystem(t *testing.T) {
	type unixStat struct{ Ino uint64 }
	type otherStat struct{ Size int64 }
	cases := []struct {
		system any
		want   bool
	}{
		{&unixStat{}, true}, {&unixStat{Ino: 7}, false}, {&otherStat{}, false}, {nil, false},
	}
	for _, item := range cases {
		if got := hasInodeZero(inodeInfo{system: item.system}); got != item.want {
			t.Fatalf("%#v: %v, want %v", item.system, got, item.want)
		}
	}
}
