package embedded

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	bolt "go.etcd.io/bbolt"
)

// mustOpen opens dir and closes it when the test ends.
func mustOpen(t *testing.T, dir string) *Repository {
	t.Helper()
	r, err := Open(dir)
	if err != nil {
		t.Fatalf("Open(%q) error = %v", dir, err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

// writeBolt creates a bbolt file at dir/mocks.db and runs fill in one
// transaction, to build stores in states Open must handle.
func writeBolt(t *testing.T, dir string, fill func(tx *bolt.Tx) error) {
	t.Helper()
	db, err := bolt.Open(filepath.Join(dir, fileName), fileMode, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Update(fill); err != nil {
		t.Fatal(err)
	}
}

// putMeta writes the meta bucket with the given version, and the mocks
// bucket when mocks is true.
func putMeta(version string, mocks bool) func(tx *bolt.Tx) error {
	return func(tx *bolt.Tx) error {
		meta, err := tx.CreateBucket(bucketMeta)
		if err != nil {
			return err
		}
		if version != "" {
			if err := meta.Put(keyFormatVers, []byte(version)); err != nil {
				return err
			}
		}
		if mocks {
			_, err = tx.CreateBucket(bucketMocks)
		}
		return err
	}
}

// dirState returns every file name and content under dir.
func dirState(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	state := make(map[string][]byte)
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		state[path] = data
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func assertDirUnchanged(t *testing.T, dir string, before map[string][]byte) {
	t.Helper()
	after := dirState(t, dir)
	if len(after) != len(before) {
		t.Fatalf("files = %d, want %d", len(after), len(before))
	}
	for path, data := range before {
		if !bytes.Equal(after[path], data) {
			t.Fatalf("%s changed", path)
		}
	}
}

// storedVersion reads the format version of a closed store.
func storedVersion(t *testing.T, dir string) string {
	t.Helper()
	db, err := bolt.Open(filepath.Join(dir, fileName), fileMode, &bolt.Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v string
	err = db.View(func(tx *bolt.Tx) error {
		if tx.Bucket(bucketMocks) == nil {
			return errors.New("no mocks bucket")
		}
		v = string(tx.Bucket(bucketMeta).Get(keyFormatVers))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// covers: FR-003
func TestOpen_MissingDirectory_CreatesPrivateDirAndInitializedFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "data")

	r := mustOpen(t, dir)
	if err := r.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != dirMode {
		t.Fatalf("data directory mode = %v, %v; want %v", info.Mode().Perm(), err, os.FileMode(dirMode))
	}
	info, err = os.Stat(filepath.Join(dir, fileName))
	if err != nil || info.Mode().Perm() != fileMode {
		t.Fatalf("file mode = %v, %v; want %v", info.Mode().Perm(), err, os.FileMode(fileMode))
	}
	if v := storedVersion(t, dir); v != "2" {
		t.Fatalf("format version = %q, want 2", v)
	}
}

// covers: FR-003
func TestOpen_ExistingStoreOrEmptyFile_Opens(t *testing.T) {
	t.Run("store written before", func(t *testing.T) {
		dir := t.TempDir()
		if err := mustOpen(t, dir).Close(); err != nil {
			t.Fatal(err)
		}
		before := dirState(t, dir)

		if err := mustOpen(t, dir).Close(); err != nil {
			t.Fatal(err)
		}

		if v := storedVersion(t, dir); v != "2" {
			t.Fatalf("format version = %q, want 2", v)
		}
		if len(dirState(t, dir)) != len(before) {
			t.Fatal("reopening added files")
		}
	})
	t.Run("bbolt file without buckets", func(t *testing.T) {
		// A first start that stopped after bbolt created the file and
		// before the buckets were written.
		dir := t.TempDir()
		writeBolt(t, dir, func(*bolt.Tx) error { return nil })

		if err := mustOpen(t, dir).Close(); err != nil {
			t.Fatal(err)
		}

		if v := storedVersion(t, dir); v != "2" {
			t.Fatalf("format version = %q, want 2", v)
		}
	})
	t.Run("empty file", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, fileName), nil, fileMode); err != nil {
			t.Fatal(err)
		}

		if err := mustOpen(t, dir).Close(); err != nil {
			t.Fatal(err)
		}

		if v := storedVersion(t, dir); v != "2" {
			t.Fatalf("format version = %q, want 2", v)
		}
	})
}

// covers: FR-003, AC-011
func TestOpen_DirectoryCannotBeCreatedOrWritten_ErrorNamesDirectory(t *testing.T) {
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	readOnly := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(readOnly, 0o500); err != nil {
		t.Fatal(err)
	}
	tests := map[string]string{
		"parent is a file":    filepath.Join(notDir, "data"),
		"read-only directory": readOnly,
	}
	for name, dir := range tests {
		t.Run(name, func(t *testing.T) {
			if name == "read-only directory" && os.Geteuid() == 0 {
				t.Skip("root writes into read-only directories")
			}

			_, err := Open(dir)

			if err == nil {
				t.Fatal("Open() succeeded, want an error")
			}
			if !strings.Contains(err.Error(), `data directory "`+dir+`"`) {
				t.Fatalf("error %q does not name the directory %q", err, dir)
			}
			if errors.Is(err, ErrInUse) || errors.Is(err, ErrUnreadable) {
				t.Fatalf("error %v is classified as in use or unreadable", err)
			}
		})
	}
}

// covers: FR-005, AC-014
func TestOpen_DirectoryInUse_ErrInUseAndFirstKeepsWorking(t *testing.T) {
	dir := t.TempDir()
	first := mustOpen(t, dir)

	_, err := Open(dir)

	if !errors.Is(err, ErrInUse) {
		t.Fatalf("second Open() error = %v, want ErrInUse", err)
	}
	if want := `data directory "` + dir + `" is in use by another mockserver process`; err.Error() != want {
		t.Fatalf("error = %q, want %q", err, want)
	}
	if err := first.db.View(func(tx *bolt.Tx) error { _, err := checkFormat(tx); return err }); err != nil {
		t.Fatalf("the first store no longer reads: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := mustOpen(t, dir).Close(); err != nil {
		t.Fatalf("Open() after the first closed: %v", err)
	}
}

// covers: FR-006, AC-016
func TestOpen_DamagedStore_ErrUnreadableAndFilesUnchanged(t *testing.T) {
	garbage := bytes.Repeat([]byte("not a bbolt file "), 1024)
	tests := map[string]func(t *testing.T, dir string){
		"garbage": func(t *testing.T, dir string) {
			writeFile(t, filepath.Join(dir, fileName), garbage)
		},
		"truncated store": func(t *testing.T, dir string) {
			writeBolt(t, dir, putMeta("1", true))
			path := filepath.Join(dir, fileName)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, path, data[:100])
		},
		"damaged meta pages": func(t *testing.T, dir string) {
			writeBolt(t, dir, putMeta("1", true))
			path := filepath.Join(dir, fileName)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			// Both meta pages live in the first two pages; flip their
			// checksummed bytes.
			for _, off := range []int{16 + 32, os.Getpagesize() + 16 + 32} {
				data[off] ^= 0xff
			}
			writeFile(t, path, data)
		},
		"no meta bucket": func(t *testing.T, dir string) {
			writeBolt(t, dir, func(tx *bolt.Tx) error {
				_, err := tx.CreateBucket(bucketMocks)
				return err
			})
		},
		"only an unknown bucket": func(t *testing.T, dir string) {
			writeBolt(t, dir, func(tx *bolt.Tx) error {
				_, err := tx.CreateBucket([]byte("other"))
				return err
			})
		},
		"no format version": func(t *testing.T, dir string) { writeBolt(t, dir, putMeta("", true)) },
		"invalid version":   func(t *testing.T, dir string) { writeBolt(t, dir, putMeta("one", true)) },
		"no mocks bucket":   func(t *testing.T, dir string) { writeBolt(t, dir, putMeta("1", false)) },
		"store is a directory": func(t *testing.T, dir string) {
			if err := os.Mkdir(filepath.Join(dir, fileName), 0o700); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, damage := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			damage(t, dir)
			before := dirState(t, dir)

			_, err := Open(dir)

			if !errors.Is(err, ErrUnreadable) {
				t.Fatalf("Open() error = %v, want ErrUnreadable", err)
			}
			if want := `data directory "` + dir + `": stored data cannot be read`; !strings.HasPrefix(err.Error(), want) {
				t.Fatalf("error = %q, want prefix %q", err, want)
			}
			assertDirUnchanged(t, dir, before)
		})
	}
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, fileMode); err != nil {
		t.Fatal(err)
	}
}

// covers: FR-006, AC-017
func TestOpen_NewerFormatVersion_UnsupportedAndFilesUnchanged(t *testing.T) {
	dir := t.TempDir()
	writeBolt(t, dir, putMeta("3", true))
	before := dirState(t, dir)

	_, err := Open(dir)

	var ve *UnsupportedVersionError
	if !errors.As(err, &ve) || ve.Found != "3" || !slices.Equal(ve.Supported, []int{1, 2}) {
		t.Fatalf("Open() error = %v, want an *UnsupportedVersionError for version 3", err)
	}
	if want := `data directory "` + dir + `": storage format version 3 is not supported (supported: 1, 2)`; err.Error() != want {
		t.Fatalf("error = %q, want %q", err, want)
	}
	assertDirUnchanged(t, dir, before)
}

// covers: FR-005
func TestOpen_CloseTwice_NoError(t *testing.T) {
	r := mustOpen(t, t.TempDir())

	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
}

// A version 1 store, written before auth existed, is upgraded to version 2
// on open and its records load unchanged (data-plane-auth ADR-004).
//
// covers: AC-003
func TestOpen_Version1Store_UpgradedToVersion2AndRecordsRead(t *testing.T) {
	dir := t.TempDir()
	m := newMock(t, 1, jsonDef("default", "/old"), t0)
	data, err := encodeRecord(m.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	writeBolt(t, dir, func(tx *bolt.Tx) error {
		if err := putMeta("1", true)(tx); err != nil {
			return err
		}
		return tx.Bucket(bucketMocks).Put([]byte(m.ID()), data)
	})

	r := mustOpen(t, dir)
	n, err := r.Load(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("Load() = %d, %v; want 1 mock", n, err)
	}
	if got, err := r.Get(context.Background(), m.ID()); err != nil || !reflect.DeepEqual(got, m) {
		t.Fatalf("Get() = %+v, %v; want the stored mock", got, err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if v := storedVersion(t, dir); v != "2" {
		t.Fatalf("format version = %q, want 2", v)
	}
}

// A version 2 store is opened without being written.
func TestOpen_Version2Store_OpenedUnchanged(t *testing.T) {
	dir := t.TempDir()
	writeBolt(t, dir, putMeta("2", true))
	before := dirState(t, dir)
	if err := mustOpen(t, dir).Close(); err != nil {
		t.Fatal(err)
	}
	assertDirUnchanged(t, dir, before)
}
