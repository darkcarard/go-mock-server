package template

import (
	"encoding/json"
	"strings"
)

// Problem reasons reported by CompileJSON.
const (
	reasonFilterNotWhole = "a type filter must be the whole JSON string value"
	reasonPlaceholderKey = "placeholders are not allowed in member names"
	reasonInvalidJSON    = "must be valid JSON"
)

// CompileJSON compiles a JSON body (FR-001 to FR-005, FR-010). Placeholders
// are recognized in the decoded value of each string token, so \u007b\u007b
// counts as "{{". Every byte outside the strings that hold placeholders is
// kept as registered (ADR-003); inside them, the literal runs are re-encoded.
//
//   - A placeholder in an object member name is a problem (FR-004).
//   - A string value that is exactly one placeholder with a type filter is
//     replaced, quotes included, by the converted JSON number or boolean
//     (FR-005, ADR-004).
//   - A type filter anywhere else is a problem.
//   - Any other placeholder is inserted as escaped JSON string content
//     (FR-003).
//
// pathParams and checkPathParams have the meaning described in
// CompileText. Problems are reported in source order. src should already
// have passed json.Valid; invalid JSON is reported as a problem.
func CompileJSON(src []byte, pathParams []string, checkPathParams bool) (*Template, []Problem) {
	paths := pathRule{pathParams, checkPathParams}
	if !json.Valid(src) {
		return nil, []Problem{{Reason: reasonInvalidJSON}}
	}
	s := string(src)

	var (
		parts    []part
		problems []Problem
		prev     int // start of the source bytes not yet emitted
	)
	for _, tok := range scanJSON(src) {
		value, ok := placeholderString(s[tok.start:tok.end])
		if !ok {
			continue // no placeholder: stays in the verbatim run
		}
		if tok.isKey {
			problems = append(problems, Problem{Placeholder: firstPlaceholderText(value), Reason: reasonPlaceholderKey})
			continue
		}
		// A string that is exactly one filtered placeholder becomes a typed
		// value; anywhere else a filter is a problem, so rescan with it.
		segs, segProblems := scanSegments(value, paths, "")
		typed := len(segProblems) == 0 && len(segs) == 1 && segs[0].ph != nil && segs[0].ph.filter != FilterNone
		if !typed {
			segs, segProblems = scanSegments(value, paths, reasonFilterNotWhole)
		}
		problems = append(problems, segProblems...)
		if len(segProblems) > 0 {
			continue
		}

		parts = append(parts, part{literal: s[prev:tok.start]})
		prev = tok.end
		if typed {
			segs[0].ph.ctx = ctxJSONValue
			parts = append(parts, part{ph: segs[0].ph})
			continue
		}
		parts = append(parts, part{literal: `"`})
		for _, sg := range segs {
			if sg.ph == nil {
				parts = append(parts, part{literal: string(appendJSONString(nil, sg.literal))})
				continue
			}
			sg.ph.ctx = ctxJSONString
			parts = append(parts, part{ph: sg.ph})
		}
		parts = append(parts, part{literal: `"`})
	}
	if len(problems) > 0 {
		return nil, problems
	}
	parts = append(parts, part{literal: s[prev:]})
	return newTemplate(parts), nil
}

// placeholderString decodes the JSON string token raw, quotes included, and
// reports whether its value contains "{{". Tokens that cannot hold "{{"
// (neither a literal "{{" nor a \u escape) are not decoded.
func placeholderString(raw string) (string, bool) {
	if !strings.Contains(raw, "{{") && !strings.Contains(raw, `\u`) {
		return "", false
	}
	var value string
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return "", false // unreachable for a token of valid JSON
	}
	return value, strings.Contains(value, "{{")
}

// firstPlaceholderText returns the text of the first placeholder in value,
// from its "{{" to the matching "}}" or to the end, bounded by excerpt.
func firstPlaceholderText(value string) string {
	open := strings.Index(value, "{{")
	rest := value[open:]
	if end := strings.Index(rest[2:], "}}"); end >= 0 {
		rest = rest[:2+end+2]
	}
	return excerpt(rest)
}
