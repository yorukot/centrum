package supervisor

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/agent"
	"github.com/yorukot/centrum/backend/internal/agent/agentsmd"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/assignment"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/participation"
	"github.com/yorukot/centrum/backend/internal/store"
)

// MaxHealthNoteLength bounds a health note, in characters.
const MaxHealthNoteLength = 500

// ErrUnassigned: the worker has no challenge, so no folder (409).
var ErrUnassigned = errors.New("supervisor: worker unassigned")

// Move reassigns a worker of sup to challengeID, done by the supervisor
// (the activities' actor; assigned_by stays NULL). The change is noted in
// the supervisor's stored state, so its next check-in does not report it.
func Move(ctx context.Context, d *app.Deps, sup store.Agent, worker store.Agent, challengeID uuid.UUID) error {
	res, err := assignment.Set(ctx, d, assignment.Change{
		AgentID: worker.ID, TeamID: worker.TeamID, ChallengeID: &challengeID, ByAgentID: &sup.ID,
		After: func(ctx context.Context, q *store.Queries, a store.Agent, res assignment.Result) error {
			return noteOwn(ctx, q, sup.ID, func(st *state) {
				if ws, ok := st.Workers[a.ID.String()]; ok && res.Current != nil {
					ws.Challenge = res.Current.String()
					st.Workers[a.ID.String()] = ws
				}
			})
		},
	})
	if err != nil {
		return err
	}
	assignment.Publish(d, worker.TeamID, worker.ID, res)
	return nil
}

// ArchiveWorker archives a worker of sup, done by the supervisor; an
// archived worker is left as it is.
func ArchiveWorker(ctx context.Context, d *app.Deps, sup store.Agent, workerID uuid.UUID) error {
	var left []uuid.UUID
	var cleared assignment.Result
	changed := false
	err := d.InTx(ctx, func(q *store.Queries) error {
		cur, err := q.AgentLock(ctx, workerID)
		if err != nil {
			return err
		}
		if cur.ArchivedAt != nil {
			return nil
		}
		changed = true
		if left, cleared, err = agent.Archive(ctx, d, q, cur, activity.Agent(sup.ID), d.Now()); err != nil {
			return err
		}
		return noteOwn(ctx, q, sup.ID, func(st *state) { delete(st.Workers, workerID.String()) })
	})
	if err != nil || !changed {
		return err
	}
	for _, id := range left {
		participation.Publish(ctx, d, id)
	}
	assignment.Publish(d, sup.TeamID, workerID, cleared)
	agent.PublishUpdated(ctx, d, workerID)
	return nil
}

// SetHealth records a worker's health as its supervisor sees it (note: nil
// or empty clears it). Publishes agent.updated when the state or the note
// changed. ErrArchived for an archived worker.
func SetHealth(ctx context.Context, d *app.Deps, workerID uuid.UUID, s domain.HealthState, note *string) error {
	if note != nil {
		if t := strings.TrimSpace(*note); t == "" {
			note = nil
		} else {
			note = &t
		}
	}
	changed := false
	err := d.InTx(ctx, func(q *store.Queries) error {
		cur, err := q.AgentLock(ctx, workerID)
		if err != nil {
			return err
		}
		if cur.ArchivedAt != nil {
			return ErrArchived
		}
		changed = cur.HealthState == nil || *cur.HealthState != string(s) || deref(cur.HealthNote) != deref(note)
		return q.SupervisorSetHealth(ctx, store.SupervisorSetHealthParams{ID: workerID, State: string(s), Note: note, Now: d.Now()})
	})
	if err != nil {
		return err
	}
	if changed {
		agent.PublishUpdated(ctx, d, workerID)
	}
	return nil
}

// ValidNote: a health note is at most MaxHealthNoteLength characters.
func ValidNote(note string) bool { return utf8.RuneCountInString(note) <= MaxHealthNoteLength }

// WorkerFiles are what the helper writes into a worker's folder: the
// supervised AGENTS.md, and centrum.env with the worker's newest active
// token whose stored copy opens; when there is none, a token named
// WorkerTokenName is created (by the supervisor, no human creator).
// ErrArchived, ErrUnassigned.
func WorkerFiles(ctx context.Context, d *app.Deps, sup store.Agent, worker store.Agent) (api.FleetWorkerAgentsMd, error) {
	if worker.ArchivedAt != nil {
		return api.FleetWorkerAgentsMd{}, ErrArchived
	}
	w, err := Worker(ctx, d, d.Queries, sup, worker.ID)
	if err != nil {
		return api.FleetWorkerAgentsMd{}, err
	}
	if w.Dir == nil {
		return api.FleetWorkerAgentsMd{}, ErrUnassigned
	}
	token, ok, err := agent.StoredToken(ctx, d, worker.ID)
	if err != nil {
		return api.FleetWorkerAgentsMd{}, err
	}
	if !ok {
		err = d.InTx(ctx, func(q *store.Queries) error {
			cur, err := q.AgentLock(ctx, worker.ID) // serialises with archiving
			if err != nil {
				return err
			}
			_, token, err = agent.IssueToken(ctx, d, q, cur, WorkerTokenName, nil, nil)
			if errors.Is(err, agent.ErrArchived) {
				return ErrArchived
			}
			return err
		})
		if err != nil {
			return api.FleetWorkerAgentsMd{}, err
		}
	}
	md, prompt, err := agent.RenderAgentsMd(ctx, d, worker.ID, nil, true)
	if err != nil {
		return api.FleetWorkerAgentsMd{}, err
	}
	return api.FleetWorkerAgentsMd{
		Worker: worker.Name, Dir: *w.Dir, Filename: agentsmd.Filename, Content: md,
		EnvFile: agentsmd.EnvFile(agent.Env(d, worker, token)), DefaultPrompt: prompt,
	}, nil
}
