package template

import "strconv"

// appendConverted appends value converted by the type filter f to dst, as a
// bare JSON number or boolean, and reports whether the conversion succeeded
// (FR-006). On failure dst is returned unchanged.
//
//   - int: an optional "-" followed by decimal digits, within the signed
//     64-bit range; the output is normalized ("-0042" becomes "-42").
//   - float: a finite number in JSON number notation; the output is the
//     value as received, so no precision is lost (ADR-004).
//   - bool: exactly "true" or "false".
func appendConverted(dst []byte, value string, f Filter) ([]byte, bool) {
	switch f {
	case FilterInt:
		if !isIntText(value) {
			return dst, false
		}
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return dst, false
		}
		return strconv.AppendInt(dst, n, 10), true
	case FilterFloat:
		if !isJSONNumber(value) {
			return dst, false
		}
		if _, err := strconv.ParseFloat(value, 64); err != nil {
			return dst, false
		}
		return append(dst, value...), true
	case FilterBool:
		if value != "true" && value != "false" {
			return dst, false
		}
		return append(dst, value...), true
	default:
		return dst, false
	}
}

// isIntText reports whether s is an optional "-" followed by one or more
// decimal digits. strconv.ParseInt alone would also accept a leading "+", so
// the shape is checked first.
func isIntText(s string) bool {
	if len(s) > 0 && s[0] == '-' {
		s = s[1:]
	}
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isDigit(s[i]) {
			return false
		}
	}
	return true
}

// isJSONNumber reports whether s follows the JSON number grammar:
// -? (0 | [1-9][0-9]*) (. [0-9]+)? ([eE] [+-]? [0-9]+)?
func isJSONNumber(s string) bool {
	i := 0
	if i < len(s) && s[i] == '-' {
		i++
	}
	switch {
	case i < len(s) && s[i] == '0':
		i++
	case i < len(s) && s[i] >= '1' && s[i] <= '9':
		for i < len(s) && isDigit(s[i]) {
			i++
		}
	default:
		return false
	}
	if i < len(s) && s[i] == '.' {
		i++
		start := i
		for i < len(s) && isDigit(s[i]) {
			i++
		}
		if i == start {
			return false
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		start := i
		for i < len(s) && isDigit(s[i]) {
			i++
		}
		if i == start {
			return false
		}
	}
	return i == len(s)
}
