package xlsx

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

const (
	propertySeed        = 20261228
	propertyInputBytes  = 1500
	propertyDurationCut = 100000
)

type property func(testing.TB, *choices)

type choices struct {
	data []byte
	at   int
}

func (c *choices) next() int {
	if c.at >= len(c.data) {
		return 0
	}
	c.at++
	return int(c.data[c.at-1])
}

func (c *choices) below(count int) int {
	return int(c.wide() % uint64(count))
}

func (c *choices) wide() uint64 {
	var number uint64
	for range 8 {
		number = number<<8 | uint64(c.next())
	}
	return number
}

func (c *choices) between(low, high int64) int64 {
	return low + int64(c.wide()%uint64(high-low+1))
}

func (c *choices) pick(texts []string) string {
	return texts[c.next()%len(texts)]
}

func propertySetting(t testing.TB, name string, value int) int {
	text := os.Getenv(name)
	if text == "" {
		return value
	}
	number, err := strconv.Atoi(text)
	if err != nil {
		t.Fatal(err)
	}
	return number
}

func checkProperty(t *testing.T, runs int, check property) {
	t.Helper()
	seed := propertySetting(t, "PROPERTY_SEED", propertySeed)
	runs *= propertySetting(t, "PROPERTY_FACTOR", 1)
	run := 0
	defer func() {
		if t.Failed() {
			t.Logf("PROPERTY_SEED %d, run %d", seed, run+1)
		}
	}()
	for run = 0; run < runs; run++ {
		random := rand.New(rand.NewPCG(uint64(seed), uint64(run)))
		data := make([]byte, propertyInputBytes)
		for index := range data {
			data[index] = byte(random.Uint32())
		}
		check(t, &choices{data: data})
		if t.Failed() {
			return
		}
	}
}

func fuzzProperty(f *testing.F, check property) {
	random := rand.New(rand.NewPCG(propertySeed, 0))
	for size := 16; size <= propertyInputBytes; size *= 4 {
		seed := make([]byte, size)
		for index := range seed {
			seed[index] = byte(random.Uint32())
		}
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<16 {
			t.Skip()
		}
		check(t, &choices{data: data})
	})
}

var propertyTexts = []string{
	"", " ", "  a  ", "=1+1", "+1", "-1", "@x", "007", "1e5", "TRUE", "2026-12-28", "_x000D_", "_x0041_", "_x005F_", "&amp;", "<b>", "]]>", "{{x}}", "\"", "\"\"", "'",
	"a\nb", "\n", "a\tb", "a\r\nb", "\r", "é", "漢字", "😀", "\u200b", "\ufeffx", "a", "b", ",", ";", "|",
}

func (c *choices) text() string {
	var text strings.Builder
	for range c.next() % 6 {
		if c.next()%4 > 0 {
			text.WriteString(c.pick(propertyTexts))
			continue
		}
		if character := rune(c.below(0x110000)); isXMLCharacter(character) {
			text.WriteRune(character)
		}
	}
	return text.String()
}

func (c *choices) textRows(columns, rows int) [][]string {
	table := make([][]string, 1+c.next()%rows)
	for index := range table {
		table[index] = make([]string, 1+c.next()%columns)
		for column := range table[index] {
			table[index][column] = c.text()
		}
	}
	return table
}

func shownValue(value Value) string {
	if text, ok := value.AsText(); ok {
		return fmt.Sprintf("text %q", text)
	}
	if number, ok := value.AsNumber(); ok {
		return "number " + strconv.FormatFloat(number, 'g', -1, 64)
	}
	if flag, ok := value.AsBool(); ok {
		return fmt.Sprintf("bool %t", flag)
	}
	if moment, ok := value.AsTime(); ok {
		return "date " + moment.Format("2006-01-02T15:04:05.000")
	}
	return "empty"
}

func shownRow(values []Value) string {
	count := len(values)
	for count > 0 && values[count-1].IsEmpty() {
		count--
	}
	shown := make([]string, count)
	for index := range shown {
		shown[index] = shownValue(values[index])
	}
	return strings.Join(shown, " | ")
}

