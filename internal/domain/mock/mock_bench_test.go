package mock

import (
	"strconv"
	"strings"
	"testing"
)

// maxSizeDefinition builds a valid definition at every configured maximum of
// lim: a JSON body of exactly MaxTemplateBytes, MaxCriteria criteria split
// between headers and query, and MaxResponseHeaders response headers.
func maxSizeDefinition(lim Limits) Definition {
	const prefix, suffix = `{"payload":"`, `"}`
	body := prefix + strings.Repeat("a", lim.MaxTemplateBytes-len(prefix)-len(suffix)) + suffix

	headers := make([]Criterion, 0, lim.MaxCriteria/2)
	for i := range lim.MaxCriteria / 2 {
		headers = append(headers, Criterion{Name: "X-Match-" + strconv.Itoa(i), Value: "value-" + strconv.Itoa(i)})
	}
	query := make([]Criterion, 0, lim.MaxCriteria-len(headers))
	for i := range lim.MaxCriteria - len(headers) {
		query = append(query, Criterion{Name: "q" + strconv.Itoa(i), Value: strconv.Itoa(i)})
	}
	respHeaders := make([]Header, 0, lim.MaxResponseHeaders)
	for i := range lim.MaxResponseHeaders {
		respHeaders = append(respHeaders, Header{Name: "X-Resp-" + strconv.Itoa(i), Value: "v"})
	}

	ns := "suite-bench"
	return Definition{
		Namespace:       &ns,
		Method:          "POST",
		Path:            "/api/v1/tenants/{tenant}/users/{user_id}/orders/{order_id}",
		Headers:         headers,
		Query:           query,
		StatusCode:      201,
		ResponseHeaders: respHeaders,
		BodyKind:        BodyJSON,
		Body:            []byte(body),
		MinDelayMs:      i64(100),
		MaxDelayMs:      i64(lim.MaxDelayMs),
		TTLSeconds:      i64(lim.MaxTTLSeconds),
	}
}

// BenchmarkNew_MaxSizes measures NFR-001: validating one definition at the
// maximum allowed sizes must take p99 < 100 µs. Run it with
// `go test -run '^$' -bench BenchmarkNew_MaxSizes ./internal/domain/mock`.
//
// covers: NFR-001
func BenchmarkNew_MaxSizes(b *testing.B) {
	def := maxSizeDefinition(testLimits)
	if len(def.Body) != testLimits.MaxTemplateBytes {
		b.Fatalf("body is %d bytes, want %d", len(def.Body), testLimits.MaxTemplateBytes)
	}
	if _, err := New(testID, testOwner, def, t0, testLimits); err != nil {
		b.Fatalf("New() error = %v", err)
	}

	b.ReportAllocs()
	b.SetBytes(int64(len(def.Body)))
	for b.Loop() {
		if _, err := New(testID, testOwner, def, t0, testLimits); err != nil {
			b.Fatal(err)
		}
	}
}

// covers: NFR-001
func TestMaxSizeDefinition_IsValidAtEveryMaximum(t *testing.T) {
	def := maxSizeDefinition(testLimits)
	m, err := New(testID, testOwner, def, t0, testLimits)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if m.Criteria().Len() != testLimits.MaxCriteria || len(m.Response().Headers()) != testLimits.MaxResponseHeaders || len(m.Response().Body()) != testLimits.MaxTemplateBytes {
		t.Fatalf("definition is not at every maximum")
	}
}
