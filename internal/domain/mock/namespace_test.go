package mock

import (
	"strings"
	"testing"
)

func strPtr(s string) *string { return &s }

// covers: AC-004
func TestParseNamespace_Nil_ReturnsDefault(t *testing.T) {
	got, ferr := ParseNamespace(nil)
	if ferr != nil {
		t.Fatalf("ParseNamespace(nil) error = %v", ferr)
	}
	if got != DefaultNamespace {
		t.Fatalf("ParseNamespace(nil) = %q, want %q", got, "default")
	}
}

// covers: AC-005
func TestParseNamespace_ValidNames_Accepted(t *testing.T) {
	for _, in := range []string{"suite-42", "default", "a", "0", "a-b-c", strings.Repeat("a", 63)} {
		t.Run(in, func(t *testing.T) {
			got, ferr := ParseNamespace(strPtr(in))
			if ferr != nil {
				t.Fatalf("ParseNamespace(%q) error = %v", in, ferr)
			}
			if got != Namespace(in) {
				t.Fatalf("ParseNamespace(%q) = %q", in, got)
			}
		})
	}
}

// covers: AC-006
func TestParseNamespace_InvalidNames_RejectedOnNamespaceField(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{name: "uppercase and underscore", in: "Suite_42"},
		{name: "leading dash", in: "-suite"},
		{name: "trailing dash", in: "suite-"},
		{name: "empty", in: ""},
		{name: "64 characters", in: strings.Repeat("a", 64)},
		{name: "dot", in: "suite.a"},
		{name: "space", in: "suite a"},
		{name: "non ascii", in: "suíte"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ferr := ParseNamespace(strPtr(tt.in))
			if ferr == nil {
				t.Fatalf("ParseNamespace(%q) = %q, want error", tt.in, got)
			}
			if ferr.Field != "namespace" {
				t.Fatalf("ParseNamespace(%q) field = %q, want namespace", tt.in, ferr.Field)
			}
		})
	}
}
