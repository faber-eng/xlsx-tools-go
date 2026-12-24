package outfile

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"
	"time"
)

var temporaryName = regexp.MustCompile(`^\.xlsx-tools-[0-9a-f]{16}\.tmp$`)

func mustOpen(t *testing.T, path string) *File {
	t.Helper()
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func mustWrite(t *testing.T, file *File, text string) {
	t.Helper()
	if _, err := file.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
}

func putFile(t *testing.T, path, text string, mode os.FileMode) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func expectText(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("%s has %q, want %q (%v)", path, data, want, err)
	}
}

func temporaryFiles(t *testing.T, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if temporaryName.MatchString(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	return names
}

func expectNoTemporaryFile(t *testing.T, folder string) {
	t.Helper()
	if names := temporaryFiles(t, folder); len(names) != 0 {
		t.Fatalf("temporary files stay: %v", names)
	}
}

func TestCommitReplacesTheOldFileOnlyAtTheEnd(t *testing.T) {
	for _, old := range []string{"", "old"} {
		folder := t.TempDir()
		path := filepath.Join(folder, "out")
		if old != "" {
			putFile(t, path, old, 0o600)
		}
		file := mustOpen(t, path)
		mustWrite(t, file, "new ")
		mustWrite(t, file, "bytes")
		if len(temporaryFiles(t, folder)) != 1 {
			t.Fatal("no temporary file with the documented name")
		}
		if old != "" {
			expectText(t, path, old)
		} else if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("a file is at the path before the end: %v", err)
		}
		if err := file.Commit(nil); err != nil {
			t.Fatal(err)
		}
		expectText(t, path, "new bytes")
		expectNoTemporaryFile(t, folder)
		if err := file.Discard(); err != nil {
			t.Fatal(err)
		}
		expectText(t, path, "new bytes")
		if _, err := file.Write([]byte("x")); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("a write after the end: %v", err)
		}
		if err := file.Commit(nil); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("a second end: %v", err)
		}
	}
}

func TestDiscardKeepsTheOldFile(t *testing.T) {
	folder := t.TempDir()
	path := putFile(t, filepath.Join(folder, "out"), "old", 0o600)
	file := mustOpen(t, path)
	mustWrite(t, file, "new")
	for range 2 {
		if err := file.Discard(); err != nil {
			t.Fatal(err)
		}
	}
	expectText(t, path, "old")
	expectNoTemporaryFile(t, folder)
}

func TestRefusedCommitKeepsTheOldFile(t *testing.T) {
	folder := t.TempDir()
	path := putFile(t, filepath.Join(folder, "out"), "old", 0o600)
	file := mustOpen(t, path)
	mustWrite(t, file, "new")
	refused := errors.New("refused")
	if err := file.Commit(func() error { return refused }); !errors.Is(err, refused) {
		t.Fatal(err)
	}
	expectText(t, path, "old")
	expectNoTemporaryFile(t, folder)
}

func TestFailedWriteStopsTheCommit(t *testing.T) {
	folder := t.TempDir()
	path := putFile(t, filepath.Join(folder, "out"), "old", 0o600)
	file := mustOpen(t, path)
	mustWrite(t, file, "half")
	working := file.file
	readOnly, err := os.Open(file.temporary)
	if err != nil {
		t.Fatal(err)
	}
	file.file = readOnly
	_, failure := file.Write([]byte("lost"))
	file.file = working
	readOnly.Close()
	if failure == nil {
		t.Fatal("the write gave no error")
	}
	if _, err := file.Write([]byte("later")); err != failure {
		t.Fatalf("a write after the failure: %v", err)
	}
	if err := file.Commit(nil); !errors.Is(err, failure) {
		t.Fatalf("%v", err)
	}
	expectText(t, path, "old")
	expectNoTemporaryFile(t, folder)
}

func TestCommitWaitsForTheDiskOnlyWithAnOldFile(t *testing.T) {
	original := syncFile
	t.Cleanup(func() { syncFile = original })
	synced := 0
	syncFile = func(file *os.File) error {
		synced++
		return original(file)
	}
	cases := []struct {
		name         string
		oldFile      bool
		duringExport func(t *testing.T, path string)
		want         int
	}{
		{name: "new path", want: 0},
		{name: "old file", oldFile: true, want: 1},
		{name: "old file appears", duringExport: func(t *testing.T, path string) { putFile(t, path, "old", 0o644) }, want: 1},
		{name: "old file disappears", oldFile: true, duringExport: func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}, want: 0},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "report.xlsx")
			if test.oldFile {
				putFile(t, path, "old", 0o644)
			}
			synced = 0
			file := mustOpen(t, path)
			mustWrite(t, file, "new")
			if test.duringExport != nil {
				test.duringExport(t, path)
			}
			if err := file.Commit(nil); err != nil {
				t.Fatal(err)
			}
			expectText(t, path, "new")
			if synced != test.want {
				t.Fatalf("%d disk waits, want %d", synced, test.want)
			}
		})
	}
}

func TestFailedDiskWaitKeepsTheOldFile(t *testing.T) {
	original := syncFile
	t.Cleanup(func() { syncFile = original })
	broken := errors.New("broken disk")
	syncFile = func(*os.File) error { return broken }
	path := putFile(t, filepath.Join(t.TempDir(), "report.xlsx"), "old", 0o644)
	file := mustOpen(t, path)
	mustWrite(t, file, "new")
	if err := file.Commit(nil); !errors.Is(err, broken) {
		t.Fatalf("got %v, want the error of the disk", err)
	}
	expectText(t, path, "old")
	if names := temporaryFiles(t, filepath.Dir(path)); len(names) != 0 {
		t.Fatalf("temporary files stay: %v", names)
	}
}

