package template

import "testing"

// covers: AC-001
func TestParsePlaceholder_ValidReference_ReturnsSourceNameAndFilter(t *testing.T) {
	tests := []struct {
		inner string
		want  placeholder
	}{
		{"path.id", placeholder{source: SourcePath, name: "id", lookup: "id"}},
		{" path.id ", placeholder{source: SourcePath, name: "id", lookup: "id"}},
		{"path.id|int", placeholder{source: SourcePath, name: "id", lookup: "id", filter: FilterInt}},
		{" path.id | int ", placeholder{source: SourcePath, name: "id", lookup: "id", filter: FilterInt}},
		{"path._user_2", placeholder{source: SourcePath, name: "_user_2", lookup: "_user_2"}},
		{"query.Tag", placeholder{source: SourceQuery, name: "Tag", lookup: "Tag"}},
		{"query.a.b[0]", placeholder{source: SourceQuery, name: "a.b[0]", lookup: "a.b[0]"}},
		{"query.p | float", placeholder{source: SourceQuery, name: "p", lookup: "p", filter: FilterFloat}},
		{"query.ok|bool", placeholder{source: SourceQuery, name: "ok", lookup: "ok", filter: FilterBool}},
		{"header.X-Request-Id", placeholder{source: SourceHeader, name: "X-Request-Id", lookup: "x-request-id"}},
	}
	for _, tt := range tests {
		t.Run(tt.inner, func(t *testing.T) {
			got, reason := parsePlaceholder(tt.inner)
			if reason != "" {
				t.Fatalf("parsePlaceholder(%q) reason = %q, want none", tt.inner, reason)
			}
			if got != tt.want {
				t.Fatalf("parsePlaceholder(%q) = %+v, want %+v", tt.inner, got, tt.want)
			}
		})
	}
}

// covers: AC-002
func TestParsePlaceholder_InvalidReference_ReturnsReason(t *testing.T) {
	tests := []struct {
		inner string
		want  string
	}{
		{"cookie.sid", `unknown source "cookie"`},
		{"", `unknown source ""`},
		{"path", "missing name"},
		{"path.", "missing name"},
		{"path.1id", "invalid name"},
		{"path.user-id", "invalid name"},
		{"path . id", `unknown source "path "`},
		{"header.X Id", "invalid name"},
		{"header.X(Id)", "invalid name"},
		{"query.a b", "invalid name"},
		{"query.a{b", "invalid name"},
		{"path.id | upper", `unknown filter "upper"`},
		{"path.id |", `unknown filter ""`},
		{"path.id | INT", `unknown filter "INT"`},
		{"path.id | int | float", "only one filter is allowed"},
	}
	for _, tt := range tests {
		t.Run(tt.inner, func(t *testing.T) {
			if _, reason := parsePlaceholder(tt.inner); reason != tt.want {
				t.Fatalf("parsePlaceholder(%q) reason = %q, want %q", tt.inner, reason, tt.want)
			}
		})
	}
}

func TestProblem_String_NamesPlaceholder(t *testing.T) {
	p := Problem{Placeholder: "{{cookie.sid}}", Reason: `unknown source "cookie"`}
	if got, want := p.String(), `{{cookie.sid}}: unknown source "cookie"`; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
	if got := (Problem{Reason: "unclosed placeholder"}).String(); got != "unclosed placeholder" {
		t.Fatalf("String() = %q", got)
	}
}

func TestSourceAndFilter_String_AsWritten(t *testing.T) {
	for src, want := range map[Source]string{SourcePath: "path", SourceQuery: "query", SourceHeader: "header", 0: "unknown"} {
		if got := src.String(); got != want {
			t.Errorf("Source(%d).String() = %q, want %q", src, got, want)
		}
	}
	for f, want := range map[Filter]string{FilterNone: "", FilterInt: "int", FilterFloat: "float", FilterBool: "bool"} {
		if got := f.String(); got != want {
			t.Errorf("Filter(%d).String() = %q, want %q", f, got, want)
		}
	}
}

// covers: AC-001
func TestParsePlaceholder_Default_ReturnsLiteral(t *testing.T) {
	tests := []struct {
		inner string
		want  placeholder
	}{
		{"header.X-Request-Id | default:'none'", placeholder{source: SourceHeader, name: "X-Request-Id", lookup: "x-request-id", def: "none", hasDefault: true}},
		{"query.page|default:'1'|int", placeholder{source: SourceQuery, name: "page", lookup: "page", filter: FilterInt, def: "1", hasDefault: true}},
		{" query.note | default : '' ", placeholder{source: SourceQuery, name: "note", lookup: "note", def: "", hasDefault: true}},
		{"query.q | default:'a|b'", placeholder{source: SourceQuery, name: "q", lookup: "q", def: "a|b", hasDefault: true}},
		{"query.q | default:' spaced  text '", placeholder{source: SourceQuery, name: "q", lookup: "q", def: " spaced  text ", hasDefault: true}},
		{`query.q | default:'a"b\c'`, placeholder{source: SourceQuery, name: "q", lookup: "q", def: `a"b\c`, hasDefault: true}},
		{"query.p | default:'-1.5e3' | float", placeholder{source: SourceQuery, name: "p", lookup: "p", filter: FilterFloat, def: "-1.5e3", hasDefault: true}},
		{"query.ok|default:'false'|bool", placeholder{source: SourceQuery, name: "ok", lookup: "ok", filter: FilterBool, def: "false", hasDefault: true}},
		{"query.n | default:'-0042' | int", placeholder{source: SourceQuery, name: "n", lookup: "n", filter: FilterInt, def: "-0042", hasDefault: true}},
	}
	for _, tt := range tests {
		t.Run(tt.inner, func(t *testing.T) {
			got, reason := parsePlaceholder(tt.inner)
			if reason != "" {
				t.Fatalf("parsePlaceholder(%q) reason = %q, want none", tt.inner, reason)
			}
			if got != tt.want {
				t.Fatalf("parsePlaceholder(%q) = %+v, want %+v", tt.inner, got, tt.want)
			}
		})
	}
}

