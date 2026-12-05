package testutil

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/auth"
	"github.com/yorukot/centrum/backend/internal/domain"
)

// Fixtures insert rows with raw SQL so they do not depend on any domain's
// queries. All of them fail the test on error.

// DefaultPassword is the password of users made by CreateUser.
const DefaultPassword = "correct horse battery"

var (
	passwordHashOnce sync.Once
	passwordHash     string
)

func defaultPasswordHash() string {
	passwordHashOnce.Do(func() {
		h, err := auth.HashPassword(DefaultPassword)
		if err != nil {
			panic(err)
		}
		passwordHash = h
	})
	return passwordHash
}

func randSuffix() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func newID() uuid.UUID { return uuid.Must(uuid.NewV7()) }

func (e *Env) exec(sql string, args ...any) {
	e.T.Helper()
	if _, err := e.Pool.Exec(context.Background(), sql, args...); err != nil {
		e.T.Fatalf("testutil: %v\n%s", err, sql)
	}
}

// User is a fixture user (Password is DefaultPassword).
type User struct {
	ID          uuid.UUID
	Email       string
	Password    string
	DisplayName string
}

// CreateUser inserts a user named name with a unique email.
func (e *Env) CreateUser(name string) User {
	e.T.Helper()
	u := User{ID: newID(), Email: name + "-" + randSuffix() + "@example.test", Password: DefaultPassword, DisplayName: name}
	e.exec(`INSERT INTO users (id, email, display_name, password_hash) VALUES ($1, $2, $3, $4)`,
		u.ID, u.Email, u.DisplayName, defaultPasswordHash())
	return u
}

// CreateTeam inserts a team owned by owner and returns its ID.
func (e *Env) CreateTeam(owner User, name string) uuid.UUID {
	e.T.Helper()
	id := newID()
	e.exec(`INSERT INTO teams (id, name, created_by_user_id) VALUES ($1, $2, $3)`, id, name, owner.ID)
	e.AddMember(id, owner, domain.RoleOwner)
	return id
}

// AddMember adds u to the team with role.
func (e *Env) AddMember(teamID uuid.UUID, u User, role domain.TeamRole) {
	e.T.Helper()
	e.exec(`INSERT INTO team_members (team_id, user_id, role) VALUES ($1, $2, $3)`, teamID, u.ID, string(role))
}

// CreateSession inserts a session for u and returns the cookie value.
func (e *Env) CreateSession(u User) string {
	e.T.Helper()
	var b [32]byte
	_, _ = rand.Read(b[:])
	token := hex.EncodeToString(b[:])
	e.exec(`INSERT INTO sessions (id, user_id, token_hash, expires_at) VALUES ($1, $2, $3, $4)`,
		newID(), u.ID, auth.HashToken(token), time.Now().Add(24*time.Hour))
	return token
}

// Agent is a fixture agent.
type Agent struct {
	ID      uuid.UUID
	TeamID  uuid.UUID
	OwnerID uuid.UUID
	Name    string
}

// CreateAgent inserts an agent owned by owner in teamID.
func (e *Env) CreateAgent(teamID uuid.UUID, owner User, name string) Agent {
	e.T.Helper()
	a := Agent{ID: newID(), TeamID: teamID, OwnerID: owner.ID, Name: name}
	e.exec(`INSERT INTO agents (id, team_id, owner_user_id, name) VALUES ($1, $2, $3, $4)`, a.ID, a.TeamID, a.OwnerID, a.Name)
	return a
}

// CreateSupervisor inserts a supervisor (kind supervisor) owned by owner in
// teamID.
func (e *Env) CreateSupervisor(teamID uuid.UUID, owner User, name string) Agent {
	e.T.Helper()
	a := Agent{ID: newID(), TeamID: teamID, OwnerID: owner.ID, Name: name}
	e.exec(`INSERT INTO agents (id, team_id, owner_user_id, name, kind) VALUES ($1, $2, $3, $4, 'supervisor')`,
		a.ID, a.TeamID, a.OwnerID, a.Name)
	return a
}

