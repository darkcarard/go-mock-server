package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/domain/template"
)

// attrs is a mock.RequestAttributes over fixed first values; header keys are
// lower-cased names.
type attrs struct {
	headers map[string]string
	query   map[string]string
}

func (a attrs) FirstHeader(lowerName string) (string, bool) {
	v, ok := a.headers[lowerName]
	return v, ok
}

func (a attrs) FirstQuery(name string) (string, bool) {
	v, ok := a.query[name]
	return v, ok
}

func renderFixture(t *testing.T, d mock.Definition, maxRendered int) (*Service, *mock.Mock) {
	t.Helper()
	m := newMock(t, "00000000-0000-4000-8000-000000000010", d, t0)
	svc := NewService(newFakeIndex(m), &fakeClock{now: t0}, &fakeSleeper{}, &fakeRandom{}, Config{MaxRenderedBytes: maxRendered})
	return svc, m
}

// covers: FR-007
func TestRender_PathQueryAndHeaderValues_Rendered(t *testing.T) {
	d := mock.Definition{
		Method:          "GET",
		Path:            "/users/{id}",
		StatusCode:      201,
		ResponseHeaders: []mock.Header{{Name: "Location", Value: "/users/{{path.id}}"}},
		BodyKind:        mock.BodyJSON,
		Body:            []byte(`{"id": "{{path.id | int}}", "q": "{{query.q}}", "tag": "{{header.X-Tag}}"}`),
	}
	svc, m := renderFixture(t, d, 1<<20)

	out, err := svc.Render(Match{Mock: m, Params: mock.Params{"id": "42"}},
		attrs{headers: map[string]string{"x-tag": "blue"}, query: map[string]string{"q": "x"}}, nil)

	if err != nil {
		t.Fatalf("Render error = %v", err)
	}
	if want := `{"id": 42, "q": "x", "tag": "blue"}`; string(out.Body) != want {
		t.Errorf("body = %s, want %s", out.Body, want)
	}
	if len(out.Headers) != 1 || out.Headers[0] != (mock.Header{Name: "Location", Value: "/users/42"}) {
		t.Errorf("headers = %v, want Location: /users/42", out.Headers)
	}
}

// covers: FR-009
func TestRender_MissingQueryValue_RenderErrorNamingPlaceholder(t *testing.T) {
	d := getDef("/search", "")
	d.Body = []byte(`{"q": "{{query.q}}"}`)
	svc, m := renderFixture(t, d, 1<<20)

	for name, a := range map[string]mock.RequestAttributes{"no attributes": nil, "no q": attrs{}} {
		t.Run(name, func(t *testing.T) {
			_, err := svc.Render(Match{Mock: m}, a, nil)

			var re *template.RenderError
			if !errors.As(err, &re) || re.Reason != template.ReasonMissing {
				t.Fatalf("Render error = %v, want a missing-value RenderError", err)
			}
			if !strings.Contains(err.Error(), "query.q") {
				t.Errorf("error %q does not name query.q", err)
			}
		})
	}
}

// covers: FR-009
func TestRender_OverMaxRenderedBytes_TooLargeError(t *testing.T) {
	d := getDef("/big", "")
	d.Body = []byte(`{"v": "{{header.X-Big}}"}`)
	svc, m := renderFixture(t, d, 64)

	_, err := svc.Render(Match{Mock: m}, attrs{headers: map[string]string{"x-big": strings.Repeat("a", 100)}}, nil)

	var re *template.RenderError
	if !errors.As(err, &re) || re.Reason != template.ReasonTooLarge || re.MaxRendered != 64 {
		t.Fatalf("Render error = %v, want a too-large RenderError with MaxRendered 64", err)
	}
}

// covers: FR-007
func TestRender_ReusesBuffer_WhenLargeEnough(t *testing.T) {
	d := getDef("/users/{id}", "")
	d.Body = []byte(`{"id": "{{path.id}}"}`)
	svc, m := renderFixture(t, d, 1<<20)
	buf := make([]byte, 0, 256)

	out, err := svc.Render(Match{Mock: m, Params: mock.Params{"id": "7"}}, nil, buf)

	if err != nil {
		t.Fatal(err)
	}
	if &out.Body[0] != &buf[:1][0] {
		t.Error("the body was not rendered into the given buffer")
	}
}

// covers: FR-007
func TestRender_StaticBody_HeadersOnlyBodyNil(t *testing.T) {
	d := getDef("/users/{id}", "static")
	d.ResponseHeaders = []mock.Header{{Name: "Location", Value: "/users/{{path.id}}"}}
	svc, m := renderFixture(t, d, 1<<20)

	out, err := svc.Render(Match{Mock: m, Params: mock.Params{"id": "5"}}, nil, make([]byte, 0, 64))

	if err != nil {
		t.Fatalf("Render error = %v", err)
	}
	if out.Body != nil {
		t.Fatalf("Render copied the static body: %s", out.Body)
	}
	if len(out.Headers) != 1 || out.Headers[0].Value != "/users/5" {
		t.Fatalf("headers = %v, want Location: /users/5", out.Headers)
	}
}

// covers: FR-009
func TestRender_StaticBodyOverMax_TooLarge(t *testing.T) {
	svc, m := renderFixture(t, getDef("/big", strings.Repeat("x", 100)), 50)

	_, err := svc.Render(Match{Mock: m}, nil, nil)

	var re *template.RenderError
	if !errors.As(err, &re) || re.Reason != template.ReasonTooLarge || re.Target != "body" {
		t.Fatalf("Render error = %v, want a too-large RenderError on the body", err)
	}
}
