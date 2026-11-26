package template

import (
	"encoding/json"
	"reflect"
	"testing"
)

// tokenText describes a token as its text and role, for readable tables.
type tokenText struct {
	text  string
	isKey bool
}

func scanTexts(t *testing.T, src string) []tokenText {
	t.Helper()
	if !json.Valid([]byte(src)) {
		t.Fatalf("test input is not valid JSON: %s", src)
	}
	var out []tokenText
	for _, tok := range scanJSON([]byte(src)) {
		out = append(out, tokenText{src[tok.start:tok.end], tok.isKey})
	}
	return out
}

// covers: AC-010, AC-011
func TestScanJSON_ValidDocuments_StringTokensAndRoles(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []tokenText
	}{
		{"scalar string", `"x"`, []tokenText{{`"x"`, false}}},
		{"no strings", `[1, true, null, -2.5e3]`, nil},
		{"member name holds placeholder", `{"{{path.id}}": 1}`, []tokenText{{`"{{path.id}}"`, true}}},
		{"nested", `{"items": ["{{path.id}}", {"n": "{{query.n}}"}]}`, []tokenText{
			{`"items"`, true}, {`"{{path.id}}"`, false}, {`"n"`, true}, {`"{{query.n}}"`, false},
		}},
		{"escapes", `{"a\"b": "c\\", "d": "\u0022}\\\""}`, []tokenText{
			{`"a\"b"`, true}, {`"c\\"`, false}, {`"d"`, true}, {`"\u0022}\\\""`, false},
		}},
		{"whitespace", " {\n\t\"k\" :\r\n \"v\" ,\"k2\":[ \"x\" , \"y\" ] } ", []tokenText{
			{`"k"`, true}, {`"v"`, false}, {`"k2"`, true}, {`"x"`, false}, {`"y"`, false},
		}},
		{"array of objects", `[{"a":"1"},{"b":"2"}]`, []tokenText{
			{`"a"`, true}, {`"1"`, false}, {`"b"`, true}, {`"2"`, false},
		}},
		{"object after array value", `{"a":["x"],"b":"y"}`, []tokenText{
			{`"a"`, true}, {`"x"`, false}, {`"b"`, true}, {`"y"`, false},
		}},
		{"empty containers", `{"a":{},"b":[],"c":""}`, []tokenText{
			{`"a"`, true}, {`"b"`, true}, {`"c"`, true}, {`""`, false},
		}},
		{"braces inside strings", `{"{": "}", "[": "]"}`, []tokenText{
			{`"{"`, true}, {`"}"`, false}, {`"["`, true}, {`"]"`, false},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := scanTexts(t, tt.src); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("scanJSON(%s) =\n%v\nwant\n%v", tt.src, got, tt.want)
			}
		})
	}
}
