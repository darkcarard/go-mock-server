package mock

import (
	"slices"
	"strconv"
	"strings"
)

// Criterion requires a request header or query parameter to carry an exact
// value.
type Criterion struct {
	Name  string
	Value string
}

// RequestAttributes is what a Data Plane adapter exposes about a request for
// criteria evaluation. Both methods return only the first value when the
// request carries several.
type RequestAttributes interface {
	// FirstHeader returns the first value of the header whose lower-cased
	// name is lowerName.
	FirstHeader(lowerName string) (string, bool)
	// FirstQuery returns the first value of the query parameter name,
	// compared case-sensitively.
	FirstQuery(name string) (string, bool)
}

// Criteria is the canonical set of header and query criteria of a mock.
// Header names are lower-cased; both lists are sorted by name and hold
// unique names. The zero value has no criteria.
type Criteria struct {
	headers []Criterion
	query   []Criterion
}

// ParseCriteria validates and canonicalizes the header and query criteria of
// a definition. It reports every failure: an empty name, a header name
// declared twice in any letter case, a query name declared twice, and more
// criteria in total than lim.MaxCriteria.
func ParseCriteria(headers, query []Criterion, lim Limits) (Criteria, []FieldError) {
	var errs []FieldError

	if total := len(headers) + len(query); total > lim.MaxCriteria {
		errs = append(errs, FieldError{
			Field:  "criteria",
			Reason: "declares " + strconv.Itoa(total) + " criteria; the maximum is " + strconv.Itoa(lim.MaxCriteria),
		})
	}

	h, herrs := canonicalCriteria("headers", headers, strings.ToLower)
	q, qerrs := canonicalCriteria("query", query, func(s string) string { return s })
	errs = append(errs, herrs...)
	errs = append(errs, qerrs...)
	if len(errs) > 0 {
		return Criteria{}, errs
	}
	return Criteria{headers: h, query: q}, nil
}

func canonicalCriteria(field string, in []Criterion, key func(string) string) ([]Criterion, []FieldError) {
	if len(in) == 0 {
		return nil, nil
	}
	var errs []FieldError
	out := make([]Criterion, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, c := range in {
		if c.Name == "" {
			errs = append(errs, FieldError{Field: field + "[]", Reason: "name is required"})
			continue
		}
		k := key(c.Name)
		if seen[k] {
			errs = append(errs, FieldError{Field: field + "[" + c.Name + "]", Reason: "is declared more than once"})
			continue
		}
		seen[k] = true
		out = append(out, Criterion{Name: k, Value: c.Value})
	}
	slices.SortFunc(out, func(a, b Criterion) int { return strings.Compare(a.Name, b.Name) })
	return out, errs
}

// Len returns the total number of criteria, headers and query combined.
func (c Criteria) Len() int { return len(c.headers) + len(c.query) }

// Headers returns a copy of the header criteria, with lower-cased names,
// sorted by name.
func (c Criteria) Headers() []Criterion { return slices.Clone(c.headers) }

// Query returns a copy of the query criteria, sorted by name.
func (c Criteria) Query() []Criterion { return slices.Clone(c.query) }

// Satisfied reports whether the request satisfies every criterion. Only the
// first value of a header or query parameter is compared, and values are
// compared case-sensitively. A nil attrs satisfies only empty criteria.
func (c Criteria) Satisfied(attrs RequestAttributes) bool {
	if c.Len() == 0 {
		return true
	}
	if attrs == nil {
		return false
	}
	for _, h := range c.headers {
		if v, ok := attrs.FirstHeader(h.Name); !ok || v != h.Value {
			return false
		}
	}
	for _, q := range c.query {
		if v, ok := attrs.FirstQuery(q.Name); !ok || v != q.Value {
			return false
		}
	}
	return true
}

// Excludes reports whether no request can satisfy both c and other: they
// declare a criterion on the same header or query name with different
// values.
func (c Criteria) Excludes(other Criteria) bool {
	return conflictingValue(c.headers, other.headers) || conflictingValue(c.query, other.query)
}

// conflictingValue walks two name-sorted lists and reports whether a name
// appears in both with different values.
func conflictingValue(a, b []Criterion) bool {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch cmp := strings.Compare(a[i].Name, b[j].Name); {
		case cmp < 0:
			i++
		case cmp > 0:
			j++
		default:
			if a[i].Value != b[j].Value {
				return true
			}
			i++
			j++
		}
	}
	return false
}
