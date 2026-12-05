package agentapi

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
)

// The Markdown formats (Accept: text/markdown) are compact and unambiguous:
//
//   - every message starts with a header line
//     "#<seq> <kind> · <sender> · <relative time>[ · → you, <names>][ · re #<seq>][ · files F1, F2]"
//     where the sender is an agent's name, "<name> (human)" or "you"; the
//     content follows as a blockquote, so no content line can pass for a
//     header;
//   - every file is one line "F<n> <name> · <size> · <uploader>[ · <time>][ · <description>]";
//   - important events come first, in a "## Important" section;
//   - every single-line value from users or the provider (names, categories,
//     tags, objectives, file names and descriptions) goes through field:
//     control characters (CR and LF included) become spaces and the length is
//     capped, so no value can forge a line. Message bodies, descriptions and
//     connection info are multi-line: block-quoted or fenced.
//
// Golden files: testdata/*.md (go test ./internal/agentapi -run Golden -update).

// Ago formats t relative to now: "just now", "5m ago", "3h ago", "2d ago".
func Ago(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m ago"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h ago"
	default:
		return strconv.Itoa(int(d/(24*time.Hour))) + "d ago"
	}
}

// Size formats a byte count: "512 B", "2.1 KB", "1.5 MB".
func Size(n *int64) string {
	if n == nil {
		return "size unknown"
	}
	v := float64(*n)
	switch {
	case *n < 1024:
		return strconv.FormatInt(*n, 10) + " B"
	case *n < 1<<20:
		return fmt.Sprintf("%.1f KB", v/(1<<10))
	case *n < 1<<30:
		return fmt.Sprintf("%.1f MB", v/(1<<20))
	default:
		return fmt.Sprintf("%.1f GB", v/(1<<30))
	}
}

type mdWriter struct {
	sb  strings.Builder
	now time.Time
	me  string // the agent's name (dropped from "→ you, ..." lists)
}

// line writes one line; control characters in parts become spaces (a second
// guard behind field).
func (m *mdWriter) line(parts ...string) {
	for _, p := range parts {
		m.sb.WriteString(strings.Map(noControl, p))
	}
	m.sb.WriteByte('\n')
}

// raw writes s and a newline unchanged (quote and fenced only).
func (m *mdWriter) raw(s string) {
	m.sb.WriteString(s)
	m.sb.WriteByte('\n')
}

func noControl(r rune) rune {
	if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
		return ' '
	}
	return r
}

// Length caps of single-line fields, in runes.
const (
	maxName = 200  // names, categories, tags, file names
	maxText = 1000 // objectives (MaxObjectiveLength), file descriptions, connection info in events
)

// field makes a user- or provider-supplied value safe for one Markdown line:
// control characters become spaces, whitespace runs collapse to one space,
// and at most limit runes are kept ("…" marks a cut).
func field(s string, limit int) string {
	s = strings.Join(strings.Fields(strings.Map(noControl, s)), " ")
	if r := []rune(s); len(r) > limit {
		s = strings.TrimRight(string(r[:limit-1]), " ") + "…"
	}
	return s
}

func name(s string) string { return field(s, maxName) }

func names(ss []string) string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = name(s)
	}
	return strings.Join(out, ", ")
}

// blank ends the current paragraph (at most one empty line).
func (m *mdWriter) blank() {
	s := m.sb.String()
	if s != "" && !strings.HasSuffix(s, "\n\n") {
		m.sb.WriteByte('\n')
	}
}

func (m *mdWriter) section(title string) {
	m.blank()
	m.line("## ", title)
}

func (m *mdWriter) String() string { return strings.TrimRight(m.sb.String(), "\n") + "\n" }

// quote writes s as a blockquote (a lone CR also starts a new quoted line).
func (m *mdWriter) quote(s string) {
	s = strings.TrimRight(newlines(s), "\n")
	for _, l := range strings.Split(s, "\n") {
		if l == "" {
			m.raw(">")
		} else {
			m.raw("> " + l)
		}
	}
}

