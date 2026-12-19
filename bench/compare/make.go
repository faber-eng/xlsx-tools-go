package main

import (
	"archive/zip"
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
)

const (
	xmlHeader     = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`
	mainNamespace = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	relNamespace  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	packageRels   = "http://schemas.openxmlformats.org/package/2006/relationships"
)

var sharedStaticParts = []struct{ name, body string }{
	{"[Content_Types].xml", xmlHeader + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/><Override PartName="/xl/sharedStrings.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml"/></Types>`},
	{"_rels/.rels", xmlHeader + `<Relationships xmlns="` + packageRels + `"><Relationship Id="rId1" Type="` + relNamespace + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
	{"xl/workbook.xml", xmlHeader + `<workbook xmlns="` + mainNamespace + `" xmlns:r="` + relNamespace + `"><sheets><sheet sheetId="1" name="Sheet1" r:id="rId3"/></sheets></workbook>`},
	{"xl/_rels/workbook.xml.rels", xmlHeader + `<Relationships xmlns="` + packageRels + `"><Relationship Id="rId1" Type="` + relNamespace + `/styles" Target="styles.xml"/><Relationship Id="rId2" Type="` + relNamespace + `/sharedStrings" Target="sharedStrings.xml"/><Relationship Id="rId3" Type="` + relNamespace + `/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`},
	{"xl/styles.xml", xmlHeader + `<styleSheet xmlns="` + mainNamespace + `"><fonts count="1"><font><sz val="11"/><name val="Calibri"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/></cellXfs></styleSheet>`},
}

func makeInput(arguments []string) int {
	if len(arguments) != 2 {
		usage()
	}
	rows, err := strconv.Atoi(arguments[1])
	if err != nil || rows < 1 {
		usage()
	}
	switch arguments[0] {
	case "make-plain":
		_, err = oursWrite(inputPath("plain", rows), rows, false, oursVariant{})
	case "make-shared":
		err = writeSharedStringsFile(inputPath("shared", rows), rows)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func writeSharedStringsFile(path string, rows int) (err error) {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}()
	archive := zip.NewWriter(file)
	for _, part := range sharedStaticParts {
		entry, err := archive.Create(part.name)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(entry, part.body); err != nil {
			return err
		}
	}
	if err := writeSharedSheet(archive, rows); err != nil {
		return err
	}
	if err := writeSharedTable(archive, rows); err != nil {
		return err
	}
	return archive.Close()
}

func nameIndex(row int) int {
	switch row {
	case 0:
		return 5
	case 1:
		return 8
	}
	return 11 + 2*(row-2)
}

func statusIndex(row int) int {
	if row%2 == 0 {
		return 7
	}
	return 10
}

func appendSharedCell(line []byte, column byte, number int, index int) []byte {
	line = append(line, `<c r="`...)
	line = append(line, column)
	line = strconv.AppendInt(line, int64(number), 10)
	line = append(line, `" t="s"><v>`...)
	line = strconv.AppendInt(line, int64(index), 10)
	return append(line, `</v></c>`...)
}

func writeSharedSheet(archive *zip.Writer, rows int) error {
	entry, err := archive.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return err
	}
	out := bufio.NewWriterSize(entry, 1<<20)
	out.WriteString(xmlHeader + `<worksheet xmlns="` + mainNamespace + `" xmlns:r="` + relNamespace + `"><sheetData><row r="1">`)
	line := make([]byte, 0, 256)
	for column := range headerNames {
		line = appendSharedCell(line[:0], byte('A'+column), 1, column)
		out.Write(line)
	}
	out.WriteString("</row>")
	for row := 0; row < rows; row++ {
		number := row + 2
		name := nameIndex(row)
		line = append(line[:0], `<row r="`...)
		line = strconv.AppendInt(line, int64(number), 10)
		line = append(line, `"><c r="A`...)
		line = strconv.AppendInt(line, int64(number), 10)
		line = append(line, `"><v>`...)
		line = strconv.AppendInt(line, int64(row), 10)
		line = append(line, `</v></c>`...)
		line = appendSharedCell(line, 'B', number, name)
		line = appendSharedCell(line, 'C', number, name+1)
		line = append(line, `<c r="D`...)
		line = strconv.AppendInt(line, int64(number), 10)
		line = append(line, `"><v>`...)
		line = strconv.AppendFloat(line, rowAmount(row), 'f', -1, 64)
		line = append(line, `</v></c>`...)
		line = appendSharedCell(line, 'E', number, statusIndex(row))
		line = append(line, `</row>`...)
		out.Write(line)
	}
	out.WriteString("</sheetData></worksheet>")
	return out.Flush()
}

func writeSharedTable(archive *zip.Writer, rows int) error {
	entry, err := archive.Create("xl/sharedStrings.xml")
	if err != nil {
		return err
	}
	out := bufio.NewWriterSize(entry, 1<<20)
	unique := len(headerNames) + 2*rows + min(rows, 2)
	total := len(headerNames) + 3*rows
	fmt.Fprintf(out, `%s<sst xmlns="%s" count="%d" uniqueCount="%d">`, xmlHeader, mainNamespace, total, unique)
	for _, name := range headerNames {
		fmt.Fprintf(out, "<si><t>%s</t></si>", name)
	}
	for row := 0; row < rows; row++ {
		fmt.Fprintf(out, "<si><t>%s</t></si><si><t>%s</t></si>", rowName(row), rowEmail(row))
		if row < 2 {
			fmt.Fprintf(out, "<si><t>%s</t></si>", rowStatus(row))
		}
	}
	out.WriteString("</sst>")
	return out.Flush()
}
