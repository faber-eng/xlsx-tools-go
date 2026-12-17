package main

import (
	"bytes"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var indexTables = []struct{ file, constant string }{
	{"jis0208", "deflatedJIS0208"},
	{"jis0212", "deflatedJIS0212"},
	{"gb18030", "deflatedGB18030"},
	{"gb18030-ranges", "deflatedGB18030Ranges"},
	{"big5", "deflatedBig5"},
	{"euc-kr", "deflatedEUCKR"},
}

var singleByteNames = []string{
	"windows-1250", "windows-1251", "windows-1252", "ibm866",
	"iso-8859-2", "iso-8859-3", "iso-8859-4", "iso-8859-5", "iso-8859-6", "iso-8859-7", "iso-8859-8",
	"iso-8859-10", "iso-8859-13", "iso-8859-14", "iso-8859-15", "iso-8859-16",
	"koi8-r", "koi8-u", "macintosh", "windows-874",
	"windows-1253", "windows-1254", "windows-1255", "windows-1256", "windows-1257", "windows-1258",
	"x-mac-cyrillic",
}

func singleByteConstant(name string) string {
	var builder strings.Builder
	builder.WriteString("deflated")
	upper := true
	for index := 0; index < len(name); index++ {
		character := name[index]
		if character == '-' {
			upper = true
			continue
		}
		if upper && character >= 'a' && character <= 'z' {
			character -= 'a' - 'A'
		}
		upper = false
		builder.WriteByte(character)
	}
	return builder.String()
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: gentables <encoding-tables folder> <output .go file>")
		os.Exit(2)
	}
	folder, output := os.Args[1], os.Args[2]
	var source bytes.Buffer
	source.WriteString("package xlsx\n\nimport \"sync\"\n\nconst (\n")
	total := 0
	for _, table := range indexTables {
		data, err := os.ReadFile(filepath.Join(folder, table.file+".bin"))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		total += len(data)
		fmt.Fprintf(&source, "%s = %s\n", table.constant, strconv.Quote(string(data)))
	}
	for _, name := range singleByteNames {
		data, err := os.ReadFile(filepath.Join(folder, name+".bin"))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		total += len(data)
		fmt.Fprintf(&source, "%s = %s\n", singleByteConstant(name), strconv.Quote(string(data)))
	}
	source.WriteString(")\n\nvar singleByteLoaders = map[string]func() (*[128]uint32, error){\n")
	for _, name := range singleByteNames {
		fmt.Fprintf(&source, "%q: sync.OnceValues(func() (*[128]uint32, error) { return readSingleByteIndex(%s) }),\n", name, singleByteConstant(name))
	}
	source.WriteString("}\n")
	formatted, err := format.Source(source.Bytes())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(output, formatted, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("%d bytes of tables, %d bytes of source\n", total, len(formatted))
}