// newlines turns CRLF and lone CR into LF.
func newlines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// fenced writes s as a code block whose fence is longer than any backtick
// run in s.
func (m *mdWriter) fenced(s string) {
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", max(3, longest+1))
	m.raw(fence)
	m.raw(strings.TrimRight(newlines(s), "\n"))
	m.raw(fence)
}

func (m *mdWriter) messages(msgs []api.MyMessage) {
	for i, msg := range msgs {
		if i > 0 {
			m.blank()
		}
		m.message(msg)
	}
}

func (m *mdWriter) message(msg api.MyMessage) {
	from := name(msg.From)
	switch {
	case msg.Own:
		from = "you"
	case msg.FromKind == domain.ActorHuman:
		from += " (human)"
	}
	parts := []string{fmt.Sprintf("#%d %s", msg.Seq, msg.Kind), from, Ago(msg.CreatedAt, m.now)}
	if len(msg.To) > 0 {
		var to []string
		if msg.ToYou {
			to = append(to, "you")
		}
		for _, n := range msg.To {
			if !(msg.ToYou && n == m.me) {
				to = append(to, name(n))
			}
		}
		parts = append(parts, "→ "+strings.Join(to, ", "))
	}
	if msg.ReplyTo != nil {
		parts = append(parts, fmt.Sprintf("re #%d", *msg.ReplyTo))
	}
	if len(msg.Files) > 0 {
		parts = append(parts, "files "+names(msg.Files))
	}
	m.line(strings.Join(parts, " · "))
	m.quote(msg.Content)
}

func (m *mdWriter) file(f api.MyFile) {
	parts := []string{f.Ref + " " + name(f.Name), Size(f.Size)}
	switch {
	case f.Own:
		parts = append(parts, "you")
	case f.UploadedByKind == domain.ActorHuman:
		parts = append(parts, name(f.UploadedBy)+" (human)")
	default:
		parts = append(parts, name(f.UploadedBy))
	}
	if f.Kind == domain.AttachmentArtifact {
		parts = append(parts, Ago(f.CreatedAt, m.now))
	}
	if d := field(f.Description, maxText); d != "" {
		parts = append(parts, d)
	}
	if f.Removed {
		parts = append(parts, "removed by the provider")
	}
	m.line(strings.Join(parts, " · "))
}

// participant: "- name: status · objective: ... · seen 1m ago".
func (m *mdWriter) participant(p api.MyParticipant) {
	who := name(p.Name)
	switch {
	case p.You:
		who = "you"
	case p.Kind == domain.ParticipantHuman:
		who += " (human)"
	}
	if p.Kind == domain.ParticipantHuman {
		s := "- " + who
		if p.LastActiveAt != nil {
			s += " · active " + Ago(*p.LastActiveAt, m.now)
		}
		m.line(s)
		return
	}
	s := "- " + who + ": " + string(p.Status)
	if p.Objective != nil {
		s += " · objective: " + field(*p.Objective, maxText)
	}
	if p.LastActiveAt != nil && !p.You {
		s += " · seen " + Ago(*p.LastActiveAt, m.now)
	}
	m.line(s)
}

// statusText: "unsolved", "solved (official)", "solved (by the team)".
func statusText(h api.MyChallengeHeader) string {
	switch {
	case h.OfficialStatus == domain.OfficialSolved:
		return "solved (official)"
	case h.Status == domain.ChallengeSolved:
		return "solved (by the team)"
	}
	return "unsolved"
}

func (m *mdWriter) header(h api.MyChallengeHeader, extra ...string) {
	parts := []string{name(h.Category), fmt.Sprintf("%d pts", h.Points), statusText(h)}
	parts = append(parts, extra...)
	parts = append(parts, name(h.CompetitionName))
	m.line(strings.Join(parts, " · "))
	if len(h.MergedChallenges) > 0 {
		m.line("merged with: ", names(h.MergedChallenges))
	}
}