// AddWorker inserts a worker of the supervisor (owned by its owner),
// assigned to challengeID when it is not nil (no activity is recorded).
func (e *Env) AddWorker(sup Agent, name string, challengeID *uuid.UUID) Agent {
	e.T.Helper()
	a := Agent{ID: newID(), TeamID: sup.TeamID, OwnerID: sup.OwnerID, Name: name}
	e.exec(`INSERT INTO agents (id, team_id, owner_user_id, name, supervisor_id, assigned_challenge_id, assigned_at)
		VALUES ($1, $2, $3, $4, $5, $6::uuid, CASE WHEN $6::uuid IS NULL THEN NULL ELSE now() END)`,
		a.ID, a.TeamID, a.OwnerID, a.Name, sup.ID, challengeID)
	return a
}

// CreateAgentToken inserts a token for the agent and returns the plaintext.
func (e *Env) CreateAgentToken(agentID uuid.UUID) string {
	e.T.Helper()
	tok, err := auth.NewAgentToken()
	if err != nil {
		e.T.Fatalf("testutil: %v", err)
	}
	e.exec(`INSERT INTO agent_tokens (id, agent_id, token_hash, token_prefix) VALUES ($1, $2, $3, $4)`,
		newID(), agentID, tok.Hash, tok.Prefix)
	return tok.Plaintext
}

// CreateCompetition inserts a manual competition in teamID.
func (e *Env) CreateCompetition(teamID uuid.UUID, name string) uuid.UUID {
	e.T.Helper()
	id := newID()
	e.exec(`INSERT INTO competitions (id, team_id, name, provider_kind, sync_enabled) VALUES ($1, $2, $3, 'manual', false)`, id, teamID, name)
	return id
}

// CreateChallenge inserts a local challenge in competitionID.
func (e *Env) CreateChallenge(competitionID uuid.UUID, name, category string) uuid.UUID {
	e.T.Helper()
	id := newID()
	e.exec(`INSERT INTO challenges (id, competition_id, name, category, points) VALUES ($1, $2, $3, $4, 100)`, id, competitionID, name, category)
	return id
}

// JoinHuman inserts a current human participation (status working).
func (e *Env) JoinHuman(challengeID, userID uuid.UUID) uuid.UUID {
	e.T.Helper()
	id := newID()
	e.exec(`INSERT INTO challenge_participants (id, challenge_id, kind, user_id) VALUES ($1, $2, 'human', $3)`, id, challengeID, userID)
	return id
}

// JoinAgent inserts a current agent participation (status working).
func (e *Env) JoinAgent(challengeID, agentID uuid.UUID) uuid.UUID {
	e.T.Helper()
	id := newID()
	e.exec(`INSERT INTO challenge_participants (id, challenge_id, kind, agent_id) VALUES ($1, $2, 'agent', $3)`, id, challengeID, agentID)
	return id
}

// Fixture bundles a typical setup: an owner in a team with a manual
// competition, one challenge and one agent with a token.
type Fixture struct {
	Owner         User
	TeamID        uuid.UUID
	CompetitionID uuid.UUID
	ChallengeID   uuid.UUID
	Agent         Agent
	AgentToken    string
}

// NewFixture creates a Fixture.
func (e *Env) NewFixture() Fixture {
	e.T.Helper()
	owner := e.CreateUser("owner")
	teamID := e.CreateTeam(owner, "Team "+randSuffix())
	compID := e.CreateCompetition(teamID, "Practice CTF")
	chID := e.CreateChallenge(compID, "warmup", "misc")
	ag := e.CreateAgent(teamID, owner, "agent-"+randSuffix())
	return Fixture{Owner: owner, TeamID: teamID, CompetitionID: compID, ChallengeID: chID, Agent: ag, AgentToken: e.CreateAgentToken(ag.ID)}
}
