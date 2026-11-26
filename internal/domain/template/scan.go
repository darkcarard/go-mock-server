package template

// stringToken is a JSON string token: src[start:end] spans it, quotes
// included.
type stringToken struct {
	start, end int
	// isKey reports whether the string is an object member name.
	isKey bool
}

// scanJSON returns every string token of src, in order (ADR-003). src must
// be valid JSON (json.Valid); the scanner trusts that and only tracks
// strings, nesting and whether an object expects a member name next.
// Numbers, literals, whitespace and separators are skipped.
func scanJSON(src []byte) []stringToken {
	var (
		tokens []stringToken
		// stack holds one entry per open container: true for an object.
		stack []bool
		// expectKey is true when the innermost object expects a member name.
		expectKey bool
	)
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '{':
			stack = append(stack, true)
			expectKey = true
		case '[':
			stack = append(stack, false)
			expectKey = false
		case '}', ']':
			stack = stack[:len(stack)-1]
			expectKey = false
		case ',':
			expectKey = len(stack) > 0 && stack[len(stack)-1]
		case '"':
			start := i
			for i++; src[i] != '"'; i++ {
				if src[i] == '\\' {
					i++ // skip the escaped byte; \uXXXX digits hold no quote
				}
			}
			tokens = append(tokens, stringToken{start: start, end: i + 1, isKey: expectKey})
			expectKey = false
		}
	}
	return tokens
}
