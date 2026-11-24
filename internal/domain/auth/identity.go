package auth

import (
	"errors"
	"strconv"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// Role is the permission level of an identity.
type Role string

const (
	// RoleAdmin may manage every mock.
	RoleAdmin Role = "admin"
	// RoleEditor may manage only the mocks it owns.
	RoleEditor Role = "editor"
)

// maxIdentityIDLen is the longest accepted identity ID (AC-007).
const maxIdentityIDLen = 64

var (
	errUnknownRole       = errors.New(`role must be "admin" or "editor"`)
	errInvalidIdentityID = errors.New("identity must be 1-" + strconv.Itoa(maxIdentityIDLen) + " characters from ASCII letters, digits, '-', '_' and '.'")
)

// ParseRole returns the role named by s. The match is exact and
// case-sensitive; any other value is an error that lists the allowed roles.
func ParseRole(s string) (Role, error) {
	switch r := Role(s); r {
	case RoleAdmin, RoleEditor:
		return r, nil
	default:
		return "", errUnknownRole
	}
}

// IdentityID names an authenticated identity. It becomes the owner_id of the
// mocks the identity creates.
type IdentityID string

// ParseIdentityID validates s as an identity ID: 1 to 64 characters from
// ASCII letters, digits, '-', '_' and '.'.
func ParseIdentityID(s string) (IdentityID, error) {
	if len(s) == 0 || len(s) > maxIdentityIDLen {
		return "", errInvalidIdentityID
	}
	for i := 0; i < len(s); i++ {
		if !isIdentityByte(s[i]) {
			return "", errInvalidIdentityID
		}
	}
	return IdentityID(s), nil
}

func isIdentityByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	case c == '-', c == '_', c == '.':
		return true
	default:
		return false
	}
}

// Identity is an authenticated principal: who it is and what it may do.
type Identity struct {
	ID   IdentityID
	Role Role
}

// OwnerID returns the owner_id recorded on the mocks this identity creates.
func (i Identity) OwnerID() mock.OwnerID {
	return mock.OwnerID(i.ID)
}

// IsAdmin reports whether the identity has the admin role.
func (i Identity) IsAdmin() bool {
	return i.Role == RoleAdmin
}
