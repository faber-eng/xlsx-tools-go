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
	passwordFileOption       = "password-file"
	outputPasswordFileOption = "output-password-file"
	passwordVariable         = "XLSX_TOOLS_PASSWORD"
	outputPasswordVariable   = "XLSX_TOOLS_OUTPUT_PASSWORD"
	maxPasswordFileBytes     = 4096
	maxPasswordUnits         = 255
	fixedExcelPassword       = "VelvetSweatshop"
	passwordWays             = "Use --password-file <file> or the variable " + passwordVariable + "."
	outputPasswordWays       = "For the password of an .xlsx output, use --output-password-file <file> or the variable " + outputPasswordVariable + "."
)

func refusedPasswordOption(argument string) error {
	name, _, _ := strings.Cut(argument, "=")
	return usagef("There is no --%s option, because other users of the computer can see the arguments of a process. %s %s", strings.TrimLeft(name, "-"), passwordWays, outputPasswordWays)
}

func isPasswordOption(argument string) bool {
	name, _, _ := strings.Cut(argument, "=")
	switch name {
	case "--password", "-password", "--output-password", "-output-password":
		return true
	}
	return false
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

func validPassword(password, source string) error {
	if units := len(utf16.Encode([]rune(password))); !utf8.ValidString(password) || units == 0 || units > maxPasswordUnits {
		return usagef("The password in %s is not valid: it must be UTF-8 text of 1 to %d UTF-16 units.", source, maxPasswordUnits)
	}
	return nil
}

func outputPasswordOf(arguments parsedArguments) (string, error) {
	path, fromFile := arguments.value(outputPasswordFileOption)
	source := "the first line of the output password file"
	var password string
	if fromFile {
		line, err := firstLineOf(path)
		if err != nil {
			return "", err
		}
		password = line
	} else {
		value, set := os.LookupEnv(outputPasswordVariable)
		if !set {
			return "", nil
		}
		password, source = value, "the variable "+outputPasswordVariable
	}
	if err := validPassword(password, source); err != nil {
		return "", err
	}
	if password == fixedExcelPassword {
		return "", usagef("The password in %s is not valid: it must not be the fixed password of Excel. Excel opens such a file without a question, so it protects nothing.", source)
	}
	return password, nil
}

func refuseOutputPassword(arguments parsedArguments) error {
	if _, given := arguments.value(outputPasswordFileOption); given {
		return usagef("--output-password-file works for an .xlsx output only. A CSV or JSON output cannot have a password.")
	}
	if _, set := os.LookupEnv(outputPasswordVariable); set {
		return usagef("The variable %s is set, but a CSV or JSON output cannot have a password. Remove the variable, or write an .xlsx output.", outputPasswordVariable)
	}
	return nil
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
	if err := validPassword(password, source); err != nil {
		return nil, err
	}
	return []xlsx.OpenOption{xlsx.WithPassword(password)}, nil
}
