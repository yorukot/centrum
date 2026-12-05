package supervisor

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/agent"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/assignment"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/workspace"
)

// ErrNameTaken: the supervisor's own name is in use (409 name-taken).
var ErrNameTaken = errors.New("supervisor: name taken")

// New describes a supervisor to create (validated by the caller).
type New struct {
	TeamID         uuid.UUID
	Name           string
	Harness, Model *string
	Description    string
	Workers        Spec
	Batches        []Batch
	OwnerID        uuid.UUID
	OwnerName      string
}

// Created is the outcome of Create.
type Created struct {
	SupervisorID uuid.UUID
	Token        store.AgentToken
	Secret       string
	Workers      Added
}

// Create creates, in one transaction, a supervisor owned by n.OwnerID with a
// stored token, and its workers (as AddWorkers, by the owner). Retried when
// a target was merged meanwhile or a planned worker name was taken
// concurrently. ErrNameTaken, ErrFleetFull, assignment.ErrUnknownChallenge.
func Create(ctx context.Context, d *app.Deps, n New) (Created, error) {
	var out Created
	var err error
	for attempt := 1; ; attempt++ {
		err = d.InTx(ctx, func(q *store.Queries) error {
			ids := make([]uuid.UUID, 0, len(n.Batches))
			for _, b := range n.Batches {
				ids = append(ids, b.ChallengeID)
			}
			targets, err := assignment.LockTargets(ctx, q, n.TeamID, ids)
			if err != nil {
				return err
			}
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			now := d.Now()
			sup, err := q.AgentCreate(ctx, store.AgentCreateParams{
				ID: id, TeamID: n.TeamID, OwnerUserID: n.OwnerID, Name: n.Name, Harness: n.Harness, Model: n.Model,
				Description: n.Description, Kind: string(domain.AgentSupervisor), Now: now,
			})
			if db.IsUniqueViolation(err, agent.NameConstraint) {
				return ErrNameTaken
			}
			if err != nil {
				return err
			}
			out = Created{SupervisorID: id}
			if out.Token, out.Secret, err = agent.IssueToken(ctx, d, q, sup, "", &n.OwnerID, nil); err != nil {
				return err
			}
			out.Workers, err = createWorkers(ctx, d, q, sup, targets, n.Batches, n.Workers,
				Adder{Actor: activity.Human(n.OwnerID), TokenBy: &n.OwnerID}, now)
			return err
		})
		retry := errors.Is(err, workspace.ErrChanged) && attempt < workspace.MaxAttempts ||
			db.IsUniqueViolation(err, agent.NameConstraint) && attempt < maxNameRetries
		if !retry {
			return out, err
		}
	}
}
