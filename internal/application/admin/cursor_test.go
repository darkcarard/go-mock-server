package admin

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/ports"
)

var (
	cursorKey   = bytes.Repeat([]byte{0x42}, 32)
	cursorPos   = ports.Position{CreatedAt: time.Date(2026, 11, 25, 12, 0, 0, 123456789, time.UTC), ID: "00000000-0000-4000-8000-000000000007"}
	someFilters = listFilters{Namespace: "team-a", Method: "GET", Path: "/users/{id}", Locked: "true"}
)

func assertCursorError(t *testing.T, err error) {
	t.Helper()
	var qe *QueryError
	if !errors.Is(err, ErrInvalidQuery) || !errors.As(err, &qe) || qe.Param != "cursor" {
		t.Fatalf("error = %v, want a QueryError naming cursor", err)
	}
}

// covers: FR-013
func TestCursor_RoundTrip_ReturnsSamePosition(t *testing.T) {
	c := cursorCodec{key: cursorKey}
	zoned := cursorPos
	zoned.CreatedAt = cursorPos.CreatedAt.In(time.FixedZone("UTC+5", 5*3600))

	for name, pos := range map[string]ports.Position{"utc": cursorPos, "other zone": zoned} {
		t.Run(name, func(t *testing.T) {
			got, err := c.decode(c.encode(pos, someFilters), someFilters)
			if err != nil {
				t.Fatalf("decode() error = %v", err)
			}
			if got.ID != pos.ID || !got.CreatedAt.Equal(pos.CreatedAt) {
				t.Fatalf("decode() = %+v, want %+v", got, pos)
			}
		})
	}
}

// covers: FR-013
func TestCursor_Token_IsURLSafeAndOpaque(t *testing.T) {
	tok := cursorCodec{key: cursorKey}.encode(cursorPos, someFilters)
	for _, r := range tok {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			t.Fatalf("token %q has a character that is not URL-safe: %q", tok, r)
		}
	}
	if bytes.Contains([]byte(tok), []byte(cursorPos.ID)) {
		t.Errorf("token %q shows the ID in clear", tok)
	}
}

// covers: AC-056
func TestCursor_NotIssuedByServer_RejectedNamingCursor(t *testing.T) {
	c := cursorCodec{key: cursorKey}
	good := c.encode(cursorPos, someFilters)
	raw, _ := base64.RawURLEncoding.DecodeString(good)

	tampered := func(i int) string {
		b := bytes.Clone(raw)
		b[i] ^= 0x01
		return base64.RawURLEncoding.EncodeToString(b)
	}
	foreign := cursorCodec{key: bytes.Repeat([]byte{0x24}, 32)}.encode(cursorPos, someFilters)

	tokens := map[string]string{
		"empty":             "",
		"random text":       "hello",
		"not base64":        "!!!***",
		"padded base64":     base64.URLEncoding.EncodeToString(raw),
		"truncated":         good[:len(good)-1],
		"truncated payload": base64.RawURLEncoding.EncodeToString(raw[:cursorPayload]),
		"extended":          base64.RawURLEncoding.EncodeToString(append(bytes.Clone(raw), 0)),
		"tampered time":     tampered(0),
		"tampered id":       tampered(cursorTimeLen),
		"tampered digest":   tampered(cursorTimeLen + cursorIDLen),
		"tampered mac":      tampered(cursorPayload),
		"foreign key":       foreign,
		"random bytes":      base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{7}, cursorTokenLen)),
	}
	for name, tok := range tokens {
		t.Run(name, func(t *testing.T) {
			_, err := c.decode(tok, someFilters)
			assertCursorError(t, err)
		})
	}
}

// covers: AC-057
func TestCursor_OtherFilters_RejectedNamingCursor(t *testing.T) {
	c := cursorCodec{key: cursorKey}
	tok := c.encode(cursorPos, someFilters)

	change := map[string]func(*listFilters){
		"namespace":   func(f *listFilters) { f.Namespace = "team-b" },
		"method":      func(f *listFilters) { f.Method = "POST" },
		"path":        func(f *listFilters) { f.Path = "/users" },
		"status_code": func(f *listFilters) { f.StatusCode = "200" },
		"owner":       func(f *listFilters) { f.Owner = "bob" },
		"locked":      func(f *listFilters) { f.Locked = "false" },
		"deleted":     func(f *listFilters) { f.Deleted = "true" },
		"no filters":  func(f *listFilters) { *f = listFilters{} },
	}
	for name, mutate := range change {
		t.Run(name, func(t *testing.T) {
			other := someFilters
			mutate(&other)
			_, err := c.decode(tok, other)
			assertCursorError(t, err)
		})
	}
}

// covers: AC-057
func TestCursor_SeparatorInPath_DoesNotCollideWithOtherFields(t *testing.T) {
	c := cursorCodec{key: cursorKey}
	a := listFilters{Path: "/a\x1f200", StatusCode: ""}
	b := listFilters{Path: "/a", StatusCode: "200"}

	_, err := c.decode(c.encode(cursorPos, a), b)

	assertCursorError(t, err)
}
