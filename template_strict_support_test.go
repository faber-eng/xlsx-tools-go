package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

type xmlAttributeKey struct {
	space string
	local string
}

func strictXMLProblem(data []byte) error {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = true
	decoder.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
	depth := 0
	roots := 0
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		switch item := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				roots++
				if roots > 1 {
					return errors.New("more than one root element")
				}
			}
			depth++
			seen := make(map[xmlAttributeKey]struct{}, len(item.Attr))
			for _, attribute := range item.Attr {
				key := xmlAttributeKey{attribute.Name.Space, attribute.Name.Local}
				if _, twice := seen[key]; twice {
					return fmt.Errorf("the attribute %s is twice in one element", attribute.Name.Local)
				}
				seen[key] = struct{}{}
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(item)) > 0 {
				return errors.New("text is outside the root element")
			}
		}
	}
	if depth != 0 {
		return errors.New("elements are not closed")
	}
	if roots != 1 {
		return fmt.Errorf("the part has %d root elements", roots)
	}
	return nil
}

func isXMLPartName(name string) bool {
	return strings.HasSuffix(name, ".xml") || strings.HasSuffix(name, ".rels")
}

func tolerantZipEntries(data []byte) map[string][]byte {
	entries := map[string][]byte{}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return entries
	}
	for _, file := range reader.File {
		handle, err := file.Open()
		if err != nil {
			continue
		}
		content, err := io.ReadAll(handle)
		handle.Close()
		if err != nil {
			continue
		}
		entries[file.Name] = content
	}
	return entries
}

func isXMLCharacter(code rune) bool {
	return code == '\t' || code == '\n' || code == '\r' || code >= 0x20 && code <= 0xd7ff || code >= 0xe000 && code <= 0xfffd || code >= 0x10000 && code <= 0x10ffff
}

var validReferencePattern = regexp.MustCompile(`^&(amp|lt|gt|quot|apos|#[0-9]{1,7}|#x[0-9a-fA-F]{1,6});`)

func processingTarget(body []byte) string {
	end := bytes.IndexAny(body, " \t\r\n?")
	if end < 0 {
		return string(body)
	}
	return string(body[:end])
}

func validReference(text []byte) bool {
	match := validReferencePattern.Find(text)
	if match == nil {
		return false
	}
	body := string(match[2 : len(match)-1])
	if match[1] != '#' {
		return true
	}
	base := 10
	if strings.HasPrefix(body, "x") {
		base = 16
		body = body[1:]
	}
	value, err := strconv.ParseInt(body, base, 32)
	return err == nil && isXMLCharacter(rune(value))
}

func scrubCharacters(data []byte) []byte {
	clean := data
	scrubbed := make([]byte, 0, len(clean))
	inTag := false
	var quote byte
	for position := 0; position < len(clean); position++ {
		code := clean[position]
		if !inTag && code == '<' {
			skipped := false
			for _, pair := range [][2]string{{"<!--", "-->"}, {"<![CDATA[", "]]>"}, {"<?", "?>"}} {
				if bytes.HasPrefix(clean[position:], []byte(pair[0])) {
					end := bytes.Index(clean[position+len(pair[0]):], []byte(pair[1]))
					if end >= 0 {
						stop := position + len(pair[0]) + end + len(pair[1])
						switch {
						case pair[0] == "<?" && processingTarget(clean[position+2:stop]) == "xml" && position == 0:
							scrubbed = append(scrubbed, `<?xml version="1.0"?>`...)
						case pair[0] == "<?" && (processingTarget(clean[position+2:stop]) == "xml" || !isXMLName([]byte(processingTarget(clean[position+2:stop])))):
							scrubbed = append(scrubbed, "<?x?>"...)
						default:
							scrubbed = append(scrubbed, clean[position:stop]...)
						}
						position = stop - 1
						skipped = true
					}
					break
				}
			}
			if !skipped {
				inTag = true
				scrubbed = append(scrubbed, code)
			}
			continue
		}
		switch {
		case code == '&' && !validReference(clean[position:min(len(clean), position+12)]):
			scrubbed = append(scrubbed, "\u00e9"...)
		case inTag && quote != 0 && code == '<':
			scrubbed = append(scrubbed, "&lt;"...)
		case inTag && quote == 0 && (code == '"' || code == '\''):
			quote = code
			scrubbed = append(scrubbed, code)
		case inTag && quote == code:
			quote = 0
			scrubbed = append(scrubbed, code)
		case inTag && quote == 0 && code == '>':
			inTag = false
			scrubbed = append(scrubbed, code)
		default:
			scrubbed = append(scrubbed, code)
		}
	}
	return scrubbed
}

func outputCharacterProblem(content []byte) error {
	if !utf8.Valid(content) {
		return errors.New("the output part has bytes that are not UTF-8")
	}
	for position := 0; position < len(content); {
		code, size := utf8.DecodeRune(content[position:])
		if !isXMLCharacter(code) {
			return fmt.Errorf("the output part has the character U+%04X at byte %d, which XML does not allow", code, position)
		}
		position += size
	}
	return nil
}

func strictOutputProblem(source, output []byte) error {
	before := tolerantZipEntries(source)
	for name, content := range tolerantZipEntries(output) {
		if !isXMLPartName(name) {
			continue
		}
		if original, found := before[name]; found && bytes.Equal(original, content) {
			continue
		}
		if err := outputCharacterProblem(content); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if err := outputNameProblem(scrubCharacters(content)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if err := strictXMLProblem(scrubCharacters(content)); err != nil {
			return fmt.Errorf("%s is not well formed: %w", name, err)
		}
	}
	return nil
}

func assertPackageStrict(t testing.TB, output []byte) {
	t.Helper()
	entries := tolerantZipEntries(output)
	if len(entries) == 0 {
		t.Fatal("the output has no entries")
	}
	for name, content := range entries {
		if !isXMLPartName(name) {
			continue
		}
		if err := strictXMLProblem(content); err != nil {
			t.Fatalf("%s is not well formed: %v", name, err)
		}
	}
}

func TestStrictCheckerRefusesTheClasses(t *testing.T) {
	for _, text := range []string{"<a></a><b/>", "<a><b></c></a>", "<a/>text", "<a>", "", "<a r=\"1\" r=\"2\"/>", "<a/><b/>", "text<a/>", "<?xml version=\"1.0\"?>"} {
		if strictXMLProblem([]byte(text)) == nil {
			t.Errorf("%q must not pass", text)
		}
	}
	for _, text := range []string{"<?xml version=\"1.0\"?><a x=\"1\"><b/><!-- c --></a><!-- d -->", "\n<!-- s --><a xmlns:x=\"u\" r=\"1\" x:r=\"2\"/>\n<?note x?>\n"} {
		if err := strictXMLProblem([]byte(text)); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
}
