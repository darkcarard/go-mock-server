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
