package auth

import (
	"errors"
	"strings"
	"testing"
)

// Test keys: 32+ printable ASCII characters, distinct.
var (
	keyA = "key-A-" + strings.Repeat("a", 40)
	keyB = "key-B-" + strings.Repeat("b", 40)
	keyC = "key-C-" + strings.Repeat("c", 40)
	// keySym is a key that is not a valid identity ID (it contains '/' and
	// '+'), as a key pasted into the identity field usually is.
	keySym = "key/S+" + strings.Repeat("s", 40)
)

// configProblems asserts err is a *ConfigError and returns its problems.
func configProblems(t *testing.T, err error) []EntryProblem {
	t.Helper()
	var cerr *ConfigError
	if !errors.As(err, &cerr) {
		t.Fatalf("error = %v, want *ConfigError", err)
	}
	return cerr.Problems
}

// assertNoKeys fails if msg contains any of the keys.
func assertNoKeys(t *testing.T, msg string, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if k != "" && strings.Contains(msg, k) {
			t.Fatalf("error message %q discloses a configured key", msg)
		}
	}
}

func TestNewKeyring_ValidEntries_Accepted(t *testing.T) {
	kr, err := NewKeyring([]KeyEntry{
		{Identity: "alice", Role: "admin", Key: keyA},
		{Identity: "ci-orders", Role: "editor", Key: keyB},
		{Identity: "ci-orders", Role: "editor", Key: keyC},
	})
	if err != nil {
		t.Fatalf("NewKeyring() error = %v", err)
	}
	if len(kr.entries) != 3 {
		t.Fatalf("keyring has %d entries, want 3", len(kr.entries))
	}
}

// covers: AC-003
func TestNewKeyring_NoEntries_RequiresAtLeastOneKey(t *testing.T) {
	for _, entries := range [][]KeyEntry{nil, {}} {
		_, err := NewKeyring(entries)
		problems := configProblems(t, err)
		if len(problems) != 1 || problems[0].Index != -1 || !strings.Contains(err.Error(), "at least one key is required") {
			t.Fatalf("error = %v, want a single 'at least one key is required' problem", err)
		}
	}
}

// covers: AC-004, AC-009
func TestNewKeyring_InvalidKey_NamesEntryWithoutKey(t *testing.T) {
	tests := []struct {
		name string
		key  string
	}{
		{"31 bytes", strings.Repeat("k", 31)},
		{"257 bytes", strings.Repeat("k", 257)},
		{"contains a space", strings.Repeat("k", 20) + " " + strings.Repeat("k", 20)},
		{"contains a tab", strings.Repeat("k", 20) + "\t" + strings.Repeat("k", 20)},
		{"non-ASCII byte", strings.Repeat("k", 20) + "ñ" + strings.Repeat("k", 20)},
		{"DEL byte (0x7F)", strings.Repeat("k", 20) + "\x7f" + strings.Repeat("k", 20)},
		{"empty", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewKeyring([]KeyEntry{
				{Identity: "alice", Role: "admin", Key: keyA},
				{Identity: "bob", Role: "editor", Key: tt.key},
			})
			problems := configProblems(t, err)
			if len(problems) != 1 || problems[0].Index != 1 || problems[0].Identity != "bob" {
				t.Fatalf("problems = %+v, want one problem on admin_keys[1] (bob)", problems)
			}
			if !strings.Contains(err.Error(), `admin_keys[1] (identity "bob")`) {
				t.Fatalf("error %q does not name the entry", err)
			}
			assertNoKeys(t, err.Error(), keyA, tt.key)
		})
	}
}

func TestNewKeyring_KeyLengthBounds_32And256Accepted(t *testing.T) {
	_, err := NewKeyring([]KeyEntry{
		{Identity: "a", Role: "admin", Key: strings.Repeat("x", 32)},
		{Identity: "b", Role: "editor", Key: strings.Repeat("y", 256)},
		{Identity: "c", Role: "editor", Key: "!" + strings.Repeat("~", 31)},
	})
	if err != nil {
		t.Fatalf("NewKeyring() error = %v", err)
	}
}

