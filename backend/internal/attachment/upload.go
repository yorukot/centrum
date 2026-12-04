package attachment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/participation"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/store"
	"github.com/yorukot/centrum/backend/internal/workspace"
)

// multipartOverhead is allowed on top of the file size for boundaries,
// part headers and the small text fields.
const multipartOverhead = 64 << 10

type uploadForm struct {
	name, description, messageID string
	fileName, declaredType       string
	sniffed                      string
	size                         int64
	sum                          string
	tmpPath                      string
	hasFile                      bool
}

func (h *handler) upload(w http.ResponseWriter, r *http.Request) {
	p := httpapi.MustPrincipal(r)
	scope, ok := h.d.Authz.Challenge(w, r)
	if !ok {
		return
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/form-data" {
		httpapi.WriteError(w, r, http.StatusUnsupportedMediaType, httpapi.ProblemUnsupportedMediaType,
			"Upload the file as multipart/form-data with a \"file\" part.")
		return
	}
	limit := h.d.Config.MaxUploadBytes
	if r.ContentLength > limit+multipartOverhead {
		tooLarge(w, r, limit)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit+multipartOverhead)
	form, err := h.readForm(r, limit)
	if form.tmpPath != "" {
		defer os.Remove(form.tmpPath) // no-op after the rename
	}
	switch {
	case IsTooLarge(err):
		tooLarge(w, r, limit)
		return
	case err != nil:
		httpapi.BadRequest(w, r, "The multipart body could not be read: "+err.Error())
		return
	}

	var v httpapi.Validator
	v.Check(form.hasFile, "file", "is required")
	name := SanitizeName(form.name)
	if form.name == "" {
		name = SanitizeName(form.fileName)
	}
	if name == "" {
		name = "artifact"
	}
	v.Check(utf8.RuneCountInString(form.description) <= 2000, "description", "must be at most 2000 characters")
	var messageID *uuid.UUID
	if form.messageID != "" {
		id, err := uuid.Parse(form.messageID)
		if err != nil {
			v.Add("message_id", "must be a UUID")
		} else {
			messageID = &id
		}
	}
	if v.Failed(w, r) {
		return
	}
	ctx := r.Context()
	if messageID != nil {
		ok, err := h.d.Queries.AttachmentMessageInChallenge(ctx, store.AttachmentMessageInChallengeParams{
			MessageID: *messageID, ChallengeID: scope.WorkspaceID(),
		})
		if err != nil {
			httpapi.Internal(w, r, err)
			return
		}
		if !ok {
			httpapi.InvalidField(w, r, "message_id", "is not a message of this challenge")
			return
		}
	}

	a, err := StoreArtifact(ctx, h.d, &scope, p, Artifact{
		File: Spooled{TmpPath: form.tmpPath, Size: form.size, SHA256: form.sum, Sniffed: form.sniffed},
		Name: name, DeclaredType: form.declaredType, Description: strings.TrimSpace(form.description),
		MessageID: messageID,
	})
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusCreated, a)
}

// Spooled is an uploaded file written to a temp file in the data directory.
type Spooled struct {
	TmpPath string
	Size    int64
	SHA256  string
	// Sniffed is the content type detected from the first bytes.
	Sniffed string
}

// Spool copies body (at most limit bytes; errTooLarge beyond) to a temp file
// in the data directory, hashing it on the way. The caller removes TmpPath
// (a no-op once StoreArtifact moved it).
func Spool(dataDir string, body io.Reader, limit int64) (Spooled, error) {
	var f Spooled
	tmp, err := tempFile(dataDir)
	if err != nil {
		return f, err
	}
	f.TmpPath = tmp.Name()
	hash := sha256.New()
	sniff := &sniffer{}
	n, err := limitedCopy(io.MultiWriter(tmp, hash, sniff), body, limit)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return f, err
	}
	f.Size = n
	f.SHA256 = hex.EncodeToString(hash.Sum(nil))
	f.Sniffed = normalizeContentType(http.DetectContentType(sniff.buf))
	return f, nil
}

// IsTooLarge reports whether err means the upload exceeded the limit.
func IsTooLarge(err error) bool {
	var mbe *http.MaxBytesError
	return errors.Is(err, errTooLarge) || errors.As(err, &mbe)
}

// TooLarge writes the 413 problem of an upload over limit bytes.
func TooLarge(w http.ResponseWriter, r *http.Request, limit int64) { tooLarge(w, r, limit) }

// Artifact is an artifact to store (StoreArtifact).
type Artifact struct {
	File Spooled
	// Name is the sanitized file name (SanitizeName).
	Name         string
	DeclaredType string
	Description  string
	MessageID    *uuid.UUID
	// JoinAgent makes an agent uploader participate (status working) when it
	// does not (the agent layer); humans always auto-join.
	JoinAgent bool
	// IdempotencyKey is stored with the file (unique per uploading agent, see
	// AttachmentFindByIdempotencyKey); a second insert with it fails with a
	// unique violation of IdempotencyIndex.
	IdempotencyKey *string
}

// IdempotencyIndex is the unique index on (uploading agent, idempotency key).
const IdempotencyIndex = "attachments_idempotency_agent_key"

