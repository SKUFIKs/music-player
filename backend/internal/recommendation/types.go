// Package recommendation implements the recommendation profile, candidate
// generation, external graph enrichment, and attribution-facing wave service.
package recommendation

import (
	"context"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

// ReactionRecord is a current user_track_reactions row.
type ReactionRecord struct {
	UserID    uuid.UUID
	TrackID   uuid.UUID
	Reaction  domain.Reaction
	UpdatedAt time.Time
}

// EventRecord is a listening_events row.
type EventRecord struct {
	UserID     uuid.UUID
	TrackID    uuid.UUID
	EventType  domain.EventType
	OccurredAt time.Time
	ListenedMs int
	DurationMs int
}

// TrackRecord is a canonical catalog track with all its provider sources.
type TrackRecord struct {
	ID          uuid.UUID
	ArtistID    string
	Artist      string
	Title       string
	Album       string
	DurationSec int
	CoverURL    string
	Genres      []string
	Tags        []string
	ReleaseYear int
	Popularity  float64
	UpdatedAt   time.Time
	Sources     []domain.TrackSource
}

// UserDislikeRecord is one user_dislikes row. At least one of TrackID,
// ArtistID, SongKey or ExternalID is set.
type UserDislikeRecord struct {
	UserID     uuid.UUID
	TrackID    *uuid.UUID
	ArtistID   string
	SongKey    string
	ExternalID string
	CreatedAt  time.Time
}

// PlaylistRecord is a playlist reduced to the ordered track ids needed for
// co-occurrence.
type PlaylistRecord struct {
	ID       uuid.UUID
	OwnerID  uuid.UUID
	TrackIDs []uuid.UUID
}

// ServedTrackRecord is a recently served recommendation impression used to
// avoid repeating the same tracks across consecutive legacy wave batches.
type ServedTrackRecord struct {
	TrackID *uuid.UUID
	Artist  string
	Title   string
}

// Dataset contains the bounded database snapshot used to build one wave.
// Reactions include all current reaction rows; Events contain the recent
// history window. ListenedTrackIDs contains every track the current user has
// ever played, so social candidates can exclude already-heard tracks.
type Dataset struct {
	UserID           uuid.UUID
	Now              time.Time
	Reactions        []ReactionRecord
	Events           []EventRecord
	Tracks           []TrackRecord
	SimilarEdges     []domain.SimilarTrackEdge
	Playlists        []PlaylistRecord
	UserDislikes     []UserDislikeRecord
	RecentServed     []ServedTrackRecord
	ListenedTrackIDs map[uuid.UUID]struct{}
}

// Repository is the persistence boundary required by the wave service.
type Repository interface {
	LoadDataset(ctx context.Context, userID uuid.UUID, now time.Time) (Dataset, error)
	SaveImpressions(ctx context.Context, impressions []domain.RecommendationImpression) error
	TrackExists(ctx context.Context, trackID uuid.UUID) (bool, error)
	UpsertRelatedTracks(
		ctx context.Context,
		sourceTrackID uuid.UUID,
		provider domain.RecoProvider,
		items []domain.RelatedTrackInput,
		now time.Time,
	) (int, error)
	UpsertSimilarEdges(ctx context.Context, edges []domain.SimilarTrackEdge) (int, error)
	ListArtistRelations(
		ctx context.Context,
		sourceArtistNorm string,
		freshAfter time.Time,
	) ([]domain.ArtistRelation, bool, error)
	SaveArtistRelations(ctx context.Context, relations []domain.ArtistRelation) error
	RecommendationStats(ctx context.Context, days int, now time.Time) (domain.RecoStats, error)
	GetRecommendationSettings(ctx context.Context) (domain.RecommendationSettings, error)
	UpdateRecommendationSettings(
		ctx context.Context,
		settings domain.RecommendationSettings,
		updatedBy uuid.UUID,
		updatedAt time.Time,
	) (domain.RecommendationSettings, error)
}

// ProfileRepository persists the aggregated Stage 4 taste profile.
type ProfileRepository interface {
	SaveUserProfile(
		ctx context.Context,
		userID uuid.UUID,
		topGenres, topArtists map[string]float64,
		recentSeeds []uuid.UUID,
		updatedAt time.Time,
	) error
}

// ProfileDirectory enumerates users for the background profile worker.
type ProfileDirectory interface {
	ListUserIDs(ctx context.Context) ([]uuid.UUID, error)
}

// SessionTrackLoader loads a small set of tracks for live session updates.
type SessionTrackLoader interface {
	LoadTracksByIDs(ctx context.Context, trackIDs []uuid.UUID) ([]TrackRecord, error)
}

// Metrics is the recommendation metrics surface used by the service and
// external graph enricher.
type Metrics interface {
	RecordWaveRequest(coldStart bool)
	ObserveWaveGeneration(duration time.Duration)
	AddRecoItemsServed(bucket, provider string, count int)
	RecordRecoOutcome(bucket, provider, outcome string)
	AddRecoRelatedIngested(provider string, count int)
	RecordExternalAPIRequest(provider, status string)
	RecordCacheEvent(cache, result string)
}

// ChartTrack is one Deezer chart candidate used when the database has no
// popular tracks for a cold-start user.
type ChartTrack struct {
	ExternalID  string
	Artist      string
	Title       string
	DurationSec int
	CoverURL    string
}

// ChartProvider supplies cold-start chart tracks.
type ChartProvider interface {
	ChartTracks(ctx context.Context) ([]ChartTrack, error)
}

// GraphEnricher can enrich a user's similar-track graph before wave assembly.
// Enrichment is best-effort: errors must not fail the wave.
type GraphEnricher interface {
	Enrich(ctx context.Context, data Dataset) error
}

type noopMetrics struct{}

func (noopMetrics) RecordWaveRequest(bool)                   {}
func (noopMetrics) ObserveWaveGeneration(time.Duration)      {}
func (noopMetrics) AddRecoItemsServed(string, string, int)   {}
func (noopMetrics) RecordRecoOutcome(string, string, string) {}
func (noopMetrics) AddRecoRelatedIngested(string, int)       {}
func (noopMetrics) RecordExternalAPIRequest(string, string)  {}
func (noopMetrics) RecordCacheEvent(string, string)          {}
