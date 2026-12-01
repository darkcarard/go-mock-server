package embedded

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	bolt "go.etcd.io/bbolt"
	berrors "go.etcd.io/bbolt/errors"

	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/storage/memory"
)

const (
	// fileName is the store's file inside the data directory.
	fileName = "mocks.db"
	// dirMode and fileMode keep the data private to the server's user: mocks
	// may carry sensitive test data.
	dirMode  = 0o700
	fileMode = 0o600
	// lockTimeout is how long Open waits for the file lock before deciding
	// another process holds it (embedded-storage ADR-005).
	lockTimeout = 500 * time.Millisecond
)

// Bucket and key names of the store (embedded-storage technical spec, Data
// Model).
var (
	bucketMeta    = []byte("meta")
	bucketMocks   = []byte("mocks")
	keyFormatVers = []byte("format_version")
)

// Repository is a ports.MockRepository over a bbolt file, with every stored
// mock held in a memory cache that serves the reads (embedded-storage
// ADR-002). Open it with Open, fill it with Load, release it with Close.
type Repository struct {
	dir   string
	db    *bolt.DB
	cache *memory.Repository

	// mu serializes Load, Save, Purge and Close, so the cache applies
	// committed writes in commit order. Reads take no lock.
	mu sync.Mutex
	// loaded is true from a successful Load until Close; reads and writes
	// fail while it is false.
	loaded atomic.Bool
	// update runs a read-write transaction; tests replace it to inject
	// failures.
	update func(func(*bolt.Tx) error) error
}

// Open prepares the store in dir. It creates dir (mode 0700) when missing,
// and creates and initializes mocks.db (mode 0600) at the current format
// version when it is missing, empty or without any bucket (none of these
// holds data). A file at version 1 is upgraded to the current
// version in one transaction, after the check (data-plane-auth ADR-004). An
// existing file is first opened read-only and checked
// for a readable meta bucket and a supported format version, and only then
// opened for writing, so damaged or newer data is never modified
// (embedded-storage ADR-005). The returned Repository holds the file's
// exclusive lock until Close.
//
// Errors name dir. A directory that cannot be created, read or written is
// reported with its cause; a lock held elsewhere matches ErrInUse; a damaged
// file matches ErrUnreadable; an unsupported version is an
// *UnsupportedVersionError.
func Open(dir string) (*Repository, error) {
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return nil, dirErr(dir, err)
	}
	path := filepath.Join(dir, fileName)
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, dirErr(dir, err)
	case !info.Mode().IsRegular():
		return nil, dirErr(dir, fmt.Errorf("%w: %s is not a regular file", ErrUnreadable, fileName))
	case info.Size() > 0:
		// An empty file holds no data: bbolt initializes it, as a new one.
		if err := validate(path); err != nil {
			return nil, dirErr(dir, err)
		}
	}
	db, err := bolt.Open(path, fileMode, &bolt.Options{Timeout: lockTimeout})
	if err != nil {
		return nil, dirErr(dir, openErr(err))
	}
	if err := prepare(db); err != nil {
		_ = db.Close()
		return nil, dirErr(dir, err)
	}
	return &Repository{dir: dir, db: db, cache: memory.New(), update: db.Update}, nil
}

// validate opens the existing file at path read-only, under a shared lock,
// and checks its buckets and format version. It never writes.
func validate(path string) error {
	db, err := bolt.Open(path, fileMode, &bolt.Options{ReadOnly: true, Timeout: lockTimeout})
	if err != nil {
		return openErr(err)
	}
	defer db.Close()
	return db.View(func(tx *bolt.Tx) (err error) {
		// A damaged page can make bbolt panic while walking the tree.
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("%w: %v", ErrUnreadable, p)
			}
		}()
		if noBuckets(tx) {
			return nil // initialized by Open, as a new file
		}
		_, err = checkFormat(tx)
		return err
	})
}

// noBuckets reports whether the file holds no bucket at all: a bbolt file
// created by a server that stopped before it wrote its buckets. It holds no
// data, so Open initializes it as a new one.
func noBuckets(tx *bolt.Tx) bool {
	k, _ := tx.Cursor().First()
	return k == nil
}

