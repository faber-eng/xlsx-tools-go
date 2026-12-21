package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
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

func structureProblem(content []byte) error {
	err := strictXMLProblem(withPlainDeclaration(content))
	if err != nil && strings.Contains(err.Error(), "invalid XML name") {
		return nil
	}
	return err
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

func withPlainDeclaration(data []byte) []byte {
	body := bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if !bytes.HasPrefix(body, []byte("<?xml ")) {
		return data
	}
	end := bytes.Index(body, []byte("?>"))
	if end < 0 {
		return data
	}
	return append([]byte(`<?xml version="1.0"?>`), body[end+2:]...)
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
		if err := strictRulesProblem(content); err != nil {
			return fmt.Errorf("%s breaks a rule of the strict scan: %w", name, err)
		}
		if err := outputNameProblem(content); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if err := structureProblem(content); err != nil {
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
		if err := strictRulesProblem(content); err != nil {
			t.Fatalf("%s breaks a rule of the strict scan: %v", name, err)
		}
		if err := structureProblem(content); err != nil {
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