func TestFailedRenameKeepsWhatIsAtThePath(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "out")
	file := mustOpen(t, path)
	mustWrite(t, file, "new")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	inside := putFile(t, filepath.Join(path, "inside"), "stay", 0o600)
	if err := file.Commit(nil); err == nil {
		t.Fatal("the rename over a folder gave no error")
	}
	expectText(t, inside, "stay")
	expectNoTemporaryFile(t, folder)
}

func TestTemporaryFileThatIsGone(t *testing.T) {
	folder := t.TempDir()
	file := mustOpen(t, filepath.Join(folder, "out"))
	file.file.Close()
	if err := os.Remove(file.temporary); err != nil {
		t.Fatal(err)
	}
	if err := file.Discard(); err != nil {
		t.Fatal(err)
	}
}

func TestTemporaryFileThatStaysIsNamedInTheError(t *testing.T) {
	folder := t.TempDir()
	file := mustOpen(t, filepath.Join(folder, "out"))
	file.file.Close()
	if err := os.Remove(file.temporary); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file.temporary, 0o700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(file.temporary, "inside"), "stay", 0o600)
	err := file.Discard()
	if !errors.Is(err, ErrTemporaryFileStays) || !bytes.Contains([]byte(err.Error()), []byte(file.temporary)) {
		t.Fatalf("%v", err)
	}
}

func TestOpenRefusesWhatIsNotAFile(t *testing.T) {
	folder := t.TempDir()
	separator := string(filepath.Separator)
	for _, path := range []string{"", folder, folder + separator, filepath.Join(folder, "new") + separator, filepath.Join(folder, "missing", "out")} {
		if file, err := Open(path); err == nil {
			file.Discard()
			t.Errorf("%q gave no error", path)
		}
	}
	entries, err := os.ReadDir(folder)
	if err != nil || len(entries) != 0 {
		t.Fatalf("%v %v", entries, err)
	}
}

func TestHardLinkKeepsTheOldBytes(t *testing.T) {
	folder := t.TempDir()
	path := putFile(t, filepath.Join(folder, "out"), "old", 0o600)
	other := filepath.Join(folder, "other")
	if err := os.Link(path, other); err != nil {
		t.Skip(err)
	}
	file := mustOpen(t, path)
	mustWrite(t, file, "new")
	if err := file.Commit(nil); err != nil {
		t.Fatal(err)
	}
	expectText(t, path, "new")
	expectText(t, other, "old")
}

func TestLinkStaysAndItsTargetIsNew(t *testing.T) {
	folder := t.TempDir()
	inside := filepath.Join(folder, "inside")
	if err := os.Mkdir(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, old := range []bool{true, false} {
		target := filepath.Join(inside, "target")
		os.Remove(target)
		if old {
			putFile(t, target, "old", 0o600)
		}
		link := filepath.Join(folder, "link")
		os.Remove(link)
		if err := os.Symlink(filepath.Join("inside", "target"), link); err != nil {
			t.Skip(err)
		}
		file := mustOpen(t, link)
		if len(temporaryFiles(t, inside)) != 1 {
			t.Fatal("the temporary file is not beside the target")
		}
		mustWrite(t, file, "new")
		if err := file.Commit(nil); err != nil {
			t.Fatal(err)
		}
		expectText(t, target, "new")
		if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("the link is gone: %v %v", info, err)
		}
	}
}

func TestDescriptorPaths(t *testing.T) {
	for path, want := range map[string]bool{
		"/dev/stdout": true, "/dev/stderr": true, "/dev/fd/3": true, "/proc/self/fd/1": true, "/proc/12/fd/7": true,
		"/proc/thread-self/fd/1": true, "/proc/self/task/12/fd/1": true,
		"/proc/self/cwd/report.xlsx": false, "/proc/self/fd/x": false, "/dev/fd": false, "/home/fd/3": false,
		"/proc/self/task/fd/1": false, "/data/proc/self/fd/1": false, "": false, "3": false,
	} {
		if got := isDescriptorPath(path); got != want {
			t.Errorf("%q: %v, want %v", path, got, want)
		}
	}
}

func TestDeviceStaysAfterAFailure(t *testing.T) {
	file := mustOpen(t, os.DevNull)
	if runtime.GOOS == "windows" {
		file.Discard()
		file = mustOpen(t, `\\.\NUL`)
	}
	if !file.direct {
		t.Fatal("the device is not a direct output")
	}
	mustWrite(t, file, "bytes")
	if err := file.Discard(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(os.DevNull); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsRetriesWhileTheFileIsOpen(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	folder := t.TempDir()
	path := putFile(t, filepath.Join(folder, "out"), "old", 0o600)
	holder, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	file := mustOpen(t, path)
	mustWrite(t, file, "first")
	start := time.Now()
	if err := file.Commit(nil); err == nil || time.Since(start) < retryTime {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
	expectText(t, path, "old")
	expectNoTemporaryFile(t, folder)
	file = mustOpen(t, path)
	mustWrite(t, file, "second")
	closed := make(chan struct{})
	go func() {
		time.Sleep(300 * time.Millisecond)
		holder.Close()
		close(closed)
	}()
	if err := file.Commit(nil); err != nil {
		t.Fatal(err)
	}
	<-closed
	expectText(t, path, "second")
}
