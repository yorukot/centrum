package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// PathUUID parses the chi URL parameter name as a UUID. A malformed ID cannot
// exist, so it answers 404 like a missing resource.
func PathUUID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		NotFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

func badQuery(w http.ResponseWriter, r *http.Request, name, message string) {
	p := NewProblem(http.StatusBadRequest, ProblemBadRequest, fmt.Sprintf("Query parameter %q %s.", name, message))
	p.Errors = []FieldError{{Field: name, Message: message}}
	WriteProblem(w, r, p)
}

// QueryUUID parses an optional UUID query parameter (nil when absent; 400 when malformed).
func QueryUUID(w http.ResponseWriter, r *http.Request, name string) (*uuid.UUID, bool) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return nil, true
	}
	id, err := uuid.Parse(s)
	if err != nil {
		badQuery(w, r, name, "must be a UUID")
		return nil, false
	}
	return &id, true
}

// QueryBool parses an optional boolean query parameter.
func QueryBool(w http.ResponseWriter, r *http.Request, name string, def bool) (bool, bool) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return def, true
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		badQuery(w, r, name, "must be true or false")
		return false, false
	}
	return b, true
}

// QueryInt64 parses an optional integer query parameter within [min, max].
func QueryInt64(w http.ResponseWriter, r *http.Request, name string, def, min, max int64) (int64, bool) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return def, true
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < min || n > max {
		badQuery(w, r, name, fmt.Sprintf("must be an integer between %d and %d", min, max))
		return 0, false
	}
	return n, true
}

// QueryInt is QueryInt64 for int.
func QueryInt(w http.ResponseWriter, r *http.Request, name string, def, min, max int) (int, bool) {
	n, ok := QueryInt64(w, r, name, int64(def), int64(min), int64(max))
	return int(n), ok
}

// QueryEnum parses an optional enum query parameter; valid reports allowed values.
func QueryEnum[T ~string](w http.ResponseWriter, r *http.Request, name string, valid func(T) bool) (*T, bool) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return nil, true
	}
	v := T(s)
	if !valid(v) {
		badQuery(w, r, name, "has an unknown value")
		return nil, false
	}
	return &v, true
}

// Default and maximum page sizes for cursor-paginated lists.
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// QueryLimit parses ?limit= (1..max, default def).
func QueryLimit(w http.ResponseWriter, r *http.Request, def, max int) (int, bool) {
	return QueryInt(w, r, "limit", def, 1, max)
}

// EncodeCursor encodes v (any JSON-serialisable value) as an opaque cursor.
func EncodeCursor(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic("httpapi.EncodeCursor: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeCursor decodes a cursor produced by EncodeCursor into v.
func DecodeCursor(s string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// QueryCursor decodes ?cursor= into v. present is false when absent; a
// malformed cursor answers 400 (ok false).
func QueryCursor(w http.ResponseWriter, r *http.Request, v any) (present bool, ok bool) {
	s := r.URL.Query().Get("cursor")
	if s == "" {
		return false, true
	}
	if err := DecodeCursor(s, v); err != nil {
		badQuery(w, r, "cursor", "is not a valid cursor")
		return false, false
	}
	return true, true
}

// NextCursor returns a pointer to EncodeCursor(v), or nil when hasMore is false.
func NextCursor(hasMore bool, v any) *string {
	if !hasMore {
		return nil
	}
	s := EncodeCursor(v)
	return &s
}
