// Package agentsmd renders what an agent gets: the personalised AGENTS.md
// (from the canonical template integrations/AGENTS.md.tmpl, Go
// text/template), centrum.env (the credentials; EnvFile) and the `centrum`
// helper script (integrations/scripts/centrum.sh, served publicly at
// GET /api/v1/cli/centrum). A supervisor gets its own manual instead
// (integrations/SUPERVISOR.md.tmpl, RenderSupervisor), and a supervisor's
// worker a variant of AGENTS.md (Data.Supervised). The templates and the
// script are embedded here as copies kept in sync by `go generate`
// (TestEmbedded*InSync fail when the copies differ).
//
// AGENTS.md is self-contained: a render with credentials (Data.Setup set: at
// token creation, and GET agents-md while the newest active token's encrypted
// copy is stored) has a Setup section that writes centrum.env (the token,
// exactly once) and downloads the helper, so a user only pastes it into the
// agent's chat. Renders without credentials (Data.Setup nil) contain no
// secret and ask for a new token instead. Prose is one line per paragraph or
// list item (the UI soft-wraps it).
package agentsmd

//go:generate cp ../../../../integrations/AGENTS.md.tmpl AGENTS.md.tmpl
//go:generate cp ../../../../integrations/SUPERVISOR.md.tmpl SUPERVISOR.md.tmpl
//go:generate cp ../../../../integrations/scripts/centrum.sh centrum.sh

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"text/template"
	"time"
)

// Filename is the suggested file name of AGENTS.md; EnvFilename and
// ScriptFilename those of the other bundle files.
const (
	Filename       = "AGENTS.md"
	EnvFilename    = "centrum.env"
	ScriptFilename = "centrum"
)

// Data are the template variables.
type Data struct {
	BaseURL   string // CENTRUM_PUBLIC_URL + "/api/v1"
	AgentID   string
	AgentName string
	TeamName  string
	OwnerName string
	// StaleAfter is CENTRUM_STALE_AFTER (check in at least this often).
	StaleAfter time.Duration
	// Assignment is the agent's current assignment (nil: none yet).
	Assignment *Assignment
	// Setup holds the credentials for the Setup section (nil: a render
	// without credentials; the section then asks for a new token).
	Setup *Setup
	// Instructions is the content of the agent owner's default prompt (nil:
	// none). Render appends it verbatim under InstructionsHeading, after the
	// template.
	Instructions *string
	// Supervised selects the variant for a supervisor's worker: its
	// supervisor writes the folder and centrum.env, so Setup is skipped
	// (Setup must be nil) and the agent is told a supervisor runs it.
	Supervised bool
}

// InstructionsHeading starts the section holding the owner's default prompt.
const InstructionsHeading = "## Instructions from your user"

// Setup is the "write centrum.env" heredoc of the Setup section.
type Setup struct {
	// Env are the assignment lines of centrum.env (EnvLines), newline-terminated.
	Env string
	// Delimiter ends the quoted heredoc; no line of Env equals it.
	Delimiter string
}

// NewSetup builds the Setup section's heredoc for e: the same lines as
// centrum.env (EnvLines) and a delimiter that no line of them equals
// ("EOF" unless a value contains a line "EOF").
func NewSetup(e Env) *Setup {
	env := EnvLines(e)
	lines := strings.Split(env, "\n")
	delim := "EOF"
	for i := 1; slices.Contains(lines, delim); i++ {
		delim = fmt.Sprintf("EOF_%d", i)
	}
	return &Setup{Env: env, Delimiter: delim}
}

// Dir is the agent's own folder, created and entered by Setup: the agent
// name when it is a safe path component (only A-Za-z0-9._-, not starting
// with "." or "-"), otherwise the agent ID. Several agents can then share a
// parent folder without clashing.
func (d Data) Dir() string { return AgentDir(d.AgentName, d.AgentID) }

// AgentDir implements Data.Dir.
func AgentDir(name, id string) string {
	if name == "" || name[0] == '.' || name[0] == '-' {
		return id
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return id
		}
	}
	return name
}

