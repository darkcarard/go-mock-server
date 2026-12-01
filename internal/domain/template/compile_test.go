package template

import (
	"reflect"
	"strings"
	"testing"
)

// placeholdersOf returns the placeholders of t in order.
func placeholdersOf(t *Template) []placeholder {
	var out []placeholder
	for _, p := range t.parts {
		if p.ph != nil {
			out = append(out, *p.ph)
		}
	}
	return out
}

// covers: AC-001
func TestCompileText_ValidPlaceholder_OnePathPlaceholder(t *testing.T) {
	for _, src := range []string{"id={{path.id}}", "id={{ path.id }}"} {
		t.Run(src, func(t *testing.T) {
			tpl, problems := CompileText(src, []string{"id"}, true)
			if problems != nil {
				t.Fatalf("CompileText(%q) problems = %v", src, problems)
			}
			want := []placeholder{{source: SourcePath, name: "id", lookup: "id", ctx: ctxText}}
			if got := placeholdersOf(tpl); !reflect.DeepEqual(got, want) {
				t.Fatalf("placeholders = %+v, want %+v", got, want)
			}
			if tpl.parts[0].literal != "id=" || tpl.literalSize != 3 || tpl.isStatic {
				t.Fatalf("template = %+v", tpl)
			}
		})
	}
}

func TestCompileText_SeveralSources_PartsInOrder(t *testing.T) {
	tpl, problems := CompileText("a{{path.id}}b{{query.q}}{{header.X-Id}}c", []string{"id"}, true)
	if problems != nil {
		t.Fatalf("problems = %v", problems)
	}
	var kinds []string
	for _, p := range tpl.parts {
		if p.ph == nil {
			kinds = append(kinds, "lit:"+p.literal)
		} else {
			kinds = append(kinds, p.ph.source.String()+":"+p.ph.lookup)
		}
	}
	want := []string{"lit:a", "path:id", "lit:b", "query:q", "header:x-id", "lit:c"}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("parts = %v, want %v", kinds, want)
	}
	if tpl.literalSize != 3 {
		t.Fatalf("literalSize = %d, want 3", tpl.literalSize)
	}
}

// covers: AC-002, AC-027
func TestCompileText_FaultyPlaceholders_ReportsEveryProblem(t *testing.T) {
	src := "{{cookie.sid}} {{path.}} {{path.id | upper}} {{path.id | int | float}} use {{ and }} {{query.q"
	tpl, problems := CompileText(src, []string{"id"}, true)
	if tpl != nil {
		t.Fatal("CompileText() returned a template despite problems")
	}
	want := []Problem{
		{"{{cookie.sid}}", `unknown source "cookie"`},
		{"{{path.}}", "missing name"},
		{"{{path.id | upper}}", `unknown filter "upper"`},
		{"{{path.id | int | float}}", "only one filter is allowed"},
		{"{{ and }}", `unknown source "and"`},
		{"{{query.q", "unclosed placeholder"},
	}
	if !reflect.DeepEqual(problems, want) {
		t.Fatalf("problems =\n%v\nwant\n%v", problems, want)
	}
}

// covers: AC-006
func TestCompileText_UnknownPathParameter_Problem(t *testing.T) {
	_, problems := CompileText("{{path.user}}", []string{"id"}, true)
	want := []Problem{{"{{path.user}}", `unknown path parameter "user"`}}
	if !reflect.DeepEqual(problems, want) {
		t.Fatalf("problems = %v, want %v", problems, want)
	}

	// A path without parameters has nil ParamNames: still checked.
	for _, params := range [][]string{nil, {}} {
		if _, problems := CompileText("{{path.id}}", params, true); len(problems) != 1 {
			t.Fatalf("path without parameters (%#v): problems = %v, want one", params, problems)
		}
		if _, problems := CompileHeaderValue("{{path.id}}", params, true); len(problems) != 1 {
			t.Fatalf("header, path without parameters (%#v): problems = %v, want one", params, problems)
		}
		if _, problems := CompileJSON([]byte(`"{{path.id}}"`), params, true); len(problems) != 1 {
			t.Fatalf("JSON, path without parameters (%#v): problems = %v, want one", params, problems)
		}
	}
}

