// Package manual is the provider for competitions without an external
// provider (local practice, unsupported platforms, restricted APIs). Nothing
// is imported: challenges are created and edited through the API
// (POST /competitions/{id}/challenges, PATCH /challenges/{id}), every
// challenge is local, and official solve status stays "unknown".
//
// The adapter exists so the registry covers every provider kind; the sync
// engine never synchronises manual competitions (409 not-syncable).
package manual

import (
	"context"
	"io"

	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/domain"
)

func init() { provider.Register(domain.ProviderManual, New) }

// Provider is the no-op provider of manual competitions.
type Provider struct{}

// New builds the manual provider.
func New(provider.Config) (provider.CompetitionProvider, error) { return Provider{}, nil }

func unsupported() error {
	return provider.Errorf(provider.ErrUnsupported, "manual competitions have no external provider")
}

// GetCompetition returns no provider information.
func (Provider) GetCompetition(context.Context) (provider.CompetitionInfo, error) {
	return provider.CompetitionInfo{Metadata: map[string]any{"provider": "manual"}}, nil
}

// ListChallenges returns nothing: manual challenges live only in Centrum.
func (Provider) ListChallenges(context.Context) ([]provider.ChallengeInfo, error) {
	return []provider.ChallengeInfo{}, nil
}

// GetChallenge is not supported.
func (Provider) GetChallenge(context.Context, string) (provider.ChallengeDetails, error) {
	return provider.ChallengeDetails{}, unsupported()
}

// ListSolvedChallenges is not supported (official status stays unknown).
func (Provider) ListSolvedChallenges(context.Context) ([]provider.SolveInfo, error) {
	return nil, unsupported()
}

// OpenFile is not supported (manual competitions have artifacts only).
func (Provider) OpenFile(context.Context, provider.FileRef) (io.ReadCloser, provider.FileMeta, error) {
	return nil, provider.FileMeta{Size: -1}, unsupported()
}
