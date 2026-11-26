package template

import "testing"

// covers: NFR-003
func FuzzAppendJSONString(f *testing.F) {
	for _, seed := range []string{
		"", "plain", `a"b\c`, "a\"b\\c\n", "\x00\x01\x1f\x7f", "\r\n\t",
		"\xff", "\xc3\x28", "\xe2\x82", "\u2028\u2029", "ñ€𝄞", "{{path.id}}",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		assertRoundTrip(t, value)
	})
}
