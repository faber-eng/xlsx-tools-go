package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	xlsx "github.com/faber-eng/xlsx-tools-go"
	"github.com/faber-eng/xlsx-tools-go/internal/samefile"
)

const (
	exitOK              = 0
	exitConversionError = 1
	exitUsageError      = 2
	fallbackVersion     = "0.24.0"
)

const help = `xlsx-tools: convert .xlsx files, .xls files, .ods files, HTML tables, SpreadsheetML 2003 files and tab-separated text to and from CSV and JSON. Memory use stays flat.

Usage:
  xlsx-tools convert <input> <output> [options]
  xlsx-tools sheets <input> [--password-file <file>]
  xlsx-tools --help
  xlsx-tools --version

Commands:
  convert   Convert a file. The formats come from the file extensions:
            .xlsx, .xls, .ods, .ots, .htm, .html, .xml, .csv, .tsv, .json, .ndjson and .jsonl.
            You can convert a workbook to CSV or JSON, CSV or JSON to .xlsx, and a workbook to .xlsx.
            A workbook is an .xlsx file, an .xls file (Excel 97-2003, BIFF8), an OpenDocument spreadsheet
            (.ods or .ots, no password), an HTML table file, a SpreadsheetML 2003 file (.xml) or a tab-separated text file with the name .xls.
            The tool finds the format from the first bytes, not from the name.
            For a .txt file with tabs, use --from xls.
            The tool does not write .xls, .ods, HTML or XML files. It does not read flat .fods files.
            A conversion from CSV to JSON is not supported. Convert to .xlsx first.
            Use - for standard input or standard output. Then --from or --to is required.
  sheets    Print one line for each sheet: index, name, state and type, separated by tabs.

Files with a password, for convert and sheets:
  --password-file <file>     The first line of the file is the password of an .xlsx or .xls input. The file has 4,096 bytes at most.
  XLSX_TOOLS_PASSWORD        The variable gives the password when there is no --password-file.
  There is no --password option, because other users of the computer can see the arguments of a process.

An .xlsx output with a password, for convert:
  --output-password-file <file>
                             The first line of the file is the password to open the output. The file has 4,096 bytes at most.
  XLSX_TOOLS_OUTPUT_PASSWORD The variable gives the password when there is no --output-password-file.
  Without one of them, the output has no password, also when the input has one.
  A CSV or JSON output cannot have a password. With the option or the variable set, such a conversion fails.
  A lost password cannot be found again.

Options for all conversions:
  --from <format>            xlsx, xls, ods, html, xml, spreadsheetml, csv, tsv, json or ndjson. Overrides the extension of the input.
                             The names xls, ods, html, xml and spreadsheetml all mean a workbook file.
  --to <format>              The same list. Overrides the extension of the output.
  --sheet <name|index>       The sheet to read from a workbook file. An HTML file has the sheets Table1, Table2 and so on. The default is the first worksheet.
                             For an .xlsx output from CSV or JSON, this is the name of the sheet.
  --delimiter <character>    The CSV delimiter. Also: tab, comma, semicolon, pipe.
                             For CSV input the default is auto, for CSV output a comma.
  --encoding <label>         The text encoding of the input. It applies to CSV input and to HTML, SpreadsheetML and tab-separated input.
                             Labels: utf-8, utf-16le, utf-16be, windows-1250, windows-1251, windows-1252 (latin1), shift_jis (sjis, cp932), euc-jp,
                             gbk (gb2312, cp936), gb18030, big5 (cp950) and euc-kr (cp949). A byte order mark in the file wins.
                             For CSV the default is utf-8. For a workbook file the tool reads the declaration or the bytes.
  --sheet-overflow <mode>    error (default) or new-sheet. For .xlsx output: what to do when a sheet is full.
  --extra-keys <mode>        error (default) or ignore. For JSON input: what to do with a key that the first object does not have.

From a workbook file:
  --no-types                 For HTML tables and tab-separated text: give all cells as text. Without it, numbers, dates and TRUE or FALSE get types.
  --bom                      Write the UTF-8 byte order mark to CSV output, so that Excel opens it as UTF-8.
  --eol <lf|crlf>            The line end of CSV output. The default is crlf.
  --escape-formulas          Put a ' before CSV text that starts with =, +, -, @, tab or CR.
  --format <json|ndjson>     JSON output as one array (json, default) or one object on each line.
  --arrays                   JSON output: an array of values for each row, with no header keys.
  --header-row <number>      JSON output: the row number of the header row.
  --utc                      Write and read dates in UTC. The default is the local time zone.
  --serial-dates             Write the serial number of a date cell, not a date text.
  --max-uncompressed-bytes <number>
                             The most bytes that the reader takes from the file. Stops a zip bomb.
  --max-source-bytes <number>
                             The largest input in bytes. Stops a huge file or a huge stream on standard input.
  --max-text-chars <number>  The most text that the reader gives out, in UTF-16 characters. Stops a file that repeats one long string.
                             The default is 1073741824 bytes of UTF-8 text.
  --max-cells <number>       The most cell slots that the reader gives out. A row has one slot for each column up to its last cell. Stops a file of far-right cells.
                             The default is 500000000.
  --max-output-bytes <number>
                             The most bytes of CSV or JSON output. The default is 4294967296.

Each --max- option of a limit also takes the value none, for no limit. --max-column-width is not a limit of this kind.

To .xlsx:
  --no-header                The first CSV record is data, not a header.
  --no-types                 Write all CSV cells as text. Without it, numbers, dates and TRUE or FALSE get types.
  --types                    JSON input: also write numbers and dates in strings as typed cells.
  --no-auto-width            Do not calculate the column widths. The tool then holds back no rows, so the first rows reach the file sooner.
  --max-column-width <n>     The largest calculated column width, in characters, from 1 to 255. The default is 50.
  --max-cells <number>       CSV or JSON input: the most cells that the tool writes, with the padding cells. The least value is 1. The default is 500000000.

From a workbook file to .xlsx:
  The tool copies the values of one sheet. It copies no formulas, styles or other sheets.
  These options work: --sheet (the sheet to read; the new sheet has the same name), --utc, --serial-dates,
  --no-header, --no-types, --no-auto-width, --max-column-width, --sheet-overflow, --max-uncompressed-bytes, --max-source-bytes, --max-text-chars and --max-cells.

Exit codes: 0 done, 1 conversion error, 2 usage error.
`

