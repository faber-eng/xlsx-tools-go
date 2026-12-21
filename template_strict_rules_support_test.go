package xlsx

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const (
	oracleStart = `A-Za-z_\x{C0}-\x{D6}\x{D8}-\x{F6}\x{F8}-\x{2FF}\x{370}-\x{37D}\x{37F}-\x{1FFF}\x{200C}-\x{200D}\x{2070}-\x{218F}\x{2C00}-\x{2FEF}\x{3001}-\x{D7FF}\x{F900}-\x{FDCF}\x{FDF0}-\x{FFFD}\x{10000}-\x{EFFFF}`
	oracleChar  = oracleStart + `0-9.\-\x{B7}\x{300}-\x{36F}\x{203F}-\x{2040}`
	oracleNC    = `[` + oracleStart + `][` + oracleChar + `]*`
)

var (
	oracleName        = regexp.MustCompile(`^` + oracleNC + `(?::` + oracleNC + `)?$`)
	oracleTarget      = regexp.MustCompile(`^` + oracleNC + `$`)
	oracleDeclaration = regexp.MustCompile(`^<\?xml[ \t\r\n]+version[ \t\r\n]*=[ \t\r\n]*("1\.[0-9]+"|'1\.[0-9]+')([ \t\r\n]+encoding[ \t\r\n]*=[ \t\r\n]*("[A-Za-z][A-Za-z0-9._-]*"|'[A-Za-z][A-Za-z0-9._-]*'))?([ \t\r\n]+standalone[ \t\r\n]*=[ \t\r\n]*("(yes|no)"|'(yes|no)'))?[ \t\r\n]*\?>$`)
	oracleStartTag    = regexp.MustCompile(`^([^ \t\r\n]*)((?:[ \t\r\n]+[^ \t\r\n=]+[ \t\r\n]*=[ \t\r\n]*(?:"[^"]*"|'[^']*'))*)[ \t\r\n]*$`)
	oracleAttribute   = regexp.MustCompile(`[ \t\r\n]+([^ \t\r\n=]+)[ \t\r\n]*=[ \t\r\n]*(?:"([^"]*)"|'([^']*)')`)
	oracleTargetOf    = regexp.MustCompile(`^<\?([^ \t\r\n?]*)`)
	oracleHexNumber   = regexp.MustCompile(`^#x([0-9a-fA-F]+)$`)
	oracleDecNumber   = regexp.MustCompile(`^#([0-9]+)$`)
)

func oracleDecode(text string) (string, bool) {
	var result strings.Builder
	for len(text) > 0 {
		ampersand := strings.IndexByte(text, '&')
		if ampersand < 0 {
			result.WriteString(text)
			break
		}
		result.WriteString(text[:ampersand])
		rest := text[ampersand+1:]
		end := strings.IndexAny(rest, ";&")
		if end < 0 || rest[end] != ';' {
			return "", false
		}
		body := rest[:end]
		text = rest[end+1:]
		switch body {
		case "amp":
			result.WriteByte('&')
		case "lt":
			result.WriteByte('<')
		case "gt":
			result.WriteByte('>')
		case "quot":
			result.WriteByte('"')
		case "apos":
			result.WriteByte('\'')
		default:
			base, digits := 10, ""
			if match := oracleHexNumber.FindStringSubmatch(body); match != nil {
				base, digits = 16, match[1]
			} else if match := oracleDecNumber.FindStringSubmatch(body); match != nil {
				digits = match[1]
			} else {
				return "", false
			}
			code, err := strconv.ParseInt(digits, base, 32)
			if err != nil || !isXMLChar(rune(code)) {
				return "", false
			}
			result.WriteRune(rune(code))
		}
	}
	return result.String(), true
}

func oracleEndOfStartTag(text string, from int) int {
	var quote byte
	for index := from; index < len(text); index++ {
		character := text[index]
		switch {
		case quote != 0:
			if character == quote {
				quote = 0
			}
		case character == '"' || character == '\'':
			quote = character
		case character == '>':
			return index + 1
		}
	}
	return -1
}

