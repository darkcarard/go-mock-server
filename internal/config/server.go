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
	// EnvDataAddr is the Data Plane listener address (mock-engine FR-001).
	EnvDataAddr = "MOCKSERVER_DATA_ADDR"
	// EnvNoMatchStatus is the status of the no-match response (mock-engine
	// FR-008).
	EnvNoMatchStatus = "MOCKSERVER_NO_MATCH_STATUS"
	// EnvStorage selects the storage mode (embedded-storage FR-004).
	EnvStorage = "MOCKSERVER_STORAGE"
	// EnvDataDir is the embedded store's data directory (embedded-storage
	// FR-003).
	EnvDataDir = "MOCKSERVER_DATA_DIR"
	// EnvPurgeInterval is the time between background purge passes, in
	// seconds (embedded-storage FR-008).
	EnvPurgeInterval = "MOCKSERVER_PURGE_INTERVAL_SECONDS"
	// EnvMaxAuthCredentials caps the credentials of one auth block
	// (data-plane-auth FR-004).
	EnvMaxAuthCredentials = "MOCKSERVER_MAX_AUTH_CREDENTIALS"
)

// Storage is a storage mode (embedded-storage FR-004).
type Storage string

// The storage modes.
const (
	// StorageEmbedded keeps mocks in a file in the data directory.
	StorageEmbedded Storage = "embedded"
	// StorageMemory keeps mocks only while the process runs.
	StorageMemory Storage = "memory"
)

// Defaults of the server configuration (admin-api FR-001, FR-002;
// mock-engine FR-001, FR-008 for DefaultDataAddr and DefaultNoMatchStatus;
// embedded-storage FR-003, FR-004, FR-008 for the storage settings).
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
	DefaultDataAddr           = "127.0.0.1:8080"
	DefaultNoMatchStatus      = 404
	DefaultStorage            = StorageEmbedded
	DefaultDataDir            = "./data"
	DefaultPurgeSeconds       = 60
	// DefaultMaxAuthCredentials is the default credential maximum of an
	// auth block (data-plane-auth FR-004).
	DefaultMaxAuthCredentials = 16
)

// Bounds of the no-match status (mock-engine FR-008).
const (
	minNoMatchStatus = 400
	maxNoMatchStatus = 599
)

// maxQuotedValue caps how much of a rejected numeric or storage-mode value
// an error quotes.
const maxQuotedValue = 32

// Server is the validated server configuration.
type Server struct {
	// AdminAddr is the host:port the Admin listener binds to.
	AdminAddr string
	// DataAddr is the host:port the Data Plane listener binds to
	// (mock-engine FR-001).
	DataAddr string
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
	// NoMatchStatus is the status of the Data Plane no-match response, from
	// 400 to 599 (mock-engine FR-008).
	NoMatchStatus int
	// Storage is the storage mode (embedded-storage FR-004).
	Storage Storage
	// DataDir is the embedded store's directory, relative to the working
	// directory unless absolute. Memory mode ignores it (embedded-storage
	// FR-003).
	DataDir string
	// PurgeInterval is the time between background purge passes
	// (embedded-storage FR-008).
	PurgeInterval time.Duration
}

