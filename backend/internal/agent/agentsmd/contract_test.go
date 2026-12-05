package agentsmd

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestDocumentedEndpointsMatchContract keeps the manuals honest: every
// "METHOD /path" and every curl call against $CENTRUM_URL in a rendered
// manual must be an operation in openapi.yaml that its kind of agent may call
// (or a public one), and every such operation must be documented. Workers'
// operations are those with x-centrum-agent-kind worker (the default) or any;
// supervisors' those with supervisor or any.
func TestDocumentedEndpointsMatchContract(t *testing.T) {
	d := testData()
	d.Assignment = &Assignment{ChallengeID: "0193a5b2-0000-7000-8000-000000000001", ChallengeName: "baby-sqli", CompetitionName: "ACME CTF"}
	// With Setup: its curl uses the literal base URL (public GET /cli/centrum), not $CENTRUM_URL.
	d.Setup = NewSetup(testEnv(d))
	worker, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	supervisor, err := RenderSupervisor(d)
	if err != nil {
		t.Fatal(err)
	}
	checkDocumented(t, "AGENTS.md", worker, loadAgentOps(t, "worker"))
	checkDocumented(t, "SUPERVISOR.md", supervisor, loadAgentOps(t, "supervisor"))
}

func checkDocumented(t *testing.T, name, doc string, ops map[string]string) {
	t.Helper()
	documented := map[string]bool{}
	for _, ref := range documentedCalls(doc) {
		key := ref.method + " " + normalizePath(ref.path)
		if _, ok := ops[key]; !ok {
			t.Errorf("%s documents %s %s (%q), which is not an operation in openapi.yaml for its agents", name, ref.method, ref.path, key)
		}
		documented[key] = true
	}
	for key, opID := range ops {
		if !documented[key] && opID != "public" {
			t.Errorf("operation %s (%s) is not documented in %s", opID, key, name)
		}
	}
}

type call struct{ method, path string }

var (
	// "GET /challenges/{id}/messages" in prose and headings.
	proseRe = regexp.MustCompile("\\b(GET|POST|PUT|PATCH|DELETE) (/[A-Za-z0-9_{}.$/-]+)")
	// curl ... -X METHOD "$CENTRUM_URL/path..." (method defaults to GET).
	curlURLRe = regexp.MustCompile(`\$CENTRUM_URL(/[A-Za-z0-9_{}.$/-]*)`)
	curlXRe   = regexp.MustCompile(`-X ([A-Z]+)`)
	uuidRe    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	fileRefRe = regexp.MustCompile(`^F[0-9]+$`) // short file numbers (/me/files/F3)
	paramRe   = regexp.MustCompile(`\{[^}/]*\}`)
)

func documentedCalls(doc string) []call {
	var calls []call
	for _, m := range proseRe.FindAllStringSubmatch(doc, -1) {
		calls = append(calls, call{m[1], strings.TrimRight(m[2], ".,)")})
	}
	// Join continuation lines so one curl command is one line.
	joined := strings.ReplaceAll(doc, "\\\n", " ")
	for _, line := range strings.Split(joined, "\n") {
		if !strings.Contains(line, "curl ") {
			continue
		}
		method := "GET"
		if m := curlXRe.FindStringSubmatch(line); m != nil {
			method = m[1]
		}
		for _, m := range curlURLRe.FindAllStringSubmatch(line, -1) {
			calls = append(calls, call{method, strings.TrimRight(m[1], ".,)")})
		}
	}
	return calls
}

// normalizePath turns "/challenges/$CHALLENGE_ID/receipts/{messageId}" into
// "/challenges/{}/receipts/{}" (and "/me/files/F3" into "/me/files/{}").
func normalizePath(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, "$") || uuidRe.MatchString(s) || paramRe.MatchString(s) || fileRefRe.MatchString(s) {
			segs[i] = "{}"
		}
	}
	return strings.Join(segs, "/")
}

// loadAgentOps maps "METHOD /normalized/path" to the operation ID of every
// operation a token of the given kind (worker or supervisor) may call, by
// x-centrum-agent-kind; public operations map to "public".
func loadAgentOps(t *testing.T, kind string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	ops := map[string]string{}
	for path, item := range spec.Paths {
		for method, node := range item {
			switch method {
			case "get", "post", "put", "patch", "delete":
			default:
				continue
			}
			var op struct {
				OperationID string                 `yaml:"operationId"`
				Security    *[]map[string][]string `yaml:"security"`
				Kind        string                 `yaml:"x-centrum-agent-kind"`
			}
			if err := node.Decode(&op); err != nil {
				t.Fatalf("%s %s: %v", method, path, err)
			}
			if op.Security == nil {
				continue // global default: session cookie only
			}
			key := strings.ToUpper(method) + " " + paramRe.ReplaceAllString(path, "{}")
			if len(*op.Security) == 0 {
				ops[key] = "public"
			}
			if op.Kind == "" {
				op.Kind = "worker"
			}
			if op.Kind != kind && op.Kind != "any" {
				continue
			}
			for _, req := range *op.Security {
				if _, ok := req["agentToken"]; ok {
					ops[key] = op.OperationID
				}
			}
		}
	}
	return ops
}