type optionSpec struct {
	takesValue bool
	short      string
}

var optionSpecs = map[string]optionSpec{
	"from":                   {takesValue: true},
	"to":                     {takesValue: true},
	"sheet":                  {takesValue: true},
	"delimiter":              {takesValue: true},
	"bom":                    {},
	"eol":                    {takesValue: true},
	"escape-formulas":        {},
	"no-types":               {},
	"types":                  {},
	"no-header":              {},
	"no-auto-width":          {},
	"max-column-width":       {takesValue: true},
	"header-row":             {takesValue: true},
	"format":                 {takesValue: true},
	"arrays":                 {},
	"utc":                    {},
	"serial-dates":           {},
	"max-uncompressed-bytes": {takesValue: true},
	"max-source-bytes":       {takesValue: true},
	"max-text-chars":         {takesValue: true},
	"max-cells":              {takesValue: true},
	"max-output-bytes":       {takesValue: true},
	"sheet-overflow":         {takesValue: true},
	"extra-keys":             {takesValue: true},
	"password-file":          {takesValue: true},
	outputPasswordFileOption: {takesValue: true},
	"encoding":               {takesValue: true},
	"help":                   {short: "h"},
	"version":                {short: "v"},
}

var formats = []string{"xlsx", "xls", "ods", "html", "xml", "spreadsheetml", "csv", "tsv", "json", "ndjson"}

const workbookFormat = "workbook"

var formatNames = map[string]string{
	"xlsx": "xlsx", "xls": workbookFormat, "ods": workbookFormat, "html": workbookFormat, "xml": workbookFormat, "spreadsheetml": workbookFormat,
	"csv": "csv", "tsv": "tsv", "json": "json", "ndjson": "ndjson",
}