// LoadServer reads the MOCKSERVER_* server variables through lookupEnv
// (typically os.LookupEnv). An unset or empty variable takes its default,
// except MOCKSERVER_DATA_DIR: set to an empty value it is an error, since an
// empty path would silently mean the working directory (embedded-storage
// ADR-008). An empty MOCKSERVER_STORAGE therefore selects embedded.
// Every numeric value must be a positive base-10 integer that fits its
// field; the body limit and the rendered-size limit must not be smaller than
// the template limit. The no-match status is an integer from 400 to 599, and
// the Admin and Data Plane addresses must differ unless either port is 0
// (mock-engine ADR-010). The storage mode is embedded or memory.
// All problems are reported together, each naming its variable; rejected
// numeric and storage-mode values are quoted (at most 32 bytes), the
// addresses and the data directory are not.
func LoadServer(lookupEnv func(string) (string, bool)) (Server, error) {
	l := loader{lookupEnv: lookupEnv}
	cfg := Server{
		AdminAddr:    l.addr(EnvAdminAddr, DefaultAdminAddr),
		DataAddr:     l.addr(EnvDataAddr, DefaultDataAddr),
		MaxBodyBytes: l.positive(EnvAdminMaxBodyBytes, DefaultMaxBodyBytes, math.MaxInt64),
		Limits: mock.Limits{
			MaxDelayMs:         l.positive(EnvMaxDelayMs, DefaultMaxDelayMs, math.MaxInt64),
			MaxTTLSeconds:      l.positive(EnvMaxTTLSeconds, DefaultMaxTTLSeconds, math.MaxInt64),
			MaxTemplateBytes:   int(l.positive(EnvMaxTemplateBytes, DefaultMaxTemplateBytes, math.MaxInt)),
			MaxCriteria:        int(l.positive(EnvMaxCriteria, DefaultMaxCriteria, math.MaxInt)),
			MaxResponseHeaders: int(l.positive(EnvMaxResponseHeaders, DefaultMaxResponseHeaders, math.MaxInt)),
			MaxAuthCredentials: int(l.positive(EnvMaxAuthCredentials, DefaultMaxAuthCredentials, math.MaxInt)),
		},
		Retention:        time.Duration(l.positive(EnvDeletedRetention, DefaultRetentionSeconds, math.MaxInt64/int64(time.Second))) * time.Second,
		MaxRenderedBytes: int(l.positive(EnvMaxRenderedBytes, DefaultMaxRenderedBytes, math.MaxInt)),
		NoMatchStatus:    l.noMatchStatus(EnvNoMatchStatus, DefaultNoMatchStatus),
		Storage:          l.storage(EnvStorage, DefaultStorage),
		DataDir:          l.dataDir(EnvDataDir, DefaultDataDir),
		PurgeInterval:    time.Duration(l.positive(EnvPurgeInterval, DefaultPurgeSeconds, math.MaxInt64/int64(time.Second))) * time.Second,
	}
	// Checked whenever both addresses are valid ("" marks a failed one).
	if cfg.AdminAddr != "" && cfg.DataAddr != "" && sameListenAddr(cfg.AdminAddr, cfg.DataAddr) {
		l.errs = append(l.errs, fmt.Errorf("%s must differ from %s", EnvDataAddr, EnvAdminAddr))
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

// noMatchStatus reads an HTTP status from minNoMatchStatus to
// maxNoMatchStatus.
func (l *loader) noMatchStatus(name string, def int) int {
	v, ok := l.value(name)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < minNoMatchStatus || n > maxNoMatchStatus {
		l.errs = append(l.errs, fmt.Errorf("%s must be an integer from %d to %d, got %q", name, minNoMatchStatus, maxNoMatchStatus, quoted(v)))
		return 0
	}
	return n
}

// storage reads a storage mode. Unset or empty, it takes def, like the
// other variables.
func (l *loader) storage(name string, def Storage) Storage {
	v, ok := l.value(name)
	if !ok {
		return def
	}
	switch s := Storage(v); s {
	case StorageEmbedded, StorageMemory:
		return s
	}
	l.errs = append(l.errs, fmt.Errorf("%s must be %q or %q, got %q", name, StorageEmbedded, StorageMemory, quoted(v)))
	return ""
}

// dataDir reads a directory path. Unset, it takes def; set to an empty
// value, it is an error, since an empty path would silently mean the
// working directory.
func (l *loader) dataDir(name, def string) string {
	v, set := l.lookupEnv(name)
	switch {
	case !set:
		return def
	case v == "":
		l.errs = append(l.errs, fmt.Errorf("%s must not be empty", name))
	}
	return v
}

// sameListenAddr reports whether two valid host:port addresses name the same
// host text and the same port. Port 0 asks for an ephemeral port, so it
// never clashes. Different spellings of one host (localhost and 127.0.0.1)
// are not detected: the second bind then fails (mock-engine ADR-010).
func sameListenAddr(a, b string) bool {
	hostA, portA, _ := net.SplitHostPort(a)
	hostB, portB, _ := net.SplitHostPort(b)
	pa, _ := strconv.ParseUint(portA, 10, 16)
	pb, _ := strconv.ParseUint(portB, 10, 16)
	return pa != 0 && pa == pb && hostA == hostB
}

// quoted cuts v to maxQuotedValue bytes for an error message.
func quoted(v string) string {
	if len(v) > maxQuotedValue {
		return v[:maxQuotedValue] + "..."
	}
	return v
}