// covers: AC-005, AC-009
func TestNewKeyring_DuplicateKey_NamesBothEntries(t *testing.T) {
	_, err := NewKeyring([]KeyEntry{
		{Identity: "alice", Role: "admin", Key: keyA},
		{Identity: "bob", Role: "editor", Key: keyB},
		{Identity: "carol", Role: "editor", Key: keyA},
	})
	problems := configProblems(t, err)
	if len(problems) != 1 || problems[0].Index != 2 {
		t.Fatalf("problems = %+v, want one problem on admin_keys[2]", problems)
	}
	msg := err.Error()
	for _, want := range []string{`admin_keys[2] (identity "carol")`, `admin_keys[0] (identity "alice")`} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error %q does not name %s", msg, want)
		}
	}
	assertNoKeys(t, msg, keyA, keyB)
}

// covers: AC-006
func TestNewKeyring_UnknownRole_NamesEntryAndAllowedRoles(t *testing.T) {
	_, err := NewKeyring([]KeyEntry{{Identity: "bob", Role: "superuser", Key: keyB}})
	problems := configProblems(t, err)
	if len(problems) != 1 || problems[0].Index != 0 {
		t.Fatalf("problems = %+v, want one problem on admin_keys[0]", problems)
	}
	msg := err.Error()
	for _, want := range []string{`admin_keys[0] (identity "bob")`, `"admin"`, `"editor"`} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error %q does not contain %s", msg, want)
		}
	}
}

// covers: AC-007, AC-009
func TestNewKeyring_InvalidIdentity_NamesEntryByPositionOnly(t *testing.T) {
	for _, identity := range []string{"", strings.Repeat("i", 65), "bob smith", "bob@x", keySym} {
		t.Run(identity, func(t *testing.T) {
			_, err := NewKeyring([]KeyEntry{
				{Identity: "alice", Role: "admin", Key: keyA},
				{Identity: identity, Role: "editor", Key: keyB},
			})
			problems := configProblems(t, err)
			if len(problems) != 1 || problems[0].Index != 1 || problems[0].Identity != "" {
				t.Fatalf("problems = %+v, want one problem on admin_keys[1] with no identity", problems)
			}
			msg := err.Error()
			if !strings.Contains(msg, "admin_keys[1]: ") {
				t.Fatalf("error %q does not name the entry by position", msg)
			}
			if identity != "" && strings.Contains(msg, identity) {
				t.Fatalf("error %q echoes the invalid identity", msg)
			}
			assertNoKeys(t, msg, keyA, keyB, keySym)
		})
	}
}

// covers: AC-005, AC-009
func TestNewKeyring_DuplicateKeyOfInvalidIdentity_NotEchoed(t *testing.T) {
	_, err := NewKeyring([]KeyEntry{
		{Identity: keySym, Role: "editor", Key: keyA},
		{Identity: "bob", Role: "editor", Key: keyA},
	})
	msg := err.Error()
	if !strings.Contains(msg, `admin_keys[1] (identity "bob"): same key as admin_keys[0]`) {
		t.Fatalf("error %q does not name both entries", msg)
	}
	assertNoKeys(t, msg, keyA, keySym)
}

// covers: AC-008
func TestNewKeyring_IdentityWithTwoRoles_NamesIdentity(t *testing.T) {
	_, err := NewKeyring([]KeyEntry{
		{Identity: "ci-orders", Role: "editor", Key: keyA},
		{Identity: "ci-orders", Role: "admin", Key: keyB},
	})
	problems := configProblems(t, err)
	if len(problems) != 1 || problems[0].Index != 1 {
		t.Fatalf("problems = %+v, want one problem on admin_keys[1]", problems)
	}
	msg := err.Error()
	for _, want := range []string{`identity "ci-orders"`, `"editor"`, `"admin"`, "admin_keys[0]"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error %q does not contain %s", msg, want)
		}
	}
}