// RenderCheckin renders POST /me/checkin.
func RenderCheckin(c api.MyCheckin, now time.Time) string {
	m := &mdWriter{now: now, me: c.Agent}
	m.line("# Check-in: ", name(c.Challenge.Name))
	m.header(c.Challenge)
	you := "you (" + name(c.Agent) + "): " + string(c.You.Status)
	if c.You.Objective != nil {
		you += " · objective: " + field(*c.You.Objective, maxText)
	}
	m.line(you)
	if c.PreviousCheckinAt != nil {
		m.line("previous check-in: ", Ago(*c.PreviousCheckinAt, now))
	} else {
		m.line("first check-in on this challenge: read it with GET /me/challenge")
	}
	if len(c.Events) > 0 {
		m.section("Important")
		for _, e := range c.Events {
			if e.Flag != nil {
				// Built from safe parts; field would collapse spaces in the value.
				m.line("- ", e.Message)
				continue
			}
			m.line("- ", field(e.Message, 4*maxText))
		}
	}
	if len(c.Messages) > 0 {
		m.section(fmt.Sprintf("New messages (%d)", len(c.Messages)))
		m.messages(c.Messages)
	}
	if c.MoreMessages || c.OlderMessages > 0 {
		m.blank()
		if c.MoreMessages {
			m.line("More new messages are waiting: check in again.")
		}
		if c.OlderMessages > 0 {
			m.line(fmt.Sprintf("%d earlier message(s) not shown: GET /me/messages?after=0", c.OlderMessages))
		}
	}
	if len(c.Files) > 0 {
		m.section(fmt.Sprintf("New files (%d)", len(c.Files)))
		for _, f := range c.Files {
			m.file(f)
		}
	}
	if len(c.Team) > 0 {
		m.section("Team")
		for _, t := range c.Team {
			who := name(t.Name)
			if t.Kind == domain.ParticipantHuman {
				who += " (human)"
			}
			switch t.Change {
			case "left":
				m.line("- ", who, ": left ", Ago(t.At, now))
			case "joined", "updated", "present":
				s := "- " + who
				if t.Kind == domain.ParticipantAgent {
					s += ": " + string(t.Status)
					if t.Objective != nil {
						s += " · objective: " + field(*t.Objective, maxText)
					}
				}
				switch t.Change {
				case "joined":
					s += " · joined " + Ago(t.At, now)
				case "updated":
					s += " · updated " + Ago(t.At, now)
				}
				m.line(s)
			}
		}
	}
	if len(c.Events)+len(c.Messages)+len(c.Files)+len(c.Team) == 0 {
		m.blank()
		m.line("Nothing new since the previous check-in.")
	}
	return m.String()
}

// RenderChallenge renders GET /me/challenge.
func RenderChallenge(c api.MyChallenge, now time.Time) string {
	m := &mdWriter{now: now}
	for _, p := range c.Participants {
		if p.You {
			m.me = p.Name
		}
	}
	m.line("# ", name(c.Challenge.Name))
	m.header(c.Challenge, "progress: "+string(c.ProgressState))
	if len(c.Tags) > 0 {
		m.line("tags: ", names(c.Tags))
	}
	m.section("Description")
	if strings.TrimSpace(c.Description) == "" {
		m.line("(none)")
	} else {
		m.quote(c.Description)
	}
	hasInfo := strings.TrimSpace(c.ConnectionInfo) != ""
	if hasInfo || c.BehindTunnel {
		m.section("Connection")
	}
	if hasInfo {
		m.fenced(c.ConnectionInfo)
	}
	if c.BehindTunnel {
		m.line("The competition's hosts are behind a VPN or tunnel, which your user or supervisor connects on this " +
			"machine. If you can't reach them, say so in your status instead of concluding the service is down.")
	}
	m.section(fmt.Sprintf("Files (%d)", len(c.Files)))
	for _, f := range c.Files {
		m.file(f)
	}
	if len(c.Files) > 0 {
		m.line("download: GET /me/files/", c.Files[0].Ref)
	}
	m.section(fmt.Sprintf("Participants (%d)", len(c.Participants)))
	for _, p := range c.Participants {
		m.participant(p)
	}
	m.section(fmt.Sprintf("Recent findings (%d)", len(c.RecentFindings)))
	m.messages(c.RecentFindings)
	m.section(fmt.Sprintf("Flags (%d)", c.FlagCount))
	for _, f := range c.Flags {
		m.line("- ", flagLine(f, c.Challenge.Name, m.now))
	}
	if c.FlagCount > int64(len(c.Flags)) {
		m.line(fmt.Sprintf("showing the newest %d: GET /me/flags", len(c.Flags)))
	}
	m.blank()
	m.line(fmt.Sprintf("latest message: #%d", c.LatestSeq))
	return m.String()
}

