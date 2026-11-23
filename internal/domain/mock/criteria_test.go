package mock

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// fakeRequest implements RequestAttributes over multi-valued maps and returns
// only the first value, as a Data Plane adapter does.
type fakeRequest struct {
	headers map[string][]string // keyed by lower-cased name
	query   map[string][]string
}

func (r fakeRequest) FirstHeader(lowerName string) (string, bool) {
	v := r.headers[lowerName]
	if len(v) == 0 {
		return "", false
	}
	return v[0], true
}

func (r fakeRequest) FirstQuery(name string) (string, bool) {
	v := r.query[name]
	if len(v) == 0 {
		return "", false
	}
	return v[0], true
}

var testLimits = Limits{
	MaxDelayMs:         30000,
	MaxTTLSeconds:      86400,
	MaxTemplateBytes:   64 << 10,
	MaxCriteria:        16,
	MaxResponseHeaders: 32,
}

func mustParseCriteria(t *testing.T, headers, query []Criterion) Criteria {
	t.Helper()
	c, errs := ParseCriteria(headers, query, testLimits)
	if errs != nil {
		t.Fatalf("ParseCriteria() errors = %v", errs)
	}
	return c
}

// covers: AC-013, AC-014
func TestCriteria_Satisfied_HeaderCriterion(t *testing.T) {
	c := mustParseCriteria(t, []Criterion{{Name: "X-Env", Value: "prod"}}, nil)
	tests := []struct {
		name    string
		headers map[string][]string
		want    bool
	}{
		{name: "lowercase name same value", headers: map[string][]string{"x-env": {"prod"}}, want: true},
		{name: "value differs in case", headers: map[string][]string{"x-env": {"Prod"}}},
		{name: "header missing", headers: map[string][]string{"x-other": {"prod"}}},
		{name: "no headers"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := c.Satisfied(fakeRequest{headers: tt.headers}); got != tt.want {
				t.Fatalf("Satisfied() = %v, want %v", got, tt.want)
			}
		})
	}
}

// covers: AC-015
func TestCriteria_Satisfied_QueryCriterion(t *testing.T) {
	c := mustParseCriteria(t, nil, []Criterion{{Name: "page", Value: "1"}})
	tests := []struct {
		name  string
		query map[string][]string
		want  bool
	}{
		{name: "?page=1", query: map[string][]string{"page": {"1"}}, want: true},
		{name: "?Page=1", query: map[string][]string{"Page": {"1"}}},
		{name: "?page=2", query: map[string][]string{"page": {"2"}}},
		{name: "no query"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := c.Satisfied(fakeRequest{query: tt.query}); got != tt.want {
				t.Fatalf("Satisfied() = %v, want %v", got, tt.want)
			}
		})
	}
}

// covers: AC-016
func TestCriteria_Satisfied_SeveralValues_ComparesFirstOnly(t *testing.T) {
	c := mustParseCriteria(t, []Criterion{{Name: "X-Env", Value: "prod"}}, []Criterion{{Name: "page", Value: "1"}})
	tests := []struct {
		name string
		req  fakeRequest
		want bool
	}{
		{
			name: "first values match",
			req:  fakeRequest{headers: map[string][]string{"x-env": {"prod", "staging"}}, query: map[string][]string{"page": {"1", "2"}}},
			want: true,
		},
		{
			name: "header matches only on second value",
			req:  fakeRequest{headers: map[string][]string{"x-env": {"staging", "prod"}}, query: map[string][]string{"page": {"1"}}},
		},
		{
			name: "query matches only on second value",
			req:  fakeRequest{headers: map[string][]string{"x-env": {"prod"}}, query: map[string][]string{"page": {"2", "1"}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := c.Satisfied(tt.req); got != tt.want {
				t.Fatalf("Satisfied() = %v, want %v", got, tt.want)
			}
		})
	}
}

// covers: FR-005
func TestCriteria_Satisfied_NoCriteria_AlwaysTrue(t *testing.T) {
	var c Criteria
	if !c.Satisfied(nil) || !c.Satisfied(fakeRequest{}) {
		t.Fatalf("empty criteria must be satisfied by any request")
	}
	if mustParseCriteria(t, []Criterion{{Name: "X-Env", Value: "prod"}}, nil).Satisfied(nil) {
		t.Fatalf("non-empty criteria satisfied by a nil request")
	}
}

// covers: AC-017
func TestParseCriteria_DuplicateNames_RejectedNamingCriterion(t *testing.T) {
	tests := []struct {
		name    string
		headers []Criterion
		query   []Criterion
		field   string
	}{
		{
			name:    "header same case",
			headers: []Criterion{{Name: "X-Env", Value: "a"}, {Name: "X-Env", Value: "b"}},
			field:   "headers[X-Env]",
		},
		{
			name:    "header different case",
			headers: []Criterion{{Name: "X-Env", Value: "a"}, {Name: "x-env", Value: "a"}},
			field:   "headers[x-env]",
		},
		{
			name:  "query",
			query: []Criterion{{Name: "page", Value: "1"}, {Name: "page", Value: "2"}},
			field: "query[page]",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs := ParseCriteria(tt.headers, tt.query, testLimits)
			if len(errs) != 1 || errs[0].Field != tt.field {
				t.Fatalf("ParseCriteria() errors = %v, want one error on %s", errs, tt.field)
			}
		})
	}
}