var extensionFormats = map[string]string{
	".xlsx": "xlsx", ".xls": workbookFormat, ".ods": workbookFormat, ".ots": workbookFormat, ".fods": workbookFormat, ".htm": workbookFormat, ".html": workbookFormat, ".xml": workbookFormat,
	".csv": "csv", ".tsv": "tsv", ".json": "json", ".ndjson": "ndjson", ".jsonl": "ndjson",
}

var delimiterNames = map[string]string{"tab": "\t", `\t`: "\t", "comma": ",", "semicolon": ";", "pipe": "|"}

type usageError struct {
	message string
}

func (e *usageError) Error() string {
	return e.message
}

func usagef(format string, arguments ...any) error {
	return &usageError{message: fmt.Sprintf(format, arguments...)}
}

type parsedArguments struct {
	values      map[string]string
	flags       map[string]bool
	positionals []string
}

func (p parsedArguments) value(name string) (string, bool) {
	value, found := p.values[name]
	return value, found
}

func shortName(letter string) (string, bool) {
	for name, spec := range optionSpecs {
		if spec.short == letter {
			return name, true
		}
	}
	return "", false
}

func parseArguments(arguments []string) (parsedArguments, error) {
	parsed := parsedArguments{values: map[string]string{}, flags: map[string]bool{}}
	for index := 0; index < len(arguments); index++ {
		argument := arguments[index]
		switch {
		case argument == "--":
			parsed.positionals = append(parsed.positionals, arguments[index+1:]...)
			return parsed, nil
		case isPasswordOption(argument):
			return parsed, refusedPasswordOption(argument)
		case strings.HasPrefix(argument, "--"):
			name, inline, hasInline := strings.Cut(argument[2:], "=")
			spec, known := optionSpecs[name]
			if !known {
				return parsed, usagef("Unknown option '--%s'", name)
			}
			if !spec.takesValue {
				if hasInline {
					return parsed, usagef("Option '--%s' does not take an argument", name)
				}
				parsed.flags[name] = true
				continue
			}
			if !hasInline {
				if index+1 >= len(arguments) {
					return parsed, usagef("Option '--%s <value>' argument missing", name)
				}
				inline = arguments[index+1]
				if strings.HasPrefix(inline, "-") && inline != "-" && (name == passwordFileOption || name == outputPasswordFileOption) {
					return parsed, usagef("Option '--%s <value>' argument is ambiguous. To use a value that starts with a dash, write --%s=<value>", name, name)
				}
				if strings.HasPrefix(inline, "-") && inline != "-" {
					return parsed, usagef("Option '--%s <value>' argument is ambiguous. To use a value that starts with a dash, write --%s=%s", name, name, inline)
				}
				index++
			}
			parsed.values[name] = inline
		case len(argument) == 2 && argument[0] == '-' && argument != "--":
			name, known := shortName(argument[1:])
			if !known {
				return parsed, usagef("Unknown option '%s'", argument)
			}
			parsed.flags[name] = true
		case strings.HasPrefix(argument, "-") && argument != "-":
			return parsed, usagef("Unknown option '%s'", argument)
		default:
			parsed.positionals = append(parsed.positionals, argument)
		}
	}
	return parsed, nil
}

func packageVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		version := strings.TrimPrefix(info.Main.Version, "v")
		if version != "" && version != "(devel)" && !strings.Contains(version, "-0.") {
			return version
		}
	}
	return fallbackVersion
}

func asFormat(value, option string) (string, error) {
	format, found := formatNames[value]
	if !found {
		return "", usagef("%s must be one of: %s", option, strings.Join(formats, ", "))
	}
	return format, nil
}

func resolveFormat(file string, explicit string, hasExplicit bool, option string) (string, error) {
	if hasExplicit {
		return asFormat(explicit, option)
	}
	if file == "-" {
		return "", usagef("%s is required when the file is - (standard input or output)", option)
	}
	format, found := extensionFormats[strings.ToLower(filepath.Ext(file))]
	if !found {
		return "", usagef("Cannot find the format of %q from its extension. Use %s with one of: %s", file, option, strings.Join(formats, ", "))
	}
	return format, nil
}

