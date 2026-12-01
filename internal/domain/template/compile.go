package template

import (
	"slices"
	"strconv"
	"strings"
)

// Problem reasons reported by the compilers.
const (
	reasonFilterNotJSON = "type filters are only allowed in JSON bodies"
	// reasonDefaultForbiddenChar rejects a default that could not be
	// written into a header line (FR-009 of response-templating;
	// template-defaults ADR-003).
	reasonDefaultForbiddenChar = "the default contains a forbidden character (CR, LF or NUL)"
	// maxExcerpt bounds the placeholder text quoted in a Problem, so that an
	// unclosed "{{" near the start of a large body does not copy the body
	// into the error.
	maxExcerpt = 64
)

// CompileText compiles a text body (FR-001, FR-010). Every "{{" starts a
// placeholder; a "}}" outside a placeholder is literal text. Type filters are
// rejected (FR-005), and each value is inserted unchanged.
//
// pathParams lists the parameter names of the mock path. When
// checkPathParams is true, a {{path.x}} placeholder whose name is not in the
// list is a problem (FR-002); callers pass false only when the mock path is
// itself invalid, so that every {{path.x}} is not reported a second time.
//
// It returns the template, or nil and every problem found, in source order.
func CompileText(src string, pathParams []string, checkPathParams bool) (*Template, []Problem) {
	return compileFlat(src, pathParams, checkPathParams, ctxText)
}

// CompileHeaderValue compiles a response header value like CompileText. The
// rendered values are checked for CR, LF and NUL (FR-009), and a default
// that holds one of them is a problem, so a default never fails a render.
func CompileHeaderValue(src string, pathParams []string, checkPathParams bool) (*Template, []Problem) {
	return compileFlat(src, pathParams, checkPathParams, ctxHeader)
}

func compileFlat(src string, pathParams []string, checkPathParams bool, ctx emitContext) (*Template, []Problem) {
	var check func(*placeholder) string
	if ctx == ctxHeader {
		check = checkHeaderDefault
	}
	segs, problems := scanSegmentsChecked(src, pathRule{pathParams, checkPathParams}, reasonFilterNotJSON, check)
	if len(problems) > 0 {
		return nil, problems
	}
	parts := make([]part, 0, len(segs))
	for _, s := range segs {
		if s.ph != nil {
			s.ph.ctx = ctx
		}
		parts = append(parts, part{literal: s.literal, ph: s.ph})
	}
	return newTemplate(parts), nil
}

// pathRule says which path parameters a template may reference.
type pathRule struct {
	params []string
	// check is false when the mock path is invalid and references to path
	// parameters cannot be checked.
	check bool
}

// segment is a literal run or a parsed placeholder of a source text.
type segment struct {
	literal string
	ph      *placeholder
	// raw is the placeholder as written, braces included.
	raw string
}

// scanSegments splits src into literal runs and placeholders and reports
// every placeholder problem, in source order: an unclosed "{{", an invalid
// placeholder, an unknown path parameter, and, when filterReason is not
// empty, a type filter (reported with filterReason). Placeholders are
// returned with ctx unset.
func scanSegments(src string, paths pathRule, filterReason string) ([]segment, []Problem) {
	return scanSegmentsChecked(src, paths, filterReason, nil)
}

// checkHeaderDefault rejects a default that holds CR, LF or NUL, which a
// header value cannot carry (template-defaults ADR-003).
func checkHeaderDefault(ph *placeholder) string {
	if ph.hasDefault && strings.ContainsAny(ph.def, "\r\n\x00") {
		return reasonDefaultForbiddenChar
	}
	return ""
}

// scanSegmentsChecked is scanSegments with an extra check for the context:
// when check is not nil, a placeholder for which it returns a reason is a
// problem, reported in source order with the others.
func scanSegmentsChecked(src string, paths pathRule, filterReason string, check func(*placeholder) string) ([]segment, []Problem) {
	var (
		segs     []segment
		problems []Problem
	)
	for rest := src; rest != ""; {
		open := strings.Index(rest, "{{")
		if open < 0 {
			segs = append(segs, segment{literal: rest})
			break
		}
		if open > 0 {
			segs = append(segs, segment{literal: rest[:open]})
		}
		rest = rest[open:]
		end := strings.Index(rest[2:], "}}")
		if end < 0 {
			problems = append(problems, Problem{Placeholder: excerpt(rest), Reason: reasonUnclosed})
			break
		}
		raw := rest[:2+end+2]
		rest = rest[len(raw):]

		ph, reason := parsePlaceholder(raw[2 : len(raw)-2])
		switch {
		case reason != "":
			problems = append(problems, Problem{Placeholder: excerpt(raw), Reason: reason})
		case ph.source == SourcePath && paths.check && !slices.Contains(paths.params, ph.name):
			problems = append(problems, Problem{Placeholder: excerpt(raw), Reason: reasonUnknownPathArg + strconv.Quote(ph.name)})
		case ph.filter != FilterNone && filterReason != "":
			problems = append(problems, Problem{Placeholder: excerpt(raw), Reason: filterReason})
		default:
			if check != nil {
				if reason := check(&ph); reason != "" {
					problems = append(problems, Problem{Placeholder: excerpt(raw), Reason: reason})
					continue
				}
			}
			segs = append(segs, segment{ph: &ph, raw: raw})
		}
	}
	return segs, problems
}

// excerpt returns s, cut to maxExcerpt bytes with a trailing "…" when it is
// longer. The cut never splits a UTF-8 sequence.
func excerpt(s string) string {
	if len(s) <= maxExcerpt {
		return s
	}
	cut := maxExcerpt
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut] + "…"
}

// newTemplate builds a Template from parts, merging adjacent literals and
// dropping empty ones. A template without placeholders gets the static fast
// path (FR-008).
func newTemplate(parts []part) *Template {
	t := &Template{}
	for _, p := range parts {
		if p.ph == nil {
			if p.literal == "" {
				continue
			}
			t.literalSize += len(p.literal)
			if n := len(t.parts); n > 0 && t.parts[n-1].ph == nil {
				t.parts[n-1].literal += p.literal
				continue
			}
		}
		t.parts = append(t.parts, p)
	}
	switch {
	case len(t.parts) == 0:
		t.isStatic = true
	case len(t.parts) == 1 && t.parts[0].ph == nil:
		t.isStatic = true
		t.static = t.parts[0].literal
	}
	return t
}
