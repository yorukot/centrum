package httpapi

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

// Validator collects field errors for a 422 response:
//
//	var v httpapi.Validator
//	v.Length("name", req.Name, 1, 100)
//	v.Check(req.Points >= 0, "points", "must be >= 0")
//	if v.Failed(w, r) {
//		return
//	}
type Validator struct {
	errs []FieldError
}

// Add records an error for field.
func (v *Validator) Add(field, message string) {
	v.errs = append(v.errs, FieldError{Field: field, Message: message})
}

// Check records message for field when ok is false.
func (v *Validator) Check(ok bool, field, message string) {
	if !ok {
		v.Add(field, message)
	}
}

// Length checks that s (counted in runes, after trimming spaces) is within [min, max].
func (v *Validator) Length(field, s string, min, max int) {
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	switch {
	case min > 0 && n == 0:
		v.Add(field, "is required")
	case n < min:
		v.Add(field, "is too short")
	case max > 0 && utf8.RuneCountInString(s) > max:
		v.Add(field, "is too long")
	}
}

// HasErrors reports whether any error was recorded.
func (v *Validator) HasErrors() bool { return len(v.errs) > 0 }

// Errors returns the recorded errors.
func (v *Validator) Errors() []FieldError { return v.errs }

// Failed writes a 422 problem and returns true when errors were recorded.
func (v *Validator) Failed(w http.ResponseWriter, r *http.Request) bool {
	if len(v.errs) == 0 {
		return false
	}
	ValidationFailed(w, r, v.errs)
	return true
}
