package config

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

var numericVars = []string{
	EnvAdminMaxBodyBytes, EnvMaxDelayMs, EnvMaxTTLSeconds, EnvMaxTemplateBytes,
	EnvMaxCriteria, EnvMaxResponseHeaders, EnvDeletedRetention, EnvMaxRenderedBytes,
	EnvMaxAuthCredentials,
}

// covers: admin-api/FR-001, admin-api/FR-002, admin-api/AC-001, admin-api/AC-005, FR-001, FR-008, data-plane-auth/FR-004
func TestLoadServer_NothingSet_Defaults(t *testing.T) {
	for name, vars := range map[string]map[string]string{
		"unset": nil,
		"empty": {EnvAdminAddr: "", EnvAdminMaxBodyBytes: "", EnvMaxDelayMs: "", EnvMaxTTLSeconds: "", EnvMaxTemplateBytes: "",
			EnvMaxCriteria: "", EnvMaxResponseHeaders: "", EnvDeletedRetention: "", EnvMaxRenderedBytes: "",
			EnvDataAddr: "", EnvNoMatchStatus: "", EnvStorage: "", EnvPurgeInterval: "", EnvMaxAuthCredentials: ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := LoadServer(env(vars))
			if err != nil {
				t.Fatalf("LoadServer() error = %v", err)
			}
			want := Server{
				AdminAddr:    "127.0.0.1:8081",
				DataAddr:     "127.0.0.1:8080",
				MaxBodyBytes: 262144,
				Limits:       mock.Limits{MaxDelayMs: 30000, MaxTTLSeconds: 86400, MaxTemplateBytes: 65536, MaxCriteria: 16, MaxResponseHeaders: 32, MaxAuthCredentials: 16},
				Retention:    24 * time.Hour,

				MaxRenderedBytes: 1048576,
				NoMatchStatus:    404,
				Storage:          StorageEmbedded,
				DataDir:          "./data",
				PurgeInterval:    time.Minute,
			}
			if got != want {
				t.Fatalf("LoadServer() = %+v, want %+v", got, want)
			}
		})
	}
}

// covers: admin-api/FR-001, admin-api/FR-002, admin-api/AC-006, FR-001, FR-008
func TestLoadServer_EverythingSet_Applied(t *testing.T) {
	got, err := LoadServer(env(map[string]string{
		EnvAdminAddr:          "127.0.0.1:9091",
		EnvAdminMaxBodyBytes:  "100000",
		EnvMaxDelayMs:         "5000",
		EnvMaxTTLSeconds:      "600",
		EnvMaxTemplateBytes:   "100000",
		EnvMaxCriteria:        "4",
		EnvMaxResponseHeaders: "8",
		EnvDeletedRetention:   "3600",
		EnvMaxRenderedBytes:   "200000",
		EnvDataAddr:           "0.0.0.0:9090",
		EnvNoMatchStatus:      "501",
		EnvStorage:            "memory",
		EnvDataDir:            "/var/lib/mockserver",
		EnvPurgeInterval:      "5",
		EnvMaxAuthCredentials: "3",
	}))
	if err != nil {
		t.Fatalf("LoadServer() error = %v", err)
	}
	want := Server{
		AdminAddr:    "127.0.0.1:9091",
		DataAddr:     "0.0.0.0:9090",
		MaxBodyBytes: 100000,
		Limits:       mock.Limits{MaxDelayMs: 5000, MaxTTLSeconds: 600, MaxTemplateBytes: 100000, MaxCriteria: 4, MaxResponseHeaders: 8, MaxAuthCredentials: 3},
		Retention:    time.Hour,

		MaxRenderedBytes: 200000,
		NoMatchStatus:    501,
		Storage:          StorageMemory,
		DataDir:          "/var/lib/mockserver",
		PurgeInterval:    5 * time.Second,
	}
	if got != want {
		t.Fatalf("LoadServer() = %+v, want %+v", got, want)
	}
}