// prepare checks the format of an initialized file, upgrading the version
// marker of an older readable version, and initializes a new one.
func prepare(db *bolt.DB) error {
	var initialized bool
	version := 0
	err := db.View(func(tx *bolt.Tx) error {
		if initialized = tx.Bucket(bucketMeta) != nil; initialized {
			var err error
			version, err = checkFormat(tx)
			return err
		}
		return nil
	})
	switch {
	case err != nil:
		return err
	case initialized && version == formatVersion:
		return nil
	}
	return db.Update(initialize)
}

// initialize creates the buckets and the format version of a new file. On
// an existing one it checks them again (another process may have created
// the file between validate and this open) and raises an older readable
// version to the current one: version 1 records are valid version 2
// records, so only the marker changes (data-plane-auth ADR-004).
func initialize(tx *bolt.Tx) error {
	if meta := tx.Bucket(bucketMeta); meta != nil {
		v, err := checkFormat(tx)
		if err != nil || v == formatVersion {
			return err
		}
		return meta.Put(keyFormatVers, []byte(strconv.Itoa(formatVersion)))
	}
	if tx.Bucket(bucketMocks) != nil {
		return fmt.Errorf("%w: bucket %q without bucket %q", ErrUnreadable, bucketMocks, bucketMeta)
	}
	meta, err := tx.CreateBucket(bucketMeta)
	if err != nil {
		return err
	}
	if err := meta.Put(keyFormatVers, []byte(strconv.Itoa(formatVersion))); err != nil {
		return err
	}
	_, err = tx.CreateBucket(bucketMocks)
	return err
}

// checkFormat checks that both buckets exist and that the stored format
// version is one this server reads, and returns that version.
func checkFormat(tx *bolt.Tx) (int, error) {
	meta := tx.Bucket(bucketMeta)
	if meta == nil {
		return 0, fmt.Errorf("%w: bucket %q is missing", ErrUnreadable, bucketMeta)
	}
	raw := meta.Get(keyFormatVers)
	if raw == nil {
		return 0, fmt.Errorf("%w: the format version is missing", ErrUnreadable)
	}
	v, err := strconv.Atoi(string(raw))
	if err != nil || v < 1 {
		return 0, fmt.Errorf("%w: invalid format version %q", ErrUnreadable, raw)
	}
	if !slices.Contains(readableVersions, v) {
		return 0, &UnsupportedVersionError{Found: string(raw), Supported: slices.Clone(readableVersions)}
	}
	if tx.Bucket(bucketMocks) == nil {
		return 0, fmt.Errorf("%w: bucket %q is missing", ErrUnreadable, bucketMocks)
	}
	return v, nil
}

// openErr classifies an error of bolt.Open: a lock timeout means another
// process holds the file; a file bbolt does not recognize is unreadable;
// anything else (permissions, I/O) is returned as is.
func openErr(err error) error {
	switch {
	case errors.Is(err, berrors.ErrTimeout):
		return ErrInUse
	case errors.Is(err, berrors.ErrInvalid), errors.Is(err, berrors.ErrChecksum),
		errors.Is(err, berrors.ErrVersionMismatch), errors.Is(err, berrors.ErrInvalidMapping):
		return fmt.Errorf("%w: %v", ErrUnreadable, err)
	case errors.Is(err, fs.ErrPermission), errors.Is(err, fs.ErrNotExist):
		return err
	}
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return err
	}
	// bbolt reports other damage (a truncated file, a bad page size) with
	// plain errors.
	return fmt.Errorf("%w: %v", ErrUnreadable, err)
}

// dirError names the data directory in an Open error.
type dirError struct {
	dir string
	err error
}

func dirErr(dir string, err error) error { return &dirError{dir: dir, err: err} }

// Error implements error.
func (e *dirError) Error() string {
	if errors.Is(e.err, ErrInUse) {
		return "data directory " + strconv.Quote(e.dir) + " is in use by another mockserver process"
	}
	return "data directory " + strconv.Quote(e.dir) + ": " + e.err.Error()
}

// Unwrap returns the cause.
func (e *dirError) Unwrap() error { return e.err }

// Close releases the file and its lock. Calling it again does nothing.
func (r *Repository) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.db == nil {
		return nil
	}
	err := r.db.Close()
	r.db = nil
	r.loaded.Store(false)
	if err != nil {
		return fmt.Errorf("closing data directory %s: %w", strconv.Quote(r.dir), err)
	}
	return nil
}