// ChallengeDir is the base of a challenge's folder in a supervisor's folder
// (and of its tmux windows' names): the name in lower case with every run of
// characters other than a-z0-9 replaced by "-", trimmed of "-", at most 60
// bytes; the ID's first 8 characters when nothing is left. Challenges whose
// bases clash get "-2", "-3" (package supervisor).
func ChallengeDir(name, id string) string {
	const maxLen = 60
	var sb strings.Builder
	dash := false
	for _, c := range strings.ToLower(name) {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			if dash && sb.Len() > 0 {
				sb.WriteByte('-')
			}
			dash = false
			sb.WriteRune(c)
			continue
		}
		dash = true
	}
	dir := sb.String()
	if len(dir) > maxLen {
		dir = strings.TrimRight(dir[:maxLen], "-")
	}
	if dir == "" {
		if len(id) > 8 {
			id = id[:8]
		}
		return id
	}
	return dir
}

// Assignment describes the assigned challenge in the identity block.
type Assignment struct {
	ChallengeID     string
	ChallengeName   string
	CompetitionName string
}

//go:embed AGENTS.md.tmpl
var templateText string

//go:embed SUPERVISOR.md.tmpl
var supervisorText string

// Script is the `centrum` helper (integrations/scripts/centrum.sh). It
// contains no secrets.
//
//go:embed centrum.sh
var Script string

var (
	tmpl           = parse(Filename, templateText)
	supervisorTmpl = parse("SUPERVISOR.md", supervisorText)
)

func parse(name, text string) *template.Template {
	return template.Must(template.New(name).
		Option("missingkey=error").
		Funcs(template.FuncMap{"humanDuration": HumanDuration}).
		Parse(text))
}

// Render executes the template, then appends the user's instructions (the
// owner's default prompt, verbatim) when d.Instructions is set.
func Render(d Data) (string, error) { return render(tmpl, d) }

// RenderSupervisor renders a supervisor's manual (its AGENTS.md); d.Assignment
// and d.Supervised are unused. d.Instructions is appended as in Render.
func RenderSupervisor(d Data) (string, error) { return render(supervisorTmpl, d) }

func render(t *template.Template, d Data) (string, error) {
	var sb strings.Builder
	if err := t.Execute(&sb, d); err != nil {
		return "", fmt.Errorf("agentsmd: render: %w", err)
	}
	if d.Instructions != nil {
		sb.WriteString("\n" + InstructionsHeading + "\n\n")
		sb.WriteString(*d.Instructions)
		if !strings.HasSuffix(*d.Instructions, "\n") {
			sb.WriteString("\n")
		}
	}
	return sb.String(), nil
}

// Env are the values of centrum.env.
type Env struct {
	URL       string // CENTRUM_PUBLIC_URL + "/api/v1"
	Token     string
	AgentName string
	AgentID   string
}

// EnvFile renders centrum.env: a comment header, then EnvLines.
func EnvFile(e Env) string {
	name := strings.Join(strings.Fields(e.AgentName), " ")
	return "# Centrum credentials for agent " + name + ". Keep this file secret.\n" +
		"# ./centrum reads it; for curl, load it in the same command: . ./centrum.env && curl ...\n" +
		EnvLines(e)
}

// EnvLines renders CENTRUM_URL, CENTRUM_TOKEN, CENTRUM_AGENT and
// CENTRUM_AGENT_ID, single-quoted so that sourcing them in any POSIX shell
// yields the exact values. The Setup section of AGENTS.md writes exactly
// these lines.
func EnvLines(e Env) string {
	var sb strings.Builder
	for _, kv := range [][2]string{
		{"CENTRUM_URL", e.URL}, {"CENTRUM_TOKEN", e.Token}, {"CENTRUM_AGENT", e.AgentName}, {"CENTRUM_AGENT_ID", e.AgentID},
	} {
		sb.WriteString(kv[0] + "=" + ShellQuote(kv[1]) + "\n")
	}
	return sb.String()
}

// ShellQuote quotes s for a POSIX shell: 'it'\”s'.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// HumanDuration formats d for prose, e.g. "10 minutes", "90 seconds", "2 hours".
func HumanDuration(d time.Duration) string {
	plural := func(n int64, unit string) string {
		if n == 1 {
			return "1 " + unit
		}
		return fmt.Sprintf("%d %ss", n, unit)
	}
	switch {
	case d >= time.Hour && d%time.Hour == 0:
		return plural(int64(d/time.Hour), "hour")
	case d >= time.Minute && d%time.Minute == 0:
		return plural(int64(d/time.Minute), "minute")
	default:
		return plural(int64(d.Round(time.Second)/time.Second), "second")
	}
}
