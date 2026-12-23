package xlsx

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
)

func absolutePath(path string) string {
	if path == "" {
		return path
	}
	if runtime.GOOS == "windows" {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return path
		}
		if os.IsPathSeparator(path[len(path)-1]) && !os.IsPathSeparator(absolute[len(absolute)-1]) {
			absolute += string(filepath.Separator)
		}
		return absolute
	}
	if filepath.IsAbs(path) {
		return path
	}
	folder, err := os.Getwd()
	if err != nil {
		return path
	}
	return folder + string(filepath.Separator) + path
}

func hasInodeZero(info os.FileInfo) bool {
	system := reflect.Indirect(reflect.ValueOf(info.Sys()))
	if system.Kind() != reflect.Struct {
		return false
	}
	inode := system.FieldByName("Ino")
	return inode.IsValid() && inode.IsZero()
}

func isOpenFile(file *os.File, path string) bool {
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

func refuseInputAsOutput(source any, destination any) error {
	file, isFile := source.(*os.File)
	output, isPath := destination.(*LazyFile)
	if !isFile || !isPath || !isOpenFile(file, output.path) {
		return nil
	}
	return convertError(ConvertBadOption, 0, "The input and the output are the same file: %s. Use another output file.", output.path)
}

func (w *Workbook) refuseAsOutput(destination any) error {
	if w.temporary {
		return nil
	}
	return refuseInputAsOutput(w.file, destination)
}