func delimiterOf(arguments parsedArguments, format string) (string, bool, error) {
	value, found := arguments.value("delimiter")
	if !found {
		if format == "tsv" {
			return "\t", true, nil
		}
		return "", false, nil
	}
	if named, isNamed := delimiterNames[strings.ToLower(value)]; isNamed {
		return named, true, nil
	}
	if value == "auto" {
		return value, true, nil
	}
	if len([]rune(value)) != 1 || value == `"` || value == "\r" || value == "\n" {
		return "", false, usagef("--delimiter must be one character that is not a quote, CR or LF. Names: tab, comma, semicolon, pipe, auto.")
	}
	return value, true, nil
}

func choice(arguments parsedArguments, option string, allowed ...string) (string, bool, error) {
	value, found := arguments.value(option)
	if !found {
		return "", false, nil
	}
	for _, candidate := range allowed {
		if candidate == value {
			return value, true, nil
		}
	}
	return "", false, usagef("--%s must be one of: %s", option, strings.Join(allowed, ", "))
}

func allDigits(text string) bool {
	if text == "" {
		return false
	}
	for index := 0; index < len(text); index++ {
		if text[index] < '0' || text[index] > '9' {
			return false
		}
	}
	return true
}

func headerRowOf(arguments parsedArguments) (int, error) {
	value, found := arguments.value("header-row")
	if !found {
		return 0, nil
	}
	number, err := strconv.Atoi(value)
	if !allDigits(value) || value[0] == '0' || err != nil {
		return 0, usagef("--header-row must be a row number of 1 or more")
	}
	return number, nil
}

func maxColumnWidthOf(arguments parsedArguments) (float64, error) {
	value, found := arguments.value("max-column-width")
	if !found {
		return 0, nil
	}
	width, err := strconv.ParseFloat(value, 64)
	if err != nil || !decimalNumber(value) || !(width >= 1 && width <= xlsx.MaxColumnWidth) {
		return 0, usagef("--max-column-width must be a number from 1 to %d", xlsx.MaxColumnWidth)
	}
	return width, nil
}

func decimalNumber(text string) bool {
	whole, fraction, hasPoint := strings.Cut(text, ".")
	return allDigits(whole) && (!hasPoint || allDigits(fraction))
}

func (c conversion) widthOptions() (xlsx.AutoWidth, float64, error) {
	maxWidth, err := maxColumnWidthOf(c.arguments)
	if err != nil {
		return xlsx.AutoWidthDefault, 0, err
	}
	if c.arguments.flags["no-auto-width"] {
		return xlsx.AutoWidthOff, maxWidth, nil
	}
	return xlsx.AutoWidthDefault, maxWidth, nil
}

func byteLimitOf(arguments parsedArguments, option string) (int64, bool, error) {
	value, found := arguments.value(option)
	if !found {
		return 0, false, nil
	}
	if value == "none" {
		return math.MaxInt64, true, nil
	}
	number, err := strconv.ParseInt(value, 10, 64)
	if !allDigits(value) || err != nil {
		unit := "bytes"
		switch option {
		case "max-text-chars":
			unit = "characters"
		case "max-cells":
			unit = "cells"
		}
		return 0, false, usagef("--%s must be a number of %s, 0 or more, or none", option, unit)
	}
	return number, true, nil
}

func fieldLimitOf(arguments parsedArguments, option string) (int64, error) {
	limit, found, err := byteLimitOf(arguments, option)
	if err == nil && found && limit == 0 {
		return 0, usagef("--%s must be 1 or more, or none, for this conversion", option)
	}
	return limit, err
}

func encodingOptionOf(arguments parsedArguments) ([]xlsx.OpenOption, error) {
	label, found := arguments.value("encoding")
	if !found {
		return nil, nil
	}
	option := xlsx.WithEncoding(label)
	_, err := xlsx.OpenWorkbookReader(bytes.NewReader(nil), 0, option)
	var read *xlsx.ReadError
	if err != nil && !errors.As(err, &read) {
		return nil, usagef("--encoding %s", strings.TrimPrefix(strings.TrimPrefix(err.Error(), "xlsx: "), "Encoding "))
	}
	return []xlsx.OpenOption{option}, nil
}