// covers: admin-api/FR-002, admin-api/AC-007
func TestLoadServer_NonPositiveOrNotANumber_FailsNamingVariable(t *testing.T) {
	for _, name := range numericVars {
		for _, v := range []string{"0", "-1", "abc", "1.5", " 5", "0x10", "99999999999999999999"} {
			t.Run(name+"="+v, func(t *testing.T) {
				_, err := LoadServer(env(map[string]string{name: v}))
				if err == nil {
					t.Fatal("LoadServer() succeeded")
				}
				if !strings.Contains(err.Error(), name) {
					t.Fatalf("error %q does not name %s", err, name)
				}
				for _, other := range numericVars {
					if other != name && strings.Contains(err.Error(), other) {
						t.Errorf("error %q names %s too", err, other)
					}
				}
			})
		}
	}
}

// covers: admin-api/FR-002, admin-api/AC-008
func TestLoadServer_BodyLimitBelowTemplateLimit_FailsNamingBoth(t *testing.T) {
	_, err := LoadServer(env(map[string]string{EnvAdminMaxBodyBytes: "32768", EnvMaxTemplateBytes: "65536"}))
	if err == nil {
		t.Fatal("LoadServer() succeeded")
	}
	for _, name := range []string{EnvAdminMaxBodyBytes, EnvMaxTemplateBytes} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not name %s", err, name)
		}
	}
	_, err = LoadServer(env(map[string]string{EnvAdminMaxBodyBytes: "32768", EnvMaxTemplateBytes: "65536", EnvMaxCriteria: "0"}))
	if err == nil || !strings.Contains(err.Error(), EnvMaxCriteria) || !strings.Contains(err.Error(), "must not be smaller than") {
		t.Errorf("with another bad variable: error = %v, want both problems reported", err)
	}
	if _, err := LoadServer(env(map[string]string{EnvAdminMaxBodyBytes: "65536", EnvMaxTemplateBytes: "65536"})); err != nil {
		t.Errorf("equal limits: error = %v, want nil", err)
	}
}

// covers: admin-api/FR-002
func TestLoadServer_SeveralProblems_AllReportedInOrder(t *testing.T) {
	_, err := LoadServer(env(map[string]string{EnvMaxDelayMs: "0", EnvDeletedRetention: "x", EnvAdminAddr: "nope"}))
	if err == nil {
		t.Fatal("LoadServer() succeeded")
	}
	msg := err.Error()
	a, d, r := strings.Index(msg, EnvAdminAddr), strings.Index(msg, EnvMaxDelayMs), strings.Index(msg, EnvDeletedRetention)
	if a < 0 || d < 0 || r < 0 || !(a < d && d < r) {
		t.Fatalf("error %q does not list the address, delay and retention problems in order", msg)
	}
}

// covers: admin-api/FR-001
func TestLoadServer_InvalidAddress_FailsNamingVariableWithoutValue(t *testing.T) {
	for _, v := range []string{"localhost", "127.0.0.1:", "s3cr3t-looking-value", "127.0.0.1:65536", "127.0.0.1:99999", "127.0.0.1:-1", "127.0.0.1:http"} {
		_, err := LoadServer(env(map[string]string{EnvAdminAddr: v}))
		if err == nil || !strings.Contains(err.Error(), EnvAdminAddr) {
			t.Fatalf("%q: error = %v, want one naming %s", v, err, EnvAdminAddr)
		}
		if strings.Contains(err.Error(), v) {
			t.Errorf("error %q quotes the address value", err)
		}
	}
	for _, v := range []string{"0.0.0.0:8081", "[::1]:8081", ":8081", "127.0.0.1:0", "127.0.0.1:65535"} {
		if _, err := LoadServer(env(map[string]string{EnvAdminAddr: v})); err != nil {
			t.Errorf("%q: error = %v, want nil", v, err)
		}
	}
}

// covers: admin-api/FR-002
func TestLoadServer_LongNumericValue_QuotedTruncated(t *testing.T) {
	long := strings.Repeat("9", 40) + "x"
	_, err := LoadServer(env(map[string]string{EnvMaxCriteria: long}))
	if err == nil || strings.Contains(err.Error(), long) || !strings.Contains(err.Error(), long[:maxQuotedValue]) {
		t.Fatalf("error = %v, want the value quoted and cut to %d bytes", err, maxQuotedValue)
	}
}

