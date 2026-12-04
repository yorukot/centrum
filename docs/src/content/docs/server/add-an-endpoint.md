---
title: Add an endpoint
description: Add an operation to the API, from the spec to a tested handler.
order: 9
code:
  - backend/internal/team/
  - backend/internal/httpapi/
  - backend/internal/api/
  - backend/internal/testutil/
---

You need the development Postgres running (`mise run db:up`) for the tests.
[How the server is built](/server/structure/) explains the packages and the
path of a request, and `backend/internal/team` is the package to copy from.

## Write the spec first

1. Add the operation to `openapi.yaml`, with an `operationId` and tags. Its
   `security` decides who may call it
   ([Who may call an operation](/api/spec/#who-may-call-an-operation)), and
   `x-centrum-min-role` the role a person needs when any member isn't enough.
   A new problem type also needs its slug in
   `backend/internal/httpapi/problem.go` ([Errors](/api/errors/)).
2. Check the spec with `mise run lint:api`, and regenerate the web app's
   types with `mise run gen:api`.
3. If agents may call the operation, document it in
   `integrations/AGENTS.md.tmpl`, then run `mise run gen:agents` to refresh
   the server's copy
   ([Keeping it in sync](/agents/agents-md/#keeping-it-in-sync)).

## Add the wire types and queries

4. Write the request and response structs in `backend/internal/api/`, named
   like their schemas, so that `TestWireTypesMatchOpenAPI` compares them
   ([Contract tests](/api/spec/#contract-tests)).
   - A field of a `PATCH` body for which leaving it out and sending `null`
     mean different things is an `api.Optional[T]`.
   - A list is never `nil`, so the JSON says `[]`, not `null`: build a list
     response with `api.NewList`, and wrap other slices in `api.NonNil`.
5. Add the SQL to your package's file in `backend/internal/store/queries/`,
   with the package's prefix on each query's name, and run `mise run gen:db`
   ([Queries](/database/queries/)). A paginated list fetches one row more than
   its limit, so it knows whether a next page exists.

## Write the handler

6. Register the route in your package's `Register`, with its full path, on the
   group that the operation's `security` asks for
   ([Route groups](/server/authentication/#route-groups)):

   ```go
   rt.Any.Get("/challenges/{challengeId}/messages", h.list)
   ```

7. Write the handler in this order: the path, the resource and the caller's
   right to it, the body, defaults and validation, the write, the response.
   `createInvite` in `backend/internal/team/routes.go`, shortened:

   ```go
   func (h *handler) createInvite(w http.ResponseWriter, r *http.Request) {
   	p := httpapi.MustPrincipal(r)
   	teamID, ok := httpapi.PathUUID(w, r, "teamId")
   	if !ok || !h.d.Authz.TeamRole(w, r, teamID, domain.RoleAdmin) {
   		return // 404 for non-members, 403 for members below admin
   	}
   	var req api.CreateInviteRequest
   	if !httpapi.DecodeOptionalJSON(w, r, &req) {
   		return
   	}
   	role, hours := domain.RoleMember, 168 // the defaults in openapi.yaml
   	if req.Role != nil {
   		role = *req.Role
   	}
   	if req.ExpiresInHours != nil {
   		hours = *req.ExpiresInHours
   	}
   	var v httpapi.Validator
   	v.Check(role == domain.RoleMember || role == domain.RoleAdmin, "role", "must be admin or member")
   	v.Check(hours >= 1 && hours <= 720, "expires_in_hours", "must be between 1 and 720")
   	if v.Failed(w, r) {
   		return
   	}
   	// … insert the invite, then:
   	httpapi.WriteJSON(w, http.StatusCreated, toAPIInvite(h.d.Config.PublicURL, inv, &name, now))
   }
   ```

   - A helper that returns `ok` has written its problem when `ok` is false, so
     the handler only returns. `httpapi.PathUUID` answers `404` for a
     malformed ID, since no such resource exists, and the `d.Authz` loaders
     answer `404` for another team's.
   - The caller comes from `httpapi.MustPrincipal(r)`, never from the body.
   - `httpapi.DecodeJSON` refuses unknown fields and bodies over 1 MiB, and
     `DecodeOptionalJSON` also takes an empty body. A `Validator` answers
     `422 validation` with every field error at once. The query helpers, such
     as `QueryLimit`, `QueryUUID` and `QueryCursor`, answer `400` for a bad
     parameter.
   - Answer a failure with a helper from `backend/internal/httpapi/problem.go`.
     `httpapi.Internal` logs the error and sends none of it. Log with
     `httpapi.LoggerFrom(r.Context())`, which carries the request ID.

8. Run the writes in one transaction, `h.d.InTx`, or `workspace.InTx` for a
   challenge's collaboration state, as
   [Transactions](/database/queries/#transactions) says. Record the activity
   inside it with `h.d.Activity`
   ([Activity and presence](/server/progress/#activity-and-presence)), and
   publish events once it has committed, with the constructors in
   `backend/internal/realtime/events.go`
   ([Publishing](/server/realtime/#publishing)).

## Test it

9. Write the tests in an external test package beside the handler, such as
   `package team_test` ([Test databases](/database/queries/#test-databases)):

   ```go
   func TestPublish(t *testing.T) {
   	env := testutil.New(t) // a fresh database; skips without CENTRUM_TEST_DATABASE_URL
   	fx := env.NewFixture() // an owner, a team, a manual competition, a challenge, an agent and its token
   	env.JoinAgent(fx.ChallengeID, fx.Agent.ID)
   	path := "/challenges/" + fx.ChallengeID.String() + "/messages"
   	var msg api.Message
   	env.AsAgent(fx.AgentToken).Post(path, map[string]any{"content": "hi", "kind": "progress"}).
   		Expect(http.StatusCreated).JSON(&msg)
   	env.AsUser(env.CreateUser("eve")).Get(path).
   		ExpectProblem(http.StatusNotFound, httpapi.ProblemNotFound)
   }
   ```

   - `env.AsUser` signs in a fresh session, `env.Anonymous` has none, and both
     send `X-Centrum-Client: web`. `env.AsAgent` sends a token.
     `WithoutCSRFHeader` and `WithHeader` change a client.
   - The fixtures insert rows with plain SQL, so a test doesn't depend on
     other packages' queries. `env.Deps`, `env.Pool` and `env.Queries` reach
     the server's insides, and `testutil.WithConfig` changes its
     configuration.
   - `env.Server` starts a real HTTP server, for a test that reads an event
     stream. Background services don't run in tests.
   - Cover what `backend/internal/team/team_test.go` covers: another team's
     resource answers `404`, each role gets what it may, the rules hold, the
     side effects show in SQL, and the wrong kind of caller is turned away.
   - Logic that needs no database is tested inside the package.

10. Run the tests, the contract tests among them, and the web app's checks if
    it calls the operation:

    ```sh
    mise run test
    mise run lint:web
    ```

`mise run test` passes, `TestRouterMatchesOpenAPI`,
`TestRouteGroupsMatchSecurity` and `TestWireTypesMatchOpenAPI` among its
tests, and `mise run lint:api` reports no errors.
