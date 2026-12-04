package flags

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/integration"
	"github.com/yorukot/centrum/backend/internal/participation"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/workspace"
)

const (
	// SubmitTimeout bounds one submission (login, nonce, attempt). The
	// request context is detached: the outcome is recorded even when the
	// client goes away.
	SubmitTimeout = 60 * time.Second
	// StaleAfter: a flag "submitting" for longer was interrupted (restart).
	StaleAfter = 5 * time.Minute
	// SweepEvery is the period of the interrupted-submission sweep.
	SweepEvery = time.Minute

	interruptedMessage = "The submission was interrupted, so the outcome is unknown. Check the CTF before submitting again."
)

// --- proposing ------------------------------------------------------------------

// ProposeInput is a new flag for scope.Challenge (the flag's own challenge).
type ProposeInput struct {
	Value string  // normalised (NormalizeValue)
	Note  *string // normalised (NormalizeNote)
	// JoinAgent lets an agent without a participation join the workspace
	// (the agent layer).
	JoinAgent bool
}

// ProposeResult is the created flag or, for a duplicate value, the existing one.
type ProposeResult struct {
	Row     Row
	Created bool
	Joined  participation.Result
}

// Propose creates a pending flag proposed by p (records flag.proposed,
// meaningful progress, and publishes flag.created after commit). A value
// already listed for the challenge returns the existing flag (Created
// false); nothing is written then.
func Propose(ctx context.Context, d *app.Deps, scope *httpapi.ChallengeScope, p *httpapi.Principal, in ProposeInput) (ProposeResult, error) {
	if f, err := d.Queries.FlagGetByValue(ctx, store.FlagGetByValueParams{ChallengeID: scope.Challenge.ID, Value: in.Value}); err == nil {
		row, err := Detail(ctx, d.Queries, f.ID)
		return ProposeResult{Row: row}, err
	} else if !db.IsNoRows(err) {
		return ProposeResult{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return ProposeResult{}, err
	}
	var res ProposeResult
	err = workspace.InTx(ctx, d, scope, workspace.Write, func(q *store.Queries) error {
		res = ProposeResult{}
		if p.IsAgent() && in.JoinAgent {
			joined, err := participation.Join(ctx, d, q, *scope, p, participation.JoinOptions{EnsureOnly: true})
			if err != nil {
				return err
			}
			res.Joined = joined
		}
		now := d.Activity.Now()
		params := store.FlagInsertParams{ID: id, TeamID: scope.TeamID(), ChallengeID: scope.Challenge.ID,
			Value: in.Value, Note: in.Note, Now: now}
		if p.IsAgent() {
			params.AgentID = &p.AgentID
		} else {
			params.UserID = &p.UserID
		}
		f, err := q.FlagInsert(ctx, params)
		switch {
		case db.IsNoRows(err): // a concurrent proposal of the same value
			f, err = q.FlagGetByValue(ctx, store.FlagGetByValueParams{ChallengeID: scope.Challenge.ID, Value: in.Value})
			if err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			res.Created = true
			if _, err := d.Activity.Record(ctx, q, activity.Entry{
				TeamID: scope.TeamID(), CompetitionID: &scope.Competition.ID, ChallengeID: &scope.Challenge.ID,
				Actor: activity.ActorOf(p), Kind: domain.ActivityFlagProposed,
				Data: map[string]any{"flag_id": f.ID, "value": f.Value}, At: now,
			}); err != nil {
				return err
			}
		}
		res.Row, err = Detail(ctx, q, f.ID)
		return err
	})
	if err != nil {
		return ProposeResult{}, err
	}
	if res.Created {
		r := res.Row
		d.Broker.Publish(realtime.FlagCreated(r.Flag.TeamID, r.CompetitionID, r.Flag.ChallengeID, ToAPI(r)))
	}
	if res.Joined.Changed {
		participation.Publish(ctx, d, res.Joined.Participant.ID)
	}
	return res, nil
}

// --- submitting -----------------------------------------------------------------

// conflictFor explains why a transition from the flag's current status was
// refused.
func conflictFor(s domain.FlagStatus) error {
	switch {
	case s.Checked():
		return ErrChecked
	case s == domain.FlagSubmitting:
		return ErrSubmitting
	}
	return ErrStatusChanged
}

// outcome is the result of a provider call, as stored on the flag.
type outcome struct {
	status    domain.FlagStatus
	message   string
	checkedBy *string
}

// Submit sends the flag to the provider on behalf of user and records the
// outcome. The flag must belong to the caller's team (checked by the
// caller). Errors: ErrNotFound, ErrNotSubmittable, ErrChecked, ErrSubmitting.
// Provider failures are not errors: the flag ends rate_limited or error.
func Submit(ctx context.Context, d *app.Deps, row Row, userID uuid.UUID) (Row, error) {
	if !CanSubmit(row) {
		return row, ErrNotSubmittable
	}
	id := row.Flag.ID
	began, err := d.Queries.FlagBeginSubmit(ctx, store.FlagBeginSubmitParams{UserID: &userID, Now: d.Activity.Now(), ID: id})
	if db.IsNoRows(err) {
		cur, err := Detail(ctx, d.Queries, id)
		if err != nil {
			return row, err
		}
		return cur, conflictFor(status(cur))
	}
	if err != nil {
		return row, err
	}
	// From here on the outcome must be recorded, whatever the client does.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), SubmitTimeout)
	defer cancel()
	if cur, err := Detail(ctx, d.Queries, id); err == nil {
		d.Broker.Publish(realtime.FlagUpdated(cur.Flag.TeamID, cur.CompetitionID, cur.Flag.ChallengeID, ToAPI(cur)))
	}

	scope, err := httpapi.LoadChallengeScope(ctx, d.Queries, began.ChallengeID)
	if err != nil {
		return row, err
	}
	out := callProvider(ctx, d, scope.Competition, deref(row.ChallengeExternalID), began.Value)

	var events []realtime.Event
	var final Row
	err = workspace.InTx(ctx, d, &scope, workspace.WriteChallenge, func(q *store.Queries) error {
		events = nil
		now := d.Activity.Now()
		msg := out.message
		f, err := q.FlagFinishSubmit(ctx, store.FlagFinishSubmitParams{
			Status: string(out.status), ResultMessage: &msg, CheckedBy: out.checkedBy,
			Report: out.status.Checked(), Now: now, ID: id,
		})
		if db.IsNoRows(err) {
			return errSubmissionLost
		}
		if err != nil {
			return err
		}
		if _, err := d.Activity.Record(ctx, q, activity.Entry{
			TeamID: scope.TeamID(), CompetitionID: &scope.Competition.ID, ChallengeID: &scope.Challenge.ID,
			Actor: activity.Human(userID), Kind: domain.ActivityFlagSubmitted, At: now,
			Data: map[string]any{"flag_id": f.ID, "value": f.Value, "status": f.Status, "checked_by": f.CheckedBy,
				"result_message": f.ResultMessage},
		}); err != nil {
			return err
		}
		if out.status.Solves() {
			evs, err := solveOfficially(ctx, d, q, scope, f.ID, now)
			if err != nil {
				return err
			}
			events = append(events, evs...)
		}
		final, err = Detail(ctx, q, id)
		if err != nil {
			return err
		}
		events = append(updatedEvents([]Row{final}), events...)
		return nil
	})
	if errors.Is(err, errSubmissionLost) {
		// The sweep declared it interrupted (it took longer than StaleAfter).
		cur, derr := Detail(ctx, d.Queries, id)
		if derr != nil {
			return row, derr
		}
		return cur, nil
	}
	if err != nil {
		return row, err
	}
	for _, ev := range events {
		d.Broker.Publish(ev)
	}
	return final, nil
}

// callProvider submits the value and maps the answer to the stored outcome.
// Messages for rate_limited and error are written by Centrum (adapter
// messages, never provider text); a verdict keeps the provider's message
// reduced to one line.
func callProvider(ctx context.Context, d *app.Deps, comp store.Competition, externalID, value string) outcome {
	log := d.Logger.With("component", "flags", "competition_id", comp.ID)
	fail := func(msg string) outcome {
		return outcome{status: domain.FlagError, message: clip(msg, MaxMessageLength)}
	}
	p, err := integration.Open(ctx, d, comp)
	if err != nil {
		log.Warn("flag submission: open provider", slog.Any("error", err))
		return fail(integration.ProblemDetail(err))
	}
	fs, ok := p.(provider.FlagSubmitter)
	if !ok {
		return fail("The provider does not support submitting flags.")
	}
	res, err := fs.SubmitFlag(ctx, externalID, value)
	if err != nil {
		pe := provider.AsError(err)
		log.Warn("flag submission failed", slog.Any("error", err))
		switch {
		case pe != nil && pe.Kind == provider.ErrRateLimited:
			msg := "The CTF asked to slow down. Submit it again later."
			if pe.RetryAfter > 0 {
				msg = fmt.Sprintf("The CTF asked to slow down. Submit it again in %d seconds or later.",
					int(math.Ceil(pe.RetryAfter.Seconds())))
			}
			return outcome{status: domain.FlagRateLimited, message: msg}
		case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled):
			return fail("The submission timed out, so the outcome is unknown. Check the CTF before submitting again.")
		case pe != nil && pe.Kind == provider.ErrUnreachable:
			return fail(integration.ProblemDetail(err) + " The outcome is unknown: check the CTF before submitting again.")
		}
		return fail(integration.ProblemDetail(err))
	}
	var st domain.FlagStatus
	var fallback string
	switch res.Status {
	case provider.SubmitCorrect:
		st, fallback = domain.FlagCorrect, "Correct"
	case provider.SubmitIncorrect:
		st, fallback = domain.FlagIncorrect, "Incorrect"
	case provider.SubmitAlreadySolved:
		st, fallback = domain.FlagAlreadySolved, "Already solved"
	default:
		return fail("The provider answered with an unknown verdict.")
	}
	msg := clip(OneLine(res.Message), MaxMessageLength)
	if msg == "" {
		msg = fallback
	}
	by := string(domain.FlagCheckedByProvider)
	return outcome{status: st, message: msg, checkedBy: &by}
}

