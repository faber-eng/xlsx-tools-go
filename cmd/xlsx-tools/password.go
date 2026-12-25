package main

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	xlsx "github.com/faber-eng/xlsx-tools-go"
)

const (
	passwordFileOption   = "password-file"
	passwordVariable     = "XLSX_TOOLS_PASSWORD"
	maxPasswordFileBytes = 4096
	maxPasswordUnits     = 255
	passwordWays         = "Use --password-file <file> or the variable " + passwordVariable + "."
)

func refusedPasswordOption() error {
	return usagef("There is no --password option, because other users of the computer can see the arguments of a process. %s", passwordWays)
}

func isPasswordOption(argument string) bool {
	name, _, _ := strings.Cut(argument, "=")
	return name == "--password" || name == "-password"
}

func readFailureName(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "ENOENT"
	case errors.Is(err, fs.ErrPermission):
		return "EACCES"
	}
	return "error"
}

func passwordFileBytes(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, usagef("Cannot read the password file (%s).", readFailureName(err))
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxPasswordFileBytes+1))
	if err != nil {
		clear(content)
		return nil, usagef("Cannot read the password file (%s).", readFailureName(err))
	}
	return content, nil
}

func firstLineOf(path string) (string, error) {
	content, err := passwordFileBytes(path)
	if err != nil {
		return "", err
	}
	defer clear(content)
	if len(content) > maxPasswordFileBytes {
		return "", usagef("The password file has more than %d bytes.", maxPasswordFileBytes)
	}
	if !utf8.Valid(content) {
		return "", usagef("The password file is not UTF-8 text.")
	}
	line := bytes.TrimPrefix(content, []byte{0xef, 0xbb, 0xbf})
	line, _, _ = bytes.Cut(line, []byte{'\n'})
	return string(bytes.TrimSuffix(line, []byte{'\r'})), nil
}

func passwordOptionOf(arguments parsedArguments) ([]xlsx.OpenOption, error) {
	path, fromFile := arguments.value(passwordFileOption)
	source := "the first line of the password file"
	var password string
	if fromFile {
		line, err := firstLineOf(path)
		if err != nil {
			return nil, err
		}
		password = line
	} else {
		password = os.Getenv(passwordVariable)
		source = "the variable " + passwordVariable
		if password == "" {
			return nil, nil
		}
	}
	if units := len(utf16.Encode([]rune(password))); !utf8.ValidString(password) || units == 0 || units > maxPasswordUnits {
		return nil, usagef("The password in %s is not valid: it must be UTF-8 text of 1 to %d UTF-16 units.", source, maxPasswordUnits)
	}
	return []xlsx.OpenOption{xlsx.WithPassword(password)}, nil
}
