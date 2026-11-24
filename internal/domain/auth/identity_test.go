package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

func TestParseRole_KnownAndUnknown_AcceptsOnlyAdminAndEditor(t *testing.T) {
	tests := []struct {
		in      string
		want    Role
		wantErr bool
	}{
		{"admin", RoleAdmin, false},
		{"editor", RoleEditor, false},
		{"Admin", "", true},
		{"EDITOR", "", true},
		{"viewer", "", true},
		{"", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseRole(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseRole(%q) error = %v, wantErr %v", tt.in, err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("ParseRole(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if err != nil && !(strings.Contains(err.Error(), "admin") && strings.Contains(err.Error(), "editor")) {
				t.Fatalf("error %q must list the allowed roles", err)
			}
		})
	}
}

// covers: AC-007
func TestParseIdentityID_Format_AcceptsOnlyValidIDs(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantErr bool
	}{
		{"simple", "alice", false},
		{"all allowed characters", "CI-orders_v2.prod", false},
		{"single character", "a", false},
		{"64 characters", strings.Repeat("a", 64), false},
		{"empty", "", true},
		{"65 characters", strings.Repeat("a", 65), true},
		{"space", "bad id", true},
		{"at sign", "bob@x", true},
		{"slash", "team/bob", true},
		{"non-ASCII", "josé", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseIdentityID(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseIdentityID(%q) error = %v, wantErr %v", tt.in, err, tt.wantErr)
			}
			if !tt.wantErr && got != IdentityID(tt.in) {
				t.Fatalf("ParseIdentityID(%q) = %q", tt.in, got)
			}
		})
	}
}

func TestIdentity_IsAdmin_OnlyForAdminRole(t *testing.T) {
	if !(Identity{ID: "alice", Role: RoleAdmin}).IsAdmin() {
		t.Fatal("admin identity must be admin")
	}
	if (Identity{ID: "bob", Role: RoleEditor}).IsAdmin() {
		t.Fatal("editor identity must not be admin")
	}
}

// covers: AC-020
func TestIdentity_OwnerID_BecomesOwnerOfCreatedMock(t *testing.T) {
	bob := Identity{ID: "bob", Role: RoleEditor}
	if got := bob.OwnerID(); got != mock.OwnerID("bob") {
		t.Fatalf("OwnerID() = %q, want bob", got)
	}

	def := mock.Definition{
		Method:     "GET",
		Path:       "/users/{id}",
		StatusCode: 200,
		BodyKind:   mock.BodyJSON,
		Body:       []byte(`{"ok":true}`),
	}
	lim := mock.Limits{MaxDelayMs: 1000, MaxTTLSeconds: 3600, MaxTemplateBytes: 1024, MaxCriteria: 4, MaxResponseHeaders: 4}
	m, err := mock.New("0f8fad5b-d9cb-469f-a165-70867728950e", bob.OwnerID(), def, time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC), lim)
	if err != nil {
		t.Fatalf("mock.New() error = %v", err)
	}
	if m.Owner() != "bob" {
		t.Fatalf("Owner() = %q, want bob", m.Owner())
	}
}