// RenderMessages renders GET /me/messages; me is the agent's name.
func RenderMessages(p api.MyMessagePage, me string, now time.Time) string {
	m := &mdWriter{now: now, me: me}
	if len(p.Items) == 0 {
		m.line(fmt.Sprintf("# Messages: none after #%d (latest #%d)", p.NextAfter, p.LatestSeq))
		return m.String()
	}
	m.line(fmt.Sprintf("# Messages #%d-#%d (latest #%d)", p.Items[0].Seq, p.Items[len(p.Items)-1].Seq, p.LatestSeq))
	m.blank()
	m.messages(p.Items)
	if p.HasMore {
		m.blank()
		m.line(fmt.Sprintf("more: GET /me/messages?after=%d", p.NextAfter))
	}
	return m.String()
}

// RenderPosted renders POST /me/messages.
func RenderPosted(msg api.MyMessage) string {
	s := fmt.Sprintf("posted #%d %s", msg.Seq, msg.Kind)
	if len(msg.To) > 0 {
		s += " → " + names(msg.To)
	}
	if msg.ReplyTo != nil {
		s += fmt.Sprintf(" · re #%d", *msg.ReplyTo)
	}
	return s + "\n"
}

// RenderAck renders POST /me/ack.
func RenderAck(a api.MyAckResult) string {
	refs := make([]string, 0, len(a.Acknowledged))
	for _, s := range a.Acknowledged {
		refs = append(refs, "#"+strconv.FormatInt(s, 10))
	}
	return "acknowledged " + strings.Join(refs, ", ") + "\n"
}

// RenderFiles renders GET /me/files.
func RenderFiles(files []api.MyFile, now time.Time) string {
	m := &mdWriter{now: now}
	m.line(fmt.Sprintf("# Files (%d)", len(files)))
	for _, f := range files {
		m.file(f)
	}
	if len(files) > 0 {
		m.line("download: GET /me/files/", files[0].Ref)
	}
	return m.String()
}

// RenderUpload renders POST /me/files.
func RenderUpload(u api.MyUpload, now time.Time) string {
	m := &mdWriter{now: now}
	m.line("uploaded ", u.File.Ref, " ", name(u.File.Name), " · ", Size(u.File.Size))
	if u.Message != nil {
		m.line(strings.TrimRight(RenderPosted(*u.Message), "\n"))
	}
	return m.String()
}

// code renders a single-line value as a Markdown code span that shows it
// exactly: the fence is longer than any backtick run inside, and a value
// starting or ending with a backtick is padded with spaces.
func code(s string) string {
	s = strings.Map(noControl, s)
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		s = " " + s + " "
	}
	return fence + s + fence
}

// quoted is a provider's or human's one-line message in double quotes.
func quoted(s *string) string {
	if s == nil {
		return ""
	}
	if v := field(*s, maxText/2); v != "" {
		return `"` + v + `"`
	}
	return ""
}

