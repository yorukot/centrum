package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.yaml.in/yaml/v3"

	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/testutil"
)

// The contract test keeps the router and openapi.yaml in lockstep:
//
//  1. every operation in openapi.yaml is routed and every route is documented;
//  2. the route group matches the operation's security: public operations do
//     not require authentication, agent-access operations (x-centrum-agent-access,
//     agentToken in security) accept agent tokens, web-only operations answer
//     403 agent-forbidden to agents, and agent-only operations answer 403
//     agent-only to humans.
//
// It runs against stub handlers too, so it guards an operation's wiring
// before its handler exists.

type operation struct {
	Method      string
	Path        string
	OperationID string                 `yaml:"operationId"`
	Tags        []string               `yaml:"tags"`
	Security    *[]map[string][]string `yaml:"security"`
	AgentAccess bool                   `yaml:"x-centrum-agent-access"`
}

func (o operation) schemes() map[string]bool {
	out := map[string]bool{}
	if o.Security == nil {
		out["sessionCookie"] = true // global default
		return out
	}
	for _, req := range *o.Security {
		for name := range req {
			out[name] = true
		}
	}
	return out
}

func (o operation) public() bool { return o.Security != nil && len(*o.Security) == 0 }

func loadSpec(t *testing.T) []operation {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "openapi.yaml"))
	if err != nil {
		t.Fatalf("read openapi.yaml: %v", err)
	}
	var doc struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatalf("parse openapi.yaml: %v", err)
	}
	var ops []operation
	for path, item := range doc.Paths {
		for method, node := range item {
			switch method {
			case "get", "put", "post", "patch", "delete":
			default:
				continue
			}
			var op operation
			if err := node.Decode(&op); err != nil {
				t.Fatalf("%s %s: %v", method, path, err)
			}
			op.Method, op.Path = strings.ToUpper(method), path
			ops = append(ops, op)
		}
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i].Path+ops[i].Method < ops[j].Path+ops[j].Method })
	return ops
}

var paramRE = regexp.MustCompile(`\{[^}]+\}`)

func normalize(method, path string) string {
	return method + " " + paramRE.ReplaceAllString(path, "{}")
}

func TestRouterMatchesOpenAPI(t *testing.T) {
	env := testutil.New(t)
	ops := loadSpec(t)
	if len(ops) < 50 {
		t.Fatalf("only %d operations parsed from openapi.yaml", len(ops))
	}

	documented := map[string]operation{}
	for _, op := range ops {
		documented[normalize(op.Method, op.Path)] = op
		if op.OperationID == "" || len(op.Tags) == 0 {
			t.Errorf("%s %s: operationId and tags are required", op.Method, op.Path)
		}
		s := op.schemes()
		if op.AgentAccess != s["agentToken"] {
			t.Errorf("%s: x-centrum-agent-access=%v but agentToken in security=%v", op.OperationID, op.AgentAccess, s["agentToken"])
		}
	}

	routed := map[string]bool{}
	err := chi.Walk(env.Handler.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		route = strings.TrimSuffix(route, "/*")
		if !strings.HasPrefix(route, "/api/v1/") {
			return nil
		}
		routed[normalize(method, strings.TrimPrefix(route, "/api/v1"))] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key, op := range documented {
		if !routed[key] {
			t.Errorf("documented but not routed: %s (%s)", key, op.OperationID)
		}
	}
	for key := range routed {
		if _, ok := documented[key]; !ok {
			t.Errorf("routed but not documented in openapi.yaml: %s", key)
		}
	}
}

func TestRouteGroupsMatchSecurity(t *testing.T) {
	env := testutil.New(t)
	fx := env.NewFixture()
	ops := loadSpec(t)
	stubs := 0

	for _, op := range ops {
		path := paramRE.ReplaceAllStringFunc(op.Path, func(p string) string {
			if p == "{code}" {
				return "no-such-invite"
			}
			return uuid.NewString()
		})
		if op.OperationID == "streamEvents" {
			path += "?team_id=" + uuid.NewString() // unknown team: 404 instead of a stream
		}
		var body any
		if op.Method != http.MethodGet && op.Method != http.MethodDelete {
			body = map[string]any{}
		}
		s := op.schemes()
		name := op.OperationID

		anon := env.Anonymous().Do(op.Method, path, body)
		if op.public() {
			if anon.Status == http.StatusUnauthorized {
				t.Errorf("%s is public but answered 401 to an anonymous request", name)
			}
		} else if anon.Status != http.StatusUnauthorized {
			t.Errorf("%s: anonymous request got %d, want 401", name, anon.Status)
		}

		agent := env.AsAgent(fx.AgentToken).Do(op.Method, path, body)
		agentSlug := ""
		if agent.Status == http.StatusForbidden {
			agentSlug = agent.Problem().Slug()
		}
		switch {
		case op.public():
		case s["agentToken"]:
			if agent.Status == http.StatusUnauthorized || agentSlug == httpapi.ProblemAgentForbidden {
				t.Errorf("%s allows agent tokens but answered %d %s", name, agent.Status, agentSlug)
			}
		default:
			if agent.Status != http.StatusForbidden || agentSlug != httpapi.ProblemAgentForbidden {
				t.Errorf("%s is web-only but an agent got %d %q, want 403 agent-forbidden", name, agent.Status, agentSlug)
			}
		}

		human := env.AsUser(fx.Owner).Do(op.Method, path, body)
		humanSlug := ""
		if human.Status == http.StatusForbidden {
			humanSlug = human.Problem().Slug()
		}
		switch {
		case op.public():
		case s["sessionCookie"]:
			if human.Status == http.StatusUnauthorized || humanSlug == httpapi.ProblemAgentOnly {
				t.Errorf("%s allows sessions but a human got %d %s", name, human.Status, humanSlug)
			}
		default:
			if human.Status != http.StatusForbidden || humanSlug != httpapi.ProblemAgentOnly {
				t.Errorf("%s is agent-only but a human got %d %q, want 403 agent-only", name, human.Status, humanSlug)
			}
		}
		if human.Status == http.StatusNotImplemented || agent.Status == http.StatusNotImplemented {
			stubs++
		}
	}
	t.Logf("%d of %d operations are still 501 stubs", stubs, len(ops))
}