func TestCompile_CheckPathParamsFalse_SkipsUnknownPathParameter(t *testing.T) {
	if _, problems := CompileText("{{path.user}}", nil, false); problems != nil {
		t.Fatalf("CompileText: problems = %v", problems)
	}
	if _, problems := CompileHeaderValue("{{path.user}}", nil, false); problems != nil {
		t.Fatalf("CompileHeaderValue: problems = %v", problems)
	}
	if _, problems := CompileJSON([]byte(`{"a":"{{path.user}}"}`), nil, false); problems != nil {
		t.Fatalf("CompileJSON: problems = %v", problems)
	}
	// Syntax problems are still reported.
	if _, problems := CompileText("{{path.}}", nil, false); len(problems) != 1 {
		t.Fatalf("syntax problem skipped: %v", problems)
	}
}

func TestCompileText_MixedProblems_SourceOrder(t *testing.T) {
	_, problems := CompileText("{{path.id|int}} {{cookie.x}} {{query.q|bool}} {{path.user}}", []string{"id"}, true)
	want := []Problem{
		{"{{path.id|int}}", "type filters are only allowed in JSON bodies"},
		{"{{cookie.x}}", `unknown source "cookie"`},
		{"{{query.q|bool}}", "type filters are only allowed in JSON bodies"},
		{"{{path.user}}", `unknown path parameter "user"`},
	}
	if !reflect.DeepEqual(problems, want) {
		t.Fatalf("problems =\n%v\nwant\n%v", problems, want)
	}
}

func TestCompileText_LongFilteredPlaceholder_ExcerptBounded(t *testing.T) {
	src := "{{query." + strings.Repeat("a", 200) + " | int}}"
	_, problems := CompileText(src, nil, true)
	if len(problems) != 1 || len(problems[0].Placeholder) > maxExcerpt+len("…") {
		t.Fatalf("problems = %v", problems)
	}
}

// covers: AC-015
func TestCompileText_TypeFilter_Rejected(t *testing.T) {
	_, problems := CompileText("n={{path.id | int}}", []string{"id"}, true)
	want := []Problem{{"{{path.id | int}}", "type filters are only allowed in JSON bodies"}}
	if !reflect.DeepEqual(problems, want) {
		t.Fatalf("problems = %v, want %v", problems, want)
	}
}

// covers: AC-028
func TestCompileText_ClosingBracesAlone_Literal(t *testing.T) {
	tpl, problems := CompileText("a }} b", nil, true)
	if problems != nil || !tpl.isStatic || tpl.static != "a }} b" {
		t.Fatalf("CompileText() = %+v, %v", tpl, problems)
	}
}

// covers: AC-023
func TestCompileText_NoPlaceholders_StaticIsSource(t *testing.T) {
	for _, src := range []string{"", "plain text", "{ single } braces }}"} {
		tpl, problems := CompileText(src, nil, true)
		if problems != nil || !tpl.isStatic || tpl.static != src || tpl.literalSize != len(src) {
			t.Fatalf("CompileText(%q) = %+v, %v", src, tpl, problems)
		}
	}
}

func TestCompileText_UnclosedInLargeBody_ExcerptBounded(t *testing.T) {
	src := "{{" + strings.Repeat("ñ", 1000)
	_, problems := CompileText(src, nil, true)
	if len(problems) != 1 {
		t.Fatalf("problems = %v", problems)
	}
	p := problems[0].Placeholder
	if len(p) > maxExcerpt+len("…") || !strings.HasSuffix(p, "…") || !strings.HasPrefix(p, "{{ñ") {
		t.Fatalf("excerpt = %q (%d bytes)", p, len(p))
	}
	if strings.ContainsRune(strings.TrimSuffix(p, "…"), '�') {
		t.Fatalf("excerpt split a rune: %q", p)
	}
}

