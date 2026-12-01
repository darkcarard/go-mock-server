package mock

import "testing"

func sigOf(t *testing.T, ns, method, path string, headers, query []Criterion) Signature {
	t.Helper()
	n, ferr := ParseNamespace(&ns)
	if ferr != nil {
		t.Fatalf("ParseNamespace(%q) error = %v", ns, ferr)
	}
	m, ferr := ParseMethod(method)
	if ferr != nil {
		t.Fatalf("ParseMethod(%q) error = %v", method, ferr)
	}
	return computeSignature(n, m, mustParsePath(t, path), mustParseCriteria(t, headers, query))
}

// covers: AC-020
func TestComputeSignature_SameCriteriaDifferentOrderOrCase_Equal(t *testing.T) {
	a := sigOf(t, "default", "GET", "/items",
		[]Criterion{{Name: "X-Env", Value: "prod"}, {Name: "X-Team", Value: "a"}},
		[]Criterion{{Name: "page", Value: "1"}, {Name: "size", Value: "10"}})
	b := sigOf(t, "default", "get", "/items/",
		[]Criterion{{Name: "x-team", Value: "a"}, {Name: "X-ENV", Value: "prod"}},
		[]Criterion{{Name: "size", Value: "10"}, {Name: "page", Value: "1"}})
	if a != b {
		t.Fatalf("signatures differ:\n%q\n%q", a, b)
	}
}

// covers: FR-006
func TestComputeSignature_ParamNamesIgnored_Equal(t *testing.T) {
	a := sigOf(t, "default", "GET", "/users/{id}", nil, nil)
	b := sigOf(t, "default", "GET", "/users/{user_id}", nil, nil)
	if a != b {
		t.Fatalf("signatures differ:\n%q\n%q", a, b)
	}
}

// covers: FR-006
func TestComputeSignature_DifferentRules_Differ(t *testing.T) {
	base := sigOf(t, "default", "GET", "/items", []Criterion{{Name: "X-Env", Value: "prod"}}, nil)
	tests := []struct {
		name string
		sig  Signature
	}{
		{name: "namespace", sig: sigOf(t, "suite-a", "GET", "/items", []Criterion{{Name: "X-Env", Value: "prod"}}, nil)},
		{name: "method", sig: sigOf(t, "default", "POST", "/items", []Criterion{{Name: "X-Env", Value: "prod"}}, nil)},
		{name: "path case", sig: sigOf(t, "default", "GET", "/Items", []Criterion{{Name: "X-Env", Value: "prod"}}, nil)},
		{name: "static vs param", sig: sigOf(t, "default", "GET", "/{items}", []Criterion{{Name: "X-Env", Value: "prod"}}, nil)},
		{name: "header value", sig: sigOf(t, "default", "GET", "/items", []Criterion{{Name: "X-Env", Value: "Prod"}}, nil)},
		{name: "header vs query", sig: sigOf(t, "default", "GET", "/items", nil, []Criterion{{Name: "x-env", Value: "prod"}})},
		{name: "extra criterion", sig: sigOf(t, "default", "GET", "/items", []Criterion{{Name: "X-Env", Value: "prod"}}, []Criterion{{Name: "page", Value: "1"}})},
		{name: "no criteria", sig: sigOf(t, "default", "GET", "/items", nil, nil)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.sig == base {
				t.Fatalf("signature equals the base signature: %q", base)
			}
		})
	}
}

// covers: FR-006
func TestComputeSignature_SeparatorsInValues_DoNotCollide(t *testing.T) {
	tests := []struct {
		name   string
		aH, bH []Criterion
		aQ, bQ []Criterion
	}{
		{
			name: "equals sign moves between name and value",
			aQ:   []Criterion{{Name: "a=b", Value: "c"}},
			bQ:   []Criterion{{Name: "a", Value: "b=c"}},
		},
		{
			name: "criterion separator inside a value",
			aQ:   []Criterion{{Name: "a", Value: "1\x1fq:b=2"}},
			bQ:   []Criterion{{Name: "a", Value: "1"}, {Name: "b", Value: "2"}},
		},
		{
			name: "field separator inside a value",
			aH:   []Criterion{{Name: "x", Value: "1\x00"}},
			bH:   []Criterion{{Name: "x", Value: "1"}},
		},
		{
			name: "escape character inside a value",
			aQ:   []Criterion{{Name: "a", Value: `\=`}},
			bQ:   []Criterion{{Name: `a\`, Value: `=`}},
		},
		{
			name: "query prefix forged in a header value",
			aH:   []Criterion{{Name: "x", Value: "1\x1fq:y=2"}},
			bH:   []Criterion{{Name: "x", Value: "1"}},
			bQ:   []Criterion{{Name: "y", Value: "2"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := sigOf(t, "default", "GET", "/items", tt.aH, tt.aQ)
			b := sigOf(t, "default", "GET", "/items", tt.bH, tt.bQ)
			if a == b {
				t.Fatalf("different criteria collided on %q", a)
			}
		})
	}
}

// covers: FR-006
func TestComputeSignature_SeparatorsInPath_DoNotCollide(t *testing.T) {
	a := sigOf(t, "default", "GET", "/a\x00h:x=1", nil, nil)
	b := sigOf(t, "default", "GET", "/a", []Criterion{{Name: "x", Value: "1"}}, nil)
	if a == b {
		t.Fatalf("a path forged a criterion: %q", a)
	}
}

// covers: data-plane-auth/AC-022
func TestSignature_AuthOnlyDifference_Equal(t *testing.T) {
	plain, err := New(testID, testOwner, validDefinition(), t0, authLimits)
	if err != nil {
		t.Fatal(err)
	}
	protected, err := New(otherID, testOwner, protectedDefinition(), t0, authLimits)
	if err != nil {
		t.Fatal(err)
	}
	if plain.Signature() != protected.Signature() {
		t.Fatalf("signatures differ: %q and %q", plain.Signature(), protected.Signature())
	}
}
