package auth

import (
	"errors"
	"strings"
	"testing"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// covers: FR-012
func TestDeniedError_Unwrap_MatchesKind(t *testing.T) {
	const id = mock.ID("6f1c2a9e-1b2c-4d3e-8f40-123456789abc")
	tests := []struct {
		name string
		kind error
	}{
		{"forbidden", ErrForbidden},
		{"locked", ErrMockLocked},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var err error = &DeniedError{Kind: tt.kind, MockID: id}
			if !errors.Is(err, tt.kind) {
				t.Fatalf("errors.Is(%v, %v) = false", err, tt.kind)
			}
			if !strings.Contains(err.Error(), string(id)) {
				t.Fatalf("Error() = %q, want it to name %s", err.Error(), id)
			}
			var denied *DeniedError
			if !errors.As(err, &denied) || denied.MockID != id {
				t.Fatalf("errors.As did not recover the mock ID")
			}
		})
	}
}

func TestDeniedError_NilKind_DoesNotPanic(t *testing.T) {
	err := &DeniedError{MockID: "x"}
	if got := err.Error(); got != "access denied: mock x" {
		t.Fatalf("Error() = %q", got)
	}
	if errors.Is(err, ErrForbidden) || errors.Is(err, ErrMockLocked) {
		t.Fatal("a nil Kind must not match any sentinel")
	}
}

// covers: FR-002
func TestConfigError_Error_ListsProblemsInOrder(t *testing.T) {
	err := &ConfigError{Problems: []EntryProblem{
		{Index: -1, Reason: "at least one key is required"},
		{Index: 0, Identity: "alice", Reason: "unknown role"},
		{Index: 3, Identity: "", Reason: "identity is required"},
	}}
	want := `invalid admin key configuration: admin_keys: at least one key is required; ` +
		`admin_keys[0] (identity "alice"): unknown role; ` +
		`admin_keys[3] (identity ""): identity is required`
	if got := err.Error(); got != want {
		t.Fatalf("Error() =\n%q\nwant\n%q", got, want)
	}
}

func TestConfigError_NoProblems_GenericMessage(t *testing.T) {
	if got := (&ConfigError{}).Error(); got != "invalid admin key configuration" {
		t.Fatalf("Error() = %q", got)
	}
}