// covers: admin-api/FR-002
func TestLoadServer_RetentionOverflowBoundary_LargestDurationOnly(t *testing.T) {
	got, err := LoadServer(env(map[string]string{EnvDeletedRetention: "9223372036"}))
	if err != nil || got.Retention != 9223372036*time.Second {
		t.Fatalf("9223372036 s: retention %v, error %v; want accepted", got.Retention, err)
	}
	for _, v := range []string{"9223372037", "9223372036854775807"} {
		_, err := LoadServer(env(map[string]string{EnvDeletedRetention: v}))
		if err == nil || !strings.Contains(err.Error(), EnvDeletedRetention) {
			t.Fatalf("%s s: error = %v, want one naming %s", v, err, EnvDeletedRetention)
		}
	}
}

// covers: FR-011
func TestLoadServer_MaxRenderedBytes_BelowTemplateLimit_FailsNamingBoth(t *testing.T) {
	_, err := LoadServer(env(map[string]string{EnvMaxRenderedBytes: "1000", EnvMaxTemplateBytes: "2000", EnvAdminMaxBodyBytes: "4000"}))
	if err == nil {
		t.Fatal("LoadServer() succeeded, want an error")
	}
	want := "MOCKSERVER_MAX_RENDERED_BYTES (1000) must not be smaller than MOCKSERVER_MAX_TEMPLATE_BYTES (2000)"
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %q, want it to contain %q", err, want)
	}
}

// covers: FR-011
func TestLoadServer_MaxRenderedBytes_EqualToTemplateLimit_Accepted(t *testing.T) {
	got, err := LoadServer(env(map[string]string{EnvMaxRenderedBytes: "65536"}))
	if err != nil || got.MaxRenderedBytes != 65536 {
		t.Fatalf("LoadServer() = %d, %v", got.MaxRenderedBytes, err)
	}
}

// covers: FR-011
func TestLoadServer_MaxRenderedBytes_NotPositive_FailsNamingVariable(t *testing.T) {
	for _, v := range []string{"0", "-1", "abc", "1.5"} {
		t.Run(v, func(t *testing.T) {
			_, err := LoadServer(env(map[string]string{EnvMaxRenderedBytes: v}))
			if err == nil || !strings.Contains(err.Error(), EnvMaxRenderedBytes) {
				t.Fatalf("error = %v, want it to name %s", err, EnvMaxRenderedBytes)
			}
		})
	}
}

// covers: FR-011
func TestLoadServer_MaxRenderedBytes_BelowTemplateLimit_ReportedWithOtherProblems(t *testing.T) {
	_, err := LoadServer(env(map[string]string{
		EnvMaxDelayMs:        "0",
		EnvMaxTemplateBytes:  "2000",
		EnvAdminMaxBodyBytes: "1000",
		EnvMaxRenderedBytes:  "1000",
	}))
	if err == nil {
		t.Fatal("LoadServer() succeeded, want an error")
	}
	msg := err.Error()
	for _, want := range []string{
		EnvMaxDelayMs,
		"MOCKSERVER_ADMIN_MAX_BODY_BYTES (1000) must not be smaller than MOCKSERVER_MAX_TEMPLATE_BYTES (2000)",
		"MOCKSERVER_MAX_RENDERED_BYTES (1000) must not be smaller than MOCKSERVER_MAX_TEMPLATE_BYTES (2000)",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error = %q, want it to contain %q", msg, want)
		}
	}
}

// covers: AC-003
func TestLoadServer_InvalidDataAddress_FailsNamingVariableWithoutValue(t *testing.T) {
	for _, v := range []string{"localhost", "127.0.0.1:", "s3cr3t-looking-value", "127.0.0.1:65536", "127.0.0.1:http"} {
		t.Run(v, func(t *testing.T) {
			_, err := LoadServer(env(map[string]string{EnvDataAddr: v}))
			if err == nil || !strings.Contains(err.Error(), EnvDataAddr) {
				t.Fatalf("error = %v, want one naming %s", err, EnvDataAddr)
			}
			if strings.Contains(err.Error(), v) || strings.Contains(err.Error(), EnvAdminAddr) {
				t.Errorf("error %q quotes the value or names the Admin address", err)
			}
		})
	}
}

