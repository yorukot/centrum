# AGENTS.md: Go API server

Rules for `backend/`. The root [AGENTS.md](../AGENTS.md) applies too.

**Read the docs site's `server/` and `database/` pages before you change the
server**, in `docs/src/content/docs/`. They have the stack, the packages, the
path of a request, how to add an endpoint, and the rules for queries,
transactions, migrations, and test databases. This file adds only what is for
agents.

- **Write modern Go.** Before you edit Go code, list the guidelines of the
  use-modern-go skill (`.agents/skills/`) for the file. They cover the Go
  version in `go.mod`, such as `errors.AsType`, `new(value)`, and range over
  int, which may be newer than your training data.
- **Don't loosen a contract test to make a change pass.**
  `internal/api/contract_test.go`, `internal/server/contract_test.go`, and
  `internal/agent/agentsmd/contract_test.go` check the code against
  `openapi.yaml`. When one fails, fix the struct, the route, or the spec.
- **Trust what is already guaranteed** (see "Check at the boundary, trust
  inside" in the root AGENTS.md):
  - Don't check that a field of `app.Deps` isn't nil: `app.New` sets every
    one, and a nil one panics at its first use.
  - Don't check for a missing principal. A route on `Routers.Any`,
    `Routers.Human`, or `Routers.Agent` always has one, and
    `httpapi.MustPrincipal` panics on a route that doesn't.
  - Don't check a `NOT NULL` column for nil: sqlc makes only nullable columns
    pointers.
  - Do check what comes from outside: a request (`httpapi.DecodeJSON`, a
    `Validator`, then the domain's rules), the configuration (`config.Load`,
    at startup), a response from a CTFd (`internal/competition/provider/ctfd`),
    and an uploaded file (`internal/attachment`). A `:one` query can find
    nothing: check it with `db.IsNoRows`.
