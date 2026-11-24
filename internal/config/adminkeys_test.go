package config

import (
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"

	"github.com/darkcarard/go-mock-server/internal/domain/auth"
)

var (
	keyA = "key-A/" + strings.Repeat("a", 40)
	keyB = "key-B/" + strings.Repeat("b", 40)
)

var validJSON = `[
  {"identity": "alice",     "role": "admin",  "key": "` + keyA + `"},
  {"identity": "ci-orders", "role": "editor", "key": "` + keyB + `"}
]`

// env returns a lookupEnv backed by vars.
func env(vars map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		v, ok := vars[name]
		return v, ok
	}
}

// files returns a readFile backed by contents; missing paths fail with
// fs.ErrNotExist.
func files(contents map[string]string) func(string) ([]byte, error) {
	return func(path string) ([]byte, error) {
		c, ok := contents[path]
		if !ok {
			return nil, &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
		}
		return []byte(c), nil
	}
}

var noFiles = files(nil)

// covers: AC-001
func TestLoadAdminKeys_InlineAndFile_SameEntriesThatAuthenticate(t *testing.T) {
	want := []auth.KeyEntry{
		{Identity: "alice", Role: "admin", Key: keyA},
		{Identity: "ci-orders", Role: "editor", Key: keyB},
	}
	tests := []struct {
		name     string
		vars     map[string]string
		readFile func(string) ([]byte, error)
	}{
		{"inline", map[string]string{EnvAdminKeys: validJSON}, noFiles},
		{"file", map[string]string{EnvAdminKeysFile: "/run/secrets/keys.json"}, files(map[string]string{"/run/secrets/keys.json": validJSON})},
		{"file with empty inline", map[string]string{EnvAdminKeys: "", EnvAdminKeysFile: "/k.json"}, files(map[string]string{"/k.json": validJSON})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := LoadAdminKeys(env(tt.vars), tt.readFile)
			if err != nil {
				t.Fatalf("LoadAdminKeys() error = %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("entries = %+v, want %+v", got, want)
			}
			kr, err := auth.NewKeyring(got)
			if err != nil {
				t.Fatalf("NewKeyring() error = %v", err)
			}
			if who, ok := kr.Authenticate(keyA); !ok || who != (auth.Identity{ID: "alice", Role: auth.RoleAdmin}) {
				t.Fatalf("Authenticate(key-A) = %+v, %v", who, ok)
			}
			if who, ok := kr.Authenticate(keyB); !ok || who != (auth.Identity{ID: "ci-orders", Role: auth.RoleEditor}) {
				t.Fatalf("Authenticate(key-B) = %+v, %v", who, ok)
			}
		})
	}
}

func TestLoadAdminKeys_BothSet_FailsAsAmbiguous(t *testing.T) {
	_, err := LoadAdminKeys(env(map[string]string{EnvAdminKeys: validJSON, EnvAdminKeysFile: "/k.json"}), files(map[string]string{"/k.json": validJSON}))
	if err == nil || !strings.Contains(err.Error(), EnvAdminKeys) || !strings.Contains(err.Error(), EnvAdminKeysFile) {
		t.Fatalf("error = %v, want an ambiguity error naming both variables", err)
	}
	assertNoKey(t, err)
}

// covers: AC-003
func TestLoadAdminKeys_NeitherSet_NoEntriesAndKeyringRequiresOne(t *testing.T) {
	for name, vars := range map[string]map[string]string{
		"unset": {},
		"empty": {EnvAdminKeys: "", EnvAdminKeysFile: ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := LoadAdminKeys(env(vars), noFiles)
			if err != nil || len(got) != 0 {
				t.Fatalf("LoadAdminKeys() = %v, %v; want no entries and no error", got, err)
			}
			if _, err := auth.NewKeyring(got); err == nil || !strings.Contains(err.Error(), "at least one key is required") {
				t.Fatalf("NewKeyring() error = %v, want 'at least one key is required'", err)
			}
		})
	}
}

// covers: AC-003
func TestLoadAdminKeys_EmptyArrayOrNull_NoEntries(t *testing.T) {
	for _, in := range []string{"[]", "null", " [ ] \n"} {
		got, err := LoadAdminKeys(env(map[string]string{EnvAdminKeys: in}), noFiles)
		if err != nil || len(got) != 0 {
			t.Fatalf("LoadAdminKeys(%q) = %v, %v; want no entries", in, got, err)
		}
	}
}