// covers: AC-004, AC-005, AC-006, AC-007, AC-009
func TestNewKeyring_SeveralProblems_AllReportedInOrderWithoutKeys(t *testing.T) {
	short := "short-key"
	_, err := NewKeyring([]KeyEntry{
		{Identity: "alice", Role: "admin", Key: keyA},
		{Identity: "bad id", Role: "root", Key: short},
		{Identity: "carol", Role: "editor", Key: keyA},
	})
	problems := configProblems(t, err)
	wantIndexes := []int{1, 1, 1, 2}
	if len(problems) != len(wantIndexes) {
		t.Fatalf("problems = %+v, want %d", problems, len(wantIndexes))
	}
	for i, p := range problems {
		if p.Index != wantIndexes[i] {
			t.Fatalf("problem %d index = %d, want %d (problems %+v)", i, p.Index, wantIndexes[i], problems)
		}
	}
	assertNoKeys(t, err.Error(), keyA, short)
}

func mustKeyring(t *testing.T, entries ...KeyEntry) *Keyring {
	t.Helper()
	kr, err := NewKeyring(entries)
	if err != nil {
		t.Fatalf("NewKeyring() error = %v", err)
	}
	return kr
}

// covers: AC-001, AC-002
func TestKeyring_Authenticate_ConfiguredKeys_ReturnBoundIdentity(t *testing.T) {
	kr := mustKeyring(t,
		KeyEntry{Identity: "alice", Role: "admin", Key: keyA},
		KeyEntry{Identity: "ci-orders", Role: "editor", Key: keyB},
		KeyEntry{Identity: "ci-orders", Role: "editor", Key: keyC},
	)
	tests := []struct {
		name  string
		token string
		want  Identity
	}{
		{"key-A", keyA, Identity{ID: "alice", Role: RoleAdmin}},
		{"key-B", keyB, Identity{ID: "ci-orders", Role: RoleEditor}},
		{"rotated key of ci-orders", keyC, Identity{ID: "ci-orders", Role: RoleEditor}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := kr.Authenticate(tt.token)
			if !ok || got != tt.want {
				t.Fatalf("Authenticate() = %+v, %v; want %+v, true", got, ok, tt.want)
			}
		})
	}
}

// covers: FR-001
func TestKeyring_Authenticate_UnknownTokens_Rejected(t *testing.T) {
	kr := mustKeyring(t, KeyEntry{Identity: "alice", Role: "admin", Key: keyA})
	tests := []struct {
		name  string
		token string
	}{
		{"unknown key", keyB},
		{"differs only in case", strings.ToUpper(keyA)},
		{"prefix of a key", keyA[:len(keyA)-1]},
		{"key plus a byte", keyA + "x"},
		{"257 bytes", strings.Repeat("a", 257)},
		{"empty", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, ok := kr.Authenticate(tt.token); ok || got != (Identity{}) {
				t.Fatalf("Authenticate() = %+v, %v; want zero identity, false", got, ok)
			}
		})
	}
}

func TestKeyring_Authenticate_ZeroOrNilKeyring_RejectsEverything(t *testing.T) {
	var nilKR *Keyring
	if _, ok := nilKR.Authenticate(keyA); ok {
		t.Fatal("nil keyring authenticated a token")
	}
	if _, ok := (&Keyring{}).Authenticate(keyA); ok {
		t.Fatal("zero keyring authenticated a token")
	}
}

// covers: AC-001, AC-002
func TestKeyring_Authenticate_MatchAtEveryPosition_ReturnsThatIdentity(t *testing.T) {
	entries := make([]KeyEntry, 0, 10)
	for i := 0; i < 10; i++ {
		entries = append(entries, KeyEntry{Identity: "id-" + string(rune('a'+i)), Role: "editor", Key: strings.Repeat(string(rune('a'+i)), 40)})
	}
	kr := mustKeyring(t, entries...)
	for _, e := range entries {
		got, ok := kr.Authenticate(e.Key)
		if !ok || string(got.ID) != e.Identity {
			t.Fatalf("Authenticate(key of %s) = %+v, %v", e.Identity, got, ok)
		}
	}
}
