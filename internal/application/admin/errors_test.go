package admin

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// covers: FR-015, FR-012
func TestQueryError_DirectAndWrapped_MatchesErrInvalidQueryAndNamesParam(t *testing.T) {
	var err error = &QueryError{Param: "limit", Reason: "must be between 1 and 500"}

	for name, e := range map[string]error{
		"direct":  err,
		"wrapped": fmt.Errorf("listing mocks: %w", err),
	} {
		t.Run(name, func(t *testing.T) {
			if !errors.Is(e, ErrInvalidQuery) {
				t.Fatalf("errors.Is(%v, ErrInvalidQuery) = false, want true", e)
			}
			var qe *QueryError
			if !errors.As(e, &qe) || qe.Param != "limit" {
				t.Fatalf("errors.As gave %+v, want Param limit", qe)
			}
			if msg := e.Error(); !strings.Contains(msg, "limit") || !strings.Contains(msg, "between 1 and 500") {
				t.Errorf("Error() = %q, want the parameter and the reason", msg)
			}
		})
	}
}

// covers: FR-015
func TestQueryError_OtherSentinels_DoNotMatch(t *testing.T) {
	err := &QueryError{Param: "cursor", Reason: "invalid"}
	if errors.Is(err, errors.New("invalid query")) {
		t.Error("QueryError matched an unrelated error with the same text")
	}
}
