package mock

import (
	"errors"
	"fmt"
	"testing"
)

// covers: mock-domain/FR-013
func TestValidationError_MultipleFields_ListsAllInOrderAndMatchesErrInvalidMock(t *testing.T) {
	fields := []FieldError{
		{Field: "namespace", Reason: "must be lowercase"},
		{Field: "status_code", Reason: "must be between 200 and 599"},
	}
	err := validationError(fields)

	if !errors.Is(err, ErrInvalidMock) {
		t.Fatalf("errors.Is(err, ErrInvalidMock) = false, want true")
	}
	if errors.Is(err, ErrMockAlreadyExists) {
		t.Fatalf("errors.Is(err, ErrMockAlreadyExists) = true, want false")
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("errors.As(err, *ValidationError) = false, want true")
	}
	if len(ve.Fields) != 2 || ve.Fields[0].Field != "namespace" || ve.Fields[1].Field != "status_code" {
		t.Fatalf("Fields = %v, want namespace then status_code", ve.Fields)
	}
	want := "invalid mock: namespace: must be lowercase; status_code: must be between 200 and 599"
	if got := err.Error(); got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}

	fields[0].Field = "mutated"
	if ve.Fields[0].Field != "namespace" {
		t.Fatalf("ValidationError shares its slice with the caller")
	}
}

// covers: mock-domain/FR-013
func TestValidationError_NoFields_ReturnsNil(t *testing.T) {
	if err := validationError(nil); err != nil {
		t.Fatalf("validationError(nil) = %v, want nil", err)
	}
}

// covers: mock-domain/FR-013
func TestValidationError_Wrapped_StillMatchesErrInvalidMock(t *testing.T) {
	err := fmt.Errorf("creating mock: %w", validationError([]FieldError{{Field: "method", Reason: "required"}}))
	if !errors.Is(err, ErrInvalidMock) {
		t.Fatalf("errors.Is(wrapped, ErrInvalidMock) = false, want true")
	}
}

// covers: mock-domain/FR-006, mock-domain/FR-008
func TestConflictError_Kinds_UnwrapToKindAndExposeConflictingID(t *testing.T) {
	tests := []struct {
		name  string
		kind  error
		other error
	}{
		{name: "duplicate", kind: ErrMockAlreadyExists, other: ErrMockAmbiguous},
		{name: "ambiguous", kind: ErrMockAmbiguous, other: ErrMockAlreadyExists},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id := ID("0f8fad5b-d9cb-469f-a165-70867728950e")
			err := fmt.Errorf("registering: %w", &ConflictError{Kind: tt.kind, ConflictingID: id})

			if !errors.Is(err, tt.kind) {
				t.Fatalf("errors.Is(err, %v) = false, want true", tt.kind)
			}
			if errors.Is(err, tt.other) {
				t.Fatalf("errors.Is(err, %v) = true, want false", tt.other)
			}
			if errors.Is(err, ErrInvalidMock) {
				t.Fatalf("errors.Is(err, ErrInvalidMock) = true, want false")
			}
			var ce *ConflictError
			if !errors.As(err, &ce) || ce.ConflictingID != id {
				t.Fatalf("ConflictingID = %v, want %v", ce, id)
			}
		})
	}
}

// covers: mock-domain/FR-006, mock-domain/FR-008
func TestConflictError_NilKind_ErrorDoesNotPanic(t *testing.T) {
	err := &ConflictError{ConflictingID: "0f8fad5b-d9cb-469f-a165-70867728950e"}
	want := "mock conflict: conflicts with mock 0f8fad5b-d9cb-469f-a165-70867728950e"
	if got := err.Error(); got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	if errors.Is(err, ErrMockAlreadyExists) || errors.Is(err, ErrMockAmbiguous) {
		t.Fatalf("a ConflictError with a nil Kind must not match a conflict sentinel")
	}
}

// covers: admin-api/FR-008, admin-api/FR-015
func TestNotFoundError_WrappedValidAndRawIDs_MatchesErrMockNotFoundAndNamesID(t *testing.T) {
	tests := []struct {
		name string
		id   string
	}{
		{name: "valid id", id: "0f8fad5b-d9cb-469f-a165-70867728950e"},
		{name: "raw value", id: "not-an-id"},
		{name: "empty", id: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := fmt.Errorf("getting mock: %w", &NotFoundError{ID: tt.id})

			if !errors.Is(err, ErrMockNotFound) {
				t.Fatalf("errors.Is(err, ErrMockNotFound) = false, want true")
			}
			if errors.Is(err, ErrInvalidMock) || errors.Is(err, ErrMockAlreadyExists) {
				t.Fatalf("a NotFoundError must not match other sentinels")
			}
			var nf *NotFoundError
			if !errors.As(err, &nf) || nf.ID != tt.id {
				t.Fatalf("errors.As ID = %v, want %q", nf, tt.id)
			}
			if want := "mock not found: " + tt.id; nf.Error() != want {
				t.Fatalf("Error() = %q, want %q", nf.Error(), want)
			}
		})
	}
}
