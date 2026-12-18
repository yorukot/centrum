package agentapi

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
)

// Markdown of the supervisor layer (/me/fleet/...), with the same rules as
// markdown.go: every value from users or the provider goes through field or
// name, and message bodies are block-quoted.

// fleetSummary is "6 workers on 3 challenges · 5 recent, 1 stale".
func fleetSummary(f api.Fleet) string {
	counts := map[domain.Freshness]int{}
	for _, w := range f.Workers {
		counts[w.Freshness]++
	}
	s := plural(len(f.Workers), "worker") + " on " + plural(len(f.Windows), "challenge")
	var parts []string
	for _, fr := range []domain.Freshness{domain.FreshnessRecent, domain.FreshnessStale, domain.FreshnessUnknown} {
		if n := counts[fr]; n > 0 {
			label := string(fr)
			if fr == domain.FreshnessUnknown {
				label = "never seen"
			}
			parts = append(parts, strconv.Itoa(n)+" "+label)
		}
	}
	if len(parts) > 0 {
		s += " · " + strings.Join(parts, ", ")
	}
	return s
}

func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return strconv.Itoa(n) + " " + unit + "s"
}

// fleetChallenge is "baby-sqli · web · 300 pts · solved · ACME CTF 2026".
func fleetChallenge(c api.FleetChallengeRef) string {
	solved := "unsolved"
	if c.Solved {
		solved = "solved"
	}
	return name(c.Name) + " · " + name(c.Category) + " · " + strconv.Itoa(int(c.Points)) + " pts · " + solved + " · " +
		name(c.CompetitionName)
}

// fleetWorker is "- claude-1 (baby-sqli/claude-1) · claude-code · claude-opus-5-5 (xhigh): recent 1m ago ·
// working · objective: … · health running: note". The harness and the model tell the supervisor which
// command launches the worker.
func (m *mdWriter) fleetWorker(w api.FleetWorker) {
	s := "- " + name(w.Name)
	if w.Dir != nil {
		s += " (" + name(*w.Dir) + ")"
	}
	if w.Harness != nil {
		s += " · " + name(*w.Harness)
	}
	if w.Model != nil {
		s += " · " + name(*w.Model)
	}
	s += ": "
	if w.LastSeenAt == nil {
		s += "never seen"
	} else {
		s += string(w.Freshness) + " " + Ago(*w.LastSeenAt, m.now)
	}
	if w.Participation != nil {
		s += " · " + string(w.Participation.Status)
		if w.Participation.Objective != nil {
			s += " · objective: " + field(*w.Participation.Objective, maxText)
		}
	} else if w.Challenge != nil {
		s += " · not joined"
	}
	if w.Health != nil {
		s += " · health " + string(w.Health.State)
		if w.Health.Note != nil {
			s += ": " + field(*w.Health.Note, maxText)
		}
		s += " (" + Ago(w.Health.At, m.now) + ")"
	}
	m.line(s)
}

// fleetWorkers writes "## Workers": one "###" per challenge, then the
// unassigned workers.
func (m *mdWriter) fleetWorkers(f api.Fleet) {
	m.section("Workers")
	if len(f.Workers) == 0 {
		m.line("No workers. Ask your user to add some, or add them when told to: ./centrum fleet add.")
		return
	}
	var current string
	unassigned := false
	for _, w := range f.Workers {
		switch {
		case w.Challenge == nil && !unassigned:
			unassigned = true
			m.line("### No challenge (not launched; move them to one when told to)")
		case w.Challenge != nil && w.Challenge.ID.String() != current:
			current = w.Challenge.ID.String()
			m.line("### ", fleetChallenge(*w.Challenge))
		}
		m.fleetWorker(w)
	}
}