type oracleScope map[string]string

func strictRulesProblem(data []byte) error {
	text := strings.TrimPrefix(string(data), "\ufeff")
	var stack []string
	var scopes []oracleScope
	roots := 0
	position := 0
	for position < len(text) {
		open := strings.IndexByte(text[position:], '<')
		content := text[position:]
		if open >= 0 {
			open += position
			content = text[position:open]
		}
		if len(stack) == 0 && strings.TrimSpace(content) != "" {
			return fmt.Errorf("text outside the root")
		}
		if strings.Contains(content, "]]>") {
			return fmt.Errorf("text has ]]>")
		}
		if _, ok := oracleDecode(content); !ok {
			return fmt.Errorf("text has a reference that is not valid")
		}
		if open < 0 {
			break
		}
		switch {
		case strings.HasPrefix(text[open:], "<!--"):
			end := strings.Index(text[open+4:], "-->")
			if end < 0 {
				return fmt.Errorf("comment not closed")
			}
			comment := text[open+4 : open+4+end]
			if strings.Contains(comment, "--") || strings.HasSuffix(comment, "-") {
				return fmt.Errorf("comment has two hyphens together")
			}
			position = open + 4 + end + 3
		case strings.HasPrefix(text[open:], "<![CDATA["):
			if len(stack) == 0 {
				return fmt.Errorf("CDATA outside the root")
			}
			end := strings.Index(text[open:], "]]>")
			if end < 0 {
				return fmt.Errorf("CDATA not closed")
			}
			position = open + end + 3
		case strings.HasPrefix(text[open:], "<?"):
			end := strings.Index(text[open:], "?>")
			if end < 0 {
				return fmt.Errorf("processing instruction not closed")
			}
			instruction := text[open : open+end+2]
			target := ""
			if match := oracleTargetOf.FindStringSubmatch(instruction); match != nil {
				target = match[1]
			}
			if !oracleTarget.MatchString(target) {
				return fmt.Errorf("processing instruction target %s is not valid", target)
			}
			if strings.EqualFold(target, "xml") {
				if target != "xml" || open != 0 {
					return fmt.Errorf("XML declaration not at the start")
				}
				declaration := oracleDeclaration.FindStringSubmatch(instruction)
				if declaration == nil {
					return fmt.Errorf("XML declaration not valid")
				}
				if declaration[3] != "" && !strings.EqualFold(declaration[3][1:len(declaration[3])-1], "utf-8") {
					return fmt.Errorf("XML declaration names an encoding that is not UTF-8")
				}
			}
			position = open + end + 2
		case strings.HasPrefix(text[open:], "</"):
			end := strings.IndexByte(text[open:], '>')
			if end < 0 {
				return fmt.Errorf("end tag not closed")
			}
			name := strings.TrimSpace(text[open+2 : open+end])
			if len(stack) == 0 || stack[len(stack)-1] != name {
				return fmt.Errorf("end tag </%s> does not name the open element", name)
			}
			stack = stack[:len(stack)-1]
			scopes = scopes[:len(scopes)-1]
			position = open + end + 1
		default:
			end := oracleEndOfStartTag(text, open+1)
			if end < 0 {
				return fmt.Errorf("start tag not closed")
			}
			problem, selfClosing, name := oracleStartTagProblem(text[open+1:end-1], &scopes)
			if problem != nil {
				return problem
			}
			if len(stack) == 0 {
				roots++
				if roots > 1 {
					return fmt.Errorf("more than one root")
				}
			}
			if !selfClosing {
				stack = append(stack, name)
			} else {
				scopes = scopes[:len(scopes)-1]
			}
			position = end
		}
	}
	if len(stack) > 0 {
		return fmt.Errorf("elements not closed")
	}
	if roots != 1 {
		return fmt.Errorf("no root")
	}
	return nil
}

