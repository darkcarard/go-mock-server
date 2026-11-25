package admin

import (
	"context"
	"fmt"
	"strconv"

	"github.com/darkcarard/go-mock-server/internal/domain/auth"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/ports"
)

// Page size bounds of a listing (FR-013).
const (
	defaultListLimit = 50
	maxListLimit     = 500
)

// ListRequest carries the raw list query parameters. A nil field was not
// given. The inbound adapter rejects unknown and repeated parameters; the
// service validates the values.
type ListRequest struct {
	Namespace, Method, Path, StatusCode, Owner, Locked, Deleted, Limit, Cursor *string
}

// Page is one page of a listing.
type Page struct {
	// Mocks are the page's mocks in (CreatedAt, ID) order. Never nil.
	Mocks []*mock.Mock
	// NextCursor continues the listing; it is empty on the last page.
	NextCursor string
}

// ListMocks returns one page of the mocks that match req, to any identity.
// Without deleted=true it lists active mocks; with it, deleted mocks still
// within their retention period. Every filter is an exact match after the
// normalization a mock receives, and filters combine with AND. An invalid
// value fails with a *QueryError naming the parameter.
func (s *Service) ListMocks(ctx context.Context, _ auth.Identity, req ListRequest) (Page, error) {
	q, filters, limit, err := parseListRequest(req)
	if err != nil {
		return Page{}, err
	}
	codec := cursorCodec{key: s.cfg.CursorKey}
	if req.Cursor != nil {
		after, err := codec.decode(*req.Cursor, filters)
		if err != nil {
			return Page{}, err
		}
		q.After = &after
	}
	q.Now = s.clock.Now()
	q.Limit = limit + 1 // one extra mock tells whether another page follows

	ms, err := s.repo.List(ctx, q)
	if err != nil {
		return Page{}, fmt.Errorf("listing mocks: %w", err)
	}
	page := Page{Mocks: ms}
	if len(ms) > limit {
		page.Mocks = ms[:limit]
		last := page.Mocks[limit-1]
		page.NextCursor = codec.encode(ports.Position{CreatedAt: last.CreatedAt(), ID: last.ID()}, filters)
	}
	if page.Mocks == nil {
		page.Mocks = []*mock.Mock{}
	}
	return page, nil
}

// parseListRequest validates every given parameter with the domain parsers
// and returns the repository query (without Now, After and Limit), the
// normalized filters the cursor is bound to, and the page size.
func parseListRequest(req ListRequest) (ports.ListQuery, listFilters, int, error) {
	var (
		q ports.ListQuery
		f listFilters
	)
	if req.Namespace != nil {
		ns, ferr := mock.ParseNamespace(req.Namespace)
		if ferr != nil {
			return q, f, 0, &QueryError{Param: "namespace", Reason: ferr.Reason}
		}
		q.Namespace, f.Namespace = &ns, string(ns)
	}
	if req.Method != nil {
		m, ferr := mock.ParseMethod(*req.Method)
		if ferr != nil {
			return q, f, 0, &QueryError{Param: "method", Reason: ferr.Reason}
		}
		q.Method, f.Method = &m, string(m)
	}
	if req.Path != nil {
		p, ferr := mock.ParsePath(*req.Path)
		if ferr != nil {
			return q, f, 0, &QueryError{Param: "path", Reason: ferr.Reason}
		}
		normalized := p.String()
		q.Path, f.Path = &normalized, normalized
	}
	if req.StatusCode != nil {
		code, err := strconv.Atoi(*req.StatusCode)
		if err != nil || code < 200 || code > 599 {
			return q, f, 0, &QueryError{Param: "status_code", Reason: "must be an integer between 200 and 599"}
		}
		q.StatusCode, f.StatusCode = &code, strconv.Itoa(code)
	}
	if req.Owner != nil {
		owner, err := parseOwnerParam(*req.Owner)
		if err != nil {
			return q, f, 0, err
		}
		q.Owner, f.Owner = &owner, string(owner)
	}
	if req.Locked != nil {
		locked, err := parseBoolParam("locked", *req.Locked)
		if err != nil {
			return q, f, 0, err
		}
		q.Locked, f.Locked = &locked, strconv.FormatBool(locked)
	}
	if req.Deleted != nil {
		deleted, err := parseBoolParam("deleted", *req.Deleted)
		if err != nil {
			return q, f, 0, err
		}
		q.Deleted = deleted
		if deleted {
			f.Deleted = "true"
		}
	}
	limit := defaultListLimit
	if req.Limit != nil {
		n, err := strconv.Atoi(*req.Limit)
		if err != nil || n < 1 || n > maxListLimit {
			return q, f, 0, &QueryError{Param: "limit", Reason: fmt.Sprintf("must be an integer between 1 and %d", maxListLimit)}
		}
		limit = n
	}
	return q, f, limit, nil
}

// parseOwnerParam validates the owner query parameter as an identity ID.
// It is shared by listing and bulk deletion.
func parseOwnerParam(v string) (mock.OwnerID, error) {
	id, err := auth.ParseIdentityID(v)
	if err != nil {
		return "", &QueryError{Param: "owner", Reason: "must be 1 to 64 characters of letters, digits, '-', '_' and '.'"}
	}
	return mock.OwnerID(id), nil
}

// parseBoolParam accepts exactly "true" or "false".
func parseBoolParam(param, v string) (bool, error) {
	switch v {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, &QueryError{Param: param, Reason: "must be true or false"}
}