// covers: AC-017
func TestParseCriteria_QueryNamesDifferentCase_AreDistinct(t *testing.T) {
	c := mustParseCriteria(t, nil, []Criterion{{Name: "page", Value: "1"}, {Name: "Page", Value: "1"}})
	if c.Len() != 2 {
		t.Fatalf("Len() = %d, want 2", c.Len())
	}
}

// covers: FR-005
func TestParseCriteria_EmptyName_Rejected(t *testing.T) {
	_, errs := ParseCriteria([]Criterion{{Name: "", Value: "x"}}, []Criterion{{Name: "", Value: "y"}}, testLimits)
	if len(errs) != 2 || errs[0].Field != "headers[]" || errs[1].Field != "query[]" {
		t.Fatalf("ParseCriteria() errors = %v, want headers[] and query[]", errs)
	}
}

// covers: AC-045
func TestParseCriteria_OverMaximum_RejectedOnCriteriaField(t *testing.T) {
	headers := make([]Criterion, 0, 9)
	for i := range 9 {
		headers = append(headers, Criterion{Name: "X-H" + strconv.Itoa(i), Value: "v"})
	}
	query := make([]Criterion, 0, 8)
	for i := range 8 {
		query = append(query, Criterion{Name: "q" + strconv.Itoa(i), Value: "v"})
	}

	_, errs := ParseCriteria(headers, query, testLimits)
	if len(errs) != 1 || errs[0].Field != "criteria" || !strings.Contains(errs[0].Reason, "17") {
		t.Fatalf("ParseCriteria(17 criteria) errors = %v, want one error on criteria", errs)
	}

	c, errs := ParseCriteria(headers[:8], query, testLimits)
	if errs != nil || c.Len() != 16 {
		t.Fatalf("ParseCriteria(16 criteria) = %d criteria, %v; want 16, nil", c.Len(), errs)
	}
}

// covers: FR-005
func TestParseCriteria_Canonical_LowercasesHeaderNamesAndSorts(t *testing.T) {
	headers := []Criterion{{Name: "X-Zeta", Value: "1"}, {Name: "X-Alpha", Value: "2"}}
	query := []Criterion{{Name: "b", Value: "1"}, {Name: "A", Value: "2"}}
	c := mustParseCriteria(t, headers, query)

	wantH := []Criterion{{Name: "x-alpha", Value: "2"}, {Name: "x-zeta", Value: "1"}}
	wantQ := []Criterion{{Name: "A", Value: "2"}, {Name: "b", Value: "1"}}
	if !reflect.DeepEqual(c.Headers(), wantH) || !reflect.DeepEqual(c.Query(), wantQ) {
		t.Fatalf("Headers() = %v, Query() = %v; want %v, %v", c.Headers(), c.Query(), wantH, wantQ)
	}

	headers[0].Name = "mutated"
	c.Headers()[0].Value = "mutated"
	if !reflect.DeepEqual(c.Headers(), wantH) {
		t.Fatalf("Criteria shares memory with its input or its getters")
	}
}

// covers: FR-008
func TestCriteria_Excludes_SameNameDifferentValueOnly(t *testing.T) {
	h := func(pairs ...string) []Criterion {
		var out []Criterion
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, Criterion{Name: pairs[i], Value: pairs[i+1]})
		}
		return out
	}
	tests := []struct {
		name         string
		aH, aQ       []Criterion
		bH, bQ       []Criterion
		wantExcludes bool
	}{
		{name: "same header different value", aH: h("X-Env", "prod"), bH: h("X-Env", "staging"), wantExcludes: true},
		{name: "header name case ignored", aH: h("X-Env", "prod"), bH: h("x-env", "staging"), wantExcludes: true},
		{name: "same header same value", aH: h("X-Env", "prod"), bH: h("X-Env", "prod")},
		{name: "header vs query", aH: h("X-Env", "prod"), bQ: h("page", "1")},
		{name: "disjoint headers", aH: h("X-Env", "prod"), bH: h("X-Team", "a")},
		{name: "same query different value", aQ: h("page", "1"), bQ: h("page", "2"), wantExcludes: true},
		{name: "query name case matters", aQ: h("page", "1"), bQ: h("Page", "2")},
		{name: "one shared conflict among many", aH: h("A", "1", "B", "2"), bH: h("B", "3", "C", "4"), wantExcludes: true},
		{name: "both empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := mustParseCriteria(t, tt.aH, tt.aQ)
			b := mustParseCriteria(t, tt.bH, tt.bQ)
			if got := a.Excludes(b); got != tt.wantExcludes {
				t.Fatalf("a.Excludes(b) = %v, want %v", got, tt.wantExcludes)
			}
			if got := b.Excludes(a); got != tt.wantExcludes {
				t.Fatalf("b.Excludes(a) = %v, want %v (must be symmetric)", got, tt.wantExcludes)
			}
		})
	}
}
