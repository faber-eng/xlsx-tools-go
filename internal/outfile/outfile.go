package outfile

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const (
	maxLinks        = 40
	maxNameAttempts = 5
	retryTime       = 2 * time.Second
	retryDelay      = 50 * time.Millisecond
	streamAdvice    = "To write directly into the file, open it with os.Create and pass it to NewWriter. A failed export then destroys the old file"
)

var ErrTemporaryFileStays = errors.New("the temporary file stays on the disk")

var syncFile = (*os.File).Sync

type File struct {
	output    string
	target    string
	temporary string
	file      *os.File
	direct    bool
	access    *access
	failure   error
	settled   bool
}

type target struct {
	path   string
	old    os.FileInfo
	direct bool
}

func Open(output string) (*File, error) {
	if err := requireFileName(output); err != nil {
		return nil, err
	}
	found, err := findTarget(output)
	if err != nil {
		return nil, err
	}
	if found.direct {
		file, err := os.Create(output)
		if err != nil {
			return nil, err
		}
		return &File{output: output, file: file, direct: true}, nil
	}
	if found.old != nil {
		return openReplacement(found, output)
	}
	file, err := createTemporary(found, output)
	if err != nil {
		return nil, err
	}
	return &File{output: output, target: found.path, temporary: file.Name(), file: file}, nil
}

func openReplacement(found target, output string) (*File, error) {
	old, err := os.OpenFile(found.path, os.O_WRONLY, 0)
	if err != nil {
		return nil, fmt.Errorf("cannot write to the output file %s: %w", output, err)
	}
	defer old.Close()
	if err := requireReplaceable(found, output); err != nil {
		return nil, err
	}
	file, err := createTemporary(found, output)
	if err != nil {
		return nil, err
	}
	result := &File{output: output, target: found.path, temporary: file.Name(), file: file}
	if isMounted(old, file, folderOf(found.path)) {
		err := fmt.Errorf("cannot replace the output file %s, because the file is a mount. Mount its folder. %s: %w", output, streamAdvice, syscall.EBUSY)
		return nil, errors.Join(err, result.Discard())
	}
	if err := result.takeAccess(found.old); err != nil {
		return nil, errors.Join(err, result.Discard())
	}
	return result, nil
}

func (f *File) Write(data []byte) (int, error) {
	if f.file == nil {
		return 0, os.ErrClosed
	}
	if f.failure != nil {
		return 0, f.failure
	}
	written, err := f.file.Write(data)
	f.failure = err
	return written, err
}

func (f *File) Commit(approve func() error) error {
	if f.file == nil {
		return os.ErrClosed
	}
	if err := f.commit(approve); err != nil {
		return errors.Join(err, f.Discard())
	}
	f.settled = true
	return nil
}

func (f *File) commit(approve func() error) error {
	if f.failure != nil {
		return f.failure
	}
	if !f.direct {
		replacesOldFile, err := f.refreshAccess()
		if err != nil {
			return err
		}
		if replacesOldFile {
			if err := syncFile(f.file); err != nil && !syncNotSupported(err) {
				return err
			}
		}
	}
	file := f.file
	f.file = nil
	if err := file.Close(); err != nil {
		return err
	}
	if approve != nil {
		if err := approve(); err != nil {
			return err
		}
	}
	if f.direct {
		return nil
	}
	err := retryWhileInUse(func() error { return os.Rename(f.temporary, f.target) })
	if err != nil && fileInUse(err) {
		return fmt.Errorf("cannot replace the output file %s. The old file did not change. Another program has the file open, or you have no right to replace it: %w", f.output, err)
	}
	if err != nil {
		return fmt.Errorf("cannot replace the output file %s. The old file did not change: %w", f.output, err)
	}
	return nil
}

func (f *File) Discard() error {
	if f.settled {
		return nil
	}
	f.settled = true
	if f.file != nil {
		f.file.Close()
		f.file = nil
	}
	if f.direct {
		return nil
	}
	err := retryWhileInUse(func() error { return os.Remove(f.temporary) })
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("%w: %s: %w", ErrTemporaryFileStays, f.temporary, err)
}

