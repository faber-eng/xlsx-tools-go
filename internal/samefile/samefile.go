package samefile

import (
	"os"
	"path/filepath"
	"reflect"
)

func hasInodeZero(info os.FileInfo) bool {
	system := reflect.Indirect(reflect.ValueOf(info.Sys()))
	if system.Kind() != reflect.Struct {
		return false
	}
	inode := system.FieldByName("Ino")
	return inode.IsValid() && inode.IsZero()
}

func IsOpenFile(file *os.File, path string) bool {
	if file == nil {
		return false
	}
	open, openErr := file.Stat()
	other, otherErr := os.Stat(path)
	if openErr != nil || otherErr != nil || !open.Mode().IsRegular() || !other.Mode().IsRegular() || !os.SameFile(open, other) {
		return false
	}
	if !hasInodeZero(open) {
		return true
	}
	first, firstErr := filepath.EvalSymlinks(file.Name())
	second, secondErr := filepath.EvalSymlinks(path)
	return firstErr == nil && secondErr == nil && first == second
}
