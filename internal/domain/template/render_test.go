package template

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const noLimit = 1 << 30

func mustText(t *testing.T, src string, params ...string) *Template {
	t.Helper()
	tpl, problems := CompileText(src, params, true)
	if problems != nil {
		t.Fatalf("CompileText(%q) problems = %v", src, problems)
	}
	return tpl
}

func mustJSON(t *testing.T, src string, params ...string) *Template {
	t.Helper()
	tpl, problems := CompileJSON([]byte(src), params, true)
	if problems != nil {
		t.Fatalf("CompileJSON(%s) problems = %v", src, problems)
	}
	return tpl
}

func mustHeader(t *testing.T, src string, params ...string) *Template {
	t.Helper()
	tpl, problems := CompileHeaderValue(src, params, true)
	if problems != nil {
		t.Fatalf("CompileHeaderValue(%q) problems = %v", src, problems)
	}
	return tpl
}

func render(t *testing.T, tpl *Template, v Values) string {
	t.Helper()
	out, err := tpl.AppendRender(nil, v, noLimit)
	if err != nil {
		t.Fatalf("AppendRender() error = %v", err)
	}
	return string(out)
}

func TestAppendRender_Sources_FirstValue(t *testing.T) {
	v := fakeValues{
		path:   map[string]string{"id": "42"},
		query:  map[string]string{"tag": "a"}, // first of ?tag=a&tag=b
		header: map[string]string{"x-request-id": "abc"},
	}
	tests := []struct {
		name, src, want string
	}{
		{"path", "{{path.id}}", "42"},                         // covers: AC-003
		{"query", "{{query.tag}}", "a"},                       // covers: AC-004
		{"header any case", "{{header.X-Request-Id}}", "abc"}, // covers: AC-005
		{"header lower", "{{header.x-request-id}}", "abc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := render(t, mustText(t, tt.src, "id"), v); got != tt.want {
				t.Fatalf("render(%q) = %q, want %q", tt.src, got, tt.want)
			}
		})
	}
}

