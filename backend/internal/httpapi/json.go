package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// MaxJSONBodyBytes limits JSON request bodies.
const MaxJSONBodyBytes = 1 << 20

// WriteJSON writes v as application/json with status. Derived fields (the
// avatar_url of user objects) are filled in on the way out (see FillJSON).
func WriteJSON(w http.ResponseWriter, status int, v any) {
	v = prepareJSON(w, v)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// NoContent writes 204.
func NoContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

// DecodeJSON decodes a required JSON object body into dst. Unknown fields,
// trailing data, malformed JSON and empty bodies answer 400; bodies over
// MaxJSONBodyBytes answer 413. It returns false after writing the problem.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	return decodeJSON(w, r, dst, false)
}

// DecodeOptionalJSON is DecodeJSON but accepts an empty body (dst unchanged).
func DecodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	return decodeJSON(w, r, dst, true)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any, optional bool) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxJSONBodyBytes))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			WriteError(w, r, http.StatusRequestEntityTooLarge, ProblemPayloadTooLarge,
				fmt.Sprintf("JSON bodies are limited to %d bytes.", MaxJSONBodyBytes))
			return false
		}
		BadRequest(w, r, "Could not read the request body.")
		return false
	}
	if len(bytes.TrimSpace(body)) == 0 {
		if optional {
			return true
		}
		BadRequest(w, r, "A JSON request body is required.")
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		BadRequest(w, r, describeJSONError(err))
		return false
	}
	if dec.More() {
		BadRequest(w, r, "The request body must contain a single JSON value.")
		return false
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		BadRequest(w, r, "The request body must contain a single JSON value.")
		return false
	}
	return true
}

func describeJSONError(err error) string {
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntaxErr):
		return fmt.Sprintf("Malformed JSON at offset %d.", syntaxErr.Offset)
	case errors.As(err, &typeErr):
		if typeErr.Field != "" {
			return fmt.Sprintf("Field %q must be of type %s.", typeErr.Field, jsonTypeName(typeErr.Type.Kind().String()))
		}
		return "The request body has the wrong type; expected a JSON object."
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "Malformed JSON: unexpected end of input."
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		return "Unknown field " + strings.TrimPrefix(err.Error(), "json: unknown field ") + "."
	}
	// Errors from custom UnmarshalJSON implementations (e.g. uuid, time).
	return "Invalid JSON value: " + strings.TrimPrefix(err.Error(), "json: ")
}

func jsonTypeName(kind string) string {
	switch kind {
	case "string":
		return "string"
	case "bool":
		return "boolean"
	case "slice", "array":
		return "array"
	case "map", "struct":
		return "object"
	default:
		if strings.HasPrefix(kind, "int") || strings.HasPrefix(kind, "uint") || strings.HasPrefix(kind, "float") {
			return "number"
		}
		return kind
	}
}
