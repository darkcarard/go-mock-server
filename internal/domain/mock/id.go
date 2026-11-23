package mock

import (
	"fmt"
	"io"
)

// ID is the server-assigned identifier of a mock: a lowercase UUIDv4 in the
// form xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx, where y is one of 8, 9, a or b.
type ID string

const (
	idLength = 36
	hexDigit = "0123456789abcdef"
)

// NewID reads 16 random bytes from r and formats them as a UUIDv4. Production
// code passes crypto/rand.Reader; tests pass a deterministic reader.
func NewID(r io.Reader) (ID, error) {
	var b [16]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return "", fmt.Errorf("generating mock id: %w", err)
	}
	b[6] = b[6]&0x0f | 0x40 // version 4
	b[8] = b[8]&0x3f | 0x80 // RFC 9562 variant

	out := make([]byte, 0, idLength)
	for i, v := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out = append(out, '-')
		}
		out = append(out, hexDigit[v>>4], hexDigit[v&0x0f])
	}
	return ID(out), nil
}

// ParseID validates s as an ID produced by NewID. Anything else, including an
// uppercase UUID or another UUID version, fails with an ErrInvalidMock error
// that names the id field.
func ParseID(s string) (ID, error) {
	if !isUUIDv4(s) {
		return "", validationError([]FieldError{{Field: "id", Reason: "must be a lowercase UUIDv4"}})
	}
	return ID(s), nil
}

func isUUIDv4(s string) bool {
	if len(s) != idLength {
		return false
	}
	for i := 0; i < idLength; i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		case 14:
			if c != '4' {
				return false
			}
		case 19:
			if c != '8' && c != '9' && c != 'a' && c != 'b' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return false
			}
		}
	}
	return true
}
