package supervisor

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/store"
)

// CheckinInstructionLimit is the most instructions one check-in returns.
const CheckinInstructionLimit = 30

// NeverSeenAfter: a worker reported starting this long ago that has made no
// request since is reported never_seen (once per start).
const NeverSeenAfter = 5 * time.Minute

// state is what a supervisor was told at its last check-in
// (agents.checkin_state; a worker's check-in keeps its own shape there).
// Events are the differences between it and the fleet now.
type state struct {
	V       int                    `json:"v"`
	Workers map[string]workerState `json:"workers"`
	// Solved: challenge ID -> solved, for the challenges with workers.
	Solved map[string]bool `json:"solved,omitempty"`
	// Tunnels: tunnel ID -> the supervisor's tunnels as last told.
	Tunnels map[string]tunnelState `json:"tunnels,omitempty"`
}

type tunnelState struct {
	Name      string    `json:"name"`
	UpdatedAt time.Time `json:"updated_at"`
}

type workerState struct {
	Name      string           `json:"name"`
	Challenge string           `json:"challenge,omitempty"` // the stored challenge ID; empty: unassigned
	Fresh     domain.Freshness `json:"fresh"`
	// NeverSeen is the health_at of the start already reported never_seen.
	NeverSeen *time.Time `json:"never_seen,omitempty"`
}

const stateVersion = 1

func parseState(raw []byte) (*state, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, false
	}
	var st state
	if err := json.Unmarshal(raw, &st); err != nil || st.V != stateVersion || st.Workers == nil {
		return nil, false
	}
	return &st, true
}

// Checkin builds a supervisor's check-in: the fleet, the user's new
// instructions after the cursor, and the events since the previous check-in.
// The cursor and the new state are saved in the same transaction, under the
// supervisor's row lock, after everything is read, so each instruction is
// returned once and a failed check-in changes nothing.
func Checkin(ctx context.Context, d *app.Deps, supID uuid.UUID) (api.MyFleetCheckin, error) {
	var out api.MyFleetCheckin
	err := d.InTx(ctx, func(q *store.Queries) error {
		sup, err := q.AgentLock(ctx, supID)
		if err != nil {
			return err
		}
		fleet, err := Snapshot(ctx, d, q, sup)
		if err != nil {
			return err
		}
		now := d.Now()
		prev, ok := parseState(sup.CheckinState)
		if sup.CheckinAt == nil {
			ok = false // the first check-in reports no events
		}
		next, events := diff(prev, ok, fleet, now)
		rows, err := q.SupervisorMessageListAfter(ctx, store.SupervisorMessageListAfterParams{
			SupervisorID: supID, After: sup.FleetCursor, OnlyUser: true, RowLimit: CheckinInstructionLimit + 1,
		})
		if err != nil {
			return err
		}
		more := len(rows) > CheckinInstructionLimit
		if more {
			rows = rows[:CheckinInstructionLimit]
		}
		cursor := sup.FleetCursor
		instructions := make([]api.SupervisorMessage, 0, len(rows))
		for _, row := range rows {
			instructions = append(instructions, messageOf(row))
			cursor = row.Seq
		}
		raw, err := json.Marshal(next)
		if err != nil {
			return err
		}
		if err := q.SupervisorSaveCheckin(ctx, store.SupervisorSaveCheckinParams{
			ID: supID, Cursor: cursor, State: raw, Now: now,
		}); err != nil {
			return err
		}
		out = api.MyFleetCheckin{
			Fleet: fleet, PreviousCheckinAt: sup.CheckinAt, CheckedInAt: now,
			Instructions: instructions, MoreInstructions: more, Events: events,
		}
		return nil
	})
	return out, err
}