func shownTexts(row []string) string {
	values := make([]Value, len(row))
	for index, text := range row {
		if text != "" {
			values[index] = Text(text)
		}
	}
	return shownRow(values)
}

type propertyRead struct {
	rows []string
	code string
}

func readProperty(t testing.TB, source io.Reader, read ReadOptions, options ...OpenOption) propertyRead {
	t.Helper()
	workbook, err := OpenWorkbookStream(source, options...)
	if err != nil {
		return propertyRead{code: damageCode(err)}
	}
	defer workbook.Close()
	var result propertyRead
	for row, err := range workbook.Rows(read) {
		if err != nil {
			result.code = damageCode(err)
			break
		}
		for len(result.rows) < row.Number-1 {
			result.rows = append(result.rows, "")
		}
		result.rows = append(result.rows, shownRow(row.Values))
	}
	return result
}

func wantProperty(t testing.TB, got propertyRead, want []string) {
	t.Helper()
	want = slices.Clone(want)
	for len(want) > 0 && want[len(want)-1] == "" {
		want = want[:len(want)-1]
	}
	for len(got.rows) > 0 && got.rows[len(got.rows)-1] == "" {
		got.rows = got.rows[:len(got.rows)-1]
	}
	if got.code != "" || !slices.Equal(got.rows, want) {
		t.Fatalf("got the error %q and the rows\n%q\nwant\n%q", got.code, got.rows, want)
	}
}

