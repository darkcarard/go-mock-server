package mock

import "strings"

// Signature identifies a mock's match rules: namespace, method, path shape
// (parameter names ignored) and canonical criteria. Two mocks with the same
// signature are duplicates. It is comparable and usable as a map key; its
// format is internal and always recomputed from a definition.
type Signature string

// Separators of the canonical signature form. Every component is escaped so
// that it cannot contain them, which keeps the encoding injective.
const (
	sigFieldSep     = '\x00' // between namespace, method, shape and criteria
	sigCriterionSep = '\x1f' // between criteria
	sigKeyValueSep  = '='    // between a criterion's name and value
)

var sigEscaper = strings.NewReplacer(
	`\`, `\\`,
	"\x00", `\0`,
	"\x1f", `\u`,
	"=", `\=`,
)

// computeSignature builds the canonical signature of a mock. Criteria are
// already canonical (lower-cased header names, sorted), so declaration
// order and header name case do not change the result.
func computeSignature(ns Namespace, m Method, path PathTemplate, c Criteria) Signature {
	var b strings.Builder
	b.WriteString(sigEscaper.Replace(string(ns)))
	b.WriteByte(sigFieldSep)
	b.WriteString(sigEscaper.Replace(string(m)))
	b.WriteByte(sigFieldSep)
	b.WriteString(sigEscaper.Replace(path.Shape()))
	b.WriteByte(sigFieldSep)

	first := true
	write := func(prefix string, list []Criterion) {
		for _, cr := range list {
			if !first {
				b.WriteByte(sigCriterionSep)
			}
			first = false
			b.WriteString(prefix)
			b.WriteString(sigEscaper.Replace(cr.Name))
			b.WriteByte(sigKeyValueSep)
			b.WriteString(sigEscaper.Replace(cr.Value))
		}
	}
	write("h:", c.headers)
	write("q:", c.query)
	return Signature(b.String())
}
