package xlsx

import (
	"fmt"
	"strings"
)

const (
	maxFormulaLength = 8192
	maxLinkLength    = 255
	maxListLength    = 255
	linkColor        = "0563C1"
)

var allowedLinkSchemes = map[string]bool{"http": true, "https": true, "mailto": true, "ftp": true, "file": true}

func formulaText(formula string) string {
	return strings.TrimPrefix(jsTrim(formula), "=")
}

func checkFormulaLength(formula string, rowNumber int) error {
	if utf16Length(formula) > maxFormulaLength {
		return fmt.Errorf("xlsx: the formula in row %d has more than %d characters. Excel cannot open it", rowNumber, maxFormulaLength)
	}
	return nil
}

var errorResults = map[string]bool{"#NULL!": true, "#DIV/0!": true, "#VALUE!": true, "#REF!": true, "#NAME?": true, "#NUM!": true, "#N/A": true, "#SPILL!": true, "#CALC!": true}

func isErrorResult(text string) bool {
	return errorResults[text]
}

func safeLink(link string) (string, bool) {
	target := jsTrim(link)
	if target == "" || target == "#" {
		return "", false
	}
	if target[0] == '#' {
		return target, true
	}
	if end := strings.IndexAny(target, ":/?#"); end >= 0 && target[end] == ':' {
		if !allowedLinkSchemes[strings.ToLower(target[:end])] {
			return "", false
		}
	}
	return target, true
}

func appendQuoted(dst []byte, text string) []byte {
	dst = append(dst, '"')
	for index := 0; index < len(text); index++ {
		if text[index] == '"' {
			dst = append(dst, '"')
		}
		dst = append(dst, text[index])
	}
	return append(dst, '"')
}

func linkFormula(target, text string, rowNumber int) (string, error) {
	if utf16Length(target) > maxLinkLength {
		return "", fmt.Errorf("xlsx: the link in row %d has more than %d characters. Excel cannot use it. Use a shorter link", rowNumber, maxLinkLength)
	}
	formula := append([]byte("HYPERLINK("), appendQuoted(nil, target)...)
	formula = append(formula, ',')
	formula = appendQuoted(formula, text)
	formula = append(formula, ')')
	result := string(formula)
	return result, checkFormulaLength(result, rowNumber)
}

func linkStyle(style Style) Style {
	if style.Color == "" {
		style.Color = linkColor
	}
	if style.Underline == UnderlineDefault {
		style.Underline = UnderlineOn
	}
	return style
}

func listFormula(items []string, rowNumber, columnNumber int) (string, error) {
	var joined strings.Builder
	for _, item := range items {
		if item == "" {
			continue
		}
		if strings.Contains(item, ",") {
			return "", fmt.Errorf("xlsx: a dropdown list item in row %d, column %d contains a comma. Use items without commas", rowNumber, columnNumber)
		}
		if joined.Len() > 0 {
			joined.WriteByte(',')
		}
		joined.WriteString(strings.ReplaceAll(item, `"`, `""`))
	}
	if joined.Len() == 0 {
		return "", nil
	}
	if utf16Length(joined.String()) > maxListLength {
		return "", fmt.Errorf("xlsx: the dropdown list in row %d, column %d has more than %d characters. Excel cannot open it. Use fewer or shorter items", rowNumber, columnNumber, maxListLength)
	}
	return `"` + joined.String() + `"`, nil
}