// flagLine: "`value` · status · proposer · 5m ago · what happened · "result"";
// the challenge is named when it is not current (merged workspaces).
func flagLine(f api.MyFlag, current string, now time.Time) string {
	parts := []string{code(f.Value)}
	if f.Challenge != current {
		parts[0] += " for " + name(f.Challenge)
	}
	parts = append(parts, string(f.Status))
	switch {
	case f.Own:
		parts = append(parts, "you")
	case f.ProposedKind == domain.ParticipantHuman:
		parts = append(parts, name(f.ProposedBy)+" (human)")
	default:
		parts = append(parts, name(f.ProposedBy))
	}
	parts = append(parts, Ago(f.CreatedAt, now))
	who := "a human"
	if f.DecidedBy != nil {
		who = name(*f.DecidedBy)
	}
	switch {
	case f.Status == domain.FlagPending:
		parts = append(parts, "waiting for a human to submit it")
	case f.Status == domain.FlagSubmitting:
		parts = append(parts, "being submitted by "+who)
	case f.Status == domain.FlagDismissed:
		if f.DecidedBy != nil {
			parts = append(parts, "dismissed by "+who)
		}
	case f.CheckedBy != nil && *f.CheckedBy == domain.FlagCheckedByManual:
		parts = append(parts, "checked by hand by "+who)
	default:
		parts = append(parts, "submitted by "+who)
	}
	if r := quoted(f.ResultMessage); r != "" {
		parts = append(parts, r)
	}
	return strings.Join(parts, " · ")
}

// FlagEvent is the check-in event of a verdict on (or a human dismissal of)
// one of the agent's flags; false for other statuses and system dismissals.
func FlagEvent(f api.MyFlag, challengeID uuid.UUID) (api.MyEvent, bool) {
	var typ api.MyEventType
	switch f.Status {
	case domain.FlagCorrect:
		typ = api.MyEventFlagCorrect
	case domain.FlagIncorrect:
		typ = api.MyEventFlagIncorrect
	case domain.FlagAlreadySolved:
		typ = api.MyEventFlagAlreadySolved
	case domain.FlagDismissed:
		if f.DecidedBy == nil {
			return api.MyEvent{}, false // a system dismissal: the solved event covers it
		}
		typ = api.MyEventFlagDismissed
	default:
		return api.MyEvent{}, false
	}
	who := "a human"
	if f.DecidedBy != nil {
		who = name(*f.DecidedBy)
	}
	val, ch := code(f.Value), name(f.Challenge)
	result := ""
	if r := quoted(f.ResultMessage); r != "" {
		result = " (" + r + ")"
	}
	var msg string
	if typ == api.MyEventFlagDismissed {
		msg = fmt.Sprintf("Your flag %s for %s was dismissed by %s without being submitted%s. Do not propose it again.",
			val, ch, who, result)
	} else {
		how := "submitted by " + who
		if f.CheckedBy != nil && *f.CheckedBy == domain.FlagCheckedByManual {
			how = "checked by hand by " + who
		}
		msg = fmt.Sprintf("Your flag %s for %s was %s: %s%s.", val, ch, how, strings.ReplaceAll(string(f.Status), "_", " "), result)
		switch f.Status {
		case domain.FlagCorrect:
			msg += " " + ch + " is solved."
		case domain.FlagIncorrect:
			msg += " Do not propose it again."
		case domain.FlagAlreadySolved:
			msg += " The team had already solved " + ch + "."
		}
	}
	id := challengeID
	return api.MyEvent{Type: typ, Message: msg, ChallengeID: &id, Flag: &f}, true
}

// RenderFlags renders GET /me/flags; current is the assigned challenge's name.
func RenderFlags(l api.MyFlagList, current string, now time.Time) string {
	m := &mdWriter{now: now}
	m.line(fmt.Sprintf("# Flags: %s (%d)", name(current), len(l.Items)))
	for _, f := range l.Items {
		m.line("- ", flagLine(f, current, now))
	}
	if len(l.Items) == 0 {
		m.line("none yet")
	}
	return m.String()
}

// RenderProposal renders POST /me/flags.
func RenderProposal(p api.MyFlagProposal, now time.Time) string {
	m := &mdWriter{now: now}
	if p.Duplicate {
		m.line("already proposed for ", name(p.Challenge), ": ", flagLine(p.MyFlag, p.Challenge, now))
		m.line("Do not propose it again.")
		return m.String()
	}
	m.line("proposed flag for ", name(p.Challenge), ": ", code(p.Value), " (", string(p.Status), ")")
	m.line("A human will review it and submit it to the CTF; the verdict arrives at your check-in. ",
		"Do not submit flags to the CTF platform yourself.")
	return m.String()
}
