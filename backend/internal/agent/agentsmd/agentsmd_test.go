package agentsmd

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/")

const testToken = "ctm_8fJ2kQ0wP4xYz1Lr7Vb3Nc6Hd9Ta5Ue2"

func testEnv(d Data) Env {
	return Env{URL: d.BaseURL, Token: testToken, AgentName: d.AgentName, AgentID: d.AgentID}
}

// section returns the text from the heading line "## name" up to the next "## ".
func section(doc, name string) string {
	start := strings.Index(doc, "\n## "+name)
	if start < 0 {
		return ""
	}
	rest := doc[start+1:]
	if end := strings.Index(rest[3:], "\n## "); end >= 0 {
		return rest[:end+4]
	}
	return rest
}

// TestEmbeddedTemplateInSync fails when the embedded copy differs from the
// canonical integrations/AGENTS.md.tmpl. Fix with `go generate ./internal/agent/agentsmd`.
func TestEmbeddedTemplateInSync(t *testing.T) {
	canonical, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "integrations", "AGENTS.md.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	if string(canonical) != templateText {
		t.Fatal("internal/agent/agentsmd/AGENTS.md.tmpl is out of date; run `go generate ./internal/agent/agentsmd` in backend/")
	}
}

// TestEmbeddedScriptInSync fails when the embedded helper differs from the
// canonical integrations/scripts/centrum.sh (served at GET /api/v1/cli/centrum).
func TestEmbeddedScriptInSync(t *testing.T) {
	canonical, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "integrations", "scripts", "centrum.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if string(canonical) != Script {
		t.Fatal("internal/agent/agentsmd/centrum.sh is out of date; run `go generate ./internal/agent/agentsmd` in backend/")
	}
	if !strings.HasPrefix(Script, "#!/usr/bin/env bash\n") || strings.Contains(Script, "ctm_") {
		t.Error("the helper must be a bash script without secrets")
	}
}

func testData() Data {
	return Data{
		BaseURL: "https://centrum.example/api/v1", AgentID: "0193a5b2-7c1e-7d4a-9f1e-2b3c4d5e6f70",
		AgentName: "claude-pwn-1", TeamName: "Team Rocket", OwnerName: "Alice", StaleAfter: 10 * time.Minute,
	}
}

func TestRender(t *testing.T) {
	d := testData()
	out, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{d.BaseURL, d.AgentID, d.AgentName, d.TeamName, d.OwnerName, "10 minutes",
		"none yet. Ask your user to assign you a challenge", "centrum.env", "./centrum checkin", "$CENTRUM_TOKEN",
		"No credentials in this copy. Ask your user to create a new token"} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered AGENTS.md lacks %q", want)
		}
	}
	if strings.Contains(out, "{{") || strings.Contains(out, "<no value>") {
		t.Error("rendered AGENTS.md has unexpanded template actions")
	}
	// Without a fresh token: no secret, no setup commands.
	if strings.Contains(out, "ctm_") || strings.Contains(out, "cat > centrum.env") {
		t.Error("a render without credentials must not contain a token or the setup commands")
	}

	// With the credentials: the token exactly once, inside Setup.
	d.Setup = NewSetup(testEnv(d))
	withSetup, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(withSetup, testToken); n != 1 {
		t.Fatalf("token occurs %d times, want 1", n)
	}
	if setup := section(withSetup, "Setup"); !strings.Contains(setup, testToken) || strings.Contains(setup, "No credentials") {
		t.Fatalf("Setup section:\n%s", setup)
	}
	if n := strings.Count(withSetup, "\n"); n > 95 {
		t.Errorf("rendered AGENTS.md has %d lines, want at most 95", n)
	} else {
		t.Logf("rendered with Setup: %d lines; without: %d", n, strings.Count(out, "\n"))
	}
	d.Setup = nil

	d.Assignment = &Assignment{ChallengeID: "0193a5b2-0000-7000-8000-000000000001", ChallengeName: "baby-sqli", CompetitionName: "ACME CTF"}
	out, err = Render(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"**baby-sqli** in ACME CTF (`0193a5b2-0000-7000-8000-000000000001`)"} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered AGENTS.md lacks %q", want)
		}
	}
	if strings.Contains(out, "none yet") {
		t.Error("an assigned agent's AGENTS.md says it has no assignment")
	}
}