// fleetTunnels writes "## Tunnels" when the supervisor has any.
func (m *mdWriter) fleetTunnels(f api.Fleet) {
	if len(f.Tunnels) == 0 {
		return
	}
	m.section("Tunnels")
	m.line("Connect them on this machine before fleet up: ./centrum vpn up.")
	for _, t := range f.Tunnels {
		s := "- " + name(t.Name) + " · " + string(t.Kind) + " · " + name(t.CompetitionName) + " · " + name(t.Summary.Endpoint)
		if len(t.Summary.Routes) > 0 {
			s += " · routes " + names(t.Summary.Routes)
		}
		if t.Notes != "" {
			s += " · notes: " + field(t.Notes, maxText)
		}
		m.line(s)
	}
}

// RenderFleet renders GET /me/fleet.
func RenderFleet(f api.Fleet, now time.Time) string {
	m := &mdWriter{now: now, me: f.Supervisor}
	m.line("# Fleet: ", name(f.Supervisor))
	m.line(fleetSummary(f), fmt.Sprintf(" · at most %d panes per tmux window", f.MaxWorkersPerWindow))
	m.fleetWorkers(f)
	m.fleetTunnels(f)
	return m.String()
}

// RenderFleetCheckin renders POST /me/fleet/checkin.
func RenderFleetCheckin(c api.MyFleetCheckin, now time.Time) string {
	m := &mdWriter{now: now, me: c.Fleet.Supervisor}
	m.line("# Fleet check-in: ", name(c.Fleet.Supervisor))
	prev := "first check-in (events start with the next one)"
	if c.PreviousCheckinAt != nil {
		prev = "previous check-in: " + Ago(*c.PreviousCheckinAt, now)
	}
	m.line(fleetSummary(c.Fleet), " · ", prev)
	if len(c.Instructions) > 0 {
		m.section("Instructions")
		for _, msg := range c.Instructions {
			m.threadMessage(msg)
		}
		if c.MoreInstructions {
			m.blank()
			m.line("More instructions are waiting: check in again.")
		}
	}
	if len(c.Events) > 0 {
		m.section("Events")
		for _, e := range c.Events {
			m.line("- ", field(e.Message, 4*maxText))
		}
	}
	m.fleetWorkers(c.Fleet)
	m.fleetTunnels(c.Fleet)
	return m.String()
}

// threadMessage is "#12 · Alice (user) · 3m ago" and the content quoted.
func (m *mdWriter) threadMessage(msg api.SupervisorMessage) {
	who := "you"
	if msg.Sender != nil {
		who = name(msg.Sender.DisplayName) + " (user)"
	}
	m.line("#", strconv.FormatInt(msg.Seq, 10), " · ", who, " · ", Ago(msg.CreatedAt, m.now))
	m.quote(msg.Content)
}

// RenderFleetChallenges renders GET /me/fleet/challenges.
func RenderFleetChallenges(l api.FleetChallengeList, all bool) string {
	m := &mdWriter{}
	if all {
		m.line("# Challenges")
	} else {
		m.line("# Unsolved challenges")
	}
	if len(l.Items) == 0 {
		m.line("None.")
		return m.String()
	}
	for _, c := range l.Items {
		m.line("- ", fleetChallenge(c.FleetChallengeRef), " · folder ", name(c.Window), " · ",
			plural(int(c.WorkerCount), "worker"), " · ", c.ID.String())
	}
	return m.String()
}

// RenderThread renders GET /me/fleet/messages.
func RenderThread(p api.SupervisorMessagePage, now time.Time) string {
	m := &mdWriter{now: now}
	m.line("# Thread with your user")
	if len(p.Items) == 0 {
		m.line("No messages.")
		return m.String()
	}
	for _, msg := range p.Items {
		m.blank()
		m.threadMessage(msg)
	}
	if p.HasMore && p.PrevCursor != nil {
		m.blank()
		m.line(fmt.Sprintf("More messages: GET /me/fleet/messages?before=%d (older) or ?after=%d (newer)", *p.PrevCursor, p.NextCursor))
	}
	return m.String()
}

// RenderReportPosted renders POST /me/fleet/messages.
func RenderReportPosted(msg api.SupervisorMessage) string {
	return "posted report #" + strconv.FormatInt(msg.Seq, 10) + "\n"
}
