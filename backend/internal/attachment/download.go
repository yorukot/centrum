package attachment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/yorukot/centrum/backend/internal/app"
	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/db"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/httpapi"
	"github.com/yorukot/centrum/backend/internal/integration"
	"github.com/yorukot/centrum/backend/internal/store"
)

// providerFileTimeout bounds fetching one provider file (headers and body).
const providerFileTimeout = 10 * time.Minute

func (h *handler) download(w http.ResponseWriter, r *http.Request) {
	id, ok := httpapi.PathUUID(w, r, "attachmentId")
	if !ok {
		return
	}
	ctx := r.Context()
	row, err := h.d.Queries.AttachmentGet(ctx, id)
	if db.IsNoRows(err) {
		httpapi.NotFound(w, r)
		return
	}
	if err != nil {
		httpapi.Internal(w, r, err)
		return
	}
	a := row.Attachment
	// Team check (404 for other teams) and agent presence.
	scope, ok := h.d.Authz.ChallengeByID(w, r, a.ChallengeID)
	if !ok {
		return
	}
	h.serve(w, r, scope, a)
}

// Serve streams attachment a of scope's workspace: artifacts and cached
// provider files from disk, other provider files from the provider (with the
// stored credentials; cached on the way).
func Serve(w http.ResponseWriter, r *http.Request, d *app.Deps, scope httpapi.ChallengeScope, a store.Attachment) {
	(&handler{d: d}).serve(w, r, scope, a)
}

func (h *handler) serve(w http.ResponseWriter, r *http.Request, scope httpapi.ChallengeScope, a store.Attachment) {
	if a.StoragePath != nil && h.serveStored(w, r, a) {
		return
	}
	if a.Kind != string(domain.AttachmentProvider) {
		httpapi.Internal(w, r, errors.New("attachment: artifact file is missing from the data directory"))
		return
	}
	h.serveProvider(w, r, scope, a)
}

// serveStored serves an artifact or cached provider file; false when the
// file is not on disk (a provider file is then fetched again).
func (h *handler) serveStored(w http.ResponseWriter, r *http.Request, a store.Attachment) bool {
	f, err := openStored(h.d.DataDir(), *a.StoragePath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			httpapi.LoggerFrom(r.Context()).Warn("open stored attachment", slog.Any("attachment_id", a.ID), slog.Any("error", err))
		}
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	ct := ""
	if a.ContentType != nil {
		ct = *a.ContentType
	}
	setDownloadHeaders(w, a.Name, ct)
	if a.Sha256 != nil {
		w.Header().Set("ETag", `"`+*a.Sha256+`"`)
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
	return true
}

func (h *handler) serveProvider(w http.ResponseWriter, r *http.Request, scope httpapi.ChallengeScope, a store.Attachment) {
	ctx, cancel := context.WithTimeout(r.Context(), providerFileTimeout)
	defer cancel()
	log := httpapi.LoggerFrom(ctx).With("attachment_id", a.ID)
	fail := func(err error) {
		if ctx.Err() != nil && r.Context().Err() != nil {
			return // client went away
		}
		log.Warn("provider file download failed", slog.Any("error", err))
		httpapi.WriteError(w, r, http.StatusBadGateway, httpapi.ProblemProviderError,
			"The provider could not deliver the file: "+integration.ProblemDetail(err))
	}
	p, err := integration.Open(ctx, h.d, scope.Competition)
	if err != nil {
		fail(err)
		return
	}
	ref := provider.FileRef{Name: a.Name}
	if a.ExternalID != nil {
		ref.ExternalID = *a.ExternalID
	}
	if a.ProviderUrl != nil {
		ref.URL = *a.ProviderUrl
	}
	body, meta, err := p.OpenFile(ctx, ref)
	if err != nil && ref.ExternalID != "" && scope.Challenge.ExternalID != nil {
		switch provider.KindOf(err) {
		case provider.ErrAuth, provider.ErrForbidden, provider.ErrNotFound, provider.ErrBadResponse:
			// Signed file URLs expire: fetch a fresh one from the challenge detail.
			if fresh, ferr := h.refreshURL(ctx, p, scope, a, ref.ExternalID); ferr == nil {
				ref.URL = fresh
				body, meta, err = p.OpenFile(ctx, ref)
			}
		}
	}
	if err != nil {
		fail(err)
		return
	}
	defer body.Close()

	ct := normalizeContentType(meta.ContentType)
	if ct == "" && a.ContentType != nil {
		ct = *a.ContentType
	}
	setDownloadHeaders(w, a.Name, ct)
	if meta.Size >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(meta.Size, 10))
	}

	// Stream to the client while writing the cache file.
	cacheable := meta.Size < 0 || meta.Size <= MaxCachedProviderFile
	var tmp *os.File
	if cacheable {
		if tmp, err = tempFile(h.d.DataDir()); err != nil {
			log.Warn("create provider cache file", slog.Any("error", err))
			tmp = nil
		}
	}
	hash := sha256.New()
	cw := &cacheWriter{f: tmp, max: MaxCachedProviderFile}
	w.WriteHeader(http.StatusOK)
	n, copyErr := io.Copy(io.MultiWriter(w, hash, cw), body)
	if tmp == nil {
		return
	}
	tmp.Close()
	defer os.Remove(tmp.Name()) // no-op after the rename
	if copyErr != nil || cw.failed || (meta.Size >= 0 && n != meta.Size) {
		return
	}
	rel := cachePath(a.ID.String())
	if err := moveInto(h.d.DataDir(), tmp.Name(), rel, false); err != nil {
		log.Warn("store provider cache file", slog.Any("error", err))
		return
	}
	sum := hex.EncodeToString(hash.Sum(nil))
	var ctPtr *string
	if ct != "" {
		ctPtr = &ct
	}
	if err := h.d.Queries.AttachmentSetCached(context.WithoutCancel(ctx), store.AttachmentSetCachedParams{
		ID: a.ID, Size: &n, ContentType: ctPtr, Sha256: &sum, StoragePath: &rel, UpdatedAt: h.d.Now(),
	}); err != nil {
		log.Warn("record provider cache file", slog.Any("error", err))
	}
}

// refreshURL re-reads the challenge from the provider and returns the
// current URL of the file with the given external ID.
func (h *handler) refreshURL(ctx context.Context, p provider.CompetitionProvider, scope httpapi.ChallengeScope,
	a store.Attachment, externalID string,
) (string, error) {
	d, err := p.GetChallenge(ctx, *scope.Challenge.ExternalID)
	if err != nil {
		return "", err
	}
	for _, f := range d.Files {
		if f.ExternalID == externalID && f.URL != "" {
			if err := h.d.Queries.AttachmentSetProviderURL(ctx, store.AttachmentSetProviderURLParams{
				ID: a.ID, ProviderUrl: &f.URL,
			}); err != nil {
				return "", err
			}
			return f.URL, nil
		}
	}
	return "", provider.Errorf(provider.ErrNotFound, "the file is no longer offered by the provider")
}

// cacheWriter writes to the cache file until it fails or exceeds max; the
// client stream is never interrupted by cache problems.
type cacheWriter struct {
	f      *os.File
	n, max int64
	failed bool
}

func (c *cacheWriter) Write(p []byte) (int, error) {
	if c.f == nil || c.failed {
		return len(p), nil
	}
	c.n += int64(len(p))
	if c.n > c.max {
		c.failed = true
		return len(p), nil
	}
	if _, err := c.f.Write(p); err != nil {
		c.failed = true
	}
	return len(p), nil
}