// solveOfficially marks the challenge solved officially (a correct or
// already_solved provider verdict, like a sync solve: a system
// challenge.official_solved activity with flag_id) and dismisses its other
// open flags. Runs with the challenge locked.
func solveOfficially(ctx context.Context, d *app.Deps, q *store.Queries, scope httpapi.ChallengeScope, flagID uuid.UUID, now time.Time) ([]realtime.Event, error) {
	ch := scope.Challenge
	var events []realtime.Event
	_, err := q.FlagSolveOfficially(ctx, store.FlagSolveOfficiallyParams{ID: ch.ID, Now: now})
	switch {
	case db.IsNoRows(err): // already solved officially
	case err != nil:
		return nil, err
	default:
		if _, err := d.Activity.Record(ctx, q, activity.Entry{
			TeamID: scope.TeamID(), CompetitionID: &scope.Competition.ID, ChallengeID: &ch.ID,
			Actor: activity.System(), Kind: domain.ActivityChallengeOfficialSolved,
			Data: map[string]any{"solved_at": now, "flag_id": flagID}, SkipTouch: true, At: now,
		}); err != nil {
			return nil, err
		}
		events = append(events, realtime.ChallengeUpdated(scope.TeamID(), scope.Competition.ID, ch.ID,
			"official_status", "official_solved_at"))
	}
	dismissed, err := DismissOpen(ctx, d, q, scope.TeamID(), scope.Competition.ID, ch.ID, now)
	if err != nil {
		return nil, err
	}
	return append(events, dismissed...), nil
}

