package xlsx

import (
	"math"
	"strings"
	"testing"
	"time"
)

func quotedByRule(text, delimiter string) string {
	if text == "" || text[0] != ' ' && text[len(text)-1] != ' ' && !strings.ContainsAny(text, "\"\r\n") && !strings.Contains(text, delimiter) {
		return text
	}
	return `"` + strings.ReplaceAll(text, `"`, `""`) + `"`
}

func TestCSVFieldQuotesForEachDelimiter(t *testing.T) {
	numbers := []float64{0, math.Copysign(0, -1), 7, -1234567890, 1.5, -0.25, 1e21, 1.5e-7, -2.5e300, 1 << 53, math.MaxFloat64, math.NaN(), math.Inf(1), math.Inf(-1)}
	texts := []string{"", " a", "a ", "a\"b", "a\rb", "a\nb", "plain", "\xe2x", "a\xe2\x82", "a€b", "a€", "ab|c;d,e\tf"}
	delimiters := []string{"€", "→", "é"}
	for character := 0; character < 128; character++ {
		if character != '"' && character != '\r' && character != '\n' {
			delimiters = append(delimiters, string(rune(character)))
		}
	}
	for _, delimiter := range delimiters {
		fields := newCSVFieldWriter(delimiter, "\n", false, time.UTC)
		for _, number := range numbers {
			want := "x" + quotedByRule(jsNumberText(number), delimiter)
			value := Number(number)
			if got := string(fields.appendField([]byte("x"), &value)); got != want {
				t.Errorf("delimiter %q, number %v: got %q, want %q", delimiter, number, got, want)
			}
		}
		for _, text := range texts {
			want := "x" + quotedByRule(text, delimiter)
			value := Text(text)
			if got := string(fields.appendField([]byte("x"), &value)); got != want {
				t.Errorf("delimiter %q, text %q: got %q, want %q", delimiter, text, got, want)
			}
		}
	}
}