func budgetOf(arguments parsedArguments) ([]xlsx.OpenOption, error) {
	options, err := encodingOptionOf(arguments)
	if err != nil {
		return nil, err
	}
	if limit, found, err := byteLimitOf(arguments, "max-uncompressed-bytes"); err != nil {
		return nil, err
	} else if found {
		options = append(options, xlsx.WithMaxUncompressedBytes(limit))
	}
	if limit, found, err := byteLimitOf(arguments, "max-source-bytes"); err != nil {
		return nil, err
	} else if found {
		options = append(options, xlsx.WithMaxSourceBytes(limit))
	}
	if limit, found, err := byteLimitOf(arguments, "max-text-chars"); err != nil {
		return nil, err
	} else if found {
		options = append(options, xlsx.WithMaxTextChars(limit))
	}
	if limit, found, err := byteLimitOf(arguments, "max-cells"); err != nil {
		return nil, err
	} else if found {
		options = append(options, xlsx.WithMaxCells(limit))
	}
	return options, nil
}

type environment struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
}

func sheetOf(input string, sheet string, found bool, open []xlsx.OpenOption) (xlsx.SheetRef, error) {
	if !found {
		return xlsx.SheetRef{}, nil
	}
	if !allDigits(sheet) {
		return xlsx.SheetByName(sheet), nil
	}
	if input != "-" {
		workbook, err := xlsx.OpenWorkbook(input, open...)
		if err != nil {
			return xlsx.SheetRef{}, err
		}
		defer workbook.Close()
		for _, info := range workbook.Sheets() {
			if info.Name == sheet {
				return xlsx.SheetByName(sheet), nil
			}
		}
	}
	index, err := strconv.Atoi(sheet)
	if err != nil {
		return xlsx.SheetByName(sheet), nil
	}
	return xlsx.SheetByIndex(index), nil
}

func sameFile(input, output string) bool {
	if input == "-" || output == "-" {
		return false
	}
	first, firstErr := filepath.Abs(input)
	second, secondErr := filepath.Abs(output)
	if firstErr == nil && secondErr == nil && first == second {
		return true
	}
	if info, err := os.Stat(input); err != nil || !info.Mode().IsRegular() {
		return false
	}
	file, err := os.Open(input)
	if err != nil {
		return false
	}
	defer file.Close()
	return samefile.IsOpenFile(file, output)
}

type destination struct {
	writer io.Writer
	file   *xlsx.LazyFile
}

func openDestination(output string, env environment) destination {
	if output == "-" {
		return destination{writer: env.stdout}
	}
	file := xlsx.NewLazyFile(output)
	return destination{writer: file, file: file}
}

func (d destination) finish(err error) error {
	if d.file == nil {
		return err
	}
	if err != nil {
		if abortErr := d.file.CloseWithError(err); abortErr != nil {
			return errors.Join(err, abortErr)
		}
		return err
	}
	return d.file.Close()
}

func openSource(input string, env environment) (io.Reader, func() error, error) {
	if input == "-" {
		return env.stdin, func() error { return nil }, nil
	}
	file, err := os.Open(input)
	if err != nil {
		return nil, nil, err
	}
	return file, file.Close, nil
}

func openWorkbook(input string, env environment, open []xlsx.OpenOption) (*xlsx.Workbook, error) {
	if input == "-" {
		return xlsx.OpenWorkbookStream(env.stdin, open...)
	}
	return xlsx.OpenWorkbook(input, open...)
}

type conversion struct {
	input, output string
	from, to      string
	arguments     parsedArguments
	env           environment
	password      string
}

func (c conversion) location() *time.Location {
	if c.arguments.flags["utc"] {
		return time.UTC
	}
	return nil
}

func (c conversion) overflow() (xlsx.SheetOverflow, error) {
	mode, found, err := choice(c.arguments, "sheet-overflow", "error", "new-sheet")
	if err != nil {
		return "", err
	}
	if found && mode == "new-sheet" {
		return xlsx.OverflowNewSheet, nil
	}
	return xlsx.OverflowError, nil
}

