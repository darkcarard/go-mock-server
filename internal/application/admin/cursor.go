package admin

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"strings"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/ports"
)

// Cursor layout (ADR-007): payload = CreatedAt as Unix nanoseconds (8 bytes,
// big-endian) ‖ ID (36 bytes) ‖ SHA-256(filters)[:16]; token =
// base64.RawURLEncoding(payload ‖ HMAC-SHA256(key, payload)[:16]).
const (
	cursorTimeLen   = 8
	cursorIDLen     = 36
	cursorDigestLen = 16
	cursorMACLen    = 16
	cursorPayload   = cursorTimeLen + cursorIDLen + cursorDigestLen
	cursorTokenLen  = cursorPayload + cursorMACLen
)

// listFilters are the normalized filter values a cursor is bound to. An
// absent filter is the empty string; Deleted is "true" or empty, so that an
// explicit deleted=false and an absent deleted are the same listing.
type listFilters struct {
	Namespace, Method, Path, StatusCode, Owner, Locked, Deleted string
}

// canonical joins the filters with the unit separator in a fixed order. Only
// Path may itself contain the separator, and every field before it cannot, so
// the encoding is unambiguous.
func (f listFilters) canonical() string {
	return strings.Join([]string{f.Namespace, f.Method, f.Path, f.StatusCode, f.Owner, f.Locked, f.Deleted}, "\x1f")
}

func (f listFilters) digest() []byte {
	sum := sha256.Sum256([]byte(f.canonical()))
	return sum[:cursorDigestLen]
}

// cursorCodec issues and checks listing cursors under one HMAC key.
type cursorCodec struct {
	key []byte
}

// encode returns the token for continuing a listing with filters f after pos.
func (c cursorCodec) encode(pos ports.Position, f listFilters) string {
	payload := make([]byte, 0, cursorTokenLen)
	payload = binary.BigEndian.AppendUint64(payload, uint64(pos.CreatedAt.UnixNano()))
	payload = append(payload, pos.ID...)
	payload = append(payload, f.digest()...)
	return base64.RawURLEncoding.EncodeToString(append(payload, c.mac(payload)...))
}

// decode checks token and returns the position it continues after. It fails
// with a *QueryError on the cursor parameter when the token is malformed,
// was not issued under this key, or was issued for other filters.
func (c cursorCodec) decode(token string, f listFilters) (ports.Position, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != cursorTokenLen {
		return ports.Position{}, invalidCursor("was not issued by this server")
	}
	payload, mac := raw[:cursorPayload], raw[cursorPayload:]
	if !hmac.Equal(mac, c.mac(payload)) {
		return ports.Position{}, invalidCursor("was not issued by this server")
	}
	if !hmac.Equal(payload[cursorTimeLen+cursorIDLen:], f.digest()) {
		return ports.Position{}, invalidCursor("was issued for other filters")
	}
	nanos := int64(binary.BigEndian.Uint64(payload[:cursorTimeLen]))
	return ports.Position{
		CreatedAt: time.Unix(0, nanos).UTC(),
		ID:        mock.ID(payload[cursorTimeLen : cursorTimeLen+cursorIDLen]),
	}, nil
}

func (c cursorCodec) mac(payload []byte) []byte {
	h := hmac.New(sha256.New, c.key)
	h.Write(payload)
	return h.Sum(nil)[:cursorMACLen]
}

func invalidCursor(reason string) *QueryError {
	return &QueryError{Param: "cursor", Reason: reason}
}
