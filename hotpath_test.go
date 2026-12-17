package xlsx

import (
	"math"
	"math/rand"
	"strconv"
	"testing"
	"unicode/utf8"
)

func referenceEscapeXML(text string) string {
	var out []byte
	for index := 0; index < len(text); {
		character := text[index]
		if character < utf8.RuneSelf {
			out = appendEscapedASCII(out, character)
			index++
			continue
		}
		r, size := utf8.DecodeRuneInString(text[index:])
		if isXMLRune(r, size) {
			out = append(out, text[index:index+size]...)
		}
		index += size
	}
	return string(out)
}

func referenceUTF16Length(text string) int {
	length := 0
	for _, r := range text {
		if r > 0xFFFF {
			length += 2
			continue
		}
		length++
	}
	return length
}

func randomText(random *rand.Rand) string {
	pieces := []string{"a", "Z", "7", " ", "&", "<", ">", `"`, "'", "\t", "\n", "\r", "\x00", "\x1f", "\x7f", "\xff", "\xc3", "é", "ж", "漢", "￾", "￿", "\U0001F600", "\xed\xa0\x80"}
	count := random.Intn(24)
	text := ""
	for range count {
		text += pieces[random.Intn(len(pieces))]
	}
	return text
}

func TestEscapeAndLengthMatchReference(t *testing.T) {
	random := rand.New(rand.NewSource(7))
	for range 20000 {
		text := randomText(random)
		if got, want := string(appendEscapedXML([]byte("x"), text)), "x"+referenceEscapeXML(text); got != want {
			t.Fatalf("escape %q: got %q, want %q", text, got, want)
		}
		if got, want := utf16Length(text), referenceUTF16Length(text); got != want {
			t.Fatalf("utf16Length %q: got %d, want %d", text, got, want)
		}
		for _, limit := range []int{0, 1, 2, 5, 11, 1000} {
			whole := text
			units := 0
			cut := len(text)
			for index, r := range text {
				width := 1
				if r > 0xFFFF {
					width = 2
				}
				if units+width > limit {
					cut = index
					break
				}
				units += width
			}
			if got := truncateUTF16(whole, limit); got != whole[:cut] {
				t.Fatalf("truncate %q at %d: got %q, want %q", whole, limit, got, whole[:cut])
			}
		}
	}
}

func TestAppendJSNumberIntegersMatchFloatFormat(t *testing.T) {
	random := rand.New(rand.NewSource(11))
	values := []float64{0, 1, -1, 999999999999999, -999999999999999, 1e15, 1e15 - 1, 1e15 + 2, 1 << 53, 1e21, 123456789012345678}
	for range 100000 {
		switch random.Intn(3) {
		case 0:
			values = append(values, float64(random.Int63n(2000000000000000)-1000000000000000))
		case 1:
			values = append(values, math.Trunc(random.NormFloat64()*1e9))
		default:
			values = append(values, random.NormFloat64()*1e6)
		}
	}
	for _, value := range values {
		got := string(appendJSNumber(nil, value))
		if math.Abs(value) < 1e21 && math.Abs(value) >= 1e-6 {
			if want := strconv.FormatFloat(value, 'f', -1, 64); got != want {
				t.Fatalf("%v: got %s, want %s", value, got, want)
			}
		}
	}
}
