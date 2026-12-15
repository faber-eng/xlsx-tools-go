package main

import (
	"fmt"
	"strconv"
)

func verify(arguments []string) int {
	if len(arguments) != 2 {
		usage()
	}
	path := arguments[0]
	expected, err := strconv.Atoi(arguments[1])
	if err != nil {
		usage()
	}
	failed := false
	check := func(name string, counted int, err error) {
		switch {
		case err != nil:
			fmt.Printf("%s: error: %v\n", name, err)
			failed = true
		case counted != expected:
			fmt.Printf("%s: %d rows, expected %d\n", name, counted, expected)
			failed = true
		default:
			fmt.Printf("%s: %d rows ok\n", name, counted)
		}
	}
	counted, err := oursRead(path)
	check("xlsx-tools-go", counted, err)
	counted, err = excelizeIterate(path)
	check("excelize", counted, err)
	if failed {
		return 1
	}
	return 0
}
