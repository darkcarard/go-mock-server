package mock

import "testing"

// covers: AC-007
func TestParseMethod_AnyCase_ReturnsUpperCase(t *testing.T) {
	tests := []struct {
		in   string
		want Method
	}{
		{in: "get", want: MethodGet},
		{in: "GET", want: MethodGet},
		{in: "Head", want: MethodHead},
		{in: "post", want: MethodPost},
		{in: "put", want: MethodPut},
		{in: "pAtCh", want: MethodPatch},
		{in: "delete", want: MethodDelete},
		{in: "options", want: MethodOptions},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, ferr := ParseMethod(tt.in)
			if ferr != nil {
				t.Fatalf("ParseMethod(%q) error = %v", tt.in, ferr)
			}
			if got != tt.want {
				t.Fatalf("ParseMethod(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// covers: AC-008
func TestParseMethod_MissingOrUnsupported_RejectedOnMethodField(t *testing.T) {
	for _, in := range []string{"", "FETCH", "CONNECT", "TRACE", " GET"} {
		t.Run(in, func(t *testing.T) {
			got, ferr := ParseMethod(in)
			if ferr == nil {
				t.Fatalf("ParseMethod(%q) = %q, want error", in, got)
			}
			if ferr.Field != "method" {
				t.Fatalf("ParseMethod(%q) field = %q, want method", in, ferr.Field)
			}
		})
	}
}
