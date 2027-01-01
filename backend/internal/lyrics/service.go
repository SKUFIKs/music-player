package lyrics

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

// Service resolves track lyrics from the cache or the external provider and
// persists fetched results in the repository.
type Service struct {
	repo    Repository
	fetcher Fetcher
	metrics Metrics
	now     func() time.Time
}

// ServiceOption customizes a Service.
type ServiceOption func(*Service)

// WithClock overrides the clock used for FetchedAt. It is primarily useful in
// tests.
func WithClock(now func() time.Time) ServiceOption {
	return func(s *Service) {
		if now != nil {
			s.now = now
		}
	}
}

// NewService creates a lyrics service. The repository and external fetcher are
// required; metrics may be nil.
func NewService(
	repo Repository,
	fetcher Fetcher,
	metrics Metrics,
	opts ...ServiceOption,
) (*Service, error) {
	if repo == nil {
		return nil, errors.New("lyrics: repository is required")
	}
	if fetcher == nil {
		return nil, errors.New("lyrics: fetcher is required")
	}

	service := &Service{
		repo:    repo,
		fetcher: fetcher,
		metrics: metrics,
		now:     time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(service)
		}
	}
	return service, nil
}

// GetLyrics returns lyrics for a canonical track. It first verifies the track
// exists, then returns a cached record on a hit. On a miss it queries the
// external fetcher and caches both found lyrics and "not found" (HTTP 404)
// results. Provider failures are not cached and wrap ErrProviderUnavailable.
func (s *Service) GetLyrics(
	ctx context.Context,
	trackID uuid.UUID,
) (domain.TrackLyrics, error) {
	artist, title, durationSec, err := s.repo.GetTrackMetadata(ctx, trackID)
	if err != nil {
		return domain.TrackLyrics{}, fmt.Errorf("load track metadata: %w", err)
	}

	cached, found, err := s.repo.GetCachedLyrics(ctx, trackID)
	if err != nil {
		return domain.TrackLyrics{}, fmt.Errorf("load cached lyrics: %w", err)
	}
	if found {
		s.recordCacheEvent(cacheResultHit)
		return cached, nil
	}

	s.recordCacheEvent(cacheResultMiss)

	result, err := s.fetcher.Fetch(ctx, artist, title, durationSec)
	if err != nil {
		return domain.TrackLyrics{}, fmt.Errorf("%w: %w", ErrProviderUnavailable, err)
	}
	if result.NotFound {
		// A 404 is cached as an empty, non-instrumental result.
		result = FetchResult{NotFound: true}
	}

	record := domain.TrackLyrics{
		TrackID:      trackID,
		SyncedLyrics: result.SyncedLyrics,
		PlainLyrics:  result.PlainLyrics,
		Instrumental: result.Instrumental,
		Provider:     providerLRCLIB,
		FetchedAt:    s.now().UTC(),
	}
	if err := s.repo.UpsertLyrics(ctx, record); err != nil {
		return domain.TrackLyrics{}, fmt.Errorf("cache lyrics: %w", err)
	}
	return record, nil
}

func (s *Service) recordCacheEvent(result string) {
	if s.metrics != nil {
		s.metrics.RecordCacheEvent(cacheNameLyrics, result)
	}
}
