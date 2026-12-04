package avatar

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
)

// sha256("alice@example.com"), computed independently (printf 'alice@example.com' | sha256sum).
const aliceURL = "https://gravatar.com/avatar/ff8d9819fc0e12bf0d24892e45987e249a28dce836a85cad60e28eaaa8c6d976?s=80&d=404"

func TestGravatarURL(t *testing.T) {
	for _, email := range []string{"alice@example.com", "  Alice@Example.COM\t", "ALICE@EXAMPLE.COM"} {
		if got := GravatarURL(email); got != aliceURL {
			t.Errorf("GravatarURL(%q) = %s, want %s", email, got, aliceURL)
		}
	}
	if GravatarURL("bob@example.com") == aliceURL {
		t.Error("different emails must give different URLs")
	}
}

func staticLookup(emails map[uuid.UUID]string, calls *atomic.Int32) Lookup {
	return func(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
		calls.Add(1)
		out := map[uuid.UUID]string{}
		for _, id := range ids {
			if e, ok := emails[id]; ok {
				out[id] = e
			}
		}
		return out, nil
	}
}

// nested exercises every container kind the walker handles.
type nested struct {
	Actor    api.Actor              `json:"actor"`
	Refs     []api.UserRef          `json:"refs"`
	Ptrs     []*api.UserRef         `json:"ptrs"`
	ByName   map[string]api.UserRef `json:"by_name"`
	Any      any                    `json:"any"`
	Array    [1]api.UserRef         `json:"array"`
	Me       api.Me                 `json:"me"`
	Raw      json.RawMessage        `json:"raw"`
	List     api.List[api.AgentRef] `json:"list"`
	Embedded                        // flattened, like Challenge embeds ChallengeSummary
	private  *api.UserRef           //nolint:unused // unexported fields are ignored
}

type Embedded struct {
	Owner *api.UserRef `json:"owner"`
}

func TestFillEveryPosition(t *testing.T) {
	alice, bob, ghost := uuid.New(), uuid.New(), uuid.New()
	var calls atomic.Int32
	r := NewResolver(true, staticLookup(map[uuid.UUID]string{alice: "alice@example.com", bob: "bob@example.com"}, &calls), nil)

	in := nested{
		Actor:    api.HumanActor(api.UserRef{ID: alice, DisplayName: "Alice"}),
		Refs:     []api.UserRef{{ID: alice}, {ID: ghost}},
		Ptrs:     []*api.UserRef{{ID: bob}, nil},
		ByName:   map[string]api.UserRef{"a": {ID: alice}},
		Any:      struct{ Message api.AgentRef }{api.AgentRef{ID: uuid.New(), Owner: api.UserRef{ID: bob}}},
		Array:    [1]api.UserRef{{ID: alice}},
		Me:       api.Me{User: &api.User{ID: uuid.New(), Email: " Alice@Example.com "}},
		Raw:      json.RawMessage(`{"display_name":"x"}`),
		List:     api.NewList([]api.AgentRef{{Owner: api.UserRef{ID: alice}}}, nil),
		Embedded: Embedded{Owner: &api.UserRef{ID: bob}},
	}
	before, _ := json.Marshal(in)
	out := r.Fill(context.Background(), in).(nested)
	after, _ := json.Marshal(in)
	if string(before) != string(after) {
		t.Fatalf("Fill modified its argument:\n%s\n%s", before, after)
	}

	bobURL := GravatarURL("bob@example.com")
	check := func(name string, got *string, want string) {
		t.Helper()
		switch {
		case want == "" && got != nil:
			t.Errorf("%s: avatar_url = %q, want null", name, *got)
		case want != "" && (got == nil || *got != want):
			t.Errorf("%s: avatar_url = %v, want %s", name, got, want)
		}
	}
	check("actor", out.Actor.User.AvatarURL, aliceURL)
	check("refs[0]", out.Refs[0].AvatarURL, aliceURL)
	check("refs[1] (unknown user)", out.Refs[1].AvatarURL, "")
	check("ptrs[0]", out.Ptrs[0].AvatarURL, bobURL)
	check("map", out.ByName["a"].AvatarURL, aliceURL)
	check("interface", out.Any.(struct{ Message api.AgentRef }).Message.Owner.AvatarURL, bobURL)
	check("array", out.Array[0].AvatarURL, aliceURL)
	check("User uses its own email", out.Me.User.AvatarURL, aliceURL)
	check("generic list", out.List.Items[0].Owner.AvatarURL, aliceURL)
	check("embedded", out.Owner.AvatarURL, bobURL)
	if out.Ptrs[1] != nil || string(out.Raw) != `{"display_name":"x"}` {
		t.Error("non-user values must be kept")
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("lookups = %d, want 1 batched lookup", n)
	}

	// Cached: no second lookup for known users; unknown users are looked up again.
	r.Fill(context.Background(), []api.UserRef{{ID: alice}, {ID: bob}})
	if n := calls.Load(); n != 1 {
		t.Errorf("lookups = %d after a cached fill, want 1", n)
	}
}

func TestFillDisabledAndFailures(t *testing.T) {
	alice := uuid.New()
	var calls atomic.Int32
	off := NewResolver(false, staticLookup(map[uuid.UUID]string{alice: "alice@example.com"}, &calls), nil)
	ref := api.UserRef{ID: alice}
	if got := off.Fill(context.Background(), ref).(api.UserRef); got.AvatarURL != nil {
		t.Errorf("disabled: avatar_url = %q", *got.AvatarURL)
	}
	if got := off.Fill(context.Background(), api.User{ID: alice, Email: "alice@example.com"}).(api.User); got.AvatarURL != nil {
		t.Error("disabled: User avatar_url must be null")
	}
	if off.URL("alice@example.com") != nil || calls.Load() != 0 {
		t.Error("disabled resolver must not compute or look up anything")
	}

	failing := NewResolver(true, func(context.Context, []uuid.UUID) (map[uuid.UUID]string, error) {
		return nil, errors.New("db down")
	}, nil)
	got := failing.Fill(context.Background(), []api.UserRef{{ID: alice}}).([]api.UserRef)
	if got[0].AvatarURL != nil {
		t.Error("lookup failure must leave avatar_url null")
	}
	if u := failing.Fill(context.Background(), &api.User{ID: alice, Email: "alice@example.com"}).(*api.User); u.AvatarURL == nil || *u.AvatarURL != aliceURL {
		t.Error("User needs no lookup")
	}

	// Values without users are returned as they are.
	plain := map[string]int{"a": 1}
	if got := failing.Fill(context.Background(), plain).(map[string]int); got["a"] != 1 {
		t.Error("plain value changed")
	}
	if failing.Fill(context.Background(), nil) != nil {
		t.Error("nil must stay nil")
	}
}
