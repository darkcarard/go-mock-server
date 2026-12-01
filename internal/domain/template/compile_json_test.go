package template

import (
	"reflect"
	"strings"
	"testing"
)

// sketch shows a compiled template as its literals with each placeholder
// written as <source.name|filter@context>, so tests can check the exact
// compiled shape before rendering exists.
func sketch(t *Template) string {
	ctxNames := map[emitContext]string{ctxText: "text", ctxJSONString: "str", ctxJSONValue: "val", ctxHeader: "hdr"}
	var b strings.Builder
	for _, p := range t.parts {
		if p.ph == nil {
			b.WriteString(p.literal)
			continue
		}
		b.WriteString("<" + p.ph.source.String() + "." + p.ph.name)
		if p.ph.filter != FilterNone {
			b.WriteString("|" + p.ph.filter.String())
		}
		b.WriteString("@" + ctxNames[p.ph.ctx] + ">")
	}
	return b.String()
}

func TestCompileJSON_Placeholders_CompiledShape(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want string
	}{
		// covers: AC-001
		{"spaces", `{"id": "{{ path.id }}"}`, `{"id": "<path.id@str>"}`},
		{"filter without spaces", `{"id":"{{path.id|int}}"}`, `{"id":<path.id|int@val>}`},
		// covers: AC-007
		{"prefix", `{"ref": "user-{{path.id}}"}`, `{"ref": "user-<path.id@str>"}`},
		// covers: AC-012
		{"int", `{"id": "{{path.id | int}}"}`, `{"id": <path.id|int@val>}`},
		{"float and bool", `{"p":"{{query.p | float}}","ok":"{{query.ok | bool}}"}`,
			`{"p":<query.p|float@val>,"ok":<query.ok|bool@val>}`},
		// covers: AC-011
		{"nested", `{"items": ["{{path.id}}", {"n": "{{query.n}}"}]}`,
			`{"items": ["<path.id@str>", {"n": "<query.n@str>"}]}`},
		{"top-level string", `"{{header.X-Id}}"`, `"<header.X-Id@str>"`},
		{"top-level typed", `"{{path.id|int}}"`, `<path.id|int@val>`},
		{"literal run re-encoded", `{"a": "x\"y\u0041 {{path.id}}\n"}`, `{"a": "x\"yA <path.id@str>\n"}`},
		{"unicode escape opener", `{"a": "\u007b\u007bpath.id}}"}`, `{"a": "<path.id@str>"}`},
		{"other strings untouched", `{"k\u0041":  "v\u00e9", "n": 1.50e1, "s": "{{path.id}}"}`,
			`{"k\u0041":  "v\u00e9", "n": 1.50e1, "s": "<path.id@str>"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tpl, problems := CompileJSON([]byte(tt.src), []string{"id"}, true)
			if problems != nil {
				t.Fatalf("CompileJSON(%s) problems = %v", tt.src, problems)
			}
			if got := sketch(tpl); got != tt.want {
				t.Fatalf("CompileJSON(%s) =\n%s\nwant\n%s", tt.src, got, tt.want)
			}
		})
	}
}

// covers: AC-011
func TestCompileJSON_Nested_TwoPlaceholders(t *testing.T) {
	tpl, problems := CompileJSON([]byte(`{"items": ["{{path.id}}", {"n": "{{query.n}}"}]}`), []string{"id"}, true)
	if problems != nil {
		t.Fatalf("problems = %v", problems)
	}
	if n := len(placeholdersOf(tpl)); n != 2 {
		t.Fatalf("placeholders = %d, want 2", n)
	}
}

// covers: AC-023
func TestCompileJSON_NoPlaceholders_StaticIsSourceBytes(t *testing.T) {
	src := "{ \"a\" : [1, 2.50, \"\\u00e9 {x}\"],\n  \"b\": null }"
	tpl, problems := CompileJSON([]byte(src), []string{}, true)
	if problems != nil || !tpl.isStatic || tpl.static != src {
		t.Fatalf("CompileJSON() = %+v, %v", tpl, problems)
	}
}

func TestCompileJSON_FaultyTemplates_Problems(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []Problem
	}{
		// covers: AC-010
		{"member name", `{"{{path.id}}": 1}`, []Problem{{"{{path.id}}", "placeholders are not allowed in member names"}}},
		{"member name with unclosed", `{"a{{x": 1}`, []Problem{{"{{x", "placeholders are not allowed in member names"}}},
		{"escaped opener in member name", `{"\u007b\u007bpath.id}}": 1}`, []Problem{{"{{path.id}}", "placeholders are not allowed in member names"}}},
		// covers: AC-015
		{"filter with prefix", `{"ref": "id-{{path.id | int}}"}`, []Problem{{"{{path.id | int}}", "a type filter must be the whole JSON string value"}}},
		{"two filtered", `{"a": "{{path.id|int}}{{path.id|int}}"}`, []Problem{
			{"{{path.id|int}}", "a type filter must be the whole JSON string value"},
			{"{{path.id|int}}", "a type filter must be the whole JSON string value"},
		}},
		{"source order within a string", `{"a": "{{cookie.x}} {{path.id|int}} {{path.user}}"}`, []Problem{
			{"{{cookie.x}}", `unknown source "cookie"`},
			{"{{path.id|int}}", "a type filter must be the whole JSON string value"},
			{"{{path.user}}", `unknown path parameter "user"`},
		}},
		{"filter with surrounding space", `{"a": " {{path.id|int}}"}`, []Problem{{"{{path.id|int}}", "a type filter must be the whole JSON string value"}}},
		// covers: AC-002, AC-027
		{"syntax", `{"a": "{{cookie.sid}}", "b": ["use {{ and }} freely"], "c": "{{path.id"}`, []Problem{
			{"{{cookie.sid}}", `unknown source "cookie"`},
			{"{{ and }}", `unknown source "and"`},
			{"{{path.id", "unclosed placeholder"},
		}},
		// covers: AC-006
		{"unknown path parameter", `{"a": "{{path.user}}"}`, []Problem{{"{{path.user}}", `unknown path parameter "user"`}}},
		{"invalid JSON", `{"a": `, []Problem{{"", "must be valid JSON"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tpl, problems := CompileJSON([]byte(tt.src), []string{"id"}, true)
			if tpl != nil {
				t.Fatalf("CompileJSON(%s) returned a template", tt.src)
			}
			if !reflect.DeepEqual(problems, tt.want) {
				t.Fatalf("CompileJSON(%s) problems =\n%v\nwant\n%v", tt.src, problems, tt.want)
			}
		})
	}
}

// A default inside a JSON string is read from the decoded string value, and
// a typed default keeps the whole-string rule.
//
// covers: AC-001, AC-012
func TestCompileJSON_Defaults_DecodedAndTyped(t *testing.T) {
	src := `{"a": "{{query.q | default:'a\"b\\c'}}", "p": "{{query.p | default:'1' | int}}"}`
	tpl, problems := CompileJSON([]byte(src), nil, true)
	if problems != nil {
		t.Fatalf("CompileJSON(%s) problems = %v", src, problems)
	}
	want := []placeholder{
		{source: SourceQuery, name: "q", lookup: "q", def: `a"b\c`, hasDefault: true, ctx: ctxJSONString},
		{source: SourceQuery, name: "p", lookup: "p", filter: FilterInt, def: "1", hasDefault: true, ctx: ctxJSONValue},
	}
	if got := placeholdersOf(tpl); !reflect.DeepEqual(got, want) {
		t.Fatalf("placeholders =\n%+v\nwant\n%+v", got, want)
	}

	faulty := []struct {
		src  string
		want []Problem
	}{
		{`{"p": "x{{query.p | default:'1' | int}}"}`, []Problem{{"{{query.p | default:'1' | int}}", "a type filter must be the whole JSON string value"}}},
		{`{"p": "{{query.p | default:'first' | int}}"}`, []Problem{{"{{query.p | default:'first' | int}}", "the default is not a valid int"}}},
		{`{"ok": "{{query.ok | default:'yes' | bool}}"}`, []Problem{{"{{query.ok | default:'yes' | bool}}", "the default is not a valid bool"}}},
		{`{"id": "{{path.id | default:'0'}}"}`, []Problem{{"{{path.id | default:'0'}}", "path placeholders cannot have a default"}}},
	}
	for _, tt := range faulty {
		if _, problems := CompileJSON([]byte(tt.src), []string{"id"}, true); !reflect.DeepEqual(problems, tt.want) {
			t.Errorf("CompileJSON(%s) problems = %v, want %v", tt.src, problems, tt.want)
		}
	}
}