func (c conversion) workbookOptions() (open, sheetOpen []xlsx.OpenOption, err error) {
	if open, err = budgetOf(c.arguments); err != nil {
		return nil, nil, err
	}
	if sheetOpen, err = encodingOptionOf(c.arguments); err != nil {
		return nil, nil, err
	}
	password, err := passwordOptionOf(c.arguments)
	if err != nil {
		return nil, nil, err
	}
	return append(open, password...), append(sheetOpen, password...), nil
}

func (c conversion) fromXlsx() error {
	open, sheetOpen, err := c.workbookOptions()
	if err != nil {
		return err
	}
	maxOutputBytes, err := fieldLimitOf(c.arguments, "max-output-bytes")
	if err != nil {
		return err
	}
	sheetValue, hasSheet := c.arguments.value("sheet")
	sheet, err := sheetOf(c.input, sheetValue, hasSheet, sheetOpen)
	if err != nil {
		return err
	}
	read := xlsx.ReadOptions{Sheet: sheet, SerialDates: c.arguments.flags["serial-dates"], NoTypes: c.arguments.flags["no-types"], Location: c.location()}
	delimiter, hasDelimiter, err := delimiterOf(c.arguments, c.to)
	if err != nil {
		return err
	}
	if c.to == "csv" || c.to == "tsv" {
		if !hasDelimiter {
			delimiter = ","
			if c.to == "tsv" {
				delimiter = "\t"
			}
		}
		options := xlsx.XlsxToCSVOptions{ReadOptions: read, Delimiter: delimiter, BOM: c.arguments.flags["bom"], EscapeFormulas: c.arguments.flags["escape-formulas"], MaxOutputBytes: maxOutputBytes}
		eol, hasEOL, err := choice(c.arguments, "eol", "lf", "crlf")
		if err != nil {
			return err
		}
		if hasEOL && eol == "lf" {
			options.EOL = "\n"
		}
		return c.convertText(open, func(workbook *xlsx.Workbook, dst io.Writer) error {
			_, err := workbook.ToCSV(dst, options)
			return err
		})
	}
	format, _, err := choice(c.arguments, "format", "json", "ndjson")
	if err != nil {
		return err
	}
	if format == "" && c.to == "ndjson" {
		format = "ndjson"
	}
	headerRow, err := headerRowOf(c.arguments)
	if err != nil {
		return err
	}
	read.HeaderRow = headerRow
	options := xlsx.XlsxToJSONOptions{ReadOptions: read, Format: xlsx.JSONFormat(format), Rows: xlsx.RowsAsObjects, MaxOutputBytes: maxOutputBytes}
	if c.arguments.flags["arrays"] {
		options.Rows = xlsx.RowsAsArrays
	}
	return c.convertText(open, func(workbook *xlsx.Workbook, dst io.Writer) error {
		_, err := workbook.ToJSON(dst, options)
		return err
	})
}

func (c conversion) convertText(open []xlsx.OpenOption, run func(*xlsx.Workbook, io.Writer) error) error {
	workbook, err := openWorkbook(c.input, c.env, open)
	if err != nil {
		return err
	}
	target := openDestination(c.output, c.env)
	err = run(workbook, target.writer)
	if closeErr := workbook.Close(); err == nil && closeErr != nil {
		err = closeErr
	}
	return target.finish(err)
}

func (c conversion) xlsToXlsx() error {
	open, sheetOpen, err := c.workbookOptions()
	if err != nil {
		return err
	}
	overflow, err := c.overflow()
	if err != nil {
		return err
	}
	autoWidth, maxColumnWidth, err := c.widthOptions()
	if err != nil {
		return err
	}
	sheetValue, hasSheet := c.arguments.value("sheet")
	sheet, err := sheetOf(c.input, sheetValue, hasSheet, sheetOpen)
	if err != nil {
		return err
	}
	options := xlsx.XlsToXlsxOptions{
		ReadOptions:   xlsx.ReadOptions{Sheet: sheet, SerialDates: c.arguments.flags["serial-dates"], NoTypes: c.arguments.flags["no-types"], Location: c.location()},
		Writer:        xlsx.Options{AutoWidth: autoWidth, MaxColumnWidth: maxColumnWidth, Password: c.password},
		NoHeader:      c.arguments.flags["no-header"],
		SheetOverflow: overflow,
	}
	workbook, err := openWorkbook(c.input, c.env, open)
	if err != nil {
		return err
	}
	target := openDestination(c.output, c.env)
	_, err = workbook.ToXlsx(target.writer, options)
	if closeErr := workbook.Close(); err == nil && closeErr != nil {
		err = closeErr
	}
	return target.finish(err)
}

