package httpadmin

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strconv"
	"strings"
)

// shapeOnly makes a decoding pass check only the object structure: a value
// is descended into when it is an object for a struct or map, or an array
// for a slice; every other value, including one whose JSON kind does not fit
// its Go type, is skipped. Unknown members are therefore reported before any
// type mismatch, wherever they appear (technical spec, decoding order).
var shapeOnly = json.WithUnmarshalers(json.UnmarshalFromFunc(func(dec *jsontext.Decoder, v any) error {
	kind := dec.PeekKind()
	switch reflect.TypeOf(v).Elem().Kind() {
	case reflect.Struct, reflect.Map:
		if kind == '{' {
			return errors.ErrUnsupported // decode it normally
		}
	case reflect.Slice:
		if kind == '[' {
			return errors.ErrUnsupported
		}
	case reflect.Pointer:
		return errors.ErrUnsupported // decide on the pointed-to type
	}
	return dec.SkipValue()
}))

// decodeBody reads r's body into dst, strictly, in this order (ADR-005):
//
//  1. content type: application/json, with an optional utf-8 charset, or 415;
//  2. size: at most maxBytes (http.MaxBytesReader), or 413;
//  3. syntax: one valid JSON object, no duplicate names, no trailing data,
//     or malformed_request;
//  4. unknown members anywhere, or unknown_field with the dotted path;
//  5. type mismatches and nulls where a value is required, or
//     malformed_request naming the path.
//
// The returned errors are the ones WriteError maps; none of them quote the
// body.
func decodeBody(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) error {
	if !isJSONContentType(r.Header.Get("Content-Type")) {
		return errUnsupportedMediaType
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return tooLarge
		}
		return &RequestError{Kind: errMalformedRequest, Detail: "the body could not be read"}
	}

	value := jsontext.Value(body)
	if !value.IsValid() || value.Kind() != '{' {
		return &RequestError{Kind: errMalformedRequest, Detail: "the body must be a single JSON object"}
	}
	// The shape pass decodes into a fresh value so that dst only ever sees
	// the full pass. dst must be a non-nil pointer.
	scratch := reflect.New(reflect.TypeOf(dst).Elem()).Interface()
	if err := json.Unmarshal(body, scratch, json.RejectUnknownMembers(true), shapeOnly); errors.Is(err, json.ErrUnknownName) {
		return &RequestError{Kind: errUnknownField, Detail: "unknown field " + unknownFieldPath(err)}
	}
	if err := json.Unmarshal(body, dst, json.RejectUnknownMembers(true)); err != nil {
		var sem *json.SemanticError
		if errors.As(err, &sem) && sem.JSONPointer != "" {
			problem := " has the wrong type"
			if errors.Is(err, errNullValue) {
				problem = " must not be null"
			}
			return &RequestError{Kind: errMalformedRequest, Detail: dottedPath(sem.JSONPointer) + problem}
		}
		return &RequestError{Kind: errMalformedRequest, Detail: "the body does not match the expected structure"}
	}
	return nil
}

// isJSONContentType accepts application/json with no parameter other than a
// utf-8 charset.
func isJSONContentType(v string) bool {
	if v == "" {
		return false
	}
	mt, params, err := mime.ParseMediaType(v)
	if err != nil || mt != "application/json" {
		return false
	}
	for k, p := range params {
		if k != "charset" || !strings.EqualFold(p, "utf-8") {
			return false
		}
	}
	return true
}

// unknownFieldPath returns the dotted path of the unknown member in err. The
// pointer of an unknown-name error names the member itself.
func unknownFieldPath(err error) string {
	var sem *json.SemanticError
	if errors.As(err, &sem) && sem.JSONPointer != "" {
		return dottedPath(sem.JSONPointer)
	}
	return "(unknown)"
}

// dottedPath renders a JSON pointer as response.headers[0].name.
func dottedPath(p jsontext.Pointer) string {
	var b strings.Builder
	for tok := range p.Tokens() {
		if _, err := strconv.ParseUint(tok, 10, 64); err == nil && b.Len() > 0 {
			b.WriteString("[" + tok + "]")
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(tok)
	}
	return b.String()
}