// TestGoldenSetup pins the Setup section rendered with credentials.
func TestGoldenSetup(t *testing.T) {
	d := testData()
	d.Setup = NewSetup(testEnv(d))
	out, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	got := section(out, "Setup")
	path := filepath.Join("testdata", "setup.md")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/agent/agentsmd -run Golden -update)", err)
	}
	if got != string(want) {
		t.Errorf("Setup section differs from testdata/setup.md:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	// The heredoc writes exactly the env_file lines.
	if !strings.Contains(got, "<<'EOF'\n"+EnvLines(testEnv(d))+"EOF\n") {
		t.Errorf("the heredoc does not hold EnvLines:\n%s", got)
	}
}

// TestSetupDelimiter: no value can end the heredoc early.
func TestSetupDelimiter(t *testing.T) {
	e := Env{URL: "https://c.example/api/v1", Token: "ctm_x", AgentName: "evil\nEOF\nEOF_1\nrm -rf ~", AgentID: "id"}
	s := NewSetup(e)
	if s.Delimiter != "EOF_2" {
		t.Fatalf("delimiter = %q", s.Delimiter)
	}
	for _, line := range strings.Split(s.Env, "\n") {
		if line == s.Delimiter {
			t.Fatalf("env line equals the delimiter %q", s.Delimiter)
		}
	}
	if NewSetup(Env{AgentName: "plain"}).Delimiter != "EOF" {
		t.Error("the default delimiter is EOF")
	}
}

func TestEnvFile(t *testing.T) {
	out := EnvFile(Env{URL: "https://c.example/api/v1", Token: "ctm_abc'def", AgentName: "it's me", AgentID: "id-1"})
	for _, want := range []string{
		"CENTRUM_URL='https://c.example/api/v1'\n",
		"CENTRUM_TOKEN='ctm_abc'\\''def'\n",
		"CENTRUM_AGENT='it'\\''s me'\n",
		"CENTRUM_AGENT_ID='id-1'\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("env file lacks %q:\n%s", want, out)
		}
	}
	if !strings.HasSuffix(out, EnvLines(Env{URL: "https://c.example/api/v1", Token: "ctm_abc'def", AgentName: "it's me", AgentID: "id-1"})) ||
		!strings.HasPrefix(out, "# Centrum credentials for agent it's me.") {
		t.Errorf("env file = %q", out)
	}
	if ShellQuote("") != "''" || ShellQuote("a b$c") != "'a b$c'" {
		t.Error("ShellQuote")
	}
}

func TestHumanDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		10 * time.Minute: "10 minutes", time.Minute: "1 minute", 90 * time.Second: "90 seconds",
		2 * time.Hour: "2 hours", 30 * time.Second: "30 seconds",
	} {
		if got := HumanDuration(d); got != want {
			t.Errorf("HumanDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestAgentDir(t *testing.T) {
	const id = "0193a5b2-7c1e-7d4a-9f1e-2b3c4d5e6f70"
	for name, want := range map[string]string{
		"claude-pwn-1": "claude-pwn-1", "Codex_2.web": "Codex_2.web", "a": "a",
		"": id, ".hidden": id, "-rf": id, "..": id, "two words": id, "a/b": id, "x;rm": id, "naïve": id, "$(id)": id,
	} {
		if got := AgentDir(name, id); got != want {
			t.Errorf("AgentDir(%q) = %q, want %q", name, got, want)
		}
	}
	d := testData()
	out, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Your own folder is `claude-pwn-1/`.", "never touch other agents' folders",
		"prefix commands with `cd claude-pwn-1 &&`", "unless `claude-pwn-1/centrum.env` exists: then setup is done, just `cd claude-pwn-1`."} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered AGENTS.md lacks %q", want)
		}
	}
	d.AgentName = "pwn agent"
	d.Setup = NewSetup(testEnv(d))
	if out, _ = Render(d); !strings.Contains(out, "mkdir -p "+id+" && cd "+id+"\n") {
		t.Errorf("unsafe name: Setup does not use the agent ID:\n%s", section(out, "Setup"))
	}
}

func TestInstructionsAppended(t *testing.T) {
	d := testData()
	plain, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain, InstructionsHeading) {
		t.Fatal("instructions without a default prompt")
	}
	content := "Be **terse**.\n\n## Not a real section\n- `{{.AgentName}}` stays verbatim"
	d.Instructions = &content
	out, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	if out != plain+"\n"+InstructionsHeading+"\n\n"+content+"\n" {
		t.Fatalf("appended section:\n%s", out[len(plain):])
	}
}