func TestAppendRender_JSONBodies_Rendered(t *testing.T) {
	v := fakeValues{
		path:  map[string]string{"id": "123"},
		query: map[string]string{"p": "9.5", "ok": "true", "neg": "-0042", "s": "x"},
	}
	tests := []struct {
		name, src, want string
	}{
		{"prefix", `{"ref": "user-{{path.id}}"}`, `{"ref": "user-123"}`}, // covers: AC-007
		{"int", `{"id": "{{path.id | int}}"}`, `{"id": 123}`},            // covers: AC-012
		{"float", `{"price": "{{query.p | float}}"}`, `{"price": 9.5}`},  // covers: AC-013
		{"bool", `{"ok": "{{query.ok | bool}}"}`, `{"ok": true}`},        // covers: AC-014
		{"int normalized", `{"n": "{{query.neg|int}}"}`, `{"n": -42}`},   // covers: AC-019
		{"string of number", `{"ref": "{{path.id}}"}`, `{"ref": "123"}`},
		{"mixed", `[ "{{query.s}}-{{query.s}}", {"n":"{{path.id|int}}"} ]`, `[ "x-x", {"n":123} ]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := render(t, mustJSON(t, tt.src, "id"), v)
			if got != tt.want {
				t.Fatalf("render(%s) = %s, want %s", tt.src, got, tt.want)
			}
			if !json.Valid([]byte(got)) {
				t.Fatalf("rendered body is not valid JSON: %s", got)
			}
		})
	}
}

// covers: AC-008
func TestAppendRender_JSONSpecialCharacters_ValidAndEqual(t *testing.T) {
	value := "a\"b\\c\n"
	got := render(t, mustJSON(t, `{"q": "{{query.q}}"}`), fakeValues{query: map[string]string{"q": value}})
	var doc struct{ Q string }
	if err := json.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatalf("Unmarshal(%s) error = %v", got, err)
	}
	if doc.Q != value {
		t.Fatalf("q = %q, want %q", doc.Q, value)
	}
}

// covers: AC-009
func TestAppendRender_TextBody_ValueUnchanged(t *testing.T) {
	got := render(t, mustText(t, "Hello {{query.name}}"), fakeValues{query: map[string]string{"name": `<b>"x"</b>`}})
	if got != `Hello <b>"x"</b>` {
		t.Fatalf("render = %q", got)
	}
}

func TestAppendRender_ConversionFailure_NamesPlaceholder(t *testing.T) {
	tests := []struct {
		filter string
		values []string
	}{
		{"int", []string{"abc", "1.5", "+1", " 1", "9223372036854775808"}}, // covers: AC-016
		{"float", []string{"NaN", "Inf", "1e999", ".5"}},                   // covers: AC-017
		{"bool", []string{"True", "1", "yes"}},                             // covers: AC-018
	}
	for _, tt := range tests {
		tpl := mustJSON(t, `{"v": "{{query.v | `+tt.filter+`}}"}`)
		for _, value := range tt.values {
			t.Run(tt.filter+"/"+value, func(t *testing.T) {
				dst := []byte("prefix")
				out, err := tpl.AppendRender(dst, fakeValues{query: map[string]string{"v": value}}, noLimit)
				var re *RenderError
				if !errors.As(err, &re) || re.Reason != ReasonConversion {
					t.Fatalf("error = %v, want conversion failure", err)
				}
				if !errors.Is(err, ErrRenderFailed) {
					t.Fatal("error does not match ErrRenderFailed")
				}
				// The message names source, name and filter, never the value.
				if want := "render failed: query.v is not a valid " + tt.filter; err.Error() != want {
					t.Fatalf("message = %q, want %q", err.Error(), want)
				}
				if string(out) != "prefix" {
					t.Fatalf("dst = %q, want it unchanged", out)
				}
			})
		}
	}
}

// covers: AC-020
func TestAppendRender_MissingValue_Fails(t *testing.T) {
	_, err := mustJSON(t, `{"q": "{{query.q}}"}`).AppendRender(nil, fakeValues{}, noLimit)
	var re *RenderError
	if !errors.As(err, &re) || re.Reason != ReasonMissing || re.Source != SourceQuery || re.Name != "q" {
		t.Fatalf("error = %#v", err)
	}
	if !strings.Contains(err.Error(), "query.q is missing") {
		t.Fatalf("message = %q", err.Error())
	}

	if _, err := mustText(t, "{{header.X-Id}}").AppendRender(nil, fakeValues{}, noLimit); !errors.Is(err, ErrRenderFailed) {
		t.Fatalf("missing header: error = %v", err)
	}
}

// covers: AC-021
func TestAppendRender_EmptyValue_EmptyString(t *testing.T) {
	v := fakeValues{query: map[string]string{"q": ""}}
	if got := render(t, mustText(t, "[{{query.q}}]"), v); got != "[]" {
		t.Fatalf("text render = %q", got)
	}
	if got := render(t, mustJSON(t, `{"q":"{{query.q}}"}`), v); got != `{"q":""}` {
		t.Fatalf("JSON render = %q", got)
	}
}

func TestAppendRender_HeaderContext_RejectsLineBreaksAndNUL(t *testing.T) {
	tpl := mustHeader(t, "/next?{{query.next}}")
	for _, value := range []string{"a\rb", "a\nb", "a\x00b"} {
		_, err := tpl.AppendRender(nil, fakeValues{query: map[string]string{"next": value}}, noLimit)
		var re *RenderError
		if !errors.As(err, &re) || re.Reason != ReasonForbiddenChar || re.Name != "next" {
			t.Fatalf("value %q: error = %v", value, err)
		}
	}
	if got := render(t, tpl, fakeValues{query: map[string]string{"next": "p=2\t"}}); got != "/next?p=2\t" {
		t.Fatalf("render = %q", got)
	}
}

// covers: AC-023, AC-028
func TestStatic_NoPlaceholders_RegisteredText(t *testing.T) {
	tests := []struct {
		src string
		tpl *Template
	}{
		{"a }} b", mustText(t, "a }} b")},
		{"", mustText(t, "")},
		{"{ \"a\" : [1, 2.50, \"\\u00e9\"] }", mustJSON(t, "{ \"a\" : [1, 2.50, \"\\u00e9\"] }")},
	}
	for _, tt := range tests {
		s, ok := tt.tpl.Static()
		if !ok || tt.tpl.HasPlaceholders() || s != tt.src {
			t.Fatalf("Static() = %q, %v; want %q", s, ok, tt.src)
		}
		if got := render(t, tt.tpl, fakeValues{}); got != tt.src {
			t.Fatalf("render = %q, want the registered source %q", got, tt.src)
		}
	}
	if got, _ := mustText(t, "a }} b").Static(); got != "a }} b" {
		t.Fatalf("Static() = %q", got)
	}
	if _, ok := mustText(t, "{{query.q}}").Static(); ok {
		t.Fatal("Static() reported true for a template with placeholders")
	}
}

// covers: AC-029
func TestAppendRender_OverBudget_TooLarge(t *testing.T) {
	src := strings.Repeat("{{header.X-Big}}", 1000)
	tpl := mustText(t, src)
	v := fakeValues{header: map[string]string{"x-big": strings.Repeat("x", 2048)}}
	const max = 1 << 20

	out, err := tpl.AppendRender(make([]byte, 0, 16), v, max)
	var re *RenderError
	if !errors.As(err, &re) || re.Reason != ReasonTooLarge || re.MaxRendered != max {
		t.Fatalf("error = %v", err)
	}
	if !strings.Contains(err.Error(), "1048576") {
		t.Fatalf("message %q does not name the maximum", err.Error())
	}
	if len(out) != 0 {
		t.Fatalf("returned %d bytes on failure", len(out))
	}
}

func TestAppendRender_Budget_ExactFitsOneMoreFails(t *testing.T) {
	v := fakeValues{query: map[string]string{"q": "abcd"}, path: map[string]string{"id": "-0042"}}
	tests := []struct {
		name string
		tpl  *Template
		size int // rendered size
	}{
		{"static", mustText(t, "hello"), 5},
		{"text", mustText(t, "x{{query.q}}y"), 6},
		{"json string", mustJSON(t, `{"q":"{{query.q}}"}`), 12},
		{"json value shorter than input", mustJSON(t, `{"n":"{{path.id|int}}"}`, "id"), 9},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.tpl.AppendRender(nil, v, tt.size); err != nil {
				t.Fatalf("budget %d: error = %v", tt.size, err)
			}
			_, err := tt.tpl.AppendRender(nil, v, tt.size-1)
			var re *RenderError
			if !errors.As(err, &re) || re.Reason != ReasonTooLarge {
				t.Fatalf("budget %d: error = %v, want too large", tt.size-1, err)
			}
		})
	}
}

func TestAppendRender_AppendsToDst(t *testing.T) {
	out, err := mustText(t, "-{{query.q}}").AppendRender([]byte("pre"), fakeValues{query: map[string]string{"q": "v"}}, 2)
	if err != nil || string(out) != "pre-v" {
		t.Fatalf("AppendRender() = %q, %v", out, err)
	}
}

// An escaped JSON value that does not fit fails before it is appended.
func TestAppendRender_EscapedValueOverBudget_FailsBeforeAppend(t *testing.T) {
	tpl := mustJSON(t, `{"q":"{{query.q}}"}`)
	v := fakeValues{query: map[string]string{"q": strings.Repeat("\x01", 10)}} // escapes to 60 bytes
	const rendered = len(`{"q":""}`) + 60
	if _, err := tpl.AppendRender(nil, v, rendered); err != nil {
		t.Fatalf("exact budget: error = %v", err)
	}
	for _, budget := range []int{rendered - 1, len(`{"q":"`) + 10} {
		dst := make([]byte, 0, budget)
		out, err := tpl.AppendRender(dst, v, budget)
		var re *RenderError
		if !errors.As(err, &re) || re.Reason != ReasonTooLarge {
			t.Fatalf("budget %d: error = %v, want too large", budget, err)
		}
		if len(out) != 0 || cap(out) != budget {
			t.Fatalf("budget %d: len %d cap %d; nothing may be appended or grown", budget, len(out), cap(out))
		}
	}
}

func TestEscapedJSONLen_MatchesAppendJSONString(t *testing.T) {
	for _, s := range []string{"", "plain", "a\"b\\c", "\n\r\t\x00\x1f\x7f", "\xff\xc3\x28", "\u2028\u2029", "ñ€𝄞"} {
		if got, want := escapedJSONLen(s), len(appendJSONString(nil, s)); got != want {
			t.Errorf("escapedJSONLen(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestAppendRender_NoAllocs(t *testing.T) {
	tpl := mustJSON(t, `{"ref":"user-{{query.q}}","id":"{{path.id|int}}","t":"{{header.X-Id}}"}`, "id")
	// Boxed once, as the Data Plane will hold its adapter: converting the
	// struct to Values on every call would allocate in the test itself.
	var v Values = fakeValues{
		path:   map[string]string{"id": "-0042"},
		query:  map[string]string{"q": "a\"b"},
		header: map[string]string{"x-id": "abc"},
	}
	buf := make([]byte, 0, 256)
	allocs := testing.AllocsPerRun(100, func() {
		if _, err := tpl.AppendRender(buf[:0], v, 1<<20); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("AppendRender allocated %.1f times per run, want 0", allocs)
	}
}

// covers: AC-005, AC-006, AC-007, AC-008, AC-009, AC-010, AC-011, AC-014
func TestAppendRender_Defaults_MissingTakesDefaultPresentWins(t *testing.T) {
	none := fakeValues{}
	tests := []struct {
		name string
		tpl  *Template
		v    fakeValues
		want string
	}{
		// AC-005: JSON string context.
		{"AC-005 header missing", mustJSON(t, `{"trace": "{{header.X-Request-Id | default:'none'}}"}`), none, `{"trace": "none"}`},
		{"AC-005 header present", mustJSON(t, `{"trace": "{{header.X-Request-Id | default:'none'}}"}`),
			fakeValues{header: map[string]string{"x-request-id": "abc"}}, `{"trace": "abc"}`},
		// AC-006: empty default.
		{"AC-006 empty default", mustJSON(t, `{"note": "{{query.note | default:''}}"}`), none, `{"note": ""}`},
		// AC-007: the default is escaped like a received value.
		{"AC-007 escaped default", mustJSON(t, `{"v": "x-{{query.v | default:'a\"b\\c'}}"}`), none, `{"v": "x-a\"b\\c"}`},
		// AC-008: text context.
		{"AC-008 text missing", mustText(t, "Hello {{query.name | default:'guest'}}"), none, "Hello guest"},
		{"AC-008 text present", mustText(t, "Hello {{query.name | default:'guest'}}"),
			fakeValues{query: map[string]string{"name": "Ana"}}, "Hello Ana"},
		// AC-009, AC-010: a present value wins, even empty.
		{"AC-009 empty query wins", mustText(t, "[{{query.q | default:'x'}}]"),
			fakeValues{query: map[string]string{"q": ""}}, "[]"},
		{"AC-009 empty query wins in JSON", mustJSON(t, `{"q": "{{query.q | default:'x'}}"}`),
			fakeValues{query: map[string]string{"q": ""}}, `{"q": ""}`},
		{"AC-010 header wins", mustText(t, "{{header.X-Env | default:'dev'}}"),
			fakeValues{header: map[string]string{"x-env": "qa"}}, "qa"},
		// AC-011: typed JSON value context.
		{"AC-011 typed missing", mustJSON(t, `{"page": "{{query.page | default:'1' | int}}"}`), none, `{"page": 1}`},
		{"AC-011 typed present", mustJSON(t, `{"page": "{{query.page | default:'1' | int}}"}`),
			fakeValues{query: map[string]string{"page": "3"}}, `{"page": 3}`},
		{"AC-011 typed default normalized", mustJSON(t, `{"n": "{{query.n | default:'-0042' | int}}"}`), none, `{"n": -42}`},
		{"AC-011 float default", mustJSON(t, `{"p": "{{query.p | default:'9.5' | float}}"}`), none, `{"p": 9.5}`},
		{"AC-011 bool default", mustJSON(t, `{"ok": "{{query.ok | default:'false' | bool}}"}`), none, `{"ok": false}`},
		// AC-014: header value context.
		{"AC-014 header value missing", mustHeader(t, "{{header.X-Request-Id | default:'none'}}"), none, "none"},
		{"AC-014 header value present", mustHeader(t, "{{header.X-Request-Id | default:'none'}}"),
			fakeValues{header: map[string]string{"x-request-id": "abc"}}, "abc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := render(t, tt.tpl, tt.v); got != tt.want {
				t.Fatalf("render = %q, want %q", got, tt.want)
			}
		})
	}
}

// covers: AC-007
func TestAppendRender_DefaultWithJSONSpecials_ValidAndEqual(t *testing.T) {
	out := render(t, mustJSON(t, `{"v": "{{query.v | default:'a\"b\\c <>'}}"}`), fakeValues{})
	var got struct{ V string }
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("render %q is not valid JSON: %v", out, err)
	}
	if want := "a\"b\\c <>"; got.V != want {
		t.Fatalf("v = %q, want %q", got.V, want)
	}
}

// covers: AC-013
func TestAppendRender_PresentValueNotConverting_FailsWithoutDefault(t *testing.T) {
	tpl := mustJSON(t, `{"page": "{{query.page | default:'1' | int}}"}`)
	_, err := tpl.AppendRender(nil, fakeValues{query: map[string]string{"page": "x"}}, noLimit)
	var re *RenderError
	if !errors.As(err, &re) || re.Reason != ReasonConversion || re.Source != SourceQuery || re.Name != "page" || re.Filter != FilterInt {
		t.Fatalf("error = %#v", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "query.page") || !strings.Contains(msg, "int") {
		t.Fatalf("message = %q", msg)
	}
}

// A present but empty value is not missing: with a type filter it fails to
// convert instead of taking the default.
//
// covers: AC-009, AC-013
func TestAppendRender_PresentEmptyTypedValue_FailsWithoutDefault(t *testing.T) {
	tpl := mustJSON(t, `{"page": "{{query.page | default:'1' | int}}"}`)
	out, err := tpl.AppendRender([]byte("prefix"), fakeValues{query: map[string]string{"page": ""}}, noLimit)
	var re *RenderError
	if !errors.As(err, &re) || re.Reason != ReasonConversion || re.Name != "page" || re.Filter != FilterInt {
		t.Fatalf("error = %#v", err)
	}
	if string(out) != "prefix" {
		t.Fatalf("dst = %q, want it unchanged", out)
	}
}

// covers: AC-016
func TestAppendRender_NoDefault_MissingStillFails(t *testing.T) {
	tpl := mustJSON(t, `{"q": "{{query.q}}", "r": "{{query.r | default:'x'}}"}`)
	_, err := tpl.AppendRender(nil, fakeValues{}, noLimit)
	var re *RenderError
	if !errors.As(err, &re) || re.Reason != ReasonMissing || re.Name != "q" {
		t.Fatalf("error = %#v", err)
	}
	if !strings.Contains(err.Error(), "query.q is missing") {
		t.Fatalf("message = %q", err.Error())
	}
}

// A default counts towards the rendered size like any other value.
func TestAppendRender_DefaultOverBudget_TooLarge(t *testing.T) {
	tpl := mustText(t, "{{query.q | default:'0123456789'}}")
	if _, err := tpl.AppendRender(nil, fakeValues{}, 9); !errors.Is(err, ErrRenderFailed) {
		t.Fatalf("budget 9: error = %v", err)
	}
	if out, err := tpl.AppendRender(nil, fakeValues{}, 10); err != nil || string(out) != "0123456789" {
		t.Fatalf("budget 10: %q, %v", out, err)
	}
}