// covers: AC-002, AC-003, AC-004, AC-012
func TestParsePlaceholder_InvalidDefault_ReturnsReason(t *testing.T) {
	tests := []struct {
		name  string
		inner string
		want  string
	}{
		{"AC-002 unclosed quote", "query.q | default:'x", "unclosed default value"},
		{"AC-002 no quotes", "query.q | default:x", "a default must be written default:'value'"},
		{"AC-002 double quotes", `query.q | default:"x"`, "a default must be written default:'value'"},
		{"AC-002 keyword only", "query.q | default", "a default must be written default:'value'"},
		{"AC-002 keyword before filter", "query.p | default|int", "a default must be written default:'value'"},
		{"AC-002 keyword before spaced filter", "query.p | default | int", "a default must be written default:'value'"},
		{"AC-002 no colon", "query.q | default 'x'", "a default must be written default:'value'"},
		{"AC-002 colon without literal", "query.q | default:", "a default must be written default:'value'"},
		{"AC-002 two defaults", "query.q | default:'a' | default:'b'", "only one default is allowed"},
		{"AC-002 default after filter", "query.p | int | default:'1'", "the default must come before the type filter"},
		{"AC-002 text after literal", "query.q | default:'a' b", "unexpected text after the default"},
		{"AC-002 two filters after default", "query.p | default:'1' | int | float", "only one filter is allowed"},
		{"AC-002 unknown filter after default", "query.p | default:'1' | upper", `unknown filter "upper"`},
		{"AC-002 keyword prefix is a filter", "query.p | defaults:'1'", `unknown filter "defaults:'1'"`},
		{"AC-003 opener in literal", "query.q | default:'a{{b'", `a default must not contain "{{" or "}}"`},
		{"AC-003 closer in literal", "query.q | default:'a}}b'", `a default must not contain "{{" or "}}"`},
		{"AC-003 literal cut by closer", "query.q | default:'a", "unclosed default value"},
		{"AC-004 path default", "path.id | default:'0'", "path placeholders cannot have a default"},
		{"AC-012 int", "query.page | default:'first' | int", "the default is not a valid int"},
		{"AC-012 float", "query.p | default:'' | float", "the default is not a valid float"},
		{"AC-012 bool", "query.ok | default:'yes' | bool", "the default is not a valid bool"},
		{"AC-012 int out of range", "query.n | default:'9223372036854775808' | int", "the default is not a valid int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, reason := parsePlaceholder(tt.inner); reason != tt.want {
				t.Fatalf("parsePlaceholder(%q) reason = %q, want %q", tt.inner, reason, tt.want)
			}
		})
	}
}

// TestParsePlaceholder_LegacyForms_ParseUnchanged pins every placeholder
// form that was valid before defaults existed: each parses to the same
// source, name, lookup and filter, without a default.
//
// covers: AC-017
func TestParsePlaceholder_LegacyForms_ParseUnchanged(t *testing.T) {
	tests := []struct {
		inner string
		want  placeholder
	}{
		{"path.id", placeholder{source: SourcePath, name: "id", lookup: "id"}},
		{"  path.id  ", placeholder{source: SourcePath, name: "id", lookup: "id"}},
		{"path.id|int", placeholder{source: SourcePath, name: "id", lookup: "id", filter: FilterInt}},
		{"path.id |float", placeholder{source: SourcePath, name: "id", lookup: "id", filter: FilterFloat}},
		{"path.id| bool ", placeholder{source: SourcePath, name: "id", lookup: "id", filter: FilterBool}},
		{"query.a'b", placeholder{source: SourceQuery, name: "a'b", lookup: "a'b"}},
		{"query.x:y | int", placeholder{source: SourceQuery, name: "x:y", lookup: "x:y", filter: FilterInt}},
		{"query.default", placeholder{source: SourceQuery, name: "default", lookup: "default"}},
		{"query.default | bool", placeholder{source: SourceQuery, name: "default", lookup: "default", filter: FilterBool}},
		{"query.'quoted'", placeholder{source: SourceQuery, name: "'quoted'", lookup: "'quoted'"}},
		{"header.Default", placeholder{source: SourceHeader, name: "Default", lookup: "default"}},
		{"header.X-Request-Id", placeholder{source: SourceHeader, name: "X-Request-Id", lookup: "x-request-id"}},
		{"header.it's", placeholder{source: SourceHeader, name: "it's", lookup: "it's"}},
	}
	for _, tt := range tests {
		t.Run(tt.inner, func(t *testing.T) {
			got, reason := parsePlaceholder(tt.inner)
			if reason != "" {
				t.Fatalf("parsePlaceholder(%q) reason = %q, want none", tt.inner, reason)
			}
			if got != tt.want {
				t.Fatalf("parsePlaceholder(%q) = %+v, want %+v", tt.inner, got, tt.want)
			}
		})
	}
}
