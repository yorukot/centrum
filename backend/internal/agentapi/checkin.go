package agentapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/message"
	"github.com/yorukot/centrum/backend/internal/participation"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/workspace"
)

// snapshot is what the agent was told at its previous check-in
// (agents.checkin_state); changes are reported at the top of the next one.
type snapshot struct {
	ChallengeID uuid.UUID `json:"challenge_id"`
	WorkspaceID uuid.UUID `json:"workspace_id"`
	// Members are the workspace's challenges (ID -> name), primary included.
	Members        map[string]string `json:"members"`
	Solved         bool              `json:"solved"`
	Points         int32             `json:"points"`
	DescriptionSHA string            `json:"description_sha"`
	ConnectionSHA  string            `json:"connection_sha"`
	FileSeq        int64             `json:"file_seq"`
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

// checkinInput: ?status=&objective= (objective= clears it), or a JSON body.
func checkinInput(w http.ResponseWriter, r *http.Request) (api.MyCheckinRequest, bool) {
	var in api.MyCheckinRequest
	if isJSON(r) && r.ContentLength != 0 {
		if !httpapi.DecodeOptionalJSON(w, r, &in) {
			return in, false
		}
	}
	q := r.URL.Query()
	if v := q.Get("status"); v != "" && in.Status == nil {
		st := domain.ReportedStatus(strings.TrimSpace(v))
		in.Status = &st
	}
	if vs, ok := q["objective"]; ok && !in.Objective.Set {
		in.Objective = api.Optional[string]{Set: true, Value: strings.Join(vs, " ")}
		if strings.TrimSpace(in.Objective.Value) == "" {
			in.Objective.Null = true
		}
	}
	var v httpapi.Validator
	if in.Status != nil {
		v.Check(in.Status.Valid(), "status", "must be one of working, idle, blocked, finished")
	}
	if in.Objective.Set && !in.Objective.Null {
		v.Length("objective", in.Objective.Value, 0, 1000)
	}
	return in, !v.Failed(w, r)
}

// handoff describes the previous assignment when the agent was reassigned.
type handoff struct {
	id       uuid.UUID
	name     string
	finished bool // the server set the participation there to finished
}

// checkin implements POST /me/checkin: heartbeat, optional status/objective
// update and the digest of everything new since the previous check-in.
//
// The cursor is the participation's inbox cursor in the workspace; it and
// the receipts are written in the same transaction that builds the digest
// (under the workspace write lock), after the digest is complete, so a
// failed check-in changes nothing and a retry returns the same messages.
// Reassignment is handled here: the participation in the previously
// checked-in workspace is set to finished, the agent joins the new one.
func (h *handler) checkin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	in, ok := checkinInput(w, r)
	if !ok {
		return
	}
	agent, err := h.d.Queries.AuthzGetAgent(ctx, p.AgentID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	// The assignment changed since the previous check-in: finish there.
	var prev *handoff
	if agent.CheckinChallengeID != nil && !h.sameWorkspace(ctx, agent.CheckinChallengeID, agent.AssignedChallengeID) {
		if prev, err = h.finishPrevious(ctx, p, *agent.CheckinChallengeID); err != nil {
			httpapi.Internal(w, r, err)
			return
		}
	}
	if agent.AssignedChallengeID == nil {
		if agent.CheckinChallengeID != nil {
			if err := h.d.Queries.AgentapiSaveCheckin(ctx, store.AgentapiSaveCheckinParams{ID: agent.ID, Now: h.d.Now()}); err != nil {
				httpapi.Internal(w, r, err)
				return
			}
		}
		noAssignment(w, r)
		return
	}
	scope, ok := h.d.Authz.ChallengeByID(w, r, *agent.AssignedChallengeID) // presence (heartbeat)
	if !ok {
		return
	}
	var out api.MyCheckin
	var joined participation.Result
	err = workspace.InTx(ctx, h.d, &scope, workspace.Write, func(q *store.Queries) error {
		var err error
		out, joined, err = h.buildCheckin(ctx, q, p, scope, in, prev)
		return err
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	if joined.Changed {
		participation.Publish(ctx, h.d, joined.Participant.ID)
	}
	now := h.d.Now()
	respond(w, r, http.StatusOK, out, func() string { return RenderCheckin(out, now) })
}

// sameWorkspace: both challenges exist and share a workspace.
func (h *handler) sameWorkspace(ctx context.Context, a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return false
	}
	wa, err := h.d.Queries.WorkspaceResolve(ctx, *a)
	if err != nil {
		return false
	}
	wb, err := h.d.Queries.WorkspaceResolve(ctx, *b)
	return err == nil && wa == wb
}

// finishPrevious sets the caller's participation in prevID's workspace to
// finished (when it is current and not finished yet).
func (h *handler) finishPrevious(ctx context.Context, p *httpapi.Principal, prevID uuid.UUID) (*handoff, error) {
	scope, err := httpapi.LoadChallengeScope(ctx, h.d.Queries, prevID)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := &handoff{id: prevID, name: scope.Challenge.Name}
	var res participation.Result
	err = workspace.InTx(ctx, h.d, &scope, workspace.Write, func(q *store.Queries) error {
		res = participation.Result{}
		row, err := participation.LockOwn(ctx, q, scope.WorkspaceID(), p)
		if isNoRows(err) || (err == nil && (row.LeftAt != nil || row.Status == string(domain.StatusFinished))) {
			return nil
		}
		if err != nil {
			return err
		}
		finished := domain.StatusFinished
		res, err = participation.Update(ctx, h.d, q, scope, p, &finished, api.Optional[string]{})
		return err
	})
	if err != nil {
		return nil, err
	}
	if res.Changed {
		out.finished = true
		participation.Publish(ctx, h.d, res.Participant.ID)
	}
	return out, nil
}

// buildCheckin runs inside the workspace write lock.
func (h *handler) buildCheckin(ctx context.Context, q *store.Queries, p *httpapi.Principal, scope httpapi.ChallengeScope,
	in api.MyCheckinRequest, prev *handoff,
) (api.MyCheckin, participation.Result, error) {
	me := p.AgentID
	wsID := scope.WorkspaceID()
	ch := scope.Challenge
	now := h.d.Now()
	agent, err := q.AuthzGetAgent(ctx, me) // fresh: serialised with other check-ins by the lock
	if err != nil {
		return api.MyCheckin{}, participation.Result{}, err
	}
	var last *snapshot
	if agent.CheckinChallengeID != nil && len(agent.CheckinState) > 0 {
		var s snapshot
		if json.Unmarshal(agent.CheckinState, &s) == nil {
			last = &s
		}
	}

	// 1. Participation: join (or resume) when not participating, otherwise
	// apply the given status/objective.
	var joined participation.Result
	row, err := participation.LockOwn(ctx, q, wsID, p)
	switch {
	case isNoRows(err) || (err == nil && row.LeftAt != nil):
		joined, err = participation.Join(ctx, h.d, q, scope, p, participation.JoinOptions{Status: in.Status, Objective: in.Objective})
	case err != nil:
	case in.Status != nil || in.Objective.Set:
		joined, err = participation.Update(ctx, h.d, q, scope, p, in.Status, in.Objective)
	default:
		joined = participation.Result{Participant: row}
	}
	if err != nil {
		return api.MyCheckin{}, joined, err
	}
	own := joined.Participant

	// 2. File numbers, then the snapshot of the facts reported on change.
	if _, err := workspace.NumberFiles(ctx, q, wsID); err != nil {
		return api.MyCheckin{}, joined, err
	}
	ws, err := q.WorkspaceGet(ctx, wsID)
	if err != nil {
		return api.MyCheckin{}, joined, err
	}
	members, err := q.AgentapiWorkspaceMembers(ctx, wsID)
	if err != nil {
		return api.MyCheckin{}, joined, err
	}
	snap := snapshot{
		ChallengeID: ch.ID, WorkspaceID: wsID, Members: map[string]string{wsID.String(): ws.Name},
		Solved:         ch.Status == string(domain.ChallengeSolved) || ch.OfficialStatus == string(domain.OfficialSolved),
		Points:         ch.Points,
		DescriptionSHA: digest(ch.Description), ConnectionSHA: digest(ch.ConnectionInfo), FileSeq: ws.FileSeq,
	}
	for _, m := range members {
		snap.Members[m.ID.String()] = m.Name
	}
	hdr, err := header(ctx, q, scope)
	if err != nil {
		return api.MyCheckin{}, joined, err
	}
	out := api.MyCheckin{
		Agent: agent.Name, Challenge: hdr, You: myParticipant(own, nil, &agent.Name, me), CheckedInAt: now,
		Events: []api.MyEvent{}, Messages: []api.MyMessage{}, Files: []api.MyFile{}, Team: []api.MyTeamChange{},
		LatestSeq: ws.MessageSeq,
	}
	sameChallenge := last != nil && last.ChallengeID == ch.ID
	if sameChallenge {
		out.PreviousCheckinAt = agent.CheckinAt
	}
	out.Events = events(prev, last, snap, scope, own)

	// 3. Messages after the cursor (others' messages in the agent's inbox).
	cursor := own.InboxCursor
	var rows []message.Row
	newCursor := cursor
	if cursor == 0 {
		// First time here: the newest messages, and how many came before.
		res, err := q.MessageListBefore(ctx, store.MessageListBeforeParams{
			ChallengeID: wsID, Before: ws.MessageSeq + 1, ForAgentID: &me, RowLimit: CheckinMessageLimit,
		})
		if err != nil {
			return api.MyCheckin{}, joined, err
		}
		for i := len(res) - 1; i >= 0; i-- {
			rows = append(rows, message.Row(res[i]))
		}
		if len(rows) > 0 {
			older, err := q.AgentapiCountInbox(ctx, store.AgentapiCountInboxParams{
				WorkspaceID: wsID, Before: rows[0].Message.Seq - 1, AgentID: me,
			})
			if err != nil {
				return api.MyCheckin{}, joined, err
			}
			out.OlderMessages = older
		}
		newCursor = ws.MessageSeq
	} else {
		res, err := q.MessageInbox(ctx, store.MessageInboxParams{
			ChallengeID: wsID, After: cursor, AgentID: me, RowLimit: CheckinMessageLimit + 1,
		})
		if err != nil {
			return api.MyCheckin{}, joined, err
		}
		if len(res) > CheckinMessageLimit {
			res, out.MoreMessages = res[:CheckinMessageLimit], true
		}
		for _, x := range res {
			rows = append(rows, message.Row(x))
		}
		if len(rows) > 0 {
			newCursor = rows[len(rows)-1].Message.Seq
		}
	}
	var others []message.Row
	var retrieved []uuid.UUID
	for _, row := range rows {
		if row.Message.SenderAgentID != nil && *row.Message.SenderAgentID == me {
			continue // the agent's own messages are not news
		}
		others = append(others, row)
		retrieved = append(retrieved, row.Message.ID)
	}
	msgs, err := message.Hydrate(ctx, q, others, &me)
	if err != nil {
		return api.MyCheckin{}, joined, err
	}
	out.Messages = myMessages(msgs, me)

	// 4. New files (others' uploads and provider files numbered since).
	if sameChallenge && last.WorkspaceID == wsID {
		files, err := workspaceFiles(ctx, q, wsID, me)
		if err != nil {
			return api.MyCheckin{}, joined, err
		}
		for _, f := range files {
			if f.Number > last.FileSeq && !f.Own && !f.Removed {
				out.Files = append(out.Files, f)
			}
		}
	}

	// 5. Teammates: changes since the previous check-in (the whole current
	// team on the first one).
	team, err := q.ParticipationListForChallenge(ctx, store.ParticipationListForChallengeParams{
		ChallengeID: wsID, IncludeLeft: true,
	})
	if err != nil {
		return api.MyCheckin{}, joined, err
	}
	var since *time.Time
	if sameChallenge {
		since = agent.CheckinAt
	}
	for _, t := range team {
		tp := t.ChallengeParticipant
		if tp.AgentID != nil && *tp.AgentID == me {
			continue
		}
		if c, ok := teamChange(tp, t.UserName, t.AgentName, since); ok {
			out.Team = append(out.Team, c)
		}
	}

	// 6. Only now: verdicts on the agent's flags (claimed, so each is
	// reported once), receipts, cursor, check-in state.
	verdicts, err := flagEvents(ctx, q, me)
	if err != nil {
		return api.MyCheckin{}, joined, err
	}
	if len(verdicts) > 0 {
		// After reassigned/solved, before merges and field changes.
		at := 0
		for at < len(out.Events) && (out.Events[at].Type == api.MyEventReassigned || out.Events[at].Type == api.MyEventSolved) {
			at++
		}
		out.Events = slices.Insert(out.Events, at, verdicts...)
	}
	if len(retrieved) > 0 {
		if err := q.MessageRecordRetrieved(ctx, store.MessageRecordRetrievedParams{
			MessageIds: retrieved, AgentID: me, Now: now,
		}); err != nil {
			return api.MyCheckin{}, joined, err
		}
	}
	if newCursor > cursor {
		if err := q.MessageAdvanceInboxCursor(ctx, store.MessageAdvanceInboxCursorParams{
			Cursor: newCursor, After: cursor, ChallengeID: wsID, AgentID: &me,
		}); err != nil {
			return api.MyCheckin{}, joined, err
		}
	}
	state, err := json.Marshal(snap)
	if err != nil {
		return api.MyCheckin{}, joined, err
	}
	if err := q.AgentapiSaveCheckin(ctx, store.AgentapiSaveCheckinParams{
		ChallengeID: &ch.ID, Now: now, State: state, ID: me,
	}); err != nil {
		return api.MyCheckin{}, joined, err
	}
	return out, joined, nil
}

// teamChange reports a teammate's participation change after since (every
// current participant when since is nil).
func teamChange(p store.ChallengeParticipant, userName, agentName *string, since *time.Time) (api.MyTeamChange, bool) {
	c := api.MyTeamChange{
		Kind: domain.ParticipantKind(p.Kind), Status: domain.ReportedStatus(p.Status), Objective: p.Objective,
	}
	if p.AgentID != nil {
		c.Name = deref(agentName)
	} else {
		c.Name = deref(userName)
	}
	after := func(t *time.Time) bool { return t != nil && since != nil && t.After(*since) }
	switch {
	case since == nil:
		if p.LeftAt != nil {
			return c, false
		}
		c.Change, c.At = "present", p.JoinedAt
		if p.StatusUpdatedAt != nil {
			c.At = *p.StatusUpdatedAt
		}
	case after(p.LeftAt):
		c.Change, c.At = "left", *p.LeftAt
	case p.LeftAt != nil:
		return c, false
	case p.JoinedAt.After(*since):
		c.Change, c.At = "joined", p.JoinedAt
	case after(p.StatusUpdatedAt):
		c.Change, c.At = "updated", *p.StatusUpdatedAt
	default:
		return c, false
	}
	return c, true
}

// events lists the important changes, most important first. Names in the
// sentences are single-line (field), whatever the provider sent.
func events(prev *handoff, last *snapshot, snap snapshot, scope httpapi.ChallengeScope, own store.ChallengeParticipant) []api.MyEvent {
	out := []api.MyEvent{}
	ch := scope.Challenge
	chName, wsName := name(ch.Name), name(scope.Workspace.Name)
	if prev != nil {
		prevName := name(prev.name)
		msg := fmt.Sprintf("You were reassigned from %s to %s. Work on %s now.", prevName, chName, chName)
		if prev.finished {
			msg = fmt.Sprintf("You were reassigned from %s to %s; your status on %s is now finished. Work on %s now.",
				prevName, chName, prevName, chName)
		}
		id := prev.id
		out = append(out, api.MyEvent{Type: api.MyEventReassigned, Message: msg, ChallengeID: &id})
	}
	same := last != nil && last.ChallengeID == ch.ID
	if snap.Solved && (!same || !last.Solved || own.Status != string(domain.StatusFinished)) {
		how := "marked solved by your team"
		if ch.OfficialStatus == string(domain.OfficialSolved) {
			how = "solved officially"
		}
		msg := fmt.Sprintf("%s is %s. Stop working on it and check in with status=finished.", chName, how)
		if own.Status == string(domain.StatusFinished) {
			msg = fmt.Sprintf("%s is %s. Stop working on it.", chName, how)
		}
		out = append(out, api.MyEvent{Type: api.MyEventSolved, Message: msg})
	}
	if !same {
		return out
	}
	wsID := scope.WorkspaceID()
	switch {
	case last.WorkspaceID != wsID && wsID != ch.ID:
		out = append(out, api.MyEvent{Type: api.MyEventMerged, ChallengeID: &wsID, Message: fmt.Sprintf(
			"%s was merged into %s: you now share its messages, files and team; message and file numbers follow %s.",
			chName, wsName, wsName)})
	case last.WorkspaceID != wsID:
		old := last.WorkspaceID
		out = append(out, api.MyEvent{Type: api.MyEventUnmerged, ChallengeID: &old, Message: fmt.Sprintf(
			"%s was split off from %s: it has its own messages, files and team again.", chName, name(last.Members[old.String()]))})
	default:
		var added, removed []string
		for id, n := range snap.Members {
			if _, ok := last.Members[id]; !ok {
				added = append(added, n)
			}
		}
		for id, n := range last.Members {
			if _, ok := snap.Members[id]; !ok {
				removed = append(removed, n)
			}
		}
		slices.Sort(added)
		slices.Sort(removed)
		if len(added) > 0 {
			out = append(out, api.MyEvent{Type: api.MyEventMerged, Message: fmt.Sprintf(
				"%s merged into this challenge: their messages and files were added here.", names(added))})
		}
		if len(removed) > 0 {
			out = append(out, api.MyEvent{Type: api.MyEventUnmerged, Message: fmt.Sprintf(
				"%s split off from this challenge.", names(removed))})
		}
	}
	if last.Points != snap.Points {
		out = append(out, api.MyEvent{Type: api.MyEventPointsChanged,
			Message: fmt.Sprintf("Points changed: %d -> %d.", last.Points, snap.Points)})
	}
	if last.DescriptionSHA != snap.DescriptionSHA {
		out = append(out, api.MyEvent{Type: api.MyEventDescriptionChanged,
			Message: "The description changed; read it again (GET /me/challenge)."})
	}
	if last.ConnectionSHA != snap.ConnectionSHA {
		conn := field(ch.ConnectionInfo, maxText)
		if conn == "" {
			conn = "(none)"
		}
		out = append(out, api.MyEvent{Type: api.MyEventConnectionChanged,
			Message: "Connection info changed: " + conn})
	}
	return out
}