func (f *File) refreshAccess() (bool, error) {
	now, err := statIfPresent(f.target)
	if err != nil || now == nil {
		return false, err
	}
	if !now.Mode().IsRegular() {
		return true, nil
	}
	return true, f.takeAccess(now)
}

func requireFileName(output string) error {
	if output != "" && !os.IsPathSeparator(output[len(output)-1]) {
		return nil
	}
	if _, err := os.Stat(output); err != nil {
		return err
	}
	return fmt.Errorf("the output is a folder: %s: %w", output, syscall.EISDIR)
}

func statIfPresent(path string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return info, err
}

func findTarget(output string) (target, error) {
	if runtime.GOOS == "windows" && strings.HasPrefix(output, `\\.\`) {
		return target{path: output, direct: true}, nil
	}
	old, err := statIfPresent(output)
	if err != nil {
		return target{}, err
	}
	if old != nil && old.IsDir() {
		return target{}, fmt.Errorf("the output is a folder: %s: %w", output, syscall.EISDIR)
	}
	if old != nil && !old.Mode().IsRegular() {
		return target{path: output, old: old, direct: true}, nil
	}
	path := output
	for range maxLinks + 1 {
		if isDescriptorPath(path) {
			return target{path: output, old: old, direct: true}, nil
		}
		link, err := linkTarget(path)
		if err != nil {
			return target{}, err
		}
		if link == "" {
			return target{path: path, old: old}, nil
		}
		if filepath.IsAbs(link) {
			path = link
		} else {
			path = folderOf(path) + link
		}
	}
	return target{}, fmt.Errorf("the output has too many symbolic links: %s", output)
}

func folderOf(path string) string {
	folder, _ := filepath.Split(path)
	return folder
}

func linkTarget(path string) (string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return "", nil
	}
	if err := requireTrustedLink(path, info); err != nil {
		return "", err
	}
	return os.Readlink(path)
}

func isNumber(text string) bool {
	for _, char := range []byte(text) {
		if char < '0' || char > '9' {
			return false
		}
	}
	return text != ""
}

func isDescriptorPath(path string) bool {
	switch path {
	case "/dev/stdin", "/dev/stdout", "/dev/stderr":
		return true
	}
	parts := strings.Split(path, "/")
	last := len(parts) - 1
	if last < 3 || parts[0] != "" || parts[last-1] != "fd" || !isNumber(parts[last]) {
		return false
	}
	if parts[1] == "dev" {
		return last == 3
	}
	if parts[1] != "proc" || parts[2] != "self" && parts[2] != "thread-self" && !isNumber(parts[2]) {
		return false
	}
	return last == 4 || last == 6 && parts[3] == "task" && isNumber(parts[4])
}

func createTemporary(found target, output string) (*os.File, error) {
	mode := os.FileMode(0o666)
	if found.old != nil {
		mode = 0o600
	}
	for attempt := 1; ; attempt++ {
		random := make([]byte, 8)
		rand.Read(random)
		path := folderOf(found.path) + ".xlsx-tools-" + hex.EncodeToString(random) + ".tmp"
		file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, mode)
		if err == nil {
			return file, nil
		}
		if errors.Is(err, os.ErrExist) && attempt < maxNameAttempts {
			continue
		}
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("the folder of the output file does not exist: %s: %w", output, err)
		}
		if found.old != nil {
			return nil, fmt.Errorf("the library needs a temporary file in the folder of the output file %s, and cannot make it. %s: %w", output, streamAdvice, err)
		}
		return nil, fmt.Errorf("the library needs a temporary file in the folder of the output file %s, and cannot make it: %w", output, err)
	}
}

func retryWhileInUse(action func() error) error {
	deadline := time.Now().Add(retryTime)
	for {
		err := action()
		if err == nil || !fileInUse(err) || !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(retryDelay)
	}
}
