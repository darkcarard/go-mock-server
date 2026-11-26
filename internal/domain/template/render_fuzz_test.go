package template

import (
	"encoding/json"
	"testing"
)

// FuzzRenderJSON checks that a rendered JSON body is valid JSON for any
// request value, and that each string decodes to the inserted value (with
// invalid UTF-8 bytes replaced by U+FFFD) around the literal text.
//
// covers: NFR-003, AC-008
func FuzzRenderJSON(f *testing.F) {
	for _, seed := range []string{
		"", "plain", `a"b\c`, "a\"b\\c\n", "\x00\x01\x1f\x7f", "\r\n\t",
		"\xff", "\xc3\x28", "\xe2\x82", "\u2028\u2029", "ñ€𝄞", "{{path.id}}", "}}", `\u0022`,
	} {
		f.Add(seed)
	}
	tpl, problems := CompileJSON([]byte(`{"a": "<{{query.q}}>", "b": ["{{query.q}}", "{{header.X-V}}"], "n": 1}`), nil, true)
	if problems != nil {
		f.Fatalf("problems = %v", problems)
	}
	f.Fuzz(func(t *testing.T, value string) {
		out, err := tpl.AppendRender(nil, fakeValues{
			query:  map[string]string{"q": value},
			header: map[string]string{"x-v": value},
		}, 1<<20)
		if err != nil {
			t.Fatalf("AppendRender() error = %v", err)
		}
		if got, want := escapedJSONLen(value), len(appendJSONString(nil, value)); got != want {
			t.Fatalf("escapedJSONLen(%q) = %d, want %d", value, got, want)
		}
		if !json.Valid(out) {
			t.Fatalf("invalid JSON for value %q: %s", value, out)
		}
		var doc struct {
			A string
			B []string
			N int
		}
		if err := json.Unmarshal(out, &doc); err != nil {
			t.Fatalf("Unmarshal(%s) error = %v", out, err)
		}
		want := replaceInvalidBytes(value)
		if doc.A != "<"+want+">" || len(doc.B) != 2 || doc.B[0] != want || doc.B[1] != want || doc.N != 1 {
			t.Fatalf("decoded %+v for value %q", doc, value)
		}
	})
}
