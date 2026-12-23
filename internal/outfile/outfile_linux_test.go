package outfile

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func accessListBytes(user, extra, group, mask, others uint16) []byte {
	const none = 0xffffffff
	data := binary.LittleEndian.AppendUint32(nil, 2)
	for _, entry := range []struct {
		tag, permission uint16
		id              uint32
	}{{1, user, none}, {2, extra, 4242}, {4, group, none}, {0x10, mask, none}, {0x20, others, none}} {
		data = binary.LittleEndian.AppendUint16(data, entry.tag)
		data = binary.LittleEndian.AppendUint16(data, entry.permission)
		data = binary.LittleEndian.AppendUint32(data, entry.id)
	}
	return data
}

func setList(t *testing.T, path, name string, data []byte) {
	t.Helper()
	if err := syscall.Setxattr(path, name, data, 0); errors.Is(err, errors.ErrUnsupported) {
		t.Skip("the file system has no access lists")
	} else if err != nil {
		t.Fatal(err)
	}
}

func TestOldFileWithAnAccessListGivesAPrivateFile(t *testing.T) {
	path := putFile(t, filepath.Join(t.TempDir(), "out"), "old", 0o600)
	setList(t, path, accessListName, accessListBytes(6, 4, 0, 4, 0))
	if got := modeOf(t, path); got != 0o640 || !hasAccessList(path) {
		t.Fatalf("the test file is wrong: %o", got)
	}
	fill(t, path)
	if got := modeOf(t, path); got != 0o600 || hasAccessList(path) {
		t.Fatalf("mode %o, list %v", got, hasAccessList(path))
	}
}

func TestListThatAppearsDuringTheExport(t *testing.T) {
	path := putFile(t, filepath.Join(t.TempDir(), "out"), "old", 0o640)
	file := mustOpen(t, path)
	mustWrite(t, file, "new")
	setList(t, path, accessListName, accessListBytes(6, 4, 0, 4, 0))
	if got := modeOf(t, path); got != 0o640 {
		t.Fatalf("the test file is wrong: %o", got)
	}
	if err := file.Commit(nil); err != nil {
		t.Fatal(err)
	}
	if got := modeOf(t, path); got != 0o600 {
		t.Fatalf("mode %o", got)
	}
}

func TestInheritedList(t *testing.T) {
	folder := t.TempDir()
	path := putFile(t, filepath.Join(folder, "old"), "old", 0o640)
	setList(t, folder, "system.posix_acl_default", accessListBytes(7, 7, 5, 7, 0))
	fill(t, path)
	if got := modeOf(t, path); got != 0o640 || hasAccessList(path) {
		t.Fatalf("an old file without a list: mode %o, list %v", got, hasAccessList(path))
	}
	fresh := filepath.Join(folder, "fresh")
	fill(t, fresh)
	if !hasAccessList(fresh) {
		t.Fatal("a new file lost the list of its folder")
	}
}

func TestMountedFileStopsAtTheStart(t *testing.T) {
	path := os.Getenv("KEEP_OUTPUT_MOUNTED_FILE")
	if path == "" {
		t.Skip("needs KEEP_OUTPUT_MOUNTED_FILE")
	}
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); !errors.Is(err, syscall.EBUSY) {
		t.Fatalf("%v", err)
	}
	expectText(t, path, string(old))
	expectNoTemporaryFile(t, filepath.Dir(path))
}

func TestOpenDescriptorGetsTheBytesDirectly(t *testing.T) {
	path := putFile(t, filepath.Join(t.TempDir(), "out"), "", 0o600)
	open, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	link := fmt.Sprintf("/proc/self/fd/%d", open.Fd())
	file := mustOpen(t, link)
	if !file.direct {
		t.Fatal("not direct")
	}
	mustWrite(t, file, "bytes")
	if err := file.Discard(); err != nil {
		t.Fatal(err)
	}
	expectText(t, path, "bytes")
}
