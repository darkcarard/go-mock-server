package httpadmin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"

	"github.com/darkcarard/go-mock-server/internal/application/admin"
	"github.com/darkcarard/go-mock-server/internal/domain/auth"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// Query parameters accepted by the collection endpoints.
var (
	listParams = []string{"namespace", "method", "path", "status_code", "owner", "locked", "deleted", "limit", "cursor"}
	bulkParams = []string{"namespace", "owner"}
)

// listResponse is the body of GET /admin/v1/mocks.
type listResponse struct {
	Mocks      []mockResponse `json:"mocks"`
	NextCursor string         `json:"next_cursor,omitempty"`
}

// bulkResponse is the body of DELETE /admin/v1/mocks.
type bulkResponse struct {
	Deleted []mock.ID     `json:"deleted"`
	Skipped []skippedMock `json:"skipped"`
}

type skippedMock struct {
	MockID mock.ID `json:"mock_id"`
	Reason string  `json:"reason"`
}

// errNoIdentity reports a handler reached without RequireAuth, a wiring bug.
var errNoIdentity = errors.New("httpadmin: request has no authenticated identity")

// handlers serves the Admin endpoints. Each one decodes the request, calls
// the service with the caller's identity and writes the result or the error.
type handlers struct {
	svc     MockService
	maxBody int64
	logger  *slog.Logger
}

// create serves POST /admin/v1/mocks: 201 with Location and the mock.
func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	who, ok := h.identity(w, r)
	if !ok {
		return
	}
	var req mockRequest
	if err := decodeBody(w, r, h.maxBody, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	def, err := req.definition()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	m, err := h.svc.CreateMock(r.Context(), who, def)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Location", pathMocks+"/"+string(m.ID()))
	h.respond(w, r, http.StatusCreated, toMockResponse(m))
}

// get serves GET /admin/v1/mocks/{id}: 200 with the mock.
func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	who, ok := h.identity(w, r)
	if !ok {
		return
	}
	m, err := h.svc.GetMock(r.Context(), who, r.PathValue("id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.respond(w, r, http.StatusOK, toMockResponse(m))
}

// update serves PUT /admin/v1/mocks/{id}: 200 with the updated mock. The
// body is checked for shape here; authorization runs in the service before
// domain validation (ADR-009).
func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	who, ok := h.identity(w, r)
	if !ok {
		return
	}
	var req mockRequest
	if err := decodeBody(w, r, h.maxBody, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	def, err := req.definition()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	m, err := h.svc.UpdateMock(r.Context(), who, r.PathValue("id"), def)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.respond(w, r, http.StatusOK, toMockResponse(m))
}

// delete serves DELETE /admin/v1/mocks/{id}: a logical delete, 204 with no
// body.
func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	who, ok := h.identity(w, r)
	if !ok {
		return
	}
	if err := h.svc.DeleteMock(r.Context(), who, r.PathValue("id")); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setLocked serves POST /admin/v1/mocks/{id}/lock and /unlock: 200 with the
// mock.
func (h *handlers) setLocked(locked bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		who, ok := h.identity(w, r)
		if !ok {
			return
		}
		m, err := h.svc.SetLocked(r.Context(), who, r.PathValue("id"), locked)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		h.respond(w, r, http.StatusOK, toMockResponse(m))
	}
}

// restore serves POST /admin/v1/mocks/{id}/restore: 200 with the mock.
func (h *handlers) restore(w http.ResponseWriter, r *http.Request) {
	who, ok := h.identity(w, r)
	if !ok {
		return
	}
	m, err := h.svc.RestoreMock(r.Context(), who, r.PathValue("id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.respond(w, r, http.StatusOK, toMockResponse(m))
}

// list serves GET /admin/v1/mocks: 200 with one page of mocks.
func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	who, ok := h.identity(w, r)
	if !ok {
		return
	}
	q, err := singleValues(r.URL.RawQuery, listParams)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	page, err := h.svc.ListMocks(r.Context(), who, admin.ListRequest{
		Namespace:  q["namespace"],
		Method:     q["method"],
		Path:       q["path"],
		StatusCode: q["status_code"],
		Owner:      q["owner"],
		Locked:     q["locked"],
		Deleted:    q["deleted"],
		Limit:      q["limit"],
		Cursor:     q["cursor"],
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	body := listResponse{Mocks: make([]mockResponse, len(page.Mocks)), NextCursor: page.NextCursor}
	for i, m := range page.Mocks {
		body.Mocks[i] = toMockResponse(m)
	}
	h.respond(w, r, http.StatusOK, body)
}

// bulkDelete serves DELETE /admin/v1/mocks?namespace=<ns>[&owner=<id>]: 200
// with the deleted IDs and the skipped mocks.
func (h *handlers) bulkDelete(w http.ResponseWriter, r *http.Request) {
	who, ok := h.identity(w, r)
	if !ok {
		return
	}
	q, err := singleValues(r.URL.RawQuery, bulkParams)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var namespace string
	if ns := q["namespace"]; ns != nil {
		namespace = *ns
	}
	res, err := h.svc.BulkDelete(r.Context(), who, namespace, q["owner"])
	if err != nil {
		h.fail(w, r, err)
		return
	}
	body := bulkResponse{Deleted: res.Deleted, Skipped: make([]skippedMock, len(res.Skipped))}
	if body.Deleted == nil {
		body.Deleted = []mock.ID{}
	}
	for i, s := range res.Skipped {
		body.Skipped[i] = skippedMock{MockID: s.MockID, Reason: string(s.Reason)}
	}
	h.respond(w, r, http.StatusOK, body)
}

// singleValues parses a query string and returns each allowed parameter that
// was given, as a pointer to its value. An unparsable query, an unknown
// parameter or a parameter given twice is an *admin.QueryError naming it;
// when several are wrong, the first in sorted order is reported.
func singleValues(rawQuery string, allowed []string) (map[string]*string, error) {
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil, &admin.QueryError{Param: "query", Reason: "is not a valid URL query string"}
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	out := make(map[string]*string, len(values))
	for _, name := range names {
		vs := values[name]
		switch {
		case !slices.Contains(allowed, name):
			return nil, &admin.QueryError{Param: truncateUTF8(name, maxEchoedIDBytes), Reason: "is not a supported parameter"}
		case len(vs) > 1:
			return nil, &admin.QueryError{Param: name, Reason: "must be given at most once"}
		}
		v := vs[0]
		out[name] = &v
	}
	return out, nil
}

// identity returns the caller set by RequireAuth, or answers 500.
func (h *handlers) identity(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	who, ok := IdentityFrom(r.Context())
	if !ok {
		h.fail(w, r, errNoIdentity)
	}
	return who, ok
}

// respond writes v as JSON with status.
func (h *handlers) respond(w http.ResponseWriter, r *http.Request, status int, v any) {
	body, err := marshalJSON(v)
	if err != nil {
		h.fail(w, r, fmt.Errorf("encoding response: %w", err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// fail writes err with WriteError. When that is a 500, it logs the cause at
// ERROR (Warn when the client went away) with the method and path only, never
// the body, query or headers.
func (h *handlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	sw := &statusWriter{ResponseWriter: w}
	WriteError(sw, err)
	if sw.status() != http.StatusInternalServerError {
		return
	}
	level := slog.LevelError
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		level = slog.LevelWarn
	}
	h.logger.LogAttrs(r.Context(), level, "admin request failed",
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
		slog.String("error", err.Error()),
	)
}
