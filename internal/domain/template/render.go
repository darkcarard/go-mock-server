package template

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Static returns the whole output and true when the template has no
// placeholders, so a caller can serve it without rendering or copying. The
// string is the registered text, byte for byte (FR-008).
func (t *Template) Static() (string, bool) { return t.static, t.isStatic }

// HasPlaceholders reports whether rendering depends on the request.
func (t *Template) HasPlaceholders() bool { return !t.isStatic }

// AppendRender appends the rendered template to dst and returns the
// extended slice. budget is the largest number of bytes it may append
// (FR-011).
//
// For each placeholder it reads the value from v. A missing value takes the
// placeholder's default when it has one (template-defaults ADR-002), and
// otherwise fails the rendering (FR-007). The value is then written for its
// context: unchanged in a text body, unchanged but free of CR, LF and NUL in
// a header value (FR-009), escaped as JSON string content (FR-003), or
// converted by its type filter into a bare JSON number or boolean (FR-005,
// FR-006).
//
// On failure it returns dst with its original length and a *RenderError.
// The error's Target is left empty for the caller to set, and for
// ReasonTooLarge its MaxRendered is budget; a caller that renders several
// templates under one maximum replaces it with that maximum. The size is
// checked before each append, so a call never appends more than budget
// bytes. It does not allocate beyond growing dst, except for the error.
func (t *Template) AppendRender(dst []byte, v Values, budget int) ([]byte, error) {
	start := len(dst)
	fail := func(err *RenderError) ([]byte, error) { return dst[:start], err }
	tooLarge := func() ([]byte, error) {
		return fail(&RenderError{Reason: ReasonTooLarge, MaxRendered: budget})
	}

	if t.isStatic {
		if len(t.static) > budget {
			return tooLarge()
		}
		return append(dst, t.static...), nil
	}
	if t.literalSize > budget {
		return tooLarge()
	}
	dst = slices.Grow(dst, t.literalSize)

	for _, p := range t.parts {
		used := len(dst) - start
		if p.ph == nil {
			if used+len(p.literal) > budget {
				return tooLarge()
			}
			dst = append(dst, p.literal...)
			continue
		}

		ph := p.ph
		phErr := func(reason RenderReason) *RenderError {
			return &RenderError{Reason: reason, Source: ph.source, Name: ph.name, Filter: ph.filter}
		}
		value, ok := lookup(v, ph)
		if !ok {
			return fail(phErr(ReasonMissing))
		}
		// Text, header and JSON string contexts write at least len(value)
		// bytes, so this is a safe early check; a converted value may be
		// shorter than its input ("-0042"), so it is checked after.
		if used+len(value) > budget && ph.ctx != ctxJSONValue {
			return tooLarge()
		}

		switch ph.ctx {
		case ctxJSONString:
			// Escaping may grow a value up to maxEscapeGrowth times; when
			// that could exceed the budget, measure it exactly first, so a
			// failing render never appends past the budget (ADR-005).
			if used+maxEscapeGrowth*len(value) > budget && used+escapedJSONLen(value) > budget {
				return tooLarge()
			}
			dst = appendJSONString(dst, value)
		case ctxJSONValue:
			var converted bool
			if dst, converted = appendConverted(dst, value, ph.filter); !converted {
				return fail(phErr(ReasonConversion))
			}
		case ctxHeader:
			if strings.ContainsAny(value, "\r\n\x00") {
				return fail(phErr(ReasonForbiddenChar))
			}
			dst = append(dst, value...)
		default:
			dst = append(dst, value...)
		}
		if len(dst)-start > budget {
			return tooLarge()
		}
	}
	return dst, nil
}

// maxEscapeGrowth is the largest number of output bytes appendJSONString
// writes per input byte: a control byte becomes a six-byte escape.
const maxEscapeGrowth = 6

// escapedJSONLen returns len(appendJSONString(nil, s)) without writing it.
func escapedJSONLen(s string) int {
	n := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch {
			case c >= 0x20 && c != '"' && c != '\\':
				n++
			case c == '"' || c == '\\' || c == '\n' || c == '\r' || c == '\t':
				n += 2
			default:
				n += maxEscapeGrowth
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1, r == '\u2028', r == '\u2029':
			n += maxEscapeGrowth
		default:
			n += size
		}
		i += size
	}
	return n
}

// lookup reads the placeholder's value from v. When the request does not
// carry it, the placeholder's default is the value, so it is escaped,
// converted, checked and budgeted exactly like a received value
// (template-defaults ADR-002). A value that is present, even empty, always
// wins over the default.
func lookup(v Values, ph *placeholder) (string, bool) {
	var (
		value string
		ok    bool
	)
	switch ph.source {
	case SourcePath:
		value, ok = v.PathParam(ph.lookup)
	case SourceQuery:
		value, ok = v.FirstQuery(ph.lookup)
	case SourceHeader:
		value, ok = v.FirstHeader(ph.lookup)
	}
	if !ok && ph.hasDefault {
		return ph.def, true
	}
	return value, ok
}