func writeProperty(t testing.TB, options Options, rows [][]Cell) []byte {
	t.Helper()
	var output bytes.Buffer
	writer, err := NewWriter(&output, options)
	if err != nil {
		t.Fatal(err)
	}
	for _, cells := range rows {
		if err := writer.WriteRows([]Row{{Cells: cells}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func textCells(rows [][]string) [][]Cell {
	cells := make([][]Cell, len(rows))
	for index, row := range rows {
		for _, text := range row {
			cells[index] = append(cells[index], Cell{Value: Text(text), Type: TypeText})
		}
	}
	return cells
}

func checkEachPartIsXML(t testing.TB, file []byte) {
	t.Helper()
	for name, text := range tplFileTexts(t, file) {
		if !strings.HasSuffix(name, ".xml") && !strings.HasSuffix(name, ".rels") {
			continue
		}
		decoder := xml.NewDecoder(strings.NewReader(text))
		for {
			_, err := decoder.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
	}
}

func (c *choices) moment() time.Time {
	first := time.Date(1900, 3, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	switch c.next() % 4 {
	case 0:
		return time.UnixMilli(c.between(firstMillisecondAfterExcel-20, firstMillisecondAfterExcel-1)).UTC()
	case 1:
		return time.UnixMilli(c.between(first, first+3*millisecondsPerDay)).UTC()
	default:
		return time.UnixMilli(c.between(first, firstMillisecondAfterExcel-1)).UTC()
	}
}

func (c *choices) number() float64 {
	if c.next()%2 == 0 {
		return float64(int64(c.wide()) >> (c.next() % 64))
	}
	number := math.Float64frombits(c.wide())
	if math.IsNaN(number) || math.Abs(number) > 1e300 || math.Abs(number) < 1e-300 {
		return 0.1
	}
	return number
}

func (c *choices) cell() (Cell, Value) {
	switch c.next() % 6 {
	case 0:
		number := Number(c.number())
		return Cell{Value: number}, number
	case 1:
		flag := Bool(c.next()%2 == 0)
		return Cell{Value: flag}, flag
	case 2:
		moment := Date(c.moment())
		return Cell{Value: moment, Style: Style{NumberFormat: "yyyy-mm-dd hh:mm:ss.000"}}, moment
	case 3:
		days := Number(float64(c.below(propertyDurationCut)) / float64(1+c.next()))
		return Cell{Value: days, Style: Style{NumberFormat: c.pick([]string{"[h]:mm", "[hh]:mm:ss", "[m]", "[mm]:ss", "[s]", "[ss].000"})}}, days
	case 4:
		return Cell{}, Empty()
	default:
		text := c.text()
		if text == "" {
			return Cell{Value: Text(text), Type: TypeText}, Empty()
		}
		return Cell{Value: Text(text), Type: TypeText}, Text(text)
	}
}

func (c *choices) cells() ([][]Cell, []string) {
	rows := make([][]Cell, 1+c.next()%10)
	want := make([]string, len(rows))
	for index := range rows {
		values := make([]Value, 1+c.next()%8)
		rows[index] = make([]Cell, len(values))
		for column := range values {
			rows[index][column], values[column] = c.cell()
		}
		want[index] = shownRow(values)
	}
	return rows, want
}

func theRowsComeBack(t testing.TB, c *choices) {
	rows, want := c.cells()
	file := writeProperty(t, Options{Location: time.UTC, Async: c.next()%2 == 0}, rows)
	checkEachPartIsXML(t, file)
	wantProperty(t, readProperty(t, bytes.NewReader(file), ReadOptions{Location: time.UTC, BlankRows: true}), want)
}

func aPasswordKeepsTheRows(t testing.TB, c *choices) {
	password := "p" + strings.ReplaceAll(c.text(), "\x00", "")
	rows, want := c.cells()
	file := writeProperty(t, Options{Location: time.UTC, Password: password}, rows)
	read := ReadOptions{Location: time.UTC, BlankRows: true}
	wantProperty(t, readProperty(t, bytes.NewReader(file), read, WithPassword(password)), want)
	if got := readProperty(t, bytes.NewReader(file), read, WithPassword(password+"x")); got.code != string(CodeWrongPassword) || len(got.rows) > 0 {
		t.Fatalf("a wrong password gave %q and %d rows", got.code, len(got.rows))
	}
}

func aDateComesBackInItsZone(t testing.TB, c *choices) {
	name := c.pick([]string{"UTC", "Asia/Jakarta", "America/New_York", "Europe/Berlin", "Pacific/Apia", "Australia/Lord_Howe"})
	zone, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	rows := make([][]Cell, 1+c.next()%20)
	want := make([]string, len(rows))
	for index := range rows {
		moment := time.Date(1901+c.below(8098), time.Month(1+c.next()%12), 1+c.next()%31, c.next()%24, c.next()%60, c.next()%60, c.below(1000)*1e6, zone)
		rows[index] = []Cell{{Value: Date(moment), Style: Style{NumberFormat: "yyyy-mm-dd hh:mm:ss.000"}}}
		want[index] = shownValue(Date(moment))
	}
	file := writeProperty(t, Options{Location: zone}, rows)
	wantProperty(t, readProperty(t, bytes.NewReader(file), ReadOptions{Location: zone}), want)
}

func aSerialGivesItsDateIn1904(t testing.TB, c *choices) {
	epoch := time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	last := firstMillisecondAfterExcel - 1 - epoch
	for range 40 {
		milliseconds := c.between(0, last)
		if c.next()%2 == 0 {
			milliseconds = c.between(last-2000, last+2000)
		}
		got, valid := serialToDate(float64(milliseconds)/millisecondsPerDay, true, time.UTC)
		if valid != (milliseconds <= last) {
			t.Fatalf("%d ms: got a date %v", milliseconds, valid)
		}
		if valid && got.UnixMilli() != epoch+milliseconds {
			t.Fatalf("%d ms: got %v", milliseconds, got)
		}
	}
}

func parsePropertyCSV(t testing.TB, content, delimiter, lineEnding string) []string {
	t.Helper()
	var rows []string
	var row []string
	for at := 0; at < len(content); {
		var field string
		if content[at] == '"' {
			at++
			for {
				end := strings.IndexByte(content[at:], '"')
				if end < 0 {
					t.Fatalf("a quote does not close in %q", content)
				}
				field += content[at : at+end]
				at += end + 1
				if !strings.HasPrefix(content[at:], `"`) {
					break
				}
				field += `"`
				at++
			}
		} else {
			end := len(content) - at
			for _, stop := range []string{delimiter, "\r", "\n"} {
				if found := strings.Index(content[at:], stop); found >= 0 {
					end = min(end, found)
				}
			}
			field = content[at : at+end]
			at += end
		}
		row = append(row, field)
		switch {
		case strings.HasPrefix(content[at:], delimiter):
			at += len(delimiter)
			if strings.HasPrefix(content[at:], lineEnding) {
				row = append(row, "")
				rows = append(rows, fmt.Sprintf("%q", row))
				row = nil
				at += len(lineEnding)
			}
		case strings.HasPrefix(content[at:], lineEnding):
			rows = append(rows, fmt.Sprintf("%q", row))
			row = nil
			at += len(lineEnding)
		default:
			t.Fatalf("no delimiter and no line ending at %d of %q", at, content)
		}
	}
	return rows
}

func aCSVFieldComesBack(t testing.TB, c *choices) {
	delimiter := c.pick([]string{",", ";", "\t", "|"})
	lineEnding := c.pick([]string{"\r\n", "\n"})
	guarded := c.next()%2 == 0
	table := c.textRows(6, 10)
	want := make([]string, len(table))
	rows := make([][]Value, len(table))
	for index, row := range table {
		shown := make([]string, len(row))
		for column, text := range row {
			rows[index] = append(rows[index], Text(text))
			shown[column] = text
			if guarded && text != "" && strings.ContainsRune("=+-@\t\r", rune(text[0])) {
				shown[column] = "'" + text
			}
		}
		want[index] = fmt.Sprintf("%q", shown)
	}
	var output bytes.Buffer
	writer, err := NewCSVWriter(&output, CSVWriterOptions{Delimiter: delimiter, EOL: lineEnding, NoBOM: true, NoEscapeFormulas: !guarded})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteRows(rows); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if got := parsePropertyCSV(t, output.String(), delimiter, lineEnding); !slices.Equal(got, want) {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
}

func aConversionToCSVAndBackKeepsTheTexts(t testing.TB, c *choices) {
	table := c.textRows(6, 8)
	if strings.HasPrefix(table[0][0], "\ufeff") {
		return
	}
	delimiter := c.pick([]string{",", ";", "\t", "|"})
	var csv, back bytes.Buffer
	if _, err := XlsxToCSV(bytes.NewReader(writeProperty(t, Options{}, textCells(table))), &csv, XlsxToCSVOptions{Delimiter: delimiter, ReadOptions: ReadOptions{BlankRows: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := CSVToXlsx(bytes.NewReader(csv.Bytes()), &back, CSVToXlsxOptions{Delimiter: delimiter, NoTypes: true, NoHeader: true, KeepEmptyLines: true}); err != nil {
		t.Fatal(err)
	}
	want := make([]string, len(table))
	for index, row := range table {
		want[index] = shownTexts(row)
	}
	wantProperty(t, readProperty(t, &back, ReadOptions{BlankRows: true}), want)
}

var markupTexts = []string{"a", "é", "漢字", "😀", "a\r\nb", "&amp;", "&eacute;", "&#x41;", "&", "<br>", "<b>x</b>", "<!-- c -->", " ", "\r", "\n", "12", "2026-12-28", "<", ">", "\"", "'", ";"}

func (c *choices) markupRows(rowStart, rowEnd, cellStart, cellEnd, between string) string {
	var text strings.Builder
	for row := range 1 + c.next()%5 {
		if row > 0 {
			text.WriteString(between)
		}
		text.WriteString(rowStart)
		for range 1 + c.next()%4 {
			text.WriteString(cellStart)
			for range c.next() % 4 {
				text.WriteString(c.pick(markupTexts))
			}
			text.WriteString(cellEnd)
		}
		text.WriteString(rowEnd)
	}
	return text.String()
}

type blockTable struct {
	name       string
	head       string
	rows       string
	tail       string
	filler     func(int) string
	fillerRows int
}

func commentFiller(length int) string {
	return "<!--" + strings.Repeat("x", length) + "-->"
}

func cellFiller(length int) string {
	return "a\t" + strings.Repeat(strings.Repeat("x", 30000)+"\t", length/30000) + strings.Repeat("x", length%30000) + "\r\n"
}

func (c *choices) blockTables() []blockTable {
	return []blockTable{
		{"HTML", "<table>", c.markupRows("<tr>", "</tr>", "<td>", "</td>", "\r\n"), "</table>", commentFiller, 0},
		{"SpreadsheetML", spreadsheetMLHead + `<Worksheet ss:Name="S"><Table>`, c.markupRows("<Row>", "</Row>", `<Cell><Data ss:Type="String">`, "</Data></Cell>", ""), "</Table></Worksheet></Workbook>", commentFiller, 0},
		{"tab-separated", "", c.markupRows("a", "", "\t", "", "\r\n"), "", cellFiller, 1},
	}
}

func (c *choices) maybeCut(text string) string {
	if c.next()%2 == 0 {
		return text
	}
	return text[:c.below(len(text)+1)]
}

type sizedReader struct {
	data  []byte
	sizes []int
	turn  int
}

func (r *sizedReader) Read(buffer []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	size := min(r.sizes[r.turn%len(r.sizes)], len(r.data), len(buffer))
	r.turn++
	copy(buffer, r.data[:size])
	r.data = r.data[size:]
	return size, nil
}

func (c *choices) blockSizes() []int {
	if c.next()%3 == 0 {
		return []int{1}
	}
	sizes := make([]int, 1+c.next()%5)
	for index := range sizes {
		sizes[index] = 1 + c.next()%40
	}
	return sizes
}

func wantSameRead(t testing.TB, name string, got, want propertyRead) {
	t.Helper()
	count := len(want.rows)
	if want.code != "" {
		count = min(len(got.rows), len(want.rows))
	}
	if got.code != want.code || len(got.rows) < count || !slices.Equal(got.rows[:count], want.rows[:count]) || (want.code == "" && len(got.rows) != count) {
		t.Fatalf("%s: got the error %q and the rows\n%q\nwant the error %q and the rows\n%q", name, got.code, got.rows, want.code, want.rows)
	}
}

func theStreamBlocksDoNotChangeATable(t testing.TB, c *choices) {
	for _, table := range c.blockTables() {
		data := []byte(c.maybeCut(table.head + table.rows + table.tail))
		want := readProperty(t, bytes.NewReader(data), ReadOptions{BlankRows: true})
		wantSameRead(t, table.name, readProperty(t, &sizedReader{data: data, sizes: c.blockSizes()}, ReadOptions{BlankRows: true}), want)
	}
}

func theReadBlocksDoNotChangeATable(t testing.TB, c *choices) {
	for _, table := range c.blockTables() {
		theReadBlocksDoNotChange(t, c, table)
	}
}

func theReadBlocksDoNotChangeOneTable(t testing.TB, c *choices) {
	tables := c.blockTables()
	theReadBlocksDoNotChange(t, c, tables[c.below(len(tables))])
}

func theReadBlocksDoNotChange(t testing.TB, c *choices, table blockTable) {
	rest := c.maybeCut(table.rows + table.tail)
	read := func(length int) propertyRead {
		result := readProperty(t, strings.NewReader(table.head+table.filler(length)+rest), ReadOptions{BlankRows: true})
		result.rows = result.rows[min(table.fillerRows, len(result.rows)):]
		return result
	}
	want := read(1)
	for range 4 {
		start := 0
		if c.next()%2 == 0 {
			start = max(0, len(table.head)-len("<table>"))
		}
		before := start + textBlockBytes - len(table.head)
		overhead := len(table.filler(before)) - before
		wantSameRead(t, table.name, read(before-overhead-c.below(len(rest)+1)), want)
	}
}

func theBlocksOfWriteHTMLDoNotChangeTheFile(t testing.TB, c *choices) {
	var html strings.Builder
	for range 1 + c.next()%8 {
		html.WriteString("<tr>")
		for range 1 + c.next()%4 {
			fmt.Fprintf(&html, `<td rowspan="%d" colspan="%d">`, 1+c.next()%3, 1+c.next()%2)
			for range c.next() % 4 {
				html.WriteString(c.pick(markupTexts))
			}
			html.WriteString("</td>")
		}
		html.WriteString("</tr>")
	}
	write := func(source io.Reader) propertyRead {
		var output bytes.Buffer
		writer, err := NewWriter(&output, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.WriteHTML(source); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return readProperty(t, &output, ReadOptions{BlankRows: true})
	}
	want := write(strings.NewReader(html.String()))
	if want.code != "" {
		t.Fatalf("the written file gave %s", want.code)
	}
	wantSameRead(t, "WriteHTML", write(&sizedReader{data: []byte(html.String()), sizes: c.blockSizes()}), want)
}

func aReadOpensAtItsLimit(t testing.TB, c *choices) {
	table := c.textRows(5, 8)
	cells := 0
	characters := 0
	want := make([]string, len(table))
	for index, row := range table {
		for column := range row {
			if row[column] == "" {
				row[column] = "x"
			}
			characters += len(row[column])
		}
		cells += len(row)
		want[index] = shownTexts(row)
	}
	file := writeProperty(t, Options{}, textCells(table))
	read := func(cells, characters int) propertyRead {
		return readProperty(t, bytes.NewReader(file), ReadOptions{}, WithMaxCells(int64(cells)), WithMaxTextBytes(int64(characters)))
	}
	wantProperty(t, read(cells, characters), want)
	if got := read(cells-1, characters); got.code != string(CodeLimit) {
		t.Fatalf("one cell above the limit gave %q", got.code)
	}
	if got := read(cells, characters-1); got.code != string(CodeLimit) {
		t.Fatalf("one byte above the limit gave %q", got.code)
	}
}

func aSheetTakesItsRowLimit(t testing.TB, c *choices) {
	limit := 1 + c.below(300)
	rows := make([][]Cell, limit)
	for index := range rows {
		rows[index] = []Cell{{Value: Int(int64(index))}}
	}
	file := writeProperty(t, Options{MaxRows: limit}, rows)
	if got := readProperty(t, bytes.NewReader(file), ReadOptions{}); got.code != "" || len(got.rows) != limit {
		t.Fatalf("got %d rows and the error %q, want %d rows", len(got.rows), got.code, limit)
	}
	writer, err := NewWriter(io.Discard, Options{MaxRows: limit})
	if err != nil {
		t.Fatal(err)
	}
	for _, cells := range rows {
		if err := writer.WriteRows([]Row{{Cells: cells}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.WriteRows([]Row{{Cells: rows[0]}}); !errors.Is(err, ErrSheetRowLimit) {
		t.Fatalf("one row above the limit gave %v", err)
	}
	if err := writer.Abort(nil); err != nil && !errors.Is(err, ErrSheetRowLimit) {
		t.Fatal(err)
	}
}

type sheetPart struct {
	Rows []struct {
		Number int `xml:"r,attr"`
		Cells  []struct {
			Reference string `xml:"r,attr"`
			Style     int    `xml:"s,attr"`
		} `xml:"c"`
	} `xml:"sheetData>row"`
	Merges []struct {
		Reference string `xml:"ref,attr"`
	} `xml:"mergeCells>mergeCell"`
}

type stylesPart struct {
	Cells []struct{} `xml:"cellXfs>xf"`
}

func cellPlace(t testing.TB, reference string) (row, column int) {
	t.Helper()
	letters := strings.TrimRight(reference, "0123456789")
	row, err := strconv.Atoi(reference[len(letters):])
	if err != nil || letters == "" {
		t.Fatalf("%q is not a cell", reference)
	}
	for _, letter := range letters {
		column = column*26 + int(letter-'A') + 1
	}
	return row, column
}

func (c *choices) styledCell() Cell {
	colors := []string{"#ff0000", "#00ff00", "#123456", ""}
	cell := Cell{Colspan: 1 + c.next()%3, Rowspan: 1 + c.next()%3, Style: Style{
		Color: c.pick(colors), BackgroundColor: c.pick(colors), FontWeight: c.pick([]string{"bold", ""}),
		NumberFormat: c.pick([]string{"0.00", `#,##0 "x&y"`, ""}), TextAlign: c.pick([]string{"center", "left", ""}),
	}}
	switch c.next() % 3 {
	case 0:
		cell.Value = Text(c.text())
	case 1:
		cell.Value = Int(int64(c.wide() >> 16))
	default:
		cell.Value = Bool(c.next()%2 == 0)
	}
	return cell
}

func theCellsAreInOrder(t testing.TB, c *choices) {
	rows := make([][]Cell, 1+c.next()%8)
	for index := range rows {
		for range 1 + c.next()%5 {
			rows[index] = append(rows[index], c.styledCell())
		}
	}
	file := writeProperty(t, Options{}, rows)
	checkEachPartIsXML(t, file)
	parts := tplFileTexts(t, file)
	var sheet sheetPart
	var styles stylesPart
	if err := errors.Join(xml.Unmarshal([]byte(parts[damageSheetPart]), &sheet), xml.Unmarshal([]byte(parts["xl/styles.xml"]), &styles)); err != nil {
		t.Fatal(err)
	}
	if len(sheet.Rows) < len(rows) || len(styles.Cells) == 0 {
		t.Fatalf("found %d rows and %d styles", len(sheet.Rows), len(styles.Cells))
	}
	lastRow := 0
	for _, row := range sheet.Rows {
		if row.Number <= lastRow {
			t.Fatalf("row %d comes after row %d", row.Number, lastRow)
		}
		lastRow = row.Number
		lastColumn := 0
		for _, cell := range row.Cells {
			cellRow, column := cellPlace(t, cell.Reference)
			if cellRow != row.Number || column <= lastColumn {
				t.Fatalf("%s is not in order in row %d", cell.Reference, row.Number)
			}
			lastColumn = column
			if cell.Style < 0 || cell.Style >= len(styles.Cells) {
				t.Fatalf("%s has the style %d of %d", cell.Reference, cell.Style, len(styles.Cells))
			}
		}
	}
	covered := map[[2]int]bool{}
	for _, merge := range sheet.Merges {
		from, to, found := strings.Cut(merge.Reference, ":")
		if !found {
			t.Fatalf("%q is not a merge", merge.Reference)
		}
		top, left := cellPlace(t, from)
		bottom, right := cellPlace(t, to)
		for row := top; row <= bottom; row++ {
			for column := left; column <= right; column++ {
				if covered[[2]int{row, column}] {
					t.Fatalf("two merges cover the same cell in %s", merge.Reference)
				}
				covered[[2]int{row, column}] = true
			}
		}
	}
}

func aLimitStopsTheRead(file []byte) property {
	const maxRead, maxAllocated = 2 << 20, 8 << 20
	return func(t testing.TB, c *choices) {
		var limit OpenOption
		switch c.next() % 3 {
		case 0:
			limit = WithMaxUncompressedBytes(c.between(10000, 1000000))
		case 1:
			limit = WithMaxTextBytes(c.between(1, 500000))
		default:
			limit = WithMaxCells(c.between(1, 8000))
		}
		source := &countingSource{data: file}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		err := limitStopRead(source, []OpenOption{limit})
		runtime.ReadMemStats(&after)
		if err == nil || damageCode(err) != string(CodeLimit) {
			t.Fatalf("got %v, want LIMIT", err)
		}
		if read := source.read.Load(); read > maxRead {
			t.Fatalf("read %d of %d bytes", read, len(file))
		}
		if allocated := after.TotalAlloc - before.TotalAlloc; allocated > maxAllocated {
			t.Fatalf("allocated %d bytes", allocated)
		}
	}
}

func propertyTemplate(t testing.TB) []byte {
	t.Helper()
	sheet := damageSheetXML(false, 0)
	area := `<row r="1">` + tplInline("A1", "{{customer}}") + `</row><row r="2">` + tplInline("A2", "{{item}}") + tplInline("B2", "{{qty}}") + `</row><row r="3">` + tplInline("A3", "Total") + `</row>`
	sheet = strings.Replace(sheet, `<row r="1">`+tplInline("A1", "{{m}}")+`</row>`, area, 1)
	files := tplFileTexts(t, damagePackage(t, sheet))
	files["docProps/app.xml"] = `<?xml version="1.0"?><Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties"><Application>x</Application></Properties>`
	delete(files, "[Content_Types].xml")
	delete(files, "_rels/.rels")
	return tplPackage{deflate: true, overrides: map[string]string{damageSheetPart: tplWorksheet}, parts: files}.build(t)
}

func aFillKeepsItsValuesAndTheOtherParts(t testing.TB, c *choices) {
	source := propertyTemplate(t)
	customer := "c" + c.text()
	rows := make([]map[string]any, 1+c.next()%8)
	want := []string{shownTexts([]string{customer})}
	for index := range rows {
		item := "i" + c.text()
		quantity := c.between(-1e15, 1e15)
		rows[index] = map[string]any{"item": item, "qty": quantity}
		want = append(want, shownRow([]Value{Text(item), Int(quantity)}))
	}
	want = append(want, shownTexts([]string{"Total"}))
	filled := tplFill(t, source, rows, map[string]any{"customer": customer}, TemplateOptions{Area: CellArea("Data", "A2")})
	checkEachPartIsXML(t, filled.data)
	wantProperty(t, readProperty(t, bytes.NewReader(filled.data), ReadOptions{BlankRows: true}), want)
	before := tplFileTexts(t, source)
	for _, name := range []string{"_rels/.rels", "docProps/app.xml", "xl/_rels/workbook.xml.rels"} {
		if filled.files[name] != before[name] {
			t.Fatalf("the fill changed %s", name)
		}
	}
}

func TestProperties(t *testing.T) {
	largeFile := limitStopArchive(t, limitStopWorkbook("", `<?xml version="1.0"?><sst xmlns="`+tplMainNS+`"/>`))
	cases := []struct {
		name  string
		runs  int
		check property
	}{
		{"the rows of an .xlsx file come back", 300, theRowsComeBack},
		{"a password keeps the rows", 4, aPasswordKeepsTheRows},
		{"a date comes back in its zone", 100, aDateComesBackInItsZone},
		{"a serial number gives its date in the 1904 system", 100, aSerialGivesItsDateIn1904},
		{"a CSV field comes back", 400, aCSVFieldComesBack},
		{"a conversion to CSV and back keeps the texts", 150, aConversionToCSVAndBackKeepsTheTexts},
		{"the stream blocks do not change a table", 200, theStreamBlocksDoNotChangeATable},
		{"the read blocks do not change a table", 150, theReadBlocksDoNotChangeATable},
		{"the blocks of WriteHTML do not change the file", 200, theBlocksOfWriteHTMLDoNotChangeTheFile},
		{"a read opens at its limit", 100, aReadOpensAtItsLimit},
		{"a sheet takes its row limit", 40, aSheetTakesItsRowLimit},
		{"each row comes directly after the skipped rows", 200, eachRowComesAfterTheSkippedRows},
		{"the cells are in order", 200, theCellsAreInOrder},
		{"a limit stops the read", 60, aLimitStopsTheRead(largeFile)},
		{"a fill keeps its values and the other parts", 100, aFillKeepsItsValuesAndTheOtherParts},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) { checkProperty(t, item.runs, item.check) })
	}
}

func TestThePropertyTextsAreValid(t *testing.T) {
	for _, text := range propertyTexts {
		for _, character := range text {
			if !isXMLCharacter(character) || !utf8.ValidString(text) {
				t.Errorf("%q is not a text for XML", text)
			}
		}
	}
}

func FuzzPropertyRows(f *testing.F)       { fuzzProperty(f, theRowsComeBack) }
func FuzzPropertyCSVFields(f *testing.F)  { fuzzProperty(f, aCSVFieldComesBack) }
func FuzzPropertyConversion(f *testing.F) { fuzzProperty(f, aConversionToCSVAndBackKeepsTheTexts) }
func FuzzPropertyBlocks(f *testing.F)     { fuzzProperty(f, theReadBlocksDoNotChangeOneTable) }
func FuzzPropertyWriteHTML(f *testing.F)  { fuzzProperty(f, theBlocksOfWriteHTMLDoNotChangeTheFile) }
func FuzzPropertyTemplate(f *testing.F)   { fuzzProperty(f, aFillKeepsItsValuesAndTheOtherParts) }
