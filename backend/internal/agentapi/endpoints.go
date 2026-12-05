package agentapi

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"mime"
	"net/http"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/attachment"
	"github.com/yorukot/centrum/backend/internal/challenge"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/message"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/workspace"
)

// challenge implements GET /me/challenge.
func (h *handler) challenge(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	_, scope, ok := h.assigned(w, r)
	if !ok {
		return
	}
	if err := h.ensureNumbers(ctx, &scope); err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	me := p.AgentID
	q := h.d.Queries
	c, err := challenge.Load(ctx, q, scope, challenge.TimesAt(h.d.Config, h.d.Now()))
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	hdr, err := header(ctx, q, scope)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	out := api.MyChallenge{
		Challenge: hdr, ProgressState: c.ProgressState, Tags: api.NonNil(c.Tags),
		Description: c.Description, ConnectionInfo: c.ConnectionInfo, LatestSeq: c.MessageSeq,
		Participants: []api.MyParticipant{},
	}
	if out.BehindTunnel, err = q.TunnelExists(ctx, scope.Competition.ID); err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	if out.Files, err = workspaceFiles(ctx, q, scope.WorkspaceID(), me); err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	team, err := q.ParticipationListForChallenge(ctx, store.ParticipationListForChallengeParams{ChallengeID: scope.WorkspaceID()})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	for _, t := range team {
		out.Participants = append(out.Participants, myParticipant(t.ChallengeParticipant, t.UserName, t.AgentName, me))
	}
	finding := string(domain.MessageFinding)
	res, err := q.MessageListBefore(ctx, store.MessageListBeforeParams{
		ChallengeID: scope.WorkspaceID(), Before: math.MaxInt64, Kind: &finding, ForAgentID: &me, RowLimit: RecentFindings,
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	rows := make([]message.Row, 0, len(res))
	for i := len(res) - 1; i >= 0; i-- {
		rows = append(rows, message.Row(res[i]))
	}
	msgs, err := message.Hydrate(ctx, q, rows, &me)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	out.RecentFindings = myMessages(msgs, me)
	if out.Flags, out.FlagCount, err = challengeFlags(ctx, q, scope.WorkspaceID(), me); err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	now := h.d.Now()
	respond(w, r, http.StatusOK, out, func() string { return RenderChallenge(out, now) })
}

// messages implements GET /me/messages[?after=N&limit=]: the agent's inbox
// view of the workspace (broadcasts, messages to it, its own), forward from
// after, or the newest ones without after. Returned messages from others get
// retrieved receipts; the check-in cursor does not move.
func (h *handler) messages(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	_, scope, ok := h.assigned(w, r)
	if !ok {
		return
	}
	limit, ok := httpapi.QueryInt(w, r, "limit", DefaultMessageLimit, 1, MaxMessageLimit)
	if !ok {
		return
	}
	after, ok := httpapi.QueryInt64(w, r, "after", -1, 0, math.MaxInt64)
	if !ok {
		return
	}
	me := p.AgentID
	var page api.MyMessagePage
	err := workspace.InTx(ctx, h.d, &scope, workspace.Read, func(q *store.Queries) error {
		wsID := scope.WorkspaceID()
		page = api.MyMessagePage{LatestSeq: scope.Workspace.MessageSeq}
		var rows []message.Row
		if after < 0 {
			res, err := q.MessageListBefore(ctx, store.MessageListBeforeParams{
				ChallengeID: wsID, Before: math.MaxInt64, ForAgentID: &me, RowLimit: int32(limit),
			})
			if err != nil {
				return err
			}
			for i := len(res) - 1; i >= 0; i-- {
				rows = append(rows, message.Row(res[i]))
			}
			page.NextAfter = page.LatestSeq
		} else {
			res, err := q.MessageListAfter(ctx, store.MessageListAfterParams{
				ChallengeID: wsID, After: after, ForAgentID: &me, RowLimit: int32(limit + 1),
			})
			if err != nil {
				return err
			}
			if len(res) > limit {
				res, page.HasMore = res[:limit], true
			}
			for _, x := range res {
				rows = append(rows, message.Row(x))
			}
			page.NextAfter = min(after, page.LatestSeq)
			if len(rows) > 0 {
				page.NextAfter = rows[len(rows)-1].Message.Seq
			}
		}
		var retrieved []uuid.UUID
		for _, row := range rows {
			if row.Message.SenderAgentID == nil || *row.Message.SenderAgentID != me {
				retrieved = append(retrieved, row.Message.ID)
			}
		}
		if len(retrieved) > 0 {
			if err := q.MessageRecordRetrieved(ctx, store.MessageRecordRetrievedParams{
				MessageIds: retrieved, AgentID: me, Now: h.d.Now(),
			}); err != nil {
				return err
			}
		}
		msgs, err := message.Hydrate(ctx, q, rows, &me)
		if err != nil {
			return err
		}
		page.Items = myMessages(msgs, me)
		return nil
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	now := h.d.Now()
	respond(w, r, http.StatusOK, page, func() string { return RenderMessages(page, p.AgentName, now) })
}

// post implements POST /me/messages?kind=&to=a,b&reply=N with a raw text
// body (or a MyPostMessageRequest JSON body). The agent joins its assigned
// challenge when it does not participate yet.
func (h *handler) post(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	_, scope, ok := h.assigned(w, r)
	if !ok {
		return
	}
	var req api.MyPostMessageRequest
	if isJSON(r) {
		if !httpapi.DecodeJSON(w, r, &req) {
			return
		}
	} else if req.Content, ok = readText(w, r, "content"); !ok {
		return
	}
	var v httpapi.Validator
	if req.Kind == nil {
		kind := domain.MessageDiscussion
		if raw := r.URL.Query().Get("kind"); raw != "" {
			kind = domain.MessageKind(strings.TrimSpace(raw))
		}
		req.Kind = &kind
	}
	if req.To == nil {
		req.To = queryList(r, "to")
	}
	if req.Reply == nil {
		if raw := r.URL.Query().Get("reply"); raw != "" {
			n, ok := parseSeq(raw)
			if !ok {
				v.Add("reply", "must be a message number such as 41")
			}
			req.Reply = &n
		}
	}
	if v.Failed(w, r) {
		return
	}
	key, ok := message.IdempotencyKey(w, r)
	if !ok {
		return
	}
	in := message.Input{Content: req.Content, Kind: *req.Kind, IdempotencyKey: key, JoinAgent: true}
	if len(req.To) > 0 {
		ids, errs, err := recipientsByName(ctx, h.d.Queries, scope, req.To)
		if err != nil {
			httpapi.Internal(w, r, err)
			return
		}
		if len(errs) > 0 {
			badRecipients(w, r, h.d.Queries, scope, errs)
			return
		}
		in.RecipientType, in.AgentIDs = domain.RecipientsAgents, ids
	}
	if req.Reply != nil {
		found, err := messageIDsBySeq(ctx, h.d.Queries, scope.WorkspaceID(), p.AgentID, []int64{*req.Reply})
		if err != nil {
			httpapi.Internal(w, r, err)
			return
		}
		m, ok := found[*req.Reply]
		if !ok {
			httpapi.InvalidField(w, r, "reply", fmt.Sprintf("#%d is not a message of this challenge", *req.Reply))
			return
		}
		in.ReplyToID = &m.ID
	}
	res, err := message.Publish(ctx, h.d, &scope, p, in)
	if message.WriteError(w, r, err) {
		return
	}
	out := myMessage(res.Message, p.AgentID)
	status := http.StatusCreated
	if !res.Created {
		status = http.StatusOK
	}
	respond(w, r, status, out, func() string { return RenderPosted(out) })
}

// ack implements POST /me/ack?seq=41,42 (or {"seq": [41, 42]}).
func (h *handler) ack(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	_, scope, ok := h.assigned(w, r)
	if !ok {
		return
	}
	var req api.MyAckRequest
	if isJSON(r) && r.ContentLength != 0 {
		if !httpapi.DecodeOptionalJSON(w, r, &req) {
			return
		}
	}
	var v httpapi.Validator
	for _, raw := range queryList(r, "seq") {
		n, ok := parseSeq(raw)
		if !ok {
			v.Add("seq", raw+": not a message number")
			continue
		}
		req.Seq = append(req.Seq, n)
	}
	if len(req.Seq) == 0 && !v.HasErrors() {
		v.Add("seq", "is required (message numbers such as 41,42)")
	}
	if v.Failed(w, r) {
		return
	}
	me := p.AgentID
	out := api.MyAckResult{Acknowledged: []int64{}}
	errInvalid := errors.New("invalid")
	err := workspace.InTx(ctx, h.d, &scope, workspace.Read, func(q *store.Queries) error {
		out.Acknowledged = out.Acknowledged[:0]
		v = httpapi.Validator{}
		found, err := messageIDsBySeq(ctx, q, scope.WorkspaceID(), me, req.Seq)
		if err != nil {
			return err
		}
		for _, seq := range req.Seq {
			m, ok := found[seq]
			switch {
			case !ok:
				v.Add("seq", fmt.Sprintf("#%d is not a message of this challenge", seq))
			case m.SenderAgentID != nil && *m.SenderAgentID == me:
				v.Add("seq", fmt.Sprintf("#%d is your own message", seq))
			case domain.RecipientType(m.RecipientType) != domain.RecipientsAll && !m.IsRecipient:
				v.Add("seq", fmt.Sprintf("#%d is addressed to other agents", seq))
			}
		}
		if v.HasErrors() {
			return errInvalid
		}
		for _, seq := range req.Seq {
			if _, err := q.MessageAcknowledge(ctx, store.MessageAcknowledgeParams{
				MessageID: found[seq].ID, AgentID: me, Now: h.d.Now(),
			}); err != nil {
				return err
			}
			if !containsSeq(out.Acknowledged, seq) {
				out.Acknowledged = append(out.Acknowledged, seq)
			}
		}
		return nil
	})
	switch {
	case errors.Is(err, errInvalid):
		v.Failed(w, r)
		return
	case err != nil:
		httpapi.Internal(w, r, err)
		return
	}
	respond(w, r, http.StatusOK, out, func() string { return RenderAck(out) })
}

func containsSeq(s []int64, n int64) bool {
	for _, x := range s {
		if x == n {
			return true
		}
	}
	return false
}

// files implements GET /me/files.
func (h *handler) files(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	_, scope, ok := h.assigned(w, r)
	if !ok {
		return
	}
	if err := h.ensureNumbers(ctx, &scope); err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	files, err := workspaceFiles(ctx, h.d.Queries, scope.WorkspaceID(), p.AgentID)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	list := api.NewList(files, nil)
	now := h.d.Now()
	respond(w, r, http.StatusOK, list, func() string { return RenderFiles(list.Items, now) })
}

// downloadFile implements GET /me/files/{fileRef} (F3, f3 or 3).
func (h *handler) downloadFile(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, scope, ok := h.assigned(w, r)
	if !ok {
		return
	}
	n, ok := parseFileRef(chi.URLParam(r, "fileRef"))
	if !ok {
		httpapi.NotFound(w, r)
		return
	}
	row, err := h.d.Queries.AttachmentGetByNumber(ctx, store.AttachmentGetByNumberParams{
		WorkspaceID: scope.WorkspaceID(), FileNumber: n,
	})
	if isNoRows(err) {
		httpapi.NotFound(w, r)
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	a := row.Attachment
	fileScope := scope
	if a.ChallengeID != scope.Challenge.ID {
		// Provider files of another member are fetched with that challenge's provider data.
		if fileScope, err = httpapi.LoadChallengeScope(ctx, h.d.Queries, a.ChallengeID); err != nil {
			httpapi.Internal(w, r, err)
			return
		}
	}
	attachment.Serve(w, r, h.d, fileScope, a)
}

// upload implements POST /me/files?name=&description=[&note=&kind=] with
// the raw file as the body (same size limit and storage as the multipart
// upload). With note, a message (kind, default progress) linking the file
// is posted too. With an Idempotency-Key the agent already used for an
// upload, it answers 200 with the original file and note without reading
// the body; the note is posted with a key derived from it (noteKey), so a
// retry after a partial failure never posts it twice either.
func (h *handler) upload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	_, scope, ok := h.assigned(w, r)
	if !ok {
		return
	}
	key, ok := message.IdempotencyKey(w, r)
	if !ok {
		return
	}
	if key != nil && h.replayUpload(w, r, scope, *key) {
		return
	}
	query := r.URL.Query()
	name := attachment.SanitizeName(query.Get("name"))
	description := strings.TrimSpace(query.Get("description"))
	note := strings.TrimSpace(query.Get("note"))
	kind := domain.MessageProgress
	if raw := query.Get("kind"); raw != "" {
		kind = domain.MessageKind(strings.TrimSpace(raw))
	}
	var v httpapi.Validator
	v.Check(name != "", "name", "is required (the file name, e.g. ?name=exploit.py)")
	v.Length("description", description, 0, 2000)
	if note != "" {
		v.Check(kind.Valid(), "kind", "must be one of discussion, finding, progress, blocker, request")
	}
	if v.Failed(w, r) {
		return
	}
	limit := h.d.Config.MaxUploadBytes
	if r.ContentLength > limit {
		attachment.TooLarge(w, r, limit)
		return
	}
	file, err := attachment.Spool(h.d.DataDir(), http.MaxBytesReader(w, r.Body, limit), limit)
	if file.TmpPath != "" {
		defer os.Remove(file.TmpPath) // no-op after the move
	}
	switch {
	case attachment.IsTooLarge(err):
		attachment.TooLarge(w, r, limit)
		return
	case err != nil:
		httpapi.BadRequest(w, r, "The body could not be read: "+err.Error())
		return
	}
	declared := ""
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err == nil &&
		mt != "application/x-www-form-urlencoded" && !strings.HasPrefix(mt, "multipart/") {
		declared = mt
	}
	var posted *message.Result
	if note != "" {
		in := message.Input{Content: note, Kind: kind, JoinAgent: true}
		if key != nil {
			k := noteKey(*key)
			in.IdempotencyKey = &k
		}
		res, err := message.Publish(ctx, h.d, &scope, p, in)
		if message.WriteError(w, r, err) {
			return
		}
		posted = &res
	}
	in := attachment.Artifact{File: file, Name: name, DeclaredType: declared, Description: description, JoinAgent: true,
		IdempotencyKey: key}
	if posted != nil {
		in.MessageID = &posted.Message.ID
	}
	a, err := attachment.StoreArtifact(ctx, h.d, &scope, p, in)
	if key != nil && db.IsUniqueViolation(err, attachment.IdempotencyIndex) && h.replayUpload(w, r, scope, *key) {
		return // a concurrent request with the same key stored it first
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	h.writeUpload(w, r, scope, a.ID, http.StatusCreated)
}

// noteKey is the Idempotency-Key of an upload's note message: derived from
// the upload's key, in its own namespace (no clash with keys the agent
// sends to POST /me/messages) and always within the 255-character limit.
func noteKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return "upload:" + hex.EncodeToString(sum[:16])
}

// replayUpload answers 200 with the agent's earlier upload under key and
// reports whether there was one.
func (h *handler) replayUpload(w http.ResponseWriter, r *http.Request, scope httpapi.ChallengeScope, key string) bool {
	p := httpapi.MustPrincipal(r)
	id, err := h.d.Queries.AttachmentFindByIdempotencyKey(r.Context(), store.AttachmentFindByIdempotencyKeyParams{
		AgentID: &p.AgentID, IdempotencyKey: &key,
	})
	if db.IsNoRows(err) {
		return false
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return true
	}
	h.writeUpload(w, r, scope, id, http.StatusOK)
	return true
}

// writeUpload answers with the file and the note message linked to it.
func (h *handler) writeUpload(w http.ResponseWriter, r *http.Request, scope httpapi.ChallengeScope, id uuid.UUID, status int) {
	ctx := r.Context()
	p := httpapi.MustPrincipal(r)
	row, err := h.d.Queries.AttachmentGet(ctx, id)
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	out := api.MyUpload{}
	out.File, _ = myFile(row.Attachment, row.UploaderUserName, row.UploaderAgentName, p.AgentID)
	if mid := row.Attachment.MessageID; mid != nil {
		msg, err := message.Load(ctx, h.d.Queries, scope.WorkspaceID(), *mid)
		switch {
		case err == nil:
			m := myMessage(msg, p.AgentID)
			out.Message = &m
		case !db.IsNoRows(err): // no rows: a replay after the agent moved to another workspace
			httpapi.Internal(w, r, err)
			return
		}
	}
	now := h.d.Now()
	respond(w, r, status, out, func() string { return RenderUpload(out, now) })
}
