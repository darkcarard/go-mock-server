package auth

import (
	"fmt"
	"strings"
	"testing"
)

// benchKeyring returns a keyring with 100 entries. Every key is 31 "k"
// characters followed by a distinct three-digit suffix, so all keys share a
// 31-character prefix.
func benchKeyring(b *testing.B) (*Keyring, []string) {
	b.Helper()
	entries := make([]KeyEntry, 100)
	keys := make([]string, 100)
	for i := range entries {
		keys[i] = strings.Repeat("k", 31) + fmt.Sprintf("%03d", i)
		entries[i] = KeyEntry{Identity: fmt.Sprintf("id-%03d", i), Role: "editor", Key: keys[i]}
	}
	kr, err := NewKeyring(entries)
	if err != nil {
		b.Fatalf("NewKeyring() error = %v", err)
	}
	return kr, keys
}

// BenchmarkAuthenticate_100Keys authenticates with 100 configured keys; the
// match is the last entry, the worst case for an early-exit implementation.
//
// covers: admin-auth/NFR-001
func BenchmarkAuthenticate_100Keys(b *testing.B) {
	kr, keys := benchKeyring(b)
	token := keys[len(keys)-1]
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := kr.Authenticate(token); !ok {
			b.Fatal("valid key rejected")
		}
	}
}

// BenchmarkAuthenticate_SharedPrefix rejects a wrong key sharing its first
// 31 characters with every configured key. Compare its ns/op with
// BenchmarkAuthenticate_NoSharedPrefix.
//
// covers: admin-auth/NFR-002
func BenchmarkAuthenticate_SharedPrefix(b *testing.B) {
	kr, _ := benchKeyring(b)
	token := strings.Repeat("k", 31) + "zzz"
	for b.Loop() {
		if _, ok := kr.Authenticate(token); ok {
			b.Fatal("wrong key accepted")
		}
	}
}

// BenchmarkAuthenticate_NoSharedPrefix rejects a wrong key of the same
// length sharing no prefix.
//
// covers: admin-auth/NFR-002
func BenchmarkAuthenticate_NoSharedPrefix(b *testing.B) {
	kr, _ := benchKeyring(b)
	token := strings.Repeat("q", 34)
	for b.Loop() {
		if _, ok := kr.Authenticate(token); ok {
			b.Fatal("wrong key accepted")
		}
	}
}
