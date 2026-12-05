package supervisor

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/agent/agentsmd"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/tunnel"
)

// ErrNotFound: no such worker of the supervisor (404).
var ErrNotFound = errors.New("supervisor: no such worker")

// Windows names the folders of a team's challenges in a supervisor's folder,
// which are also the names of their first tmux windows:
// agentsmd.ChallengeDir of the challenge's name, with "-2", "-3" and so on
// when it is taken, in challenge ID order. Every challenge of the team takes
// part (not only the fleet's), so adding or moving workers never renames a
// folder, and challenge IDs are time-ordered, so a challenge created later
// never takes the name of an earlier one.
func Windows(ctx context.Context, q *store.Queries, teamID uuid.UUID) (map[uuid.UUID]string, error) {
	rows, err := q.SupervisorTeamChallenges(ctx, teamID)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]string, len(rows))
	used := make(map[string]bool, len(rows))
	for _, c := range rows {
		base := agentsmd.ChallengeDir(c.Name, c.ID.String())
		dir := base
		for n := 2; used[dir]; n++ {
			dir = base + "-" + strconv.Itoa(n)
		}
		used[dir] = true
		out[c.ID] = dir
	}
	return out, nil
}

// Solved: the challenge is solved in Centrum or at the provider.
func Solved(status, official *string) bool {
	return status != nil && *status == string(domain.ChallengeSolved) ||
		official != nil && *official == string(domain.OfficialSolved)
}

// workerOf converts a SupervisorWorkers row.
func workerOf(d *app.Deps, row store.SupervisorWorkersRow, windows map[uuid.UUID]string, now time.Time) api.FleetWorker {
	a := row.Agent
	w := api.FleetWorker{
		ID: a.ID, Name: a.Name, Harness: a.Harness, Model: a.Model,
		Freshness:  domain.ComputeFreshness(a.LastSeenAt, now, d.Config.StaleAfter),
		LastSeenAt: a.LastSeenAt,
		Health:     api.HealthOf(a.HealthState, a.HealthNote, a.HealthAt),
		ArchivedAt: a.ArchivedAt,
	}
	if a.AssignedChallengeID != nil && row.ChallengeName != nil {
		cid := *a.AssignedChallengeID
		win := windows[cid]
		if win == "" { // created after the windows were read
			win = agentsmd.ChallengeDir(*row.ChallengeName, cid.String())
		}
		dir := win + "/" + agentsmd.AgentDir(a.Name, a.ID.String())
		w.Window, w.Dir = &win, &dir
		w.Challenge = &api.FleetChallengeRef{
			ID: cid, Name: *row.ChallengeName, Category: deref(row.ChallengeCategory), Points: derefInt(row.ChallengePoints),
			Solved:        Solved(row.ChallengeStatus, row.ChallengeOfficialStatus),
			CompetitionID: derefID(row.ChallengeCompetitionID), CompetitionName: deref(row.CompetitionName),
		}
	}
	if row.ParticipationStatus != nil {
		w.Participation = &api.FleetParticipation{
			Status: domain.ReportedStatus(*row.ParticipationStatus), Objective: row.ParticipationObjective,
			UpdatedAt: row.ParticipationUpdatedAt,
		}
	}
	return w
}

// Snapshot is a supervisor's fleet: its active workers, and one window
// entry per challenge with workers, in challenge ID order.
func Snapshot(ctx context.Context, d *app.Deps, q *store.Queries, sup store.Agent) (api.Fleet, error) {
	rows, err := q.SupervisorWorkers(ctx, store.SupervisorWorkersParams{SupervisorID: sup.ID})
	if err != nil {
		return api.Fleet{}, err
	}
	windows, err := Windows(ctx, q, sup.TeamID)
	if err != nil {
		return api.Fleet{}, err
	}
	tunnels, err := q.TunnelListForSupervisor(ctx, sup.ID)
	if err != nil {
		return api.Fleet{}, err
	}
	now := d.Now()
	f := api.Fleet{
		Supervisor: sup.Name, MaxWorkersPerWindow: domain.PanesPerWindow,
		Windows: []api.FleetWindow{}, Workers: make([]api.FleetWorker, 0, len(rows)),
		Tunnels: make([]api.FleetTunnel, len(tunnels)),
	}
	for i, t := range tunnels {
		f.Tunnels[i] = TunnelOf(t.Tunnel, t.CompetitionName)
	}
	for _, row := range rows {
		w := workerOf(d, row, windows, now)
		f.Workers = append(f.Workers, w)
		if w.Challenge == nil {
			continue
		}
		if n := len(f.Windows); n > 0 && f.Windows[n-1].Challenge.ID == w.Challenge.ID {
			f.Windows[n-1].WorkerCount++
			continue
		}
		f.Windows = append(f.Windows, api.FleetWindow{Window: *w.Window, Challenge: *w.Challenge, WorkerCount: 1})
	}
	return f, nil
}

