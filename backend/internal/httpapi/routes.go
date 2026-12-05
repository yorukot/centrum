package httpapi

import "github.com/go-chi/chi/v5"

// Routers are the route groups every domain package registers on. All of
// them share one routing tree under /api/v1; the group decides who may call:
//
//	Public     — no authentication required (the principal may still be set).
//	Any        — humans and workers; operations marked x-centrum-agent-access: true.
//	Human      — human sessions only; agent tokens get 403 agent-forbidden.
//	Agent      — workers' tokens only; humans get 403 agent-only.
//	Supervisor — supervisors' tokens only (x-centrum-agent-kind: supervisor);
//	             humans get 403 agent-only, workers 403 supervisor-only.
//	AnyKind    — humans, workers and supervisors (x-centrum-agent-kind: any).
//
// Any and Agent answer supervisors' tokens 403 agent-forbidden.
//
// Register full paths with Get/Post/Put/Patch/Delete on the right group, e.g.
// rt.Any.Get("/challenges/{challengeId}/messages", h.list). Do not Mount or
// Route subrouters (several packages share path prefixes). Path parameter
// names must match openapi.yaml (teamId, competitionId, challengeId, ...).
type Routers struct {
	Public     chi.Router
	Any        chi.Router
	Human      chi.Router
	Agent      chi.Router
	Supervisor chi.Router
	AnyKind    chi.Router
}

// NewRouters derives the groups from r (the /api/v1 router, which must already
// run Authenticate and CSRF).
func NewRouters(r chi.Router) Routers {
	return Routers{
		Public:     r.With(),
		Any:        r.With(RequireAuth),
		Human:      r.With(RequireHuman),
		Agent:      r.With(RequireAgent),
		Supervisor: r.With(RequireSupervisor),
		AnyKind:    r.With(RequireAnyKind),
	}
}
