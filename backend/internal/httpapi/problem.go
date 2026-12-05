package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// ProblemTypePrefix prefixes every problem type URI.
const ProblemTypePrefix = "urn:centrum:problem:"

// Problem type slugs (the part after ProblemTypePrefix). The catalogue is
// documented on the Problem schema in openapi.yaml; add new slugs there too.
const (
	ProblemBadRequest           = "bad-request"            // 400
	ProblemValidation           = "validation"             // 422
	ProblemUnauthenticated      = "unauthenticated"        // 401
	ProblemInvalidCredentials   = "invalid-credentials"    // 401
	ProblemInvalidToken         = "invalid-token"          // 401
	ProblemForbidden            = "forbidden"              // 403
	ProblemAgentForbidden       = "agent-forbidden"        // 403
	ProblemAgentOnly            = "agent-only"             // 403
	ProblemSupervisorOnly       = "supervisor-only"        // 403
	ProblemCSRF                 = "csrf"                   // 403
	ProblemSignupDisabled       = "signup-disabled"        // 403
	ProblemNotFound             = "not-found"              // 404
	ProblemMethodNotAllowed     = "method-not-allowed"     // 405
	ProblemConflict             = "conflict"               // 409
	ProblemEmailTaken           = "email-taken"            // 409
	ProblemNameTaken            = "name-taken"             // 409
	ProblemLastOwner            = "last-owner"             // 409
	ProblemNotParticipating     = "not-participating"      // 409
	ProblemSyncInProgress       = "sync-in-progress"       // 409
	ProblemNotSyncable          = "not-syncable"           // 409
	ProblemProviderManaged      = "provider-managed"       // 409
	ProblemAlreadyMerged        = "already-merged"         // 409
	ProblemNotMerged            = "not-merged"             // 409
	ProblemNoAssignment         = "no-assignment"          // 409
	ProblemFlagChecked          = "flag-checked"           // 409
	ProblemFlagSubmitting       = "flag-submitting"        // 409
	ProblemNotSubmittable       = "not-submittable"        // 409
	ProblemInviteExpired        = "invite-expired"         // 410
	ProblemInviteUsed           = "invite-used"            // 410
	ProblemPayloadTooLarge      = "payload-too-large"      // 413
	ProblemUnsupportedMediaType = "unsupported-media-type" // 415
	ProblemRateLimited          = "rate-limited"           // 429
	ProblemProviderError        = "provider-error"         // 422 or 502
	ProblemFleetFull            = "fleet-full"             // 422
	ProblemInternal             = "internal"               // 500
	ProblemNotImplemented       = "not-implemented"        // 501
	ProblemUnavailable          = "unavailable"            // 503
)

var problemTitles = map[string]string{
	ProblemBadRequest:           "Bad request",
	ProblemValidation:           "Validation failed",
	ProblemUnauthenticated:      "Authentication required",
	ProblemInvalidCredentials:   "Invalid email or password",
	ProblemInvalidToken:         "Invalid or revoked token",
	ProblemForbidden:            "Forbidden",
	ProblemAgentForbidden:       "Not available to agent tokens",
	ProblemAgentOnly:            "Only available to agent tokens",
	ProblemSupervisorOnly:       "Only available to supervisors",
	ProblemCSRF:                 "Missing CSRF protection",
	ProblemSignupDisabled:       "Registration is disabled",
	ProblemNotFound:             "Not found",
	ProblemMethodNotAllowed:     "Method not allowed",
	ProblemConflict:             "Conflict",
	ProblemEmailTaken:           "Email already registered",
	ProblemNameTaken:            "Name already taken",
	ProblemLastOwner:            "Team needs an owner",
	ProblemNotParticipating:     "Not participating",
	ProblemSyncInProgress:       "Synchronisation in progress",
	ProblemNotSyncable:          "Competition cannot be synchronised",
	ProblemProviderManaged:      "Field managed by the competition provider",
	ProblemAlreadyMerged:        "Challenge already merged",
	ProblemNotMerged:            "Challenge not merged",
	ProblemNoAssignment:         "No assignment",
	ProblemFlagChecked:          "Flag already checked",
	ProblemFlagSubmitting:       "Flag submission in progress",
	ProblemNotSubmittable:       "Flags cannot be submitted for this challenge",
	ProblemInviteExpired:        "Invite expired",
	ProblemInviteUsed:           "Invite already used",
	ProblemPayloadTooLarge:      "Payload too large",
	ProblemUnsupportedMediaType: "Unsupported media type",
	ProblemRateLimited:          "Too many requests",
	ProblemProviderError:        "Competition provider error",
	ProblemFleetFull:            "Too many workers",
	ProblemInternal:             "Internal server error",
	ProblemNotImplemented:       "Not implemented",
	ProblemUnavailable:          "Service unavailable",
}

