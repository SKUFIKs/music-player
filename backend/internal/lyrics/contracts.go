// Package lyrics implements fetching, caching and serving of track lyrics
// backed by the LRCLIB public API.
package lyrics

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

const (
	// DefaultBaseURL is the default LRCLIB API base URL.
	DefaultBaseURL = "https://lrclib.net"
	// DefaultUserAgent is sent with every LRCLIB request.
	DefaultUserAgent = "MusicPlayerBackend/1.0"
	// DefaultTimeout is the default timeout applied to LRCLIB HTTP requests.
	DefaultTimeout = 10 * time.Second

	providerLRCLIB = domain.LyricsProviderLRCLIB

	externalAPIStatusSuccess  = "success"
	externalAPIStatusNotFound = "not_found"
	externalAPIStatusError    = "error"

	cacheNameLyrics = "lyrics"
	cacheResultHit  = "hit"
	cacheResultMiss = "miss"
)

// ErrProviderUnavailable is returned by Service when the external lyrics
// provider cannot supply a result because of a network error, timeout,
// rate-limit, server error or malformed response. Such failures are never
// cached.
var ErrProviderUnavailable = errors.New("lyrics provider is unavailable")

// Repository is the persistence contract required by the lyrics service.
type Repository interface {
	// GetTrackMetadata returns the canonical metadata of a track. It must
	// return domain.ErrTrackNotFound when the track does not exist.
	GetTrackMetadata(
		ctx context.Context,
		trackID uuid.UUID,
	) (artist, title string, durationSec int, err error)

	// GetCachedLyrics returns cached lyrics for a track and whether they were
	// found.
	GetCachedLyrics(
		ctx context.Context,
		trackID uuid.UUID,
	) (lyrics domain.TrackLyrics, found bool, err error)

	// UpsertLyrics inserts or replaces cached lyrics for a track.
	UpsertLyrics(ctx context.Context, lyrics domain.TrackLyrics) error
}

// Metrics records lyrics provider and cache counters. Nil metrics are allowed
// and turn recording into a no-op.
type Metrics interface {
	RecordExternalAPIRequest(provider, status string)
	RecordCacheEvent(cache, result string)
}

// FetchResult is a normalized LRCLIB lookup result. NotFound marks a cached
// "not found" answer (HTTP 404) with empty lyrics and Instrumental=false.
type FetchResult struct {
	SyncedLyrics string
	PlainLyrics  string
	Instrumental bool
	NotFound     bool
}

// Fetcher fetches lyrics for track metadata from an external provider.
type Fetcher interface {
	Fetch(
		ctx context.Context,
		artist, title string,
		durationSec int,
	) (FetchResult, error)
}