// StoreArtifact moves a spooled file into the content-addressed store and
// records the artifact on scope's challenge: the uploader auto-joins the
// workspace (humans always, agents with JoinAgent), the attachment gets the
// next short file number of the workspace, and attachment.uploaded is
// recorded (meaningful progress). Events are published after commit.
func StoreArtifact(ctx context.Context, d *app.Deps, scope *httpapi.ChallengeScope, p *httpapi.Principal, in Artifact) (api.Attachment, error) {
	rel := artifactPath(in.File.SHA256)
	if err := moveInto(d.DataDir(), in.File.TmpPath, rel, true); err != nil {
		return api.Attachment{}, err
	}
	contentType := normalizeContentType(in.DeclaredType)
	if contentType == "" || contentType == "application/octet-stream" {
		if byExt := normalizeContentType(mime.TypeByExtension(path.Ext(in.Name))); byExt != "" {
			contentType = byExt
		} else {
			contentType = in.File.Sniffed
		}
	}
	id, err := uuid.NewV7()
	if err != nil {
		return api.Attachment{}, err
	}
	size, sum := in.File.Size, in.File.SHA256
	var joined participation.Result
	// The workspace lock comes first: recording the upload bumps the workspace
	// primary and the uploader's participation.
	err = workspace.InTx(ctx, d, scope, workspace.Write, func(q *store.Queries) error {
		joined = participation.Result{}
		if p.IsHuman() || in.JoinAgent {
			var err error
			joined, err = participation.Join(ctx, d, q, *scope, p, participation.JoinOptions{EnsureOnly: true})
			if err != nil {
				return err
			}
		}
		// Older unnumbered files first, so numbers follow the listing order.
		if _, err := workspace.NumberFiles(ctx, q, scope.WorkspaceID()); err != nil {
			return err
		}
		now := d.Activity.Now()
		if _, err := q.AttachmentInsertArtifact(ctx, store.AttachmentInsertArtifactParams{
			ID: id, ChallengeID: scope.Challenge.ID, Name: in.Name, Description: in.Description,
			Size: &size, ContentType: &contentType, Sha256: &sum, StoragePath: &rel,
			UploadedByKind: string(p.ActorKind()), UploadedByUserID: p.UserIDPtr(), UploadedByAgentID: p.AgentIDPtr(),
			MessageID: in.MessageID, IdempotencyKey: in.IdempotencyKey, CreatedAt: now,
		}); err != nil {
			return err
		}
		if _, err := workspace.NumberFiles(ctx, q, scope.WorkspaceID()); err != nil {
			return err
		}
		_, err := d.Activity.Record(ctx, q, activity.Entry{
			TeamID: scope.TeamID(), CompetitionID: &scope.Competition.ID, ChallengeID: &scope.Challenge.ID,
			Actor: activity.ActorOf(p), Kind: domain.ActivityAttachmentUploaded,
			Data: map[string]any{"attachment_id": id, "name": in.Name}, At: now,
		})
		return err
	})
	if err != nil {
		return api.Attachment{}, err
	}
	if joined.Changed {
		participation.Publish(ctx, d, joined.Participant.ID)
	}
	row, err := d.Queries.AttachmentGet(ctx, id)
	if err != nil {
		return api.Attachment{}, err
	}
	a := ToAPI(row.Attachment, row.UploaderUserName, row.UploaderAgentName,
		ownerRef(row.UploaderAgentOwnerID, row.UploaderAgentOwnerName))
	d.Broker.Publish(realtime.AttachmentCreated(scope.TeamID(), scope.Competition.ID, scope.Challenge.ID, a))
	return a, nil
}

func tooLarge(w http.ResponseWriter, r *http.Request, limit int64) {
	httpapi.WriteError(w, r, http.StatusRequestEntityTooLarge, httpapi.ProblemPayloadTooLarge,
		fmt.Sprintf("The file exceeds the upload limit of %d bytes.", limit))
}

// readForm streams the multipart body: the file part goes to a temp file
// (hashed on the way), text fields are read with small limits.
func (h *handler) readForm(r *http.Request, limit int64) (uploadForm, error) {
	var f uploadForm
	mr, err := r.MultipartReader()
	if err != nil {
		return f, err
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			return f, nil
		}
		if err != nil {
			return f, err
		}
		switch part.FormName() {
		case "file":
			if f.hasFile {
				part.Close()
				return f, errors.New(`more than one "file" part`)
			}
			if err := h.readFile(&f, part, limit); err != nil {
				part.Close()
				return f, err
			}
		case "name":
			f.name, err = readField(part, 1024)
		case "description":
			f.description, err = readField(part, 8192)
		case "message_id":
			f.messageID, err = readField(part, 128)
			f.messageID = strings.TrimSpace(f.messageID)
		default:
			_, err = io.Copy(io.Discard, io.LimitReader(part, 8192))
		}
		part.Close()
		if err != nil {
			return f, err
		}
	}
}

func readField(part *multipart.Part, max int64) (string, error) {
	b, err := io.ReadAll(io.LimitReader(part, max+1))
	if err != nil {
		return "", err
	}
	if int64(len(b)) > max {
		return "", fmt.Errorf("field %q is too long", part.FormName())
	}
	return string(b), nil
}

func (h *handler) readFile(f *uploadForm, part *multipart.Part, limit int64) error {
	f.hasFile = true
	f.fileName = part.FileName()
	f.declaredType = part.Header.Get("Content-Type")
	sp, err := Spool(h.d.DataDir(), part, limit)
	f.tmpPath = sp.TmpPath
	if err != nil {
		return err
	}
	f.size, f.sum, f.sniffed = sp.Size, sp.SHA256, sp.Sniffed
	return nil
}

// sniffer keeps the first 512 bytes for content type detection.
type sniffer struct{ buf []byte }

func (s *sniffer) Write(p []byte) (int, error) {
	if room := 512 - len(s.buf); room > 0 {
		s.buf = append(s.buf, p[:min(room, len(p))]...)
	}
	return len(p), nil
}
