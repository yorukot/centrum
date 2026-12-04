package compsync

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/yorukot/centrum/backend/internal/activity"
	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/attachment"
	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/domain"
	"github.com/yorukot/centrum/backend/internal/flags"
	"github.com/yorukot/centrum/backend/internal/integration"
	"github.com/yorukot/centrum/backend/internal/realtime"
	"github.com/yorukot/centrum/backend/internal/store"
)

// MaxChallengeEvents caps per-challenge realtime events of one run; beyond
// it only sync.completed is published and clients refetch.
const MaxChallengeEvents = 100

const maxWarnings = 20

func newStats(d time.Duration) api.SyncStats {
	return api.SyncStats{DurationMS: d.Milliseconds()}
}

func statsJSON(s api.SyncStats) json.RawMessage {
	b, err := json.Marshal(s)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}

// ParseStats reads a run's stats column (zero values for missing keys).
func ParseStats(raw json.RawMessage) api.SyncStats {
	var s api.SyncStats
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

// ToAPIRun converts a run row; triggeredByName is the joined display name.
func ToAPIRun(r store.CompetitionSyncRun, triggeredByName *string) api.SyncRun {
	var by *api.UserRef
	if r.TriggeredByUserID != nil {
		name := ""
		if triggeredByName != nil {
			name = *triggeredByName
		}
		by = &api.UserRef{ID: *r.TriggeredByUserID, DisplayName: name}
	}
	return api.SyncRun{
		ID: r.ID, CompetitionID: r.CompetitionID, Trigger: domain.SyncTrigger(r.Trigger),
		Status: domain.SyncRunStatus(r.Status), TriggeredBy: by, StartedAt: r.StartedAt,
		FinishedAt: r.FinishedAt, Error: r.Error, Stats: ParseStats(r.Stats),
	}
}

func syncCompletedEvent(comp store.Competition, run api.SyncRun) realtime.Event {
	return realtime.SyncCompleted(comp.TeamID, comp.ID, run)
}

// challengeChange collects what a run changed on one challenge.
type challengeChange struct {
	id      uuid.UUID
	created bool
	fields  []string
}

// applyState is the bookkeeping of one apply transaction.
type applyState struct {
	e       *Engine
	ctx     context.Context
	q       *store.Queries
	comp    store.Competition
	initial bool
	now     time.Time
	// started is when the snapshot fetch began: an official solve recorded
	// after it (a flag submitted through Centrum) is newer than the snapshot.
	started time.Time
	stats   api.SyncStats
	changes []challengeChange
	files   []api.Attachment // provider files added to existing challenges
	// flagEvents: flags dismissed because their challenge became solved
	// (published even when the per-challenge events are capped).
	flagEvents []realtime.Event
}

func (s *applyState) record(challengeID uuid.UUID, kind domain.ActivityKind, data map[string]any) error {
	_, err := s.e.d.Activity.Record(s.ctx, s.q, activity.Entry{
		TeamID: s.comp.TeamID, CompetitionID: &s.comp.ID, ChallengeID: &challengeID,
		Actor: activity.System(), Kind: kind, Data: data, At: s.now, SkipTouch: true,
	})
	return err
}

func (s *applyState) warn(format string, args ...any) {
	if len(s.stats.Warnings) < maxWarnings {
		s.stats.Warnings = append(s.stats.Warnings, truncate(fmt.Sprintf(format, args...), 300))
	}
}

// apply writes a snapshot in one transaction and finishes the run. It returns
// the finished run and the events to publish after commit.
func (e *Engine) apply(ctx context.Context, r *run, snap provider.Snapshot, started time.Time) (store.CompetitionSyncRun, []realtime.Event, error) {
	var finished store.CompetitionSyncRun
	var st *applyState
	err := e.d.InTx(ctx, func(q *store.Queries) error {
		st = &applyState{
			e: e, ctx: ctx, q: q, comp: r.comp, now: e.d.Activity.Now(), started: started,
			initial: r.row.Trigger == string(domain.SyncTriggerInitial),
		}
		// The apply writes every provider challenge: lock them up front in ID
		// order, the order of every transaction locking several challenge rows
		// (merges, updates of merged challenges), so they cannot deadlock.
		// Sync never reads or writes merged_into_id (Centrum-owned).
		if err := q.SyncLockProviderChallenges(ctx, r.comp.ID); err != nil {
			return fmt.Errorf("lock challenges: %w", err)
		}
		if err := st.applyChallenges(snap); err != nil {
			return err
		}
		if err := integration.StoreProviderInfo(ctx, q, r.comp.ID, snap.Competition); err != nil {
			return err
		}
		st.stats.ChallengesTotal = len(snap.Challenges)
		st.stats.ChallengesLocked = snap.Locked
		st.stats.DetailErrors = len(snap.DetailErrors)
		ids := make([]string, 0, len(snap.DetailErrors))
		for id := range snap.DetailErrors {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			st.warn("challenge %s: details unavailable (%s); previous details kept", id, snap.DetailErrors[id])
		}
		if !snap.SolvesKnown {
			st.warn("official solves are not available with this integration; official status left unchanged")
		}
		st.stats.DurationMS = time.Since(started).Milliseconds()

		next, err := e.nextSync(ctx, q, r.comp, true, 0, st.now)
		if err != nil {
			return err
		}
		finished, err = q.SyncFinishRun(ctx, store.SyncFinishRunParams{
			ID: r.row.ID, Status: string(domain.SyncSucceeded), FinishedAt: &st.now, Stats: statsJSON(st.stats),
		})
		if err != nil {
			return err
		}
		return q.SyncMarkFinished(ctx, store.SyncMarkFinishedParams{
			ID: r.comp.ID, FinishedAt: st.now, Status: string(domain.SyncSucceeded), NextSyncAt: next,
		})
	})
	if err != nil {
		return finished, nil, err
	}
	return finished, st.events(), nil
}

func (s *applyState) events() []realtime.Event {
	if len(s.changes)+len(s.files) > MaxChallengeEvents {
		return s.flagEvents
	}
	out := make([]realtime.Event, 0, len(s.changes)+len(s.files)+len(s.flagEvents))
	out = append(out, s.flagEvents...)
	for _, c := range s.changes {
		if c.created {
			out = append(out, realtime.ChallengeCreated(s.comp.TeamID, s.comp.ID, c.id))
		} else {
			out = append(out, realtime.ChallengeUpdated(s.comp.TeamID, s.comp.ID, c.id, c.fields...))
		}
	}
	for _, f := range s.files {
		out = append(out, realtime.AttachmentCreated(s.comp.TeamID, s.comp.ID, f.ChallengeID, f))
	}
	return out
}

func (s *applyState) applyChallenges(snap provider.Snapshot) error {
	existing, err := s.q.SyncListProviderChallenges(s.ctx, s.comp.ID)
	if err != nil {
		return err
	}
	byExternal := make(map[string]store.SyncListProviderChallengesRow, len(existing))
	for _, c := range existing {
		if c.ExternalID != nil {
			byExternal[*c.ExternalID] = c
		}
	}
	atts, err := s.q.SyncListProviderAttachments(s.ctx, s.comp.ID)
	if err != nil {
		return err
	}
	filesBy := map[uuid.UUID]map[string]store.SyncListProviderAttachmentsRow{}
	for _, a := range atts {
		if a.ExternalID == nil {
			continue
		}
		m := filesBy[a.ChallengeID]
		if m == nil {
			m = map[string]store.SyncListProviderAttachmentsRow{}
			filesBy[a.ChallengeID] = m
		}
		m[*a.ExternalID] = a
	}

	seen := make(map[string]bool, len(snap.Challenges)+len(snap.LockedIDs))
	for _, id := range snap.LockedIDs {
		seen[id] = true // keep previously imported challenges that are locked again
	}
	for _, c := range snap.Challenges {
		seen[c.ExternalID] = true
		prev, ok := byExternal[c.ExternalID]
		var prevPtr *store.SyncListProviderChallengesRow
		if ok {
			prevPtr = &prev
		}
		if err := s.applyChallenge(snap, c, prevPtr, filesBy); err != nil {
			return fmt.Errorf("challenge %s: %w", c.ExternalID, err)
		}
	}

	var missing []uuid.UUID
	for _, c := range existing {
		if c.ExternalID == nil || seen[*c.ExternalID] || c.ProviderPresence != string(domain.PresencePresent) {
			continue
		}
		missing = append(missing, c.ID)
	}
	if len(missing) == 0 {
		return nil
	}
	if err := s.q.SyncMarkMissing(s.ctx, store.SyncMarkMissingParams{Ids: missing, At: s.now}); err != nil {
		return err
	}
	for _, id := range missing {
		if err := s.record(id, domain.ActivityChallengeMissing, map[string]any{}); err != nil {
			return err
		}
		s.changes = append(s.changes, challengeChange{id: id, fields: []string{"provider_presence"}})
	}
	s.stats.ChallengesMissing = len(missing)
	return nil
}

func metadataJSON(m map[string]any) json.RawMessage {
	if len(m) == 0 {
		return json.RawMessage(`{}`)
	}
	b, err := json.Marshal(m)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}

// applyChallenge upserts one provider challenge (provider-owned columns only)
// and records what changed.
func (s *applyState) applyChallenge(snap provider.Snapshot, c provider.ChallengeDetails, prev *store.SyncListProviderChallengesRow,
	filesBy map[uuid.UUID]map[string]store.SyncListProviderAttachmentsRow,
) error {
	description, connection := c.Description, c.ConnectionInfo
	if c.Partial && prev != nil {
		// The detail request failed: keep what the last good sync stored.
		description, connection = prev.Description, prev.ConnectionInfo
	}
	tags := c.Tags
	if tags == nil {
		tags = []string{}
	}
	category := c.Category
	if category == "" {
		category = provider.DefaultCategory
	}

	official, officialAt := string(domain.OfficialUnknown), (*time.Time)(nil)
	if prev != nil {
		official, officialAt = prev.OfficialStatus, prev.OfficialSolvedAt
	}
	if snap.SolvesKnown {
		if at, solved := snap.Solves[c.ExternalID]; solved {
			if official != string(domain.OfficialSolved) || (at != nil && (officialAt == nil || !officialAt.Equal(*at))) {
				switch {
				case at != nil:
					t := at.UTC()
					officialAt = &t
				case official != string(domain.OfficialSolved) || officialAt == nil:
					t := s.now
					officialAt = &t
				}
			}
			official = string(domain.OfficialSolved)
		} else if prev == nil || prev.OfficialStatus != string(domain.OfficialSolved) || prev.OfficialSolvedAt == nil ||
			prev.OfficialSolvedAt.Before(s.started) {
			official, officialAt = string(domain.OfficialUnsolved), nil
		}
		// Otherwise a flag submitted through Centrum solved it while this
		// snapshot was being fetched: keep the solve (the next sync sees it).
	}

	var fields []string
	if prev != nil {
		if prev.Name != c.Name {
			fields = append(fields, "name")
		}
		if prev.Category != category {
			fields = append(fields, "category")
		}
		if !slices.Equal(prev.Tags, tags) {
			fields = append(fields, "tags")
		}
		if prev.Points != c.Points {
			fields = append(fields, "points")
		}
		if prev.Description != description {
			fields = append(fields, "description")
		}
		if prev.ConnectionInfo != connection {
			fields = append(fields, "connection_info")
		}
		if prev.OfficialStatus != official || !timeEqual(prev.OfficialSolvedAt, officialAt) {
			fields = append(fields, "official_status", "official_solved_at")
		}
		if prev.ProviderPresence != string(domain.PresencePresent) {
			fields = append(fields, "provider_presence")
		}
	}

	newID, err := uuid.NewV7()
	if err != nil {
		return err
	}
	ext := c.ExternalID
	row, err := s.q.SyncUpsertChallenge(s.ctx, store.SyncUpsertChallengeParams{
		ID: newID, CompetitionID: s.comp.ID, ExternalID: &ext, Name: c.Name, Description: description,
		Category: category, Points: c.Points, Tags: tags, ConnectionInfo: connection,
		OfficialStatus: official, OfficialSolvedAt: officialAt, ProviderMetadata: metadataJSON(c.Metadata),
		SyncedAt: s.now, Changed: prev == nil || len(fields) > 0,
	})
	if err != nil {
		return err
	}
	id := row.ID

	// Activities.
	newlySolved := official == string(domain.OfficialSolved) &&
		(prev == nil || prev.OfficialStatus != string(domain.OfficialSolved))
	if prev == nil {
		s.stats.ChallengesCreated++
		if err := s.record(id, domain.ActivityChallengeCreated, map[string]any{
			"source": "sync", "name": c.Name, "category": category, "points": c.Points,
		}); err != nil {
			return err
		}
	} else {
		if len(fields) > 0 {
			s.stats.ChallengesUpdated++
		}
		if prev.ProviderPresence != string(domain.PresencePresent) {
			s.stats.ChallengesRestored++
			if err := s.record(id, domain.ActivityChallengeRestored, map[string]any{}); err != nil {
				return err
			}
		}
		if prev.Points != c.Points {
			if err := s.record(id, domain.ActivityChallengePointsChanged, map[string]any{"from": prev.Points, "to": c.Points}); err != nil {
				return err
			}
		}
		if prev.Description != description {
			if err := s.record(id, domain.ActivityChallengeDescriptionChanged, map[string]any{}); err != nil {
				return err
			}
		}
		if prev.ConnectionInfo != connection {
			if err := s.record(id, domain.ActivityChallengeConnectionInfoChanged, map[string]any{"from": prev.ConnectionInfo, "to": connection}); err != nil {
				return err
			}
		}
		var meta []string
		for _, f := range fields {
			if f == "name" || f == "category" || f == "tags" {
				meta = append(meta, f)
			}
		}
		if len(meta) > 0 {
			data := map[string]any{"fields": meta, "source": "sync"}
			if prev.Name != c.Name {
				data["from_name"] = prev.Name
			}
			if err := s.record(id, domain.ActivityChallengeUpdated, data); err != nil {
				return err
			}
		}
		if prev.OfficialStatus != official {
			s.stats.SolvesUpdated++
		}
	}
	if prev == nil && newlySolved {
		s.stats.SolvesUpdated++
	}
	// An official solve is recorded, never applied to the internal status.
	// Solves already present at the initial import are not news.
	if newlySolved && !(prev == nil && s.initial) {
		data := map[string]any{"solved_at": officialAt}
		if err := s.record(id, domain.ActivityChallengeOfficialSolved, data); err != nil {
			return err
		}
	}
	// Solved: its open flags are dismissed (system).
	if newlySolved && prev != nil {
		evs, err := flags.DismissOpen(s.ctx, s.e.d, s.q, s.comp.TeamID, s.comp.ID, id, s.now)
		if err != nil {
			return err
		}
		s.flagEvents = append(s.flagEvents, evs...)
	}

	// Attachments (skipped when the detail request failed).
	if !c.Partial {
		added, removed, err := s.applyFiles(id, c.Files, filesBy[id], prev == nil)
		if err != nil {
			return err
		}
		if len(added)+len(removed) > 0 {
			s.stats.AttachmentsChanged += len(added) + len(removed)
			if prev != nil {
				if err := s.record(id, domain.ActivityChallengeAttachmentsChanged, map[string]any{
					"added": api.NonNil(added), "removed": api.NonNil(removed),
				}); err != nil {
					return err
				}
				fields = append(fields, "attachments")
			}
		}
	}

	switch {
	case prev == nil:
		s.changes = append(s.changes, challengeChange{id: id, created: true})
	case len(fields) > 0:
		s.changes = append(s.changes, challengeChange{id: id, fields: fields})
	}
	return nil
}

func timeEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// applyFiles upserts provider files of a challenge (refreshing their provider
// URLs, restoring reappearing ones) and marks vanished ones removed. Returns
// the added and removed file names.
func (s *applyState) applyFiles(challengeID uuid.UUID, files []provider.FileRef,
	known map[string]store.SyncListProviderAttachmentsRow, created bool,
) (added, removed []string, err error) {
	seen := make(map[string]bool, len(files))
	for _, f := range files {
		if f.ExternalID == "" || seen[f.ExternalID] {
			continue
		}
		seen[f.ExternalID] = true
		id, err := uuid.NewV7()
		if err != nil {
			return nil, nil, err
		}
		ext, url := f.ExternalID, f.URL
		var size *int64
		if f.Size > 0 {
			size = &f.Size
		}
		var sum *string
		if f.SHA256 != "" {
			sum = &f.SHA256
		}
		name := f.Name
		if name == "" {
			name = "file"
		}
		row, err := s.q.SyncUpsertProviderAttachment(s.ctx, store.SyncUpsertProviderAttachmentParams{
			ID: id, ChallengeID: challengeID, Name: truncate(name, 255), Size: size, Sha256: sum,
			ExternalID: &ext, ProviderUrl: &url, ProviderMetadata: json.RawMessage(`{}`), At: s.now,
		})
		if err != nil {
			return nil, nil, err
		}
		prev, wasKnown := known[f.ExternalID]
		if !wasKnown || prev.RemovedAt != nil {
			added = append(added, row.Name)
			if !created {
				s.files = append(s.files, attachment.ToAPI(store.Attachment{
					ID: row.ID, ChallengeID: row.ChallengeID, Kind: row.Kind, Name: row.Name,
					Description: row.Description, Size: row.Size, ContentType: row.ContentType, Sha256: row.Sha256,
					UploadedByKind: row.UploadedByKind, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
				}, nil, nil, nil))
			}
		}
	}
	var gone []uuid.UUID
	for ext, a := range known {
		if !seen[ext] && a.RemovedAt == nil {
			gone = append(gone, a.ID)
			removed = append(removed, a.Name)
		}
	}
	if len(gone) > 0 {
		if err := s.q.SyncRemoveProviderAttachments(s.ctx, store.SyncRemoveProviderAttachmentsParams{Ids: gone, At: s.now}); err != nil {
			return nil, nil, err
		}
	}
	sort.Strings(removed)
	return added, removed, nil
}
