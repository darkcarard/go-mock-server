// Package config loads the server configuration from the process
// environment. Environment and file access are injected, so the package is
// testable without a real environment or file system.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"reflect"
	"strconv"

	"github.com/darkcarard/go-mock-server/internal/domain/auth"
)

// Environment variables that hold the Admin API keys (ADR-001). Exactly one
// of them may be set; the file is the recommended option.
const (
	// EnvAdminKeys holds the API key entries as inline JSON.
	EnvAdminKeys = "MOCKSERVER_ADMIN_KEYS"
	// EnvAdminKeysFile holds the path of a file with the same JSON.
	EnvAdminKeysFile = "MOCKSERVER_ADMIN_KEYS_FILE"
)

// maxAdminKeysBytes caps the inline value and the file content.
const maxAdminKeysBytes = 1 << 20

// adminKeyJSON is one entry of the configuration array.
type adminKeyJSON struct {
	Identity string `json:"identity"`
	Role     string `json:"role"`
	Key      string `json:"key"`
}

// LoadAdminKeys reads the API key entries from EnvAdminKeys or from the file
// named by EnvAdminKeysFile. It returns no entries when neither is set (an
// empty value counts as unset), so that auth.NewKeyring reports the missing
// keys. It fails when both are set, when the input exceeds 1 MiB, and on
// malformed JSON, unknown fields or trailing data. Errors never contain the
// configuration content, so no key value can leak through them (AC-009).
//
// lookupEnv is typically os.LookupEnv and readFile os.ReadFile. Read errors
// never contain the file path, because a misplaced value could be keys. Entries are
// returned unvalidated; auth.NewKeyring validates them.
func LoadAdminKeys(lookupEnv func(string) (string, bool), readFile func(string) ([]byte, error)) ([]auth.KeyEntry, error) {
	inline, _ := lookupEnv(EnvAdminKeys)
	path, _ := lookupEnv(EnvAdminKeysFile)

	var data []byte
	switch {
	case inline != "" && path != "":
		return nil, fmt.Errorf("admin keys: set only one of %s and %s", EnvAdminKeys, EnvAdminKeysFile)
	case inline != "":
		data = []byte(inline)
	case path != "":
		content, err := readFile(path)
		if err != nil {
			// The path is never echoed: it may be key material pasted into
			// the wrong variable (FR-005, AC-009).
			return nil, fmt.Errorf("admin keys: reading the file named by %s: %w", EnvAdminKeysFile, readCause(err))
		}
		data = content
	default:
		return nil, nil
	}

	if len(data) > maxAdminKeysBytes {
		return nil, fmt.Errorf("admin keys: configuration exceeds %d bytes", maxAdminKeysBytes)
	}
	return decodeAdminKeys(data)
}

// readCause returns the cause of a file read failure without the path. For
// an *fs.PathError that is its Err (for example fs.ErrNotExist or a syscall
// errno); any other error is hidden behind a generic message but kept
// reachable through errors.Is and errors.As.
func readCause(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) && pathErr.Err != nil {
		return pathErr.Err
	}
	return opaqueError{err: err}
}

// opaqueError hides the message of err, which may quote the path, while
// still unwrapping to it.
type opaqueError struct{ err error }

func (e opaqueError) Error() string { return "the file could not be read" }
func (e opaqueError) Unwrap() error { return e.err }

// decodeAdminKeys strictly decodes the JSON array. Decoder messages are
// replaced by offset-only messages, because they may quote the input.
func decodeAdminKeys(data []byte) ([]auth.KeyEntry, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	var raw []adminKeyJSON
	if err := dec.Decode(&raw); err != nil {
		return nil, sanitizeJSONError(err, dec.InputOffset())
	}
	if err := dec.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("admin keys: unexpected data after the JSON array at byte offset %d", dec.InputOffset())
	}

	entries := make([]auth.KeyEntry, 0, len(raw))
	for _, r := range raw {
		entries = append(entries, auth.KeyEntry{Identity: r.Identity, Role: r.Role, Key: r.Key})
	}
	return entries, nil
}

// sanitizeJSONError turns a decoding error into a message that carries only
// a byte offset and, for type errors, the expected field name, never input
// text. offset is the decoder position, used when the error has none.
func sanitizeJSONError(err error, offset int64) error {
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntaxErr):
		return errors.New("admin keys: malformed JSON at byte offset " + strconv.FormatInt(syntaxErr.Offset, 10))
	case errors.As(err, &typeErr):
		var where string
		switch {
		case typeErr.Type == reflect.TypeFor[adminKeyJSON]():
			where = "an array entry (expected an object with identity, role and key)"
		case typeErr.Field != "":
			where = "field " + strconv.Quote(typeErr.Field) + " (expected a " + typeErr.Type.String() + ")"
		default:
			where = "the top level (expected an array of entries)"
		}
		return fmt.Errorf("admin keys: wrong JSON type for %s at byte offset %d", where, typeErr.Offset)
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return errors.New("admin keys: truncated or empty JSON")
	default:
		// Includes unknown fields, whose message would quote the input.
		return fmt.Errorf("admin keys: invalid JSON (only identity, role and key are allowed) near byte offset %d", offset)
	}
}