func (c conversion) toXlsx() error {
	overflow, err := c.overflow()
	if err != nil {
		return err
	}
	autoWidth, maxColumnWidth, err := c.widthOptions()
	if err != nil {
		return err
	}
	maxCells, err := fieldLimitOf(c.arguments, "max-cells")
	if err != nil {
		return err
	}
	sheetName, _ := c.arguments.value("sheet")
	writer := xlsx.Options{SheetName: sheetName, Location: c.location(), AutoWidth: autoWidth, MaxColumnWidth: maxColumnWidth, Password: c.password}
	source, closeSource, err := openSource(c.input, c.env)
	if err != nil {
		return err
	}
	defer closeSource()
	target := openDestination(c.output, c.env)
	if c.from == "csv" || c.from == "tsv" {
		delimiter, hasDelimiter, err := delimiterOf(c.arguments, c.from)
		if err != nil {
			return err
		}
		if !hasDelimiter {
			delimiter = "auto"
		}
		if _, err := encodingOptionOf(c.arguments); err != nil {
			return err
		}
		encoding, _ := c.arguments.value("encoding")
		_, err = xlsx.CSVToXlsx(source, target.writer, xlsx.CSVToXlsxOptions{
			Writer:        writer,
			Delimiter:     delimiter,
			Encoding:      encoding,
			NoHeader:      c.arguments.flags["no-header"],
			NoTypes:       c.arguments.flags["no-types"],
			SheetOverflow: overflow,
			MaxCells:      maxCells,
		})
		return target.finish(err)
	}
	extraKeys, _, err := choice(c.arguments, "extra-keys", "error", "ignore")
	if err != nil {
		return err
	}
	format := xlsx.FormatAuto
	if c.from == "ndjson" {
		format = xlsx.FormatNDJSON
	}
	_, err = xlsx.JSONToXlsx(source, target.writer, xlsx.JSONToXlsxOptions{
		Writer:        writer,
		Format:        format,
		Types:         c.arguments.flags["types"],
		ExtraKeys:     xlsx.ExtraKeys(extraKeys),
		SheetOverflow: overflow,
		MaxCells:      maxCells,
	})
	return target.finish(err)
}

func runConvert(arguments parsedArguments, env environment) error {
	if len(arguments.positionals) != 3 {
		return usagef("The convert command needs an input and an output: xlsx-tools convert <input> <output>")
	}
	input, output := arguments.positionals[1], arguments.positionals[2]
	fromValue, hasFrom := arguments.value("from")
	toValue, hasTo := arguments.value("to")
	from, err := resolveFormat(input, fromValue, hasFrom, "--from")
	if err != nil {
		return err
	}
	to, err := resolveFormat(output, toValue, hasTo, "--to")
	if err != nil {
		return err
	}
	if sameFile(input, output) {
		return usagef("The input and the output are the same file. Use another output file.")
	}
	if to == workbookFormat {
		target := strings.TrimPrefix(strings.ToLower(filepath.Ext(output)), ".")
		if hasTo {
			target = strings.ToLower(toValue)
		}
		if target == "xls" {
			return usagef("The tool does not write .xls files. Use .xlsx for the output.")
		}
		if target == "ods" || target == "ots" || target == "fods" {
			return usagef("The tool does not write .ods files. Use .xlsx, CSV or JSON for the output.")
		}
		return usagef("The tool does not write HTML or XML files. Use .xlsx, CSV or JSON for the output.")
	}
	if from == "xlsx" && to == "xlsx" {
		return usagef("The input and the output are both .xlsx. Convert to CSV or JSON, or from CSV or JSON.")
	}
	readsWorkbook := from == "xlsx" || from == workbookFormat
	if !readsWorkbook && to != "xlsx" {
		return usagef("Converting %s to %s is not supported. This tool converts to and from .xlsx. Convert to .xlsx first.", from, to)
	}
	if _, given := arguments.value(passwordFileOption); given && !readsWorkbook {
		return usagef("--password-file opens a workbook file. %s", outputPasswordWays)
	}
	job := conversion{input: input, output: output, from: from, to: to, arguments: arguments, env: env}
	if to != "xlsx" {
		err = refuseOutputPassword(arguments)
	} else {
		job.password, err = outputPasswordOf(arguments)
	}
	if err != nil {
		return err
	}
	switch {
	case from == workbookFormat && to == "xlsx":
		return job.xlsToXlsx()
	case readsWorkbook:
		return job.fromXlsx()
	}
	return job.toXlsx()
}

