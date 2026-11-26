package template

import (
	"errors"
	"fmt"
	"testing"
)

// The message format for the failures of AC-016, AC-017 and AC-018; the
// render behaviour itself is tested where it happens.
func TestRenderError_Error_NamesPlaceholderWithoutValue(t *testing.T) {
	tests := []struct {
		name string
		err  *RenderError
		want string
	}{
		{"conversion int", &RenderError{Reason: ReasonConversion, Source: SourcePath, Name: "id", Filter: FilterInt, Target: "body"},
			"render failed: body: path.id is not a valid int"},
		{"conversion float", &RenderError{Reason: ReasonConversion, Source: SourceQuery, Name: "p", Filter: FilterFloat, Target: "body"},
			"render failed: body: query.p is not a valid float"},
		{"conversion bool", &RenderError{Reason: ReasonConversion, Source: SourceHeader, Name: "X-Ok", Filter: FilterBool, Target: "body"},
			"render failed: body: header.X-Ok is not a valid bool"},
		{"missing", &RenderError{Reason: ReasonMissing, Source: SourceQuery, Name: "q", Target: "body"},
			"render failed: body: query.q is missing from the request"},
		{"forbidden char", &RenderError{Reason: ReasonForbiddenChar, Source: SourceQuery, Name: "next", Target: "Location"},
			"render failed: header Location: query.next contains a forbidden character (CR, LF or NUL)"},
		{"too large", &RenderError{Reason: ReasonTooLarge, MaxRendered: 1048576},
			"render failed: the rendered response exceeds the maximum rendered size of 1048576 bytes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Fatalf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRenderError_Is_MatchesErrRenderFailedThroughWrapping(t *testing.T) {
	var err error = &RenderError{Reason: ReasonMissing, Source: SourcePath, Name: "id"}
	wrapped := fmt.Errorf("resolving: %w", err)
	if !errors.Is(wrapped, ErrRenderFailed) {
		t.Fatal("errors.Is(wrapped, ErrRenderFailed) = false")
	}
	var re *RenderError
	if !errors.As(wrapped, &re) || re.Name != "id" {
		t.Fatalf("errors.As() = %v, %+v", re != nil, re)
	}
	if errors.Is(err, errors.New("render failed")) {
		t.Fatal("matched an unrelated error with the same text")
	}
}
