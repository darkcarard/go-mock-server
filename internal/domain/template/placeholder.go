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
)

// parsePlaceholder parses the text between {{ and }}: a source, a ".", a name
// and an optional "|" followed by one filter, with optional spaces around
// the reference, the "|" and the filter. It returns the placeholder, with
// ctx left at its zero value for the caller to set, or a non-empty reason
// when the text is not a valid placeholder.
//
// The text is split on "|" before the name is validated, so a name can never
// contain "|". This matters only for headers: "|" is a valid RFC 9110 token
// character, but a header whose name contains it cannot be referenced.
func parsePlaceholder(inner string) (placeholder, string) {
	fields := strings.Split(inner, "|")
	if len(fields) > 2 {
		return placeholder{}, reasonOneFilter
	}

	ref := trimSpaces(fields[0])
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

	filter := FilterNone
	if len(fields) == 2 {
		switch f := trimSpaces(fields[1]); f {
		case "int":
			filter = FilterInt
		case "float":
			filter = FilterFloat
		case "bool":
			filter = FilterBool
		default:
			return placeholder{}, reasonUnknownFilter + strconv.Quote(f)
		}
	}

	lookup := name
	if src == SourceHeader {
		lookup = strings.ToLower(name)
	}
	return placeholder{source: src, name: name, lookup: lookup, filter: filter}, ""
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