// Problem is an RFC 9457 problem details object.
type Problem struct {
	Type      string       `json:"type"`
	Title     string       `json:"title"`
	Status    int          `json:"status"`
	Detail    string       `json:"detail,omitempty"`
	Instance  string       `json:"instance,omitempty"`
	RequestID string       `json:"request_id,omitempty"`
	Errors    []FieldError `json:"errors,omitempty"`
}

// FieldError is one field validation failure (field is a dotted JSON path or a query parameter name).
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Slug returns the type without ProblemTypePrefix.
func (p Problem) Slug() string {
	if len(p.Type) > len(ProblemTypePrefix) && p.Type[:len(ProblemTypePrefix)] == ProblemTypePrefix {
		return p.Type[len(ProblemTypePrefix):]
	}
	return p.Type
}

// NewProblem builds a problem with the default title for slug.
func NewProblem(status int, slug, detail string) Problem {
	title, ok := problemTitles[slug]
	if !ok {
		title = http.StatusText(status)
	}
	return Problem{Type: ProblemTypePrefix + slug, Title: title, Status: status, Detail: detail}
}

// WriteProblem writes p as application/problem+json.
func WriteProblem(w http.ResponseWriter, r *http.Request, p Problem) {
	if r != nil {
		p.Instance = r.URL.Path
		p.RequestID = RequestIDFrom(r.Context())
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

// WriteError writes a problem with the given status, slug and detail.
func WriteError(w http.ResponseWriter, r *http.Request, status int, slug, detail string) {
	WriteProblem(w, r, NewProblem(status, slug, detail))
}

func BadRequest(w http.ResponseWriter, r *http.Request, detail string) {
	WriteError(w, r, http.StatusBadRequest, ProblemBadRequest, detail)
}

func Unauthenticated(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusUnauthorized, ProblemUnauthenticated, "Log in or send an agent token.")
}

// Forbidden is a 403 for an authenticated principal lacking permission (e.g. role).
func Forbidden(w http.ResponseWriter, r *http.Request, detail string) {
	WriteError(w, r, http.StatusForbidden, ProblemForbidden, detail)
}

// NotFound is the 404 used for missing resources and resources of other teams.
func NotFound(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusNotFound, ProblemNotFound, "The resource does not exist or belongs to another team.")
}

// Conflict is a 409 with a specific slug (e.g. ProblemNotParticipating).
func Conflict(w http.ResponseWriter, r *http.Request, slug, detail string) {
	WriteError(w, r, http.StatusConflict, slug, detail)
}

// ValidationFailed is a 422 listing field errors.
func ValidationFailed(w http.ResponseWriter, r *http.Request, errs []FieldError) {
	p := NewProblem(http.StatusUnprocessableEntity, ProblemValidation, "One or more fields are invalid.")
	p.Errors = errs
	WriteProblem(w, r, p)
}

// InvalidField is a 422 for a single field.
func InvalidField(w http.ResponseWriter, r *http.Request, field, message string) {
	ValidationFailed(w, r, []FieldError{{Field: field, Message: message}})
}

// Internal logs err with the request logger and writes a generic 500.
func Internal(w http.ResponseWriter, r *http.Request, err error) {
	LoggerFrom(r.Context()).Error("internal error", slog.Any("error", err))
	WriteError(w, r, http.StatusInternalServerError, ProblemInternal, "")
}

// NotImplemented is an http.HandlerFunc answering 501; stubs register it.
func NotImplemented(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusNotImplemented, ProblemNotImplemented, "This endpoint is specified in openapi.yaml but not implemented yet.")
}