// TunnelOf is a tunnel assigned to the supervisor, without its config.
func TunnelOf(t store.Tunnel, competitionName string) api.FleetTunnel {
	return api.FleetTunnel{
		ID: t.ID, Name: t.Name, Kind: domain.TunnelKind(t.Kind), CompetitionID: t.CompetitionID,
		CompetitionName: competitionName, Summary: tunnel.ParseSummary(t.Summary), Notes: t.Notes, UpdatedAt: t.UpdatedAt,
	}
}

// Worker is one worker of the supervisor (archived ones too).
func Worker(ctx context.Context, d *app.Deps, q *store.Queries, sup store.Agent, workerID uuid.UUID) (api.FleetWorker, error) {
	rows, err := q.SupervisorWorkers(ctx, store.SupervisorWorkersParams{SupervisorID: sup.ID, WorkerID: &workerID})
	if err != nil {
		return api.FleetWorker{}, err
	}
	if len(rows) == 0 {
		return api.FleetWorker{}, ErrNotFound
	}
	windows, err := Windows(ctx, q, sup.TeamID)
	if err != nil {
		return api.FleetWorker{}, err
	}
	return workerOf(d, rows[0], windows, d.Now()), nil
}

// Workers are the given workers of the supervisor, in the given order.
func Workers(ctx context.Context, d *app.Deps, q *store.Queries, sup store.Agent, ids []uuid.UUID) ([]api.FleetWorker, error) {
	out := make([]api.FleetWorker, 0, len(ids))
	for _, id := range ids {
		w, err := Worker(ctx, d, q, sup, id)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}

// FindWorker resolves a {workerRef}: a worker's ID (archived ones too) or
// name (case-insensitive, active ones only). ErrNotFound for anything that
// is not one of the supervisor's workers.
func FindWorker(ctx context.Context, q *store.Queries, supID uuid.UUID, ref string) (store.Agent, error) {
	ref = strings.TrimSpace(ref)
	params := store.SupervisorFindWorkerParams{SupervisorID: supID, Name: ref}
	if id, err := uuid.Parse(ref); err == nil {
		params.ID = &id
	}
	a, err := q.SupervisorFindWorker(ctx, params)
	if db.IsNoRows(err) {
		return a, ErrNotFound
	}
	return a, err
}

// Challenges lists the team's challenges a supervisor may put workers on.
func Challenges(ctx context.Context, q *store.Queries, sup store.Agent, includeSolved bool) (api.FleetChallengeList, error) {
	rows, err := q.SupervisorChallenges(ctx, store.SupervisorChallengesParams{
		SupervisorID: sup.ID, TeamID: sup.TeamID, IncludeSolved: includeSolved,
	})
	if err != nil {
		return api.FleetChallengeList{}, err
	}
	windows, err := Windows(ctx, q, sup.TeamID)
	if err != nil {
		return api.FleetChallengeList{}, err
	}
	items := make([]api.FleetChallenge, 0, len(rows))
	for _, c := range rows {
		items = append(items, api.FleetChallenge{
			FleetChallengeRef: api.FleetChallengeRef{
				ID: c.ID, Name: c.Name, Category: c.Category, Points: c.Points,
				Solved:        Solved(&c.Status, &c.OfficialStatus),
				CompetitionID: c.CompetitionID, CompetitionName: c.CompetitionName,
			},
			Window: windows[c.ID], WorkerCount: c.WorkerCount,
		})
	}
	return api.FleetChallengeList{Items: items}, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefInt(n *int32) int32 {
	if n == nil {
		return 0
	}
	return *n
}

func derefID(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}