// covers: AC-009
func TestLoadAdminKeys_InvalidInput_FailsWithoutEchoingKeys(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{"unquoted key at the syntax error", `[{"identity":"alice","role":"admin","key":` + keyA + `}]`},
		{"unterminated key string", `[{"identity":"alice","role":"admin","key":"` + keyA},
		{"unknown field named like a key", `[{"identity":"alice","role":"admin","` + keyA + `":"x"}]`},
		{"unknown field", `[{"identity":"alice","role":"admin","key":"` + keyB + `","comment":"` + keyA + `"}]`},
		{"trailing data", validJSON + ` {"key":"` + keyA + `"}`},
		{"two arrays", validJSON + validJSON},
		{"object instead of array", `{"identity":"alice","role":"admin","key":"` + keyA + `"}`},
		{"key of wrong type", `[{"identity":"alice","role":"admin","key":12345678901234567890123456789012}]`},
		{"key as array", `[{"identity":"alice","role":"admin","key":["` + keyA + `"]}]`},
		{"over 1 MiB", `[{"identity":"alice","role":"admin","key":"` + keyA + `"}]` + strings.Repeat(" ", maxAdminKeysBytes)},
	}
	for _, tt := range tests {
		for _, source := range []string{"inline", "file"} {
			t.Run(tt.name+"/"+source, func(t *testing.T) {
				vars := map[string]string{EnvAdminKeys: tt.in}
				readFile := noFiles
				if source == "file" {
					vars = map[string]string{EnvAdminKeysFile: "/k.json"}
					readFile = files(map[string]string{"/k.json": tt.in})
				}
				got, err := LoadAdminKeys(env(vars), readFile)
				if err == nil {
					t.Fatalf("LoadAdminKeys() = %+v, want an error", got)
				}
				if !strings.HasPrefix(err.Error(), "admin keys: ") {
					t.Fatalf("error %q lacks the admin keys prefix", err)
				}
				assertNoKey(t, err)
				if strings.Contains(err.Error(), "json:") || strings.Contains(err.Error(), "invalid character") {
					t.Fatalf("error %q leaks a raw decoder message", err)
				}
			})
		}
	}
}

func TestLoadAdminKeys_WrongTypes_NameTheRightLevel(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{`["abc"]`, "an array entry"},
		{`[{"identity":"alice","role":"admin","key":"x"}, 7]`, "an array entry"},
		{`{"identity":"alice"}`, "the top level"},
		{`"abc"`, "the top level"},
		{`[{"identity":"alice","role":"admin","key":1}]`, `field "0.key"`},
	}
	for _, tt := range tests {
		_, err := LoadAdminKeys(env(map[string]string{EnvAdminKeys: tt.in}), noFiles)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Fatalf("LoadAdminKeys(%s) error = %v, want it to mention %s", tt.in, err, tt.want)
		}
	}
}

func TestLoadAdminKeys_ExactlyOneMiB_Accepted(t *testing.T) {
	in := validJSON + strings.Repeat(" ", maxAdminKeysBytes-len(validJSON))
	if _, err := LoadAdminKeys(env(map[string]string{EnvAdminKeys: in}), noFiles); err != nil {
		t.Fatalf("LoadAdminKeys() error = %v for exactly 1 MiB", err)
	}
}

func TestLoadAdminKeys_ReadFileError_WrapsCauseWithoutPath(t *testing.T) {
	_, err := LoadAdminKeys(env(map[string]string{EnvAdminKeysFile: "/missing/keys.json"}), noFiles)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error = %v, want it to wrap fs.ErrNotExist", err)
	}
	if strings.Contains(err.Error(), "/missing/keys.json") {
		t.Fatalf("error %q echoes the path", err)
	}
	if !strings.Contains(err.Error(), EnvAdminKeysFile) {
		t.Fatalf("error %q does not name the variable", err)
	}
}

func TestLoadAdminKeys_NonPathReadError_HiddenButReachable(t *testing.T) {
	secretish := "/etc/" + keyA
	cause := errors.New("custom failure for " + secretish)
	_, err := LoadAdminKeys(env(map[string]string{EnvAdminKeysFile: secretish}), func(string) ([]byte, error) { return nil, cause })
	if !errors.Is(err, cause) {
		t.Fatalf("error = %v, want it to wrap the cause", err)
	}
	assertNoKey(t, err)
}

// covers: AC-009
func TestLoadAdminKeys_KeysJSONInFileVariable_NotEchoed(t *testing.T) {
	// The operator puts the keys JSON into the file variable by mistake;
	// it is then used as a path. Exercise both a typical os.ReadFile error
	// (a *fs.PathError that quotes the path) and the missing-file case.
	readFile := func(path string) ([]byte, error) {
		return nil, &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
	}
	_, err := LoadAdminKeys(env(map[string]string{EnvAdminKeysFile: validJSON}), readFile)
	if err == nil {
		t.Fatal("LoadAdminKeys() succeeded, want a read error")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error = %v, want it to wrap fs.ErrNotExist", err)
	}
	assertNoKey(t, err)
	if strings.Contains(err.Error(), "alice") {
		t.Fatalf("error %q echoes the variable's content", err)
	}
}

func assertNoKey(t *testing.T, err error) {
	t.Helper()
	for _, k := range []string{keyA, keyB, "12345678901234567890123456789012"} {
		if strings.Contains(err.Error(), k) {
			t.Fatalf("error %q discloses key material", err)
		}
	}
}
