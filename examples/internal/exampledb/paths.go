package exampledb

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const OutputDirectoryVariable = "XLSX_EXAMPLES_OUTPUT"

func OutputPath(fileName string) (string, error) {
	directory := os.Getenv(OutputDirectoryVariable)
	if directory == "" {
		root, err := moduleRoot()
		if err != nil {
			return "", err
		}
		directory = filepath.Join(root, "examples", "output")
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return "", fmt.Errorf("create output directory: %w", err)
	}
	return filepath.Join(directory, fileName), nil
}

func moduleRoot() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get working directory: %w", err)
	}
	for {
		_, err := os.Stat(filepath.Join(directory, "go.mod"))
		if err == nil {
			return directory, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("find module root: %w", err)
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", errors.New("find module root: no go.mod above the working directory")
		}
		directory = parent
	}
}

func InputPath(directory, fileName string) (string, error) {
	root, err := moduleRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "examples", directory, fileName), nil
}
