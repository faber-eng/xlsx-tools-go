package xlsx

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/faber-eng/xlsx-tools-go/internal/samefile"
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

func refuseInputAsOutput(source any, destination any) error {
	file, isFile := source.(*os.File)
	output, isPath := destination.(*LazyFile)
	if !isFile || !isPath || !samefile.IsOpenFile(file, output.path) {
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