// covers: AC-025
func TestCompileHeaderValue_Placeholder_HeaderContext(t *testing.T) {
	tpl, problems := CompileHeaderValue("/users/{{path.id}}", []string{"id"}, true)
	if problems != nil {
		t.Fatalf("problems = %v", problems)
	}
	if got := placeholdersOf(tpl); len(got) != 1 || got[0].ctx != ctxHeader {
		t.Fatalf("placeholders = %+v", got)
	}

	_, problems = CompileHeaderValue("{{path.id | int}}", []string{"id"}, true)
	want := []Problem{{"{{path.id | int}}", "type filters are only allowed in JSON bodies"}}
	if !reflect.DeepEqual(problems, want) {
		t.Fatalf("problems = %v, want %v", problems, want)
	}
}

// covers: AC-002, AC-003, AC-004, AC-012
func TestCompileText_DefaultProblems_ReportedInSourceOrder(t *testing.T) {
	src := "{{query.q | default:x}} {{path.id | default:'0'}} {{query.q | default:'a{{b'}} " +
		"{{query.p | default:'first' | int}} {{query.q | default:'a}}b'}}"
	tpl, problems := CompileText(src, []string{"id"}, true)
	if tpl != nil {
		t.Fatalf("CompileText(%q) returned a template", src)
	}
	want := []Problem{
		{"{{query.q | default:x}}", "a default must be written default:'value'"},
		{"{{path.id | default:'0'}}", "path placeholders cannot have a default"},
		{"{{query.q | default:'a{{b'}}", `a default must not contain "{{" or "}}"`},
		{"{{query.p | default:'first' | int}}", "the default is not a valid int"},
		{"{{query.q | default:'a}}", "unclosed default value"},
	}
	if !reflect.DeepEqual(problems, want) {
		t.Fatalf("problems =\n%v\nwant\n%v", problems, want)
	}
}

// covers: AC-001
func TestCompileText_Default_PlaceholderCarriesIt(t *testing.T) {
	tpl, problems := CompileText("Hello {{query.name | default:'guest'}}", nil, true)
	if problems != nil {
		t.Fatalf("problems = %v", problems)
	}
	want := []placeholder{{source: SourceQuery, name: "name", lookup: "name", def: "guest", hasDefault: true, ctx: ctxText}}
	if got := placeholdersOf(tpl); !reflect.DeepEqual(got, want) {
		t.Fatalf("placeholders = %+v, want %+v", got, want)
	}
}

// A typed default is still a type filter: text bodies reject it.
func TestCompileText_TypedDefault_FilterRejected(t *testing.T) {
	_, problems := CompileText("{{query.p | default:'1' | int}}", nil, true)
	want := []Problem{{"{{query.p | default:'1' | int}}", "type filters are only allowed in JSON bodies"}}
	if !reflect.DeepEqual(problems, want) {
		t.Fatalf("problems = %v, want %v", problems, want)
	}
}

// covers: AC-015
func TestCompileHeaderValue_DefaultWithForbiddenChar_Problem(t *testing.T) {
	for _, lit := range []string{"a\nb", "a\rb", "a\x00b"} {
		src := "x-{{header.X-Request-Id | default:'" + lit + "'}}"
		_, problems := CompileHeaderValue(src, nil, true)
		want := []Problem{{src[2:], "the default contains a forbidden character (CR, LF or NUL)"}}
		if !reflect.DeepEqual(problems, want) {
			t.Fatalf("CompileHeaderValue(%q) problems = %v, want %v", src, problems, want)
		}
	}

	// The same literal is fine in a text body, which carries any text.
	if _, problems := CompileText("{{query.q | default:'a\nb'}}", nil, true); problems != nil {
		t.Fatalf("CompileText problems = %v", problems)
	}

	tpl, problems := CompileHeaderValue("{{header.X-Request-Id | default:'none'}}", nil, true)
	if problems != nil {
		t.Fatalf("problems = %v", problems)
	}
	want := []placeholder{{source: SourceHeader, name: "X-Request-Id", lookup: "x-request-id", def: "none", hasDefault: true, ctx: ctxHeader}}
	if got := placeholdersOf(tpl); !reflect.DeepEqual(got, want) {
		t.Fatalf("placeholders = %+v, want %+v", got, want)
	}
}
