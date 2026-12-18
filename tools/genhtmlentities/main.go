package main

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/format"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	binSHA256     = "d20b5ce121af140a9bb370e9b518a5d7f5807ab6c77cd9770a7824a22818a26f"
	expectedNames = 2231
	legacyNames   = 106
)

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: genhtmlentities <encoding-tables folder> <output .go file>")
		os.Exit(2)
	}
	data, err := os.ReadFile(filepath.Join(os.Args[1], "html-entities.bin"))
	if err != nil {
		fail(err)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != binSHA256 {
		fail(fmt.Errorf("the SHA-256 of html-entities.bin is %s, expected %s", got, binSHA256))
	}
	payload, err := io.ReadAll(flate.NewReader(bytes.NewReader(data)))
	if err != nil {
		fail(err)
	}
	lines := strings.Split(string(payload), "\n")
	if len(lines) != expectedNames {
		fail(fmt.Errorf("the table has %d names, expected %d", len(lines), expectedNames))
	}
	legacy := 0
	for _, line := range lines {
		name, _, found := strings.Cut(line, "=")
		if !found || name == "" {
			fail(fmt.Errorf("bad line %q", line))
		}
		if !strings.HasSuffix(name, ";") {
			legacy++
		}
	}
	if legacy != legacyNames {
		fail(fmt.Errorf("the table has %d names without a semicolon, expected %d", legacy, legacyNames))
	}
	var source bytes.Buffer
	fmt.Fprintf(&source, "package xlsx\n\nconst deflatedHTMLEntities = %s\n", strconv.Quote(string(data)))
	formatted, err := format.Source(source.Bytes())
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(os.Args[2], formatted, 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("%d names, %d bytes deflated, %d bytes of source\n", len(lines), len(data), len(formatted))
}
