//go:build unix

package outfile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func modeOf(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func fill(t *testing.T, path string) {
	t.Helper()
	file := mustOpen(t, path)
	mustWrite(t, file, "new")
	if err := file.Commit(nil); err != nil {
		t.Fatal(err)
	}
	expectText(t, path, "new")
}

func skipUnlessRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("root only")
	}
}

func TestOldFileKeepsItsMode(t *testing.T) {
	for _, mode := range []os.FileMode{0o600, 0o640, 0o644, 0o604, 0o660, 0o755, 0o777} {
		path := putFile(t, filepath.Join(t.TempDir(), "out"), "old", mode)
		fill(t, path)
		if got := modeOf(t, path); got != mode {
			t.Errorf("mode %o, want %o", got, mode)
		}
	}
}

func TestNewFileGetsTheModeOfTheSystem(t *testing.T) {
	folder := t.TempDir()
	want := filepath.Join(folder, "want")
	file, err := os.Create(want)
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	path := filepath.Join(folder, "out")
	fill(t, path)
	if got := modeOf(t, path); got != modeOf(t, want) {
		t.Fatalf("mode %o, want %o", got, modeOf(t, want))
	}
}

func TestTemporaryFileOfAPrivateReportIsPrivate(t *testing.T) {
	folder := t.TempDir()
	path := putFile(t, filepath.Join(folder, "out"), "old", 0o600)
	file := mustOpen(t, path)
	defer file.Discard()
	if got := modeOf(t, file.temporary); got != 0o600 {
		t.Fatalf("mode %o", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	made, err := createTemporary(target{path: path, old: info}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(made.Name())
	defer made.Close()
	if got := modeOf(t, made.Name()); got != 0o600 {
		t.Fatalf("mode %o before the access rights are set", got)
	}
}

func TestModeThatChangesDuringTheExport(t *testing.T) {
	folder := t.TempDir()
	changed := putFile(t, filepath.Join(folder, "changed"), "old", 0o644)
	appears := filepath.Join(folder, "appears")
	for _, path := range []string{changed, appears} {
		file := mustOpen(t, path)
		mustWrite(t, file, "new")
		putFile(t, path, "other", 0o600)
		if err := file.Commit(nil); err != nil {
			t.Fatal(err)
		}
		if got := modeOf(t, path); got != 0o600 {
			t.Errorf("%s: mode %o", path, got)
		}
	}
}

func TestAllowedModeGetsSmaller(t *testing.T) {
	old := access{mode: 0o640, user: 1, group: 1}
	for _, item := range []struct {
		mode, wantGroup, wantUser, wantBoth os.FileMode
	}{
		{0o640, 0o600, 0o640, 0o600},
		{0o644, 0o644, 0o644, 0o644},
		{0o604, 0o600, 0o604, 0o600},
		{0o466, 0o466, 0o444, 0o444},
		{0o660, 0o600, 0o660, 0o600},
	} {
		old.mode = item.mode
		if got := allowedMode(old, old); got != item.mode {
			t.Errorf("%o with the same owners: %o", item.mode, got)
		}
		if got := allowedMode(old, access{user: 1, group: 2}); got != item.wantGroup {
			t.Errorf("%o with a different group: %o, want %o", item.mode, got, item.wantGroup)
		}
		if got := allowedMode(old, access{user: 2, group: 1}); got != item.wantUser {
			t.Errorf("%o with a different owner: %o, want %o", item.mode, got, item.wantUser)
		}
		if got := allowedMode(old, access{user: 2, group: 2}); got != item.wantBoth {
			t.Errorf("%o with both different: %o, want %o", item.mode, got, item.wantBoth)
		}
	}
	if got := allowedMode(access{mode: 0o660, listed: true}, access{}); got != 0o600 {
		t.Errorf("a file with an access list: %o", got)
	}
}

func TestRootKeepsTheOwnerAndTheGroup(t *testing.T) {
	skipUnlessRoot(t)
	path := putFile(t, filepath.Join(t.TempDir(), "out"), "old", 0o640)
	if err := os.Chown(path, 1000, 1001); err != nil {
		t.Fatal(err)
	}
	fill(t, path)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	system := info.Sys().(*syscall.Stat_t)
	if system.Uid != 1000 || system.Gid != 1001 || info.Mode().Perm() != 0o640 {
		t.Fatalf("%d:%d %o", system.Uid, system.Gid, info.Mode().Perm())
	}
}

func TestReadOnlyFileStopsAtTheStart(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to each file")
	}
	folder := t.TempDir()
	path := putFile(t, filepath.Join(folder, "out"), "old", 0o400)
	if _, err := Open(path); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("%v", err)
	}
	expectText(t, path, "old")
	expectNoTemporaryFile(t, folder)
}

func TestFolderWithoutTheRightToMakeFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to each folder")
	}
	folder := t.TempDir()
	path := putFile(t, filepath.Join(folder, "out"), "old", 0o600)
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(folder, 0o700)
	if _, err := Open(path); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("%v", err)
	}
	expectText(t, path, "old")
}

func TestFolderLinkWithDotDotAfterIt(t *testing.T) {
	folder := t.TempDir()
	deep := filepath.Join(folder, "real", "deep")
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(deep, filepath.Join(folder, "link")); err != nil {
		t.Fatal(err)
	}
	real := putFile(t, filepath.Join(folder, "real", "out"), "old", 0o600)
	near := putFile(t, filepath.Join(folder, "out"), "near", 0o600)
	path := folder + "/link/../out"
	file := mustOpen(t, path)
	mustWrite(t, file, "new")
	if len(temporaryFiles(t, filepath.Join(folder, "real"))) != 1 {
		t.Fatal("the temporary file is in a different folder")
	}
	if err := file.Commit(nil); err != nil {
		t.Fatal(err)
	}
	expectText(t, real, "new")
	expectText(t, near, "near")
}

func TestLinkOfADifferentUserInAStickyFolder(t *testing.T) {
	skipUnlessRoot(t)
	folder := t.TempDir()
	victim := putFile(t, filepath.Join(folder, "victim"), "old", 0o600)
	shared := filepath.Join(folder, "shared")
	if err := os.Mkdir(shared, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o777|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(shared, "out")
	if err := os.Symlink(victim, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Lchown(link, 1000, 1000); err != nil {
		t.Fatal(err)
	}
	if _, err := linkTarget(link); !errors.Is(err, syscall.EACCES) {
		t.Fatalf("%v", err)
	}
	if _, err := Open(link); err == nil {
		t.Fatal("the link of a different user is followed")
	}
	expectText(t, victim, "old")
	if err := os.Chown(shared, 1000, 1000); err != nil {
		t.Fatal(err)
	}
	if _, err := linkTarget(link); err != nil {
		t.Fatalf("the owner of the folder owns the link: %v", err)
	}
}

func TestLinkLoop(t *testing.T) {
	folder := t.TempDir()
	if err := os.Symlink("b", filepath.Join(folder, "a")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a", filepath.Join(folder, "b")); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(filepath.Join(folder, "a")); err == nil {
		t.Fatal("no error")
	}
}

func TestPipeGetsTheBytesAndStays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skip(err)
	}
	reader, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	file := mustOpen(t, path)
	mustWrite(t, file, "bytes")
	data := make([]byte, 5)
	if _, err := io.ReadFull(reader, data); err != nil || string(data) != "bytes" {
		t.Fatalf("%q %v", data, err)
	}
	if err := file.Discard(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("%v %v", info, err)
	}
}