// covers: AC-003
func TestLoadServer_AddressClash_FailsNamingBothAddresses(t *testing.T) {
	tests := map[string][2]string{
		"same address":      {"127.0.0.1:9000", "127.0.0.1:9000"},
		"same default":      {"", "127.0.0.1:8081"},
		"all interfaces":    {":9000", ":9000"},
		"leading zero port": {"127.0.0.1:9000", "127.0.0.1:09000"},
	}
	for name, addrs := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := LoadServer(env(map[string]string{EnvAdminAddr: addrs[0], EnvDataAddr: addrs[1]}))
			if err == nil {
				t.Fatal("LoadServer() succeeded, want an address clash")
			}
			for _, v := range []string{EnvDataAddr, EnvAdminAddr} {
				if !strings.Contains(err.Error(), v) {
					t.Errorf("error %q does not name %s", err, v)
				}
			}
		})
	}
}

// covers: FR-001
func TestLoadServer_NoClash_Accepted(t *testing.T) {
	tests := map[string][2]string{
		"both port 0":   {"127.0.0.1:0", "127.0.0.1:0"},
		"admin port 0":  {"127.0.0.1:0", "127.0.0.1:8080"},
		"other port":    {"127.0.0.1:9000", "127.0.0.1:9001"},
		"other host":    {"127.0.0.1:9000", "0.0.0.0:9000"},
		"host spelling": {"localhost:9000", "127.0.0.1:9000"},
	}
	for name, addrs := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := LoadServer(env(map[string]string{EnvAdminAddr: addrs[0], EnvDataAddr: addrs[1]}))
			if err != nil {
				t.Fatalf("LoadServer() error = %v", err)
			}
			if got.AdminAddr != addrs[0] || got.DataAddr != addrs[1] {
				t.Fatalf("addresses = %s, %s; want %s, %s", got.AdminAddr, got.DataAddr, addrs[0], addrs[1])
			}
		})
	}
}

// covers: FR-001, FR-002
func TestLoadServer_AddressClash_ReportedWithOtherProblems(t *testing.T) {
	_, err := LoadServer(env(map[string]string{EnvAdminAddr: "127.0.0.1:9000", EnvDataAddr: "127.0.0.1:9000", EnvMaxDelayMs: "0", EnvNoMatchStatus: "200"}))
	if err == nil {
		t.Fatal("LoadServer() succeeded")
	}
	for _, want := range []string{EnvMaxDelayMs, EnvNoMatchStatus, EnvDataAddr + " must differ from " + EnvAdminAddr} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

// covers: AC-032
func TestLoadServer_InvalidNoMatchStatus_FailsNamingVariable(t *testing.T) {
	for _, v := range []string{"200", "600", "abc", "399", "4o4", " 404", "404.0", "99999999999999999999"} {
		t.Run(v, func(t *testing.T) {
			_, err := LoadServer(env(map[string]string{EnvNoMatchStatus: v}))
			if err == nil || !strings.Contains(err.Error(), EnvNoMatchStatus) {
				t.Fatalf("error = %v, want one naming %s", err, EnvNoMatchStatus)
			}
		})
	}
}

// covers: FR-008
func TestLoadServer_NoMatchStatusBounds_Accepted(t *testing.T) {
	for _, want := range []int{400, 418, 599} {
		t.Run(strconv.Itoa(want), func(t *testing.T) {
			got, err := LoadServer(env(map[string]string{EnvNoMatchStatus: strconv.Itoa(want)}))
			if err != nil || got.NoMatchStatus != want {
				t.Fatalf("NoMatchStatus = %d, error = %v", got.NoMatchStatus, err)
			}
		})
	}
}

// covers: FR-003, FR-004, FR-008
func TestLoadServer_StorageSettings_DefaultsAndValues(t *testing.T) {
	tests := map[string]struct {
		vars     map[string]string
		storage  Storage
		dataDir  string
		interval time.Duration
	}{
		"defaults":       {vars: nil, storage: StorageEmbedded, dataDir: "./data", interval: time.Minute},
		"embedded":       {vars: map[string]string{EnvStorage: "embedded"}, storage: StorageEmbedded, dataDir: "./data", interval: time.Minute},
		"memory":         {vars: map[string]string{EnvStorage: "memory"}, storage: StorageMemory, dataDir: "./data", interval: time.Minute},
		"relative dir":   {vars: map[string]string{EnvDataDir: "store/mocks"}, storage: StorageEmbedded, dataDir: "store/mocks", interval: time.Minute},
		"interval 1":     {vars: map[string]string{EnvPurgeInterval: "1"}, storage: StorageEmbedded, dataDir: "./data", interval: time.Second},
		"interval 86400": {vars: map[string]string{EnvPurgeInterval: "86400"}, storage: StorageEmbedded, dataDir: "./data", interval: 24 * time.Hour},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := LoadServer(env(tc.vars))

			if err != nil {
				t.Fatalf("LoadServer() error = %v", err)
			}
			if got.Storage != tc.storage || got.DataDir != tc.dataDir || got.PurgeInterval != tc.interval {
				t.Fatalf("storage = %q, data dir = %q, interval = %v; want %q, %q, %v",
					got.Storage, got.DataDir, got.PurgeInterval, tc.storage, tc.dataDir, tc.interval)
			}
		})
	}
}

