package provider

import (
	"context"
	"time"

	"golang.org/x/sync/errgroup"
)

// Snapshot is everything one synchronisation needs from a provider.
type Snapshot struct {
	Competition CompetitionInfo
	// Challenges are the accessible challenges in listing order. Locked
	// placeholders and challenges that disappeared between the listing and
	// their detail request are excluded.
	Challenges []ChallengeDetails
	// Locked counts listed placeholders that were skipped; LockedIDs are
	// their external IDs (when the provider reports them), so previously
	// imported challenges that became locked again are left untouched.
	Locked    int
	LockedIDs []string
	// DetailErrors maps external IDs whose detail request failed (without
	// aborting the run) to a message; their entries have Partial set.
	DetailErrors map[string]string
	// Solves maps solved external IDs to the solve time (nil when unknown).
	Solves map[string]*time.Time
	// SolvesKnown is false when the provider cannot report solves (anonymous
	// access); official status is then left untouched.
	SolvesKnown bool
}

// FetchOptions tunes Fetch.
type FetchOptions struct {
	// Concurrency is the number of detail requests in flight (default 4).
	Concurrency int
}

// Fetch runs the standard provider flow: competition info, the challenge
// listing, every challenge's details (bounded concurrency) and the solves.
//
// Errors that make the whole snapshot unreliable (authentication, rate
// limiting, unreachable provider, cancelled context, a failed listing) are
// returned; a detail failure of one challenge only marks it Partial.
func Fetch(ctx context.Context, p CompetitionProvider, opts FetchOptions) (Snapshot, error) {
	if opts.Concurrency <= 0 {
		opts.Concurrency = 4
	}
	var snap Snapshot
	info, err := p.GetCompetition(ctx)
	if err != nil {
		return snap, err
	}
	snap.Competition = info

	list, err := p.ListChallenges(ctx)
	if err != nil {
		return snap, err
	}

	seen := make(map[string]bool, len(list))
	entries := make([]ChallengeInfo, 0, len(list))
	for _, c := range list {
		if c.ExternalID == "" || seen[c.ExternalID] {
			continue
		}
		seen[c.ExternalID] = true
		if c.Locked {
			snap.Locked++
			snap.LockedIDs = append(snap.LockedIDs, c.ExternalID)
			continue
		}
		entries = append(entries, c)
	}

	type result struct {
		details ChallengeDetails
		drop    bool
		locked  bool
		errMsg  string
	}
	results := make([]result, len(entries))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(opts.Concurrency)
	for i, entry := range entries {
		g.Go(func() error {
			d, err := p.GetChallenge(gctx, entry.ExternalID)
			switch {
			case err == nil && d.Locked:
				results[i] = result{drop: true, locked: true}
			case err == nil:
				if d.ExternalID == "" {
					d.ExternalID = entry.ExternalID
				}
				// The listing is authoritative for the solve flag when the
				// detail does not report one.
				if d.Solved == nil {
					d.Solved = entry.Solved
				}
				if d.Tags == nil {
					d.Tags = entry.Tags
				}
				results[i] = result{details: d}
			case Fatal(err):
				return err
			case KindOf(err) == ErrNotFound:
				// Hidden or deleted after the listing: treat as not listed.
				results[i] = result{drop: true}
			default:
				results[i] = result{details: ChallengeDetails{ChallengeInfo: entry, Partial: true}, errMsg: Describe(err)}
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return snap, err
	}
	snap.Challenges = make([]ChallengeDetails, 0, len(results))
	for i, r := range results {
		switch {
		case r.locked:
			snap.Locked++
			snap.LockedIDs = append(snap.LockedIDs, entries[i].ExternalID)
		case r.drop:
		default:
			snap.Challenges = append(snap.Challenges, r.details)
			if r.errMsg != "" {
				if snap.DetailErrors == nil {
					snap.DetailErrors = map[string]string{}
				}
				snap.DetailErrors[entries[i].ExternalID] = r.errMsg
			}
		}
	}

	solves, err := p.ListSolvedChallenges(ctx)
	switch {
	case err == nil:
		snap.SolvesKnown = true
		snap.Solves = make(map[string]*time.Time, len(solves))
		for _, s := range solves {
			snap.Solves[s.ExternalID] = s.SolvedAt
		}
	case Fatal(err):
		return snap, err
	default:
		// Fall back to the listing's solve flags when every entry has one.
		known := len(snap.Challenges) > 0
		for _, c := range snap.Challenges {
			if c.Solved == nil {
				known = false
				break
			}
		}
		snap.SolvesKnown = known
		if known {
			snap.Solves = map[string]*time.Time{}
		}
	}
	if snap.SolvesKnown {
		for _, c := range snap.Challenges {
			if c.Solved != nil && *c.Solved {
				if _, ok := snap.Solves[c.ExternalID]; !ok {
					snap.Solves[c.ExternalID] = nil
				}
			}
		}
	}
	return snap, nil
}
