package template

import (
	"strconv"
	"strings"
)

// Problem reasons reported by parsePlaceholder.
const (
	reasonMissingName    = "missing name"
	reasonInvalidName    = "invalid name"
	reasonOneFilter      = "only one filter is allowed"
	reasonUnknownSource  = "unknown source "
	reasonUnknownFilter  = "unknown filter "
	reasonUnclosed       = "unclosed placeholder"
	reasonUnknownPathArg = "unknown path parameter "

	reasonDefaultForm        = "a default must be written default:'value'"
	reasonDefaultUnclosed    = "unclosed default value"
	reasonDefaultTrailing    = "unexpected text after the default"
	reasonOneDefault         = "only one default is allowed"
	reasonDefaultAfterFilter = "the default must come before the type filter"
	reasonDefaultDelimiters  = `a default must not contain "{{" or "}}"`
	reasonDefaultOnPath      = "path placeholders cannot have a default"
	reasonDefaultNotValid    = "the default is not a valid "
)

// defaultKeyword starts a default slot: default:'value'.
const defaultKeyword = "default"

// parsePlaceholder parses the text between {{ and }}: a source, a ".", a
// name, then an optional default slot and an optional type filter slot,
// each introduced by "|" (ADR-001). Spaces are allowed around the reference,
// each "|", the filter, and the ":" of a default. It returns the
// placeholder, with ctx left at its zero value for the caller to set, or a
// non-empty reason when the text is not a valid placeholder.
//
// The text is scanned left to right rather than split on "|", because a
// default literal may contain "|". The reference ends at the first "|", so a
// name can never contain "|". This matters only for headers: "|" is a valid
// RFC 9110 token character, but a header whose name contains it cannot be
// referenced.
//
// A default is checked here as far as it can be without knowing where the
// placeholder is used: it must not contain "{{" or "}}", must not be on a
// path placeholder, and must convert under the placeholder's type filter
// (ADR-003).
func parsePlaceholder(inner string) (placeholder, string) {
	refText, rest, more := strings.Cut(inner, "|")
	ph, reason := parseReference(trimSpaces(refText))
	if reason != "" {
		return placeholder{}, reason
	}

	for more {
		slot := strings.TrimLeft(rest, " ")
		if isDefaultSlot(slot) {
			switch {
			case ph.filter != FilterNone:
				return placeholder{}, reasonDefaultAfterFilter
			case ph.hasDefault:
				return placeholder{}, reasonOneDefault
			}
			literal, after, reason := parseDefault(slot[len(defaultKeyword):])
			if reason != "" {
				return placeholder{}, reason
			}
			ph.def, ph.hasDefault = literal, true
			after = strings.TrimLeft(after, " ")
			if after == "" {
				break
			}
			if after[0] != '|' {
				return placeholder{}, reasonDefaultTrailing
			}
			rest = after[1:]
			continue
		}

		var filterText string
		filterText, rest, more = strings.Cut(rest, "|")
		if ph.filter != FilterNone {
			return placeholder{}, reasonOneFilter
		}
		switch f := trimSpaces(filterText); f {
		case "int":
			ph.filter = FilterInt
		case "float":
			ph.filter = FilterFloat
		case "bool":
			ph.filter = FilterBool
		default:
			return placeholder{}, reasonUnknownFilter + strconv.Quote(f)
		}
	}

	if ph.hasDefault {
		if ph.source == SourcePath {
			return placeholder{}, reasonDefaultOnPath
		}
		if ph.filter != FilterNone {
			if _, ok := appendConverted(nil, ph.def, ph.filter); !ok {
				return placeholder{}, reasonDefaultNotValid + ph.filter.String()
			}
		}
	}
	return ph, ""
}

// parseReference parses "source.name" (already trimmed).
func parseReference(ref string) (placeholder, string) {
	srcText, name, _ := strings.Cut(ref, ".")
	var src Source
	switch srcText {
	case "path":
		src = SourcePath
	case "query":
		src = SourceQuery
	case "header":
		src = SourceHeader
	default:
		return placeholder{}, reasonUnknownSource + strconv.Quote(srcText)
	}
	if name == "" {
		return placeholder{}, reasonMissingName
	}
	if !validName(src, name) {
		return placeholder{}, reasonInvalidName
	}
	lookup := name
	if src == SourceHeader {
		lookup = strings.ToLower(name)
	}
	return placeholder{source: src, name: name, lookup: lookup}, ""
}

// isDefaultSlot reports whether a filter slot, with leading spaces removed,
// is a default: the keyword followed by the end, a space, a ":", a quote or
// the "|" of the next slot.
// Any other word, such as "defaults", is an unknown filter.
func isDefaultSlot(slot string) bool {
	if !strings.HasPrefix(slot, defaultKeyword) {
		return false
	}
	rest := slot[len(defaultKeyword):]
	return rest == "" || strings.IndexByte(" :'|", rest[0]) >= 0
}

// parseDefault parses the text after the default keyword: optional spaces,
// ":", optional spaces and a literal in single quotes. It returns the
// literal, the text after its closing quote, and a reason on failure.
func parseDefault(s string) (literal, after, reason string) {
	s = strings.TrimLeft(s, " ")
	if !strings.HasPrefix(s, ":") {
		return "", "", reasonDefaultForm
	}
	s = strings.TrimLeft(s[1:], " ")
	if !strings.HasPrefix(s, "'") {
		return "", "", reasonDefaultForm
	}
	end := strings.IndexByte(s[1:], '\'')
	if end < 0 {
		return "", "", reasonDefaultUnclosed
	}
	literal = s[1 : 1+end]
	if strings.Contains(literal, "{{") || strings.Contains(literal, "}}") {
		return "", "", reasonDefaultDelimiters
	}
	return literal, s[1+end+1:], ""
}

func trimSpaces(s string) string { return strings.Trim(s, " ") }

// validName reports whether name is valid for the source: a path parameter
// name (a letter or "_" followed by letters, digits or "_"), an RFC 9110
// token for a header, and any bytes other than space, "|", "{" and "}" for a
// query parameter.
func validName(src Source, name string) bool {
	for i := 0; i < len(name); i++ {
		c := name[i]
		var ok bool
		switch src {
		case SourcePath:
			ok = isLetter(c) || c == '_' || i > 0 && isDigit(c)
		case SourceHeader:
			ok = isTChar(c)
		default:
			ok = c != ' ' && c != '|' && c != '{' && c != '}'
		}
		if !ok {
			return false
		}
	}
	return name != ""
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// isTChar reports whether c is an RFC 9110 token character.
func isTChar(c byte) bool {
	return isLetter(c) || isDigit(c) || strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0
}