// solveInternally marks the challenge solved internally (a correct manual
// verdict: status solved, solved_by the caller, challenge.status_changed with
// flag_id) and dismisses its other open flags. Runs with the challenge locked.
func solveInternally(ctx context.Context, d *app.Deps, q *store.Queries, scope httpapi.ChallengeScope, userID, flagID uuid.UUID, now time.Time) ([]realtime.Event, error) {
	ch := scope.Challenge
	var events []realtime.Event
	_, err := q.FlagSolveInternally(ctx, store.FlagSolveInternallyParams{ID: ch.ID, Now: now, UserID: &userID})
	switch {
	case db.IsNoRows(err): // already solved
	case err != nil:
		return nil, err
	default:
		if _, err := d.Activity.Record(ctx, q, activity.Entry{
			TeamID: scope.TeamID(), CompetitionID: &scope.Competition.ID, ChallengeID: &ch.ID,
			Actor: activity.Human(userID), Kind: domain.ActivityChallengeStatusChanged,
			Data: map[string]any{"from": ch.Status, "to": string(domain.ChallengeSolved), "flag_id": flagID}, At: now,
		}); err != nil {
			return nil, err
		}
		events = append(events, realtime.ChallengeUpdated(scope.TeamID(), scope.Competition.ID, ch.ID,
			"status", "solved_at", "last_human_update_at"))
		if scope.Merged() {
			events = append(events, realtime.ChallengeUpdated(scope.TeamID(), scope.Competition.ID, scope.WorkspaceID(),
				"last_human_update_at"))
		}
	}
	dismissed, err := DismissOpen(ctx, d, q, scope.TeamID(), scope.Competition.ID, ch.ID, now)
	if err != nil {
		return nil, err
	}
	return append(events, dismissed...), nil
}

