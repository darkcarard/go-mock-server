package httpmock

import "net/http"

// Bodies of the health and readiness endpoints (FR-013).
var (
	bodyOK       = []byte(`{"status":"ok"}`)
	bodyReady    = []byte(`{"status":"ready"}`)
	bodyNotReady = []byte(`{"status":"not_ready"}`)
)

// serveReserved answers a request whose path is under mock.ReservedPrefix.
// segments are the request's normalized, percent-decoded path segments,
// the first of which is the reserved one. Only GET /_mockserver/healthz
// and GET /_mockserver/readyz exist; another method on them answers 405
// with Allow: GET, and any other reserved path answers 404 not_found,
// whatever the configured no-match status (FR-012, FR-013). The namespace
// header is never read (AC-052).
func serveReserved(w http.ResponseWriter, r *http.Request, segments []string, readiness *Readiness) {
	endpoint := ""
	if len(segments) == 2 {
		endpoint = segments[1]
	}
	switch endpoint {
	case "healthz", "readyz":
	default:
		writeEngineError(w, http.StatusNotFound, errorDetail{
			Code:    codeNotFound,
			Message: "no server endpoint at this path",
		})
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeEngineError(w, http.StatusMethodNotAllowed, errorDetail{
			Code:    codeMethodNotAllowed,
			Message: "only GET is allowed on this endpoint",
		})
		return
	}
	switch {
	case endpoint == "healthz":
		writeEngineJSON(w, http.StatusOK, bodyOK)
	case readiness.Ready():
		writeEngineJSON(w, http.StatusOK, bodyReady)
	default:
		writeEngineJSON(w, http.StatusServiceUnavailable, bodyNotReady)
	}
}
