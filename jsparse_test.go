package xlsx

import (
	"strings"
	"testing"
)

func TestJSSpaceMatchesTheJavaScriptWhitespaceSet(t *testing.T) {
	javaScriptSpace := map[rune]bool{
		0x09: true, 0x0a: true, 0x0b: true, 0x0c: true, 0x0d: true, 0x20: true, 0xa0: true, 0x1680: true,
		0x2000: true, 0x2001: true, 0x2002: true, 0x2003: true, 0x2004: true, 0x2005: true, 0x2006: true,
		0x2007: true, 0x2008: true, 0x2009: true, 0x200a: true, 0x2028: true, 0x2029: true, 0x202f: true,
		0x205f: true, 0x3000: true, 0xfeff: true,
	}
	for code := rune(0); code <= 0x10ffff; code++ {
		if isJSSpace(code) != javaScriptSpace[code] {
			t.Errorf("U+%04X: isJSSpace is %v, JavaScript is %v", code, isJSSpace(code), javaScriptSpace[code])
		}
	}
}

func TestJSTrimKeepsTheNextLineCharacterAndTrimsTheRest(t *testing.T) {
	if got := jsTrim("\u0085x\u0085"); got != "\u0085x\u0085" {
		t.Errorf("got %q", got)
	}
	if got := jsTrim("\ufeff\u00a0\u3000 x \u2028\u2029"); got != "x" {
		t.Errorf("got %q", got)
	}
	if got := jsTrimStart("\u0085 x "); got != "\u0085 x " {
		t.Errorf("got %q", got)
	}
	if got := strings.FieldsFunc("a\u0085b c", isJSSpace); len(got) != 2 {
		t.Errorf("got %q", got)
	}
}
