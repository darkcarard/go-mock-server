package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"strconv"
)

// Key length bounds, in bytes (AC-004). They are public: the spec documents
// them, so rejecting a token by length leaks nothing secret.
const (
	minKeyLen = 32
	maxKeyLen = 256
)

// KeyEntry is one raw API key configuration entry. Callers should drop the
// entries once NewKeyring returns, so that raw keys do not outlive startup.
type KeyEntry struct {
	Identity string
	Role     string
	Key      string
}

// Keyring holds the configured API keys as SHA-256 digests bound to their
// identities. It never stores a raw key. A Keyring is immutable after
// NewKeyring and safe for concurrent use; the zero value authenticates
// nothing.
type Keyring struct {
	entries []keyringEntry
}

type keyringEntry struct {
	digest [sha256.Size]byte
	who    Identity
}

// NewKeyring validates every entry and builds the keyring. When the
// configuration is invalid it returns a *ConfigError listing every problem in
// input order (FR-002); no problem ever contains a key value (AC-009).
func NewKeyring(entries []KeyEntry) (*Keyring, error) {
	if len(entries) == 0 {
		return nil, &ConfigError{Problems: []EntryProblem{{Index: -1, Reason: "at least one key is required"}}}
	}

	type firstKey struct {
		index    int
		identity string // shown identity: empty when invalid
	}
	type firstRole struct {
		role  Role
		index int
	}
	var problems []EntryProblem
	keyIndex := make(map[[sha256.Size]byte]firstKey, len(entries))
	roleOf := make(map[IdentityID]firstRole, len(entries))
	parsed := make([]keyringEntry, len(entries))

	for i, e := range entries {
		id, idErr := ParseIdentityID(e.Identity)
		// An invalid identity is never echoed: it could be a key pasted
		// into the wrong field (FR-005). The entry is then named by its
		// position only.
		shown := ""
		if idErr == nil {
			shown = e.Identity
		}
		add := func(reason string) {
			problems = append(problems, EntryProblem{Index: i, Identity: shown, Reason: reason})
		}

		if idErr != nil {
			add(idErr.Error())
		}
		role, roleErr := ParseRole(e.Role)
		if roleErr != nil {
			add(roleErr.Error())
		}

		if !validKey(e.Key) {
			add("key must be " + strconv.Itoa(minKeyLen) + "-" + strconv.Itoa(maxKeyLen) + " printable ASCII characters without spaces")
		} else {
			parsed[i].digest = sha256.Sum256([]byte(e.Key))
			if prev, dup := keyIndex[parsed[i].digest]; dup {
				add("same key as " + entryRef(prev.index, prev.identity))
			} else {
				keyIndex[parsed[i].digest] = firstKey{index: i, identity: shown}
			}
		}

		if idErr == nil && roleErr == nil {
			if prev, seen := roleOf[id]; !seen {
				roleOf[id] = firstRole{role: role, index: i}
			} else if prev.role != role {
				add("identity " + strconv.Quote(string(id)) + " has role " + strconv.Quote(string(role)) +
					" but role " + strconv.Quote(string(prev.role)) + " in admin_keys[" + strconv.Itoa(prev.index) + "]")
			}
		}
		parsed[i].who = Identity{ID: id, Role: role}
	}

	if len(problems) > 0 {
		return nil, &ConfigError{Problems: problems}
	}
	// No problems: every parsed entry is valid.
	return &Keyring{entries: parsed}, nil
}

// Authenticate returns the identity bound to token, and false when no
// configured key matches. Tokens longer than the public maximum key length
// are rejected without hashing. Otherwise the token's SHA-256 digest is
// compared with every stored digest in constant time and the match is
// selected without branching, so the time taken does not depend on which
// entry matches or on how much of a configured key the token shares
// (ADR-002, NFR-002). The token itself is never retained.
func (k *Keyring) Authenticate(token string) (Identity, bool) {
	if k == nil || len(token) > maxKeyLen {
		return Identity{}, false
	}
	digest := sha256.Sum256([]byte(token))
	found, match := 0, 0
	for i := range k.entries {
		eq := subtle.ConstantTimeCompare(digest[:], k.entries[i].digest[:])
		match = subtle.ConstantTimeSelect(eq, i, match)
		found |= eq
	}
	if found != 1 {
		return Identity{}, false
	}
	return k.entries[match].who, true
}

// validKey reports whether key has an accepted length and only printable
// ASCII bytes other than space (0x21-0x7E).
func validKey(key string) bool {
	if len(key) < minKeyLen || len(key) > maxKeyLen {
		return false
	}
	for i := 0; i < len(key); i++ {
		if key[i] < 0x21 || key[i] > 0x7E {
			return false
		}
	}
	return true
}
