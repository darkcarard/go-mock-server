package template

import (
	"encoding/json"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestAppendJSONString_SpecialCharacters_Escaped(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain", "user-7", `user-7`},
		{"empty", "", ``},
		{"quote and backslash", `a"b\c`, `a\"b\\c`},
		{"short escapes", "a\nb\rc\td", `a\nb\rc\td`},
		{"other controls", "\x00\x01\x1f", `\u0000\u0001\u001f`},
		{"html stays", `<b>"x"</b>&`, `<b>\"x\"</b>&`},
		{"line separators", "a\u2028b\u2029c", `a\u2028b\u2029c`},
		{"multibyte stays", "ñandú €", "ñandú €"},
		{"invalid byte", "a\xffb", `a\ufffdb`},
		{"each invalid byte", "\xc3\x28", `\ufffd(`},
		{"truncated rune", "x\xe2\x82", `x\ufffd\ufffd`},
		{"DEL stays", "\x7f", "\x7f"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(appendJSONString([]byte("p:"), tt.in)); got != "p:"+tt.want {
				t.Fatalf("appendJSONString(%q) = %q, want %q", tt.in, got, "p:"+tt.want)
			}
		})
	}
}

// covers: AC-008
func TestAppendJSONString_QuoteBackslashNewline_DecodesToSameValue(t *testing.T) {
	value := "a\"b\\c\n"
	assertRoundTrip(t, value)
}

// covers: NFR-003
func TestAppendJSONString_10000RandomValues_AlwaysValidJSON(t *testing.T) {
	rng := rand.New(rand.NewPCG(2026, 11))
	alphabet := []string{"a", "Z", "0", " ", "\"", "\\", "/", "\n", "\r", "\t", "\x00", "\x1f", "\x7f",
		"\x80", "\xff", "\xc3", "\xe2\x82", "ñ", "€", "\u2028", "\u2029", "𝄞", "{{", "}}", "<", "&"}
	for i := range 10000 {
		var b strings.Builder
		for range rng.IntN(40) {
			if rng.IntN(4) == 0 {
				b.WriteByte(byte(rng.IntN(256)))
			} else {
				b.WriteString(alphabet[rng.IntN(len(alphabet))])
			}
		}
		if !assertRoundTrip(t, b.String()) {
			t.Fatalf("value #%d failed", i)
		}
	}
}

// assertRoundTrip checks that value, escaped and quoted, is valid JSON that
// decodes to value with each invalid UTF-8 byte replaced by U+FFFD.
func assertRoundTrip(t *testing.T, value string) bool {
	t.Helper()
	doc := `{"q":"` + string(appendJSONString(nil, value)) + `"}`
	if !json.Valid([]byte(doc)) {
		t.Errorf("invalid JSON %q for value %q", doc, value)
		return false
	}
	var got struct{ Q string }
	if err := json.Unmarshal([]byte(doc), &got); err != nil {
		t.Errorf("Unmarshal(%q) error = %v", doc, err)
		return false
	}
	if want := replaceInvalidBytes(value); got.Q != want {
		t.Errorf("decoded %q, want %q", got.Q, want)
		return false
	}
	return true
}

func replaceInvalidBytes(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		b.WriteRune(r) // RuneError for an invalid byte, with size 1
		i += size
	}
	return b.String()
}