func oracleStartTagProblem(inner string, scopes *[]oracleScope) (error, bool, string) {
	selfClosing := strings.HasSuffix(inner, "/")
	body := strings.TrimSuffix(inner, "/")
	match := oracleStartTag.FindStringSubmatch(body)
	if match == nil {
		return fmt.Errorf("start tag <%s> is not valid", body), selfClosing, ""
	}
	name := match[1]
	if !oracleName.MatchString(name) {
		return fmt.Errorf("element name %s is not valid", name), selfClosing, name
	}
	var used []string
	seen := map[string]bool{}
	declared := oracleScope{}
	for _, attribute := range oracleAttribute.FindAllStringSubmatch(match[2], -1) {
		attributeName := attribute[1]
		raw := attribute[2] + attribute[3]
		if !oracleName.MatchString(attributeName) {
			return fmt.Errorf("attribute name %s is not valid", attributeName), selfClosing, name
		}
		if seen[attributeName] {
			return fmt.Errorf("attribute %s is twice in one element", attributeName), selfClosing, name
		}
		seen[attributeName] = true
		if strings.Contains(raw, "<") {
			return fmt.Errorf("attribute %s has <", attributeName), selfClosing, name
		}
		value, ok := oracleDecode(raw)
		if !ok {
			return fmt.Errorf("attribute %s has a reference that is not valid", attributeName), selfClosing, name
		}
		if attributeName == "xmlns" || strings.HasPrefix(attributeName, "xmlns:") {
			prefix := strings.TrimPrefix(strings.TrimPrefix(attributeName, "xmlns"), ":")
			if !validDeclaration(prefix, value) {
				return fmt.Errorf("namespace declaration %s is not valid", attributeName), selfClosing, name
			}
			declared[prefix] = value
		} else {
			used = append(used, attributeName)
		}
	}
	uriOf := func(prefix string) (string, bool) {
		if prefix == "xml" {
			return xmlNamespace, true
		}
		if uri, found := declared[prefix]; found {
			return uri, true
		}
		for index := len(*scopes) - 1; index >= 0; index-- {
			if uri, found := (*scopes)[index][prefix]; found {
				return uri, true
			}
		}
		return "", false
	}
	expanded := map[string]bool{}
	for index, candidate := range append([]string{name}, used...) {
		colon := strings.IndexByte(candidate, ':')
		if colon < 0 {
			continue
		}
		uri, found := uriOf(candidate[:colon])
		if !found || uri == "" {
			return fmt.Errorf("the prefix of %s is not bound", candidate), selfClosing, name
		}
		if index == 0 {
			continue
		}
		key := uri + " " + candidate[colon+1:]
		if expanded[key] {
			return fmt.Errorf("attribute %s has the same expanded name as another attribute", candidate), selfClosing, name
		}
		expanded[key] = true
	}
	*scopes = append(*scopes, declared)
	return nil, selfClosing, name
}

func TestStrictRulesOracleRefusesTheClasses(t *testing.T) {
	for _, text := range []string{"<a>&#1;</a>", "<a x=\"<\"/>", "<a>]]></a>", "<!-- a -- b --><a/>", "<a/><?XML version=\"1.0\"?>", "<a xmlns:p=\"\"/>", "<a x=\"1\" x=\"2\"/>", "<a x=\"1\"y=\"2\"/>", "<a\u00d7/>", " <?xml version=\"1.0\"?><a/>"} {
		if strictRulesProblem([]byte(text)) == nil {
			t.Errorf("%q must not pass", text)
		}
	}
	for _, text := range []string{"\ufeff<?xml version='1.1' encoding='utf-8'?><a xmlns:p=\"u\" p:x=\"&#x41;\">&amp;</a>", "<a xmlns=\"\"/>"} {
		if err := strictRulesProblem([]byte(text)); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
}