// --- manual verdicts and dismissals ---------------------------------------------

// SetVerdict records a verdict by hand (checked_by manual) for a flag Centrum
// cannot submit. Errors: ErrProviderManaged (use Submit), ErrChecked,
// ErrSubmitting.
func SetVerdict(ctx context.Context, d *app.Deps, row Row, userID uuid.UUID, verdict domain.FlagVerdict, message *string) (Row, error) {
	if CanSubmit(row) {
		return row, ErrProviderManaged
	}
	if s := status(row); !s.Submittable() {
		return row, conflictFor(s)
	}
	scope, err := httpapi.LoadChallengeScope(ctx, d.Queries, row.Flag.ChallengeID)
	if err != nil {
		return row, err
	}
	var events []realtime.Event
	var final Row
	err = workspace.InTx(ctx, d, &scope, workspace.WriteChallenge, func(q *store.Queries) error {
		events = nil
		now := d.Activity.Now()
		f, err := q.FlagSetVerdict(ctx, store.FlagSetVerdictParams{
			Status: string(verdict), ResultMessage: message, UserID: &userID, Now: now, ID: row.Flag.ID,
		})
		if db.IsNoRows(err) {
			cur, err := Detail(ctx, q, row.Flag.ID)
			if err != nil {
				return err
			}
			return conflictFor(status(cur))
		}
		if err != nil {
			return err
		}
		if _, err := d.Activity.Record(ctx, q, activity.Entry{
			TeamID: scope.TeamID(), CompetitionID: &scope.Competition.ID, ChallengeID: &scope.Challenge.ID,
			Actor: activity.Human(userID), Kind: domain.ActivityFlagSubmitted, At: now,
			Data: map[string]any{"flag_id": f.ID, "value": f.Value, "status": f.Status, "checked_by": f.CheckedBy,
				"result_message": f.ResultMessage},
		}); err != nil {
			return err
		}
		if verdict == domain.FlagVerdictCorrect {
			evs, err := solveInternally(ctx, d, q, scope, userID, f.ID, now)
			if err != nil {
				return err
			}
			events = append(events, evs...)
		}
		final, err = Detail(ctx, q, f.ID)
		if err != nil {
			return err
		}
		events = append(updatedEvents([]Row{final}), events...)
		return nil
	})
	if err != nil {
		return row, err
	}
	for _, ev := range events {
		d.Broker.Publish(ev)
	}
	return final, nil
}