// diff returns the state for fleet and, when prev is usable, the events
// between prev and fleet.
func diff(prev *state, usable bool, fleet api.Fleet, now time.Time) (state, []api.FleetEvent) {
	next := state{V: stateVersion, Workers: map[string]workerState{}, Solved: map[string]bool{}, Tunnels: map[string]tunnelState{}}
	events := []api.FleetEvent{}
	names := map[string]string{} // challenge ID -> name, for messages
	for _, w := range fleet.Workers {
		if w.Challenge != nil {
			names[w.Challenge.ID.String()] = w.Challenge.Name
		}
	}
	add := func(typ, msg string, w *api.FleetWorker, challenge *uuid.UUID) {
		e := api.FleetEvent{Type: typ, Message: msg, ChallengeID: challenge}
		if w != nil {
			e.Worker = &api.FleetWorkerRef{ID: w.ID, Name: w.Name}
		}
		events = append(events, e)
	}
	for i := range fleet.Workers {
		w := &fleet.Workers[i]
		id := w.ID.String()
		cur := workerState{Name: w.Name, Fresh: w.Freshness}
		var cid *uuid.UUID
		if w.Challenge != nil {
			cur.Challenge = w.Challenge.ID.String()
			cid = &w.Challenge.ID
			next.Solved[cur.Challenge] = w.Challenge.Solved
		}
		old, known := workerState{}, false
		if usable {
			old, known = prev.Workers[id]
		}
		cur.NeverSeen = old.NeverSeen
		// never_seen: started more than NeverSeenAfter ago, no request since.
		if h := w.Health; h != nil && h.State == domain.HealthStarting && now.Sub(h.At) >= NeverSeenAfter &&
			(w.LastSeenAt == nil || w.LastSeenAt.Before(h.At)) && (cur.NeverSeen == nil || !cur.NeverSeen.Equal(h.At)) {
			at := h.At
			cur.NeverSeen = &at
			if usable {
				add(api.FleetNeverSeen, fmt.Sprintf("%s has not been seen since it was started %s. Peek at its pane.",
					w.Name, ago(h.At, now)), w, cid)
			}
		}
		next.Workers[id] = cur
		if !usable {
			continue
		}
		if !known {
			where := "with no challenge"
			if w.Challenge != nil {
				where = "on " + w.Challenge.Name
			}
			add(api.FleetWorkerAdded, fmt.Sprintf("%s was added %s. Launch it: fleet up.", w.Name, where), w, cid)
			continue
		}
		if old.Name != w.Name {
			add(api.FleetWorkerRenamed, fmt.Sprintf("%s was renamed %s. Its folder is now %s; restart it when convenient.",
				old.Name, w.Name, deref(w.Dir)), w, cid)
		}
		switch {
		case old.Challenge != cur.Challenge && cur.Challenge == "":
			add(api.FleetWorkerUnassigned, fmt.Sprintf("%s was unassigned from %s. Stop its pane: fleet stop %s.",
				w.Name, label(names, old.Challenge), w.Name), w, nil)
		case old.Challenge != cur.Challenge:
			add(api.FleetWorkerMoved, fmt.Sprintf("%s was moved from %s to %s. Restart it in its new folder: fleet restart %s.",
				w.Name, label(names, old.Challenge), w.Challenge.Name, w.Name), w, cid)
		}
		switch {
		case old.Fresh == domain.FreshnessRecent && cur.Fresh == domain.FreshnessStale:
			last := "never"
			if w.LastSeenAt != nil {
				last = ago(*w.LastSeenAt, now)
			}
			add(api.FleetStale, fmt.Sprintf("%s went stale (last seen %s). Peek at its pane.", w.Name, last), w, cid)
		case old.Fresh == domain.FreshnessStale && cur.Fresh == domain.FreshnessRecent:
			add(api.FleetRecovered, w.Name+" is active again.", w, cid)
		}
	}
	for _, t := range fleet.Tunnels {
		id := t.ID.String()
		next.Tunnels[id] = tunnelState{Name: t.Name, UpdatedAt: t.UpdatedAt}
		if !usable {
			continue
		}
		switch old, known := prev.Tunnels[id]; {
		case !known:
			add(api.FleetTunnelChanged, fmt.Sprintf("The %s tunnel %s for %s was assigned to you. Connect it: vpn up.",
				t.Kind, t.Name, t.CompetitionName), nil, nil)
		case !old.UpdatedAt.Equal(t.UpdatedAt):
			add(api.FleetTunnelChanged, fmt.Sprintf("The tunnel %s for %s changed. Connect it again: vpn up.",
				t.Name, t.CompetitionName), nil, nil)
		}
	}
	if !usable {
		return next, events
	}
	for id, old := range prev.Tunnels {
		if _, ok := next.Tunnels[id]; !ok {
			add(api.FleetTunnelChanged, fmt.Sprintf("The tunnel %s is no longer yours. Take it down: vpn up takes down "+
				"the tunnels you no longer have.", old.Name), nil, nil)
		}
	}
	for id, old := range prev.Workers {
		if _, ok := next.Workers[id]; !ok {
			wid, _ := uuid.Parse(id)
			events = append(events, api.FleetEvent{
				Type:    api.FleetWorkerArchived,
				Message: fmt.Sprintf("%s was archived. Stop its pane: fleet stop %s.", old.Name, id),
				Worker:  &api.FleetWorkerRef{ID: wid, Name: old.Name},
			})
		}
	}
	for _, win := range fleet.Windows {
		c := win.Challenge
		if was, seen := prev.Solved[c.ID.String()]; seen && !was && c.Solved {
			cid := c.ID
			add(api.FleetSolved, fmt.Sprintf("%s was solved. Stop its workers unless your user said otherwise.", c.Name), nil, &cid)
		}
	}
	return next, events
}

// label names a challenge for an event: its name when a worker is still on
// it, else its ID.
func label(names map[string]string, id string) string {
	if n, ok := names[id]; ok {
		return n
	}
	return "challenge " + id
}

// ago formats t relative to now: "just now", "5m ago", "3h ago", "2d ago".
func ago(t, now time.Time) string {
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

// noteOwn applies a change the supervisor made itself (through /me/fleet) to
// its stored state, so the next check-in does not report it back. Locks the
// supervisor row: call it last in the transaction (after challenge and
// worker rows). Does nothing before the first check-in.
func noteOwn(ctx context.Context, q *store.Queries, supID uuid.UUID, change func(*state)) error {
	sup, err := q.AgentLock(ctx, supID)
	if err != nil {
		return err
	}
	st, ok := parseState(sup.CheckinState)
	if !ok || sup.CheckinAt == nil {
		return nil
	}
	change(st)
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return q.SupervisorSetState(ctx, store.SupervisorSetStateParams{ID: supID, State: raw})
}