// covers: FR-004, AC-013
func TestLoadServer_UnknownStorage_FailsNamingVariableAndAcceptedValues(t *testing.T) {
	for _, v := range []string{"disk", "Embedded", "MEMORY", " memory", "mongo"} {
		t.Run(v, func(t *testing.T) {
			_, err := LoadServer(env(map[string]string{EnvStorage: v}))

			if err == nil {
				t.Fatal("LoadServer() succeeded")
			}
			for _, part := range []string{EnvStorage, `"embedded"`, `"memory"`} {
				if !strings.Contains(err.Error(), part) {
					t.Fatalf("error %q does not contain %s", err, part)
				}
			}
		})
	}
}

// covers: FR-008, AC-023
func TestLoadServer_InvalidPurgeInterval_FailsNamingVariable(t *testing.T) {
	for _, v := range []string{"0", "-1", "abc", "1.5", "9223372036854775807"} {
		t.Run(v, func(t *testing.T) {
			_, err := LoadServer(env(map[string]string{EnvPurgeInterval: v}))

			if err == nil || !strings.Contains(err.Error(), EnvPurgeInterval) {
				t.Fatalf("LoadServer() error = %v, want one naming %s", err, EnvPurgeInterval)
			}
		})
	}
}

// covers: FR-003
func TestLoadServer_EmptyDataDir_FailsNamingVariable(t *testing.T) {
	_, err := LoadServer(env(map[string]string{EnvDataDir: ""}))

	if err == nil || !strings.Contains(err.Error(), EnvDataDir+" must not be empty") {
		t.Fatalf("LoadServer() error = %v, want one naming %s", err, EnvDataDir)
	}
}

// covers: FR-004, FR-008
func TestLoadServer_StorageProblems_ReportedWithOtherProblems(t *testing.T) {
	_, err := LoadServer(env(map[string]string{
		EnvMaxDelayMs:    "0",
		EnvStorage:       "disk",
		EnvDataDir:       "",
		EnvPurgeInterval: "abc",
	}))

	if err == nil {
		t.Fatal("LoadServer() succeeded")
	}
	msg := err.Error()
	d, s, dir, p := strings.Index(msg, EnvMaxDelayMs), strings.Index(msg, EnvStorage), strings.Index(msg, EnvDataDir), strings.Index(msg, EnvPurgeInterval)
	if d < 0 || s < 0 || dir < 0 || p < 0 || !(d < s && s < dir && dir < p) {
		t.Fatalf("error %q does not list every problem in reading order", msg)
	}
}
