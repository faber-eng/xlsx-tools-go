package xlsx

import (
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

const (
	maxContentTypeOverrides = 40000
	maxSharedItemTextChars  = 7 * 260
	maxFillNameDigits       = 15
	maxTableColumns         = 16384
	fillNamePrefix          = "_fill_"
)

type elementsOnly struct{}

func (elementsOnly) wantsText() bool      { return false }
func (elementsOnly) text(_ []byte) error  { return nil }
func (elementsOnly) close(_ []byte) error { return nil }

func scanArchivePart(archive *zipArchive, closed *atomic.Bool, name string, handler xmlHandler, required bool) (bool, error) {
	entry, found := archive.find(name)
	if !found {
		if required {
			return false, readError(CodeMissingPart, fmt.Sprintf("The part %s is not in the file", name))
		}
		return false, nil
	}
	reader, err := archive.open(entry, closed)
	if err != nil {
		return false, err
	}
	defer reader.Close()
	if err := newStrictXMLScanner(handler, entry.name).scan(reader); err != nil {
		return false, preferDamage(reader, err)
	}
	if complete, ok := handler.(interface{ assertComplete() error }); ok {
		if err := complete.assertComplete(); err != nil {
			return false, err
		}
	}
	return true, nil
}

type wellFormedScan struct {
	elementsOnly
}

func (wellFormedScan) open(_ []byte, _ *xmlAttributes) error { return nil }

type mainNamespaceScan struct {
	elementsOnly
	scanner *xmlScanner
	checked bool
}

func (s *mainNamespaceScan) attach(scanner *xmlScanner) { s.scanner = scanner }

func (s *mainNamespaceScan) open(_ []byte, _ *xmlAttributes) error {
	if s.checked {
		return nil
	}
	s.checked = true
	_, err := s.scanner.mainPrefix(s.scanner.tagName())
	return err
}

func scanArchiveRelationships(archive *zipArchive, closed *atomic.Bool, part string) (relationshipList, error) {
	handler := &relationshipsHandler{list: relationshipList{index: map[string]int{}}}
	if _, err := scanArchivePart(archive, closed, part, handler, false); err != nil {
		return relationshipList{}, err
	}
	return handler.list, nil
}

type contentTypesScan struct {
	elementsOnly
	types map[string]string
	order []string
}

func newContentTypesScan() *contentTypesScan {
	return &contentTypesScan{types: map[string]string{}}
}

func (s *contentTypesScan) open(name []byte, attributes *xmlAttributes) error {
	if string(name) != "Override" {
		return nil
	}
	part, _ := attributes.get("PartName")
	kind, _ := attributes.get("ContentType")
	key := string(part)
	if len(key) > 0 && key[0] == '/' {
		key = key[1:]
	}
	key = jsToLower(key)
	if _, exists := s.types[key]; !exists {
		if len(s.types) >= maxContentTypeOverrides {
			return readError(CodeLimit, fmt.Sprintf("[Content_Types].xml has more than %d overrides", maxContentTypeOverrides))
		}
		s.order = append(s.order, key)
	}
	s.types[key] = string(kind)
	return nil
}

func matchPlaceholder(text string) (string, bool) {
	length := len(text)
	if length < 5 || text[0] != '{' || text[1] != '{' || text[length-2] != '}' || text[length-1] != '}' {
		return "", false
	}
	key := text[2 : length-2]
	units := 0
	for _, r := range key {
		if r == '{' || r == '}' || r < 0x20 {
			return "", false
		}
		if r > 0xffff {
			units += 2
		} else {
			units++
		}
		if units > maxKeyChars {
			return "", false
		}
	}
	first, _ := utf8.DecodeRuneInString(key)
	last, _ := utf8.DecodeLastRuneInString(key)
	if isJSSpace(first) || isInvisibleRune(first) || isJSSpace(last) || isInvisibleRune(last) {
		return "", false
	}
	if area, rest, found := strings.Cut(key, "."); found {
		before, _ := utf8.DecodeLastRuneInString(area)
		after, _ := utf8.DecodeRuneInString(rest)
		if isInvisibleRune(before) || isInvisibleRune(after) {
			return "", false
		}
	}
	return key, true
}

func isInvisibleRune(r rune) bool {
	switch {
	case r == 0xad || r == 0x61c || r == 0x180e || r == 0xfeff:
		return true
	case r >= 0x200b && r <= 0x200f:
		return true
	case r >= 0x202a && r <= 0x202e:
		return true
	case r >= 0x2060 && r <= 0x206f:
		return true
	}
	return false
}

type placeholderScan struct {
	found    map[int]string
	index    int
	buffer   []byte
	runStart int
	decoded  []byte
	units    int
	tooLong  bool
	inItem   bool
	phonetic int
	reading  bool
}

func newPlaceholderScan() *placeholderScan {
	return &placeholderScan{found: map[int]string{}, index: -1}
}

func (s *placeholderScan) wantsText() bool {
	return s.reading
}

func (s *placeholderScan) open(name []byte, _ *xmlAttributes) error {
	switch string(name) {
	case "si":
		s.index++
		s.inItem = true
		s.buffer = s.buffer[:0]
		s.runStart = 0
		s.units = 0
		s.tooLong = false
		s.phonetic = 0
	case "rPh":
		s.phonetic++
	case "t":
		if s.inItem && s.phonetic == 0 {
			s.endRun()
			s.reading = true
		}
	}
	return nil
}

func (s *placeholderScan) text(text []byte) error {
	if s.tooLong {
		return nil
	}
	if len(text) > 3*maxSharedItemTextChars {
		s.discard()
		return nil
	}
	s.units += utf16UnitsOfBytes(text)
	if s.units > maxSharedItemTextChars {
		s.discard()
		return nil
	}
	s.buffer = append(s.buffer, text...)
	return nil
}

func (s *placeholderScan) discard() {
	s.tooLong = true
	s.buffer = s.buffer[:0]
	s.runStart = 0
}

func (s *placeholderScan) endRun() {
	s.buffer, s.decoded = appendDecodedRun(s.buffer, s.runStart, s.decoded)
	s.runStart = len(s.buffer)
}

func (s *placeholderScan) close(name []byte) error {
	switch string(name) {
	case "t":
		s.reading = false
	case "rPh":
		s.phonetic--
	case "si":
		s.inItem = false
		if s.tooLong {
			return nil
		}
		s.endRun()
		key, ok := matchPlaceholder(string(s.buffer))
		if !ok {
			return nil
		}
		if len(s.found) >= maxPlaceholderStrings {
			return readError(CodeLimit, fmt.Sprintf("The shared strings have more than %d {{key}} texts", maxPlaceholderStrings))
		}
		s.found[s.index] = key
	}
	return nil
}

type rawXfAttribute struct {
	name  string
	value string
}

type rawXf struct {
	attributes []rawXfAttribute
	children   []byte
}

type stylesScan struct {
	elementsOnly
	wanted           map[int]struct{}
	dates            dateStyleFlags
	rawXf            map[int]*rawXf
	maxNumberFormat  int
	hasNumberFormats bool
	cellXfCount      int
	customFormats    map[int]bool
	inFormats        bool
	inCellXfs        bool
	current          *rawXf
	rawChars         int
	fonts            []runFont
	inFonts          bool
	inFont           bool
}

func newStylesScan(wanted map[int]struct{}) *stylesScan {
	return &stylesScan{wanted: wanted, rawXf: map[int]*rawXf{}, maxNumberFormat: 163, customFormats: map[int]bool{}}
}

func appendEscapedAttribute(dst, value []byte) []byte {
	for _, code := range value {
		switch code {
		case '&':
			dst = append(dst, "&amp;"...)
		case '<':
			dst = append(dst, "&lt;"...)
		case '"':
			dst = append(dst, "&quot;"...)
		default:
			dst = append(dst, code)
		}
	}
	return dst
}

func (s *stylesScan) open(name []byte, attributes *xmlAttributes) error {
	if s.inFonts || string(name) == "fonts" {
		s.openFont(name, attributes)
		return nil
	}
	switch {
	case string(name) == "numFmts":
		s.inFormats = true
		s.hasNumberFormats = true
	case string(name) == "numFmt" && s.inFormats:
		if len(s.customFormats) >= maxCustomNumberFormats {
			return readError(CodeLimit, fmt.Sprintf("The workbook has more than %d number formats", maxCustomNumberFormats))
		}
		code, _ := attributes.get("formatCode")
		if id, valid := attributeInt(attributes, "numFmtId"); valid {
			s.customFormats[id] = isDateFormatCode(code)
			if id > s.maxNumberFormat {
				s.maxNumberFormat = id
			}
		}
	case string(name) == "cellXfs":
		s.inCellXfs = true
	case s.inCellXfs && string(name) == "xf":
		if err := s.openCellXf(attributes); err != nil {
			return err
		}
	case s.inCellXfs && s.current != nil && (string(name) == "alignment" || string(name) == "protection"):
		element := append(make([]byte, 0, 64), '<')
		element = append(element, name...)
		for position := 0; position < attributes.count; position++ {
			element = append(element, ' ')
			element = append(element, attributes.names[position]...)
			element = append(element, '=', '"')
			element = appendEscapedAttribute(element, attributes.values[position])
			element = append(element, '"')
		}
		element = append(element, '/', '>')
		s.current.children = append(s.current.children, element...)
		s.rawChars += utf16UnitsOfBytes(element)
	}
	if s.rawChars > maxRawXfChars {
		return readError(CodeLimit, fmt.Sprintf("The cell styles of the area row have more than %d characters", maxRawXfChars))
	}
	return nil
}

func (s *stylesScan) openCellXf(attributes *xmlAttributes) error {
	index := s.cellXfCount
	s.cellXfCount++
	if s.cellXfCount > maxTemplateCellXfs {
		return readError(CodeLimit, fmt.Sprintf("The workbook has more than %d cell styles", maxTemplateCellXfs))
	}
	id, valid := attributeInt(attributes, "numFmtId")
	if !valid {
		if _, present := attributes.get("numFmtId"); !present {
			id, valid = 0, true
		}
	}
	isDate := false
	if valid {
		custom, isCustom := s.customFormats[id]
		isDate = custom
		if !isCustom {
			isDate = isBuiltinDateFormat(id)
		}
	}
	if err := s.dates.add(isDate); err != nil {
		return err
	}
	if _, wanted := s.wanted[index]; !wanted {
		s.current = nil
		return nil
	}
	current := &rawXf{attributes: make([]rawXfAttribute, 0, attributes.count)}
	for position := 0; position < attributes.count; position++ {
		current.attributes = append(current.attributes, rawXfAttribute{name: string(attributes.names[position]), value: string(attributes.values[position])})
	}
	s.current = current
	s.rawChars += 64
	s.rawXf[index] = current
	return nil
}

func (s *stylesScan) close(name []byte) error {
	s.closeFont(name)
	switch string(name) {
	case "numFmts":
		s.inFormats = false
	case "cellXfs":
		s.inCellXfs = false
	}
	return nil
}

func tableRowCount(attributes *xmlAttributes, name string, fallback int) (int, bool) {
	value, found := attributes.get(name)
	if !found {
		return fallback, false
	}
	number, valid := jsToNumber(value)
	if !valid || number != math.Floor(number) || number < 0 || number > maxSheetRows {
		return fallback, true
	}
	return int(number), false
}

type tableScan struct {
	elementsOnly
	name           string
	displayName    string
	ref            string
	headerRowCount int
	totalsRowCount int
	badRowCounts   bool
	tableType      string
	columns        []string
}

func newTableScan() *tableScan {
	return &tableScan{headerRowCount: 1}
}

func (s *tableScan) open(name []byte, attributes *xmlAttributes) error {
	switch string(name) {
	case "table":
		value, _ := attributes.get("name")
		s.name = decodeEscapes(string(value))
		s.displayName = s.name
		if display, found := attributes.get("displayName"); found {
			s.displayName = decodeEscapes(string(display))
		}
		ref, _ := attributes.get("ref")
		s.ref = string(ref)
		var headerBad, totalsBad bool
		s.headerRowCount, headerBad = tableRowCount(attributes, "headerRowCount", 1)
		s.totalsRowCount, totalsBad = tableRowCount(attributes, "totalsRowCount", 0)
		s.badRowCounts = headerBad || totalsBad
		kind, _ := attributes.get("tableType")
		s.tableType = string(kind)
	case "tableColumn":
		if len(s.columns) >= maxTableColumns {
			return readError(CodeLimit, fmt.Sprintf("A table has more than %d columns", maxTableColumns))
		}
		value, _ := attributes.get("name")
		s.columns = append(s.columns, decodeEscapes(string(value)))
	}
	return nil
}

type formulaMover interface {
	move(text string, owner int, where string) (string, error)
}

type formulaTextScan struct {
	names     map[string]struct{}
	mover     formulaMover
	owner     int
	where     string
	sheetKeys []string
	isChart   bool
	affected  bool
	mentions  bool
	buffer    []byte
	units     int
	active    bool
	reading   bool
}

func (s *formulaTextScan) wantsText() bool {
	return s.reading
}

func (s *formulaTextScan) open(name []byte, _ *xmlAttributes) error {
	if _, wanted := s.names[string(name)]; !wanted {
		return nil
	}
	s.active = true
	s.buffer = s.buffer[:0]
	s.units = 0
	s.reading = true
	return nil
}

func (s *formulaTextScan) text(text []byte) error {
	s.units += utf16UnitsOfBytes(text)
	if s.units > maxXMLTokenBytes {
		return readError(CodeLimit, "A formula text is too long")
	}
	s.buffer = append(s.buffer, text...)
	return nil
}

func (s *formulaTextScan) close(name []byte) error {
	if _, wanted := s.names[string(name)]; !s.active || !wanted {
		return nil
	}
	s.active = false
	s.reading = false
	text := string(s.buffer)
	units := s.units
	s.buffer = s.buffer[:0]
	s.units = 0
	if s.isChart {
		escaped := escapeForms(text)
		units += len(escaped) - len(text)
		text = escaped
	}
	if units > maxNameFormulaChars {
		return readError(CodeLimit, fmt.Sprintf("A formula in %s is longer than %d characters", s.where, maxNameFormulaChars))
	}
	if len(text) == 0 {
		return nil
	}
	if strings.IndexByte(text, '!') < 0 && s.owner < 0 {
		return nil
	}
	if !s.mentions && mentionsSheet(text, s.sheetKeys) {
		s.mentions = true
	}
	if s.mover == nil {
		return nil
	}
	moved, err := s.mover.move(text, s.owner, "part "+s.where)
	if err != nil {
		return err
	}
	if moved != text {
		s.affected = true
	}
	return nil
}

func mentionsSheet(text string, sheetKeys []string) bool {
	if strings.IndexByte(text, '!') < 0 {
		return false
	}
	folded := foldSheetName(text)
	for _, key := range sheetKeys {
		if strings.Contains(folded, key) {
			return true
		}
	}
	return false
}

func sheetMentionKeys(names []string) []string {
	keys := make([]string, 0, len(names))
	for _, name := range names {
		keys = append(keys, foldSheetName(name))
		if strings.IndexByte(name, '\'') >= 0 {
			keys = append(keys, foldSheetName(strings.ReplaceAll(name, "'", "''")))
		}
	}
	return keys
}

type hiddenNameScan struct {
	elementsOnly
	largest int64
}

func (s *hiddenNameScan) open(name []byte, attributes *xmlAttributes) error {
	if string(name) != "definedName" {
		return nil
	}
	value, _ := attributes.get("name")
	s.observe(string(value))
	return nil
}

func lowerASCIIByte(code byte) byte {
	if code >= 'A' && code <= 'Z' {
		return code + 32
	}
	return code
}

func (s *hiddenNameScan) observe(name string) {
	if len(name) <= len(fillNamePrefix) || len(name) > len(fillNamePrefix)+maxFillNameDigits {
		return
	}
	for index := 0; index < len(fillNamePrefix); index++ {
		if lowerASCIIByte(name[index]) != fillNamePrefix[index] {
			return
		}
	}
	var number int64
	for index := len(fillNamePrefix); index < len(name); index++ {
		if name[index] < '0' || name[index] > '9' {
			return
		}
		number = number*10 + int64(name[index]-'0')
	}
	if number > s.largest {
		s.largest = number
	}
}

type attributeScan struct {
	elementsOnly
	element   string
	attribute string
	onValue   func(value string) error
}

func (s *attributeScan) open(name []byte, attributes *xmlAttributes) error {
	if string(name) != s.element {
		return nil
	}
	value, found := attributes.get(s.attribute)
	if !found {
		return nil
	}
	return s.onValue(string(value))
}

func refuseCommentsBelow(part, reference string, areaRow int, sheetName string) error {
	_, row, ok := parseCellPosition(reference)
	if !ok || row < areaRow {
		return nil
	}
	return templateError(TemplateUnsupportedFeature, fmt.Sprintf(
		"The sheet \"%s\" has a comment in %s, at or below the area row %d (%s). The library cannot move comments. Fix: remove the comment, or move it above the area.",
		sheetName, reference, areaRow, part))
}
