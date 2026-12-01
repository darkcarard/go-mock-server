package engine

import (
	"errors"
	"testing"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/domain/template"
)

// authTestLimits are testLimits with a credential maximum.
var authTestLimits = func() mock.Limits {
	l := testLimits
	l.MaxAuthCredentials = 16
	return l
}()

func protectedMock(t *testing.T, auth *mock.AuthDefinition) *mock.Mock {
	t.Helper()
	d := getDef("/orders/{id}", "orders")
	d.Auth = auth
	m, err := mock.New("00000000-0000-4000-8000-000000000020", "bob", d, t0, authTestLimits)
	if err != nil {
		t.Fatalf("mock.New: %v", err)
	}
	return m
}

func rejectionAuth(body string) *mock.AuthDefinition {
	return &mock.AuthDefinition{
		Scheme:      "bearer",
		Credentials: []string{"t1"},
		Unauthorized: &mock.ResponseDefinition{
			StatusCode: 403,
			Headers:    []mock.Header{{Name: "WWW-Authenticate", Value: `Bearer error="invalid_token"`}},
			BodyKind:   mock.BodyJSON,
			Body:       []byte(body),
		},
	}
}

// covers: data-plane-auth/AC-004
func TestAuthorize_UnprotectedMock_AlwaysAllowed(t *testing.T) {
	svc, m := renderFixture(t, getDef("/orders", "orders"), 1<<20)
	for name, a := range map[string]mock.RequestAttributes{"no attributes": nil, "no credential": attrs{}} {
		if !svc.Authorize(Match{Mock: m}, a) {
			t.Fatalf("%s: Authorize() = false for an unprotected mock", name)
		}
	}
}

func TestAuthorize_ProtectedMock_DelegatesToCredentials(t *testing.T) {
	m := protectedMock(t, &mock.AuthDefinition{Scheme: "bearer", Credentials: []string{"t1"}})
	svc := newTestService(newFakeIndex(m), &fakeClock{now: t0}, &fakeSleeper{}, &fakeRandom{})
	tests := []struct {
		name string
		a    mock.RequestAttributes
		want bool
	}{
		{"accepted token", attrs{headers: map[string]string{"authorization": "Bearer t1"}}, true},
		{"wrong token", attrs{headers: map[string]string{"authorization": "Bearer t2"}}, false},
		{"no credential", attrs{}, false},
		{"no attributes", nil, false},
	}
	for _, tt := range tests {
		if got := svc.Authorize(Match{Mock: m}, tt.a); got != tt.want {
			t.Errorf("%s: Authorize() = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// covers: data-plane-auth/AC-017
func TestRenderRejection_CustomRejection_RenderedWithRequestValues(t *testing.T) {
	m := protectedMock(t, rejectionAuth(`{"message": "token {{header.X-Request-Id | default:'none'}} for {{path.id}} rejected"}`))
	svc := newTestService(newFakeIndex(m), &fakeClock{now: t0}, &fakeSleeper{}, &fakeRandom{})

	out, err := svc.RenderRejection(Match{Mock: m, Params: mock.Params{"id": "7"}},
		attrs{headers: map[string]string{"x-request-id": "r1"}}, nil)
	if err != nil {
		t.Fatalf("RenderRejection error = %v", err)
	}
	if want := `{"message": "token r1 for 7 rejected"}`; string(out.Body) != want {
		t.Errorf("body = %s, want %s", out.Body, want)
	}
	if len(out.Headers) != 1 || out.Headers[0] != (mock.Header{Name: "WWW-Authenticate", Value: `Bearer error="invalid_token"`}) {
		t.Errorf("headers = %v", out.Headers)
	}
}

// A static rejection body is served from the stored bytes, like Render.
func TestRenderRejection_StaticBody_HeadersOnly(t *testing.T) {
	m := protectedMock(t, rejectionAuth(`{"message": "denied"}`))
	svc := newTestService(newFakeIndex(m), &fakeClock{now: t0}, &fakeSleeper{}, &fakeRandom{})
	out, err := svc.RenderRejection(Match{Mock: m}, attrs{}, nil)
	if err != nil || out.Body != nil || len(out.Headers) != 1 {
		t.Fatalf("RenderRejection = %+v, %v; want headers only", out, err)
	}
}

// covers: data-plane-auth/AC-023
func TestRenderRejection_MissingValue_RenderErrorUnchanged(t *testing.T) {
	m := protectedMock(t, rejectionAuth(`{"q": "{{query.q}}"}`))
	svc := newTestService(newFakeIndex(m), &fakeClock{now: t0}, &fakeSleeper{}, &fakeRandom{})
	_, err := svc.RenderRejection(Match{Mock: m}, attrs{}, nil)
	var re *template.RenderError
	if !errors.As(err, &re) || re.Reason != template.ReasonMissing || re.Name != "q" {
		t.Fatalf("error = %v, want a missing-value RenderError for query.q", err)
	}
}

func TestRenderRejection_NoCustomRejection_ErrNoCustomRejection(t *testing.T) {
	svc, plain := renderFixture(t, getDef("/orders", "orders"), 1<<20)
	defaulted := protectedMock(t, &mock.AuthDefinition{Scheme: "bearer", Credentials: []string{"t1"}})
	for name, m := range map[string]*mock.Mock{"unprotected": plain, "default rejection": defaulted} {
		if _, err := svc.RenderRejection(Match{Mock: m}, attrs{}, nil); !errors.Is(err, ErrNoCustomRejection) {
			t.Errorf("%s: error = %v, want ErrNoCustomRejection", name, err)
		}
	}
}