// Dismiss rejects an open flag without sending it (a dismissed flag is
// returned unchanged). Errors: ErrChecked, ErrSubmitting.
func Dismiss(ctx context.Context, d *app.Deps, row Row, userID uuid.UUID, message *string) (Row, error) {
	switch s := status(row); {
	case s == domain.FlagDismissed:
		return row, nil
	case !s.Open():
		return row, conflictFor(s)
	}
	scope, err := httpapi.LoadChallengeScope(ctx, d.Queries, row.Flag.ChallengeID)
	if err != nil {
		return row, err
	}
	var final Row
	changed := false
	err = workspace.InTx(ctx, d, &scope, workspace.Write, func(q *store.Queries) error {
		changed = false
		now := d.Activity.Now()
		f, err := q.FlagDismiss(ctx, store.FlagDismissParams{Message: message, UserID: &userID, Now: now, ID: row.Flag.ID})
		if db.IsNoRows(err) {
			cur, err := Detail(ctx, q, row.Flag.ID)
			if err != nil {
				return err
			}
			if status(cur) == domain.FlagDismissed {
				final = cur
				return nil
			}
			return conflictFor(status(cur))
		}
		if err != nil {
			return err
		}
		changed = true
		if _, err := d.Activity.Record(ctx, q, activity.Entry{
			TeamID: scope.TeamID(), CompetitionID: &scope.Competition.ID, ChallengeID: &scope.Challenge.ID,
			Actor: activity.Human(userID), Kind: domain.ActivityFlagDismissed, At: now,
			Data: map[string]any{"flag_id": f.ID, "value": f.Value, "message": f.ResultMessage},
		}); err != nil {
			return err
		}
		final, err = Detail(ctx, q, f.ID)
		return err
	})
	if err != nil {
		return row, err
	}
	if changed {
		d.Broker.Publish(realtime.FlagUpdated(final.Flag.TeamID, final.CompetitionID, final.Flag.ChallengeID, ToAPI(final)))
	}
	return final, nil
}

// --- interrupted submissions ----------------------------------------------------

// SweepInterrupted turns submissions left "submitting" for longer than
// StaleAfter (a restart in the middle of one) into error, outcome unknown.
func SweepInterrupted(ctx context.Context, d *app.Deps) error {
	msg := interruptedMessage
	now := d.Activity.Now()
	stale, err := d.Queries.FlagFailStale(ctx, store.FlagFailStaleParams{Message: &msg, Now: now, Before: now.Add(-StaleAfter)})
	if err != nil || len(stale) == 0 {
		return err
	}
	ids := make([]uuid.UUID, 0, len(stale))
	for _, f := range stale {
		ids = append(ids, f.ID)
	}
	d.Logger.Warn("flags: interrupted submissions marked as error", slog.Int("count", len(ids)))
	rows, err := Details(ctx, d.Queries, ids)
	if err != nil {
		return err
	}
	for _, ev := range updatedEvents(rows) {
		d.Broker.Publish(ev)
	}
	return nil
}

// sweepLoop runs SweepInterrupted at startup and every SweepEvery.
func sweepLoop(d *app.Deps) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		ticker := time.NewTicker(SweepEvery)
		defer ticker.Stop()
		for {
			if err := SweepInterrupted(ctx, d); err != nil && ctx.Err() == nil {
				d.Logger.Warn("flags: sweep interrupted submissions", slog.Any("error", err))
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			}
		}
	}
}
