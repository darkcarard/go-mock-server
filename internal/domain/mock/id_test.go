package mock

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

// covers: FR-001
func TestNewID_FixedReader_ReturnsLowercaseUUIDv4(t *testing.T) {
	tests := []struct {
		name  string
		bytes []byte
		want  ID
	}{
		{name: "all zero", bytes: make([]byte, 16), want: "00000000-0000-4000-8000-000000000000"},
		{name: "all ones", bytes: bytes.Repeat([]byte{0xff}, 16), want: "ffffffff-ffff-4fff-bfff-ffffffffffff"},
		{
			name:  "mixed",
			bytes: []byte{0x0f, 0x8f, 0xad, 0x5b, 0xd9, 0xcb, 0x16, 0x9f, 0xe1, 0x65, 0x70, 0x86, 0x77, 0x28, 0x95, 0x0e},
			want:  "0f8fad5b-d9cb-469f-a165-70867728950e",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewID(bytes.NewReader(tt.bytes))
			if err != nil {
				t.Fatalf("NewID() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("NewID() = %q, want %q", got, tt.want)
			}
			if _, err := ParseID(string(got)); err != nil {
				t.Fatalf("ParseID(NewID()) error = %v", err)
			}
		})
	}
}

// covers: FR-001
func TestNewID_DifferentBytes_ReturnsDifferentIDs(t *testing.T) {
	src := bytes.NewReader(append(make([]byte, 16), bytes.Repeat([]byte{1}, 16)...))
	a, errA := NewID(src)
	b, errB := NewID(src)
	if errA != nil || errB != nil {
		t.Fatalf("NewID() errors = %v, %v", errA, errB)
	}
	if a == b {
		t.Fatalf("NewID() returned %q twice", a)
	}
}

// covers: FR-001
func TestNewID_ReaderFails_ReturnsWrappedError(t *testing.T) {
	cause := errors.New("entropy exhausted")
	tests := []struct {
		name string
		r    io.Reader
		want error
	}{
		{name: "read error", r: failingReader{err: cause}, want: cause},
		{name: "short read", r: bytes.NewReader(make([]byte, 5)), want: io.ErrUnexpectedEOF},
		{name: "empty reader", r: bytes.NewReader(nil), want: io.EOF},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, err := NewID(tt.r)
			if err == nil {
				t.Fatalf("NewID() = %q, want error", id)
			}
			if id != "" {
				t.Fatalf("NewID() id = %q, want empty", id)
			}
			if !errors.Is(err, tt.want) {
				t.Fatalf("NewID() error = %v, want wrapping %v", err, tt.want)
			}
		})
	}
}

// covers: FR-001
func TestParseID_Inputs_AcceptsOnlyLowercaseUUIDv4(t *testing.T) {
	tests := []struct {
		name string
		in   string
		ok   bool
	}{
		{name: "valid", in: "0f8fad5b-d9cb-469f-a165-70867728950e", ok: true},
		{name: "valid variant b", in: "0f8fad5b-d9cb-469f-b165-70867728950e", ok: true},
		{name: "empty", in: ""},
		{name: "uppercase", in: "0F8FAD5B-D9CB-469F-A165-70867728950E"},
		{name: "version 7", in: "0f8fad5b-d9cb-769f-a165-70867728950e"},
		{name: "wrong variant", in: "0f8fad5b-d9cb-469f-c165-70867728950e"},
		{name: "no dashes", in: "0f8fad5bd9cb469fa16570867728950e"},
		{name: "misplaced dash", in: "0f8fad5-bd9cb-469f-a165-70867728950e"},
		{name: "non hex", in: "0f8fad5g-d9cb-469f-a165-70867728950e"},
		{name: "too long", in: "0f8fad5b-d9cb-469f-a165-70867728950e0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseID(tt.in)
			if tt.ok {
				if err != nil || got != ID(tt.in) {
					t.Fatalf("ParseID(%q) = %q, %v; want %q, nil", tt.in, got, err, tt.in)
				}
				return
			}
			if !errors.Is(err, ErrInvalidMock) {
				t.Fatalf("ParseID(%q) error = %v, want ErrInvalidMock", tt.in, err)
			}
			var ve *ValidationError
			if !errors.As(err, &ve) || ve.Fields[0].Field != "id" {
				t.Fatalf("ParseID(%q) error = %v, want a field error on id", tt.in, err)
			}
		})
	}
}
