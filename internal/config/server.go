package config

import (
	"errors"
	"fmt"
	"math"
	"net"
	"strconv"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// Environment variables of the server configuration (admin-api Data Model).
const (
	EnvAdminAddr          = "MOCKSERVER_ADMIN_ADDR"
	EnvAdminMaxBodyBytes  = "MOCKSERVER_ADMIN_MAX_BODY_BYTES"
	EnvMaxDelayMs         = "MOCKSERVER_MAX_DELAY_MS"
	EnvMaxTTLSeconds      = "MOCKSERVER_MAX_TTL_SECONDS"
	EnvMaxTemplateBytes   = "MOCKSERVER_MAX_TEMPLATE_BYTES"
	EnvMaxCriteria        = "MOCKSERVER_MAX_CRITERIA"
	EnvMaxResponseHeaders = "MOCKSERVER_MAX_RESPONSE_HEADERS"
	EnvDeletedRetention   = "MOCKSERVER_DELETED_RETENTION_SECONDS"
	// EnvMaxRenderedBytes caps a rendered response (response-templating
	// FR-011).
	EnvMaxRenderedBytes = "MOCKSERVER_MAX_RENDERED_BYTES"
)

// Defaults of the server configuration (FR-001, FR-002).
const (
	DefaultAdminAddr          = "127.0.0.1:8081"
	DefaultMaxBodyBytes       = 262144
	DefaultMaxDelayMs         = 30000
	DefaultMaxTTLSeconds      = 86400
	DefaultMaxTemplateBytes   = 65536
	DefaultMaxCriteria        = 16
	DefaultMaxResponseHeaders = 32
	DefaultRetentionSeconds   = 86400
	DefaultMaxRenderedBytes   = 1048576
)

// maxQuotedValue caps how much of a rejected numeric value an error quotes.
const maxQuotedValue = 32

// Server is the validated server configuration.
type Server struct {
	// AdminAddr is the host:port the Admin listener binds to.
	AdminAddr string
	// MaxBodyBytes caps every Admin request body.
	MaxBodyBytes int64
	// Limits are the mock-domain maximums.
	Limits mock.Limits
	// Retention is how long a deleted mock stays restorable.
	Retention time.Duration
	// MaxRenderedBytes caps the rendered body plus the rendered response
	// header values of one Data Plane response (response-templating
	// FR-011, ADR-005).
	MaxRenderedBytes int
}

// LoadServer reads the MOCKSERVER_* server variables through lookupEnv
// (typically os.LookupEnv). An unset or empty variable takes its default.
// Every numeric value must be a positive base-10 integer that fits its
// field; the body limit and the rendered-size limit must not be smaller than
// the template limit.
// All problems are reported together, each naming its variable; numeric
// values are quoted (at most 32 bytes), the address is not.
func LoadServer(lookupEnv func(string) (string, bool)) (Server, error) {
	l := loader{lookupEnv: lookupEnv}
	cfg := Server{
		AdminAddr:    l.addr(EnvAdminAddr, DefaultAdminAddr),
		MaxBodyBytes: l.positive(EnvAdminMaxBodyBytes, DefaultMaxBodyBytes, math.MaxInt64),
		Limits: mock.Limits{
			MaxDelayMs:         l.positive(EnvMaxDelayMs, DefaultMaxDelayMs, math.MaxInt64),
			MaxTTLSeconds:      l.positive(EnvMaxTTLSeconds, DefaultMaxTTLSeconds, math.MaxInt64),
			MaxTemplateBytes:   int(l.positive(EnvMaxTemplateBytes, DefaultMaxTemplateBytes, math.MaxInt)),
			MaxCriteria:        int(l.positive(EnvMaxCriteria, DefaultMaxCriteria, math.MaxInt)),
			MaxResponseHeaders: int(l.positive(EnvMaxResponseHeaders, DefaultMaxResponseHeaders, math.MaxInt)),
		},
		Retention:        time.Duration(l.positive(EnvDeletedRetention, DefaultRetentionSeconds, math.MaxInt64/int64(time.Second))) * time.Second,
		MaxRenderedBytes: int(l.positive(EnvMaxRenderedBytes, DefaultMaxRenderedBytes, math.MaxInt)),
	}
	// Compared whenever both values are valid (0 marks a failed value), so
	// this problem is reported together with any other.
	if cfg.MaxBodyBytes > 0 && cfg.Limits.MaxTemplateBytes > 0 && cfg.MaxBodyBytes < int64(cfg.Limits.MaxTemplateBytes) {
		l.errs = append(l.errs, fmt.Errorf("%s (%d) must not be smaller than %s (%d)",
			EnvAdminMaxBodyBytes, cfg.MaxBodyBytes, EnvMaxTemplateBytes, cfg.Limits.MaxTemplateBytes))
	}
	// A smaller rendered-size limit would reject a body at the template
	// limit outright (ADR-005). Equal limits are accepted, but they do not
	// guarantee that such a body renders: response header values share the
	// same budget.
	if cfg.MaxRenderedBytes > 0 && cfg.Limits.MaxTemplateBytes > 0 && cfg.MaxRenderedBytes < cfg.Limits.MaxTemplateBytes {
		l.errs = append(l.errs, fmt.Errorf("%s (%d) must not be smaller than %s (%d)",
			EnvMaxRenderedBytes, cfg.MaxRenderedBytes, EnvMaxTemplateBytes, cfg.Limits.MaxTemplateBytes))
	}
	if err := errors.Join(l.errs...); err != nil {
		return Server{}, fmt.Errorf("server configuration: %w", err)
	}
	return cfg, nil
}

// loader reads variables and collects every problem in reading order.
type loader struct {
	lookupEnv func(string) (string, bool)
	errs      []error
}

func (l *loader) value(name string) (string, bool) {
	v, ok := l.lookupEnv(name)
	return v, ok && v != ""
}

func (l *loader) addr(name, def string) string {
	v, ok := l.value(name)
	if !ok {
		return def
	}
	_, port, err := net.SplitHostPort(v)
	if err == nil {
		_, err = strconv.ParseUint(port, 10, 16)
	}
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s must be a host:port address with a port from 0 to 65535", name))
		return ""
	}
	return v
}

func (l *loader) positive(name string, def, maxValue int64) int64 {
	v, ok := l.value(name)
	if !ok {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 || n > maxValue {
		l.errs = append(l.errs, fmt.Errorf("%s must be a positive integer no larger than %d, got %q", name, maxValue, quoted(v)))
		return 0
	}
	return n
}

// quoted cuts v to maxQuotedValue bytes for an error message.
func quoted(v string) string {
	if len(v) > maxQuotedValue {
		return v[:maxQuotedValue] + "..."
	}
	return v
}