func runSheets(arguments parsedArguments, env environment) error {
	if len(arguments.positionals) != 2 {
		return usagef("The sheets command needs one input: xlsx-tools sheets <input>")
	}
	if _, given := arguments.value(outputPasswordFileOption); given {
		return usagef("The sheets command writes no file. Remove --output-password-file.")
	}
	open, err := passwordOptionOf(arguments)
	if err != nil {
		return err
	}
	workbook, err := openWorkbook(arguments.positionals[1], env, open)
	if err != nil {
		return err
	}
	var text strings.Builder
	for _, sheet := range workbook.Sheets() {
		fmt.Fprintf(&text, "%d\t%s\t%s\t%s\n", sheet.Index, sheet.Name, sheet.State, sheet.Type)
	}
	closeErr := workbook.Close()
	if _, err := io.WriteString(env.stdout, text.String()); err != nil {
		return err
	}
	return closeErr
}

func describe(err error) string {
	var converted *xlsx.ConvertError
	var read *xlsx.ReadError
	var limited *xlsx.WorkbookLimitError
	switch {
	case errors.As(err, &converted):
		return fmt.Sprintf("%s [%s]", converted.Message, converted.Code)
	case errors.As(err, &read):
		if read.Code == xlsx.CodeEncrypted && strings.Contains(read.Message, "Give it with the option") {
			return fmt.Sprintf("%s [%s] %s", read.Message, read.Code, passwordWays)
		}
		return fmt.Sprintf("%s [%s]", read.Message, read.Code)
	case errors.As(err, &limited):
		return fmt.Sprintf("%s [%s]", limited.Message, limited.Code)
	}
	return strings.TrimPrefix(err.Error(), "xlsx: ")
}

func run(arguments []string, env environment) int {
	parsed, err := parseArguments(arguments)
	if err == nil {
		switch {
		case parsed.flags["help"]:
			if _, writeErr := io.WriteString(env.stdout, help); writeErr != nil && !isBrokenPipe(writeErr) {
				return exitConversionError
			}
			return exitOK
		case parsed.flags["version"]:
			if _, writeErr := fmt.Fprintln(env.stdout, packageVersion()); writeErr != nil && !isBrokenPipe(writeErr) {
				return exitConversionError
			}
			return exitOK
		case len(parsed.positionals) == 0:
			_, _ = io.WriteString(env.stderr, help)
			return exitUsageError
		}
		switch parsed.positionals[0] {
		case "convert":
			err = runConvert(parsed, env)
		case "sheets":
			err = runSheets(parsed, env)
		default:
			err = usagef("Unknown command %q. Use convert or sheets.", parsed.positionals[0])
		}
	}
	if err == nil || isBrokenPipe(err) {
		return exitOK
	}
	var usage *usageError
	if errors.As(err, &usage) {
		fmt.Fprintf(env.stderr, "xlsx-tools: %s\nRun xlsx-tools --help for the usage.\n", usage.message)
		return exitUsageError
	}
	fmt.Fprintf(env.stderr, "xlsx-tools: error: %s\n", describe(err))
	return exitConversionError
}

func main() {
	signal.Ignore(syscall.SIGPIPE)
	os.Exit(run(os.Args[1:], environment{stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr}))
}
